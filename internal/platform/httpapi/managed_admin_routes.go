package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/skillruntime"
	"github.com/shihao101/guiche/internal/toolgateway"
)

type managedAdminRoutes struct {
	authentication *auth.Service
	projects *project.Service
	skills *skillruntime.Admin
	tools *toolgateway.Service
	logger *slog.Logger
}

func registerManagedAdminRoutes(mux *http.ServeMux, authentication *auth.Service, projects *project.Service, skills *skillruntime.Admin, tools *toolgateway.Service, logger *slog.Logger) {
	if logger==nil { logger=slog.Default() }
	h:=&managedAdminRoutes{authentication:authentication,projects:projects,skills:skills,tools:tools,logger:logger}
	if skills!=nil {
		mux.HandleFunc("GET /api/v1/admin/skills",h.listSkills)
		mux.HandleFunc("GET /api/v1/admin/skills/limits",h.skillLimits)
		mux.HandleFunc("POST /api/v1/admin/skills",h.importSkill)
		mux.HandleFunc("POST /api/v1/admin/skills/archive",h.importSkillArchive)
		mux.HandleFunc("GET /api/v1/admin/skills/{skillID}/versions/{versionID}/files",h.listSkillVersionFiles)
		mux.HandleFunc("PATCH /api/v1/admin/skills/{skillID}",h.setSkillEnabled)
		mux.HandleFunc("GET /api/v1/admin/skills/{skillID}/versions",h.listSkillVersions)
		mux.HandleFunc("PATCH /api/v1/admin/skills/{skillID}/current-version",h.setSkillCurrentVersion)
		mux.HandleFunc("GET /api/v1/admin/agent-profiles",h.listAgentProfiles)
		mux.HandleFunc("PATCH /api/v1/admin/agent-profiles/{profileID}/skills",h.setAgentProfileSkills)
		mux.HandleFunc("GET /api/v1/admin/projects/{projectID}/skills",h.listProjectSkillBindings)
		mux.HandleFunc("PUT /api/v1/admin/projects/{projectID}/skills/{skillID}",h.setProjectSkillBinding)
	}
	if tools!=nil {
		mux.HandleFunc("GET /api/v1/admin/tools",h.listTools)
		mux.HandleFunc("GET /api/v1/admin/tools/{toolID}/versions",h.listToolVersions)
		mux.HandleFunc("PATCH /api/v1/admin/tools/{toolID}",h.setToolEnabled)
		mux.HandleFunc("PATCH /api/v1/admin/tool-versions/{versionID}",h.setToolVersionStatus)
	}
}

func (h *managedAdminRoutes) authorize(w http.ResponseWriter,r *http.Request,write bool) bool {
	cookie,err:=r.Cookie(sessionCookieName)
	if err!=nil || cookie.Value=="" { writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r);return false }
	session,err:=h.authentication.AuthenticateSession(r.Context(),cookie.Value)
	if err!=nil { h.internal(w,r,"authenticate Skill and Tool administration session",err);return false }
	if session==nil { writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r);return false }
	if write {
		csrf,cookieErr:=r.Cookie(csrfCookieName)
		if cookieErr!=nil || !h.authentication.VerifyCSRF(session,csrf.Value,r.Header.Get("X-CSRF-Token")) {
			writeAPIError(w,http.StatusForbidden,"CSRF_VALIDATION_FAILED","请求安全校验失败，请刷新页面后重试",r);return false
		}
	}
	allowed,err:=h.authentication.HasPermission(r.Context(),session.UserID,modelManagePermission)
	if err!=nil { h.internal(w,r,"check Skill and Tool administration permission",err);return false }
	if !allowed { writeAPIError(w,http.StatusForbidden,"PERMISSION_DENIED","当前账号没有 Skill 与 Tool 管理权限",r);return false }
	return true
}

func (h *managedAdminRoutes) skillLimits(w http.ResponseWriter, r *http.Request) {
	if !h.authorize(w, r, false) {
		return
	}
	limits := h.skills.Limits()
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"max_skill_file_bytes": limits.MaxSkillFileBytes,
			"max_skill_context_bytes": limits.MaxSkillContextBytes,
			"max_skills_per_agent": limits.MaxSkillsPerAgent,
			"max_skill_archive_bytes": limits.MaxSkillArchiveBytes,
			"max_skill_unpacked_bytes": limits.MaxSkillUnpackedBytes,
			"max_skill_files": limits.MaxSkillFiles,
			"max_skill_path_depth": limits.MaxSkillPathDepth,
			"zero_means_unlimited": true,
		},
		"meta": requestMeta(r),
	})
}

func (h *managedAdminRoutes) listSkills(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,false){return}
	items,err:=h.skills.List(r.Context());if err!=nil{h.internal(w,r,"list managed Skills",err);return}
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *managedAdminRoutes) authorizeProject(w http.ResponseWriter, r *http.Request, write bool) (*auth.SessionRecord, bool) {
	if !h.authorize(w,r,write) { return nil,false }
	if h.projects == nil { writeAPIError(w,http.StatusServiceUnavailable,"PROJECT_SERVICE_UNAVAILABLE","项目服务暂不可用",r); return nil,false }
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" { writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r); return nil,false }
	session, err := h.authentication.AuthenticateSession(r.Context(),cookie.Value)
	if err != nil { h.internal(w,r,"authenticate Project Skill binding session",err); return nil,false }
	if session == nil { writeAPIError(w,http.StatusUnauthorized,"AUTH_SESSION_EXPIRED","登录状态已失效，请重新登录",r); return nil,false }
	permission := "project.read"
	if write { permission = "project.manage" }
	if err := h.projects.RequireProjectPermission(r.Context(),session.UserID,r.PathValue("projectID"),permission); err != nil {
		if errors.Is(err,project.ErrForbidden) || errors.Is(err,project.ErrNotFound) { writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","项目不存在或当前账号无权访问",r); return nil,false }
		h.internal(w,r,"authorize Project Skill binding",err); return nil,false
	}
	return session,true
}

func (h *managedAdminRoutes) listProjectSkillBindings(w http.ResponseWriter, r *http.Request) {
	if _,ok:=h.authorizeProject(w,r,false); !ok { return }
	items,err:=h.skills.ListProjectBindings(r.Context(),r.PathValue("projectID"))
	if errors.Is(err,skillruntime.ErrProjectNotFound) { writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","项目不存在",r); return }
	if err!=nil { h.internal(w,r,"list Project Skill bindings",err); return }
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *managedAdminRoutes) setProjectSkillBinding(w http.ResponseWriter, r *http.Request) {
	session,ok:=h.authorizeProject(w,r,true); if !ok { return }
	var input struct { Enabled *bool `json:"enabled"` }
	if !decodeAuthJSON(w,r,&input) { return }
	if input.Enabled==nil { writeAPIError(w,http.StatusBadRequest,"VALIDATION_ERROR","必须明确指定 enabled",r); return }
	projectID,skillID:=r.PathValue("projectID"),r.PathValue("skillID")
	err:=h.skills.SetProjectBinding(r.Context(),projectID,skillID,session.UserID,*input.Enabled)
	switch {
	case errors.Is(err,skillruntime.ErrProjectNotFound), errors.Is(err,skillruntime.ErrSkillNotFound): writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","项目或 Skill 不存在",r)
	case errors.Is(err,skillruntime.ErrProjectForbidden): writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","项目不存在或当前账号无权管理",r)
	case errors.Is(err,skillruntime.ErrSkillState): writeAPIError(w,http.StatusConflict,"SKILL_STATE_INVALID","只有全局已启用且通过校验的用户 Skill 才能绑定到项目",r)
	case err!=nil: h.internal(w,r,"set Project Skill binding",err)
	default: writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"project_id":projectID,"skill_id":skillID,"enabled":*input.Enabled},"meta":requestMeta(r)})
	}
}
func (h *managedAdminRoutes) importSkill(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,true){return}
	var input struct{ Document string `json:"document"` }
	if !decodeAuthJSON(w,r,&input){return}
	if strings.TrimSpace(input.Document)=="" {writeAPIError(w,http.StatusBadRequest,"VALIDATION_ERROR","Skill 文档不能为空",r);return}
	item,err:=h.skills.Import(r.Context(),[]byte(input.Document))
	switch {
	case errors.Is(err,skillruntime.ErrSkillInvalid):
		writeAPIError(w,http.StatusBadRequest,"SKILL_VALIDATION_FAILED",err.Error(),r)
	case errors.Is(err,skillruntime.ErrSkillConflict):
		writeAPIError(w,http.StatusConflict,"SKILL_VERSION_CONFLICT","Skill 名称或版本已存在",r)
	case err!=nil:
		h.internal(w,r,"import managed Skill",err)
	default:
		writeAPIJSON(w,http.StatusCreated,map[string]any{"data":item,"meta":requestMeta(r)})
	}
}


func (h *managedAdminRoutes) importSkillArchive(w http.ResponseWriter, r *http.Request) {
	if !h.authorize(w,r,true) { return }
	reader, err := r.MultipartReader()
	if err != nil {
		writeAPIError(w,http.StatusBadRequest,"VALIDATION_ERROR","请求必须包含 archive ZIP 文件",r)
		return
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName()!="archive" || part.FileName()=="" {
		if part!=nil { _ = part.Close() }
		writeAPIError(w,http.StatusBadRequest,"VALIDATION_ERROR","必须提供名为 archive 的 ZIP 文件",r)
		return
	}
	budget := h.skills.Limits().MaxSkillArchiveBytes
	var source io.Reader = part
	if budget>0 && budget<math.MaxInt64 { source=io.LimitReader(part,budget+1) }
	raw, readErr := io.ReadAll(source)
	closeErr := part.Close()
	if readErr!=nil || closeErr!=nil {
		h.internal(w,r,"read uploaded Skill archive",errors.Join(readErr,closeErr))
		return
	}
	if budget>0 && int64(len(raw))>budget {
		writeAPIError(w,http.StatusRequestEntityTooLarge,"SKILL_ARCHIVE_TOO_LARGE","ZIP 文件超过当前配置的归档字节预算",r)
		return
	}
	if extra, extraErr := reader.NextPart(); extraErr==nil {
		_ = extra.Close()
		writeAPIError(w,http.StatusBadRequest,"VALIDATION_ERROR","一次请求只能上传一个 archive 文件",r)
		return
	} else if !errors.Is(extraErr,io.EOF) {
		writeAPIError(w,http.StatusBadRequest,"VALIDATION_ERROR","multipart 请求结构无效",r)
		return
	}
	item, err := h.skills.ImportArchive(r.Context(),raw)
	switch {
	case errors.Is(err,skillruntime.ErrSkillInvalid):
		writeAPIError(w,http.StatusBadRequest,"SKILL_VALIDATION_FAILED",err.Error(),r)
	case errors.Is(err,skillruntime.ErrSkillConflict):
		writeAPIError(w,http.StatusConflict,"SKILL_VERSION_CONFLICT","Skill 名称或版本已存在",r)
	case err!=nil:
		h.internal(w,r,"import Skill ZIP archive",err)
	default:
		writeAPIJSON(w,http.StatusCreated,map[string]any{"data":item,"meta":requestMeta(r)})
	}
}

func (h *managedAdminRoutes) listSkillVersionFiles(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,false) { return }
	items,err:=h.skills.ListVersionResources(r.Context(),r.PathValue("skillID"),r.PathValue("versionID"))
	if errors.Is(err,skillruntime.ErrSkillNotFound) {
		writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","Skill 或版本不存在",r)
		return
	}
	if err!=nil { h.internal(w,r,"list immutable Skill resources",err);return }
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *managedAdminRoutes) setSkillEnabled(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,true){return}
	var input struct{Enabled bool `json:"enabled"`}
	if !decodeAuthJSON(w,r,&input){return}
	err:=h.skills.SetEnabled(r.Context(),r.PathValue("skillID"),input.Enabled)
	switch {
	case errors.Is(err,skillruntime.ErrSkillNotFound):
		writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","Skill 不存在",r)
	case errors.Is(err,skillruntime.ErrSkillState):
		writeAPIError(w,http.StatusConflict,"SKILL_STATE_INVALID","Skill 尚未通过校验或不可由此接口启用",r)
	case err!=nil:
		h.internal(w,r,"change managed Skill state",err)
	default:
		writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"id":r.PathValue("skillID"),"enabled":input.Enabled},"meta":requestMeta(r)})
	}
}

func (h *managedAdminRoutes) listSkillVersions(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,false){return}
	items,err:=h.skills.ListVersions(r.Context(),r.PathValue("skillID"))
	if errors.Is(err,skillruntime.ErrSkillNotFound){writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","Skill 不存在",r);return}
	if err!=nil{h.internal(w,r,"list Skill versions",err);return}
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *managedAdminRoutes) setSkillCurrentVersion(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,true){return}
	var input struct{VersionID string `json:"version_id"`}
	if !decodeAuthJSON(w,r,&input){return}
	err:=h.skills.SetCurrentVersion(r.Context(),r.PathValue("skillID"),strings.TrimSpace(input.VersionID))
	switch {
	case errors.Is(err,skillruntime.ErrSkillNotFound):
		writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","Skill 不存在",r)
	case errors.Is(err,skillruntime.ErrSkillState):
		writeAPIError(w,http.StatusConflict,"SKILL_VERSION_INVALID","版本不属于该 Skill、未通过校验或不可回滚",r)
	case err!=nil:
		h.internal(w,r,"switch Skill current version",err)
	default:
		writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"skill_id":r.PathValue("skillID"),"version_id":input.VersionID,"enabled":false},"meta":requestMeta(r)})
	}
}

func (h *managedAdminRoutes) listAgentProfiles(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,false){return}
	items,err:=h.skills.ListAgentProfiles(r.Context())
	if err!=nil{h.internal(w,r,"list Agent Profiles and Skill allowlists",err);return}
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *managedAdminRoutes) setAgentProfileSkills(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,true){return}
	var input struct{AllowedSkills []string `json:"allowed_skills"`}
	if !decodeAuthJSON(w,r,&input){return}
	err:=h.skills.SetAgentProfileSkills(r.Context(),r.PathValue("profileID"),input.AllowedSkills)
	switch {
	case errors.Is(err,skillruntime.ErrSkillNotFound):
		writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","Agent Profile 不存在",r)
	case errors.Is(err,skillruntime.ErrSkillState):
		writeAPIError(w,http.StatusConflict,"SKILL_ALLOWLIST_INVALID",err.Error(),r)
	case err!=nil:
		h.internal(w,r,"update Agent Profile Skill allowlist",err)
	default:
		writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"profile_id":r.PathValue("profileID"),"allowed_skills":input.AllowedSkills},"meta":requestMeta(r)})
	}
}

func (h *managedAdminRoutes) listTools(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,false){return}
	items,err:=h.tools.ListToolInventory(r.Context());if err!=nil{h.internal(w,r,"list managed Tools",err);return}
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *managedAdminRoutes) setToolEnabled(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,true){return}
	var input struct{Enabled bool `json:"enabled"`}
	if !decodeAuthJSON(w,r,&input){return}
	err:=h.tools.SetToolEnabled(r.Context(),r.PathValue("toolID"),input.Enabled)
	if errors.Is(err,toolgateway.ErrToolNotFound){writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","Tool 不存在",r);return}
	if err!=nil{h.internal(w,r,"change Tool enabled state",err);return}
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"id":r.PathValue("toolID"),"enabled":input.Enabled},"meta":requestMeta(r)})
}

func (h *managedAdminRoutes) setToolVersionStatus(w http.ResponseWriter,r *http.Request) {
	if !h.authorize(w,r,true){return}
	var input struct{Status string `json:"status"`}
	if !decodeAuthJSON(w,r,&input){return}
	status:=strings.ToUpper(strings.TrimSpace(input.Status))
	err:=h.tools.SetToolVersionStatus(r.Context(),r.PathValue("versionID"),status)
	switch {
	case errors.Is(err,toolgateway.ErrToolVersionNotFound):
		writeAPIError(w,http.StatusNotFound,"RESOURCE_NOT_FOUND","Tool Version 不存在",r)
	case errors.Is(err,toolgateway.ErrToolStateInvalid):
		writeAPIError(w,http.StatusBadRequest,"VALIDATION_ERROR","Tool Version 状态仅支持 ACTIVE、DISABLED 或 RETIRED",r)
	case err!=nil:
		h.internal(w,r,"change Tool Version state",err)
	default:
		writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"id":r.PathValue("versionID"),"status":status},"meta":requestMeta(r)})
	}
}

func (h *managedAdminRoutes) internal(w http.ResponseWriter,r *http.Request,operation string,err error) {
	h.logger.ErrorContext(r.Context(),operation,slog.String("request_id",r.Header.Get("X-Request-ID")),slog.Any("error",err))
	writeAPIError(w,http.StatusInternalServerError,"INTERNAL_ERROR","服务暂时不可用",r)
}


func (h *managedAdminRoutes) listToolVersions(w http.ResponseWriter, r *http.Request) {
	if !h.authorize(w, r, false) {
		return
	}
	items, err := h.tools.ListToolVersions(r.Context(), r.PathValue("toolID"))
	if errors.Is(err, toolgateway.ErrToolNotFound) {
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "Tool 不存在", r)
		return
	}
	if err != nil {
		h.internal(w, r, "list Tool version history", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}
