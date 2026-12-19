package agentapi

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/promptgen"
)

// TextScope 是提示词类调用的作用域:给了 canvas_id 就以画布为准(IP 归属
// 读画布),否则是无画布作用域 —— 要注入角色设定就得自己给 ip_id。
// 两者同给时以 canvas_id 为准。
type TextScope struct {
	CanvasID int64 `json:"canvas_id"`
	IPID     int64 `json:"ip_id"`
}

func (s *Service) textScope(ctx context.Context, in TextScope) (promptgen.Scope, error) {
	if in.CanvasID > 0 {
		if s.deps.Canvases == nil {
			return promptgen.Scope{}, failStore("text scope", errors.New("canvas store not wired"))
		}
		cv, err := s.deps.Canvases.Get(ctx, in.CanvasID)
		switch {
		case errors.Is(err, canvas.ErrNotFound):
			return promptgen.Scope{}, notFoundCanvas()
		case err != nil:
			return promptgen.Scope{}, failStore("load canvas", err)
		}
		return promptgen.Scope{CanvasID: cv.ID, IPID: cv.IPID}, nil
	}
	return promptgen.Scope{IPID: in.IPID}, nil
}

// callerChat 给调用方造一把提示词类的网关 client:带调用方自己的 key(这
// 次聊天记在调用方额度上),并把来源标记改写成 agent=<keyID> … via=agent,
// 用量审计里能与界面流量(canvas=<id> gen=prompt)分开看;尾段 via=agent
// 与任务、原始透传(via=raw)同款,审计筛 via=agent 一网打尽。
func (s *Service) callerChat(caller Caller) (promptgen.Gateway, error) {
	if s.deps.GatewayBaseURL == "" {
		return nil, errGatewayUnconfigured()
	}
	return &markedGateway{inner: promptgen.NewClient(s.deps.GatewayBaseURL, caller.Secret), keyID: caller.Key.ID}, nil
}

// markedGateway 是 promptgen.Gateway 的来源标记装饰器:只改写请求里的
// Source,其余原样转交内层 client。
type markedGateway struct {
	inner promptgen.Gateway
	keyID int64
}

func agentSource(keyID int64, base string) string {
	mark := fmt.Sprintf("agent=%d", keyID)
	if base != "" {
		mark += " " + base
	}
	return mark + " via=agent"
}

func (g *markedGateway) GenerateChat(ctx context.Context, req promptgen.ChatRequest) (promptgen.ChatResult, error) {
	req.Source = agentSource(g.keyID, req.Source)
	return g.inner.GenerateChat(ctx, req)
}

func (g *markedGateway) StreamChat(ctx context.Context, req promptgen.ChatRequest, onDelta func(string)) error {
	req.Source = agentSource(g.keyID, req.Source)
	return g.inner.StreamChat(ctx, req, onDelta)
}

func (g *markedGateway) StreamChatTurn(ctx context.Context, req promptgen.ChatRequest, onDelta func(string)) (promptgen.StreamTurn, error) {
	req.Source = agentSource(g.keyID, req.Source)
	return g.inner.StreamChatTurn(ctx, req, onDelta)
}

// GeneratePrompt 按技能模板生成提示词(与画布 Agent 节点同一条链:角色设定
// 注入、历史轮、媒体附件都可用),同步返回文本。
func (s *Service) GeneratePrompt(ctx context.Context, caller Caller, scope TextScope, in promptgen.GenerateInput) (promptgen.GenerateResult, error) {
	if s.deps.PromptAPI == nil {
		return promptgen.GenerateResult{}, failStore("generate prompt", errors.New("prompt host not wired"))
	}
	sc, err := s.textScope(ctx, scope)
	if err != nil {
		return promptgen.GenerateResult{}, err
	}
	gw, err := s.callerChat(caller)
	if err != nil {
		return promptgen.GenerateResult{}, err
	}
	sc.NodeID = strings.TrimSpace(in.NodeID)
	return s.deps.PromptAPI.GenerateText(ctx, gw, sc, in)
}

// ReversePrompt 从一段视频反推提示词。
func (s *Service) ReversePrompt(ctx context.Context, caller Caller, scope TextScope, in promptgen.ReverseInput) (string, error) {
	return s.textCall(ctx, caller, scope, in.NodeID, "reverse prompt", func(ctx context.Context, gw promptgen.Gateway, sc promptgen.Scope) (string, error) {
		return s.deps.PromptAPI.ReverseText(ctx, gw, sc, in)
	})
}

// AnalyzeMedia 分析一段图片或视频并给出文字描述。
func (s *Service) AnalyzeMedia(ctx context.Context, caller Caller, scope TextScope, in promptgen.AnalyzeInput) (string, error) {
	return s.textCall(ctx, caller, scope, in.NodeID, "analyze media", func(ctx context.Context, gw promptgen.Gateway, sc promptgen.Scope) (string, error) {
		return s.deps.PromptAPI.AnalyzeText(ctx, gw, sc, in)
	})
}

// TranslateLyrics 把外文歌词译成中文(翻唱 / 同曲换词的前置步骤)。
func (s *Service) TranslateLyrics(ctx context.Context, caller Caller, in promptgen.TranslateInput) (string, error) {
	return s.textCall(ctx, caller, TextScope{}, "", "translate lyrics", func(ctx context.Context, gw promptgen.Gateway, sc promptgen.Scope) (string, error) {
		return s.deps.PromptAPI.TranslateText(ctx, gw, sc, in)
	})
}

// textCall 是四个提示词工具共用的三步:作用域 → 调用方 client → 核心函数。
func (s *Service) textCall(ctx context.Context, caller Caller, scope TextScope, nodeID, action string,
	call func(context.Context, promptgen.Gateway, promptgen.Scope) (string, error),
) (string, error) {
	if s.deps.PromptAPI == nil {
		return "", failStore(action, errors.New("prompt host not wired"))
	}
	sc, err := s.textScope(ctx, scope)
	if err != nil {
		return "", err
	}
	sc.NodeID = strings.TrimSpace(nodeID)
	gw, err := s.callerChat(caller)
	if err != nil {
		return "", err
	}
	return call(ctx, gw, sc)
}
