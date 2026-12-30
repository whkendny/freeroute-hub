// Package apix defines the cross-stack response envelope and stable error codes (总纲 §8.1/§8.3).
package apix

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
)

// Error codes. The first six are frozen by 总纲 §8.3; the rest are controlled extensions.
const (
	InstanceNotFound    = "INSTANCE_NOT_FOUND"
	InstanceUnreachable = "INSTANCE_UNREACHABLE"
	ProxyAuthFailed     = "PROXY_AUTH_FAILED"
	AdminAuthRequired   = "ADMIN_AUTH_REQUIRED"
	CredentialRequired  = "CREDENTIAL_REQUIRED"
	ConfigInvalid       = "CONFIG_INVALID"

	PermissionDenied  = "PERMISSION_DENIED"
	NotFound          = "NOT_FOUND"
	BadRequest        = "BAD_REQUEST"
	ComboFrozen       = "COMBO_FROZEN"
	ComboConflict     = "COMBO_CONFLICT"
	EndpointIsolated  = "ENDPOINT_ISOLATED"
	UpstreamExhausted = "UPSTREAM_EXHAUSTED"
	InternalError     = "INTERNAL_ERROR"
)

type DataResponse struct {
	OK   bool `json:"ok"`
	Data any  `json:"data"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ErrorResponse struct {
	OK    bool      `json:"ok"`
	Error ErrorBody `json:"error"`
}

// AppError carries a stable code and HTTP status; Detail is logged but never returned to clients.
type AppError struct {
	Code    string
	Message string
	Status  int
	Detail  error
}

func (e *AppError) Error() string {
	if e.Detail != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Detail)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error { return e.Detail }

func NewError(code, message string, status int) *AppError {
	return &AppError{Code: code, Message: message, Status: status}
}

func WrapError(code, message string, status int, err error) *AppError {
	return &AppError{Code: code, Message: message, Status: status, Detail: err}
}

func AsAppError(err error) *AppError {
	var ae *AppError
	if errors.As(err, &ae) {
		return ae
	}
	return nil
}

func WriteJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(DataResponse{OK: true, Data: data})
}

func WriteError(w http.ResponseWriter, err error) {
	ae := AsAppError(err)
	if ae == nil {
		log.Printf("internal error (sanitized for client): %v", err)
		ae = NewError(InternalError, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
	}
	if ae.Detail != nil {
		log.Printf("request failed [%s]: %v", ae.Code, ae.Detail)
	}
	status := ae.Status
	if status == 0 {
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{
		OK:    false,
		Error: ErrorBody{Code: ae.Code, Message: ae.Message},
	})
}

const maxBodyBytes = 1 << 20 // 1 MiB

func DecodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return NewError(BadRequest, "请求体不能为空", http.StatusBadRequest)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return WrapError(BadRequest, "请求体读取失败", http.StatusBadRequest, err)
	}
	if len(body) > maxBodyBytes {
		return NewError(BadRequest, "请求体过大", http.StatusBadRequest)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return WrapError(ConfigInvalid, "JSON 格式无效", http.StatusBadRequest, err)
	}
	return nil
}

// RecoverMiddleware guarantees no stack trace leaks on 500 (总纲 §8.4).
func RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("panic recovered [%s %s]: %v", r.Method, r.URL.Path, p)
				WriteError(w, NewError(InternalError, "服务暂时不可用，请稍后重试", http.StatusInternalServerError))
			}
		}()
		next.ServeHTTP(w, r)
	})
}
