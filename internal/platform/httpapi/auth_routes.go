package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/identity"
)

const (
	sessionCookieName       = "gq_session"
	csrfCookieName          = "gq_csrf"
	captchaBindingCookie    = "gq_captcha_binding"
	captchaBindingCookieTTL = 5 * time.Minute
	maxAuthRequestBytes     = 24 << 10
)

type authRoutes struct {
	service      *auth.Service
	cookieSecure bool
	logger       *slog.Logger
}

type loginRequest struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	CaptchaID     string `json:"captcha_id"`
	CaptchaAnswer string `json:"captcha_answer"`
}

type authUserResponse struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Status   string `json:"status"`
}

type captchaResponse struct {
	CaptchaID string    `json:"captcha_id"`
	ImageURL  string    `json:"image_url"`
	ExpiresAt time.Time `json:"expires_at"`
}

func registerAuthRoutes(
	mux *http.ServeMux,
	service *auth.Service,
	cookieSecure bool,
	logger *slog.Logger,
) {
	if logger == nil {
		logger = slog.Default()
	}
	routes := &authRoutes{service: service, cookieSecure: cookieSecure, logger: logger}
	mux.HandleFunc("GET /api/v1/auth/captcha", routes.createCaptcha)
	mux.HandleFunc("GET /api/v1/auth/captcha/{captchaID}/image", routes.getCaptchaImage)
	mux.HandleFunc("POST /api/v1/auth/login", routes.login)
	mux.HandleFunc("GET /api/v1/auth/session", routes.getSession)
	mux.HandleFunc("POST /api/v1/auth/logout", routes.logout)
}

func (h *authRoutes) createCaptcha(w http.ResponseWriter, r *http.Request) {
	binding, err := h.ensureCaptchaBinding(w, r)
	if err != nil {
		h.writeInternalError(w, r, "create CAPTCHA client binding", err)
		return
	}
	challenge, err := h.service.CreateCaptcha(r.Context(), binding, clientIP(r))
	if errors.Is(err, auth.ErrCaptchaRateLimited) {
		writeAPIError(w, http.StatusTooManyRequests, "AUTH_RATE_LIMITED", "验证码请求过于频繁，请稍后再试", r)
		return
	}
	if err != nil {
		h.writeInternalError(w, r, "create CAPTCHA challenge", err)
		return
	}

	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": captchaResponse{
			CaptchaID: challenge.ID,
			ImageURL:  challenge.ImageURL,
			ExpiresAt: challenge.ExpiresAt,
		},
		"meta": requestMeta(r),
	})
}

func (h *authRoutes) getCaptchaImage(w http.ResponseWriter, r *http.Request) {
	bindingCookie, err := r.Cookie(captchaBindingCookie)
	if err != nil || bindingCookie.Value == "" || len(bindingCookie.Value) > 128 {
		http.NotFound(w, r)
		return
	}
	imagePNG, err := h.service.GetCaptchaImage(r.Context(), r.PathValue("captchaID"), bindingCookie.Value)
	if err != nil {
		h.writeInternalError(w, r, "load CAPTCHA image", err)
		return
	}
	if len(imagePNG) == 0 {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(imagePNG)))
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(imagePNG)
}

func (h *authRoutes) login(w http.ResponseWriter, r *http.Request) {
	var input loginRequest
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	bindingCookie, err := r.Cookie(captchaBindingCookie)
	if err != nil || bindingCookie.Value == "" || len(bindingCookie.Value) > 128 {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_CAPTCHA_INVALID", "用户名、密码或图形验证码错误", r)
		return
	}
	if strings.TrimSpace(input.Username) == "" || input.Password == "" ||
		strings.TrimSpace(input.CaptchaID) == "" || strings.TrimSpace(input.CaptchaAnswer) == "" {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "请完整填写登录信息和图形验证码", r)
		return
	}

	userAgent := r.UserAgent()
	if len(userAgent) > 512 {
		userAgent = userAgent[:512]
	}
	result, err := h.service.Login(r.Context(), auth.LoginInput{
		Username:      input.Username,
		Password:      input.Password,
		CaptchaID:     input.CaptchaID,
		CaptchaAnswer: input.CaptchaAnswer,
		ClientBinding: bindingCookie.Value,
		IPAddress:     clientIP(r),
		UserAgent:     userAgent,
		RequestID:     r.Header.Get("X-Request-ID"),
	})
	if errors.Is(err, auth.ErrLoginRateLimited) {
		writeAPIError(w, http.StatusTooManyRequests, "AUTH_RATE_LIMITED", "登录尝试过于频繁，请稍后再试", r)
		return
	}
	if errors.Is(err, auth.ErrLoginRejected) {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS", "用户名、密码或图形验证码错误", r)
		return
	}
	if err != nil {
		h.writeInternalError(w, r, "authenticate login request", err)
		return
	}

	h.setSessionCookie(w, result.SessionToken, result.ExpiresAt)
	h.setCSRFCookie(w, result.CSRFToken, result.ExpiresAt)
	http.SetCookie(w, h.expiredCookie(captchaBindingCookie, "/api/v1/auth", true))
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]authUserResponse{
			"user": {
				ID:       result.User.ID,
				Username: result.User.Username,
				Status:   result.User.Status,
			},
		},
		"meta": requestMeta(r),
	})
}

func (h *authRoutes) getSession(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_SESSION_EXPIRED", "登录状态已失效，请重新登录", r)
		return
	}
	record, err := h.service.AuthenticateSession(r.Context(), cookie.Value)
	if err != nil {
		h.writeInternalError(w, r, "authenticate session", err)
		return
	}
	if record == nil {
		http.SetCookie(w, h.expiredCookie(sessionCookieName, "/", true))
		http.SetCookie(w, h.expiredCookie(csrfCookieName, "/", false))
		writeAPIError(w, http.StatusUnauthorized, "AUTH_SESSION_EXPIRED", "登录状态已失效，请重新登录", r)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]authUserResponse{
			"user": {
				ID:       record.UserID,
				Username: record.Username,
				Status:   record.Status,
			},
		},
		"meta": requestMeta(r),
	})
}

func (h *authRoutes) logout(w http.ResponseWriter, r *http.Request) {
	sessionCookie, err := r.Cookie(sessionCookieName)
	if err != nil || sessionCookie.Value == "" {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_SESSION_EXPIRED", "登录状态已失效，请重新登录", r)
		return
	}
	record, err := h.service.AuthenticateSession(r.Context(), sessionCookie.Value)
	if err != nil {
		h.writeInternalError(w, r, "authenticate session for logout", err)
		return
	}
	if record == nil {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_SESSION_EXPIRED", "登录状态已失效，请重新登录", r)
		return
	}
	csrfCookie, cookieErr := r.Cookie(csrfCookieName)
	csrfHeader := r.Header.Get("X-CSRF-Token")
	if cookieErr != nil || !h.service.VerifyCSRF(record, csrfCookie.Value, csrfHeader) {
		writeAPIError(w, http.StatusForbidden, "CSRF_VALIDATION_FAILED", "请求安全校验失败，请刷新页面后重试", r)
		return
	}
	if err := h.service.Logout(r.Context(), record.ID); err != nil {
		h.writeInternalError(w, r, "revoke authentication session", err)
		return
	}

	http.SetCookie(w, h.expiredCookie(sessionCookieName, "/", true))
	http.SetCookie(w, h.expiredCookie(csrfCookieName, "/", false))
	http.SetCookie(w, h.expiredCookie(captchaBindingCookie, "/api/v1/auth", true))
	w.WriteHeader(http.StatusNoContent)
}

func (h *authRoutes) ensureCaptchaBinding(w http.ResponseWriter, r *http.Request) (string, error) {
	cookie, err := r.Cookie(captchaBindingCookie)
	if err == nil && cookie.Value != "" && len(cookie.Value) <= 128 {
		return cookie.Value, nil
	}
	token, err := identity.NewOpaqueToken(32)
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     captchaBindingCookie,
		Value:    token,
		Path:     "/api/v1/auth",
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(captchaBindingCookieTTL),
		MaxAge:   int(captchaBindingCookieTTL.Seconds()),
	})
	return token, nil
}

func (h *authRoutes) setSessionCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
		MaxAge:   max(1, int(time.Until(expiresAt).Seconds())),
	})
}

func (h *authRoutes) setCSRFCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: false,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
		MaxAge:   max(1, int(time.Until(expiresAt).Seconds())),
	})
}

func (h *authRoutes) expiredCookie(name, path string, httpOnly bool) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		HttpOnly: httpOnly,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(1, 0),
		MaxAge:   -1,
	}
}

func (h *authRoutes) writeInternalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	h.logger.ErrorContext(r.Context(), operation,
		slog.String("request_id", r.Header.Get("X-Request-ID")),
		slog.Any("error", err),
	)
	writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务暂时不可用，请稍后重试", r)
}

func decodeAuthJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeAPIError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "请求必须使用 JSON 格式", r)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST_BODY", "请求内容无效", r)
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST_BODY", "请求内容无效", r)
		return false
	}
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		if net.ParseIP(r.RemoteAddr) != nil {
			return r.RemoteAddr
		}
		return ""
	}
	if net.ParseIP(host) == nil {
		return ""
	}
	return host
}

func requestMeta(r *http.Request) map[string]string {
	return map[string]string{"request_id": r.Header.Get("X-Request-ID")}
}

func writeAPIJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeAPIError(w http.ResponseWriter, status int, code, message string, r *http.Request) {
	writeAPIJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
		"meta": requestMeta(r),
	})
}
