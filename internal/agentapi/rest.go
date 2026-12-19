package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/canvastask"
)

// RESTBasePath 是 Agent 面 REST 的挂载前缀;经 canvas-web 的 nginx 反代时
// 前面多一层 /api(/api/agent/v1/…)。鉴权 = Authorization: Bearer sk-…,
// 整组挂 RequireScope。
const RESTBasePath = "/agent/v1"

// restBodyMax 是 REST 请求体上限:入参里只有地址与文本,不带字节 —— 设得
// 比网关小一个量级,挡住误把整张图内联进来的请求(data: URI 本来也进不了
// 媒体契约)。
const restBodyMax = 1 << 20

// RegisterREST 把 Agent 面的 REST 传输挂到 r。每个 handler 只做三件事:
// 解 HTTP 形状(路径 / 查询 / 请求体)→ 调 Service → 落响应;业务裁决一律
// 在 Service 里,与 MCP 工具同源。
func RegisterREST(r gin.IRouter, svc *Service) {
	g := r.Group(RESTBasePath, RequireScope(svc.deps.Keys))

	g.GET("/capabilities", func(c *gin.Context) {
		caps, err := svc.Capabilities(c.Request.Context())
		respond(c, caps, err)
	})
	g.GET("/canvases", func(c *gin.Context) {
		list, err := svc.ListCanvases(c.Request.Context())
		respond(c, list, err)
	})
	g.GET("/canvases/:id", func(c *gin.Context) {
		id, aerr := pathID(c, "id")
		if aerr != nil {
			apierr.Respond(c, aerr)
			return
		}
		ov, err := svc.ReadCanvas(c.Request.Context(), id)
		respond(c, ov, err)
	})
	g.GET("/ips", func(c *gin.Context) {
		ipID, aerr := queryID(c, "ip_id")
		if aerr != nil {
			apierr.Respond(c, aerr)
			return
		}
		ips, err := svc.ListIPAssets(c.Request.Context(), ipID)
		respond(c, ips, err)
	})
	g.GET("/voices", func(c *gin.Context) {
		voices, err := svc.ListVoices(c.Request.Context())
		respond(c, voices, err)
	})
	g.GET("/assets", func(c *gin.Context) {
		in, aerr := assetQuery(c)
		if aerr != nil {
			apierr.Respond(c, aerr)
			return
		}
		rows, err := svc.ListAssets(c.Request.Context(), in)
		respond(c, rows, err)
	})

	g.POST("/tasks", svc.createTask)
	g.GET("/tasks", func(c *gin.Context) {
		limit, aerr := queryCount(c, "limit", assetListDefault, assetListMax)
		if aerr != nil {
			apierr.Respond(c, aerr)
			return
		}
		status := strings.TrimSpace(c.Query("status"))
		if status != "" && !validStatus(status) {
			apierr.Respond(c, apierr.BadRequest("status 只支持 queued / running / succeeded / failed / canceled"))
			return
		}
		caller, _ := CallerFrom(c)
		tasks, err := svc.ListTasks(c.Request.Context(), caller, status, limit)
		respond(c, tasks, err)
	})
	g.GET("/tasks/:id", func(c *gin.Context) {
		wait, aerr := queryWait(c)
		if aerr != nil {
			apierr.Respond(c, aerr)
			return
		}
		caller, _ := CallerFrom(c)
		task, err := svc.GetTask(c.Request.Context(), caller, c.Param("id"), wait)
		respond(c, task, err)
	})
	g.POST("/tasks/:id/cancel", svc.taskAction(func(ctx context.Context, s *Service, caller Caller, id string) (any, error) {
		return s.CancelTask(ctx, caller, id)
	}))
	g.POST("/tasks/:id/retry", svc.taskAction(func(ctx context.Context, s *Service, caller Caller, id string) (any, error) {
		return s.RetryTask(ctx, caller, id)
	}))

	g.POST("/prompt/generate", func(c *gin.Context) {
		var in GeneratePromptInput
		if aerr := bindBody(c, &in); aerr != nil {
			apierr.Respond(c, aerr)
			return
		}
		core, err := in.core()
		if err != nil {
			respond(c, nil, failStore("decode prompt request", err))
			return
		}
		caller, _ := CallerFrom(c)
		res, err := svc.GeneratePrompt(c.Request.Context(), caller, in.TextScope, core)
		respond(c, res, err)
	})
	g.POST("/prompt/reverse", textAction(svc, func(ctx context.Context, s *Service, caller Caller, in ReversePromptInput) (string, error) {
		return s.ReversePrompt(ctx, caller, in.TextScope, in.core())
	}))
	g.POST("/media/analyze", textAction(svc, func(ctx context.Context, s *Service, caller Caller, in AnalyzeMediaInput) (string, error) {
		return s.AnalyzeMedia(ctx, caller, in.TextScope, in.core())
	}))
	g.POST("/lyrics/translate", textAction(svc, func(ctx context.Context, s *Service, caller Caller, in TranslateInput) (string, error) {
		return s.TranslateLyrics(ctx, caller, in.core())
	}))
}

// taskAction 包起只带路径 id 的任务动作(取消、重试)。
func (s *Service) taskAction(run func(context.Context, *Service, Caller, string) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		caller, _ := CallerFrom(c)
		v, err := run(c.Request.Context(), s, caller, c.Param("id"))
		respond(c, v, err)
	}
}

// textAction 包起同步文本类端点:严格解析请求体 → 调 Service → {text}。
func textAction[In any](svc *Service, run func(context.Context, *Service, Caller, In) (string, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in In
		if aerr := bindBody(c, &in); aerr != nil {
			apierr.Respond(c, aerr)
			return
		}
		caller, _ := CallerFrom(c)
		text, err := run(c.Request.Context(), svc, caller, in)
		if err != nil {
			apierr.Respond(c, err)
			return
		}
		c.JSON(http.StatusOK, TextResult{Text: text})
	}
}

// TextResult 是同步文本类调用的应答(反推 / 分析 / 译词):MCP 侧同一形状
// 进 structuredContent。
type TextResult struct {
	Text string `json:"text"`
}

// createTask 是 POST /tasks:扁平请求体 + kind 分派。八类生成共用一个
// 端点 —— MCP 那边一类一个工具,REST 这边以 kind 区分,入参与各工具同形。
func (s *Service) createTask(c *gin.Context) {
	raw, aerr := readBody(c)
	if aerr != nil {
		apierr.Respond(c, aerr)
		return
	}
	run, err := decodeTask(raw)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	caller, _ := CallerFrom(c)
	v, err := run(c.Request.Context(), s, caller)
	respond(c, v, err)
}

// taskRun 是一个解析完毕的任务请求:补上执行期的三样(ctx / Service /
// 调用方)即可跑。
type taskRun func(ctx context.Context, s *Service, caller Caller) (any, error)

// SheetsResult 是成套设定图的应答:每个类型一个任务。
type SheetsResult struct {
	Tasks []TaskView `json:"tasks"`
}

func decodeTask(body []byte) (taskRun, error) {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(body, &head); err != nil {
		return nil, apierr.BadRequest("请求体不是合法的 JSON 对象")
	}
	switch strings.TrimSpace(head.Kind) {
	case "image":
		return bindTask(body, func(ctx context.Context, s *Service, c Caller, in ImageInput) (any, error) {
			return s.GenerateImage(ctx, c, in)
		})
	case "panorama":
		return bindTask(body, func(ctx context.Context, s *Service, c Caller, in PanoramaInput) (any, error) {
			return s.GeneratePanorama(ctx, c, in)
		})
	case "video":
		return bindTask(body, func(ctx context.Context, s *Service, c Caller, in VideoInput) (any, error) {
			return s.GenerateVideo(ctx, c, in)
		})
	case "music":
		return bindTask(body, func(ctx context.Context, s *Service, c Caller, in MusicInput) (any, error) {
			return s.GenerateMusic(ctx, c, in)
		})
	case "sfx":
		return bindTask(body, func(ctx context.Context, s *Service, c Caller, in SfxInput) (any, error) {
			return s.GenerateSfx(ctx, c, in)
		})
	case "speech":
		return bindTask(body, func(ctx context.Context, s *Service, c Caller, in SpeechInput) (any, error) {
			return s.GenerateSpeech(ctx, c, in)
		})
	case "voice":
		return bindTask(body, func(ctx context.Context, s *Service, c Caller, in VoiceForm) (any, error) {
			return s.CreateVoice(ctx, c, in)
		})
	case "character_sheets":
		return bindTask(body, func(ctx context.Context, s *Service, c Caller, in CharacterSheetsInput) (any, error) {
			tasks, err := s.GenerateCharacterSheets(ctx, c, in)
			if err != nil {
				return nil, err
			}
			return SheetsResult{Tasks: tasks}, nil
		})
	case "":
		return nil, apierr.BadRequest("kind 必填:image / panorama / video / music / sfx / speech / voice / character_sheets")
	default:
		return nil, apierr.BadRequest("kind 只支持 image / panorama / video / music / sfx / speech / voice / character_sheets")
	}
}

func bindTask[In any](body []byte, run func(context.Context, *Service, Caller, In) (any, error)) (taskRun, error) {
	var in In
	if err := strictJSON(body, &in, "kind"); err != nil {
		return nil, err
	}
	return func(ctx context.Context, s *Service, caller Caller) (any, error) {
		return run(ctx, s, caller, in)
	}, nil
}

// respond 落「数据或错误」:成功一律 200(wait_seconds 等到终态时也是 200,
// 状态在体的 status 字段里),失败走 apierr.Respond。
func respond(c *gin.Context, v any, err error) {
	if err != nil {
		if apierr.Respond(c, err) {
			return
		}
	}
	c.JSON(http.StatusOK, v)
}

// readBody 读出请求体(带上限),空体按 400。
func readBody(c *gin.Context) ([]byte, *apierr.Error) {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, restBodyMax+1))
	if err != nil {
		return nil, apierr.BadRequest("读不到请求体")
	}
	if len(raw) > restBodyMax {
		return nil, apierr.New(http.StatusRequestEntityTooLarge, "request_too_large", "请求体过大")
	}
	if len(raw) == 0 {
		return nil, apierr.BadRequest("请求体不能为空(需要 JSON 对象)")
	}
	return raw, nil
}

// bindBody 读出请求体并严格解析进 v。
func bindBody(c *gin.Context, v any) *apierr.Error {
	raw, aerr := readBody(c)
	if aerr != nil {
		return aerr
	}
	return strictJSON(raw, v)
}

// strictJSON 解析请求体,并拒绝入参结构体不认识的顶层字段:扁平请求体上
// 一个 kind 用不到的字段(给视频任务写了 image_refs、把 refs 写成
// video_refs)静默被丢,比当场报错坑得多。except 是分派键本身。
func strictJSON(data []byte, v any, except ...string) *apierr.Error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return apierr.BadRequest("请求体不是合法的 JSON 对象")
	}
	known := jsonFields(reflect.TypeOf(v))
	for _, key := range except {
		known[key] = true
	}
	var unknown []string
	for key := range fields {
		if !known[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return apierr.BadRequest("不认识的字段:" + strings.Join(unknown, ", "))
	}
	if err := json.Unmarshal(data, v); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" {
			return apierr.BadRequest("字段 " + typeErr.Field + " 的类型不对")
		}
		return apierr.BadRequest("请求体不是合法的 JSON 对象")
	}
	return nil
}

// jsonFields 列出结构体在 JSON 里的顶层键(含匿名内嵌结构体提升上来的)。
func jsonFields(t reflect.Type) map[string]bool {
	out := map[string]bool{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" && !f.Anonymous {
				continue // 未导出字段不参与序列化
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			if f.Anonymous && name == "" {
				walk(f.Type)
				continue
			}
			if name == "" {
				name = f.Name
			}
			out[name] = true
		}
	}
	walk(t)
	return out
}

// ---- 查询参数的解析(形状不对一律 400) ----

func pathID(c *gin.Context, name string) (int64, *apierr.Error) {
	v, err := strconv.ParseInt(strings.TrimSpace(c.Param(name)), 10, 64)
	if err != nil || v < 1 {
		return 0, apierr.BadRequest(name + " 需是正整数")
	}
	return v, nil
}

// queryID 解析可选的正整数查询参数;不给 = 0。
func queryID(c *gin.Context, name string) (int64, *apierr.Error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 1 {
		return 0, apierr.BadRequest(name + " 需是正整数")
	}
	return v, nil
}

func queryCount(c *gin.Context, name string, def, max int) (int, *apierr.Error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 {
		return 0, apierr.BadRequest(name + " 需是正整数")
	}
	if v > max {
		return max, nil
	}
	return v, nil
}

// queryWait 解析 wait_seconds 查询参数;不给 = 不等。
func queryWait(c *gin.Context) (time.Duration, *apierr.Error) {
	raw := strings.TrimSpace(c.Query("wait_seconds"))
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, apierr.BadRequest("wait_seconds 需是 0 到 " + strconv.Itoa(maxWait) + " 的整数")
	}
	wait, err := waitOf(&v)
	if err != nil {
		return 0, err.(*apierr.Error)
	}
	return wait, nil
}

func assetQuery(c *gin.Context) (AssetFilter, *apierr.Error) {
	f := AssetFilter{}
	if id, aerr := queryID(c, "canvas_id"); aerr != nil {
		return f, aerr
	} else {
		f.CanvasID = id
	}
	limit, aerr := queryCount(c, "limit", assetListDefault, assetListMax)
	if aerr != nil {
		return f, aerr
	}
	f.Limit = limit
	if raw := strings.TrimSpace(c.Query("offset")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return f, apierr.BadRequest("offset 需是不小于 0 的整数")
		}
		f.Offset = v
	}
	if kind := strings.TrimSpace(c.Query("kind")); kind != "" {
		if !slices.Contains([]string{"image", "video", "audio"}, kind) {
			return f, apierr.BadRequest("kind 只支持 image / video / audio")
		}
		f.Kind = kind
	}
	return f, nil
}

func validStatus(status string) bool {
	return slices.Contains([]string{
		string(canvastask.StatusQueued), string(canvastask.StatusRunning), string(canvastask.StatusSucceeded),
		string(canvastask.StatusFailed), string(canvastask.StatusCanceled),
	}, status)
}
