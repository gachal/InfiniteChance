package apierr

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Error 是可返回的统一错误形状(98 号票):脱离 gin.Context 的服务函数
// (canvastask.Submit、promptgen.GenerateText 这类被 JWT 面与 Agent 面
// 共用的核心)用它把「状态码 + code + 文案」带回传输层,由 Respond 落成
// 与各 gin 助手逐字节相同的响应。Status / Code 与对应助手同值。
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// New 构造任意状态码的 Error。
func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// BadRequest 对应 InvalidRequest(400 invalid_request)。
func BadRequest(message string) *Error {
	return New(http.StatusBadRequest, "invalid_request", message)
}

// NotFoundErr 对应 NotFound(404 not_found)。
func NotFoundErr(message string) *Error {
	return New(http.StatusNotFound, "not_found", message)
}

// ConflictErr 对应 Conflict(409,自定义 code)。
func ConflictErr(code, message string) *Error {
	return New(http.StatusConflict, code, message)
}

// ForbiddenErr 对应 403 + 自定义 code。
func ForbiddenErr(code, message string) *Error {
	return New(http.StatusForbidden, code, message)
}

// Unavailable 是 503 + 自定义 code(gateway_unconfigured 一类装配态拒绝)。
func Unavailable(code, message string) *Error {
	return New(http.StatusServiceUnavailable, code, message)
}

// InternalErr 对应 Internal(500 internal_error)。
func InternalErr(message string) *Error {
	return New(http.StatusInternalServerError, "internal_error", message)
}

// Respond 把服务函数带回的错误落成响应:*Error(含被包装的)按其字段写,
// nil 不写,其余错误按 500 收尾(调用方应先记录日志)。报告是否写了响应。
func Respond(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	var e *Error
	if errors.As(err, &e) {
		Write(c, e.Status, e.Code, e.Message)
		return true
	}
	Internal(c, "服务内部错误,请稍后再试")
	return true
}

// RespondHTTP 是 Respond 的 net/http 形态(挂在 gin 之外的 handler 用):
// 裁决与 Respond 同一份,只是落到 http.ResponseWriter。
func RespondHTTP(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	var e *Error
	if errors.As(err, &e) {
		WriteHTTP(w, e.Status, e.Code, e.Message)
		return true
	}
	WriteHTTP(w, http.StatusInternalServerError, "internal_error", "服务内部错误,请稍后再试")
	return true
}
