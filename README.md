# 无限机缘(InfiniteChance)

![InfiniteChance Banner](docs/images/banner.png)

[English](README.en.md) | 简体中文

**无限机缘** 是一套自用的 ACG IP 打造平台(内含 LLM Token 网关):网关侧把多家厂商渠道聚合成一个 OpenAI 兼容中转入口,统一计价、额度与多渠道熔断调度;创作侧以 **IP 企划**为第一层组织——每个 IP 下挂通用无限画布,把提示词、生图、生视频、图片/视频分析、Agent 与规划节点(絵コンテ等)编排为节点工作流,任务后台常跑、产物落素材库并归属 IP。单管理员、单用户形态,Docker 一键部署,另有单文件 SQLite 桌面版。领域术语表见 [CONTEXT.md](CONTEXT.md)。

## 推荐模型组合

当前自用的一套组合:文本分析走千问,生图走腾讯云点播 AIGC,生视频走火山 Seedance,音色与台词合成走千问AI平台 Qwen-Audio-TTS。

| 用途 | 渠道 · 公开模型 | 参考价格 |
| --- | --- | --- |
| 聊天 / 分析节点 / Agent | 阿里 DashScope(OpenAI 兼容模式)· `qwen3.8-flash` | 官方牌价 ¥1/百万 token 输入、¥3/百万 token 输出 |
| 生图(文生图 / 图生图,支持透明背景) | 腾讯云点播 AIGC(`tencent-vod` 渠道)· `og-image-2.5` | 库内配价 $0.05/张(占位价;腾讯侧按「大模型图片处理」计费项出账,实价以账单为准) |
| 生视频(文生视频 / 图生视频) | 火山引擎方舟 · `seedance-2.0` | ≈ ¥1/秒,5 秒 1080p ≈ ¥5,仅成功计费 |
| 配乐(纯音乐整曲,异步任务) | 腾讯云 MPS 媒资 AIGC(`tencent-mps` 渠道,60 号票)· `MiniMaxMusic 3.0` / `Mureka instrumental_9.5` | 单价未公开,按资源包折算估价录入;按次计费,仅成功计费 |
| 歌曲(带歌词人声,异步任务) | 腾讯云点播 AIGC(`tencent-vod` 渠道勾 music 能力,62 号票)· `vod-minimax-music-3.0` / `vod-mureka-song-9` | VOD AIGC 音乐刊例未公开,估价录入;按次计费,仅成功计费 |
| 音效(≤30 秒短音频,同步端点) | 腾讯云点播 AIGC(`tencent-vod` 渠道勾 sfx 能力,61 号票)· `vod-kling-sfx` | Kling sfx 刊例未公开,估价录入;按秒计费(单价 × 秒),失败退款 |
| 音色(设计 / 克隆,审核后生效) | 千问AI平台(`dashscope` 渠道勾 audio 能力,56 号票)· `voice-enrollment` | 0.01 元/个(用户指南称免费,以账单为准);按次计费 |
| 台词合成(高品质,同步端点) | 千问AI平台 · `qwen-audio-3.1-tts-plus` | ¥1.4/万字符;按字符计费(汉字计 2),服务端自算 |
| 台词合成(低延迟,同步端点) | 千问AI平台 · `qwen-audio-3.1-tts-flash`(99 号票) | ¥1.5/百万 token 输入、¥12/百万 token 输出;按 Token 计费,按上游 usage 多退少补 |

参考价格为厂商牌价的近似;网关内的实际配价以管理台「模型价格」为准(curl 示例见 [docs/api.md](docs/api.md) 4.3),未配价模型一律 `model_not_priced` 拒绝,无静默兜底。

## 功能

**网关(gateway/server)** —— OpenAI 兼容中转,SDK `base_url` 指向 `http://localhost:8080/v1` 即用:

- 聊天 `POST /v1/chat/completions`:同步转发;`stream:true` 逐帧 SSE 透传不重组内容。计费按 token 单价 × 倍率,预扣 → 多退少补 → 失败退款。
- 生图 `POST /v1/images/generations`(JSON)/ `POST /v1/images/edits`(multipart):同步转发,按「次」计费(单价 × 尺寸系数 × 张数),只落 `images` 能力渠道。
- 视频 `POST /v1/videos/generations` + `GET/POST /v1/videos/tasks/{id}`(轮询/取消):异步任务契约,五态状态机(queued/running/succeeded/failed/canceled),仅成功计费,任务归属发放 key。
- 模型目录 `GET /v1/models`:合并全部启用渠道的公开模型,不受熔断影响。
- 多渠道调度与熔断:同一模型挂多渠道时按优先级分层故障转移、层内加权随机分流;每渠道独立熔断器(连续临时失败达阈值转 open → 冷却后 half-open 单飞探测),候选全部熔断时 503 `model_unavailable` 拒绝。
- 计价与额度:双轨计价(token 轨 / 按次·按秒轨,未配价模型一律 `model_not_priced` 拒绝),额度以微人民币记账(38 号票起单一币种人民币,存量不迁移、管理台重配),变动落流水;API key 为 `sk-` + 40 位随机串,仅存哈希,支持过期与吊销。
- 用量审计:请求级日志(渠道/模型快照、价格快照、上游错误摘要、`X-InfiniteChance-Source` 来源标记,画布来源形如 `canvas=<id> task=<…>`)+ `GET /admin/usage/summary` 按天/模型/渠道汇总,管理后台「用量审计」页可查明细与三种汇总桶。

**创作画布(canvas/server + canvas/web)**:

- IP 企划分组:进入应用第一层是 IP 卡片墙(封面/名称/一句话简介/画布数/最近更新),每个 IP 详情页下挂画布区与素材区;画布回归通用,新建画布仅填名称(画布可跨 IP 移动,历史产物留在原 IP,新产物随新 IP)。存量画布由启动自愈迁移收编进「默认 IP」,名称可改;历史遗留的画布类型值仅存库内、不再展示(53 号票起类型退役,详见 [ADR 0005](docs/adr/0005-universal-canvas-and-node-grouping.md))。
- vue-flow 编辑器:提示词/图片/视频/预演台/角色/絵コンテ/ネーム/关卡节点 + 连线,整图 JSON 乐观锁自动保存;编辑器顶栏「IP 名 / 画布名」面包屑。画布回归通用,节点全画布可用,工具栏添加按钮按「创作 / 规划」两组展示(53 号票起画布类型机制退役);絵コンテ分镜板按 cut 记画面、时长、台词与运镜注记,ネーム分镜稿按页/格两级结构记台词与大小格,关卡卡为卡内直接编辑的文档型规划工件(名称/目标/流程节拍/画面槽);三类规划节点的画面均可从素材库挑选或本机上传,絵コンテ与ネーム画面还可落成图片节点进生成链(关卡卡画面槽无落图)。
- 文生图与图生视频:canvas/server worker 编排(FIFO 认领、并发上限、失败重试、取消、重启孤儿回队恢复),浏览器关掉任务照跑;产物落素材库并写回节点,素材行随画布归属 IP,视频支持参考图与时长。
- 生成提示词与视频反推提示词:同步聊天调用、按 token 计费;管理端维护的技能,原提示词模板(含 `{topic}` 占位符)增删改即时生效,无缓存无同步。
- 素材库:任务成功即把产物转存自有存储(S3 兼容接口 `objectstore`,MVP 落地本地卷,不依赖厂商临时 URL);跨画布复用走内容寻址 `/assets/{id}/content`,素材按 IP 归属(产物经画布传导、上传挂 IP、0 = 全局),素材面板默认「本 IP + 全局」可切全部,与管理端素材页共用同一列表 API。

**管理后台(admin-web)**:仪表盘(双服务健康)、渠道(含一键连通测试)、API Keys(创建/吊销/额度充值/Agent 面开关)、用量审计、技能(提示词模板)、素材库。模型价格在管理台「模型价格」页维护(`/admin/prices`,含模型能力勾选),配价 curl 示例见 [docs/api.md](docs/api.md)。

## API 面

| 挂载点 | 鉴权 | 内容 |
| --- | --- | --- |
| gateway `/v1/*` | API key(Bearer `sk-…`) | OpenAI 兼容中转面,见上;错误统一 OpenAI error object,code 区分 `invalid_api_key` / `insufficient_quota` / `model_not_priced` 等 |
| gateway `/admin/*` | JWT 会话 | 渠道、API keys、模型价格、技能(提示词模板)的 CRUD,用量日志与汇总查询 |
| gateway `/auth/*` | `status`/`init`/`login` 公开,`me` 需 JWT | 单管理员会话 |
| canvas `/canvases` | JWT 会话 | 画布 CRUD + `PUT /:id/graph` 整图保存;`:id/tasks` 创建/查询/重试/取消;`:id/generate-prompt`、`:id/reverse-prompt` 同步动作 |
| canvas `/ips` | JWT 会话 | IP 企划 CRUD:列表带画布数(按最近更新排序),删除名下有画布/素材时 409 `ip_not_empty`,不级联 |
| canvas 目录端点 | JWT 会话 | `/image-models`、`/video-models`、`/prompt-templates`(仅启用)、`/prompt-models`(token 轨) |
| canvas `/assets` | 列表/删除需 JWT;`/:id/content` 公开 | 素材库;content 不挂鉴权是刻意的——`<img>/<video>` 元素带不了 Authorization 头,产物即厂商公开交付的媒体 |
| canvas `/agent/v1/*` | API key + agent 作用域(Bearer `sk-…`) | **Agent 面**(98 号票):把画布生成能力开放给外部 agent 的 REST 入口,与 `/mcp` 同一套能力;费用记在调用方 key 上;详见 [docs/agent-api.md](docs/agent-api.md) |
| canvas `/mcp` | 同上 | Agent 面的 MCP 端点(Streamable HTTP,无状态,26 个工具),接 Claude Code / Cursor 等 MCP 客户端 |

部署态反代:admin-web 的 `/api` → gateway、`/canvas-api` → canvas;canvas-web 的 `/api` → canvas;dev 代理同形。

## 结构

```
gateway/server   Go+Gin 网关入口(OpenAI 兼容 API)
canvas/server    Go+Gin 画布持久化与任务编排入口
canvas/web       Vue3 创作画布前端(:5174 dev / :8091 部署)
admin-web        Vue3 统一管理后台(:5173 dev / :8090 部署)
packages/api     前端共享请求层(@infinitechance/api)
packages/ui      前端共享组件(HealthCard 健康卡片)
deploy/          部署物:nginx 配置 + 备份/恢复脚本
desktop/         Wails v3 桌面壳(SQLite;画布主窗 + 管理台配置窗)
```

Go 侧单 module(`github.com/gachal/InfiniteChance`)、双入口;`internal/` 为两服务共享代码。前端为 pnpm workspace。

## 一键部署

全新机器只要装了 Docker:

```bash
cp .env.example .env   # 可选;所有配置项都有内置缺省
docker compose up -d --build
```

`.env` 在**仓库根目录**(与 `docker-compose.yml` 同级;点开头是隐藏文件,Finder 按 ⌘⇧. 或 `ls -a` 可见)。它不是自带文件——`cp` 之前不存在,compose 读取的只有这一个位置。

一条命令拉起六件套:MySQL、Redis、gateway、canvas,以及两个前端——Dockerfile 多阶段先在容器内 `pnpm build` 出两个 SPA 静态产物,再交给两个 nginx 运行时托管并反代对应后端;**运行时容器只含镜像与构建产物,不依赖宿主机源码、Node 或 pnpm**。

然后访问管理后台 `http://localhost:8090` 完成初始化引导(两步):

1. 创建唯一管理员账号(密码仅以 bcrypt 哈希入库);
2. 录入首个厂商渠道(OpenAI 兼容 BaseURL + 密钥 + 可选模型映射,可跳过)。

之后到「API Keys」创建一把**服务级 key**(画布服务调网关扣费生成所用的凭据)填入 `.env` 的 `CANVAS_SERVICE_KEY`,再 `docker compose up -d canvas`(env 改动需重建容器,光 restart 不生效)——画布的 AI 动作即可用(同一把服务级 key 也是 Agent 面生成任务的前提)。没配这把 key 时画布生成以 `gateway_unconfigured` 拒绝;key 没额度时节点上报 `insufficient_quota`(管理台 topup 充值)。key 必须是画布所指向的同一套网关签发的;不走界面也可 curl 发放(登录拿 JWT 后 `POST /admin/keys`,示例见 [docs/api.md](docs/api.md) 4.2)。

公网/长期部署:`openssl rand -hex 32` 生成 `JWT_SECRET` 填入 `.env`,并把 `JWT_SECRET_REQUIRED=true`(密钥缺失时服务拒绝启动)。全部可配项与注释见 [.env.example](.env.example)。

前端开发仍可走 dev 服务器(热更新):`pnpm install && make dev-admin`(:5173)/ `make dev-canvas`(:5174),经 vite 代理访问 8080/8081。本机直接跑后端服务(`go run ./canvas/server`)时同理要配服务级 key:进程环境 `export CANVAS_SERVICE_KEY=sk-…` 后再启动(网关不在缺省地址时另加 `CANVAS_GATEWAY_URL`,缺省 `http://localhost:8080`),否则画布生成同样以 `gateway_unconfigured` 拒绝。

## 桌面版

`desktop/` 把同样的两个服务装进一个原生应用(Wails v3 beta):**单进程、单 SQLite 文件——不需要 Docker、MySQL、Redis**(Redis 本就只承担健康检查 ping)。Agent 面同样可用:画布端口上的 `/agent/v1` 与 `/mcp`,本机 agent 用一把开通了 agent 面的 key 直连。画布是主窗口,管理台是按需打开的配置窗口(应用菜单,首启自动带开)。网关继续在 `127.0.0.1:8080` 提供 OpenAI 兼容 `/v1` 供外部 SDK 指向;端口经 `config.json` 的 `gateway_port`/`canvas_port` 修改,端口被占时启动明确报错而不是悄悄换口。

```bash
make desktop                                # 构建两个 SPA 并内嵌 → desktop/build/bin/InfiniteChance
open desktop/build/bin/InfiniteChance
```

数据落 OS 应用数据目录——macOS `~/Library/Application Support/InfiniteChance`、Windows `%APPDATA%\InfiniteChance`、Linux `~/.config/InfiniteChance`——内含 `app.db`、`assets/` 与 `config.json`;整目录拷贝即完整备份。首启自动开通画布服务级 key 并生成随机 `JWT_SECRET`;服务 key 被吊销后下次启动自动重新开通。桌面版数据与 Docker 栈互不通用(全新初始化;SQLite 双方言决策见 [ADR 0001](docs/adr/0001-sqlite-dual-dialect-stores.md))。开发模式:`make dev-desktop`,配 `INFINITECHANCE_DEV=1` 与 `INFINITECHANCE_DEV_CANVAS`/`INFINITECHANCE_DEV_ADMIN`(vite dev server 地址)可让窗口指向热更前端,`INFINITECHANCE_DATA_DIR` 可改挂数据目录。

## 端口

| 服务 | 端口 | 说明 |
| --- | --- | --- |
| admin-web(部署) | 8090 | 管理后台静态托管,初始化引导入口 |
| canvas-web(部署) | 8091 | 无限画布静态托管 |
| gateway/server | 8080 | 网关 API(OpenAI 兼容 `/v1`) |
| canvas/server | 8081 | 画布 API |
| admin-web(dev) | 5173 | 管理后台 dev 服务器 |
| canvas/web(dev) | 5174 | 画布前端 dev 服务器 |
| MySQL | 宿主机 3307 → 容器 3306 | 避开本机常见 3306 占用 |
| Redis | 宿主机 6380 → 容器 6379 | 避开本机常见 6379 占用 |

以上端口都可用 `.env` 覆写(`ADMIN_WEB_PORT`、`CANVAS_WEB_PORT`、`GATEWAY_PORT`、`CANVAS_PORT`、`MYSQL_PORT`、`REDIS_PORT`)。

宿主机直跑 Go 服务时(`go run ./gateway/server`),默认连接 `localhost:3306/6379`;若基础设施用的是 compose 映射出来的端口,设置:

```bash
export MYSQL_DSN='root:infinitechance@tcp(localhost:3307)/infinitechance?parseTime=true'
export REDIS_ADDR=localhost:6380
```

## 备份与恢复

`deploy/backup.sh` 把三处状态打包进一个带清单的目录(MySQL 一致性逻辑转储、Redis RDB、素材卷整卷 tar,附时间戳/git 提交/SHA-256 清单),`deploy/restore.sh` 把目录原样灌回运行中的栈(覆盖式,先确认再动手):

```bash
make backup                          # → backups/YYYYmmdd-HHMMSS/
make restore DIR=backups/YYYYmmdd-HHMMSS   # 追加 Y=1 跳过交互确认
```

两者都要求 compose 栈在运行(借助容器内的 mysqldump/redis-cli/tar,宿主机无需装任何数据库工具)。备份打包素材卷时 canvas 会停服数秒(防 tar 撕裂,在途画布任务随重启恢复机制照常重跑);跨三个存储间没有全局一致点,建议在低峰期执行。定期备份示例(每天凌晨 3 点):

```
0 3 * * * cd /path/to/InfiniteChance && deploy/backup.sh >> backups/backup.log 2>&1
```

恢复演练:备份 → `docker compose down -v` 清掉全部数据卷 → `docker compose up -d` → `deploy/restore.sh <目录> -y` → 验证登录、渠道、Redis 键与素材俱在。

## 健康检查契约

`GET /healthz`(两个服务相同),全部依赖可达返回 200,否则 503:

```json
{
  "service": "gateway",
  "status": "ok",
  "checks": {
    "mysql": { "status": "up" },
    "redis": { "status": "up" }
  }
}
```

依赖不可达时对应 `checks` 项为 `"status": "down"` 并带 `error` 摘要。compose 里 gateway/canvas 各挂了 `/healthz` 健康检查,两个前端容器等后端 healthy 才启动——页面打开即服务可用。

## 管理端鉴权

单管理员账号 + JWT 会话,网关与画布共用一套账号体系:

- **首次使用**:全新库访问管理后台时出现初始化引导,创建唯一管理员账号并顺路录入首个厂商渠道;初始化完成后引导不再出现。
- **登录**:网关校验账号密码后签发 HS256 JWT(有效期 7 天);无 token、签名不符或过期的请求一律返回标准 401(`{"error":{"code","message"}}` + `WWW-Authenticate`)。
- **跨服务校验**:canvas/server 用同一密钥校验网关签发的 JWT,`JWT_SECRET` 环境变量必须两个服务一致。compose 透传宿主机的 `JWT_SECRET`;未设置时两服务回退到内置开发密钥(仅限本地开发)。生产部署请设置 `JWT_SECRET` 并开启 `JWT_SECRET_REQUIRED=true`——后者会在密钥缺失时拒绝启动,避免带着公开密钥上线。

`GET /auth/status`、`POST /auth/init`、`POST /auth/login` 为公开端点;`GET /auth/me` 需 Bearer token(网关与画布均提供)。

## 常用命令

```bash
make up          # compose 拉起全栈(六个服务)
make down        # 停止(数据卷保留)
make backup      # 备份 MySQL/Redis/素材卷 → backups/<时间戳>/
make restore     # 从备份恢复(需 DIR= 参数,见上)
make test        # go vet + go test + pnpm -r test
make lint        # go vet + pnpm -r lint
```

配置经环境变量注入:`PORT`、`MYSQL_DSN`、`REDIS_ADDR`、`JWT_SECRET`(服务),compose 栈的端口/密码/密钥经 `.env` 注入(见 `.env.example`)。
