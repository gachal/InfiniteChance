// Package wiring mounts both services' route trees on a gin engine.
//
// The store bundles are dialect-agnostic interfaces, so the same wiring
// serves the MySQL server binaries and the desktop shell's SQLite stores
// (ADR 0001). Schema creation is NOT wiring's job — every store's
// EnsureSchema must have run before its bundle is passed in.
package wiring

import (
	"log"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/agentapi"
	"github.com/gachal/InfiniteChance/internal/agenttools"
	"github.com/gachal/InfiniteChance/internal/apikey"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/assistant"
	"github.com/gachal/InfiniteChance/internal/auth"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/config"
	"github.com/gachal/InfiniteChance/internal/musictask"
	"github.com/gachal/InfiniteChance/internal/objectstore"
	"github.com/gachal/InfiniteChance/internal/pet"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/promptgen"
	"github.com/gachal/InfiniteChance/internal/prompttemplate"
	"github.com/gachal/InfiniteChance/internal/prop"
	"github.com/gachal/InfiniteChance/internal/relay"
	"github.com/gachal/InfiniteChance/internal/scene"
	"github.com/gachal/InfiniteChance/internal/settings"
	"github.com/gachal/InfiniteChance/internal/usage"
	"github.com/gachal/InfiniteChance/internal/videotask"
	"github.com/gachal/InfiniteChance/internal/voice"
)

// GatewayStores carries the wired gateway stores.
type GatewayStores struct {
	Auth       auth.Store
	Channels   channel.Store
	Keys       apikey.Store
	Prices     pricing.Store
	UsageLogs  usage.Store
	VideoTasks videotask.Store
	// MusicTasks 承载配乐异步任务(60 号票):/v1/audio/music 两面的
	// 持久层,与 VideoTasks 平行互不混用。
	MusicTasks      musictask.Store
	PromptTemplates prompttemplate.Store
	// Settings backs the admin storage-config CRUD (19 号票);canvas/server
	// reads the same table.
	Settings settings.Store
	// Assets 与 Storage 支撑直连生图产物转存(23 号票 relay_persist):
	// 落 assets 表行与 settings 驱动的云桶。任一为 nil = 不装配,直连
	// 产物照旧透传厂商临时 URL。
	Assets  asset.Store
	Storage *objectstore.Dynamic
}

// GatewayRoutes mounts the gateway surface: /auth (public init/login),
// /admin behind the JWT session, /v1 behind the API key.
func GatewayRoutes(r *gin.Engine, cfg config.Config, s GatewayStores) {
	issuer := auth.NewIssuerFromConfig(cfg)
	auth.RegisterRoutes(r, &auth.Handlers{Store: s.Auth, Issuer: issuer})

	// 管理面:统一走 JWT 会话;中转面(/v1)统一走 apikey.RequireKey,
	// 两者互不混用。
	admin := r.Group("/admin", auth.RequireAuth(issuer))
	channel.RegisterAdminRoutes(admin, &channel.Handlers{
		Store:  s.Channels,
		Tester: &channel.Tester{},
	})
	apikey.RegisterAdminRoutes(admin, &apikey.Handlers{Store: s.Keys})
	pricing.RegisterAdminRoutes(admin, &pricing.Handlers{Store: s.Prices})
	// 提示词模板:管理端维护,画布侧经共享库即时读取(11 号票)。
	prompttemplate.RegisterAdminRoutes(admin, &prompttemplate.Handlers{Store: s.PromptTemplates})
	// 动态配置:存储驱动的管理面(19 号票),画布侧同库只读。桌宠管理
	// 面整在 pet 包(94 号票):REST 五端点 + 形象上传 —— CRUD 的 DELETE
	// 要物理回收对象键(objectstore),settings 不可反向依赖 objectstore
	// (objectstore.Dynamic 按存储驱动路由,方向 objectstore → settings),
	// 92 号票的 GET/PUT /admin/settings/pet 已退役。
	settings.RegisterAdminRoutes(admin, &settings.Handlers{Store: s.Settings})
	pet.RegisterAdminRoutes(admin, &pet.Handlers{Store: s.Settings, Storage: s.Storage})
	// 用量审计:请求级日志列表与按天/模型/渠道汇总(15 号票)。
	usage.RegisterAdminRoutes(admin, &usage.Handlers{Store: s.UsageLogs})
	// 素材哈希回填与去重(48 号票):素材行与对象存储都就位才挂;store
	// 须实现 BackfillStore(两方言 store 均实现)。
	if s.Assets != nil && s.Storage != nil {
		if bfs, ok := s.Assets.(asset.BackfillStore); ok {
			asset.RegisterBackfillRoutes(admin.Group("/assets/hash-backfill"),
				&asset.Backfill{Store: bfs, Storage: s.Storage})
		} else {
			log.Printf("wiring: asset store does not support hash backfill, /admin/assets/hash-backfill not mounted")
		}
	}

	v1 := r.Group("/v1", apikey.RequireKey(s.Keys))
	// relay_persist(23 号票):cloud store 与 asset 行都就位才装配;
	// 未装配时 rewriteBody 根本不会被调用。
	var persist *relay.ImagePersist
	if s.Storage != nil && s.Assets != nil {
		persist = &relay.ImagePersist{Cloud: s.Storage, Assets: s.Assets}
	}
	// 翻唱参考(78 号票)的内容寻址解引用:素材行查询与 settings 驱动的
	// 自有存储公网地址解析(18 号票顺序),与画布侧同一提供者形状。
	publicBase := settings.PublicBaseURL(s.Settings)
	relay.RegisterRoutes(v1, &relay.Handlers{
		Channels:      s.Channels,
		Keys:          s.Keys,
		Prices:        s.Prices,
		Usage:         s.UsageLogs,
		Tasks:         s.VideoTasks,
		MusicTasks:    s.MusicTasks,
		CacheTTL:      relay.DefaultCacheTTL,
		Persist:       persist,
		Assets:        s.Assets,
		PublicBaseURL: publicBase,
	})
}

// CanvasStores carries the wired canvas stores. Templates is read-only on
// the canvas side — the table is administered through the gateway. Settings
// is read-only the same way (19 号票): the storage row drives the object
// store's dynamic routing and the assets' public-address resolution.
// IPs 支撑画布创建/移动的 IP 校验、/ips CRUD 与素材上传的存在性检查
// (50 号票);nil 时校验缺口以运行时 500 暴露,生产装配恒非 nil。
// Characters 承载 IP 级角色库(51 号票):/api/ips/:id/characters 目录与
// /api/characters 系 CRUD,与 IPs 同用 IP 存在性裁决。
// Voices 承载音色台账(57 号票):/api/voices 目录面(全局作用域,无
// ip_id),nil 时目录 500 暴露装配缺口(生产装配恒非 nil)。
// Scenes/Props 承载 IP 级场景库/道具库(65 号票):/api/ips/:id/scenes、
// /api/ips/:id/props 目录与 /scenes、/props 系 CRUD,与 Characters 同用
// IP 存在性裁决 —— 资产库三类实体的第二、三类。
// Channels 承载目录端点的渠道交集只读面(88 号票):与网关同库共享同一
// channels 表,目录过滤只读启用渠道,不参与写路径。
type CanvasStores struct {
	Auth       auth.Store
	Canvases   canvas.Store
	IPs        canvas.IPStore
	Characters character.Store
	Scenes     scene.Store
	Props      prop.Store
	Voices     voice.Store
	Assets     asset.Store
	Prices     pricing.Store
	Channels   channel.Store
	Tasks      canvastask.Store
	Templates  prompttemplate.Store
	Settings   settings.Store
	// AssistantSessions 承载画布助手会话(91 号票):会话 CRUD/SSE 面挂
	// /canvases/:id/assistant/*,同时作为删画布级联清理器(canvas 包声明
	// 接口、本包注入)传给 canvas.Handlers.SessionCleanup。nil 时删画布
	// 不级联(测试宽容形态,生产装配恒非 nil)。
	AssistantSessions assistant.Store
	// APIKeys 与 Payers 装配 Agent 面(98 号票,ADR 0009):APIKeys 裁决调用方
	// (API key + agent 作用域),Payers 是调用方 key 的进程内登记表 —— Agent
	// 面落任务时登记、worker 认领时取用,必须与 worker 的 WithPayers 是同一个
	// 实例。任一为 nil 即不挂 Agent 面(/agent/v1 与 /mcp 不存在)。
	APIKeys apikey.Store
	Payers  *canvastask.Payers
}

// CanvasRoutes mounts the canvas surface: /auth (same account table),
// JWT-gated /canvases + catalogs, and the deliberately unauthenticated
// /assets/:id/content preview route. gateway is the pre-built service-key
// client (nil = unconfigured: submits refuse with gateway_unconfigured);
// storage backs asset archiving (nil = archiving failures recorded on
// tasks, service still boots) — 19 号票起装配侧传 settings 驱动的
// Dynamic,local 驱动时行为与此前逐字节一致。
func CanvasRoutes(r *gin.Engine, cfg config.Config, s CanvasStores, gateway canvastask.Gateway, storage objectstore.Store) {
	issuer := auth.NewIssuerFromConfig(cfg)
	auth.RegisterRoutes(r, &auth.Handlers{Store: s.Auth, Issuer: issuer})

	// 公网地址提供者(18 号票接缝 → 19 号票接线):解析顺序里的自有存储
	// 公网地址按请求读 settings,未配置即 nil = 现状行为。
	publicBase := settings.PublicBaseURL(s.Settings)

	// 画布面:一律先过 JWT 会话,与管理面同一套令牌体系。
	group := r.Group("/canvases", auth.RequireAuth(issuer))
	canvas.RegisterRoutes(group, &canvas.Handlers{Store: s.Canvases, IPs: s.IPs,
		SessionCleanup: s.AssistantSessions})
	taskHandlers := &canvastask.Handlers{
		Tasks:         s.Tasks,
		Canvases:      s.Canvases,
		Models:        s.Prices,
		Assets:        s.Assets,
		Gateway:       gateway,
		Voices:        s.Voices,
		PublicBaseURL: publicBase,
		IPs:           s.IPs,
		Characters:    s.Characters,
		// 界面的重试按钮据此拒绝 Agent 面付费任务(明文 key 不在界面)。
		Payers: s.Payers,
	}
	canvastask.RegisterRoutes(group, taskHandlers)
	// 无画布任务端点族(70 号票,ADR 0007):IP 库级生成路径(角色设定图
	// 先行,形状不排他),挂 /ips/:id/tasks JWT 会话面 —— gateway 为 nil
	// 时提交以 gateway_unconfigured 拒绝,与画布任务同纪律。
	canvastask.RegisterIPRoutes(r.Group("/ips/:id/tasks", auth.RequireAuth(issuer)), taskHandlers)
	// IP 企划面(50 号票):CRUD 挂 JWT 会话,与画布同一令牌体系;
	// admin-web 不设 IP 管理页,增删改全在创作侧。
	ipsGroup := r.Group("/ips", auth.RequireAuth(issuer))
	canvas.RegisterIPRoutes(ipsGroup, &canvas.IPHandlers{Store: s.IPs})
	// 角色库(51 号票):IP 级角色、造型变体与设定图锚,同一 JWT 会话面。
	// 目录挂 /ips/:id/characters(IP 存在性由 handler 经 IPs 裁决),
	// 角色系 CRUD 与变体/图面挂 /characters 系;绑定音色的实时校准(57
	// 号票评审 F1)与音色台账删除面共用同一个网关 client 的切片断言 ——
	// gateway 为 nil 时绑定以 gateway_unconfigured 拒绝,其余字段不受影响。
	var voiceGateway voice.UpstreamRemover
	var voiceQuerier voice.UpstreamQuerier
	if gateway != nil {
		if remover, ok := gateway.(voice.UpstreamRemover); ok {
			voiceGateway = remover
		}
		if querier, ok := gateway.(voice.UpstreamQuerier); ok {
			voiceQuerier = querier
		}
	}
	characterHandlers := &character.Handlers{Store: s.Characters, IPs: s.IPs, Voices: s.Voices, Gateway: voiceQuerier}
	character.RegisterIPRoutes(r.Group("/ips/:id/characters", auth.RequireAuth(issuer)), characterHandlers)
	character.RegisterRoutes(r.Group("/characters", auth.RequireAuth(issuer)), characterHandlers)
	character.RegisterVariantRoutes(r.Group("/character-variants", auth.RequireAuth(issuer)), characterHandlers)
	character.RegisterImageRoutes(r.Group("/character-images", auth.RequireAuth(issuer)), characterHandlers)
	// 场景库/道具库(65 号票):资产库三类实体的第二、三类,同一 JWT 会话
	// 面,照角色库四组路由平移简化(无造型变体;目录挂 /ips/:id/scenes、
	// /ips/:id/props,IP 存在性由 handler 经 IPs 裁决;实体系 CRUD 与图面
	// 挂 /scenes、/props 系)。
	sceneHandlers := &scene.Handlers{Store: s.Scenes, IPs: s.IPs}
	scene.RegisterIPRoutes(r.Group("/ips/:id/scenes", auth.RequireAuth(issuer)), sceneHandlers)
	scene.RegisterRoutes(r.Group("/scenes", auth.RequireAuth(issuer)), sceneHandlers)
	scene.RegisterImageRoutes(r.Group("/scene-images", auth.RequireAuth(issuer)), sceneHandlers)
	propHandlers := &prop.Handlers{Store: s.Props, IPs: s.IPs}
	prop.RegisterIPRoutes(r.Group("/ips/:id/props", auth.RequireAuth(issuer)), propHandlers)
	prop.RegisterRoutes(r.Group("/props", auth.RequireAuth(issuer)), propHandlers)
	prop.RegisterImageRoutes(r.Group("/prop-images", auth.RequireAuth(issuer)), propHandlers)
	// 音色台账(57 号票):/voices 目录面(全量/改名/删除)。删除先经网关
	// delete_voice —— gateway(client)为 nil 时 handler 以
	// gateway_unconfigured 拒绝,列表与改名不受影响。
	voice.RegisterRoutes(r.Group("/voices", auth.RequireAuth(issuer)),
		&voice.Handlers{Store: s.Voices, Gateway: voiceGateway})
	// 提示词生成与画布任务共用同一服务 key:client 为 nil 时动作
	// 直接以 gateway_unconfigured 拒绝。
	var chatGateway promptgen.Gateway
	if gateway != nil {
		chatGateway = promptgen.NewClient(cfg.GatewayBaseURL, cfg.CanvasServiceKey)
	}
	// Agent 工具注册表(66 号票):八工具(建角色/场景/道具、读库对表、
	// 落大纲/剧本/分镜板草案、分段读原文)吃 CanvasStores 里的完整 Store,
	// 画布作用域由端点按请求注入(promptgen.AgentScope)。69 号票 +1:
	// set_style 经 IPs 直写画布所属 IP 的画面风格(越权核对读 Canvases)。
	agentTools := agenttools.NewRegistry(agenttools.Deps{
		Characters: s.Characters,
		Scenes:     s.Scenes,
		Props:      s.Props,
		Canvases:   s.Canvases,
		IPs:        s.IPs,
	})
	// 画布助手工具面(91 号票):read_canvas 吃 Canvases,草案工具挂回执
	// 中枢;SSE 流与回执端点共享同一 Hub 实例(在途调用按 session+call_id
	// 匹配)。生产装配恒非 nil sessions;nil 时 handler 侧缺口以 500 暴露
	// (与各 store 同哲学)。
	assistantHub := assistant.NewHub()
	assistantTools := assistant.NewRegistry(assistant.Deps{
		Canvases:   s.Canvases,
		Characters: s.Characters,
		Scenes:     s.Scenes,
		Props:      s.Props,
		IPs:        s.IPs,
		Hub:        assistantHub,
	})
	promptHandlers := &promptgen.Handlers{
		Templates:     s.Templates,
		Canvases:      s.Canvases,
		Assets:        s.Assets,
		Characters:    s.Characters,
		IPs:           s.IPs,
		Models:        s.Prices,
		Gateway:       chatGateway,
		AgentTools:    agentTools,
		PublicBaseURL: publicBase,
	}
	promptgen.RegisterRoutes(group, promptHandlers)
	// 画布助手(91 号票):会话 CRUD + SSE 流 + 回执端点,同一 JWT 面、
	// 同一服务 key client(chatGateway 为 nil 时流以 gateway_unconfigured
	// 拒绝);工具面吃与 Agent 节点同源的 store 切片,回执中枢随装配单例。
	assistant.RegisterRoutes(group, &assistant.Handlers{
		Sessions: s.AssistantSessions,
		Canvases: s.Canvases,
		Models:   s.Prices,
		Gateway:  chatGateway,
		Tools:    assistantTools,
		Hub:      assistantHub,
	})

	// 目录面:图像/视频/音频模型与提示词模板、提示词聊天模型,全挂 JWT
	// 会话。/audio-models 以服务级 key 代理网关 /v1/audio/models(57 号票
	// —— audio 能力过滤维度在渠道表,归网关管)。/image-models 与
	// /video-models(88 号票)三重交集的渠道维度用同一 channels store。
	taskCatalogs := &canvastask.ModelHandlers{Prices: s.Prices, Channels: s.Channels}
	canvastask.RegisterModelRoutes(r.Group("/image-models", auth.RequireAuth(issuer)), taskCatalogs)
	canvastask.RegisterVideoModelRoutes(r.Group("/video-models", auth.RequireAuth(issuer)), taskCatalogs)
	canvastask.RegisterAudioModelRoutes(r.Group("/audio-models", auth.RequireAuth(issuer)),
		&canvastask.Handlers{Gateway: gateway, Voices: s.Voices})
	// /music-models 以服务级 key 代理网关 /v1/audio/music-models(60 号票
	// —— music 能力过滤维度在渠道表,归网关管)。
	canvastask.RegisterMusicModelRoutes(r.Group("/music-models", auth.RequireAuth(issuer)),
		&canvastask.Handlers{Gateway: gateway, Voices: s.Voices})
	// /sfx-models 以服务级 key 代理网关 /v1/audio/sfx-models(61 号票
	// —— sfx 能力过滤维度在渠道表,归网关管)。
	canvastask.RegisterSfxModelRoutes(r.Group("/sfx-models", auth.RequireAuth(issuer)),
		&canvastask.Handlers{Gateway: gateway, Voices: s.Voices})
	templateCatalog := &promptgen.CatalogHandlers{Templates: s.Templates}
	promptgen.RegisterCatalogRoutes(r.Group("/prompt-templates", auth.RequireAuth(issuer)), templateCatalog)
	promptCatalog := &promptgen.ModelHandlers{Prices: s.Prices, Channels: s.Channels}
	promptgen.RegisterModelRoutes(r.Group("/prompt-models", auth.RequireAuth(issuer)), promptCatalog)

	// 素材内容寻址例外 —— 节点用 <img>/<video> 预览,带不了
	// Authorization 头(见 asset 包);素材库的列表/删除挂 JWT 会话,
	// 画布素材面板与管理端素材页共用。thumb 端点(49 号票)同组同理由,
	// PublicBaseURL 与画布任务/提示词生成共用同一 settings 提供者。
	assetHandlers := &asset.Handlers{Store: s.Assets, Storage: storage, PublicBaseURL: publicBase, IPs: s.IPs}
	asset.RegisterContentRoutes(r.Group("/assets"), assetHandlers)
	asset.RegisterLibraryRoutes(r.Group("/assets", auth.RequireAuth(issuer)), assetHandlers)

	// 桌宠(92 号票,94 号票改多桌宠):配置读端点挂 JWT 组(canvas-web 拉
	// active 桌宠投影,settings 只读 reader 热生效);对象读端点照
	// /assets/:id/content 先例**故意不挂鉴权** —— <img> 带不了 Authorization
	// 头,且路径只收全部桌宠登记键并集内的键。
	petHandlers := &pet.Handlers{Store: s.Settings, Storage: storage}
	pet.RegisterConfigRoutes(r.Group("/pet", auth.RequireAuth(issuer)), petHandlers)
	pet.RegisterObjectRoutes(r.Group("/pet"), petHandlers)

	// Agent 面(98 号票):REST /agent/v1 与 MCP /mcp,鉴权走 API key + agent
	// 作用域(与上面三面互不混用)。能力核心复用同一批 handler 实例 —— 校验、
	// 解引用、计价预检与 JWT 面同一条链;花钱的调用换成调用方自己的 key。
	// gateway 为 nil(未配服务级 key)时任务类调用以 gateway_unconfigured
	// 拒绝,提示词与原始透传不受影响。
	if s.APIKeys != nil && s.Payers != nil {
		agent := agentapi.NewService(agentapi.Deps{
			Keys:           s.APIKeys,
			Canvases:       s.Canvases,
			IPs:            s.IPs,
			Characters:     s.Characters,
			Scenes:         s.Scenes,
			Props:          s.Props,
			Voices:         s.Voices,
			Assets:         s.Assets,
			Tasks:          s.Tasks,
			TasksAPI:       taskHandlers,
			TaskCatalogs:   taskCatalogs,
			PromptAPI:      promptHandlers,
			PromptCatalog:  promptCatalog,
			Templates:      templateCatalog,
			Gateway:        gateway,
			Payers:         s.Payers,
			GatewayBaseURL: cfg.GatewayBaseURL,
			PublicBaseURL:  publicBase,
		})
		agentapi.RegisterREST(r, agent)
		agentapi.MountMCP(r, agent)
	}
}
