# InfiniteChance API 示例

全部端点的可复制调用示例。路由与请求/响应形状以代码为准(本文由 `internal/wiring/wiring.go` 及各 handler 的路由注册对照生成)。示例统一使用以下变量:

```bash
GATEWAY=http://localhost:8080   # 网关(中转面 /v1 + 管理面 /admin + /auth)
CANVAS=http://localhost:8081    # 画布服务(画布面)
GWKEY="sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"  # 网关发放的 API key(中转面)
TOKEN="eyJhbGciOiJIUzI1NiIs..."                        # 管理员 JWT 会话(管理面/画布面)
```

三种鉴权互不混用:

- **中转面 `/v1`**:`Authorization: Bearer <sk- 开头的 API key>`;
- **管理面 `/admin` 与画布面**:管理员登录拿到的 `Authorization: Bearer <JWT>`;
- **Agent 面(canvas `/agent/v1` 与 `/mcp`,98 号票)**:同一把 API key,但须开通 agent 作用域,见第六章。

错误形状:中转面统一 OpenAI error object(`401 invalid_api_key`、`429 insufficient_quota`、`404 model_not_found`、`400 model_not_priced`、`502 upstream_error` 等,code 区分原因);管理/画布面/Agent 面统一 `{"error":{"code","message"}}`。

中转面任意请求可带 `X-InfiniteChance-Source: <标记>` 审计注记(画布侧写 `canvas=<id> task=<ct_…> node=<节点id>`,Agent 面的调用另带 `agent=<keyID>` 与 `via=agent` / `via=raw`,直连流量可不带)。

---

## 一、健康检查

```bash
curl $GATEWAY/healthz     # 200 {"status":"ok"} / 503 {"status":"degraded",...}
curl $CANVAS/healthz
```

## 二、认证(/auth,公开)

```bash
# 是否已初始化(首启引导依据)
curl $GATEWAY/auth/status
# → {"initialized":false}

# 首次初始化:创建唯一管理员,返回 JWT(仅未初始化时可用)
curl -X POST $GATEWAY/auth/init -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"a-strong-password"}'
# → {"token":"eyJ...","expires_at":"2026-10-06T09:00:00Z","username":"admin"}

# 登录(HS256 JWT,7 天有效)
curl -X POST $GATEWAY/auth/login -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"a-strong-password"}'
# → 同上形状

# 当前会话
curl $GATEWAY/auth/me -H "Authorization: Bearer $TOKEN"
# → {"username":"admin","expires_at":"2026-10-06T09:00:00Z"}
```

## 三、中转面(/v1,API key)

### 3.1 模型目录

```bash
curl $GATEWAY/v1/models -H "Authorization: Bearer $GWKEY"
# → {"object":"list","data":[{"id":"gpt-4o","object":"model","owned_by":"infinitechance"},...]}
```

### 3.2 聊天补全(缓冲)

```bash
curl -X POST $GATEWAY/v1/chat/completions \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "messages": [{"role":"user","content":"用一句话解释熔断器"}]
  }'
# → 标准 OpenAI 形状;usage 按上游实报结算(倍率计价)。
```

### 3.3 聊天补全(流式 SSE)

```bash
curl -N -X POST $GATEWAY/v1/chat/completions \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "stream": true,
    "stream_options": {"include_usage": true},
    "messages": [{"role":"user","content":"写一首俳句"}]
  }'
# → data: {...}\n\ndata: {...}\n\ndata: [DONE]\n\n(逐帧透传;客户端自带
#    include_usage 时末尾收到用量专用块,不带则该块被吞、只用于记账)
```

### 3.4 生图(文生图,OpenAI 兼容渠道)

```bash
curl -X POST $GATEWAY/v1/images/generations \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-image-1",
    "prompt": "月光下奔跑的猫,赛博朋克风格",
    "n": 1,
    "size": "1024x1024"
  }'
# → {"created":1759142400,"data":[{"url":"https://.../img.png"}]}
#   (上游回 b64 时为 {"b64_json":"..."};按次计价,实交张数结算)
```

### 3.5 生图(文生图,腾讯云 VOD AIGC 渠道)

请求与 3.4 完全同形——渠道类型是服务端配置,调用方无感知:

```bash
curl -X POST $GATEWAY/v1/images/generations \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "og-image-2.5",                  # 公开名,渠道映射到 "OG image2.5_sunburst"
    "prompt": "月光下奔跑的猫,高精度大画幅",
    "n": 2,                                    # 1-8(VOD OutputImageCount 上限)
    "size": "1536x1024"                        # 解析为 VOD Resolution+AspectRatio
  }'
# → {"created":...,"data":[{"url":"https://...vod.../a.png"},{"url":".../b.png"}]}
#   恒返 url(VOD 产物即 FileUrl);内部「提交+轮询」同步封装,最长 10 分钟。
```

带 `image`(参考图 URL,单个字符串或数组)即图生图(22 号票);`ratio` 显式宽高比优先于 `size` 推导:

```bash
curl -X POST $GATEWAY/v1/images/generations \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "og-image-2.5",
    "prompt": "图1是同一位女性的正面特写,图2是她的全身照。保持五官、发型、肤色与参考图一致,穿着图2的黑色长裙,构图参考图2,横版半身近景,直视镜头,真实摄影质感,无文字水印。",
    "n": 1,
    "ratio": "16:9",
    "size": "2048x1152",
    "image": [
      "https://your-bucket.oss-cn-hangzhou.aliyuncs.com/ref-1-face.png",
      "https://your-bucket.oss-cn-hangzhou.aliyuncs.com/ref-2-full.png"
    ]
  }'
# image 条目须是 http(s) 直链且腾讯公网可拉取(data: 内联 400 拒;上限 9 张);
# 数组顺序即参考序,提示词「图N」按下标对应;计费与文生图同轨按张。
```

全景生图(81 号票):`scene_type` 为可选参数,当前只收 `"3d_panorama"`
(其他值 400;缺省不传 = 普通生图)。全景走腾讯原生全景模型(VOD 域
`Hunyuan 3d_2.0`),参考图即身份、prompt 可省(上游不吃提示词),n 恒 1:

```bash
curl -X POST $GATEWAY/v1/images/generations \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "hunyuan-world-panorama",        # 公开名,渠道映射到 "Hunyuan 3d_2.0"
    "scene_type": "3d_panorama",
    "n": 1,                                    # 全景恒 1(携带 n>1 400 拒)
    "image": "https://your-bucket.example.com/scene.png"
  }'
# → 8K 2:1 球面全景(7680×3840);生成分钟级,内部提交+轮询同步封装;
#   参考图须为场景图,人像/物体会被上游场景审核拒绝(错误文案透传)。
```

### 3.6 生图(图生图,edits,multipart)

```bash
curl -X POST $GATEWAY/v1/images/edits \
  -H "Authorization: Bearer $GWKEY" \
  -F model=gpt-image-1 \
  -F prompt="让画面下雪" \
  -F size=1024x1024 \
  -F image=@./reference.png
# → 同 generations 响应形状;tencent-vod 渠道会把上传图片转成 Base64 参考图。

# 全景生图同样走 edits(81 号票):scene_type 作为文本字段,multipart 形态
# 的参考图经 Base64 直上(打样已证 SceneType+Base64 组合受理);prompt 可省。
curl -X POST $GATEWAY/v1/images/edits \
  -H "Authorization: Bearer $GWKEY" \
  -F model=hunyuan-world-panorama \
  -F scene_type=3d_panorama \
  -F image=@./scene.png
```

### 3.7 生视频(异步任务:提交 → 轮询 → 取消)

```bash
# 提交(计费按模型所配轨道:second 轨 = 每秒单价 × 分辨率系数 × 秒数预扣;
# token 轨 = 输出单价 × 估算 tokens 预扣,成功按厂商实报 completion_tokens
# 多退少补;均仅成功计费)
curl -X POST $GATEWAY/v1/videos/generations \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "seedance-2.5",      # 须是 second 或 token 轨计价的公开模型
    "prompt": "一只猫从月光下跑过雪地",
    "seconds": 5,                  # 缺省 5,范围 1-100
    "size": "720p",                # 分辨率档位串(second 轨系数 / token 轨估算表用)
    "ratio": "16:9",               # 显式宽高比,可选,不校验枚举交上游裁
    "image": "https://…/first.png",       # 可选首帧(http(s) 直链;data: 400 拒)
    "last_image": "https://…/last.png",   # 可选尾帧
    "references": [                       # 可选多模态参考,≤9 条
      {"url": "https://…/ref.png", "kind": "image"},
      {"url": "https://…/clip.mp4", "kind": "video"},
      {"url": "https://…/voice.mp3", "kind": "audio"}
    ]
  }'
# → {"task_id":"vt_1a2b3c","status":"queued","model":"seedance-2.5",
#    "created_at":1759142400,"seconds":5,"size":"720p"}

# 轮询(五态:queued/running/succeeded/failed/canceled)
curl $GATEWAY/v1/videos/tasks/vt_1a2b3c -H "Authorization: Bearer $GWKEY"
# → {"task_id":"vt_1a2b3c","status":"succeeded",...,"video_url":"https://.../v.mp4"}
#   失败时带 "error":{"message":"..."}

# 取消(网关本地取消并全额退预扣;幂等,终态后回放账本事实)
curl -X POST $GATEWAY/v1/videos/tasks/vt_1a2b3c/cancel -H "Authorization: Bearer $GWKEY"

# 配价示例:Seedance 视频走 token 轨(折算率按火山公布的每秒 token 数填)
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"seedance-2.5","unit":"token",
    "input_cny_per_mtokens":0, "output_cny_per_mtokens":0.28, "ratio":1.0,
    "size_tokens_per_second":{"480p":8664,"720p":21465,"1080p":48299},
    "default_tokens_per_second":21465
  }'

# 配价示例:MiniMax H3 走 second 轨(官方按秒计价,系数键 = 官方档位串
# 大写 768P/2K,基准价按中国站人民币价折算;调用与上完全同款,只换 model)
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"minimax-h3","unit":"second",
    "cny_per_call":0.57, "size_factors":{"768P":1.0,"2K":1.63}
  }'
# 阿里云百炼渠道(46 号票)沿用公开名 minimax-h3 时无需另配价 —— 价格
# 按公开模型一份,原生(minimax 渠道)与百炼(dashscope 渠道)同价共用。
```

### 3.8 音色定制与台词合成(四端点,钉渠道)

```bash
# 音色定制统一说明:四端点请求体必带 channel_id(音色绑定创建渠道的工作
# 空间,调度钉死该渠道不换道);渠道须启用、带 audio 能力、模型映射含
# voice-enrollment(定制)与合成模型名。上游错误透传 OpenAI error object
# (code=upstream_error);渠道不存在 channel_not_found(404)、未启用或
# 熔断中 model_unavailable、映射未命中 model_not_found(404)。

# 创建音色(design = 文本描述设计;mode=clone 时必填 audio 且仅收 http(s)
# 地址,data: 内联 400 audio_inline_unsupported)。计费走 voice-enrollment
# 次轨(预扣→实结,失败全额退款);preview_text 在 design 下必填 15-200 字,
# 在 clone 下可省(复刻 schema 无此字段,传了也不转发,56 号票勘误);prefix
# 缺省自动生成(≤10 位字母数字);design 响应含 Base64 试听音频,clone 不产
# 试听。status/target_model/preview_audio.format 由网关归一补齐(厂商创建
# 应答不带 status)。
curl -X POST $GATEWAY/v1/audio/voices \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "voice-enrollment",      # 定制调度与计费键(上游同名)
    "target_model": "qwen-audio-3.1-tts-plus",  # 音色绑定的合成模型
    "mode": "design",                 # design(voice_prompt)或 clone(audio)
    "channel_id": 3,                  # 钉死百炼渠道
    "voice_prompt": "低沉磁性青年男声,语速平稳",  # design 必填,≤500 字
    "preview_text": "这一段台词用来试听音色的整体效果如何。",  # 15-200 字
    "prefix": "zn56"                  # 可选,≤10 位字母数字
  }'
# → {"voice_id":"qwen-audio-3.1-tts-plus-vd-zn56-xxxx","target_model":"...",
#    "status":"DEPLOYING","preview_audio":{"data":"<base64>","sample_rate":24000,"format":"wav"}}
#   生命周期靠 query 轮询:DEPLOYING → OK(可用)/ UNDEPLOYED(审核未通过)

# 查询音色状态(管理动作:不计费、不落用量行)
curl -X POST $GATEWAY/v1/audio/voices/$VOICE_ID/query \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"channel_id": 3}'
# → {"voice_id":"...","status":"OK"}

# 音频模型目录(57 号票):启用 + audio 能力渠道的映射并集 ∩ 能计台词合成
# 费的配价(99 号票起 = 字符轨 ∪ token 轨)∩ audio 模型能力,价格随行走
# PriceSummary(38 号票);voice-enrollment(次轨定制键)不进目录。
# 画布服务的 /audio-models(JWT)以服务级 key 代理本端点。
curl $GATEWAY/v1/audio/models -H "Authorization: Bearer $GWKEY"
# → {"models":["qwen-audio-3.1-tts-flash","qwen-audio-3.1-tts-plus"],"prices":{
#    "qwen-audio-3.1-tts-flash":{"unit":"token","ratio":1,"input_cny_per_mtokens":1.5,"output_cny_per_mtokens":12},
#    "qwen-audio-3.1-tts-plus":{"unit":"character","cny_per_10k_chars":1.4}}}

# 删除音色(管理动作,204;删除前先停用引用是调用方职责)
curl -X DELETE $GATEWAY/v1/audio/voices/$VOICE_ID \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"channel_id": 3}'

# 台词合成(同步):计费按模型所配轨道 ——
#   字符轨(plus):计费字符数服务端自算(text + instruction 之和;汉字与全角
#     计 2、其余 rune 计 1),预扣 = ⌈字符数 × 单价 / 10000⌉,预扣即实结;
#   token 轨(flash,99 号票):按保守上界估算预扣,成功后按上游实报
#     input/output tokens 多退少补,上游未报 usage 则按预扣定格;
# 失败全额退款;text 服务端上限 600 字符;输出固定 WAV 24kHz;返回的是上游
# 约 24h 临时地址,转存由调用方负责。usage.chars 恒在(服务端口径供对账),
# input_tokens/output_tokens 是上游实报、有则带(plus 也回)。
curl -X POST $GATEWAY/v1/audio/speech \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "qwen-audio-3.1-tts-plus",
    "voice": "qwen-audio-3.1-tts-plus-vd-zn56-xxxx",  # 自定义 voice_id 或系统音色名(如 longanhuan_v3.1)
    "text": "你好,世界。",             # 1-600 字符
    "instruction": "用河南话,带笑意",   # 可选演绎指令(字符轨计入计费字符)
    "channel_id": 3                    # 须是音色所在渠道
  }'
# → {"audio":{"url":"https://...oss.../out.wav"},
#    "usage":{"chars":16,"input_tokens":11,"output_tokens":30}}

# 配价示例:plus 走字符轨(1.4 元/万字符)。capabilities 必带 audio ——
# 88 号票起目录按模型能力收窄,缺它的价格行不进任何下拉。
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"qwen-audio-3.1-tts-plus","unit":"character",
    "cny_per_10k_chars":1.4,"capabilities":["audio"]
  }'

# 配价示例:flash 走 token 轨(输入 1.5 / 输出 12 元每百万 Token,99 号票)。
# audio 自 99 号票起是 token 轨的合法能力。
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"qwen-audio-3.1-tts-flash","unit":"token",
    "input_cny_per_mtokens":1.5,"output_cny_per_mtokens":12,"ratio":1,
    "capabilities":["audio"]
  }'

# 配价示例:音色定制走次轨(定价页 0.01 元/个,上游指南称免费,以账单为准)
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"voice-enrollment","unit":"call","cny_per_call":0.01
  }'
```

### 3.9 配乐 / 歌曲 / 翻唱 / 同曲换词(异步两面:提交 → 轮询,无取消;60 号票;62 号票歌曲;78 号票翻唱;79 号票同曲换词)

```bash
# 配乐统一说明:契约照 /v1/videos 的两面(受理回任务句柄、轮询五态),
# 但无取消端点(MPS 取消接口未查证,超时由计费时限收尾退款)。调度常规
# 语义 —— 受理时按优先级/权重选渠道、上游临时失败可换道、受理后钉死;
# 计费按次(unit=call,一任务一首):提交预扣、成功实结、失败全额退款。
# 渠道类型 tencent-mps(腾讯云 MPS 媒资 AIGC)或 tencent-vod(62 号票歌曲,
# VOD AIGC 聚合的 CreateAigcAudioTask),须启用 + music 能力 + 模型映射
# (上游名填 "ModelName ModelVersion" 空格串,如 MiniMaxMusic 3.0、
# Mureka instrumental_9.5、Mureka song_9);MPS 要求输出 COS 桶,渠道
# config 带 secret_id/secret_key/bucket/region,VOD 走 sub_app_id、产物是
# 临时 URL(约 7 天)。错误形状照 /v1 OpenAI error object。
#
# 62 号票歌曲参数面(同一提交端点):instrumental(bool,缺省 true = 纯
# 音乐,60 号票既有调用完全兼容;false = 人声歌曲)与 lyrics(可选字符串,
# ≤3500 字符,留空由模型自动写词)。互斥校验:instrumental:true 且携带
# lyrics → 400 invalid_request_error(显式拒绝优于静默忽略)。VOD 侧模型
# 公开名带 vod- 前缀(vod-minimax-music-3.0、vod-mureka-song-9);MiniMaxMusic
# 翻译 is_instrumental + lyrics,Mureka 只透传 lyrics。已知边界:MPS 侧模型
# (非 vod- 前缀)收到 instrumental:false + lyrics 会静默产出纯音乐(MPS
# adaptor 写死 is_instrumental:true),选型以 vod- 前缀为准。
#
# 78 号票翻唱参数面(同一提交端点):audio_ref(可选单串,翻唱参考音频)
# —— 厂商 http(s) 地址或素材内容寻址路径(/api/assets/{id}/content,网关
# 经素材表解出真实地址,要求素材行 kind=audio;data: 内联 400);缺省不传
# = 现状行为逐字节不变。真 key 打样反转(2026-11-05):翻唱参考通路在
# MPS 域 —— audio_ref 非空时 tencent-mps 渠道的 adaptor 把它译成提交体的
# AudioInfos([{AudioUrl:…}],单字段形状,实测拒 Type 收 AudioUrl;MPS
# AdditionalParameters 同样透传 lyrics/is_instrumental);audio_ref 打到
# tencent-vod 渠道 → 请求级 400 invalid_request_error(不换道、不记熔断
# 账、预扣原退),文案指路把 cover 公开名配到 tencent-mps 渠道 —— VOD 域
# 收下 Type+Url 结构却不执行翻唱(参考被静默忽略),参考是翻唱的身份
# 所在,不静默丢参考。audio_ref 只随请求上送,不落网关任务行(music_tasks
# 零迁移)。
#
# 79 号票同曲换词参数面(同一提交端点):audio_ref + lyrics 必填 = 同曲
# 换词请求(relyric 形状),落 **mureka 渠道**(Mureka 原生 API 的 Song
# Edit,普通 HTTPS+Bearer,BaseURL 为裸域名 https://api.mureka.ai)即走
# 同曲换词语义:adaptor 内下载参考 → Mureka 上传取文件 id → 提交
# region-edit,选区固定全曲(edit_start=0、edit_end=参考时长毫秒,嗅探;
# 一次提交 = 一次全曲 Edit = 一 call)。风格 prompt 选填(Edit 是否吃
# prompt 未证实,非空透传、空则不带),2000 上限恒适用;instrumental
# 须显式 false(缺省 true + 歌词会先被互斥校验 400)。三个请求级 400
# invalid_request_error(不换道、不记熔断账、预扣原退、0 用量行):
# lyrics 空(词是身份必需,Edit 无自动写词)、audio_ref 空(指路普通
# 音乐公开名)、参考上传链失败(下载/上传/嗅探;参考是身份所在,不
# 静默降级)。落 vod/mps 渠道的 audio_ref 请求语义不变(见上 78 号票);
# promptless 的 relyric 形状仅当全部候选渠道都是 mureka 时受理(打到
# vod/mps 照旧 prompt 必填 400,78 号票语义字节不变)。

# 提交配乐任务(风格描述 1-2000 字,对齐 MPS Prompt 上限)
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"minimax-music","prompt":"轻快的电子爵士,带复古合成器,适用于城市夜跑场景"}'
# → {"id":"mt_1a2b…","status":"queued","model":"minimax-music","created_at":1767000000}

# 提交歌曲任务(62 号票:instrumental=false 即人声;lyrics 选填,≤3500 字)
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "vod-minimax-music-3.0",
    "prompt": "city night run, synthwave",
    "instrumental": false,
    "lyrics": "夜色慢慢降落\n霓虹在雨里闪烁"
  }'
# → {"id":"mt_3c4d…","status":"queued","model":"vod-minimax-music-3.0","created_at":1767000000}
#   instrumental:false 不带 lyrics = 模型自动写词,同样合法。

# 互斥 400 用例:纯音乐(instrumental:true,或缺省)携带歌词直接拒绝,
# 不拨上游:
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"vod-minimax-music-3.0","prompt":"x","instrumental":true,"lyrics":"多余的歌"}'
# → 400 {"error":{"code":"invalid_request_error","message":"'lyrics' cannot be
#   combined with instrumental:true; omit 'lyrics' or set instrumental:false
#   for a vocal song.","type":"invalid_request_error"}}
#   lyrics 超过 3500 字符同码拒绝。

# 轮询任务(五态 queued/running/succeeded/failed/canceled;成功带 audio.url
# —— 上游写进渠道指定 COS 桶的临时地址,约 24h 过期,转存由调用方负责)
curl $GATEWAY/v1/audio/music/tasks/mt_1a2b… -H "Authorization: Bearer $GWKEY"
# → {"id":"mt_1a2b…","status":"succeeded","model":"minimax-music",
#    "created_at":1767000000,"audio":{"url":"https://music-xxx.cos.ap-guangzhou…/a.mp3"}}
#   失败时 {"status":"failed","error":{"message":"…厂商原因…"}}

# 提交翻唱任务(78 号票:audio_ref 携带参考原曲;公开名 vod-minimax-music-
# 3.0-cover 独立于普通歌曲名,须映射在 **tencent-mps 渠道**(翻唱通路所在
# 域)→ 上游 MiniMaxMusic 3.0;翻唱恒人声,lyrics 选填 —— 留空由模型自动
# 写词、非原曲歌词)
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "vod-minimax-music-3.0-cover",
    "prompt": "city pop cover, 女声, 轻快",
    "instrumental": false,
    "audio_ref": "https://assets.example/original-song.mp3"
  }'
# → {"id":"mt_5e6f…","status":"queued","model":"vod-minimax-music-3.0-cover","created_at":1767000000}
#   audio_ref 也可带素材内容寻址路径(网关解出真实地址后上游拿到的恒是
#   可拉取地址):"audio_ref":"/api/assets/8/content"

# 参考误落 VOD 侧渠道:请求级 400,不换道不记熔断账、预扣原退(VOD 域
# 收下 Type+Url 结构却不执行翻唱,静默丢参考不可接受)
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"vod-minimax-music-3.0","prompt":"cover","audio_ref":"https://assets.example/original-song.mp3"}'
# → 400 {"error":{"code":"invalid_request_error","type":"invalid_request_error",
#    "message":"当前渠道族(VOD)不支持参考翻唱,请将 cover 系公开名配置在
#    tencent-mps 渠道"}}
#   audio_ref 为 data: 内联 URI 同码拒绝(12 号票契约)。

# 提交同曲换词任务(79 号票:公开名 mureka-song-edit 须映射在 **mureka
# 渠道** → 上游 Mureka Song Edit;audio_ref + lyrics 必填,instrumental
# 显式 false,风格 prompt 选填 —— 下例透传,省略则不带该字段;选区固定
# 全曲,一次提交 = 一 call)
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "mureka-song-edit",
    "prompt": "city pop, 女声",
    "instrumental": false,
    "lyrics": "新词第一段\n新词第二段",
    "audio_ref": "https://assets.example/original-song.mp3"
  }'
# → {"id":"mt_7g8h…","status":"queued","model":"mureka-song-edit","created_at":1767000000}
#   audio_ref 同样可带素材内容寻址路径;promptless 合法(全部候选渠道是
#   mureka 时):{"model":"mureka-song-edit","instrumental":false,
#   "lyrics":"新词","audio_ref":"…"} 照常受理。

# 同曲换词的两个 400 形状(均不拨上游、预扣原退、0 用量行):
# ① 有参考无歌词(词是身份必需,Edit 无自动写词)
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"mureka-song-edit","prompt":"city pop","instrumental":false,"audio_ref":"https://assets.example/original-song.mp3"}'
# → 400 {"error":{"code":"invalid_request_error","type":"invalid_request_error",
#    "message":"mureka-song-edit 仅受理同曲换词:歌词必填(Edit 无自动写词,
#    词是身份必需)"}}
# ② 无参考的普通音乐请求(文案指路普通音乐公开名)
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"mureka-song-edit","prompt":"纯音乐","instrumental":true}'
# → 400 {"error":{"code":"invalid_request_error","type":"invalid_request_error",
#    "message":"mureka-song-edit 仅受理同曲换词(参考音频是身份必需);
#    普通音乐请用其他公开名"}}
#   参考上传链失败(下载/上传/时长嗅探)同码 400,文案带环节与原因
#   ("mureka-song-edit 参考音频上传失败: …");任务查询形状与配乐/翻唱
#   同款(GET /v1/audio/music/tasks/{id},成功带 audio.url,失败带
#   error.message —— Mureka 原始状态词由 adaptor 翻译层归一)。

# 提交同曲换词任务(80 号票 ACE-Step 通路:公开名 acestep-relyric 须映射在
# **acestep 渠道**(自托管 Windows 侧 acestep-api,BaseURL 如
# http://192.168.1.100:8001,api_key 可选)→ 上游 cover 任务(multipart:
# task_type=cover + src_audio 文件 + lyrics;audio_cover_strength 携带才送)
# audio_ref + lyrics 必填,instrumental 显式 false,风格 prompt 选填,
# cover_strength 选填 float 0–1(缺省不传 = 上游缺省 1.0;画布表单缺省
# 0.55 恒显式送);时长不传跟随参考曲;一次提交 = 一 call,call 轨 ¥0
# (自托管无边际成本;未配价仍 model_not_priced 拒)。部署见
# docs/acestep-deploy.md
curl -X POST $GATEWAY/v1/audio/music \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{
    "model": "acestep-relyric",
    "prompt": "city pop, 女声",
    "instrumental": false,
    "lyrics": "新词第一段\n新词第二段",
    "audio_ref": "https://assets.example/original-song.mp3",
    "cover_strength": 0.55
  }'
# → {"id":"mt_…","status":"queued","model":"acestep-relyric","created_at":…}
#   promptless 豁免谓词 80 号票扩为类型集合:候选渠道全部 ∈ {mureka,
#   acestep} 即合法({"model":"acestep-relyric","instrumental":false,
#   "lyrics":"新词","audio_ref":"…"});缺词前置文案为两通路通用措辞。

# acestep 通路同款 400 形状(均不拨上游、预扣原退、0 用量行;adaptor 内
# 纵深防御,网关前置校验先行):歌词必填 / 缺参考指路普通音乐公开名 /
# cover_strength 越界("cover_strength 需在 0 到 1 之间")。参考下载链
# 失败同码 400("acestep cover 参考音频下载失败: …");上游 429(队列满)
# 映射为可换道临时失败。任务查询形状与配乐/翻唱同款;产物地址由 adaptor
# 把上游相对路径(/v1/audio?path=…)拼上渠道 BaseURL 成完整 URL,worker
# 转存链零改动。


# 配乐模型目录:启用 + music 能力渠道的映射并集 ∩ 按次轨配价,价格随行
# PriceSummary;/v1/audio/models(TTS 字符轨)不受影响。画布服务的
# /music-models(JWT)以服务级 key 代理本端点。
curl $GATEWAY/v1/audio/music-models -H "Authorization: Bearer $GWKEY"
# → {"models":["minimax-music"],"prices":{"minimax-music":{"unit":"call","cny_per_call":0.5}}}

# 配价示例:配乐按次轨(单价未公开时按资源包折算估价录入;未配价一律
# model_not_priced 拒绝)
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"minimax-music","unit":"call","cny_per_call":0.5
  }'
```

### 3.10 音效(同步单面;61 号票)

```bash
# 音效统一说明:契约照 /v1/audio/speech 的同步形状 —— 单端点直达音效 URL,
# 无异步三面。渠道类型 tencent-vod(VOD AIGC 聚合的 CreateAigcAudioTask,
# SceneType=sfx),须启用 + sfx 能力 + 模型映射(上游名 "ModelName
# ModelVersion" 空格串,如 Kling sfx);上游虽是异步任务,但网关 adaptor
# 内同步等待(独立预算 3min + 5s 轮询,超时 504 = 临时失败)。计费按秒
# (unit=second):预扣 = 单价 × seconds,实结 = 预扣定格(second 轨恒等
# 结清),失败全额退款;调度常规换道(照配乐,受理前的上游临时失败预扣
# 原封带往下一渠道)。字段:text 1-2000 字符(trim 后计),seconds 整数
# 1-30(网关统一域;模型域如 Kling [3,10] 由上游 4xx 裁);产物 URL 是
# VOD 临时地址(约 7 天),转存由调用方负责。错误形状照 /v1 OpenAI
# error object。

# 生成音效(描述 + 秒数 → 直接回音频 URL)
curl -X POST $GATEWAY/v1/audio/sfx \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"vod-kling-sfx","text":"雷声轰鸣,由远及近","seconds":5}'
# → {"audio":{"url":"https://vod-temp.example/boom.mp3"},"usage":{"seconds":5}}

# 400 用例:seconds 出 1-30 域 / text 空或超 2000 字符 / 模型未配价
curl -X POST $GATEWAY/v1/audio/sfx \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"vod-kling-sfx","text":"boom","seconds":31}'
# → 400 {"error":{"code":"invalid_request_error","message":"The 'seconds'
#   parameter must be an integer between 1 and 30.",...}}
curl -X POST $GATEWAY/v1/audio/sfx \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"sfx-unpriced","text":"boom","seconds":5}'
# → 400 {"error":{"code":"model_not_priced",...}}

# 404 用例:模型没有任何 sfx 能力渠道服务(只勾 music 的渠道不服务音效)
curl -X POST $GATEWAY/v1/audio/sfx \
  -H "Authorization: Bearer $GWKEY" -H "Content-Type: application/json" \
  -d '{"model":"sfx-no-channel","text":"boom","seconds":5}'
# → 404 {"error":{"code":"model_not_found",...}}

# 429 用例与聊天轨同款(额度不足);上游终态失败/同步等待超预算按
# upstream_error(502/504)拒绝并已退款。

# 音效模型目录:启用 + sfx 能力渠道的映射并集 ∩ 按秒轨配价(second 轨的
# cny_per_call 字段语义 = 元/秒),价格随行 PriceSummary;画布服务的
# /sfx-models(JWT)以服务级 key 代理本端点。
curl $GATEWAY/v1/audio/sfx-models -H "Authorization: Bearer $GWKEY"
# → {"models":["vod-kling-sfx"],"prices":{"vod-kling-sfx":{"unit":"second","cny_per_call":0.1}}}

# 配价示例:音效按秒轨(Kling sfx 刊例未公开收录,按资源包折算估价录入;
# 未配价一律 model_not_priced 拒绝)
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"vod-kling-sfx","unit":"second","cny_per_call":0.1
  }'
```

## 四、管理面(/admin,JWT)

### 4.1 渠道管理

```bash
# 列表(密钥永不回显,只有 has_key + 尾 4 位)
curl $GATEWAY/admin/channels -H "Authorization: Bearer $TOKEN"
# → {"channels":[{"id":1,"name":"openai-main","type":"openai",
#     "base_url":"https://api.openai.com/v1","has_key":true,"key_hint":"…9876",
#     "model_map":{"gpt-4o":"gpt-4o-2024-11-20"},"capabilities":["chat"],
#     "priority":10,"weight":1,"enabled":true,...}]}

# 新建 OpenAI 兼容渠道
curl -X POST $GATEWAY/admin/channels -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "name":"openai-main","type":"openai",
    "base_url":"https://api.openai.com/v1","api_key":"sk-vendor-...",
    "model_map":{"gpt-4o":"gpt-4o-2024-11-20"},
    "capabilities":["chat","images"],
    "priority":10,"weight":1,"enabled":true
  }'

# 新建腾讯云 VOD AIGC 渠道(凭据进 config;api_key/base_url 留空)
curl -X POST $GATEWAY/admin/channels -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "name":"tencent-vod","type":"tencent-vod","base_url":"","api_key":"",
    "config":{
      "secret_id":"AKIDxxxxxxxx","secret_key":"xxxxxxxx",
      "sub_app_id":"1500000000","region":"ap-guangzhou"
    },
    "model_map":{"og-image-2.5":"OG image2.5_sunburst"},
    "capabilities":["images"],
    "priority":10,"weight":1,"enabled":true
  }'
# → config 里敏感键(名字含 secret/key)回显为空串 + config_hints 尾 4 位:
#   "config":{"secret_id":"","secret_key":"","sub_app_id":"1500000000","region":"ap-guangzhou"},
#   "config_hints":{"secret_id":"…3456","secret_key":"…7890"}

# 更新(api_key/config 敏感键留空 = 保留已存;整块不带 config 也保留整份已存)
curl -X PUT $GATEWAY/admin/channels/2 -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"tencent-vod","type":"tencent-vod","base_url":"","api_key":"",
       "config":{"secret_id":"","secret_key":"","sub_app_id":"1500000001","region":""},
       "model_map":{"og-image-2.5":"OG image2.5_sunburst"},
       "capabilities":["images"],"priority":20,"weight":1,"enabled":true}'

# 删除 / 一键连通测试
curl -X DELETE $GATEWAY/admin/channels/2 -H "Authorization: Bearer $TOKEN"
curl -X POST $GATEWAY/admin/channels/2/test -H "Authorization: Bearer $TOKEN"
# → openai 渠道:{"ok":true,"latency_ms":231,"detail":"HTTP 200,发现 58 个模型"}
# → tencent-vod 渠道:{"ok":true,"detail":"HTTP 200,凭据与网络正常(腾讯云应答 ResourceNotFound...)"}

# 新建阿里云百炼渠道(46 号票;BaseURL = 工作空间域名根,不含路径)
curl -X POST $GATEWAY/admin/channels -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "name":"bailian-main","type":"dashscope",
    "base_url":"https://ws1234567890.cn-beijing.maas.aliyuncs.com",
    "api_key":"sk-bailian-xxx",
    "model_map":{"minimax-h3":"MiniMax/MiniMax-H3"},
    "capabilities":["videos"],
    "priority":10,"weight":1,"enabled":true
  }'
# → 连通测试:{"ok":true,"detail":"HTTP 404,凭据与网络正常(DashScope 应答 NotFoundTaskId)"}

# 新建带音频面的百炼 / 千问AI平台渠道(56 号票;BaseURL = 域名根,不含路径,
# /api/v1/... 由网关拼接)。映射需含 voice-enrollment(音色定制,同名)与
# 合成模型;要音色与台词合成就勾 audio 能力(可与 videos 并存)。
curl -X POST $GATEWAY/admin/channels -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "name":"qianwen-tts","type":"dashscope",
    "base_url":"https://cn-beijing.maas.qianwenaiapi.com",
    "api_key":"sk-bailian-xxx",
    "model_map":{"voice-enrollment":"voice-enrollment",
                 "qwen-audio-3.1-tts-plus":"qwen-audio-3.1-tts-plus",
                 "qwen-audio-3.1-tts-flash":"qwen-audio-3.1-tts-flash"},
    "capabilities":["audio"],
    "priority":10,"weight":1,"enabled":true
  }'
```

### 4.2 API key 管理

```bash
# 发放(完整 key 只在创建响应出现一次)
curl -X POST $GATEWAY/admin/keys -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"画布服务","initial_quota_cny":20,"expires_at":null}'
# → {"key":"sk-AbCdEf...43位","id":1,"name":"画布服务","prefix":"sk-AbCdEfgh",
#    "quota_cny":20,"status":"active","agent_enabled":false,...}

# Agent 面作用域(98 号票):发放时勾选,或事后开关;存量 key 缺省关闭
curl -X POST $GATEWAY/admin/keys -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"name":"my-agent","agent_enabled":true}'
curl -X PUT $GATEWAY/admin/keys/1/agent -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"enabled":false}'
# → 整行回放(agent_enabled 已更新);请求体不是 {"enabled": true|false} 即 400

# 列表 / 充值 / 吊销(幂等)/ 流水
curl $GATEWAY/admin/keys -H "Authorization: Bearer $TOKEN"
curl -X POST $GATEWAY/admin/keys/1/topup -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"amount_cny":10}'
curl -X POST $GATEWAY/admin/keys/1/revoke -H "Authorization: Bearer $TOKEN"
curl "$GATEWAY/admin/keys/1/quota-log" -H "Authorization: Bearer $TOKEN"
# → {"entries":[{"id":3,"delta_cny":-0.04,"balance_cny":19.96,"reason":"settle",
#    "created_at":"..."},...]}(reason: initial/topup/estimate/settle/refund)
```

### 4.3 模型计价(未配价的模型一律拒绝服务)

```bash
# token 轨(聊天:输入/输出每百万 token 单价 + 倍率)
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"gpt-4o","unit":"token",
    "input_cny_per_mtokens":2.5,"output_cny_per_mtokens":10,"ratio":1.2
  }'

# 次轨(生图:按张;未配置的尺寸系数恒 ×1.0)
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"og-image-2.5","unit":"call",
    "cny_per_call":0.04,"size_factors":{"1024x1024":1,"2048x2048":2}
  }'

# 秒轨(生视频:每秒单价 × 分辨率系数)
curl -X PUT $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "public_model":"wan-video","unit":"second",
    "cny_per_call":0.02,"size_factors":{"480p":0.5,"720p":1,"1080p":2}
  }'

# 列表 / 删除
curl $GATEWAY/admin/prices -H "Authorization: Bearer $TOKEN"
curl -X DELETE $GATEWAY/admin/prices/gpt-4o -H "Authorization: Bearer $TOKEN"
```

### 4.4 技能(原提示词模板,29 号票;API 路径不动)

```bash
curl -X POST $GATEWAY/admin/prompt-templates -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"产品文案","description":"围绕主题写一条小红书文案","template":"围绕主题 {topic} 写一条小红书文案","target":"any","enabled":true}'
# template 必须含 {topic} 占位符,否则拒绝;description 可空,target ∈ image|video|any
# (缺省 any,纯展示 + 画布技能浮层筛选,后端零行为)。
curl $GATEWAY/admin/prompt-templates -H "Authorization: Bearer $TOKEN"
curl -X PUT $GATEWAY/admin/prompt-templates/1 -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"产品文案","template":"围绕 {topic} 写抖音口播","enabled":false}'
curl -X DELETE $GATEWAY/admin/prompt-templates/1 -H "Authorization: Bearer $TOKEN"
```

### 4.5 存储设置(19 号票)

```bash
curl $GATEWAY/admin/settings/storage -H "Authorization: Bearer $TOKEN"
# → {"driver":"local","oss":{"endpoint":"","bucket":"","public_base_url":"",
#    "has_access_key":false,"has_secret":false},"updated_at":"..."}

curl -X PUT $GATEWAY/admin/settings/storage -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "driver":"oss",
    "oss":{
      "endpoint":"oss-cn-hangzhou.aliyuncs.com",
      "bucket":"infinitechance-assets",
      "public_base_url":"https://infinitechance-assets.oss-cn-hangzhou.aliyuncs.com",
      "access_key":"LTAI...","secret_key":""
    }
  }'
# AK/SK 只写不读;PUT 携带空 secret = 保留原密,半套密钥拒绝。
```

### 4.6 用量审计

```bash
# 明细(过滤参数全部可选;from/to 为 RFC3339 含头不含尾;limit≤500)
curl "$GATEWAY/admin/usage/logs?from=2026-09-01T00:00:00Z&to=2026-10-01T00:00:00Z&model=og-image-2.5&limit=50" \
  -H "Authorization: Bearer $TOKEN"
# → {"logs":[{"id":9,"key_id":1,"channel_id":2,"channel_name":"tencent-vod",
#    "public_model":"og-image-2.5","upstream_model":"OG image2.5_sunburst",
#    "unit":"call","tokens_in":0,"tokens_out":0,"count":1,
#    "price_snapshot":{"cny_per_call_micros":40000,"request":{"size":"1024x1024","n":1}},
#    "charge_micros":40000,"duration_ms":23450,"status":"success",
#    "source":"canvas=3 task=ct_x1 node=n5","upstream_error":"","created_at":"..."}],
#    "total":1}

# 汇总(三种桶)
curl "$GATEWAY/admin/usage/summary?by=day"  -H "Authorization: Bearer $TOKEN"
curl "$GATEWAY/admin/usage/summary?by=model"   -H "Authorization: Bearer $TOKEN"
curl "$GATEWAY/admin/usage/summary?by=channel" -H "Authorization: Bearer $TOKEN"
```

### 4.7 桌宠设置(92 号票)

```bash
# 读取(缺行回答缺省配置 —— 全空 + chips 空数组;无密钥字段,原值回显)
curl $GATEWAY/admin/settings/pet -H "Authorization: Bearer $TOKEN"
# → {"pet":{"name":"","greeting":"","chips":[],"model":"",
#    "idle_image":"","interactive_image":"","updated_at":""}}

# 保存(合并语义:未携带的字段沿用已存,显式空串/空数组 = 清空;
# chips 逐条 trim,形象键必须是 uploads/ 前缀的规范键;即时生效)
curl -X PUT $GATEWAY/admin/settings/pet -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{
    "name":"绿毛球",
    "greeting":"画布上有什么想改的?",
    "chips":["帮我建一组分镜","读一下画布结构"],
    "model":"chat-main"
  }'

# 上传形象(multipart 字段 file;GIF/WebP/PNG(APNG)魔数嗅探裁决,
# JPEG 静态图拒收 file_type_mismatch;20 MiB 上限;落 objectstore
# uploads/ 前缀,不进素材库;响应回对象键,配置存键不存 URL)
curl -X POST $GATEWAY/admin/settings/pet/image -H "Authorization: Bearer $TOKEN" \
  -F "file=@pet.gif;type=image/gif"
# → {"image":{"key":"uploads/20261119/….gif","content_type":"image/gif",
#    "size_bytes":123456}}

# 键登记进配置(形象对画布可见要再走一次 PUT)
curl -X PUT $GATEWAY/admin/settings/pet -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"idle_image":"uploads/20261119/….gif"}'
```

## 五、画布面(CANVAS 服务,JWT)

### 5.1 画布 CRUD 与整图保存

```bash
curl -X POST $CANVAS/canvases -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"name":"新画布"}'
# → {"id":1,"name":"新画布","version":0,"created_at":"...","updated_at":"..."}

curl $CANVAS/canvases -H "Authorization: Bearer $TOKEN"          # 列表
curl $CANVAS/canvases/1 -H "Authorization: Bearer $TOKEN"        # 详情(带 graph)

# 整图保存(编辑器自动保存;version 带乐观并发控制)
curl -X PUT $CANVAS/canvases/1/graph -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"version":7,"graph":{"nodes":[...],"edges":[...]}}'
# → {"version":8}

curl -X DELETE $CANVAS/canvases/1 -H "Authorization: Bearer $TOKEN"
```

### 5.2 画布任务(文生图 / 图生图 / 视频生成 / 配乐)

```bash
# 文生图
curl -X POST $CANVAS/canvases/1/tasks -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_id":"n_image_1","kind":"image","prompt":"月光下奔跑的猫",
       "model":"og-image-2.5","size":"1024x1024"}'
# → {"id":"ct_1a2b3c","canvas_id":1,"node_id":"n_image_1","kind":"image",
#    "prompt":"...","model":"...","size":"1024x1024","ratio":"","seconds":0,
#    "status":"queued","attempts":1,"asset_id":0,"image_url":"","video_url":"",
#    "error":"","created_at":"..."}

# 视频生成(24 号票对话框范式):video_refs 结构化参考,元素 {url,kind,role};
#   role ∈ first_frame/last_frame/reference_image/reference_video/reference_audio,
#   首帧/尾帧/参考图须 image、参考视频须 video、参考音频须 audio(素材引用按
#   素材行 kind 校验),数量上限 1/1/4/1/1;seconds 缺省 = 自动(不传,厂商
#   缺省;1-100 显式可传);size 为分辨率档位串(480p/720p/1080p);ratio 显式
#   宽高比。无参考 = 文生视频;单串 image_url(12 号票旧形态)仍兼容。
curl -X POST $CANVAS/canvases/1/tasks -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_id":"n_video_1","kind":"video","prompt":"猫向镜头跑来",
       "model":"wan-video","seconds":5,"size":"720p","ratio":"16:9",
       "video_refs":[
         {"url":"http://localhost:8081/assets/3/content","kind":"image","role":"first_frame"},
         {"url":"https://cdn.example/ref.png","kind":"image","role":"reference_image"},
         {"url":"http://localhost:8081/assets/9/content","kind":"audio","role":"reference_audio"}]}'

# 列表 / 单查 / 重试(失败任务原地回队)/ 取消(仅视频)
curl $CANVAS/canvases/1/tasks -H "Authorization: Bearer $TOKEN"
# → {"tasks":[...同上形状...]}
curl $CANVAS/canvases/1/tasks/ct_1a2b3c -H "Authorization: Bearer $TOKEN"
curl -X POST $CANVAS/canvases/1/tasks/ct_1a2b3c/retry  -H "Authorization: Bearer $TOKEN"
curl -X POST $CANVAS/canvases/1/tasks/ct_1a2b3c/cancel -H "Authorization: Bearer $TOKEN"

# 配乐(60 号票):kind=music,prompt 是风格描述(1-2000 字)、model 取
# /music-models 目录;无专属表单,无取消态(网关无取消面,前端不出取消
# 按钮)。产物为 kind=audio 素材行,前端按 asset_id 回填音频节点并记录
# prompt/model 配对(来源判别 source='music')。
curl -X POST $CANVAS/canvases/1/tasks -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_id":"n_audio_1","kind":"music","prompt":"轻快的电子爵士","model":"minimax-music"}'

# 音效(61 号票):kind=sfx,prompt 是音效描述(1-2000 字,trim 后计)、
#   seconds 整数 1-30(复用 video 的 seconds 列)、model 取 /sfx-models 目录
#   且须按秒配价(unit=second);无取消态(同步任务,网关在 adaptor 内
#   等待到终态)。产物为 kind=audio 素材行,前端回填 prompt/model/seconds
#   配对(来源判别 source='sfx')。
curl -X POST $CANVAS/canvases/1/tasks -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_id":"n_audio_2","kind":"sfx","prompt":"雷声轰鸣,由远及近",
       "model":"vod-kling-sfx","seconds":5}'
```

### 5.3 同步动作(不进任务队列)

```bash
# 生成提示词(Agent 会话,29 号票:template_id 可选,缺省用内置通用
# 「提示词书写」指令;history 为此前的对话轮次,不含本轮 topic ——
# 服务端最终 messages = 技能渲染的首条指令 + 历史 + 本轮输入;
# 32 号票起 user 轮可带 media[]:素材内容寻址路径或厂商 http(s) 地址,
# data: URI 拒绝(media_inline_unsupported),单条消息 ≤4 图 + ≤1 视频
# (混合允许);assistant 轮带 media = 400;有媒体的轮 content 拼多模态
# 分节(媒体在前文本在后),历史媒体全量重发;内容寻址引用由服务端解出
# 真实地址并校验 kind,素材已删 404 asset_not_found(文案指路开新会话);
# 52 号票起可选 character_ids[](按选择序,≤20 个):服务端校验角色存在
# (404 character_not_found)与 IP 归属(character.ip_id == canvas.ip_id,
# 400 character_ip_mismatch)后,把「【角色设定】」段拼在技能文本之后、
# 仍属首条指令,只带角色级字段;历史固化(52 号票):响应随行带
# character_section = 本轮实际注入的设定段,同一会话的后续轮次把它原样
# 回传(此时不再带 character_ids,服务端逐字复用、不取角色目录 —— 角色
# 后改不影响已发生对话;空 = 首轮按 character_ids 取最新数据渲染);结果
# 写回 Agent 节点文本区并沿连线投递下游媒体节点)
curl -X POST $CANVAS/canvases/1/generate-prompt -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_id":"n_agent_1","template_id":1,"topic":"参考这个角色再改一版","model":"gpt-4o",
       "media":[{"ref":"/api/assets/6/content","kind":"image"}],
       "character_ids":[11,12],
       "history":[{"role":"user","content":"智能家居",
                   "media":[{"ref":"/api/assets/5/content","kind":"video"}]},
                  {"role":"assistant","content":"...上一轮提示词..."}]}'
# → {"text":"...","character_section":"【角色设定】\n名字:..."}(未注入时
#   character_section 为空串)

# 生成提示词 · 流式(31 号票,请求体与同步端点完全同形(含 32 号票
# media/history[].media 与 52 号票 character_ids/character_section),
# 响应为 SSE):注入角色时流首帧 data: {"character_section":"…"}(与同步
# 响应同形),其后 data: {"delta":"…"} 增量 → data: [DONE] 收尾;流中途
# 失败发 data: {"error":{code,message}}。校验前置:没过完校验(含媒体与
# 角色校验)不给流,失败仍是普通 JSON 错误形状。响应带 X-Accel-Buffering:
# no,反代无需另配。
curl -N -X POST $CANVAS/canvases/1/generate-prompt/stream -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_id":"n_agent_1","template_id":1,"topic":"把色调改暖","model":"gpt-4o"}'
# → data: {"delta":"a ne"}\n\ndata: {"delta":"on city"}\n\ndata: [DONE]\n\n

# 视频反推提示词(video_url 接受厂商 http(s) 地址或素材内容寻址路径;
# 结果落为新 Agent 节点并与视频节点连线)
curl -X POST $CANVAS/canvases/1/reverse-prompt -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_id":"n_v1","video_url":"/assets/5/content","model":"qwen-vl-max"}'
# → {"text":"..."}

# 分析(图片/视频的结构化理解;分镜表或四节画面描述)
curl -X POST $CANVAS/canvases/1/analyze -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_id":"n_i1","media_url":"/assets/3/content","media_kind":"image",
       "model":"qwen-vl-max"}'
# → {"text":"..."}

# 一键翻译歌词(78 号票,翻唱表单的英→中按钮):text 1–3500 字(与 music
# 歌词上限同源)、model 须 token 轨配价(否则 400 model_not_priced);
# 同步聊天调用(与「生成提示词」同族),token 轨计费,来源标记
# gen=lyrics-translate;不进 canvas_tasks、不进生成记录面板。服务端固定
# 指令:翻成中文、逐行对齐、音节数贴近原文保可唱性、保留 [Verse]/[Chorus]
# 等结构标记;译文由编辑器回填歌词框,人工可再改(发送仍走人工确认)。
curl -X POST $CANVAS/canvases/1/translate-lyrics -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"text":"[Verse]\nNight falls slowly on the avenue\n[Chorus]\nRun through the neon rain",
       "model":"gpt-4o"}'
# → {"text":"[Verse]\n夜色在大道上慢慢降落\n[Chorus]\n奔过霓虹雨幕"}
```

### 5.4 模型与技能目录(编辑器下拉/浮层用)

```bash
curl $CANVAS/image-models     -H "Authorization: Bearer $TOKEN"   # 次轨(call)模型
curl $CANVAS/video-models     -H "Authorization: Bearer $TOKEN"   # 秒轨(second)模型
curl $CANVAS/audio-models     -H "Authorization: Bearer $TOKEN"   # 字符轨 TTS 模型(57 号票)
curl $CANVAS/music-models     -H "Authorization: Bearer $TOKEN"   # 按次配乐模型(60 号票)
curl $CANVAS/sfx-models       -H "Authorization: Bearer $TOKEN"   # 按秒音效模型(61 号票,代理网关 /v1/audio/sfx-models)
curl $CANVAS/prompt-templates -H "Authorization: Bearer $TOKEN"   # 启用中的技能(带 description/target)
curl $CANVAS/prompt-models    -H "Authorization: Bearer $TOKEN"   # token 轨聊天模型
```

### 5.5 素材库

```bash
# 上传本机文件(≤256MiB;kind 声明由魔数嗅探裁决,不符 400)
curl -X POST $CANVAS/assets/upload -H "Authorization: Bearer $TOKEN" \
  -F kind=image -F file=@./photo.png
# → {"id":12,"kind":"image","canvas_id":0,"model":"","prompt":"",
#    "url":"","object_key":"uploads/20260929/uuid.png",
#    "content_type":"image/png","size_bytes":204800,...}

# 列表 / 删除
curl "$CANVAS/assets?kind=image&limit=50" -H "Authorization: Bearer $TOKEN"
curl -X DELETE $CANVAS/assets/12 -H "Authorization: Bearer $TOKEN"

# 内容寻址(刻意不挂 JWT:<img>/<video> 带不了 Authorization 头)
curl $CANVAS/assets/12/content
curl -OJ "$CANVAS/assets/12/content?download=1"   # 强制下载(attachment)
```

### 5.6 画布助手(91 号票)

```bash
# 建会话(mode 缺省 ask=先询问我;full=完全授权;授权档存 session,PATCH 随时切)
curl -X POST $CANVAS/canvases/7/assistant/sessions -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"mode":"ask"}'
# → {"session":{"id":5,"canvas_id":7,"title":"","mode":"ask","messages":[],...}}

# 目录 / 详情(详情含 messages 全文)/ 改授权档 / 删除
curl $CANVAS/canvases/7/assistant/sessions -H "Authorization: Bearer $TOKEN"
curl $CANVAS/canvases/7/assistant/sessions/5 -H "Authorization: Bearer $TOKEN"
curl -X PATCH $CANVAS/canvases/7/assistant/sessions/5 -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" -d '{"mode":"full"}'
curl -X DELETE $CANVAS/canvases/7/assistant/sessions/5 -H "Authorization: Bearer $TOKEN"

# SSE 会话流(事件五形状与 Agent 循环一致:delta/tool_call/tool_result/
# done/error,收尾 data: [DONE];写图草案的 tool_call 之后流会静默等待
# 前端应用与回执,最长 5 分钟)
curl -N -X POST $CANVAS/canvases/7/assistant/stream -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"session_id":5,"message":"帮我在画布上加一个角色节点","model":"chat-m"}'

# 前端回执(应用/失败/拒绝;applied 时 result 带新建节点 id 映射等,
# 服务端把回执作 tool_result 喂回循环续跑;无在途调用 409 no_pending_call)
curl -X POST $CANVAS/canvases/7/assistant/sessions/5/receipts -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"call_id":"call_1","status":"applied","result":{"nodes":[{"index":0,"id":"image-9-1"}]}}'

# 对话计费走服务级 key 聊天 token 轨,来源标记 canvas={id} gen=assistant
# (无 node 段);删画布级联删该画布全部会话行。
```

### 5.7 桌宠(92 号票)

```bash
# 桌宠配置(canvas-web 拉取,settings 只读 reader 按请求读表热生效;
# chips 恒为数组)
curl $CANVAS/pet/config -H "Authorization: Bearer $TOKEN"
# → {"pet":{"name":"绿毛球","greeting":"…","chips":["…"],"model":"chat-main",
#    "idle_image":"uploads/20261119/….gif","interactive_image":""}}

# 形象对象读端点(照 /assets/{id}/content 先例故意不挂鉴权:<img> 带不了
# Authorization 头);key 只认当前配置登记的 idle_image/interactive_image
# (未登记键与穿越键一律 404 防遍历);内容类型按魔数回,浏览器可短缓存
# (键不可变)
curl -I "$CANVAS/pet/object?key=uploads%2F20261119%2F%E2%80%A6.gif"
# → 200 Content-Type: image/gif, Cache-Control: private, max-age=3600
```

---

## 六、Agent 面(canvas 服务,API key + agent 作用域;98 号票)

把画布的生成能力开放给外部 agent 的入口,与 MCP 端点 `/mcp` 同一套能力。完整的参数表、26 个 MCP 工具与客户端接入写法见 **[agent-api.md](agent-api.md)**,这里只留最短路径。

```bash
AGENT="sk-…开通了 agent 面的 key…"      # 开通方式见 4.2

# 能力清单(模型名从这里取)
curl -s "$CANVAS/agent/v1/capabilities" -H "Authorization: Bearer $AGENT"

# 提交生图并等到出图;应答里 asset.url 可直接下载、asset.ref 可回填参考输入
curl -s -X POST "$CANVAS/agent/v1/tasks" -H "Authorization: Bearer $AGENT" \
  -H "Content-Type: application/json" -d '{
    "kind":"image","prompt":"一只戴圆框眼镜的橘猫坐在书堆上,水彩插画",
    "model":"og-image-2.5","size":"1024x1024","wait_seconds":120
  }'
# → {"task_id":"ct_…","kind":"image","status":"succeeded","canvas_id":0,"node_id":"",
#    "asset":{"id":777,"kind":"image","ref":"/api/assets/777/content","url":"https://…/agent/ct_…/image.png"},…}

# 读 / 等待 / 取消 / 重试 / 列表(只认这把 key 付费的任务)
curl -s "$CANVAS/agent/v1/tasks/ct_…?wait_seconds=60" -H "Authorization: Bearer $AGENT"
curl -s -X POST "$CANVAS/agent/v1/tasks/ct_…/cancel" -H "Authorization: Bearer $AGENT"
curl -s -X POST "$CANVAS/agent/v1/tasks/ct_…/retry" -H "Authorization: Bearer $AGENT"
curl -s "$CANVAS/agent/v1/tasks?status=failed" -H "Authorization: Bearer $AGENT"

# MCP(Streamable HTTP,无状态):Accept 必须同时带两种类型
curl -s "$CANVAS/mcp" -H "Authorization: Bearer $AGENT" \
  -H "Content-Type: application/json" -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
# → {"result":{"tools":[…26 个…]}}
```

其余 REST 端点:`GET /agent/v1/canvases`、`GET /agent/v1/canvases/{id}`、`GET /agent/v1/ips`、`GET /agent/v1/voices`、`GET /agent/v1/assets`、`POST /agent/v1/prompt/generate`、`POST /agent/v1/prompt/reverse`、`POST /agent/v1/media/analyze`、`POST /agent/v1/lyrics/translate`。`POST /agent/v1/tasks` 的 `kind` 取 `image` / `panorama` / `video` / `music` / `sfx` / `speech` / `voice` / `character_sheets`,带 `canvas_id` 即把产物落成画布节点。

拒绝码:未带 / 不对 / 已吊销 / 已过期的 key 为 401 `missing_api_key` / `invalid_api_key` / `key_revoked` / `key_expired`(与中转面同码),key 有效但未开通 agent 面为 403 `agent_scope_required`。费用记在这把 key 的额度上。

---

## 附:端口对照

| 服务 | compose 端口 | dev 端口 |
|---|---|---|
| gateway(本表 /auth /admin /v1)| 8080 | 8080 |
| canvas(画布面)| 8081 | 8081 |
| admin-web 前端 | 8090 | 5173 |
| canvas-web 前端 | 8091 | 5174 |

桌面版:gateway 与 canvas 同进程装配,中转面仍监听固定本机端口(以应用设置为准)。
