package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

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
	"github.com/gachal/InfiniteChance/internal/health"
	"github.com/gachal/InfiniteChance/internal/musictask"
	"github.com/gachal/InfiniteChance/internal/objectstore"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/prompttemplate"
	"github.com/gachal/InfiniteChance/internal/prop"
	"github.com/gachal/InfiniteChance/internal/scene"
	"github.com/gachal/InfiniteChance/internal/settings"
	"github.com/gachal/InfiniteChance/internal/sqlitedb"
	"github.com/gachal/InfiniteChance/internal/usage"
	"github.com/gachal/InfiniteChance/internal/videotask"
	"github.com/gachal/InfiniteChance/internal/voice"
	"github.com/gachal/InfiniteChance/internal/wiring"
)

const shutdownGrace = 5 * time.Second

// Desktop owns the in-process services: one SQLite database, one loopback
// listener per service (gateway + canvas, full surfaces — CONTEXT.md 桌面版),
// the canvas worker and the auto-provisioned service key.
type Desktop struct {
	dataDir string
	cfg     Config
	db      *sql.DB
	auths   *auth.SQLiteStore
	tasks   *canvastask.SQLiteStore
	storage objectstore.Store
	// payers 是调用方 key 的进程内登记表(98 号票调用方付费):Agent 面落任务
	// 时登记、worker 认领时取用,Start 时挂到 worker 上(同一个实例)。
	payers *canvastask.Payers
	// canvases 留给画布 worker 的 IP 传导(50 号票,Start 时挂 option)。
	canvases *canvas.SQLiteStore
	// voices / channels 是音色闭环的伴 store(57 号票):台账面与 worker
	// 自动钉渠道的只读数据源(单库同形)。
	voices   *voice.SQLiteStore
	channels *channel.SQLiteStore

	gateway   *app.App
	canvas    *app.App
	workerCtx context.Context
	workerSto context.CancelFunc
}

// NewDesktop loads config, opens the database, provisions the service key
// and assembles both services (not yet listening).
func NewDesktop() (*Desktop, error) {
	// 桌面壳的 gin 请求日志只在开发模式开(INFINITECHANCE_DEV 指向 vite
	// dev server 时保留):发布形态每个请求刷一行日志纯属噪音。
	if os.Getenv("INFINITECHANCE_DEV") == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	dataDir, err := DataDir()
	if err != nil {
		return nil, err
	}
	cfg, err := LoadConfig(dataDir)
	if err != nil {
		return nil, err
	}
	db, err := sqlitedb.Open(filepath.Join(dataDir, "app.db"))
	if err != nil {
		return nil, fmt.Errorf("open app database: %w", err)
	}

	ctx := context.Background()

	// 两服务共享同一个库:schema 一次建齐(全部 IF NOT EXISTS,顺序无关)。
	auths := auth.NewSQLiteStore(db)
	channels := channel.NewSQLiteStore(db)
	keys := apikey.NewSQLiteStore(db)
	prices := pricing.NewSQLiteStore(db)
	usageLogs := usage.NewSQLiteStore(db)
	videoTasks := videotask.NewSQLiteStore(db)
	// 配乐异步任务(60 号票):与 videoTasks 平行的网关持久层。
	musicTasks := musictask.NewSQLiteStore(db)
	templates := prompttemplate.NewSQLiteStore(db)
	settingsStore := settings.NewSQLiteStore(db)
	canvases := canvas.NewSQLiteStore(db)
	assets := asset.NewSQLiteStore(db)
	// IP 企划(50 号票):建 ips 表 + 启动自愈迁移(存量收编,幂等);
	// 依赖 canvases/assets 的加列先就位 —— 列表顺序即装配顺序。
	ipStore := canvas.NewSQLiteIPStore(db)
	// 角色库(51 号票):三表空起步无迁移,表自含无同序依赖。
	characters := character.NewSQLiteStore(db)
	// 场景库/道具库(65 号票):资产库三类实体的第二、三类,各自两表空
	// 起步无迁移,表自含无同序依赖,随 characters 之后。
	scenes := scene.NewSQLiteStore(db)
	props := prop.NewSQLiteStore(db)
	// 音色台账(57 号票):空起步单表;characters 的 voice_id 加列迁移
	// 在各自 EnsureSchema 里幂等跑。
	voices := voice.NewSQLiteStore(db)
	tasks := canvastask.NewSQLiteStore(db, assets)
	// 画布助手会话(91 号票):单表空起步无迁移,无同序依赖,随 tasks
	// 之后(与 internal/migrations 对账装配清单同位)。
	assistantSessions := assistant.NewSQLiteStore(db)
	for _, s := range []interface {
		EnsureSchema(ctx context.Context) error
	}{
		auths, channels, keys, prices, usageLogs, videoTasks, musicTasks, templates, settingsStore, canvases, assets, ipStore, characters, scenes, props, voices, tasks, assistantSessions,
	} {
		if err := s.EnsureSchema(ctx); err != nil {
			db.Close()
			return nil, fmt.Errorf("ensure schema: %w", err)
		}
	}

	if err := ensureServiceKey(ctx, keys, &cfg); err != nil {
		db.Close()
		return nil, err
	}
	// 首启时把生成的 JWT secret / service key 落盘,之后的启动复用。
	if err := cfg.Save(dataDir); err != nil {
		db.Close()
		return nil, err
	}

	// 产物对象存储:本地卷为缺省驱动,settings 的 storage 行(19 号票)
	// 动态切 OSS/COS(23 号票);桌面装配行缺省即 local,零配置不受影响。
	// 建不出来只影响素材转存,不拦启动(与服务器形态一致)。dynamic 保留
	// 具体类型喂网关的 relay 转存;canvas 侧收接口 —— 不可用时保持真 nil,
	// 不让 typed-nil 骗过调用方的 nil 检查。
	assetsDir := filepath.Join(dataDir, "assets")
	var storage objectstore.Store
	var dynamic *objectstore.Dynamic
	if local, err := objectstore.NewFileSystem(assetsDir); err != nil {
		log.Printf("WARNING: 素材对象存储不可用(%v),生成产物将无法转存", err)
	} else {
		dynamic = objectstore.NewDynamic(local, settings.NewStorageReader(settingsStore))
		storage = dynamic
	}

	gatewayURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.GatewayPort)
	canvasURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.CanvasPort)
	canvasTarget, err := url.Parse(canvasURL)
	if err != nil {
		db.Close()
		return nil, err
	}

	base := config.Config{
		JWTSecret:             cfg.JWTSecret,
		GatewayBaseURL:        gatewayURL,
		CanvasServiceKey:      cfg.CanvasServiceKey,
		CanvasTaskConcurrency: cfg.CanvasTaskConcurrency,
		AssetStorageDir:       assetsDir,
	}
	gcfg := base
	gcfg.Name = "gateway"
	gcfg.Port = strconv.Itoa(cfg.GatewayPort)
	ccfg := base
	ccfg.Name = "canvas"
	ccfg.Port = strconv.Itoa(cfg.CanvasPort)

	pingers := map[string]health.Pinger{"sqlite": health.SQLite{DB: db}}

	gatewayApp, err := app.Assemble("gateway", "8080", func(r *gin.Engine, d app.Deps) {
		wiring.GatewayRoutes(r, d.Config, wiring.GatewayStores{
			Auth:            auths,
			Channels:        channels,
			Keys:            keys,
			Prices:          prices,
			UsageLogs:       usageLogs,
			VideoTasks:      videoTasks,
			MusicTasks:      musicTasks,
			PromptTemplates: templates,
			Settings:        settingsStore,
			// relay_persist(23 号票):桌面 SQLite 资产行 + 同一 Dynamic,
			// dynamic 为 nil(本地卷建不出)时不装配,直连照旧透传。
			Assets:  assets,
			Storage: dynamic,
		})
	}, app.WithConfig(gcfg), app.WithDB(db), app.WithPingers(pingers),
		app.WithHTTPHandler(func(h http.Handler) http.Handler {
			// 管理台源:/api → 网关自身,/canvas-api → 画布服务(与
			// admin-web 的 vite/nginx 代理同形)。
			return newOriginMux(h, adminSPA(), map[string]http.Handler{
				"/canvas-api": proxyTo(canvasTarget),
			})
		}))
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("assemble gateway: %w", err)
	}

	// 调用方 key 的进程内登记表(98 号票调用方付费):Agent 面落任务时登记、
	// worker 认领时取用,两边同一个实例。
	payers := canvastask.NewPayers()
	canvasApp, err := app.Assemble("canvas", "8081", func(r *gin.Engine, d app.Deps) {
		wiring.CanvasRoutes(r, d.Config, wiring.CanvasStores{
			Auth:       auths,
			Canvases:   canvases,
			IPs:        ipStore,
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
			// Agent 面(98 号票):API key 与画布任务同库;桌面版端口只听
			// 回环地址,外部 agent 从本机接 /agent/v1 与 /mcp。
			APIKeys: keys,
			Payers:  payers,
		}, canvastask.NewClient(gatewayURL, cfg.CanvasServiceKey), storage)
	}, app.WithConfig(ccfg), app.WithDB(db), app.WithPingers(pingers),
		app.WithHTTPHandler(func(h http.Handler) http.Handler {
			// 画布源:/api → 画布自身(与 canvas-web 的代理同形)。
			return newOriginMux(h, canvasSPA(), nil)
		}))
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("assemble canvas: %w", err)
	}

	return &Desktop{
		dataDir:  dataDir,
		cfg:      cfg,
		db:       db,
		auths:    auths,
		tasks:    tasks,
		storage:  storage,
		payers:   payers,
		canvases: canvases,
		voices:   voices,
		channels: channels,
		gateway:  gatewayApp,
		canvas:   canvasApp,
	}, nil
}

// Start binds both loopback listeners. A port conflict fails the whole boot
// synchronously(共识 Q6):调用方在窗口里明确报错,而不是静默换端口。
func (dt *Desktop) Start() error {
	if err := dt.canvas.Start(); err != nil {
		return fmt.Errorf("画布服务启动失败(端口 %s 被占用?):%w", dt.canvas.Config.Port, err)
	}
	if err := dt.gateway.Start(); err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		_ = dt.canvas.Stop(ctx)
		return fmt.Errorf("网关服务启动失败(端口 %s 被占用?):%w", dt.gateway.Config.Port, err)
	}

	// 画布 worker:孤儿回队 + 后台驱动;应用开启期间任务持续运行,
	// 下次启动由 RequeueRunning 恢复(与服务器形态同一套恢复语义)。
	dt.workerCtx, dt.workerSto = context.WithCancel(context.Background())
	if n, err := dt.tasks.RequeueRunning(context.Background()); err != nil {
		log.Printf("canvastask: requeue running: %v", err)
	} else if n > 0 {
		log.Printf("canvastask: requeued %d orphaned task(s) from the previous run", n)
	}
	// worker 与服务器形态同款带 storage(此前桌面漏挂:任务只留厂商地址
	// 行,不落自有对象存储)—— 产物经 Dynamic 转存,缺省仍本地卷。
	opts := []canvastask.WorkerOption{canvastask.WithConcurrency(dt.cfg.CanvasTaskConcurrency)}
	if dt.storage != nil {
		opts = append(opts, canvastask.WithStorage(dt.storage))
	}
	// 产物行随画布传导 IP 归属(50 号票);canvases 恒非 nil(nil 分支只
	// 是 worker 自身的宽容路径)。音色闭环的只读伴 store 同款挂上(57 号
	// 票:自动钉渠道、tts 读台账;桌面单库,渠道表本就就位)。
	if dt.canvases != nil {
		opts = append(opts, canvastask.WithCanvases(dt.canvases))
	}
	if dt.channels != nil {
		opts = append(opts, canvastask.WithChannels(dt.channels))
	}
	if dt.voices != nil {
		opts = append(opts, canvastask.WithVoiceLedger(dt.voices))
	}
	// 调用方付费(98 号票):与 Agent 面共用同一个登记表。
	if dt.payers != nil {
		opts = append(opts, canvastask.WithPayers(dt.payers))
	}
	worker := canvastask.NewWorker(dt.tasks, canvastask.NewClient(
		fmt.Sprintf("http://127.0.0.1:%d", dt.cfg.GatewayPort), dt.cfg.CanvasServiceKey,
	), opts...)
	go worker.Run(dt.workerCtx)
	return nil
}

// Shutdown gracefully stops worker, listeners and the database.
func (dt *Desktop) Shutdown() {
	if dt.workerSto != nil {
		dt.workerSto()
	}
	ctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	_ = dt.canvas.Stop(ctx)
	_ = dt.gateway.Stop(ctx)
	_ = dt.db.Close()
}

// Initialized reports whether the admin account exists yet — the shell
// auto-opens the admin console alongside the canvas on first run.
func (dt *Desktop) Initialized() bool {
	initialized, err := dt.auths.Initialized(context.Background())
	return err == nil && initialized
}

func (dt *Desktop) CanvasURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/", dt.cfg.CanvasPort)
}

func (dt *Desktop) GatewayURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/", dt.cfg.GatewayPort)
}
