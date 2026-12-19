# Agent 面:给外部 agent 的生成能力(API 与 MCP)

98 号票([ADR 0009](adr/0009-agent-face-rest-and-mcp.md))。画布服务多了一类**面向机器调用方**的路由面:外部 agent(Claude Code、Cursor、自建脚本)用一把 API key 就能调用画布里的全部生成能力。REST 与 MCP 是同一套能力的两个入口——入参、错误码、任务形状完全相同,按顺手的用。

- **REST**:`/agent/v1/*`,普通 JSON over HTTP,任何能发请求的语言都能接。
- **MCP**:`/mcp`,Streamable HTTP(无状态形态),接 Claude Code、Cursor 这类 MCP 客户端,共 26 个工具。

能做的事:文生图 / 图生图、全景图、视频(文生 / 首尾帧 / 多模态参考)、配乐 / 歌曲 / 翻唱 / 同曲换词、音效、台词合成、音色创建、角色设定图成套生成、提示词生成 / 视频反推 / 媒体分析 / 歌词翻译;可选把产物落成画布节点;原始透传到网关 `/v1`。

不做的事:修改或删除既有节点与连线、上传素材(参考媒体给 http(s) 地址或已有素材引用)、画布前端的编排(预设表、玩法模板、元素绑定行——agent 自己写提示词)。

## 一、开通

1. **管理台**:「网关管理 → API Key 管理」新建 key 时勾选**「允许 agent 面」**;已有 key 在列表的「Agent 面」列点开关。存量 key 缺省关闭,不会自动获得画布访问权。
2. **API**(JWT 会话面):

```bash
# 新建时就开通
curl -X POST $GATEWAY/admin/keys -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"my-agent","initial_quota_cny":50,"agent_enabled":true}'
# → {"id":6,"name":"my-agent","prefix":"sk-Ab3dEf7h","quota_cny":50,"agent_enabled":true,"key":"sk-…(仅此一次)",…}

# 开关一把已有 key
curl -X PUT $GATEWAY/admin/keys/6/agent -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"enabled":false}'
```

3. **前提**:画布服务配置了 `CANVAS_SERVICE_KEY`(见 [README](../README.md))——生成任务由画布服务的 worker 执行,没有它任务类调用一律 503 `gateway_unconfigured`;提示词类与原始透传不受影响(它们只用调用方自己的 key)。

**费用记在这把 key 的额度上**。预扣、结算、退款与网关 `/v1` 同一套流水;额度不足时上游拒绝会原样带回(`insufficient_quota`)。给 agent 用的 key 建议单独建、单独定额。

## 二、地址与鉴权

| 部署形态 | REST 基址 | MCP 端点 |
| --- | --- | --- |
| 直连画布服务 | `http://<host>:8081/agent/v1` | `http://<host>:8081/mcp` |
| 经 canvas-web 反代(Docker 栈) | `http://<host>:8091/api/agent/v1` | `http://<host>:8091/api/mcp` |
| 桌面版(只听本机回环地址) | `http://127.0.0.1:<canvas_port>/agent/v1` | `http://127.0.0.1:<canvas_port>/mcp` |

桌面版画布端口见其 `config.json` 的 `canvas_port`(缺省 8081);经桌面的 `/api` 前缀访问也行(`/api/agent/v1`、`/api/mcp`)。

两个入口同一份鉴权:请求头 `Authorization: Bearer sk-…`,key 须有效且开通了 agent 面。

**错误体**(两个入口同形,REST 是 HTTP 状态码 + JSON,MCP 是 `isError` 结果里的同一段文本):

```json
{"error":{"code":"agent_scope_required","message":"这把 API key 未开通 Agent 面,请在管理台 key 页打开「允许 agent 面」"}}
```

| HTTP | code | 含义 |
| --- | --- | --- |
| 401 | `missing_api_key` / `invalid_api_key` / `key_revoked` / `key_expired` | 没带 key / 不对 / 已吊销 / 已过期(与网关 `/v1` 同码) |
| 403 | `agent_scope_required` | key 有效但未开通 agent 面 |
| 400 | `invalid_request` | 入参不合法,`message` 写明哪个字段 |
| 400 | `model_not_priced` | 模型名不在能力清单里或未配价 |
| 404 | `not_found` | 画布 / 节点 / IP / 角色 / 任务 / 素材不存在(别人的任务与不存在的任务同答) |
| 409 | `task_not_cancelable` / `task_not_retryable` | 任务状态不允许(非视频的进行中任务不可取消;只有失败任务可重试。取消一个已终态的任务不报错,原样返回) |
| 409 | `node_id_conflict` / `version_conflict` | 落画布撞节点 id / 画布正被频繁修改,重试即可 |
| 413 | `request_too_large` | 请求体超限(参考媒体不要内联 base64) |
| 502 | `upstream_error` | 提示词类调用被网关拒绝,`message` 带上游原话(额度不足的 `insufficient_quota` 也走这里) |
| 502 | `gateway_unreachable` | 原始透传连不上网关 |
| 502 | `gateway_response_too_large` | 原始透传的网关应答超过 32 MiB(要大图就落 `response_format` 之外的参数,或改走 `generate_image`:产物转存后回 `asset.url`) |
| 503 | `gateway_unconfigured` | 画布服务未配 `CANVAS_SERVICE_KEY` |

## 三、REST

### 3.1 五分钟跑通

```bash
export CANVAS=http://127.0.0.1:8081      # 部署态经反代:http://<host>:8091/api
export AGENT_KEY=sk-…                     # 开通了 agent 面的 key

# 0) 能力清单:每类能用的模型名、单价、入参上限、使用要点 —— 模型名从这里取
curl -s $CANVAS/agent/v1/capabilities -H "Authorization: Bearer $AGENT_KEY"

# 1) 提交一张图,并在同一个请求里等到出图(wait_seconds 最长 300)
curl -s -X POST $CANVAS/agent/v1/tasks -H "Authorization: Bearer $AGENT_KEY" \
  -H "Content-Type: application/json" -d '{
    "kind": "image",
    "prompt": "一只戴圆框眼镜的橘猫坐在书堆上,水彩插画,留白构图",
    "model": "og-image-2.5",
    "size": "1024x1024",
    "wait_seconds": 120
  }'
```

真实应答(2026-12-19 实测,61 秒出图;此处带了 `"canvas_id": 41` 所以有 `node_id`):

```json
{
  "task_id": "ct_267d28f1a149334ed9fa621e0e9c17aa",
  "kind": "image",
  "status": "succeeded",
  "model": "og-image-2.5",
  "prompt": "一只戴圆框眼镜的橘猫坐在书堆上,水彩插画,留白构图",
  "canvas_id": 41,
  "node_id": "image-1797648706661-8e0b76cd",
  "ip_id": 0,
  "seconds": 0,
  "instrumental": false,
  "attempts": 1,
  "asset": {
    "id": 775,
    "kind": "image",
    "ref": "/api/assets/775/content",
    "url": "https://<自有存储>/canvases/41/ct_267d28f1a149334ed9fa621e0e9c17aa/image.png"
  },
  "created_at": "2026-12-19T02:51:46.662049Z",
  "updated_at": "2026-12-19T02:52:47.524942Z"
}
```

产物在 `asset`:`url` 可直接下载(自有存储的永久地址;未配公网地址时回落厂商原址,约 24 小时有效),`ref` 可以原样回填任何工具的参考输入。

### 3.2 端点总表

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/agent/v1/capabilities` | 能力清单:各类模型名与单价、入参上限、使用要点 |
| GET | `/agent/v1/canvases` | 画布列表(挑 `canvas_id` 用;轻查询,不带图) |
| GET | `/agent/v1/canvases/{id}` | 一张画布的结构:节点清单(id、类型、位置、摘要)与连线 |
| GET | `/agent/v1/ips?ip_id=` | IP 企划库:风格段、角色(带造型变体)、场景、道具 |
| GET | `/agent/v1/voices` | 音色台账(`generate_speech` / speech 用其中 `status` 为 `OK` 的) |
| GET | `/agent/v1/assets?kind=&canvas_id=&limit=&offset=` | 素材库(新到旧;limit 缺省 50、上限 200) |
| POST | `/agent/v1/tasks` | 提交生成任务,请求体里的 `kind` 决定是哪一种 |
| GET | `/agent/v1/tasks?status=&limit=` | 自己的任务列表(新到旧) |
| GET | `/agent/v1/tasks/{id}?wait_seconds=` | 自己的一个任务,可在时限内等它到终态 |
| POST | `/agent/v1/tasks/{id}/cancel` | 取消进行中的视频任务 |
| POST | `/agent/v1/tasks/{id}/retry` | 失败任务原地重试(id 不变) |
| POST | `/agent/v1/prompt/generate` | 按技能模板生成提示词(同步) |
| POST | `/agent/v1/prompt/reverse` | 从视频反推提示词(同步) |
| POST | `/agent/v1/media/analyze` | 分析图片或视频(同步) |
| POST | `/agent/v1/lyrics/translate` | 外文歌词译中文(同步) |

成功一律 200;`wait_seconds` 等到终态时也是 200,状态在响应体的 `status` 里。「自己的任务」= 这把 key 付费的任务;界面上建的任务不在这里,另一把 key 的任务与不存在的任务同答 404。

### 3.3 提交任务:`POST /agent/v1/tasks`

八种 `kind`,公共参数对所有带生成的种类通用:

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `kind` | string | **必填**:`image` `panorama` `video` `music` `sfx` `speech` `voice` `character_sheets` |
| `canvas_id` | integer | 把产物落成这张画布的节点;不给 = 不落画布,只进素材库。与 `ip_id` 同给时以 `canvas_id` 为准(IP 取画布所属) |
| `node_id` | string | 绑定到画布里**已有**的节点(须与 `canvas_id` 同给);不给则服务端新建节点 |
| `position` | `{x, y}` | 新建节点的画布坐标;不给落在图最右一列再往右 |
| `inject_ip_style` | boolean | `true` = 在 `prompt` 前加上所属 IP 的画面风格段(落画布时取画布所属 IP;不落画布时配 `ip_id`)。只对 `image` / `panorama` / `video` 生效;`music` / `sfx` / `speech` 给 `true` 直接 400 |
| `ip_id` | integer | 不落画布时产物归这个 IP 企划;对 `image` / `panorama` / `video` 同时是风格注入的 IP |
| `wait_seconds` | integer | 0–300,缺省 0 = 立即返回;>0 时在时限内等到终态 |

请求体**严格解析**:某个 `kind` 用不到的字段会直接 400 并点名(例如给视频任务写了 `image_refs`),不会被静默丢弃。

**`image`** —— 文生图 / 图生图

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `prompt` | string | **必填**,画面描述,≤ 8000 字 |
| `model` | string | **必填**,取自 `capabilities.image.models` |
| `size` | string | 分辨率如 `2048x2048`;不传走厂商缺省 |
| `background` | string | `transparent` = 透明背景 |
| `image_refs` | string[] | 参考图(≤ 9):给了即图生图;每项是 http(s) 地址或 `asset.ref` |

**`panorama`** —— 全景生图(源图恰好一张)

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `image_ref` | string | **必填**,全景的源图:http(s) 地址或 `asset.ref` |
| `model` | string | **必填**,取自 `capabilities.panorama.models` |
| `prompt` | string | 可留空(原生全景上游不吃提示词,非空只作溯源) |

**`video`** —— 文生视频 / 首尾帧 / 多模态参考

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `prompt` | string | **必填**,≤ 8000 字 |
| `model` | string | **必填**,取自 `capabilities.video.models` |
| `size` / `ratio` | string | 分辨率档(如 `1080p`)、宽高比(如 `16:9`、`9:16`);不传走厂商缺省 |
| `seconds` | integer | 时长 1–100;不传 = 自动 |
| `refs` | object[] | 结构化参考,每项 `{url, kind, role}`:`kind` ∈ `image` / `video` / `audio`;`role` ∈ `first_frame`(≤1)/ `last_frame`(≤1)/ `reference_image`(≤9)/ `reference_video`(≤1)/ `reference_audio`(≤1),三类 reference 合计 ≤9。不给 `refs` = 文生视频 |

首帧 / 尾帧与多模态参考在多数厂商处**互斥、不可混用**(71 号票实证);带 `refs` 时「图生视频(首尾帧)」与「全模态参考」二选一。各模型的支持面以厂商口径为准,不支持时上游 4xx 原样带回。

**`music`** —— 配乐 / 歌曲 / 翻唱 / 同曲换词四种形态,靠参数组合区分

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `model` | string | **必填**,取自 `capabilities.music.models` |
| `prompt` | string | 音乐描述,≤ 2000 字;除同曲换词(`audio_ref` + `lyrics` 都给)外**必填** |
| `instrumental` | boolean | `true` = 纯音乐(缺省);`false` + `lyrics` = 歌曲 |
| `lyrics` | string | 歌词 ≤ 3500 字;`instrumental=true` 时不能给 |
| `audio_ref` | string | 参考音频(http(s) 地址或 `asset.ref`):只给它 = 翻唱;与 `lyrics` 同给 = 同曲换词 |
| `cover_strength` | number | 0–1,同曲换词的旋律保持强度(越高越贴原曲);只对支持的同曲换词模型生效 |

判别口径与画布对话框的提交裁决同一份:`audio_ref` + `lyrics` → 同曲换词;只有 `audio_ref` → 翻唱;`lyrics` + `instrumental=false` → 歌曲;其余 → 配乐。`cover_strength` 是旋钮,不参与判别。落画布时音频节点的 `source` 按此落(`relyric` / `cover` / `song` / `music`)。

**`sfx`** —— 音效:`text`(必填,≤ 2000 字)、`model`(必填,`capabilities.sfx.models`)、`seconds`(**必填**,1–30)。

**`speech`** —— 台词合成:`text`(必填,≤ 600 字)、`voice_ledger_id`(必填,`voices[].id`,`status` 为 `OK` 的才可用)、`model`(可省略:合成恒用音色的 `target_model`;给了则须与之一致,否则 400)、`instruction`(可选演绎指令,≤ 500 字)。计费按该模型所配轨道:按字符(如 `qwen-audio-3.1-tts-plus`)或按 Token(如 `qwen-audio-3.1-tts-flash`,按上游 usage 多退少补);`capabilities` 里该模型的 `price` 标明是哪一种。

**`voice`** —— 创建音色(不落画布,只回 `voice_ledger_id`)

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `mode` | string | **必填**:`design`(文字描述设计)或 `clone`(样本克隆) |
| `name` | string | **必填**,≤ 255 字 |
| `target_model` | string | **必填**,将来合成台词用的模型(`capabilities.voice.models`) |
| `preview_text` | string | **必填**,试听文本 15–200 字 |
| `voice_prompt` | string | `design` 必给:音色描述,≤ 500 字 |
| `sample_ref` | string | `clone` 必给:样本音频,**必须是素材的 `asset.ref`** |
| `wait_seconds` | integer | 同上 |

**`character_sheets`** —— 角色设定图成套生成(产物归 IP 库,不落画布)。提示词由服务端按「类型模板 + 角色事实 + 造型变体 + IP 风格段」拼装,与画布抽屉同一条链。

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `character_id` | integer | **必填**,`ips[].characters[].id` |
| `variant_id` | integer | **必填**,该角色下某个造型变体的 id |
| `sheet_types` | string[] | 可多选:`三视图` `多视图` `表情集` `色板` `光照色板` `姿态`;不传 = `三视图`;每个类型一个任务 |
| `model` | string | **必填**,取自 `capabilities.image.models` |
| `size` / `background` | string | 同 `image` |
| `image_refs` | string[] | 参考图(≤ 9),如该角色已有的设定图 |
| `wait_seconds` | integer | 整批共享的等待预算 |

### 3.4 任务视图

生成类调用的返回就是任务视图,终态之前与之后字段齐全,agent 不必再查别处:

| 字段 | 说明 |
| --- | --- |
| `task_id` | `ct_` 开头;重试不变,凭它查 / 取消 / 重试 |
| `kind` | `image` `video` `music` `sfx` `tts` `voice`(全景与设定图的 kind 也是 `image`,看 `scene_type` / `ip_id` 区分) |
| `status` | `queued` → `running` → `succeeded` / `failed` / `canceled` |
| `error` | 失败原因(`failed` 时有) |
| `asset` | 产物 `{id, kind, ref, url}`,成功后非空 |
| `canvas_id` / `node_id` / `ip_id` | 任务落在哪:画布任务有 `canvas_id` + `node_id`(`ip_id` 恒 0,IP 归属看画布);不落画布时三者全空,给了 `ip_id` 则产物归该 IP(`ip_id` 有值) |
| `remote_task_id` | 网关侧任务号(`vt_`),视频 / 音乐类受理后出现,找管理员对账时用 |
| `voice_ledger_id` | 音色创建任务的产物:台账 id,`speech` 用它 |
| `attempts` | 已尝试次数 |

### 3.5 查询、等待、取消、重试、列表

```bash
# 读一个任务,最多等 60 秒让它到终态;到点没完也会带着当前状态回来(不报错)
curl -s "$CANVAS/agent/v1/tasks/ct_267d…?wait_seconds=60" -H "Authorization: Bearer $AGENT_KEY"

# 列自己的任务,只看失败的(状态过滤先于 limit:不会只看最近几条里的失败者)
curl -s "$CANVAS/agent/v1/tasks?status=failed&limit=20" -H "Authorization: Bearer $AGENT_KEY"

# 取消进行中的视频任务(网关侧同步取消并全额退预扣);其余种类回 409,
# 已到终态的任务原样返回 200(幂等,不报错)
curl -s -X POST "$CANVAS/agent/v1/tasks/ct_6616…/cancel" -H "Authorization: Bearer $AGENT_KEY"

# 失败任务原地重试:id 不变,这把 key 重新成为付费方
curl -s -X POST "$CANVAS/agent/v1/tasks/ct_9e2d…/retry" -H "Authorization: Bearer $AGENT_KEY"
```

### 3.6 提示词四件套(同步,直接回文本)

| 端点 | 请求体 | 应答 |
| --- | --- | --- |
| `POST /prompt/generate` | `topic`(必填)、`model`(必填,`capabilities.prompt.models`)、`template_id?`(技能 id,`capabilities.templates`)、`history?`(`[{role, content, media?}]`)、`media?`(`[{ref, kind}]`,≤ 4 图 + 1 视频)、`character_ids?`、`character_section?`、`canvas_id?` / `ip_id?`、`node_id?` | `{"text": "…", "character_section": "…"}`(续写会话时把 `character_section` 原样回传) |
| `POST /prompt/reverse` | `video_url`(必填)、`model`(必填)、`canvas_id?` / `ip_id?` | `{"text": "…"}` |
| `POST /media/analyze` | `media_url`(必填)、`media_kind`(`image` / `video`,必填)、`model`(必填) | `{"text": "…"}` |
| `POST /lyrics/translate` | `text`(必填,≤ 3500 字)、`model`(必填) | `{"text": "…"}` |

实测:

```bash
curl -s -X POST $CANVAS/agent/v1/lyrics/translate -H "Authorization: Bearer $AGENT_KEY" \
  -H "Content-Type: application/json" \
  -d '{"text":"Stars keep falling down the lane\nI keep driving anyway","model":"qwen3.8-flash"}'
# → {"text": "繁星一路坠街旁\n我仍驾车向远方"}
```

## 四、MCP

端点 `/mcp`,Streamable HTTP 的**无状态形态**:每个 POST 自成一次会话,不回 `Mcp-Session-Id`,应答是 `application/json`;GET / DELETE 回 405。请求须带 `Content-Type: application/json`,且 `Accept` 同时含 `application/json` 与 `text/event-stream`(协议对这型传输的硬性要求)。

### 4.1 接入

任何支持 Streamable HTTP 的 MCP 客户端都是三样东西:端点 URL、请求头 `Authorization: Bearer sk-…`、传输类型 http。以两个常见客户端为例(标志名以各自文档为准):

```bash
# Claude Code
claude mcp add --transport http infinitechance-canvas \
  http://127.0.0.1:8091/api/mcp --header "Authorization: Bearer ${AGENT_KEY}"
```

```json
// Cursor(~/.cursor/mcp.json)
{
  "mcpServers": {
    "infinitechance-canvas": {
      "url": "http://127.0.0.1:8091/api/mcp",
      "headers": { "Authorization": "Bearer sk-…" }
    }
  }
}
```

不带 SDK 的裸 JSON-RPC(也适合先用 curl 探一眼):

```bash
H=(-H "Authorization: Bearer $AGENT_KEY" -H "Content-Type: application/json"
   -H "Accept: application/json, text/event-stream" -H "MCP-Protocol-Version: 2025-06-18")

# 握手(服务端在这里下发使用说明)
curl -s $CANVAS/mcp "${H[@]}" -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{
  "protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"0"}}}'
# → {"result":{"protocolVersion":"2025-06-18",
#     "serverInfo":{"name":"infinitechance-canvas","title":"InfiniteChance 画布生成能力","version":"1.0.0"},
#     "instructions":"这是 InfiniteChance 画布服务的生成能力面(…)",
#     "capabilities":{"logging":{},"tools":{"listChanged":true}}}}

# 工具表
curl -s $CANVAS/mcp "${H[@]}" -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'

# 调一个工具
curl -s $CANVAS/mcp "${H[@]}" -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{
  "name":"list_canvases","arguments":{}}}'
```

用官方 Go SDK 写客户端(其他语言的 SDK 同理):

```go
client := mcp.NewClient(&mcp.Implementation{Name: "my-agent", Version: "0"}, nil)
session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
    Endpoint: "http://127.0.0.1:8091/api/mcp",
    HTTPClient: &http.Client{Transport: bearerTransport{token: agentKey}}, // 注入 Authorization 头
})
res, _ := session.CallTool(ctx, &mcp.CallToolParams{Name: "generate_image",
    Arguments: map[string]any{"prompt": "…", "model": "og-image-2.5", "wait_seconds": 60}})
```

### 4.2 工具表(26 个)

工具的入参与第三节的同名字段一致(MCP 一类一个工具,没有 `kind`);每个工具的 `inputSchema` 随 `tools/list` 下发,字段说明都在里面。

| 分类 | 工具 | 用途 |
| --- | --- | --- |
| 发现与读取 | `list_capabilities` | 能力清单(模型名、单价、上限、要点)——开工前先调它 |
| | `list_canvases` | 画布列表,给 `canvas_id` 挑落点 |
| | `read_canvas` | 一张画布的节点与连线(绑已有节点前查 `node_id`) |
| | `list_ip_assets` | IP 企划库(风格、角色与造型变体、场景、道具) |
| | `list_voices` | 音色台账 |
| 素材 | `list_assets` | 素材库(`asset.ref` 可回填参考输入) |
| 生成 | `generate_image` | 文生图 / 图生图(`image_refs`) |
| | `generate_panorama` | 全景生图(源图一张) |
| | `generate_video` | 视频(文生 / `refs` 结构化参考) |
| | `generate_music` | 配乐 / 歌曲 / 翻唱 / 同曲换词 |
| | `generate_sfx` | 音效(1–30 秒) |
| | `generate_speech` | 台词合成(用 `voice_ledger_id`) |
| | `create_voice` | 创建音色,成功后回 `voice_ledger_id`(不落画布) |
| | `generate_character_sheets` | 角色设定图成套生成(回 `tasks[]`) |
| 文本 | `generate_prompt` | 按技能模板生成提示词 |
| | `reverse_prompt` | 视频反推提示词 |
| | `analyze_media` | 分析图片 / 视频 |
| | `translate_lyrics` | 外文歌词译中文 |
| 任务 | `get_task` | 读自己的任务,可 `wait_seconds` 等待 |
| | `list_tasks` | 自己的任务列表 |
| | `cancel_task` | 取消进行中的视频任务 |
| | `retry_task` | 失败任务原地重试 |
| 原始透传 | `raw_chat` | body 原样打网关 `/v1/chat/completions`(不支持流式) |
| | `raw_images` | body 原样打 `/v1/images/generations`(文生图;要参考图用 `generate_image`) |
| | `raw_videos` | `action`: `submit` / `get` / `cancel`,对应 `/v1/videos` 三端点 |
| | `raw_audio` | `action`: `speech` `sfx` `music_submit` `music_get` `voice_create` `voice_get` `voice_delete` |

### 4.3 结果与错误

- 成功:`structuredContent` 就是第三节里的应答(任务视图、能力清单……);列表类包成对象(`{"canvases": […]}`、`{"tasks": […]}`、`{"assets": […]}`、`{"ips": […]}`、`{"voices": []}`)。同步文本类四个工具给 `{"text": "…"}`,同时把正文放进文本内容。
- 业务失败:`isError: true`,文本是与 REST 同形的错误体 `{"error":{"code","message"}}`——按 `code` 分支: `invalid_request` / `not_found` 改参数,`model_not_priced` 换 `list_capabilities` 里的模型名,`task_not_retryable` / `task_not_cancelable` 是状态不允许,`gateway_unconfigured` 找管理员。
- 入参不合法(缺必填、类型不对):SDK 在进工具之前就按 `inputSchema` 拦下,同样是 `isError`。

```bash
curl -s $CANVAS/mcp "${H[@]}" -d '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{
  "name":"generate_image","arguments":{"prompt":"x","model":"nope"}}}'
# → {"result":{"content":[{"type":"text","text":"{\"error\":{\"code\":\"model_not_priced\",\"message\":\"模型 nope 未配置计价,请先在管理端配置价格\"}}"}],"isError":true}}
```

## 五、任务模型与等待

生成类调用都返回任务。任务由画布服务的 worker 执行,与界面上的任务共用一个队列,**调用方断开不影响任务**。

- **`wait_seconds`(0–300)只是便利**:在时限内等任务到终态;到点没完、或调用方中途断开,都如实带回当前状态与 `task_id`,任务照常在跑。拿到 `queued` / `running` 就再调一次 `get_task`(或 REST 的 `GET /tasks/{id}?wait_seconds=`),**不要重复提交**。
- 生图是同步调用(实测约一分钟);视频与音乐是分钟级的异步任务。MCP 客户端普遍有请求超时,建议单次 `wait_seconds` ≤ 60;REST 脚本可以一次等满 300。
- **服务重启会中断在途的 agent 异步任务**(调用方凭据只存在画布服务的进程内存里):任务转 `failed`,`error` 里带网关任务号,形如
  `Agent 面调用方 key 不可用(服务重启后内存登记丢失),任务中断;网关任务 vt_… 的预扣可由调用方用同一把 key 查询或取消以结算,然后重试`。
  照提示做即可:用同一把 key 取消该网关任务把预扣退回来(REST 直接打网关 `POST /v1/videos/tasks/{vt_…}/cancel`,MCP 用 `raw_videos` 的 `cancel`),然后重新提交。界面上建的任务不受重启影响。

## 六、参考媒体引用

所有参考输入(`image_refs`、`image_ref`、`refs[].url`、`audio_ref`、`sample_ref`、`video_url`、`media_url`)只收两种形态:

1. **http(s) 地址** —— 厂商能直接拉取的公网地址;
2. **素材引用 `asset.ref`** —— `/api/assets/{id}/content`,任何工具返回的 `asset.ref` 与 `list_assets` 的行都有,服务端解出真实地址(内容寻址路径只在画布服务内有意义,所以别把它直接交给上游模型)。

内联 `data:` URI 一律拒绝(进不了网关的媒体契约);要用自己的图,先经别的途径传成 http(s) 地址,或先用 `generate_image` 落进素材库再引用。参考条目的先后顺序即参考序,提示词里的「图1 / 图2」按下标对应。

## 七、落画布(可选)

带 `canvas_id` 的生成会在画布里落一个节点并把任务绑上去:

- 不给 `node_id`:服务端**新建**一个节点(`image` / `video` / `panorama` / `audio` 四类之一,按产物种类),id 形如 `image-1797648706661-8e0b76cd`;位置取 `position`,不给就落在图最右一列再往右。
- 给 `node_id`:绑定到已有节点,不动图。
- 打开这张画布时,前端按 `task.node_id` 对账,把产物回填进节点——实测落位的图片节点与界面上生成的节点显示无异。

这是服务端对画布图的**唯一写入点**,且只追加:既有节点与连线一个字节都不改。打开着的这张画布下次保存会撞上整文档乐观锁,出现既有的冲突横幅(与多窗口编辑一致)。不落画布的生成是「自由任务」,只进素材库,`list_assets` 能查到。

`create_voice` 与 `character_sheets` 不落画布:前者只回 `voice_ledger_id`,后者的产物归 IP 库。

## 八、原始透传

需要画布层没包的网关能力(流式聊天、`b64_json`、改写端点特有的参数……)时直接用网关:

- **REST**:就是网关的 `/v1` 本身(`http://<gateway>:8080/v1`),同一把 key,见 [api.md](api.md) 第三章。
- **MCP**:`raw_chat` / `raw_images` / `raw_videos` / `raw_audio` 四个工具,`body` 原样作为对应端点的 JSON 请求体,**不重试、不改写**,调用方 key 与来源标记带到网关。

原始透传的结果是 `{"status": <网关状态码>, "body": <网关应答原文>}`:网关的 4xx / 5xx(含额度不足)也作为正常结果带回(`status` 非 2xx),不算工具错误,agent 自己看 `body.error`。`raw_*` 的产物不转存、不进素材库、不落画布——它就是网关的直连行为。

## 九、计费与审计

- Agent 面上的一切花费记在**调用方这把 key** 的额度上:生成任务(预扣 → 结算 / 退款)、提示词类调用、原始透传。管理台「API Key 管理」的「额度记录」逐条可见。实测一把新 key 跑完全套:

  | 流水 | 变动 | 说明 |
  | --- | --- | --- |
  | `estimate` | −0.036 | 一次 1024×1024 生图的预扣(按次计价,差额为零不另落结算) |
  | `estimate` / `refund` | −0.1296 / +0.1296 | 视频任务提交预扣,取消后全额退回 |
  | `estimate` / `settle` | −0.000453 / −0.000235 | 歌词翻译:按 token 预扣、按实报结算 |

- 审计(「用量审计」页)靠来源标记区分:界面任务 `canvas=<id> task=<ct_…> node=<节点id>`,agent 任务在其后多一段 ` via=agent`;不落画布的 agent 任务 `agent=<keyID> task=<ct_…> via=agent`;提示词类 `agent=<keyID> canvas=<id> gen=<动作> via=agent`;原始透传 `agent=<keyID> via=raw`。筛选栏没有单独的 agent 档,按来源关键字搜 `agent=` 即可。
- 未配价的模型一律拒绝(`model_not_priced`),不做静默兜底;`list_capabilities` 里的模型名就是当前可用的全集。

## 十、已知边界

- 画布服务重启中断在途的 agent 异步任务(见第五节),窗口 ≤ 15 分钟;重新提交即可。
- 画布服务是单实例:调用方凭据的登记表在进程内存里,多实例会让认领任务的实例拿不到凭据。
- 画布界面的「重试」按钮不能重试 agent 任务(界面的 JWT 面手里没有调用方的明文 key):服务端直接拒绝——403 `agent_paid_task`,提示让 agent 在 Agent 面重试,或在界面上重新生成。界面的「取消」不受影响:本地关行后,worker 会用调用方 key 补取消远端任务并退款。
- `raw_images` 只包文生图(`generations`);图生图的 `edits` 是 multipart,用 `generate_image` 带 `image_refs`。
- 音效 / 台词 / 音色的可用模型取决于网关的音频渠道是否配置;取不到时 `capabilities` 里对应 `models` 为空并在 `notes` 里说明。
- 落画布只支持图片 / 视频 / 全景 / 音频四类节点;音频节点的翻唱参考(`ref_asset_id`)只在给的是素材引用时物化。
