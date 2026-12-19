package agentapi

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gachal/InfiniteChance/internal/apierr"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/promptgen"
	"github.com/gachal/InfiniteChance/internal/prop"
	"github.com/gachal/InfiniteChance/internal/scene"
	"github.com/gachal/InfiniteChance/internal/voice"

	"github.com/gachal/InfiniteChance/internal/apikey"
)

// Deps 是 Agent 面能力核心的依赖:store 与 JWT 面是同一批实例(同一份校验、
// 解引用与计价预检),Agent 面只是多了「调用方凭据 + 作用域」这一层。
type Deps struct {
	// Keys 裁决调用方(RequireScope);nil 时整个面不可用,装配侧不得留空。
	Keys apikey.Store

	Canvases   canvas.Store
	IPs        canvas.IPStore
	Characters character.Store
	Scenes     scene.Store
	Props      prop.Store
	Voices     voice.Store
	Assets     asset.Store
	Tasks      canvastask.Store

	// TasksAPI 是 JWT 面同一个 canvastask.Handlers:Submit / SubmitSheet /
	// CancelTask / RetryTask 的宿主。Agent 面的任务提交与界面走同一条校验链。
	TasksAPI *canvastask.Handlers
	// TaskCatalogs 是生图/全景与视频模型目录(三重交集)的计算宿主。
	TaskCatalogs *canvastask.ModelHandlers
	// PromptAPI / PromptCatalog / Templates 是提示词四件套与其目录的宿主。
	PromptAPI     *promptgen.Handlers
	PromptCatalog *promptgen.ModelHandlers
	Templates     *promptgen.CatalogHandlers

	// Gateway 是画布服务的服务级网关 client(nil = 未配置 CANVAS_SERVICE_KEY)。
	// Agent 面只用它取**免费**的模型目录(audio / music / sfx 目录代理网关);
	// 一切花钱的调用都带调用方自己的 key,不走它。
	Gateway canvastask.Gateway
	// Payers 是调用方 key 的进程内登记表:任务落行前把调用方明文 key 按
	// taskID 登记进去,worker 认领时取出(调用方付费,ADR 0009 决策 3)。
	Payers *canvastask.Payers
	// GatewayBaseURL 是网关根地址:调用方凭据的 client 与原始透传都打到
	// 这里下的 /v1。
	GatewayBaseURL string
	// PublicBaseURL 是自有存储的公网地址提供者(与画布任务共用一个)。
	PublicBaseURL func(ctx context.Context) string
}

// Service 是 Agent 面的能力核心:REST 与 MCP 两个传输层都只调它。每个方法
// 吃一个已鉴权的 Caller,返回纯数据或 *apierr.Error(REST 经 apierr.Respond
// 落响应,MCP 包成 IsError 的工具结果)。
type Service struct {
	deps      Deps
	raw       *rawProxy
	pollEvery time.Duration
}

// NewService wires the core. pollEvery 是等待任务终态的轮询节奏(测试可调)。
func NewService(deps Deps) *Service {
	return &Service{
		deps:      deps,
		raw:       newRawProxy(deps.GatewayBaseURL),
		pollEvery: 500 * time.Millisecond,
	}
}

// WithPollInterval 调轮询节奏(测试用它把等待缩短)。
func (s *Service) WithPollInterval(d time.Duration) *Service {
	if d > 0 {
		s.pollEvery = d
	}
	return s
}

// errGatewayUnconfigured 与画布任务端点同一个拒绝:没有服务级 key 就没有
// worker,任务提交了也没人跑。
func errGatewayUnconfigured() *apierr.Error {
	return apierr.Unavailable("gateway_unconfigured",
		"画布服务未配置网关服务 key(CANVAS_SERVICE_KEY),暂时不能生成")
}

// requireGateway 在一切要跑生成的入口前拦一道。
func (s *Service) requireGateway() error {
	if s.deps.Gateway == nil || s.deps.GatewayBaseURL == "" || s.deps.Payers == nil {
		return errGatewayUnconfigured()
	}
	return nil
}

// failStore 把底层错误收成统一 500(日志在这里记,文案对外不带细节)。
func failStore(action string, err error) *apierr.Error {
	log.Printf("agentapi: %s: %v", action, err)
	return apierr.InternalErr("服务内部错误,请稍后再试")
}

// 两个最常见的作用域裁决。
func notFoundCanvas() *apierr.Error { return apierr.NotFoundErr("画布不存在") }

func notFoundIP() *apierr.Error { return apierr.NotFoundErr("IP 企划不存在") }

// AssetView 是一个素材在 Agent 面上的引用:Ref 可回填,URL 可直接取用。
type AssetView struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	// Ref 是素材内容寻址路径:任何工具的参考输入(image_refs / video_refs /
	// audio_ref / image_ref)都收这个形状,服务端解出真实地址。
	Ref string `json:"ref"`
	// URL 按 18 号票解析顺序:自有存储公网地址优先、厂商原址(约 24h)
	// 回落;都没有留空(本地卷且未配公网地址时,字节在画布服务自己的内容
	// 端点上,路径即 Ref)。
	URL string `json:"url"`
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// assetRef 是素材内容寻址路径的拼法(与前端 assetContentURL 同形)。
func assetRef(id int64) string { return fmt.Sprintf("/api/assets/%d/content", id) }

func (s *Service) assetView(ctx context.Context, a asset.Asset) AssetView {
	v := AssetView{ID: a.ID, Kind: a.Kind, Ref: assetRef(a.ID)}
	if addr, ok := asset.PublicAddress(a, s.publicBaseURL(ctx)); ok {
		v.URL = addr
		return v
	}
	if strings.HasPrefix(a.URL, "http://") || strings.HasPrefix(a.URL, "https://") {
		v.URL = a.URL
	}
	return v
}

func (s *Service) publicBaseURL(ctx context.Context) string {
	if s.deps.PublicBaseURL == nil {
		return ""
	}
	return s.deps.PublicBaseURL(ctx)
}
