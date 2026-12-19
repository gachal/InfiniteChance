# 98 Agent 面:画布生成能力做成 REST + MCP 给外部 agent 调用(2026-12-19 plan-mode grilling 定案)

Type: feat
Status: implemented(2026-12-19 定案并当日实现于 feat/98-agent-api-mcp,未并 main、未 push;任务图见「实现分解」,落地偏差与验证见文末「实现注记」)

## Question

用户原话:「将画布中各种生成能力做成 mcp 和 api,然后生成文档,最后告诉我这 2 种怎么调用,目标是给 agent 使用调用生成能力」。

四个偏好分叉由用户当场裁定:

- **MCP 传输**:Streamable HTTP 内嵌画布服务(不是 stdio,不做两者)。
- **能力口径**:画布层生成为主 + 网关原始模型端点透传。
- **结果落点**:可选落画布——传 `canvas_id` 时产物作为节点出现,不传只返回自有存储地址。
- **鉴权凭据**:复用 API key,加「允许调用 agent 面」的作用域开关,计费记在该 key 的额度上。

摸底结论(2026-12-19):

- 生成只有两条路:浏览器画布(前端拼好 prompt 后 `POST /canvases/:id/tasks`,`internal/canvastask/handler.go:268`)与网关 `/v1`(原始模型,产物不转存)。仓库里没有任何 MCP / OpenAPI 形态的外部入口(全仓 grep 零命中,go.mod 无 MCP 依赖)。
- 画布任务全程由 worker 用**服务级 key** 调网关(`canvastask/worker.go` 共 15 处 `w.gateway.X`);API key 没有任何作用域概念(`apikey.Key` 只有名称/哈希/额度/有效期/吊销)。
- 网关的异步任务读取**校验 key 归属**:`internal/relay/video.go:644`、`music.go:678`(`task.KeyID != key.ID` 即拒)。调用方付费因此必须在任务整个生命周期都用调用方 key;而 key 只存 SHA-256 哈希(`AGENTS.md` 硬性约束 1),明文只能留在进程内存。
- 画布层的服务端语义 = canvastask 六类任务(image/video/voice/tts/music/sfx)+ 全景(image + `scene_type`)+ IP 设定图(`iptask.go` 的 `BuildSheetPrompt`)+ 提示词四件套(`promptgen`)+ 风格段(`canvas.StyleSegment`);对话框的预设表、玩法模板、元素绑定行都在前端 TS(`composer.ts`、`presets.ts`、`composerElements.ts`)。
- 画布图是整文档乐观锁的一列 JSON(`canvas.go:64` `SaveGraph`),服务端今天从不写图(ADR 0006「前端唯一写者」)。前端加载与轮询时按 `task.node_id` 找节点并把结果补进节点 `data`(`composer.ts:434` `mediaSyncPatch`、`:490` `audioSyncPatch`、`panorama.ts:111`);旧标签页下次保存撞 409 走现有冲突横幅(`useAutosave.ts:63`),不会悄悄覆盖。
- 官方 Go SDK `github.com/modelcontextprotocol/go-sdk` 已到 v1.9.1:`mcp.NewStreamableHTTPHandler` 不检查 URL 路径(可挂任意路径),`StreamableHTTPOptions{Stateless: true}` 下 GET/DELETE 回 405,`JSONResponse: true` 以 application/json 应答。

## 定案

- **面与传输**:画布服务新增第四类路由面 **Agent 面**,能力核心一个包(`internal/agentapi`),挂两个传输——REST `/agent/v1/*` 与 MCP `/mcp`(Streamable HTTP,Stateless + JSONResponse)。两个传输只做绑定与应答,行为同源。
- **鉴权**:`Authorization: Bearer sk-…` → key 有效(未吊销未过期)→ `api_keys.agent_enabled = 1`;否则 401 四码(`missing_api_key` / `invalid_api_key` / `key_revoked` / `key_expired`)或 403 `agent_scope_required`。存量 key 缺省关闭;管理台 key 页勾选开通,`PUT /admin/keys/:id/agent {enabled}`。错误形状沿用 `{"error":{"code","message"}}`。任务读/取消/重试/列表只认 `payer_key_id` 等于调用方的任务——界面任务不经此面。
- **计费(调用方 key 付费)**:agent 任务的上游调用带调用方自己的 key,预扣/结算/退款全走这把 key 的额度流水,与服务级 key 池隔离。实现:`canvas_tasks.payer_key_id`(0 = 界面任务,存量零变化)+ 进程内登记表 `canvastask.Payers`(taskID → 明文 key,不落盘不进日志,1h TTL 兜底)+ `Worker.gatewayFor(task)` 按任务取凭据。
- **能力口径**:画布层全部生成能力(八类媒体 + 四个提示词工具)+ 四个原始透传工具。原始透传在 REST 侧就是网关 `/v1` 本身(同一把 key,见 `docs/api.md` 第三章),不另设代理路由;MCP 侧是 `raw_*` 工具。
- **结果落点**:传 `canvas_id` = 落画布(给 `node_id` 则绑定已有节点,否则服务端追加一个新节点再绑任务);不传 = 自由任务(`canvas_id=0, ip_id=0, node_id=""`,与 ADR 0007 同形),产物只进素材库。`create_voice` 不落画布(音色节点的台账绑定逻辑在前端)。
- **落画布机制**:服务端对图 JSON **只追加节点、不改既有节点**。节点形状镜像前端约定——image/video `{url:"", note:"", prompt, model}`(`composer.ts:419` `resultNodeData`),panorama `{ref_asset_id, url:"", model}`,audio `{asset_id:0, source, …元数据}`(`graph.ts:358` `initialData`);id 形如 `{type}-{毫秒}-{hex}`;位置取 `position`,缺省「图最右 + 320,按节点数级联 120」。`SaveGraph` 撞 `ErrVersionConflict` 重读重试至多 5 次。顺序:校验 → 追加节点 → 落任务;落任务失败则补偿删除节点。结果回显由前端既有对账承担(打开画布即见)。
- **对象键与来源标记**:自由任务产物新前缀 `agent/{taskID}/{kind}.{ext}`(三分归档 → 含 `ips/` 的五分);来源标记:界面任务不变,agent 任务加 `via=agent`,自由任务 `agent=<keyID> task=<ct>`。
- **等待语义**:`wait_seconds`(0–300,缺省 0)——0 立即返回 `task_id`;>0 长轮询到终态或超时返回当前状态。缺省取 0 是刻意的:阻塞调用被客户端超时打断会丢 `task_id`,agent 可能重复提交。
- **对外契约**:
  - REST base `http://<canvas>:8081/agent/v1`:`GET capabilities | canvases | canvases/:id | ips | voices | assets`;`POST|GET tasks`;`GET tasks/:id?wait_seconds=`;`POST tasks/:id/cancel | retry`;`POST prompt/generate | prompt/reverse | media/analyze | lyrics/translate`。`POST tasks` 以 `kind` 判别(image | panorama | video | music | sfx | speech | voice | character_sheet)。
  - MCP `http://<canvas>:8081/mcp`,共 26 个工具——发现/读取 5:`list_capabilities` `list_canvases` `read_canvas` `list_ip_assets` `list_voices`;素材 1:`list_assets`;生成 8:`generate_image` `generate_panorama` `generate_video` `generate_music`(配乐/歌曲/翻唱/同曲换词)`generate_sfx` `generate_speech` `create_voice` `generate_character_sheets`;文本 4:`generate_prompt` `reverse_prompt` `analyze_media` `translate_lyrics`;任务 4:`get_task` `list_tasks` `cancel_task` `retry_task`;原始透传 4:`raw_chat` `raw_images` `raw_videos` `raw_audio`。
  - 生成类公共参数:`canvas_id?` `node_id?` `position?{x,y}` `inject_ip_style?`(默认 false;画布任务取画布所属 IP,自由任务配 `ip_id?`)`wait_seconds?`。
  - 任务视图:`{task_id, kind, status, model, prompt, canvas_id, node_id, seconds, lyrics, instrumental, scene_type, attempts, error, asset:{id, kind, ref, url} | null, voice_ledger_id, remote_task_id, created_at, updated_at}`;`asset.ref` 形如 `/api/assets/{id}/content`,可直接回填任何工具的参考输入。
- **文档义务**:新增 `docs/agent-api.md`(中文,两种调用方式各一套可照抄的用例);`docs/api.md` 加「六、Agent 面」短节;`README.md` API 面表加两行与开通步骤;`CONTEXT.md` 新词条并修订「服务级 key」「素材对象键」「画布助手」;`AGENTS.md` 硬性约束 5、7 同步;[ADR 0009](../../../docs/adr/0009-agent-face-rest-and-mcp.md)。

## 裁量与注记

- **调用方 key 付费的代价**:服务重启会中断在途的 agent 异步任务(视频/音乐,窗口 ≤ 15 分钟)——任务按失败收尾,原因带 `remote_task_id`,agent 可用同一把 key 走网关查询/取消结算后重试;界面任务不受影响。备选「与界面共用服务级 key 池」实现更小、无此代价,但 key 额度挡不住失控的 agent;定案时已向用户点明。
- **「前端唯一写者」的唯一例外**:agent 面追加节点是服务端对图 JSON 的唯一写入点。旧标签页若点「以我的版本覆盖」会丢掉 agent 节点(与今天多窗口行为一致,不另设防护)。
- **预设表、玩法模板、元素绑定行不移植**:agent 自己写 prompt,文档列出取值参考;IP 风格段可一键注入(复用 `canvas.StyleSegment`,与对话框开关默认关闭一致)。
- **原始透传不重试不改写**:符合硬性约束 8「不在调用处自创重试逻辑」;`raw_chat` 强制非流式。
- **agent 任务与界面任务共用 worker 队列**(FIFO,并发同 `CANVAS_TASK_CONCURRENCY`);画布服务因此仍需单实例(登记表在进程内存,与现状一致)。
- **画布服务首次持有 apikey store**:与网关同库,`EnsureSchema` 幂等;桌面版把已有的 `keys` store 传入即可。
- **新依赖一个**:官方 MCP Go SDK v1.9.1。

## Out of Scope

- stdio 传输;素材上传工具(用 http(s) 地址或 `raw_images`);删除类工具;审计页 agent 筛选;画布图的其他写操作(改节点、连线);预设表移植;OpenAPI yaml;nginx 配置改动(现有 `/api/`、`/canvas-api/` 别名已能到达新路由)。

## 验证点

- 抽函数提交后 `go test ./internal/canvastask/...` 全绿且 `handler_test.go` 零改动。
- 新测试:agentapi(作用域四码 + 403、REST、MCP 用 SDK 内存传输测 `tools/list` 与 `tools/call` 错误形状、raw 透传断言 Authorization 透传且不重试、落画布节点形状与冲突重试);canvastask(`Payers`、`gatewayFor`、重启失败、来源标记、双方言 `payer_key_id`);apikey(双方言 `SetAgentEnabled`);admin-web 开关用例。
- `make test`、`make lint`、`make build`。
- 端到端(本机 compose 栈):管理台勾选 key → curl 生图 → 轮询到 `succeeded` 且 `url` 可下载;视频任务取消后额度流水出现 refund;传 `canvas_id` 后浏览器打开画布 35 看到节点与结果;重启画布服务复现在途中断提示;MCP 先 curl `initialize` / `tools/list`,再用真实 MCP 客户端连上完成一次生图。

## 实现分解(任务图)

依赖顺序:A → (B ∥ E ∥ C) → D → F → G。每格一个实现包,各自 worktree、各自分支,完成后并入 `feat/98-agent-api-mcp`。

- **WP-A 基础设施**(无依赖):`internal/apierr` 新增可返回的 `Error{Status, Code, Message}` 与 `Respond(c, err)`,现有 gin 助手改为其薄包装;`internal/apikey` 加 `Key.AgentEnabled`、双方言 `EnsureSchema` 加列 `agent_enabled`(缺省 0)、`Store.SetAgentEnabled(ctx, id, enabled)`、管理面 `POST /admin/keys` 收 `agent_enabled?` + 新增 `PUT /admin/keys/:id/agent {enabled}`,各包测试替身补方法;`migrations/261219_agent_face.sql` 与 `.sqlite.sql` 留底(两列,不执行)。
- **WP-B canvastask 抽服务函数**(依赖 A;行为不变,现有测试零改动):`Handlers.Create` 与四个子创建器 → `Submit(ctx, scope TaskScope{CanvasID, NodeID, IPID}, payerKeyID int64, in SubmitInput) (Task, error)`;`IPCreate` → `SubmitSheet(ctx, ipID, payerKeyID int64, in SheetInput) (Task, error)`;`Cancel`/`Retry` 的核心抽成 `CancelTask(ctx, gw Gateway, task Task) (Task, error)` / `RetryTask(ctx, id string, canvasID int64) (Task, error)`;gin handler 只剩绑定与应答,错误全部是 `*apierr.Error`、HTTP 响应逐字节不变。`SubmitInput`/`SheetInput` 的 json 标签沿用现有 wire 形状。目录:`ModelHandlers` 的 `listTrack`/`ListVideos` 抽成 `ImageCatalog(ctx, capability) (ModelCatalog, error)` / `VideoCatalog(ctx) (ModelCatalog, error)`(`ModelCatalog{Models []string; Prices map[string]pricing.PriceSummary}`),gin handler 调用它们。`Submit` 接受 `CanvasID=0` 的自由作用域(HTTP 层照旧先校验画布存在与 `node_id` 非空),并把 `payerKeyID` 落到 `Task.PayerKeyID`。
- **WP-E promptgen 抽核心函数**(依赖 A;行为不变):`Generate`(非流式)/`Reverse`/`Analyze`/`TranslateLyrics` → `GenerateText(ctx, gw Gateway, scope Scope{CanvasID, IPID int64; NodeID string}, in GenerateInput) (GenerateResult{Text, CharacterSection string}, error)` / `ReverseText` / `AnalyzeText` / `TranslateText`(同签名形);`CanvasID=0` 合法 = 无画布作用域(IP 归属校验按 `scope.IPID`,0 时 `character_ids` 必空);`ModelHandlers.List` → `PromptCatalog(ctx) (ModelCatalog, error)`;`CatalogHandlers.List` → `TemplateCatalog(ctx) ([]TemplateOption, error)`。入参结构体的 json 标签沿用。
- **WP-C 管理台与共享包**(依赖 A):`packages/api` 的 `ApiKeyRecord.agent_enabled`、`CreateApiKeyInput.agent_enabled?`、`updateApiKeyAgent(id, enabled)`;`admin-web/src/views/KeysView.vue` 创建表单加「允许 agent 面」勾选,列表加开关与徽标;组件用例。
- **WP-D 调用方付费与自由任务**(依赖 B):`canvas_tasks.payer_key_id` 双方言加列;`canvastask.Payers`(Bind/Resolve/Release,TTL);`Client.WithKey`;`Worker.gatewayFor(task)`——`PayerKeyID=0` 走原 `w.gateway`,有登记走调用方 key 的克隆,`PayerKeyID≠0` 且无登记(重启后)按失败收尾并带 `remote_task_id`;15 处 `w.gateway.X` 改走它,音乐后台排空先取克隆再释放登记;来源标记三态;`asset.AgentObjectKey`/`TransferAgent`(`agent/{taskID}/{kind}.{ext}`)与 `worker.archive` 第三分支。
- **WP-F agentapi 包与装配**(依赖 A、B、E、D):`scope.go`(RequireScope + Caller)、`service.go`、`nodelanding.go`、`input.go`(json + jsonschema 同源)、`rest.go`、`mcp.go`(Stateless + JSONResponse,业务错误回 `CallToolResult{IsError: true}`,`Instructions` 写推荐流程)、`raw.go`;`wiring.CanvasStores.APIKeys` + `CanvasRoutes` 末尾挂载;`canvas/server/main.go` 构造 apikey store 并跑 EnsureSchema;`desktop/runtime.go` 传 `keys`。
- **WP-G 文档与回写**(依赖 F):`docs/agent-api.md`、`docs/api.md`、`README.md`、`CONTEXT.md`、`AGENTS.md`、`.scratch/infinite-chance/map.md`,并把本票 Status 翻 `implemented`、补实现注记。

## 实现注记(2026-12-19)

集成分支 `feat/98-agent-api-mcp`,A → (B ∥ E ∥ C) → D → F → G 全部落地,随后做了一轮双轴 code-review(标准轴两个评审员分 Go 核心层 / Agent 面传输层与文档,规格轴一个评审员对本票逐条核对)并修完发现。与票面不一致处以 [ADR 0009 实现注记](../../../docs/adr/0009-agent-face-rest-and-mcp.md) 为准,摘要:

- 落画布顺序改为「先落任务行、后追加节点,失败则关闭任务」。
- 付费任务加 2 秒登记宽限(worker 认领抢在登记前面时不判死)。
- MCP 工具 ctx 桥接到请求 ctx(客户端断开即结束等待);jsonschema 标签首个 token 不能含 `=`。
- `raw_images` 只包 `generations`;`create_voice` 与 `character_sheets` 不落画布。
- 界面「重试」对付费任务直接拒绝(403 `agent_paid_task`)。
- `list_canvases` 不带节点数;`list_assets` 的 `canvas_id=0` 不是筛选项;REST kind 名是 `character_sheets`(票面「对外契约」里的 `character_sheet` 作废)。
- migrations 留底是两对四个文件(`261219_api_keys_agent_enabled.*`、`261219_canvas_tasks_payer_key_id.*`),不是票面写的一个。
- `.scratch/infinite-chance/map.md` 自 03 号票起不再维护(Decisions 停在 02),未加 98 号行。

评审轮修掉的真问题:

- **付费任务重试与登记释放的竞态**:行先于旧协程的释放变成 failed,其间 agent 原地重试并重新登记的话,按 taskID 裸删会删掉新登记。登记表加「代」号,worker 用 `ReleaseIf` 只放自己取用的那一代;变异验证的测试钉住。
- **任务列表的状态过滤发生在 LIMIT 之后**:`?status=failed&limit=20` 只看得到最近 20 条里的失败者。过滤下推进 `ListByPayer(ctx, keyID, status, limit)`(双方言)。
- **音频节点 `source` 的判据与任务裁决不一致**:改为与 canvastask 提交裁决同一份(`audio_ref` + `lyrics` = 同曲换词)。
- **`inject_ip_style` 对音乐 / 音效 / 台词被静默忽略**:改为 400(文档承诺的就是「用不到的字段直接 400」)。
- **提示词四件套的来源标记少了 `via=agent`**:审计按 `via=agent` 筛会漏掉它们;已补。
- **台词合成的 `model` 被静默忽略**(恒用音色的 `target_model`):改为可省略、给了须一致,否则 400。
- `CancelTask` 补查路径丢了 404 映射(抽函数时顺手改掉的,当前不可达);删掉无人调用且注释失真的 `RemoveNode` / `RawResult.Failed`;两处英文注释中文化。
- 「admin-web 开关用例」:admin-web 没有组件测试基建(35 号票裁掉 happy-dom),把乐观更新 / 失败回滚 / 忙时忽略抽成不依赖组件的 `useAgentToggle`,补三条单测。

验证:

- `go test ./...` 全包通过(含连 3307 的 MySQL 集成测试);`go vet` 仅剩 desktop 的 Wails 链接告警(存量)。前端 `pnpm -r lint` / `test` / `build` 全绿(canvas-web 1072、packages/api 76、admin-web 3;两个 SPA 的 `vue-tsc` 通过)。
- 端到端(宿主机直跑新二进制 + compose 的 MySQL/Redis,真实渠道):
  - REST:文生图 61s 成功 → COS `canvases/41/…/image.png`,节点落画布 41;自由任务 → `agent/ct_…/image.png`;图生图(素材引用)成功;歌词翻译回文本。
  - 计费:全部记在调用方 key(生图 −0.036;视频预扣 −0.1296、取消后 +0.1296 退回;歌词翻译按 token 预扣结算);来源标记带 `via=agent`。
  - 重启:在途任务 `requeued 1 orphaned task` → 失败并带 `remote_task_id` → Agent 面取消退款。
  - MCP:裸 JSON-RPC(initialize / tools/list 26 个 / isError 形状 / 无鉴权 401 / Accept 不对 400)+ 官方 Go SDK 客户端(协议 2026-07-28)连通并调通工具。
  - 浏览器:画布 41 里落位节点显示产物(前端对账);管理台 key 页「Agent 面」列与开关双向(关 → REST / MCP 403 `agent_scope_required` 而 `/v1` 仍 200)。
  - 评审修复后用重建的二进制又跑了一轮冒烟:`?status=failed&limit=1` 取到较早的失败任务(过滤先于 limit);MCP `initialize` + `tools/list` 26 个、`generate_speech` 的必填只有 `text` 与 `voice_ledger_id`;音乐任务带 `inject_ip_style` → 400 点名;提示词生成的用量来源 `agent=6 canvas=0 gen=prompt via=agent`;画布界面的重试打在 agent 付费的失败任务上 → 403 `agent_paid_task`,Agent 面重试 → 200 回队。

遗留(部署欠账):

- Docker 栈的 canvas(:8081)/ admin-web(:8090)/ canvas-web(:8091)容器仍是旧镜像,要重建后 Agent 面才在部署环境出现;桌面版要 `make desktop` 重出包。
- 存量 key 缺省关闭 agent 面,要在管理台逐把开通。
- 未并 main、未 push,等指令。
