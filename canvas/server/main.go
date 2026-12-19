// Command canvas-server runs the canvas persistence and task-orchestration API.
package main

import (
	"context"
	"log"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apikey"
	"github.com/gachal/InfiniteChance/internal/app"
	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/assistant"
	"github.com/gachal/InfiniteChance/internal/auth"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/canvastask"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/config"
	"github.com/gachal/InfiniteChance/internal/objectstore"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/prompttemplate"
	"github.com/gachal/InfiniteChance/internal/prop"
	"github.com/gachal/InfiniteChance/internal/scene"
	"github.com/gachal/InfiniteChance/internal/settings"
	"github.com/gachal/InfiniteChance/internal/voice"
	"github.com/gachal/InfiniteChance/internal/wiring"
)

func main() {
	app.Run("canvas", "8081", func(r *gin.Engine, d app.Deps) {
		// 与网关共享同一 admin_accounts 表与 JWT_SECRET:账号只建一次,
		// 网关侧初始化/登录后,画布侧用同一账号登录即可,无需二次注册。
		// EnsureSchema 幂等,画布服务独立先启动时也保证账号表存在。
		store := auth.NewMySQLStore(d.DB)
		if err := store.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure admin schema: %v", err)
		}
		canvases := canvas.NewMySQLStore(d.DB)
		if err := canvases.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure canvas schema: %v", err)
		}
		assets := asset.NewMySQLStore(d.DB)
		if err := assets.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure asset schema: %v", err)
		}
		// IP 企划(50 号票):建 ips 表 + 启动自愈迁移(存量 ip_id=0 画布
		// 收编进「默认 IP」,新库不预建,幂等)。依赖前两步的加列先就位
		// —— 装配顺序 canvases → assets → ips。
		ips := canvas.NewMySQLIPStore(d.DB)
		if err := ips.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure ip schema: %v", err)
		}
		// 角色库(51 号票):三表空起步无迁移,表自含无同序依赖,装配位置
		// 随意,随 ips 之后。
		characters := character.NewMySQLStore(d.DB)
		if err := characters.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure character schema: %v", err)
		}
		// 场景库/道具库(65 号票):资产库三类实体的第二、三类,各自两表
		// 空起步无迁移,表自含无同序依赖,随 characters 之后。
		scenes := scene.NewMySQLStore(d.DB)
		if err := scenes.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure scene schema: %v", err)
		}
		props := prop.NewMySQLStore(d.DB)
		if err := props.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure prop schema: %v", err)
		}
		// 音色台账(57 号票):空起步单表,随 characters 之后;characters
		// 的 voice_id 加列迁移也在这里一并跑(两表同库)。
		voices := voice.NewMySQLStore(d.DB)
		if err := voices.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure voice schema: %v", err)
		}
		// 渠道目录(57 号票):worker 为音色创建自动钉渠道的只读数据源
		// (与网关共享同一张 channels 表;EnsureSchema 幂等,网关侧同款,
		// 画布服务独立先启动时也保证表存在)。
		channels := channel.NewMySQLStore(d.DB)
		if err := channels.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure channel schema: %v", err)
		}
		prices := pricing.NewMySQLStore(d.DB)
		if err := prices.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure model price schema: %v", err)
		}
		tasks := canvastask.NewMySQLStore(d.DB, assets)
		if err := tasks.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure canvas task schema: %v", err)
		}
		// 提示词模板:表由网关管理端维护,这里只读(同库共享,11 号票),
		// EnsureSchema 保证画布服务独立先启动时表也存在。
		templates := prompttemplate.NewMySQLStore(d.DB)
		if err := templates.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure prompt template schema: %v", err)
		}
		// 动态配置(19 号票):storage 行按请求读取,驱动对象存储路由与素材
		// 公网地址解析;行缺省即 local,零配置不受影响。
		settingsStore := settings.NewMySQLStore(d.DB)
		if err := settingsStore.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure settings schema: %v", err)
		}
		// 画布助手会话(91 号票):单表空起步无迁移,无同序依赖,随
		// settings 之后;同时作为删画布级联清理器经 wiring 注入。
		assistantSessions := assistant.NewMySQLStore(d.DB)
		if err := assistantSessions.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure assistant session schema: %v", err)
		}
		// API key(98 号票 Agent 面):Agent 面以 API key + agent 作用域鉴权。
		// 与网关共享同一张 api_keys 表(同库),EnsureSchema 幂等 —— 画布服务
		// 独立先启动时表与 agent_enabled 列也就位;表里的 key 只有哈希。
		keys := apikey.NewMySQLStore(d.DB)
		if err := keys.EnsureSchema(context.Background()); err != nil {
			log.Fatalf("ensure api key schema: %v", err)
		}
		// 调用方 key 的进程内登记表(98 号票调用方付费):Agent 面落任务时登记、
		// worker 认领时取用,两边必须是同一个实例。
		payers := canvastask.NewPayers()
		// 产物对象存储(14 号票):本地卷落地为缺省驱动,19 号票起由 settings
		// 的 storage 行动态切 OSS(读回退本地、删两头都试);建不出来只影响
		// 素材转存,不拦整个服务起来 —— 生成任务会以「转存失败」落在任务行
		// 上,可重试。
		var storage objectstore.Store
		if local, err := objectstore.NewFileSystem(d.Config.AssetStorageDir); err != nil {
			log.Printf("WARNING: 素材对象存储不可用(%v),生成产物将无法转存", err)
		} else {
			storage = objectstore.NewDynamic(local, settings.NewStorageReader(settingsStore))
		}

		gateway := serviceGateway(d.Config)
		wiring.CanvasRoutes(r, d.Config, wiring.CanvasStores{
			Auth:       store,
			Canvases:   canvases,
			IPs:        ips,
			Characters: characters,
			Scenes:     scenes,
			Props:      props,
			Voices:     voices,
			Assets:     assets,
			Prices:     prices,
			Channels:   channels,
			Tasks:      tasks,
			Templates:  templates,
			Settings:   settingsStore,

			AssistantSessions: assistantSessions,
			APIKeys:           keys,
			Payers:            payers,
		}, gateway, storage)

		lifetime := d.Lifetime
		if lifetime == nil {
			lifetime = context.Background()
		}
		startWorker(tasks, gateway, d.Config, storage, lifetime, canvases, channels, voices, payers)
	})
}

// serviceGateway builds the gateway client when a service key is configured;
// nil leaves the handlers refusing generation submits with a clear error
// instead of queueing work that can never run.
func serviceGateway(cfg config.Config) canvastask.Gateway {
	if cfg.CanvasServiceKey == "" {
		log.Printf("WARNING: CANVAS_SERVICE_KEY 未设置,画布生成任务将无法提交")
		return nil
	}
	return canvastask.NewClient(cfg.GatewayBaseURL, cfg.CanvasServiceKey)
}

// startWorker recovers orphaned generations (running rows from a previous
// process go back to the queue) and drives the queue until lifetime is
// canceled (SIGINT/SIGTERM, see app.Run). storage 非 nil 时产物在终态前转存
// 对象存储;canvases 非 nil 时产物行随画布传导 IP 归属(50 号票);
// channels/voices 是音色闭环的只读伴 store(57 号票:自动钉渠道、tts 读
// 台账);payers 是调用方 key 登记表(98 号票调用方付费),与 Agent 面共用。
func startWorker(tasks *canvastask.MySQLStore, gateway canvastask.Gateway, cfg config.Config, storage objectstore.Store, lifetime context.Context, canvases *canvas.MySQLStore, channels *channel.MySQLStore, voices *voice.MySQLStore, payers *canvastask.Payers) {
	if gateway == nil {
		return
	}
	ctx := lifetime
	if n, err := tasks.RequeueRunning(context.Background()); err != nil {
		log.Printf("canvastask: requeue running: %v", err)
	} else if n > 0 {
		log.Printf("canvastask: requeued %d orphaned task(s) from the previous run", n)
	}
	opts := []canvastask.WorkerOption{canvastask.WithConcurrency(cfg.CanvasTaskConcurrency)}
	if storage != nil {
		opts = append(opts, canvastask.WithStorage(storage))
	}
	if canvases != nil {
		opts = append(opts, canvastask.WithCanvases(canvases))
	}
	if channels != nil {
		opts = append(opts, canvastask.WithChannels(channels))
	}
	if voices != nil {
		opts = append(opts, canvastask.WithVoiceLedger(voices))
	}
	if payers != nil {
		opts = append(opts, canvastask.WithPayers(payers))
	}
	worker := canvastask.NewWorker(tasks, gateway, opts...)
	go worker.Run(ctx)
}
