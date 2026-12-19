# 99 台词合成 token 轨:接入 qwen-audio-3.1-tts-flash(2026-12-19 plan-mode 定案)

Type: feat
Status: implemented(2026-12-19 定案并当日落码于 feat/99-tts-token-track,**未提交**;同批带上 56 号票 adaptor 契约勘误。验证已跑通(2026-12-19):gofmt/go build/go vet、`make test`、`make lint`、`pnpm -r build`(vue-tsc)全绿;假上游严格性经两处变异验证(adaptor 改回旧形状 → 对应用例变红,已还原),relay 音频用例 `-race` 干净。待办:提交两笔、`make up --build` 与配价、真 key 全链与浏览器点验)

## Question

用户原话:「添加模型 qwen-audio-3.1-tts-plus,文档参考:<https://www.qianwenai.com/models/qwen-audio-3.1-tts-plus?region=cn-beijing&service-site=asia-pacific-china>」,计划首轮被驳回后追加:「同时添加 qwen-audio-3.1-tts-flash 的支持」。

摸底结论(2026-12-19,三份官方原文逐字段查证):

- **两个模型的网关/画布链路早已接通**。56/57/88 号票落地后生产代码零处硬编码模型名——模型 = 渠道 `model_map` + 价格行,`qwen-audio-3.1-tts-plus` 正是 56 号票的测试夹具名。真正缺的是三件事:adaptor 请求体与官方契约不符、flash 的计费轨道不存在、部署侧配置从未落地。
- **56 号票 adaptor 契约错误(从未被真 key 验证,测试假上游照实现写所以一直绿)**。官方三页原文(「Qwen-Audio-TTS HTTP API」「音色设计 API 参考」「Qwen-Audio 与 CosyVoice 音色复刻 HTTP API 参考」)一致给出:
  - 合成体 `POST {base}/api/v1/services/audio/tts/SpeechSynthesizer`,全部字段在 **`input` 下**(`text/voice/format/sample_rate/language_hints/instruction`),**没有顶层 `parameters` 段**;现实现把 `language_hints/format/sample_rate` 放在 `parameters` 下。
  - 音色定制体 `{model:"voice-enrollment", input:{action, target_model, …}}`——`action` 与业务字段全部嵌在 **`input` 下,没有 `mode` 字段**;现实现上送扁平的顶层 `action/mode`。设计模式:`voice_prompt`(必选,≤500)+`preview_text`(必选,15–200)+`prefix`(必选,≤10 位字母数字)+顶层 `parameters{sample_rate, response_format}`(可选,预览音频格式);复刻模式:`audio`(或旧参 `url`,必选)+`prefix`,**schema 里没有 `preview_text`**。
  - 应答:创建返回 `{output:{voice_id, target_model?, preview_audio?{data, sample_rate, response_format}}}`——**没有 `status`**(复刻创建只有 `voice_id`);查询详情在复刻 API 下**不带 `voice_id`**(音色设计 API 下带);删除 `output:{}`。网关对外契约承诺的 `status/target_model/preview_audio.format` 都得由 adaptor 归一补齐(56 号票验证点里挂着的「create 响应字段完备性」正是这条)。
  - 合成应答 `usage`:`input_tokens/output_tokens/total_tokens`(**flash 按输入+输出 Token 计费;plus 按字符计费但同样回 Token 字段**),`characters`。
- **flash 走 Token 计费,而网关把台词合成钉死在字符轨**。千问AI平台模型页定价:flash 输入 ¥1.5 / 输出 ¥12(每百万 Token),RPM 180,免费额度 100 万 Token;plus 1.4 元/万字符,免费 1 万字符。现有三处硬钉字符轨:网关 `CreateSpeech` 的轨道守卫、`AudioModels` 目录的轨道过滤、画布 `submitTtsTask` 的提交预检;前端 `estimateSpeechCNY` 与 `VoiceNode` 价格文案同样只认 `cny_per_10k_chars`。
- **token 轨结算有现成蓝本**:25 号票的视频 token 轨——提交按估算预扣,`failoverRunner.settle` 按厂商实报 token 多退少补,厂商未报 usage 回退按预扣定格并留痕 `usage missing, billed estimate`。结算核心(`handler.go` 的 `settle`/`settleSuccess`)与轨道无关。
- **Token↔音频折算率官方未公布**。仅有的两个官方数据点:「欢迎使用百炼语音合成。」(11 字)→ input 11 / output 30;「你好,欢迎使用语音合成。」(12 字)→ input 12 / output 29。即输入 ≈ 1 token/字、输出 ≈ 2.5–2.7 token/字(中文),折算成成本 flash ≈ 0.2 元/万字符。
- 计价能力白名单(88 号票 Q7a)`token → {chat, videos}` 不含 `audio`——token 轨价格行勾不上 `audio` 能力,目录三重交集就把它筛掉。

## 定案

用户当场裁定的两个分叉:

- **flash 的计价 = token 轨,按上游 usage 实结**。预扣取保守上界估算,成功后按上游 `usage.input_tokens/output_tokens` 多退少补;未报 usage 按预扣定格(与 25 号票视频同口径——预扣是上界,定格即不低估)。
- **部署分工 = 用户建渠道、助手落配价与验证**。渠道与平台 Key 由用户在管理台录入(**平台 Key 不经助手之手**),助手负责重建部署、经管理 API 落价格行、跑真 key 端到端验证与浏览器点验。

**56 号票勘误(adaptor 契约对齐)**:

- 合成体:字段全部进 `input`,删除顶层 `parameters`。
- 定制体:`{model, input:{action:"create_voice", target_model, …}}`;`mode` 只在网关内分流、不再上送。设计 → `voice_prompt/preview_text/language_hints:["zh"]` + 顶层 `parameters{sample_rate:24000, response_format:"wav"}`(与官方 curl 逐字一致);复刻 → `audio`,不带 `preview_text`。
- 网关校验随之收口:**复刻模式 `preview_text` 改为可选**(上游 schema 无此字段,网关不要求、不转发;传了也忽略);设计模式仍必填 15–200。
- 应答归一,兑现对外契约:创建缺 `status` 补 `DEPLOYING`(创建即进审核)、缺 `target_model` 按请求回填、`preview_audio.response_format → format`;查询详情缺 `voice_id` 按路径回填。
- 合成应答的 `usage` 随行透传(两个模型都回 Token 字段,对账有用)。
- 假上游改为**严格镜像官方 schema**:按 `input.action` 分派,扁平体回 `400 InvalidParameter`,应答按官方原形(创建无 status、复刻查询无 voice_id)。

**token 轨台词合成(本票主体)**:

- **计价白名单**:`token → {chat, videos, audio}`。允许集从此不再是四集互不相交——`audio` 同时落在 token 轨与字符轨(允许集约束的是「该轨道下能力是否合法」,不是「能力唯一归属」);管理台价格页 `CAPABILITIES_BY_UNIT.token` 同步加 `audio`。
- **目录**:`/v1/audio/models` 的轨道过滤放宽为字符轨 ∪ token 轨(照 `VideoCatalog` 的并集先例);`prices` 仍是纯轨道投影。flash 的 `["audio"]` token 行不会漏进聊天/提示词目录——那两处要求 `chat` 能力,且 token 行无视频折算表(`HasVideoRates()` 为假)不进视频目录。
- **结算分支**(`CreateSpeech` 按价格行轨道分叉):
  - 字符轨照旧:服务端自算、预扣即实结、零差额无 settle 流水(**收费口径本次不动**,见「遗留」)。
  - token 轨:预扣 = `Token.ChargeMicros(估算输入, 估算输出)`;估算按 rune 数取保守上界——输入 2 token/rune(基数 text+instruction)、输出 6 token/rune(基数 text,指令不发声);官方数据点实测约 1 与 2.7,留 2 倍余量给慢速/停顿标签。成功后按上游实报 token 实结(`run.settle` 自动多退少补,量列落 `PromptTokens/CompletionTokens`);上游未报 usage → 按预扣定格、量列记 0、快照与行留 `usage missing, billed estimate`(视频 token 轨同款);失败全额退款。
  - 快照新增 `speechTokenSnapshot`:`{unit:"token", token:{…}, request:{chars, est_input_tokens, est_output_tokens}}`,结算行补 `settle:{input_tokens, output_tokens, note}`——审计从用量行即可重算。字符轨成功行也补 `settle.upstream_chars`(上游实报字符数,只记不扣,给「字符口径」对账留证据)。
- **对外响应增量**:`usage` 在 `chars` 之外增加 `input_tokens`/`output_tokens`(仅上游回报时出现;字符轨模型也会带——plus 同样回 Token 字段)。调用方不传新字段、不读新字段照常工作。
- **画布服务**:`submitTtsTask` 接受 token 轨;`SpeechResult` 携带 token 用量;`VoiceSpec` 加 `input_tokens/output_tokens`(JSON 列,双方言无 DDL);任务视图同名字段 omitempty。
- **画布前端**:`estimateSpeechCNY` 加 token 分支(与服务端同一套估算常量,返回预估上限);`VoiceNode` 下拉价格对 token 轨显示「输入 ¥a / 输出 ¥b 每百万 token」,预估行标明按实际 token 结算。
- **Agent 面零改动**:能力清单直接取 `/v1/audio/models`,`PriceSummary` 本就带 token 字段。

## 产出面

- `internal/relay`:`dashscope.go` 音频面翻译与归一(56 勘误);`audio.go` 轨道分叉 + token 轨结算 + 快照;`models.go` 目录并集;`audio_test.go` 严格假上游与 token 轨用例。
- `internal/pricing`:白名单 + 用例翻转;`admin-web/src/views/PricesView.vue` 能力勾选表。
- `internal/canvastask`:提交预检、client 用量解析、`VoiceSpec`/`FinalizeTtsSuccess` 签名、任务视图。
- `canvas/web`:`voice.ts`、`VoiceNode.vue`、`voice.test.ts`。
- 文档:CONTEXT.md(渠道/计价/模型能力/音色/台词合成五处)、56 与 88 号票勘误段、`docs/api.md` 3.8、`docs/agent-api.md`、README 模型表、`ChannelsView.vue` 文案。

## 部署侧动作(代码外)

- `make up --build` 后 `docker compose restart admin-web canvas-web`(nginx 旧 IP 陷阱)。
- **渠道(用户建)**:类型 `dashscope`,BaseURL 填 `https://cn-beijing.maas.qianwenaiapi.com`(千问AI平台北京)或百炼工作空间域名根 `https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com`(adaptor 自行追加 `/api/v1/...`),勾 `audio`,映射 `qwen-audio-3.1-tts-plus`、`qwen-audio-3.1-tts-flash`、`voice-enrollment`(均同名)。
- **配价(助手经管理 API 落)**:plus 字符轨 1.4 元/万字符 + `audio`;flash token 轨 1.5 / 12 元每百万 + `audio`;`voice-enrollment` 次轨 0.01 元/次(官方对该模型无公开定价,用户指南称免费,沿用 56 号票保守值)。厂商侧免费额度不改变网关记账。

## 验证点

- 单测:token 轨合成(实结退款、超估补扣、未报 usage 定格、失败全退)、目录含 token 轨 audio 行且不含聊天 token 行、白名单用例、画布提交预检与 worker 收尾、前端估算。
- 真 key:plus 系统音色合成 → 下载校验 WAV 头与 24000 采样率(证明 `input.format/sample_rate` 生效);设计音色创建 → 轮询 OK → 合成 → 删除;语气标签冒烟;flash 合成后核对响应 token 数与流水的 estimate/settle 两笔,并用实测校准预扣估算常量。

## 遗留

- **字符轨口径偏差(已坐实,待用户裁决)**:官方两个样例证明全角标点厂商计 1(「欢迎使用百炼语音合成。」= 10 汉字×2 + 句号×1 = 21),而 `billableChars` 的 `wideRune` 把 CJK 标点(U+3002 等)与全角形式(U+FF0C 等)计 2——网关高估几个百分点,不违反「不低估」但账实有差。本次不改收费公式(56 号票与计划都把口径放宽留到真 key 对账之后),先把上游实报 `characters` 记进快照。可选修法二选一:把字符轨也改成按上游 `usage.characters` 实结(与 token 轨同一条路),或把 `wideRune` 收窄到纯汉字。
- 指令是否计入字符计费(同上,对账后定)。
- WebSocket/SSE 流式、画布系统音色选择器、桌面版重建、`list_voice`/`update_voice` 代理。
- 画布克隆表单仍要求填写试听文本(复刻模式上游不收此字段),UX 层面可后续放开。

## Out of Scope

- 通用 S3 兼容层以外的其它对象存储;per-channel 差异化价格;TTS 长文本(continue-task)。
