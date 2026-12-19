package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/apikey"
)

// MCPPath 是 MCP 端点的挂载路径;经 canvas-web 的 nginx 反代时是 /api/mcp。
// 传输是 Streamable HTTP 的无状态形态:每个 POST 自成一次会话(不回
// Mcp-Session-Id),应答一律 application/json,GET / DELETE 回 405。请求须带
// Content-Type: application/json,且 Accept 同时含 application/json 与
// text/event-stream(协议对 Streamable 传输的硬性要求,由 SDK 校验)。
const MCPPath = "/mcp"

const (
	mcpServerName    = "infinitechance-canvas"
	mcpServerTitle   = "InfiniteChance 画布生成能力"
	mcpServerVersion = "1.0.0"
)

// mcpInstructions 是服务端对 agent 的开场说明(initialize 时下发)。
const mcpInstructions = `这是 InfiniteChance 画布服务的生成能力面(文生图、全景、视频、配乐 / 歌曲 / 翻唱 / 同曲换词、音效、台词合成、音色创建、角色设定图,以及提示词生成 / 视频反推 / 媒体分析 / 歌词翻译)。

推荐流程:
1. 开工前先调 list_capabilities 一次:每类可用的模型名、单价、入参上限与使用要点都在里面。模型名必须取自它,未配价的模型会被拒绝。
2. 要把产物落到画布节点时,先 list_canvases / read_canvas 挑 canvas_id;不给 canvas_id 的产物只进素材库。
3. 生成类调用都返回任务 {task_id, kind, status, …}。status 为 queued / running 时用 get_task(task_id, wait_seconds) 等待。本端点每个请求自成一次会话,长等容易被客户端超时打断,wait_seconds 建议 ≤ 60;到点没完会带着 task_id 回来,任务照常在跑,再调 get_task 即可,不要重复提交。
4. 产物在 task.asset:{id, ref, url}。ref 可直接回填任何工具的参考输入(image_refs / refs[].url / audio_ref / sample_ref),url 可直接下载。
5. 工具失败时返回 isError 结果,文本是 {"error":{"code","message"}}:invalid_request / not_found 按提示改参数;model_not_priced 换 list_capabilities 里的模型;task_not_retryable / task_not_cancelable 是任务状态不允许;gateway_unconfigured / gateway_unreachable 找管理员。
6. 所有费用记在调用方 key 的额度上。参考媒体不要内联 base64,给 http(s) 地址或 asset.ref。画布服务重启会中断在途的异步任务(任务转 failed 并带 remote_task_id),重新提交即可。`

// MountMCP 把 Agent 面的 MCP 传输挂到 r(全方法挂载:无状态形态下 GET /
// DELETE 由 SDK 回 405)。
func MountMCP(r gin.IRouter, svc *Service) {
	r.Any(MCPPath, gin.WrapH(svc.MCPHandler()))
}

// MCPHandler 是 /mcp 的 http.Handler:鉴权在进 SDK 之前做(同一份
// authenticate,拒绝体与 REST 同形),通过后把调用方放进 request context
// —— SDK 的无状态会话就是用这个 request context 连的,工具处理器从里面
// 取回调用方。服务实例全局一个,工具表启动时注册一次。
func (s *Service) MCPHandler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: mcpServerName, Title: mcpServerTitle, Version: mcpServerVersion},
		&mcp.ServerOptions{Instructions: mcpInstructions})
	registerTools(server, s)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{
			Stateless:                    true,
			JSONResponse:                 true,
			MaxRequestBodyBytes:          rawMaxBody, // 原始透传的 body 可能带 base64 图片
			PropagateRequestCancellation: true,
		})
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		caller, err := authenticate(req.Context(), s.deps.Keys, apikey.BearerKey(req))
		if err != nil {
			apierr.RespondHTTP(w, err)
			return
		}
		handler.ServeHTTP(w, withCaller(req, caller))
	})
}

// toolBody 是一个工具处理器:入参已由 SDK 按结构体解析并校验,这里补上
// 执行期的三样(ctx / Service / 调用方)。
func addTool[In any](s *mcp.Server, svc *Service, name, description string,
	run func(context.Context, *Service, Caller, In) (any, error),
) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: description},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			caller, ok := callerFromContext(ctx)
			if !ok {
				// 挂载点漏了鉴权包装才会走到这里:宁可让工具全失败。
				return nil, nil, errors.New(`{"error":{"code":"unauthorized","message":"Agent 面未鉴权"}}`)
			}
			// SDK 只对 2026-07-28 起的协议版把处理器上下文系在 HTTP 请求上
			// (更早的协议里一次 POST 只是长会话里的一跳);而现在的主流客户
			// 端协商的都更早,调用方断开后 wait_seconds 的等待会空转到点。
			// 这里自己接上:HTTP 请求上下文结束(应答写完或客户端断开)即取消
			// 处理器上下文,等待如实收尾。
			if reqCtx, ok := requestContextFromContext(ctx); ok {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				defer cancel()
				if stop := context.AfterFunc(reqCtx, cancel); stop != nil {
					defer stop()
				}
			}
			out, err := run(ctx, svc, caller, in)
			if err != nil {
				// 业务错误不是协议错误:落成 IsError 结果,文本与 REST 的错误体
				// 同形,agent 能按 code 分支。
				return nil, nil, errors.New(errorJSON(err))
			}
			if text, ok := out.(TextResult); ok {
				// 纯文本结果同时给一份不带 JSON 转义的正文,模型直接读。
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text.Text}}}, text, nil
			}
			return nil, out, nil
		})
}

// toolErrBody 与 apierr 的错误体同形(那边未导出,这里照形声明)。
type toolErrBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func errorJSON(err error) string {
	var e *apierr.Error
	if !errors.As(err, &e) {
		e = apierr.InternalErr("服务内部错误,请稍后再试")
	}
	var body toolErrBody
	body.Error.Code, body.Error.Message = e.Code, e.Message
	raw, _ := json.Marshal(body)
	return string(raw)
}

// listOf 把列表结果包成 {key: […]}:structuredContent 用对象而不是裸数组
// (部分客户端只认对象形态;REST 侧直接回数组)。
func listOf[T any](key string, v []T) map[string]any {
	if v == nil {
		v = []T{}
	}
	return map[string]any{key: v}
}

// countOr 解引用一个可选计数参数。
func countOr(v *int, def int) int {
	if v == nil {
		return def
	}
	return *v
}

// registerTools 注册全部工具。入参结构体与 REST 同源(input.go):SDK 从类型
// 推导 inputSchema,字段说明取自 jsonschema 标签,必填 = json 标签不带
// omitempty;枚举取值与业务裁决仍在 Service。
func registerTools(s *mcp.Server, svc *Service) {
	addTool(s, svc, "list_capabilities", "列出全部生成能力:每类的可用模型名与单价、入参上限、使用要点。开工前先调它一次,模型名必须取自这里。",
		func(ctx context.Context, svc *Service, _ Caller, _ struct{}) (any, error) {
			return svc.Capabilities(ctx)
		})
	addTool(s, svc, "list_canvases", "列出画布(id、名称、所属 IP、更新时间)——给 canvas_id 挑落点。",
		func(ctx context.Context, svc *Service, c Caller, _ struct{}) (any, error) {
			list, err := svc.ListCanvases(ctx)
			return listOf("canvases", list), err
		})
	addTool(s, svc, "read_canvas", "读一张画布的结构:节点清单(id、类型、位置、摘要)与连线。绑定已有节点前用它查 node_id。",
		func(ctx context.Context, svc *Service, c Caller, in ReadCanvasInput) (any, error) {
			return svc.ReadCanvas(ctx, in.CanvasID)
		})
	addTool(s, svc, "list_ip_assets", "列 IP 企划的画面风格、角色(带造型变体)、场景与道具;generate_character_sheets 用的 character_id / variant_id 在这里。",
		func(ctx context.Context, svc *Service, c Caller, in ListIPAssetsInput) (any, error) {
			ips, err := svc.ListIPAssets(ctx, ipIDOf(in.IPID))
			return listOf("ips", ips), err
		})
	addTool(s, svc, "list_voices", "列音色台账;generate_speech 用其中 status 为 OK 的 id 作 voice_ledger_id。",
		func(ctx context.Context, svc *Service, c Caller, _ struct{}) (any, error) {
			voices, err := svc.ListVoices(ctx)
			return listOf("voices", voices), err
		})
	addTool(s, svc, "list_assets", "列素材库(新到旧):自己生成的自由任务产物也在其中;asset.ref 可回填任何工具的参考输入。",
		func(ctx context.Context, svc *Service, c Caller, in ListAssetsInput) (any, error) {
			rows, err := svc.ListAssets(ctx, AssetFilter{Kind: in.Kind, CanvasID: ipIDOf(in.CanvasID),
				Limit: countOr(in.Limit, assetListDefault), Offset: countOr(in.Offset, 0)})
			return listOf("assets", rows), err
		})

	addTool(s, svc, "generate_image", "文生图 / 图生图:给 image_refs 即图生图(参考图至多 9 张)。",
		func(ctx context.Context, svc *Service, c Caller, in ImageInput) (any, error) {
			return svc.GenerateImage(ctx, c, in)
		})
	addTool(s, svc, "generate_panorama", "全景生图:拿一张源图生成 360° 全景图(源图恰好 1 张)。",
		func(ctx context.Context, svc *Service, c Caller, in PanoramaInput) (any, error) {
			return svc.GeneratePanorama(ctx, c, in)
		})
	addTool(s, svc, "generate_video", "视频生成:文生视频,或带结构化参考的首帧 / 尾帧 / 参考图 / 参考视频 / 参考音频。",
		func(ctx context.Context, svc *Service, c Caller, in VideoInput) (any, error) {
			return svc.GenerateVideo(ctx, c, in)
		})
	addTool(s, svc, "generate_music", "音乐生成,四种形态:纯配乐 / 带人声歌曲(lyrics + instrumental=false)/ 翻唱(audio_ref)/ 同曲换词(audio_ref + lyrics,风格 prompt 可留空;cover_strength 可选)。",
		func(ctx context.Context, svc *Service, c Caller, in MusicInput) (any, error) {
			return svc.GenerateMusic(ctx, c, in)
		})
	addTool(s, svc, "generate_sfx", "音效生成(1–30 秒)。",
		func(ctx context.Context, svc *Service, c Caller, in SfxInput) (any, error) {
			return svc.GenerateSfx(ctx, c, in)
		})
	addTool(s, svc, "generate_speech", "台词合成:用一柄已就绪的音色把文字读出来。",
		func(ctx context.Context, svc *Service, c Caller, in SpeechInput) (any, error) {
			return svc.GenerateSpeech(ctx, c, in)
		})
	addTool(s, svc, "create_voice", "创建音色(design 用文字描述设计 / clone 用一段样本克隆)。成功后 task.voice_ledger_id 就是 generate_speech 用的音色 id。",
		func(ctx context.Context, svc *Service, c Caller, in VoiceForm) (any, error) {
			return svc.CreateVoice(ctx, c, in)
		})
	addTool(s, svc, "generate_character_sheets", "成套生成角色设定图(三视图 / 多视图 / 表情集 / 色板 / 光照色板 / 姿态):prompt 由服务端按角色事实与 IP 风格段拼装,每个类型一个任务。",
		func(ctx context.Context, svc *Service, c Caller, in CharacterSheetsInput) (any, error) {
			tasks, err := svc.GenerateCharacterSheets(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return SheetsResult{Tasks: tasks}, err
		})

	addTool(s, svc, "generate_prompt", "按技能模板生成提示词(与画布的提示词生成节点同一条链):可带对话历史、媒体附件与角色设定注入。",
		func(ctx context.Context, svc *Service, c Caller, in GeneratePromptInput) (any, error) {
			core, err := in.core()
			if err != nil {
				return nil, failStore("decode prompt request", err)
			}
			return svc.GeneratePrompt(ctx, c, in.TextScope, core)
		})
	addTool(s, svc, "reverse_prompt", "从一段视频反推提示词。",
		func(ctx context.Context, svc *Service, c Caller, in ReversePromptInput) (any, error) {
			text, err := svc.ReversePrompt(ctx, c, in.TextScope, in.core())
			return TextResult{Text: text}, err
		})
	addTool(s, svc, "analyze_media", "分析一段图片或视频,给出文字描述。",
		func(ctx context.Context, svc *Service, c Caller, in AnalyzeMediaInput) (any, error) {
			text, err := svc.AnalyzeMedia(ctx, c, in.TextScope, in.core())
			return TextResult{Text: text}, err
		})
	addTool(s, svc, "translate_lyrics", "把外文歌词译成中文(翻唱 / 同曲换词的前置步骤)。",
		func(ctx context.Context, svc *Service, c Caller, in TranslateInput) (any, error) {
			text, err := svc.TranslateLyrics(ctx, c, in.core())
			return TextResult{Text: text}, err
		})

	addTool(s, svc, "get_task", "读一个自己的任务;wait_seconds > 0 时在时限内等它跑到终态。",
		func(ctx context.Context, svc *Service, c Caller, in TaskIDInput) (any, error) {
			wait, err := waitOf(in.WaitSeconds)
			if err != nil {
				return nil, err
			}
			return svc.GetTask(ctx, c, in.TaskID, wait)
		})
	addTool(s, svc, "list_tasks", "列自己的任务(新到旧),可按状态过滤。",
		func(ctx context.Context, svc *Service, c Caller, in ListTasksInput) (any, error) {
			status := strings.TrimSpace(in.Status)
			if status != "" && !validStatus(status) {
				return nil, apierr.BadRequest("status 只支持 queued / running / succeeded / failed / canceled")
			}
			tasks, err := svc.ListTasks(ctx, c, status, countOr(in.Limit, assetListDefault))
			return listOf("tasks", tasks), err
		})
	addTool(s, svc, "cancel_task", "取消自己的一个进行中视频任务(其余类型回 409;已到终态的任务原样返回,不报错)。",
		func(ctx context.Context, svc *Service, c Caller, in TaskRefInput) (any, error) {
			return svc.CancelTask(ctx, c, in.TaskID)
		})
	addTool(s, svc, "retry_task", "把自己的一个失败任务原地重试:任务 id 不变。",
		func(ctx context.Context, svc *Service, c Caller, in TaskRefInput) (any, error) {
			return svc.RetryTask(ctx, c, in.TaskID)
		})

	addTool(s, svc, "raw_chat", "原始透传:body 原样作为网关 /v1/chat/completions 的请求体(不支持流式)。",
		func(ctx context.Context, svc *Service, c Caller, in RawChatInput) (any, error) {
			return svc.RawChat(ctx, c, in)
		})
	addTool(s, svc, "raw_images", "原始透传:body 原样作为网关 /v1/images/generations 的请求体(文生图;要参考图用 generate_image)。",
		func(ctx context.Context, svc *Service, c Caller, in RawImagesInput) (any, error) {
			return svc.RawImages(ctx, c, in)
		})
	addTool(s, svc, "raw_videos", "原始透传到网关 /v1/videos:submit 提交生成任务、get 查询、cancel 取消(走调用方 key,与 generate_video 的任务互不相干)。",
		func(ctx context.Context, svc *Service, c Caller, in RawVideosInput) (any, error) {
			return svc.RawVideos(ctx, c, in)
		})
	addTool(s, svc, "raw_audio", "原始透传到网关 /v1/audio:台词合成、音效、配乐提交 / 查询、音色创建 / 查询 / 删除。",
		func(ctx context.Context, svc *Service, c Caller, in RawAudioInput) (any, error) {
			return svc.RawAudio(ctx, c, in)
		})
}
