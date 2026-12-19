// Package agentapi 是画布服务的第四类路由面「Agent 面」(98 号票,ADR 0009):
// 把画布的生成能力开放给外部 agent。能力核心只写一份(Service),REST
// (/agent/v1)与 MCP(/mcp)是它的两个传输层 —— 入参结构体、错误码、任务
// 视图同源,新增能力只写一次。
//
// 鉴权 = API key + agent 作用域(RequireScope):key 有效且 agent_enabled。
// 计费 = 调用方 key 付费:任务行记 payer_key_id,worker 经 canvastask.Payers
// 取调用方凭据上送网关,预扣/结算/退款全记在调用方额度上。
package agentapi

import (
	"context"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/apikey"
)

// CodeAgentScopeRequired 是本面专属的拒绝码:key 本身没问题,但没有开通
// Agent 面。前四个拒绝码(missing_api_key / invalid_api_key / key_revoked /
// key_expired)与中转面 RequireKey 同名同义 —— 两个面对同一把 key 的判断
// 共用 apikey.Authenticate 这一份裁决,只有错误形状与文案各归各面。
const CodeAgentScopeRequired = "agent_scope_required"

// Caller 是通过 Agent 面鉴权的调用方。Key 是库里的行(计费归属与审计用);
// Secret 是这次请求出示的明文 key —— 只活在请求与任务的生命周期内,用来
// 给网关调用换凭据,不落盘、不进日志、不出现在任何响应里。
type Caller struct {
	Key    apikey.Key
	Secret string
}

// authenticate 解析并裁决一枚出示的 key:先过 key 本身(存在 / 未吊销 /
// 未过期),再看 agent 作用域。错误一律是 *apierr.Error。
func authenticate(ctx context.Context, store apikey.Store, presented string) (Caller, error) {
	k, code, err := apikey.Authenticate(ctx, store, presented)
	if err != nil {
		log.Printf("agentapi: authenticate: %v", err)
		return Caller{}, apierr.InternalErr("服务内部错误,请稍后再试")
	}
	switch code {
	case apikey.CodeMissingAPIKey:
		return Caller{}, apierr.New(http.StatusUnauthorized, code,
			"未提供 API key,请用请求头 Authorization: Bearer sk-…")
	case apikey.CodeInvalidAPIKey:
		return Caller{}, apierr.New(http.StatusUnauthorized, code, "API key 不正确")
	case apikey.CodeKeyRevoked:
		return Caller{}, apierr.New(http.StatusUnauthorized, code, "这把 API key 已被吊销")
	case apikey.CodeKeyExpired:
		return Caller{}, apierr.New(http.StatusUnauthorized, code, "这把 API key 已过期")
	}
	if !k.AgentEnabled {
		return Caller{}, apierr.New(http.StatusForbidden, CodeAgentScopeRequired,
			"这把 API key 未开通 Agent 面,请在管理台 key 页打开「允许 agent 面」")
	}
	return Caller{Key: k, Secret: presented}, nil
}

const ctxKeyCaller = "agentapi.caller"

type callerCtxKey struct{}

// RequireScope 是 Agent 面路由组的 gin 中间件:Authorization: Bearer sk-…
// → key 有效 → agent_enabled。拒绝走管理面同款错误形状 {"error":{code,
// message}}(本面不是中转面,不借 OpenAI error object)。
func RequireScope(store apikey.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		caller, err := authenticate(c.Request.Context(), store, apikey.BearerKey(c.Request))
		if err != nil {
			apierr.Respond(c, err)
			c.Abort()
			return
		}
		c.Set(ctxKeyCaller, caller)
		c.Next()
	}
}

// CallerFrom returns the caller RequireScope stored in the context.
func CallerFrom(c *gin.Context) (Caller, bool) {
	v, ok := c.Get(ctxKeyCaller)
	caller, ok2 := v.(Caller)
	return caller, ok && ok2
}

type requestCtxKey struct{}

// withCaller 把调用方与「它所属的 HTTP 请求」的上下文一起放进 request
// context,供挂在 gin 之外的 http.Handler(MCP 的 Streamable HTTP handler)
// 读取:工具处理器从 SDK 拿到的上下文未必系在这个请求上(见 mcp.go 的
// addTool),请求上下文要另外带。
func withCaller(r *http.Request, caller Caller) *http.Request {
	ctx := context.WithValue(r.Context(), requestCtxKey{}, r.Context())
	return r.WithContext(context.WithValue(ctx, callerCtxKey{}, caller))
}

// callerFromContext 取回 withCaller 放进来的调用方。
func callerFromContext(ctx context.Context) (Caller, bool) {
	caller, ok := ctx.Value(callerCtxKey{}).(Caller)
	return caller, ok
}

// requestContextFromContext 取回 withCaller 带上的 HTTP 请求上下文。
func requestContextFromContext(ctx context.Context) (context.Context, bool) {
	reqCtx, ok := ctx.Value(requestCtxKey{}).(context.Context)
	return reqCtx, ok
}
