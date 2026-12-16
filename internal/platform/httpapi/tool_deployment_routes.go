package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/tooldeployment"
)

type toolDeploymentRoutes struct {
	authentication *auth.Service
	deployments *tooldeployment.Service
	logger *slog.Logger
}

func registerToolDeploymentRoutes(mux *http.ServeMux, authentication *auth.Service, deployments *tooldeployment.Service, logger *slog.Logger) {
	if logger == nil { logger = slog.Default() }
	h := &toolDeploymentRoutes{authentication:authentication,deployments:deployments,logger:logger}
	mux.HandleFunc("GET /api/v1/admin/tool-deployments",h.list)
	mux.HandleFunc("GET /api/v1/admin/tool-deployments/{deploymentID}/events",h.events)
	mux.HandleFunc("POST /api/v1/admin/tools/{toolID}/versions/{versionID}/install",h.install)
	mux.HandleFunc("POST /api/v1/admin/tools/{toolID}/versions/{versionID}/upgrade",h.upgrade)
	mux.HandleFunc("POST /api/v1/admin/tools/{toolID}/versions/{versionID}/health",h.health)
	mux.HandleFunc("POST /api/v1/admin/tools/{toolID}/versions/{versionID}/uninstall",h.uninstall)
}

func (h *toolDeploymentRoutes) authorize(w http.ResponseWriter,r *http.Request,write bool) string {
	cookie,err:=r.Cookie(sessionCookieName)
	if err!=nil||cookie.Value=="" { writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r);return "" }
	session,err:=h.authentication.AuthenticateSession(r.Context(),cookie.Value)
	if err!=nil { h.internal(w,r,"authenticate Tool deployment session",err);return "" }
	if session==nil { writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r);return "" }
	if write {
		csrf,cookieErr:=r.Cookie(csrfCookieName)
		if cookieErr!=nil||!h.authentication.VerifyCSRF(session,csrf.Value,r.Header.Get("X-CSRF-Token")) {
			writeAPIError(w,http.StatusForbidden,"CSRF_VALIDATION_FAILED","请求安全校验失败，请刷新页面后重试",r);return ""
		}
	}
	allowed,err:=h.authentication.HasPermission(r.Context(),session.UserID,modelManagePermission)
	if err!=nil { h.internal(w,r,"check Tool deployment permission",err);return "" }
	if !allowed { writeAPIError(w,http.StatusForbidden,"PERMISSION_DENIED","当前账号没有 Tool 部署管理权限",r);return "" }
	return session.UserID
}

func (h *toolDeploymentRoutes) list(w http.ResponseWriter,r *http.Request) {
	if h.authorize(w,r,false)=="" { return }
	items,err:=h.deployments.List(r.Context())
	if err!=nil { h.internal(w,r,"list Tool deployments",err);return }
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *toolDeploymentRoutes) events(w http.ResponseWriter,r *http.Request) {
	if h.authorize(w,r,false)=="" { return }
	items,err:=h.deployments.Events(r.Context(),r.PathValue("deploymentID"))
	if errors.Is(err,tooldeployment.ErrDeploymentNotFound) { writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","Tool 部署记录不存在",r);return }
	if err!=nil { h.internal(w,r,"list Tool deployment events",err);return }
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *toolDeploymentRoutes) install(w http.ResponseWriter,r *http.Request) {
	actor:=h.authorize(w,r,true)
	if actor=="" { return }
	item,err:=h.deployments.Install(r.Context(),r.PathValue("toolID"),r.PathValue("versionID"),actor)
	switch {
	case errors.Is(err,tooldeployment.ErrDeploymentSuperseded):
		writeAPIError(w,http.StatusConflict,"TOOL_DEPLOYMENT_SUPERSEDED","部署操作已被更新的操作取代，请刷新状态后重试",r)
	case errors.Is(err,tooldeployment.ErrToolNotDeployable):
		writeAPIError(w,http.StatusConflict,"TOOL_NOT_DEPLOYABLE","该 Tool Version 未启用、非当前活动版本或没有受信任的内置部署 Manifest",r)
	case errors.Is(err,tooldeployment.ErrDeploymentBusy):
		writeAPIError(w,http.StatusConflict,"TOOL_DEPLOYMENT_BUSY","该 Tool 正在执行部署操作，请稍后刷新状态",r)
	case err!=nil:
		h.logger.WarnContext(r.Context(),"Tool deployment failed",slog.String("request_id",r.Header.Get("X-Request-ID")),slog.Any("error",err))
		writeAPIJSON(w,http.StatusBadGateway,map[string]any{"data":item,"error":map[string]any{"code":"TOOL_DEPLOYMENT_FAILED","message":"Executor 部署失败，请查看部署状态和错误记录"},"meta":requestMeta(r)})
	default:
		writeAPIJSON(w,http.StatusOK,map[string]any{"data":item,"meta":requestMeta(r)})
	}
}

func (h *toolDeploymentRoutes) internal(w http.ResponseWriter,r *http.Request,operation string,err error) {
	h.logger.ErrorContext(r.Context(),operation,slog.String("request_id",r.Header.Get("X-Request-ID")),slog.Any("error",err))
	writeAPIError(w,http.StatusInternalServerError,"INTERNAL_ERROR","服务暂时不可用",r)
}


func (h *toolDeploymentRoutes) uninstall(w http.ResponseWriter,r *http.Request) {
	actor:=h.authorize(w,r,true)
	if actor=="" { return }
	item,err:=h.deployments.Uninstall(r.Context(),r.PathValue("toolID"),r.PathValue("versionID"),actor)
	switch {
	case errors.Is(err,tooldeployment.ErrDeploymentSuperseded):
		writeAPIError(w,http.StatusConflict,"TOOL_DEPLOYMENT_SUPERSEDED","部署操作已被更新的操作取代，请刷新状态后重试",r)
	case errors.Is(err,tooldeployment.ErrToolNotDeployable):
		writeAPIError(w,http.StatusConflict,"TOOL_NOT_DEPLOYABLE","该 Tool Version 没有受信任的部署 Manifest",r)
	case errors.Is(err,tooldeployment.ErrDeploymentBusy):
		writeAPIError(w,http.StatusConflict,"TOOL_DEPLOYMENT_BUSY","该 Tool 正在执行部署操作，请稍后刷新状态",r)
	case errors.Is(err,tooldeployment.ErrSharedRuntime):
		writeAPIError(w,http.StatusConflict,"TOOL_SHARED_RUNTIME","该 Tool 使用共享 Executor 运行时，禁止单独卸载",r)
	case errors.Is(err,tooldeployment.ErrDeploymentNotFound):
		writeAPIError(w,http.StatusNotFound,"TOOL_DEPLOYMENT_NOT_FOUND","该 Tool Version 当前没有可卸载的部署记录",r)
	case err!=nil:
		h.logger.WarnContext(r.Context(),"Tool uninstall failed",slog.String("request_id",r.Header.Get("X-Request-ID")),slog.Any("error",err))
		writeAPIJSON(w,http.StatusBadGateway,map[string]any{"data":item,"error":map[string]any{"code":"TOOL_UNINSTALL_FAILED","message":"Executor 卸载失败，请查看部署状态和错误记录"},"meta":requestMeta(r)})
	default:
		writeAPIJSON(w,http.StatusOK,map[string]any{"data":item,"meta":requestMeta(r)})
	}
}


func (h *toolDeploymentRoutes) upgrade(w http.ResponseWriter,r *http.Request) {
	actor:=h.authorize(w,r,true)
	if actor=="" { return }
	item,err:=h.deployments.Upgrade(r.Context(),r.PathValue("toolID"),r.PathValue("versionID"),actor)
	switch {
	case errors.Is(err,tooldeployment.ErrDeploymentSuperseded):
		writeAPIError(w,http.StatusConflict,"TOOL_DEPLOYMENT_SUPERSEDED","部署操作已被更新的操作取代，请刷新状态后重试",r)
	case errors.Is(err,tooldeployment.ErrUpgradeNotAvailable):
		writeAPIError(w,http.StatusConflict,"TOOL_UPGRADE_NOT_AVAILABLE","没有已安装的旧版本可供升级",r)
	case errors.Is(err,tooldeployment.ErrToolNotDeployable):
		writeAPIError(w,http.StatusConflict,"TOOL_NOT_DEPLOYABLE","目标 Tool Version 不是可部署的活动版本",r)
	case errors.Is(err,tooldeployment.ErrDeploymentBusy):
		writeAPIError(w,http.StatusConflict,"TOOL_DEPLOYMENT_BUSY","该 Tool 正在执行部署操作，请稍后刷新状态",r)
	case err!=nil:
		h.logger.WarnContext(r.Context(),"Tool upgrade failed",slog.String("request_id",r.Header.Get("X-Request-ID")),slog.Any("error",err))
		writeAPIJSON(w,http.StatusBadGateway,map[string]any{"data":item,"error":map[string]any{"code":"TOOL_UPGRADE_FAILED","message":"Executor 升级失败，请查看部署状态和错误记录"},"meta":requestMeta(r)})
	default:
		writeAPIJSON(w,http.StatusOK,map[string]any{"data":item,"meta":requestMeta(r)})
	}
}

func (h *toolDeploymentRoutes) health(w http.ResponseWriter,r *http.Request) {
	actor:=h.authorize(w,r,true)
	if actor=="" { return }
	item,err:=h.deployments.Healthcheck(r.Context(),r.PathValue("toolID"),r.PathValue("versionID"),actor)
	switch {
	case errors.Is(err,tooldeployment.ErrDeploymentSuperseded):
		writeAPIError(w,http.StatusConflict,"TOOL_DEPLOYMENT_SUPERSEDED","部署操作已被更新的操作取代，请刷新状态后重试",r)
	case errors.Is(err,tooldeployment.ErrHealthcheckUnavailable):
		writeAPIError(w,http.StatusConflict,"TOOL_HEALTHCHECK_UNAVAILABLE","该 Tool 当前没有已安装的部署，不能仅执行健康检查",r)
	case errors.Is(err,tooldeployment.ErrToolNotDeployable):
		writeAPIError(w,http.StatusConflict,"TOOL_NOT_DEPLOYABLE","该 Tool Version 不是可部署的活动版本",r)
	case errors.Is(err,tooldeployment.ErrDeploymentBusy):
		writeAPIError(w,http.StatusConflict,"TOOL_DEPLOYMENT_BUSY","该 Tool 正在执行部署操作，请稍后刷新状态",r)
	case err!=nil:
		h.logger.WarnContext(r.Context(),"Tool healthcheck failed",slog.String("request_id",r.Header.Get("X-Request-ID")),slog.Any("error",err))
		writeAPIJSON(w,http.StatusBadGateway,map[string]any{"data":item,"error":map[string]any{"code":"TOOL_HEALTHCHECK_FAILED","message":"Executor 健康检查失败，请查看部署状态和错误记录"},"meta":requestMeta(r)})
	default:
		writeAPIJSON(w,http.StatusOK,map[string]any{"data":item,"meta":requestMeta(r)})
	}
}
