package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/toolgateway"
)

type toolAdminRoutes struct {
	authentication *auth.Service
	tools *toolgateway.Service
	logger *slog.Logger
}

func registerToolAdminRoutes(mux *http.ServeMux,authentication *auth.Service,tools *toolgateway.Service,logger *slog.Logger) {
	if logger==nil { logger=slog.Default() }
	routes:=&toolAdminRoutes{authentication:authentication,tools:tools,logger:logger}
	mux.HandleFunc("GET /api/v1/admin/capabilities",routes.listCapabilities)
}

func (h *toolAdminRoutes) listCapabilities(w http.ResponseWriter,r *http.Request) {
	cookie,err:=r.Cookie(sessionCookieName)
	if err!=nil || cookie.Value=="" {
		writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r)
		return
	}
	session,err:=h.authentication.AuthenticateSession(r.Context(),cookie.Value)
	if err!=nil { h.writeInternal(w,r,"authenticate capability administration session",err);return }
	if session==nil {
		writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r)
		return
	}
	allowed,err:=h.authentication.HasPermission(r.Context(),session.UserID,modelManagePermission)
	if err!=nil { h.writeInternal(w,r,"check capability administration permission",err);return }
	if !allowed {
		writeAPIError(w,http.StatusForbidden,"PERMISSION_DENIED","当前账号没有工具与能力查看权限",r)
		return
	}
	items,err:=h.tools.ListCapabilityCatalog(r.Context())
	if err!=nil { h.writeInternal(w,r,"list capability catalog",err);return }
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *toolAdminRoutes) writeInternal(w http.ResponseWriter,r *http.Request,operation string,err error) {
	h.logger.ErrorContext(r.Context(),operation,slog.String("request_id",r.Header.Get("X-Request-ID")),slog.Any("error",err))
	writeAPIError(w,http.StatusInternalServerError,"INTERNAL_ERROR","服务暂时不可用",r)
}
