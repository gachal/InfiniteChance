// Package apierr writes the admin APIs' uniform JSON error body:
// {"error":{"code":"…","message":"…"}}. Codes are stable machine
// identifiers for clients to branch on; messages are user-facing.
package apierr

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type errorObject struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type body struct {
	Error errorObject `json:"error"`
}

// Write answers with status and the standard error body.
func Write(c *gin.Context, status int, code, message string) {
	c.JSON(status, body{Error: errorObject{Code: code, Message: message}})
}

// WriteHTTP 是 Write 的 net/http 形态,响应体逐字节相同:给挂在 gin 之外
// 的 handler(98 号票 Agent 面的 MCP Streamable HTTP)落同一个错误形状。
func WriteHTTP(w http.ResponseWriter, status int, code, message string) {
	raw, err := json.Marshal(body{Error: errorObject{Code: code, Message: message}})
	if err != nil {
		http.Error(w, `{"error":{"code":"internal_error","message":"服务内部错误,请稍后再试"}}`,
			http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

// Unauthorized answers 401 with the Bearer WWW-Authenticate challenge.
func Unauthorized(c *gin.Context, message string) {
	c.Header("WWW-Authenticate", `Bearer realm="infinitechance-admin"`)
	Write(c, http.StatusUnauthorized, "unauthorized", message)
}

// InvalidRequest answers 400 for a malformed or policy-violating request.
func InvalidRequest(c *gin.Context, message string) {
	Write(c, http.StatusBadRequest, "invalid_request", message)
}

// InvalidCredentials answers 401 without revealing which half was wrong.
func InvalidCredentials(c *gin.Context, message string) {
	Write(c, http.StatusUnauthorized, "invalid_credentials", message)
}

// Conflict answers 409 for a request the current state forbids.
func Conflict(c *gin.Context, code, message string) {
	Write(c, http.StatusConflict, code, message)
}

// Internal answers 500 with a message safe to show users; log the details
// at the call site before calling.
func Internal(c *gin.Context, message string) {
	Write(c, http.StatusInternalServerError, "internal_error", message)
}

// NotFound answers 404 for an id that has no row.
func NotFound(c *gin.Context, message string) {
	Write(c, http.StatusNotFound, "not_found", message)
}

// TooManyRequests answers 429 for a rate-limited request; retryAfter bounds
// the wait and lands in Retry-After.
func TooManyRequests(c *gin.Context, code, message string, retryAfter int) {
	c.Header("Retry-After", strconv.Itoa(retryAfter))
	Write(c, http.StatusTooManyRequests, code, message)
}
