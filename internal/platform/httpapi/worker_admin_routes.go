package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/runtime"
)

type workerInstanceLister interface {
	ListWorkerInstances(context.Context, int) ([]runtime.WorkerInstance, error)
}

type workerAdminRoutes struct {
	authentication *auth.Service
	runtime runtime.Repository
	logger *slog.Logger
}

func registerWorkerAdminRoutes(mux *http.ServeMux, authentication *auth.Service, repository runtime.Repository, logger *slog.Logger) {
	if logger == nil { logger = slog.Default() }
	routes := &workerAdminRoutes{authentication:authentication,runtime:repository,logger:logger}
	mux.HandleFunc("GET /api/v1/admin/workers",routes.list)
}

func (h *workerAdminRoutes) list(w http.ResponseWriter,r *http.Request) {
	cookie,err:=r.Cookie(sessionCookieName)
	if err!=nil || cookie.Value=="" {
		writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r)
		return
	}
	session,err:=h.authentication.AuthenticateSession(r.Context(),cookie.Value)
	if err!=nil { h.writeInternal(w,r,"authenticate worker administration session",err);return }
	if session==nil {
		writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r)
		return
	}
	allowed,err:=h.authentication.HasPermission(r.Context(),session.UserID,modelManagePermission)
	if err!=nil { h.writeInternal(w,r,"check worker administration permission",err);return }
	if !allowed {
		writeAPIError(w,http.StatusForbidden,"PERMISSION_DENIED","当前账号没有 Worker 运维查看权限",r)
		return
	}
	lister,ok:=h.runtime.(workerInstanceLister)
	if !ok {
		writeAPIError(w,http.StatusServiceUnavailable,"FEATURE_UNAVAILABLE","Worker 实例登记服务暂不可用",r)
		return
	}
	items,err:=lister.ListWorkerInstances(r.Context(),100)
	if err!=nil { h.writeInternal(w,r,"list worker instances",err);return }
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *workerAdminRoutes) writeInternal(w http.ResponseWriter,r *http.Request,operation string,err error) {
	h.logger.ErrorContext(r.Context(),operation,slog.String("request_id",r.Header.Get("X-Request-ID")),slog.Any("error",err))
	writeAPIError(w,http.StatusInternalServerError,"INTERNAL_ERROR","服务暂时不可用",r)
}
