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
