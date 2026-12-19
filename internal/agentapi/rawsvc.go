package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"

	"github.com/gachal/InfiniteChance/internal/apierr"
)

// RawResult 是一次原始透传的原样应答:状态码与应答体都不动 —— 网关的错误
// 体本身就是 OpenAI error object(code 可直接分支),原样带回最有用。
type RawResult struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// Failed 报告网关是否以 4xx / 5xx 应答;传输层据此把工具结果标成错误。
func (r RawResult) Failed() bool { return r.Status >= http.StatusBadRequest }

// RawChatInput 是 raw_chat 的入参:body 原样作为 /v1/chat/completions 的请求体。
type RawChatInput struct {
	Body map[string]any `json:"body" jsonschema:"请求体,原样作为网关 /v1/chat/completions 的 JSON body(model、messages 等字段照 OpenAI 口径)"`
}

// RawImagesInput 是 raw_images 的入参:body 原样作为 /v1/images/generations 的请求体。
type RawImagesInput struct {
	Body map[string]any `json:"body" jsonschema:"请求体,原样作为网关 /v1/images/generations 的 JSON body(model、prompt、size、n 等)"`
}

// RawVideosInput 是 raw_videos 的入参。
type RawVideosInput struct {
	Action string         `json:"action" jsonschema:"动作,三选一:submit 提交生成任务(POST /v1/videos/generations)、get 查询任务(GET /v1/videos/tasks/{id})、cancel 取消任务(POST /v1/videos/tasks/{id}/cancel)"`
	TaskID string         `json:"task_id,omitempty" jsonschema:"get / cancel 用的网关任务 id(vt_…)"`
	Body   map[string]any `json:"body,omitempty" jsonschema:"submit 的请求体,原样作为 /v1/videos/generations 的 JSON body"`
}

// RawAudioInput 是 raw_audio 的入参。
type RawAudioInput struct {
	Action string         `json:"action" jsonschema:"动作,七选一:speech 台词合成(POST /v1/audio/speech)、sfx 音效(POST /v1/audio/sfx)、music_submit 提交配乐或歌曲(POST /v1/audio/music)、music_get 查询音乐任务(GET /v1/audio/music/tasks/{id})、voice_create 创建音色(POST /v1/audio/voices)、voice_get 查询音色部署状态(POST /v1/audio/voices/{id}/query)、voice_delete 删除音色(DELETE /v1/audio/voices/{id})"`
	ID     string         `json:"id,omitempty" jsonschema:"voice_get / voice_delete 用的上游音色 id"`
	Body   map[string]any `json:"body,omitempty" jsonschema:"请求体,原样作为对应端点的 JSON body(voice_get / voice_delete 需带 channel_id)"`
}

var rawIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

func rawBody(body map[string]any, what string) ([]byte, error) {
	if body == nil {
		return nil, apierr.BadRequest(what + " 需要提供 body(JSON 对象)")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, apierr.BadRequest(what + " 的 body 无法编码: " + err.Error())
	}
	return raw, nil
}

func rawID(id, what string) (string, error) {
	if !rawIDRe.MatchString(id) {
		return "", apierr.BadRequest(what + " 需要提供合法的 id(字母、数字、-、_,1–80 个字符)")
	}
	return id, nil
}

func rawAction(got string, allowed ...string) error {
	for _, a := range allowed {
		if got == a {
			return nil
		}
	}
	return apierr.BadRequest("action 必须是 " + joinOr(allowed) + " 之一")
}

func joinOr(items []string) string {
	out := ""
	for i, it := range items {
		if i > 0 {
			out += " / "
		}
		out += it
	}
	return out
}

// RawChat 非流式地直调网关聊天补全。
func (s *Service) RawChat(ctx context.Context, caller Caller, in RawChatInput) (RawResult, error) {
	if in.Body == nil {
		return RawResult{}, apierr.BadRequest("raw_chat 需要提供 body(JSON 对象)")
	}
	// 流式在这里没有意义(工具结果是一整块 JSON):显式要流式的拒绝,其余
	// 一律按非流式送,免得网关回一串 SSE 被当成 JSON。
	if stream, ok := in.Body["stream"].(bool); ok && stream {
		return RawResult{}, apierr.BadRequest("raw_chat 不支持流式:请去掉 stream 或置为 false")
	}
	body := make(map[string]any, len(in.Body)+1)
	for k, v := range in.Body {
		body[k] = v
	}
	body["stream"] = false
	raw, err := rawBody(body, "raw_chat")
	if err != nil {
		return RawResult{}, err
	}
	return s.rawForward(ctx, caller, http.MethodPost, "chat/completions", raw)
}

// RawImages 直调网关文生图(/v1/images/generations)。图生图的 edits 是
// multipart 端点,不在透传里 —— 带参考图的生成走 generate_image。
func (s *Service) RawImages(ctx context.Context, caller Caller, in RawImagesInput) (RawResult, error) {
	raw, err := rawBody(in.Body, "raw_images")
	if err != nil {
		return RawResult{}, err
	}
	return s.rawForward(ctx, caller, http.MethodPost, "images/generations", raw)
}

// RawVideos 直调网关视频任务的提交 / 查询 / 取消三面。
func (s *Service) RawVideos(ctx context.Context, caller Caller, in RawVideosInput) (RawResult, error) {
	switch in.Action {
	case "submit":
		raw, err := rawBody(in.Body, "raw_videos submit")
		if err != nil {
			return RawResult{}, err
		}
		return s.rawForward(ctx, caller, http.MethodPost, "videos/generations", raw)
	case "get":
		id, err := rawID(in.TaskID, "raw_videos get")
		if err != nil {
			return RawResult{}, err
		}
		return s.rawForward(ctx, caller, http.MethodGet, "videos/tasks/"+id, nil)
	case "cancel":
		id, err := rawID(in.TaskID, "raw_videos cancel")
		if err != nil {
			return RawResult{}, err
		}
		return s.rawForward(ctx, caller, http.MethodPost, "videos/tasks/"+id+"/cancel", nil)
	default:
		return RawResult{}, rawAction(in.Action, "submit", "get", "cancel")
	}
}

// RawAudio 直调网关的音频族端点。
func (s *Service) RawAudio(ctx context.Context, caller Caller, in RawAudioInput) (RawResult, error) {
	switch in.Action {
	case "speech":
		return s.rawPost(ctx, caller, "audio/speech", in.Body, "raw_audio speech")
	case "sfx":
		return s.rawPost(ctx, caller, "audio/sfx", in.Body, "raw_audio sfx")
	case "music_submit":
		return s.rawPost(ctx, caller, "audio/music", in.Body, "raw_audio music_submit")
	case "music_get":
		id, err := rawID(in.ID, "raw_audio music_get")
		if err != nil {
			return RawResult{}, err
		}
		return s.rawForward(ctx, caller, http.MethodGet, "audio/music/tasks/"+id, nil)
	case "voice_create":
		return s.rawPost(ctx, caller, "audio/voices", in.Body, "raw_audio voice_create")
	case "voice_get":
		id, err := rawID(in.ID, "raw_audio voice_get")
		if err != nil {
			return RawResult{}, err
		}
		return s.rawPost(ctx, caller, "audio/voices/"+id+"/query", in.Body, "raw_audio voice_get")
	case "voice_delete":
		id, err := rawID(in.ID, "raw_audio voice_delete")
		if err != nil {
			return RawResult{}, err
		}
		raw, err := rawBody(in.Body, "raw_audio voice_delete")
		if err != nil {
			return RawResult{}, err
		}
		return s.rawForward(ctx, caller, http.MethodDelete, "audio/voices/"+id, raw)
	default:
		return RawResult{}, rawAction(in.Action, "speech", "sfx", "music_submit", "music_get",
			"voice_create", "voice_get", "voice_delete")
	}
}

func (s *Service) rawPost(ctx context.Context, caller Caller, path string, body map[string]any, what string) (RawResult, error) {
	raw, err := rawBody(body, what)
	if err != nil {
		return RawResult{}, err
	}
	return s.rawForward(ctx, caller, http.MethodPost, path, raw)
}

// rawForward 是四个 raw_* 的共同出口:带调用方 key、打 agent 来源标记、把
// 网关应答原样包成 RawResult(网关的空应答也包成合法 JSON)。
func (s *Service) rawForward(ctx context.Context, caller Caller, method, path string, body []byte) (RawResult, error) {
	if s.deps.GatewayBaseURL == "" {
		return RawResult{}, errGatewayUnconfigured()
	}
	source := fmt.Sprintf("agent=%d via=raw", caller.Key.ID)
	resp, err := s.raw.forward(ctx, caller.Secret, method, path, source, body, "application/json")
	if err != nil {
		return RawResult{}, err
	}
	payload := json.RawMessage(resp.Body)
	if len(bytes.TrimSpace(payload)) == 0 {
		// 204 一类的空应答:给个对象,调用方不必判空。
		payload = json.RawMessage(`{}`)
	} else if !json.Valid(payload) {
		payload, _ = json.Marshal(map[string]string{"raw": string(payload)})
	}
	return RawResult{Status: resp.Status, Body: payload}, nil
}
