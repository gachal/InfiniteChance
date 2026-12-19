# Agent 面:REST 与 MCP 同一能力核心

2026-12-19,98 号票 plan-mode grilling 定案。用户要把画布里的全部生成能力开放给外部 agent(Claude Code、Cursor、自建 agent)调用,并要求同时提供 API 与 MCP 两种调用方式。仓库此前没有任何面向机器调用方的画布入口:生成只能走浏览器画布(JWT 面)或网关 `/v1`(原始模型,产物不转存)。

## Context

三件事迫使做架构取舍,而不是「给现有端点换个鉴权」:

- **画布层语义长在服务端,但入口长在浏览器**。任务校验、素材解引用、全景、IP 设定图拼装、产物转存都在 `internal/canvastask` 与 `internal/promptgen`,却嵌在 gin handler 里、挂在 JWT 面之后;外部 agent 没有 JWT,也不该有。
- **API key 没有作用域,画布任务用服务级 key 付费**。`/v1` 的 key 只能花自己的额度调原始模型;画布任务的全部上游调用由 worker 用服务级 key 发出。直接把 key 放进画布面,等于让任何一把 `/v1` key 都能读写画布库、并且花服务级 key 池的钱——额度挡不住失控的 agent。
- **网关异步任务按 key 校验归属**(`relay/video.go`、`relay/music.go`:`task.KeyID != key.ID` 即拒),而 key 只存哈希。「让调用方付费」因此不能用「worker 事后拿调用方 key 续轮询」以外的任何偷懒办法:明文 key 不存在库里,重启后就没了。

## Decision

1. **第四类路由面,一核两传**。画布服务新增 Agent 面:能力核心一个包(`internal/agentapi`),REST `/agent/v1/*` 与 MCP `/mcp`(Streamable HTTP,Stateless + JSONResponse)只是两个绑定层。工具清单、入参结构体、错误码同源;新增能力只写一次。
2. **鉴权复用 API key,加作用域开关**。`api_keys.agent_enabled`(缺省 0)决定一把 key 能否进入 Agent 面;`/v1` 与 `/admin`、`/auth` 的鉴权面照旧互不混用。Agent 面内任务读/取消/重试只认 `payer_key_id` 等于调用方的任务。
3. **调用方 key 付费**。任务行记 `payer_key_id`;worker 按任务取凭据(`gatewayFor`)——界面任务照旧服务级 key,agent 任务用进程内登记表里调用方的明文 key(只在内存、只活到任务终态、不进日志)。网关的预扣/结算/退款机制零改动。
4. **画布层能力取服务端语义,前端编排不移植**。预设表、玩法模板、元素绑定行留在前端;agent 自己写 prompt,文档列取值参考。IP 风格段可一键注入(复用 `canvas.StyleSegment`)。
5. **可选落画布 = 服务端只追加节点**。传 `canvas_id` 时,服务端在图 JSON 里追加一个符合前端约定 `data` 形状的节点并绑任务;结果回显由前端既有的「按 `task.node_id` 对账」承担。这是 ADR 0006「前端唯一写者」的**唯一例外**,且只追加、不改既有节点。
6. **无画布的 agent 任务是自由任务**。`canvas_id=0, ip_id=0, node_id=""`(ADR 0007 的同形第三态),产物落新前缀 `agent/{taskID}/{kind}.{ext}`,只进素材库。
7. **原始透传不另造抽象**。REST 侧就是网关 `/v1` 本身;MCP 侧四个 `raw_*` 工具把 `Authorization` 原样带到网关,不重试、不改写。

## Considered Options

- **只包一层网关 /v1 做 MCP**:实现最小,但没有画布语义、产物不转存(厂商地址约 24h 过期)、IP 设定图与提示词工具都够不着。用户在 grilling 中明确要「画布层 + 原始透传」。放弃。
- **agent 任务照界面走服务级 key,key 只做鉴权**:零计费改动、重启恢复与界面一致,但调用方 key 的额度形同虚设,失控的 agent 直接烧服务级 key 池并连带堵住界面生成。放弃;代价(重启中断在途 agent 异步任务,窗口 ≤ 15 分钟)已在票面点明并由用户过目。
- **网关加「代扣」:worker 用服务级 key 提交、请求头指定付费 key**:重启恢复最干净,但要在计费核心里引入「可代扣 key」这个新概念,并改动预扣/结算/退款全部路径——硬性约束 2 最敏感的地方。放弃。
- **调用方 key 加密落盘以跨重启续跑**:违反硬性约束 1 的精神(key 只存哈希)。放弃。
- **stdio 传输**:远程 Docker 部署用不上,桌面版之外都要本机装二进制;用户裁定 HTTP 内嵌。放弃。
- **agent 落画布走助手回执(ADR 0006 的前端应用)**:需要浏览器在线接单,外部 agent 没有前端。放弃。

## Consequences

- 新增一个依赖(官方 MCP Go SDK)与一个新包;画布服务首次持有 apikey store(与网关同库,`EnsureSchema` 幂等)。
- `canvas_tasks` 多两个事实:`payer_key_id` 与「自由任务」第三态;凡按 `canvas_id=0` 分支的代码要同时看 `ip_id`(worker 归属、转存键、来源标记三处已处理,新代码同此纪律)。
- 画布服务仍是单实例形态:调用方 key 的登记表在进程内存,多实例会让认领任务的实例拿不到凭据(与现有 worker 单实例假设一致)。
- 服务重启会让在途的 agent 异步任务失败并带 `remote_task_id`;agent 用同一把 key 走网关查询或取消即可结算,然后重试。
- 画布图多了一个服务端写入点。整文档乐观锁保证旧标签页不会悄悄覆盖;但用户若在冲突横幅点「以我的版本覆盖」,agent 追加的节点会丢——与今天多窗口编辑的行为一致。
- 文档义务:`docs/agent-api.md` 为两种调用方式的唯一叙述源;`CONTEXT.md` 新词条「Agent 面」「agent 作用域」「调用方付费」「agent 任务」;`AGENTS.md` 硬性约束 5、7 同步。

## 实现注记(2026-12-19,`feat/98-agent-api-mcp`)

落地时与票面不一致或票面没写到的几处,以本节为准:

- **落画布的顺序是「先落任务行、后追加节点」**(票面写的是先追加节点、落任务失败再补偿删节点)。节点 id 在落行前铸好,任务行的 `node_id` 与稍后追加的节点是同一个,图里不会出现「有节点没任务」的空壳;追加失败则把刚落的任务关成 canceled(`abandon`——视频任务已挂远端句柄时先经调用方 key 取消,释放预扣)。
- **付费任务有 2 秒登记宽限**:`Payers.Bind` 发生在任务行落库之后,worker 的认领可能抢在登记前面。`gatewayFor` 对落行不满 2 秒的任务等登记;落行已久的任务(重启后的孤儿)不等,当场按「调用方 key 不可用」失败。重启中断实测复现:日志 `requeued 1 orphaned task`,任务失败并带 `remote_task_id`,随后经 Agent 面取消退款。
- **MCP 工具的 ctx 桥接到 HTTP 请求 ctx**:SDK 的 `PropagateRequestCancellation` 只对协议 ≥ 2026-07-28 生效,否则客户端断开后服务端会把 `wait_seconds` 等满;`addTool` 用 `context.AfterFunc` 在请求结束时取消工具 ctx。
- **jsonschema 标签的首个无空白 token 不能含 `=`**(SDK `AddTool` 启动即 panic):入参描述一律以不含 `=` 的中文短句起头。
- **`raw_images` 只包 `generations`**:`edits` 是 multipart 端点,不在透传里;带参考图走 `generate_image`。
- **`create_voice` 与 `character_sheets` 都不落画布**:音色节点的台账绑定在前端,设定图产物归 IP 库。
- **界面「重试」对付费任务直接拒绝**(403 `agent_paid_task`):JWT 面手里没有调用方明文 key,回队只会以「调用方 key 不可用」再失败一次。`Handlers.RetryTask` 以「付费任务的凭据已登记」为回队前提(Agent 面先登记再调)。界面「取消」不受影响:轮询循环发现本地行已终态,会用调用方 key 补取消远端任务并退款(既有兜底)。
- **`list_canvases` 不带节点数**(列表是轻查询,不加载图 JSON);`list_assets` 的 `canvas_id=0` 不是筛选项。
- REST 的 kind 名是 `character_sheets`(与 MCP 工具同名);票面「对外契约」里的 `character_sheet` 作废。
- 自由任务的来源标记同时带 `agent=<keyID> task=<ct_…>` 与 `via=agent`——前者定归属,后者让审计筛 `via=agent` 一网打尽画布与自由两种 agent 任务。提示词四件套与原始透传同此纪律:`agent=<keyID> … via=agent` / `agent=<keyID> via=raw`。

### 评审轮(双轴 code-review)后的修订

- **登记表带「代」号,worker 按代号释放**:行先于旧协程的释放变成 failed,agent 恰在这中间原地重试并重新登记的话,按 taskID 裸删会把新登记删掉,重试的任务随即以「调用方 key 不可用」再失败一轮。现在每次 `Bind` 取一个进程内单调的代号,`gatewayFor` 把取用的代号带回,`Run` 用 `ReleaseIf(taskID, gen)` 只释放那一代;凭据不可用的路径反过来「先释放再落失败」(行还是 running,不可能有别的代登记在途)。有变异验证的测试钉住(`TestWorkerLateReleaseKeepsRetriedBinding`)。
- **任务列表的状态过滤下推进存储查询**(`ListByPayer(ctx, keyID, status, limit)`):原先先按 limit 截断再在内存里筛,`?status=failed&limit=20` 只能看到最近 20 条里的失败者。
- **音频三类拒绝 `inject_ip_style=true`**(400):画面风格段对声音没有意义,静默忽略会让 agent 以为注入过了;`ip_id` 仍有意义(产物归该 IP 企划)。
- **音频节点 `source` 的判据取 canvastask 提交裁决的同一份**:`audio_ref` + `lyrics` = 同曲换词,只有 `audio_ref` = 翻唱;`cover_strength` 是旋钮,不参与判别(实现初期曾以它判别,与任务形状错位)。
- **台词合成的 `model` 只是声明**:合成恒用音色登记的 `target_model`;声明不一致当场 400(否则 agent 以为换了模型、却按另一个模型计费),省略时任务行与节点写实际用的那个。
- **`raw_chat` 是「不改写」的唯一例外**(票面已裁定强制非流式):注入 `stream=false`、拒绝 `stream=true`;代价是 body 经 `map[string]any` 往返,大于 2^53 的整数会失真(实际聊天请求体不出现)。
- **migrations 留底是两对四个文件**,不是票面写的一个:WP-A 的 `261219_api_keys_agent_enabled.*` 与 WP-D 的 `261219_canvas_tasks_payer_key_id.*`(一次 schema 变更一对,82 号票纪律)。
