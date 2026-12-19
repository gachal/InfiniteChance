package apikey

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
)

const ctxKeyAPIKey = "apikey.key"

const bearerScheme = "Bearer "

// Relay error codes for the unified OpenAI-shaped 401. Same shape and status
// for every rejection — clients branch on code, never on body quirks.
const (
	CodeMissingAPIKey = "missing_api_key"
	CodeInvalidAPIKey = "invalid_api_key"
	CodeKeyRevoked    = "key_revoked"
	CodeKeyExpired    = "key_expired"
)

// RequireKey guards the relay (/v1) surface: it demands a Bearer API key
// that exists, is neither revoked nor expired, and answers a unified
// OpenAI-shaped 401 otherwise, so SDK clients parse gateway rejections the
// same way they parse vendor ones. On success the validated key rides along
// in the request context (KeyFrom) for billing attribution (ticket 04
// mounts this on the /v1 route group).
func RequireKey(store Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		k, code, err := Authenticate(c.Request.Context(), store, bearerKey(c.Request.Header.Get("Authorization")))
		switch code {
		case CodeMissingAPIKey:
			reject(c, code,
				"You didn't provide an API key. Include it as 'Authorization: Bearer sk-…'.")
			return
		case CodeInvalidAPIKey:
			reject(c, code, "Incorrect API key provided.")
			return
		case CodeKeyRevoked:
			reject(c, code, "This API key has been revoked.")
			return
		case CodeKeyExpired:
			reject(c, code, "This API key has expired.")
			return
		}
		if err != nil {
			apierr.OpenAI(c, http.StatusInternalServerError, "internal_error",
				"server_error", "The gateway hit an internal error while checking the API key.")
			c.Abort()
			return
		}
		c.Set(ctxKeyAPIKey, k)
		c.Next()
	}
}

// Authenticate resolves a presented key to its row and answers the relay's
// rejection code when it must be refused(unknown / revoked / expired);code
// 为空即通过。RequireKey(中转面)与 Agent 面的 RequireScope(98 号票)共用
// 这一份裁决 —— 两个鉴权面对同一把 key 的判断不会分叉,只有错误形状与
// 文案各归各面。存储故障原样上抛,由调用面按自己的形状收尾。
func Authenticate(ctx context.Context, store Store, presented string) (Key, string, error) {
	if presented == "" {
		return Key{}, CodeMissingAPIKey, nil
	}
	k, err := store.ByHash(ctx, Hash(presented))
	if errors.Is(err, ErrKeyNotFound) {
		return Key{}, CodeInvalidAPIKey, nil
	}
	if err != nil {
		return Key{}, "", err
	}
	switch k.Status(time.Now()) {
	case StatusRevoked:
		return Key{}, CodeKeyRevoked, nil
	case StatusExpired:
		return Key{}, CodeKeyExpired, nil
	}
	return k, "", nil
}

// BearerKey extracts the key a request carries in its Authorization header
// (any case for the scheme);空串 = 没带。
func BearerKey(r *http.Request) string {
	return bearerKey(r.Header.Get("Authorization"))
}

// KeyFrom returns the validated key RequireKey stored in the context.
func KeyFrom(c *gin.Context) (Key, bool) {
	key, ok := c.Get(ctxKeyAPIKey)
	typed, _ := key.(Key)
	return typed, ok
}

// reject answers the unified 401 and stops the chain.
func reject(c *gin.Context, code, message string) {
	apierr.OpenAI(c, http.StatusUnauthorized, code, "invalid_request_error", message)
	c.Abort()
}

// bearerKey extracts the key part of an Authorization header, accepting any
// case for the scheme.
func bearerKey(header string) string {
	if len(header) > len(bearerScheme) && strings.EqualFold(header[:len(bearerScheme)], bearerScheme) {
		return strings.TrimSpace(header[len(bearerScheme):])
	}
	return ""
}
