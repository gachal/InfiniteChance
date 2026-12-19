/**
 * Shared request layer for both frontends (admin-web, canvas/web).
 * Framework-agnostic: apps inject their own fetch when testing.
 */

export type DepStatus = 'up' | 'down'

export interface DepCheck {
  status: DepStatus
  error?: string
}

export interface HealthReport {
  service: string
  status: 'ok' | 'degraded'
  checks: Record<string, DepCheck>
}

/** A session as answered by /auth/init and /auth/login. */
export interface SessionInfo {
  token: string
  expires_at: string
  username: string
}

/** GET /auth/status — has the first admin been created? */
export interface AuthStatus {
  initialized: boolean
}

/** GET /auth/me — the identity behind the presented token. */
export interface AdminIdentity {
  username: string
  expires_at: string
}

/** Channel types this build can relay and probe (45 号票起四种):
 * openai = OpenAI 兼容 Bearer;tencent-vod = 腾讯云 VOD AIGC(TC3 凭据在
 * config);volcengine-ark = 火山方舟 Seedance(单 Bearer key、MVP 仅
 * videos 能力);minimax = MiniMax 原生视频 API H3/H3-Max(单 Bearer key、
 * MVP 仅 videos 能力);dashscope = 阿里云百炼 DashScope 视频面(单百炼
 * API Key、BaseURL 为工作空间域名根、MVP 仅 videos 能力)。 */
export const CHANNEL_TYPES = ['openai', 'tencent-vod', 'volcengine-ark', 'minimax', 'dashscope'] as const
export type ChannelType = (typeof CHANNEL_TYPES)[number]

/** A vendor channel as answered by the admin gateway APIs. The vendor
 * secret never crosses the wire — only has_key and its last-4 hint. */

export interface Channel {
  id: number
  name: string
  type: string
  base_url: string
  has_key: boolean
  key_hint?: string
  /** Type-specific settings. Secret-key entries (name contains secret/key)
   * come back blanked; config_hints carries their tail hints. */
  config?: Record<string, string>
  config_hints?: Record<string, string>
  capabilities: string[]
  model_map: Record<string, string>
  priority: number
  weight: number
  enabled: boolean
  created_at: string
  updated_at: string
}

/** Channel config sent to create/update. api_key empty on update keeps the
 * stored secret; on create it is required. */
export interface ChannelInput {
  name: string
  type: string
  base_url: string
  api_key?: string
  /** Secret-key entries empty on update keep the stored value. */
  config?: Record<string, string>
  /** Empty array defaults to chat-only; images/videos must be explicit. */
  capabilities?: string[]
  model_map: Record<string, string>
  priority: number
  weight: number
  enabled: boolean
}

/** One-click connectivity probe verdict. */
export interface ChannelTestResult {
  ok: boolean
  latency_ms: number
  detail?: string
  error?: string
}

export type ApiKeyStatus = 'active' | 'revoked' | 'expired'

/** An issued gateway key. The full sk- value exists only on the create
 * response (CreatedApiKey); every other view shows the prefix. */
export interface ApiKeyRecord {
  id: number
  name: string
  prefix: string
  quota_usd: number
  status: ApiKeyStatus
  /** Agent 面作用域开关(98 号票):true = 这把 key 另可调画布服务的 /agent/v1 与 /mcp。 */
  agent_enabled: boolean
  expires_at: string | null
  revoked_at: string | null
  created_at: string
  updated_at: string
}

export interface CreatedApiKey extends ApiKeyRecord {
  /** 完整 key 值,仅创建响应返回这一次。 */
  key: string
}

export interface ApiKeyInput {
  name: string
  /** RFC3339;缺省 = 永不过期。 */
  expires_at?: string
  initial_quota_usd?: number
  /** 开通 Agent 面(98 号票);缺省 false = 只能走 /v1。 */
  agent_enabled?: boolean
}

/** One quota ledger row: what changed, the balance right after, and why. */
export interface QuotaEntry {
  id: number
  delta_usd: number
  balance_usd: number
  reason: string
  created_at: string
}

// ---- 网关管理:技能(挂 /admin/prompt-templates,需 JWT 会话)----

/** 技能目标徽章(29 号票):纯展示与 `/` 浮层筛选,后端零行为、投递不
 * 校验;any = 无目标之分(缺省)。 */
export type SkillTarget = 'image' | 'video' | 'any'

/** 一条技能(原「提示词模板」,29 号票更名;表名与 API 路径不动):
 * template 内含 {topic} 占位符,Agent 会话首条指令以主题替换;画布侧动作
 * 每次即时读库,增删改立即生效(11 号票)。description 是技能卡副标题
 * (可空),target 是目标徽章。 */
export interface PromptTemplate {
  id: number
  name: string
  description: string
  template: string
  target: SkillTarget
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface PromptTemplateInput {
  name: string
  description?: string
  template: string
  /** 缺省 any。 */
  target?: SkillTarget
  /** 缺省视为启用;显式 false 停用。 */
  enabled?: boolean
}

// ---- 画布(canvas/server,挂 /canvases,需 JWT 会话)----

/** 整图 JSON 文档:节点与连线。节点类型与数据形状由编辑器
 * (canvas/web + vue-flow)定义,请求层保持宽松,只保证整图可序列化往返。 */
export interface CanvasGraph {
  nodes: unknown[]
  edges: unknown[]
}

/** 列表项:不带图(整图文档可能很大,列表页只需要名字)。ip_id/ip_name/
 * type 是 50 号票的分组面 —— 画布必归属 IP,type 是注册表驱动的媒介标签
 * (后端不校验枚举,可能回落任意串)。 */
export interface CanvasSummary {
  id: number
  name: string
  version: number
  ip_id: number
  ip_name: string
  type: string
  created_at: string
  updated_at: string
}

/** 画布详情:含整图 JSON。 */
export interface CanvasDetail extends CanvasSummary {
  graph: CanvasGraph
}

/** 画布列表过滤(50 号票):ip_id 缺省 = 全部。 */
export interface ListCanvasesParams {
  ip_id?: number
}

/** 新建画布(50 号票):ip_id 必填(画布必归属 IP);type 缺省 general,
 * 后端不校验枚举值照存。 */
export interface CreateCanvasInput {
  name: string
  ip_id: number
  type?: string
}

/** 画布部分更新(50 号票 PATCH):name/type/ip_id 任选;ip_id 即「画布
 * 移动」—— 只改归属,历史素材行不回填(旧产物留在原 IP 名下)。 */
export interface PatchCanvasInput {
  name?: string
  type?: string
  ip_id?: number
}

// ---- IP 企划(canvas/server,挂 /ips,需 JWT 会话,50 号票)----

/** 一个 IP 企划:创作侧第一层容器(ACG 企划/作品宇宙),下挂多张画布。
 * cover_asset_id 引用素材行(0 = 无封面,卡片回落「渐变+首字」占位);
 * canvas_count / latest_at 是列表投影(名下画布数、最近更新时点 —— 排序
 * 键 = IP 自身与名下画布 max(updated_at) 取大者,新到旧)。style 是画面
 * 风格(69 号票):企划级一句话风格定位,空串 = 未定(无风格注入)。 */
export interface IPRecord {
  id: number
  name: string
  description: string
  cover_asset_id: number
  style: string
  canvas_count: number
  latest_at: string
  created_at: string
  updated_at: string
}

export interface CreateIPInput {
  name: string
  description?: string
  cover_asset_id?: number
}

/** IP 部分更新:字段任选;cover_asset_id 显式 0 = 清除封面;style 显式
 * 空串 = 清除画面风格(69 号票,服务端 trim、≤500 字)。 */
export interface PatchIPInput {
  name?: string
  description?: string
  cover_asset_id?: number
  style?: string
}

// ---- 角色库(canvas/server,51 号票,需 JWT 会话)----

/** 一条设定图:纯素材引用(asset_id 指向素材行)。label 是展示标签
 * (前端白名单六类:三视图/多视图/表情集/色板/姿态/其他,后端存字符串
 * 不校验枚举);视图类(三视图/多视图)是主资产,展示面排序置前。
 * 素材行被删后本行保留,展示面落「素材不可用」占位可手动移除。 */
export interface CharacterImageRecord {
  id: number
  character_id: number
  variant_id: number
  asset_id: number
  label: string
  sort: number
}

/** 一个造型变体:换装 = 新建变体后成套上传新视图(资产的一级组织维度)。
 * 建角色自动带「默认」变体,最后一个不可删(409 variant_last_one)。 */
export interface CharacterVariantRecord {
  id: number
  character_id: number
  name: string
  /** 服装描述,自由文本。 */
  note: string
  /** 配色指定(84 号票):自由文本 HEX 行,如「发色:#1A2E;肤色:#FFE0D0;
   * …」,服务端限 500 runes;空串 = 无配色、生成注入面整段跳过。 */
  palette: string
  sort: number
  images: CharacterImageRecord[]
  created_at: string
  updated_at: string
}

/** 一个 IP 级角色:角色圣经的载体与设定图锚的一致性源(ADR 0004 定案 3)。
 * variants 是完整树(角色 → 变体 → 图,目录一次取全);cover_asset_id 是
 * 卡片首图投影(首个变体排序最前的视图类图,无则任意第一张,0 = 渐变+
 * 首字占位)。detail 是纯文本详细设定,展示 pre-wrap 不解析 markdown。 */
export interface CharacterRecord {
  id: number
  ip_id: number
  name: string
  alias: string
  description: string
  detail: string
  cover_asset_id: number
  /** 绑定音色的台账行引用(57 号票,0 = 未绑定;粒度角色级,变体级显式
   * 不做 —— 声音跟人不跟衣服)。 */
  voice_id: number
  variants: CharacterVariantRecord[]
  created_at: string
  updated_at: string
}

export interface CreateCharacterInput {
  name: string
  alias?: string
  description?: string
  detail?: string
}

/** 角色部分更新:字段任选;空串 = 清空可选字段。voice_id 显式给出即
 * 「绑定/换绑」,0 = 解除(57 号票,服务端校验台账行存在且 status=OK)。 */
export interface PatchCharacterInput {
  name?: string
  alias?: string
  description?: string
  detail?: string
  voice_id?: number
}

export interface CreateCharacterVariantInput {
  name: string
  note?: string
  /** 配色指定(84 号票):自由文本 HEX 行,可空;UI 预填抄当前选中变体。 */
  palette?: string
}

/** 变体部分更新:改名字/服装描述/配色/展示排序(空串 = 清除配色)。 */
export interface PatchCharacterVariantInput {
  name?: string
  note?: string
  palette?: string
  sort?: number
}

/** 锚一张设定图:双入口 —— 本机先经 /api/assets/upload?ip_id= 入素材库
 * 再引用,或素材库/角色挑选器选已有图。 */
export interface CreateCharacterImageInput {
  variant_id: number
  asset_id: number
  label?: string
  sort?: number
}

/** 设定图部分更新:label/sort/换变体(变体必须同角色,400)。 */
export interface PatchCharacterImageInput {
  label?: string
  sort?: number
  variant_id?: number
}

// ---- 无画布任务(70 号票,ADR 0007;挂 /ips/:id/tasks,需 JWT 会话)----
// IP 库级生成路径的第一条:角色设定图。prompt 由服务端按五类型模板拼装
// (不收 prompt 字段),任务行 canvas_id=0、ip_id 携归属;轮询走单查,
// 产物是素材行,锚定由前端在任务成功后调 createCharacterImage。

/** 提交 IP 设定图任务的请求体:sheet_type ∈ 三视图/多视图/表情集/色板/
 * 姿态(缺省三视图,服务端同默认);image_urls 同画布图生图(≤9 条:
 * 厂商 http(s) 地址或素材内容寻址路径,服务端逐条解引用);background
 * 仅 "transparent"。 */
export interface CreateIPTaskInput {
  character_id: number
  variant_id: number
  sheet_type?: string
  model: string
  size?: string
  background?: string
  image_urls?: string[]
}

// ---- 场景库 / 道具库(canvas/server,65 号票,需 JWT 会话)----
// 资产库三类实体的第二、三类:照角色库同构但无造型变体(日景/夜景、
// 使用态等变体语义用 images 的 label 表达);label 前端白名单(场景:
// 全景/日景/夜景/局部/其他;道具:多视图/细节/使用态/其他),后端存
// 字符串不校验枚举。

/** 一条场景/道具设定图:纯素材引用(asset_id 指向素材行)。素材行被删后
 * 本行保留,展示面落「素材不可用」占位可手动移除。 */
export interface SceneImageRecord {
  id: number
  scene_id: number
  asset_id: number
  label: string
  sort: number
}

/** 一个 IP 级场景:跨镜复用的一致性源。images 是完整树(场景 → 图,目录
 * 一次取全);cover_asset_id 是卡片首图投影(排序最前的「全景」图优先,
 * 无则第一张,0 = 渐变+首字占位);无造型变体、无音色绑定。 */
export interface SceneRecord {
  id: number
  ip_id: number
  name: string
  alias: string
  description: string
  detail: string
  cover_asset_id: number
  images: SceneImageRecord[]
  created_at: string
  updated_at: string
}

/** 一条道具设定图:纯素材引用,语义同场景图。 */
export interface PropImageRecord {
  id: number
  prop_id: number
  asset_id: number
  label: string
  sort: number
}

/** 一个 IP 级道具:跨镜复用的一致性源(cover 取「多视图」优先,语义同
 * 场景封面)。 */
export interface PropRecord {
  id: number
  ip_id: number
  name: string
  alias: string
  description: string
  detail: string
  cover_asset_id: number
  images: PropImageRecord[]
  created_at: string
  updated_at: string
}

export interface CreateSceneInput {
  name: string
  alias?: string
  description?: string
  detail?: string
}

/** 场景部分更新:字段任选;空串 = 清空可选字段。 */
export interface PatchSceneInput {
  name?: string
  alias?: string
  description?: string
  detail?: string
}

/** 锚一张场景设定图:双入口 —— 本机先经 /api/assets/upload?ip_id= 入素材库
 * 再引用,或素材库/挑选器选已有图。 */
export interface CreateSceneImageInput {
  asset_id: number
  label?: string
  sort?: number
}

/** 场景设定图部分更新:label/sort。 */
export interface PatchSceneImageInput {
  label?: string
  sort?: number
}

export interface CreatePropInput {
  name: string
  alias?: string
  description?: string
  detail?: string
}

/** 道具部分更新:字段任选;空串 = 清空可选字段。 */
export interface PatchPropInput {
  name?: string
  alias?: string
  description?: string
  detail?: string
}

/** 锚一张道具设定图:语义同场景图。 */
export interface CreatePropImageInput {
  asset_id: number
  label?: string
  sort?: number
}

/** 道具设定图部分更新:label/sort。 */
export interface PatchPropImageInput {
  label?: string
  sort?: number
}

/** 上游音色生命周期(56 号票契约,原样英文态字):DEPLOYING 部署中、
 * OK 可用、UNDEPLOYED 上游审核未通过。 */
export type VoiceStatus = 'DEPLOYING' | 'OK' | 'UNDEPLOYED'

/** 音色台账行(57 号票):worker 在上游部署完成时落库;channel_id 是
 * 钉定渠道(合成/删除必须回同一渠道),voice_id 是上游句柄。全局作用域,
 * 不带 ip_id(音色可跨 IP 复用)。 */
export interface VoiceRecord {
  id: number
  voice_id: string
  channel_id: number
  target_model: string
  name: string
  source_mode: 'design' | 'clone'
  source_prompt: string
  sample_asset_id: number
  preview_asset_id: number
  status: VoiceStatus
  created_at: string
  updated_at: string
}

/** 音色改名(仅本地显示名)。 */
export interface PatchVoiceInput {
  name: string
}

/** 自动保存成功后的版本指针,下一次保存必须带上它。 */
export interface SaveGraphResult {
  version: number
  updated_at: string
}

/** 画布生成任务状态:排队 → 生成中 → 成功/失败/已取消;失败可在节点上
 * 原地重试(同一任务回队);取消只属于视频任务(12 号票,同步生图没有
 * 可撤销的提交)。 */
export type CanvasTaskStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled'

/** 服务端编排的生成任务。node_id 绑定到编辑器里展示结果的节点;
 * image_url / video_url 是产物地址(成功时与素材行同值),asset_id 是
 * 素材库引用;seconds 只属于视频任务(0 = 自动,不传维持厂商缺省),
 * ratio 是视频任务的显式宽高比串(空 = 不传);background 是图片任务的
 * 透明背景标记(37 号票,空串 = 未开,"transparent" = 透明)。 */
export interface CanvasTask {
  id: string
  canvas_id: number
  node_id: string
  /** 无画布任务的 IP 归属(70 号票);画布任务恒 0。 */
  ip_id: number
  kind: string
  prompt: string
  model: string
  size: string
  ratio: string
  background: string
  /** kind=video:期望时长(0 = 自动);kind=sfx:音效时长(1–30,61 号票,
   * composer 回填音频节点的 seconds 元数据);其余 kind 恒 0。 */
  seconds: number
  status: CanvasTaskStatus
  attempts: number
  error: string
  asset_id: number
  image_url: string
  video_url: string
  /** kind=tts 的服务端计费字符数(网关 usage.chars,57 号票评审 F2);
   * 其余 kind 恒 0。编辑器据此回填音频节点的 chars 元数据。 */
  chars: number
  /** kind=music 的歌曲事实(62 号票):歌词原文与纯音乐开关(false = 人声
   * 歌曲);其余 kind 恒 空串/true。编辑器据此回填音频节点的 lyrics 与
   * source:'song'。 */
  lyrics: string
  instrumental: boolean
  /** kind=music 的翻唱参考(78 号票):提交时服务端已解析的厂商可达地址;
   * 其余 kind 与普通音乐/歌曲任务恒空串。素材 id 不在任务行 —— 编辑器
   * 的 ref_asset_id(节点 data)才是显示与溯源的锚。 */
  audio_ref: string
  /** kind=music 的旋律保持强度(80 号票):cover 请求实际携带的
   * cover_strength(0–1);未携带(走上游缺省)或其余 kind 为空。编辑器
   * 据此补写音频节点的 strength 元数据(缺空缺才补,已带不覆盖)。 */
  cover_strength?: number
  /** kind=image 的场景类型(81 号票):'3d_panorama' = 全景任务(腾讯原生
   * 全景通路,prompt 恒空串、参考图恰好 1);空/缺省 = 普通生图。生成记录
   * 面板按非空出「全景」徽章,编辑器据此区分全景回填链。 */
  scene_type?: string
  created_at: string
  updated_at: string
}

/** 视频任务的结构化参考(24 号票):url 接受厂商 http(s) 地址或素材内容
 * 寻址路径(服务端解出真实地址并校验素材种类与角色相符);kind/role 的
 * 合法组合 —— 首帧/尾帧/参考图必须 image、参考视频必须 video、参考音频
 * 必须 audio,数量上限首帧/尾帧/参考视频/参考音频各 1、参考图 9(42 号票
 * 放宽,另三类参考合计 ≤9)。 */
export interface CanvasVideoRef {
  url: string
  kind: 'image' | 'video' | 'audio'
  role: 'first_frame' | 'last_frame' | 'reference_image' | 'reference_video' | 'reference_audio'
}

/** 提交生成任务的请求体。kind=image 为文生图/图生图(image_urls 带参考
 * 图列表,≤9 条:厂商 http(s) 地址或素材内容寻址路径,服务端逐条解引用,
 * 21 号票定 4、43 号票放宽到 9),background 可选(37 号票:仅
 * "transparent" 一个枚举值,透明
 * 背景产物为带 alpha 的 PNG;缺省 = 不传);kind=video 为视频生成(24 号
 * 票对话框范式):video_refs 带全模态参考(空/缺省 = 文生视频;12 号票的
 * 单串 image_url 仍兼容),seconds 可选(缺省 = 自动,厂商缺省时长),
 * size 为分辨率档位串(480p/720p/1080p),ratio 为显式宽高比。 */
export interface CreateCanvasTaskInput {
  node_id: string
  kind: 'image' | 'video' | 'voice' | 'tts' | 'music' | 'sfx'
  /** 风格描述(1–2000 字)。79 号票起可选:同曲换词(relyric)的风格
   * prompt 选填,空 = 不送(上游是否吃 prompt 未证实,有则透传);其余
   * kind 仍必填,由调用侧表单校验保证。 */
  prompt?: string
  model: string
  size?: string
  ratio?: string
  background?: string
  image_url?: string
  image_urls?: string[]
  video_refs?: CanvasVideoRef[]
  /** kind=video:期望时长(缺省 = 自动,厂商缺省时长);kind=sfx:音效
   * 时长(1–30 整数,61 号票;模型域如 Kling [3,10] 由上游裁)。 */
  seconds?: number
  /** kind=voice 的创建表单事实(57 号票):mode/name/target_model +
   * design 的 voice_prompt 或 clone 的 sample_asset_id(素材行引用,
   * 服务端就地解出 http(s) 地址),preview_text 15–200 字。 */
  voice?: CreateVoiceTaskSpec
  /** kind=tts 的合成入参:voice_ledger_id 指向 voices 台账行,text 是
   * 台词(≤600,原文计费),instruction 可选演绎指令(≤500)。 */
  tts?: CreateTtsTaskSpec
  /** kind=music 的歌曲事实(62 号票):instrumental 缺省 true(纯音乐,
   * 60 号票行为不变),false = 人声歌曲;lyrics ≤3500 选填(留空由模型
   * 自动写词),纯音乐携带歌词 400(与网关互斥校验同款)。
   * prompt 仍是风格描述(1–2000 字)。 */
  instrumental?: boolean
  lyrics?: string
  /** kind=music 的翻唱参考(78 号票):可选单串,厂商 http(s) 地址或素材
   * 内容寻址路径(/api/assets/{id}/content,服务端解出真实地址落行);
   * data: 内联拒绝;缺省不传 = 普通音乐/歌曲任务(62 号票行为不变);
   * 79 号票起同曲换词恒带(audio_ref 非空 + lyrics 必填 = Song Edit
   * 语义,网关按渠道裁决落 mureka 或 400)。 */
  audio_ref?: string
  /** kind=music 的旋律保持强度(80 号票):0–1 数值,越高越贴原曲旋律;
   * 同曲换词恒显式送(缺省 0.55 也送 —— 数值型没有空串歧义),普通
   * 音乐/歌曲任务不传;越界网关 400(invalid_request_error)。 */
  cover_strength?: number
  /** kind=image 的场景类型(81 号票):当前仅收 '3d_panorama'(腾讯原生
   * 全景通路:prompt 恒空串 —— 上游不吃提示词;image_urls 恰好 1 条参考
   * 场景图;上游固定输出 8K 2:1);其他值网关 400,缺省不传 = 普通生图,
   * 行为逐字节不变。 */
  scene_type?: string
}

/** 音色创建任务的表单(57 号票)。 */
export interface CreateVoiceTaskSpec {
  mode: 'design' | 'clone'
  name: string
  target_model: string
  voice_prompt?: string
  preview_text: string
  sample_asset_id?: number
}

/** 台词合成任务的入参(57 号票)。 */
export interface CreateTtsTaskSpec {
  voice_ledger_id: number
  text: string
  instruction?: string
}

/** 画布侧技能目录项(仅启用中的技能;29 号票带描述与目标徽章)。 */
export interface PromptTemplateOption {
  id: number
  name: string
  description: string
  target: SkillTarget
}

/** 模型价格摘要(38 号票):目录端点随名单附带的投影,人类人民币单位,
 * 字段形状对齐服务端 pricing.PriceSummary;仅作展示与发送前预估,不参与
 * 计费(计费永远读服务端价格行)。哪些字段有意义随 unit 而定。 */
export interface ModelPriceSummary {
  unit: string
  ratio?: number
  input_cny_per_mtokens?: number
  output_cny_per_mtokens?: number
  size_tokens_per_second?: Record<string, number>
  default_tokens_per_second?: number
  cny_per_call?: number
  size_factors?: Record<string, number>
  /** character 轨单价:元/万字符(56 号票,台词合成按输入字符计)。 */
  cny_per_10k_chars?: number
}

/** 模型目录(38 号票):models 名单照旧,prices 是按模型名索引的价格摘要
 * (旧服务端不带 prices 时为空对象,消费方照常只读名单)。 */
export interface ModelCatalog {
  models: string[]
  prices: Record<string, ModelPriceSummary>
}

/** Agent 会话媒体附件的一条引用(32 号票):ref 持久化素材内容寻址路径
 * (/api/assets/{id}/content,永久地址,整图 JSON 不背 base64)或厂商
 * http(s) 地址;data: URI 进不了网关媒体契约,前端也不产生。 */
export interface AgentChatMedia {
  ref: string
  kind: 'image' | 'video'
}

/** Agent 节点多轮对话的一轮(29 号票):role+content 随节点 data 持久化
 * (整图 JSON),20 轮上限超出截断最旧;32 号票起 user 轮可携 media
 * (单条 ≤4 图 + ≤1 视频,混合允许;assistant 恒纯文本),媒体随轮滚出
 * 截断,发送成功后这些引用进入历史并逐轮全量重发。 */
export interface AgentChatMessage {
  role: 'user' | 'assistant'
  content: string
  media?: AgentChatMedia[]
}

/** 生成提示词的请求体(29 号票 Agent 会话;32 号票多模态):template_id
 * 可选 —— 缺省/0 = 未选技能,服务端用内置通用「提示词书写」指令作首条;
 * topic 为本轮输入(主题或修改意见);media 为本轮附件引用(内容寻址
 * 路径或厂商 http(s) 地址,≤4 图 + ≤1 视频);history 为此前的对话轮次
 * (不含本轮,不含首条指令 —— 那由服务端按技能即时渲染,user 轮可带
 * media);character_ids 为本轮注入的角色(52 号票,可选,按选择序 ——
 * 服务端校验存在与 IP 归属后把「【角色设定】」段拼进首条指令;只在会话
 * 首轮或注入配置变更后的首轮上送,取角色最新数据);character_section 为
 * 已固化的设定段(52 号票历史固化,可选)—— 后续轮次把首轮响应带回的
 * 段原样回传,服务端逐字复用不再取角色目录,会话中途角色后改不影响已
 * 发生对话;与 character_ids 同给时固化段优先。model 是 token 轨聊天模型;
 * node_id 可选,用于用量归因。 */
export interface GeneratePromptInput {
  node_id?: string
  template_id?: number
  topic: string
  model: string
  media?: AgentChatMedia[]
  history?: AgentChatMessage[]
  character_ids?: number[]
  character_section?: string
}

/** 生成提示词的响应:text 由编辑器写入 Agent 节点文本区并沿连线投递;
 * character_section 是本轮实际注入的「【角色设定】」段(52 号票历史固化)
 * —— 编辑器把它持久进节点 data,同一会话的后续轮次原样回传;未注入时
 * 缺省(同步端点回空串)。 */
export interface GeneratePromptResult {
  text: string
  character_section?: string
}

// ---- Agent 工具循环(63 号票;SSE 事件协议 = ADR 0006 前后端契约)----

/** Agent 流的文本增量事件。 */
export interface AgentDeltaEvent {
  type: 'delta'
  text: string
}

/** Agent 流的工具调用开始事件:id/name 来自上游,args 是调用参数的 JSON
 * 值(服务端解析失败时缺省 —— 前端按无参展示)。 */
export interface AgentToolCallEvent {
  type: 'tool_call'
  id: string
  name: string
  args?: unknown
}

/** Agent 流的工具结果事件:summary 人读文本(过程展示与持久摘要行的
 * 原料),payload 结构化 —— 写图类 = 前端应用的图改动草案(ADR 0006
 * 单一写者:后端不改库内图),库表类 = 后端已直写的证据;缺省 = 无前端
 * 可应用物。 */
export interface AgentToolResultEvent {
  type: 'tool_result'
  id: string
  name: string
  summary?: string
  payload?: unknown
}

/** Agent 流的收尾事件:text 是最终回答全文(整个循环各轮文本按序拼接,
 * 与已流出的 delta 连续不跳变),summary 是工具调用摘要行(持久纪律:
 * assistant 轮 = 全文 + 摘要行;无工具轮缺省)。 */
export interface AgentDoneEvent {
  type: 'done'
  text: string
  summary?: string
}

/** Agent 流的中途失败事件:与网关 OpenAI error object 同族。 */
export interface AgentErrorEvent {
  type: 'error'
  error: { code?: string; message?: string }
}

export type AgentStreamEvent =
  | AgentDeltaEvent
  | AgentToolCallEvent
  | AgentToolResultEvent
  | AgentDoneEvent
  | AgentErrorEvent

/** 解析一帧 Agent SSE data 载荷(63 号票五形状):[DONE] 收尾标记、未知
 * 形状与不可解析的帧都返回 null —— 调用方跳过不打断。 */
export function parseAgentEvent(payload: string): AgentStreamEvent | null {
  if (payload === '[DONE]') {
    return null
  }
  let parsed: unknown
  try {
    parsed = JSON.parse(payload)
  } catch {
    return null
  }
  if (typeof parsed !== 'object' || parsed === null) {
    return null
  }
  const ev = parsed as Record<string, unknown>
  switch (ev.type) {
    case 'delta':
      return typeof ev.text === 'string' ? { type: 'delta', text: ev.text } : null
    case 'tool_call': {
      if (typeof ev.id !== 'string' || typeof ev.name !== 'string') {
        return null
      }
      const out: AgentToolCallEvent = { type: 'tool_call', id: ev.id, name: ev.name }
      if (ev.args !== undefined) {
        out.args = ev.args
      }
      return out
    }
    case 'tool_result': {
      if (typeof ev.id !== 'string' || typeof ev.name !== 'string') {
        return null
      }
      const out: AgentToolResultEvent = { type: 'tool_result', id: ev.id, name: ev.name }
      if (typeof ev.summary === 'string' && ev.summary !== '') {
        out.summary = ev.summary
      }
      if (ev.payload !== undefined) {
        out.payload = ev.payload
      }
      return out
    }
    case 'done': {
      if (typeof ev.text !== 'string') {
        return null
      }
      const out: AgentDoneEvent = { type: 'done', text: ev.text }
      if (typeof ev.summary === 'string' && ev.summary !== '') {
        out.summary = ev.summary
      }
      return out
    }
    case 'error': {
      const err = ev.error
      if (typeof err !== 'object' || err === null) {
        return { type: 'error', error: {} }
      }
      const shape = err as { code?: unknown; message?: unknown }
      return {
        type: 'error',
        error: {
          ...(typeof shape.code === 'string' ? { code: shape.code } : {}),
          ...(typeof shape.message === 'string' ? { message: shape.message } : {}),
        },
      }
    }
    default:
      return null
  }
}

/** 解析流首的「【角色设定】」固化段帧(52 号票形状,63 号票 Agent 流沿用
 * 同一帧形):非该形状的载荷返回 undefined。 */
export function parseCharacterSection(payload: string): string | undefined {
  try {
    const parsed = JSON.parse(payload) as unknown
    if (typeof parsed === 'object' && parsed !== null) {
      const section = (parsed as { character_section?: unknown }).character_section
      if (typeof section === 'string') {
        return section
      }
    }
  } catch {
    // 不可解析:按无固化段处理
  }
  return undefined
}

/** Agent 流的返回:text 以 done 事件为准的最终回答全文;summary 是持久
 * 摘要行;character_section 是本轮固化设定段(仅流首帧出现时带回)。 */
export interface AgentStreamResult {
  text: string
  summary?: string
  character_section?: string
}

/** Agent 流的过程回调:delta 走实时渲染,tool_call/tool_result 走过程展示
 * 与前端落图(ADR 0006:写图类 payload 由前端应用)。 */
export interface AgentStreamHandlers {
  onDelta?: (delta: string) => void
  onToolCall?: (event: AgentToolCallEvent) => void
  onToolResult?: (event: AgentToolResultEvent) => void
}

// ---- 画布助手(91 号票)----

/** 一条助手会话持久消息(91 号票持久纪律):user 轮全文;assistant 轮 =
 * 最终回答全文 + 工具调用摘要行;循环中间帧不入库。 */
export interface AssistantMessage {
  role: 'user' | 'assistant'
  content: string
  summary?: string
}

/** 画布助手会话(绑死画布,不跨画布移动):mode 是授权档(ask = 先询问
 * 我 / full = 完全授权,各会话各记各的),messages 是一列 JSON 文档。 */
export interface AssistantSession {
  id: number
  canvas_id: number
  title: string
  mode: 'ask' | 'full'
  messages: AssistantMessage[]
  created_at: string
  updated_at: string
}

/** 建会话入参:mode 缺省 ask(服务端归一)。 */
export interface CreateAssistantSessionInput {
  mode?: 'ask' | 'full'
}

/** 改会话入参:两键皆可选,非空才写(面板切档 = 改 mode)。 */
export interface UpdateAssistantSessionInput {
  title?: string
  mode?: 'ask' | 'full'
}

/** 前端回执(91 号票协议扩展):call_id 匹配在途草案调用;applied 时
 * result 是结构化结果(新建节点 id 映射 / 任务提交证据),failed/rejected
 * 时 message 是人读原因,如实喂回模型。 */
export interface AssistantReceiptInput {
  call_id: string
  status: 'applied' | 'failed' | 'rejected'
  message?: string
  result?: unknown
}

/** 助手会话流入参:session_id 定会话(服务端按它载入历史),message 是
 * 本轮输入,model 是聊天模型(目录 = GET /prompt-models)。 */
export interface AssistantStreamInput {
  session_id: number
  message: string
  model: string
}

/** 视频反推提示词的请求体(13 号票):video_url 是视频节点持有的地址
 * (厂商 http(s) 地址,或素材内容寻址路径 /api/assets/{id}/content),
 * model 是 token 轨聊天模型;node_id 可选,用于用量归因。 */
export interface ReversePromptInput {
  node_id?: string
  video_url: string
  model: string
}

/** 视频反推提示词的响应:文本由编辑器落为新的 Agent 节点(29 号票)。 */
export interface ReversePromptResult {
  text: string
}

/** 画布分析(17 号票)的请求体:media_url 与反推同一套引用规则(厂商
 * http(s) 地址,或素材内容寻址路径;data URI 服务端拒绝),media_kind
 * 声明输入是视频还是图片,model 是 token 轨聊天模型;node_id 是承接
 * 结果的分析节点 id,用于用量归因。 */
export interface AnalyzeInput {
  node_id?: string
  media_url: string
  media_kind: 'video' | 'image'
  model: string
}

/** 画布分析的响应:结构化分镜 markdown,由编辑器写入分析节点。 */
export interface AnalyzeResult {
  text: string
}

/** 一键翻译歌词(78 号票)的请求体:text 是原歌词(1–3500 字),model 是
 * token 轨聊天模型;同步聊天调用,不进 canvas_tasks。 */
export interface TranslateLyricsInput {
  text: string
  model: string
}

/** 一键翻译歌词的响应:中文译文,编辑器回填替换歌词框(人工可再改)。 */
export interface TranslateLyricsResult {
  text: string
}

// ---- 素材库(挂 /assets,canvas/server;列表/删除需 JWT 会话,14 号票)----

// ---- 画布:预演台节点场景数据(39 号票)----
// 随预演台节点 data 存整图 JSON(27 号票「数据随身」先例),持久化形状
// 在此收口;渲染/编辑语义见 canvas/web 的 previz.ts 与 PrevizStage.vue。

/** 场景坐标三元组:米制,地面为 XZ 平面,y 向上。 */
export interface PrevizVec3 {
  x: number
  y: number
  z: number
}

/** 内置代理对象的几何种类(39 号票 MVP 全内置零外部资产):盒/柱/板
 * 基础几何道具 + 站姿人形素体。 */
export type PrevizObjectKind = 'box' | 'cylinder' | 'board' | 'humanoid'

/** 场景中的一个代理对象:position 是落地点(y 为离地抬升,≥0),
 * rotation 为绕 Y 轴角度(度),scale 为等比缩放。 */
export interface PrevizObject {
  id: string
  kind: PrevizObjectKind
  name: string
  position: PrevizVec3
  rotation: number
  scale: number
}

/** 一个机位:position 为相机位置,target 为注视点(朝向由二者连线的
 * lookAt 推导,不单独存旋转),fov 为竖直视场角(度)。 */
export interface PrevizCamera {
  id: string
  name: string
  position: PrevizVec3
  target: PrevizVec3
  fov: number
}

/** 一条素材:生成产物在素材库中的引用。content_url 恒为内容寻址路径
 * (预览与跨画布复用统一走它),url 是原始厂商地址(或历史 data: URI),
 * 仅排障时关心。thumbnail_url 是显示层缩略的相对路径(49 号票,所有 kind
 * 恒下发 —— 服务端 302 端点内部兜底到 content,前端零判空)。canvas_name
 * 来自来源画布,画布已删时为空。last_used_at 是「最近一次被服务端解引用」
 * 的时点(47 号票,初始 = created_at),驱动挑选场景的最近使用排序。
 * ip_id/ip_name 是 IP 归属(50 号票):0 = 全局(直连产物与历史行),
 * ip_name 是展示事实(join ips),ip_id==0 时为空。 */
export interface AssetRecord {
  id: number
  kind: 'image' | 'video' | 'audio'
  canvas_id: number
  canvas_name: string
  task_id: string
  model: string
  prompt: string
  url: string
  content_type: string
  size_bytes: number
  content_url: string
  thumbnail_url: string
  ip_id: number
  ip_name: string
  created_at: string
  last_used_at: string
}

/** 素材列表的过滤与分页:全部缺省 = 不过滤,后端默认一页 50 条。
 * sort = 'last_used' 走最近使用序(47 号票挑选场景),缺省创建序。
 * IP 归属过滤(50 号票):scope='ip' 语义 = 本 IP + 全局两段(须带
 * ip_id);'global' 仅全局;'all' 不过滤;带 ip_id 不带 scope 按 'ip' 处理。 */
export interface ListAssetsParams {
  kind?: 'image' | 'video' | 'audio'
  canvas_id?: number
  scope?: 'ip' | 'global' | 'all'
  ip_id?: number
  sort?: 'last_used'
  limit?: number
  offset?: number
}

// ---- 网关管理:存储设置(挂 /admin/settings/storage,需 JWT 会话,19 号票)----

/** 存储驱动:local = 本地卷(缺省),oss = 阿里云 OSS,cos = 腾讯云 COS
 * (23 号票,两者都是原生 SDK)。 */
export type StorageDriver = 'local' | 'oss' | 'cos'

/** GET 回答的 OSS 连接:密钥永不跨线,只有 has_* 与尾 4 位提示。 */
export interface OSSStorageConfig {
  endpoint: string
  bucket: string
  public_base_url: string
  has_access_key: boolean
  access_key_hint?: string
  has_secret: boolean
  secret_hint?: string
}

/** GET 回答的 COS 连接:字段名沿用腾讯控制台词汇,密钥同款只写不读。 */
export interface COSStorageConfig {
  endpoint: string
  bucket: string
  public_base_url: string
  has_secret_id: boolean
  secret_id_hint?: string
  has_secret_key: boolean
  secret_key_hint?: string
}

/** 存储设置(19/23 号票):驱动、relay_persist 与两家云连接,画布侧按请求
 * 读表即时生效。updated_at 为空 = 行从未保存过(零配置起步)。 */
export interface StorageSettings {
  driver: StorageDriver
  relay_persist: boolean
  oss: OSSStorageConfig
  cos: COSStorageConfig
  updated_at: string
}

/** PUT 的请求体:空密钥 = 保留已存密钥;不带某驱动的块 = 该连接原样;
 * relay_persist 缺省 = 沿用已存开关。 */
export interface StorageSettingsInput {
  driver: StorageDriver
  relay_persist?: boolean
  oss?: {
    endpoint: string
    bucket: string
    public_base_url: string
    access_key: string
    secret_key: string
  }
  cos?: {
    endpoint: string
    bucket: string
    public_base_url: string
    secret_id: string
    secret_key: string
  }
}

/** 素材哈希回填进度快照(48 号票):running = 任务在跑;四项计数是本次
 * 触发以来的累计,任务结束后的值保留到下次触发重置。 */
export interface HashBackfillProgress {
  running: boolean
  scanned_rows: number
  hashed_rows: number
  repointed_rows: number
  deleted_objects: number
}

// ---- 网关管理:桌宠(挂 /admin/pets,94 号票多桌宠;上传端点仍是
// POST /admin/settings/pet/image,92 号票路径不动)----

/** 单只桌宠条目(94 号票):id 服务端生成;绿毛球固定 id "default"
 * (内置默认,不可删除,形象锁定为前端 CSS 缺省形象 —— 其 image 字段
 * 恒空串)。image 字段是对象键(uploads/ 前缀),不是 URL —— 浏览器取用
 * 走画布侧 /pet/object 读端点(键只认全部桌宠登记键并集)。无密钥字段,
 * 原值回显。 */
export interface PetEntry {
  id: string
  name: string
  greeting: string
  chips: string[]
  model: string
  idle_image: string
  interactive_image: string
}

/** POST/PUT 的请求体:POST 以空起底、PUT 未携带的字段沿用已存,显式空串/
 * 空数组 = 清空(照 StorageSettingsInput 的合并语义)。绿毛球(default)
 * 的 PUT 不接受 idle_image/interactive_image。 */
export interface PetEntryInput {
  name?: string
  greeting?: string
  chips?: string[]
  model?: string
  idle_image?: string
  interactive_image?: string
}

/** 整份多桌宠文档(settings KV `pets` 行线形):绿毛球实体存 pets 数组
 * 首位,active_id 是当前桌宠指针。 */
export interface PetsDocument {
  active_id: string
  pets: PetEntry[]
  updated_at: string
}

/** 画布侧桌宠配置(canvas JWT 面 GET /pet/config,热生效):canvas-web
 * 消费 active 桌宠的投影,与 PetEntry 差 id。 */
export type PetConfigInfo = Omit<PetEntry, 'id'>

/** 形象上传响应(网关 admin 面):对象键 + 嗅探出的内容类型与字节数。 */
export interface PetImageUpload {
  key: string
  content_type: string
  size_bytes: number
}

/** 桌宠数量上限(UI 用的镜像常量,S3 评审修复:管理台三处硬编码收编)。
 * 值与后端 internal/settings 的 MaxCustomPets(20)/ MaxPetsTotal(21 =
 * 绿毛球 + 自定义上限)对齐 —— 后端规约是权威,这里只驱动列表计数与文案,
 * 漂移时有后端 400 兜底。 */
export const MAX_CUSTOM_PETS = 20
export const MAX_PETS_TOTAL = MAX_CUSTOM_PETS + 1

// ---- 网关管理:用量审计(挂 /admin/usage,需 JWT 会话,15 号票)----

/** 一条请求级用量行的状态:成功,或离开网关后的失败(上游错误摘要列区分
 * 具体原因,连接失败/非 2xx/取消/换道史都归并 upstream_error)。 */
export type UsageStatus = 'success' | 'upstream_error'

/** 按次/按秒轨的计费事实(尺寸与张数/秒数),来自请求时的价格快照;
 * token 轨的数量在 prompt/completion_tokens 列,此字段为 null。 */
export interface UsageRequestFacts {
  size: string
  n: number
}

/** 一条请求级用量日志:计费单位下的量、耗时、状态、扣费与画布来源标记。
 * source 是调用方自报的审计注记,画布侧形如 canvas=<id> task=<ct_…> node=…,
 * 空 = 直连流量;失败行的 upstream_error 带上游错误/换道摘要。 */
export interface UsageLogRecord {
  id: number
  key_id: number
  channel_id: number
  channel_name: string
  public_model: string
  upstream_model: string
  unit: 'call' | 'character' | 'second' | 'token'
  prompt_tokens: number
  completion_tokens: number
  request: UsageRequestFacts | null
  duration_ms: number
  status: UsageStatus
  charge_usd: number
  upstream_error: string
  source: string
  created_at: string
}

/** 用量日志列表的过滤与分页:全部缺省 = 不过滤,后端默认一页 50 条(上限
 * 500)。from/to 是 RFC3339;from 含端点、to 不含;model 按公开模型精确
 * 匹配。列表与汇总共用这套过滤,数字才可对账。 */
export interface UsageAuditParams {
  from?: string
  to?: string
  key_id?: number
  channel_id?: number
  model?: string
  status?: UsageStatus
  /** canvas = 画布标记(canvas=… 前缀)、direct = 直连流量、asset = 库级
   * 生成产物(ip=… gen=asset,70 号票)。 */
  source?: 'canvas' | 'direct' | 'asset'
}

export interface ListUsageLogsParams extends UsageAuditParams {
  limit?: number
  offset?: number
}

export interface UsageLogPage {
  logs: UsageLogRecord[]
  /** 过滤后的总行数(不是本页行数),供分页器使用。 */
  total: number
}

/** 汇总桶:按 by 维度各带自己的键,数字永远是同一过滤下明细的和。 */
export interface UsageDayBucket {
  day: string
  requests: number
  errors: number
  charge_usd: number
}

export interface UsageModelBucket {
  model: string
  requests: number
  errors: number
  charge_usd: number
}

export interface UsageChannelBucket {
  channel_id: number
  channel_name: string
  requests: number
  errors: number
  charge_usd: number
}

export type UsageBucket = UsageDayBucket | UsageModelBucket | UsageChannelBucket

export interface UsageSummaryParams extends UsageAuditParams {
  by: 'day' | 'model' | 'channel'
}

interface ErrorPayload {
  error?: { code?: string; message?: string }
}

/** Error with the admin APIs' standard {"error":{code,message}} body. */
export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

/** 401 from the backend: not signed in, bad credentials, or expired session. */
export class UnauthorizedError extends ApiError {
  constructor(code: string, message: string) {
    super(401, code, message)
    this.name = 'UnauthorizedError'
  }
}

export interface ApiClientOptions {
  /** Base path all requests go under; the dev server proxies it to a backend. */
  base?: string
  fetch?: typeof fetch
  /** Returns the bearer token to attach to requests, or null when signed out. */
  getToken?: () => string | null
}

interface RequestOptions {
  method?: string
  body?: unknown
  /** Non-2xx statuses to resolve with instead of throwing (e.g. 503 health). */
  allow?: number[]
}

export class ApiClient {
  private readonly base: string
  private readonly fetchImpl: typeof fetch
  private readonly getToken?: () => string | null

  constructor({ base = '/api', fetch: fetchImpl = globalThis.fetch, getToken }: ApiClientOptions = {}) {
    this.base = base.replace(/\/+$/, '')
    // 绑定到全局再调用:浏览器原生 fetch 脱离 window 作为 this 会抛 Illegal invocation。
    this.fetchImpl = fetchImpl.bind(globalThis)
    this.getToken = getToken
  }

  /**
   * Fetches /healthz from the backend. Resolves with the parsed report even
   * when a dependency is down (the backend answers 503 with a full report);
   * rejects only on network errors or unexpected HTTP statuses.
   */
  async health(): Promise<HealthReport> {
    return this.request<HealthReport>('/healthz', { allow: [503] })
  }

  /** Has the first admin been created? Drives the init-vs-login split. */
  authStatus(): Promise<AuthStatus> {
    return this.request<AuthStatus>('/auth/status')
  }

  /** Creates the first admin account and returns its session. */
  initAdmin(username: string, password: string): Promise<SessionInfo> {
    return this.request<SessionInfo>('/auth/init', { method: 'POST', body: { username, password } })
  }

  /** Verifies credentials and returns a fresh session. */
  login(username: string, password: string): Promise<SessionInfo> {
    return this.request<SessionInfo>('/auth/login', { method: 'POST', body: { username, password } })
  }

  /** Asks the backend who the current bearer token belongs to. */
  me(): Promise<AdminIdentity> {
    return this.request<AdminIdentity>('/auth/me')
  }

  // ---- 网关管理:渠道(挂 /admin/channels,需 JWT 会话)----

  async listChannels(): Promise<Channel[]> {
    const body = await this.request<{ channels: Channel[] }>('/admin/channels')
    return body.channels
  }

  createChannel(input: ChannelInput): Promise<Channel> {
    return this.request<Channel>('/admin/channels', { method: 'POST', body: input })
  }

  /** 更新渠道;input.api_key 留空 = 保留已存密钥。 */
  updateChannel(id: number, input: ChannelInput): Promise<Channel> {
    return this.request<Channel>(`/admin/channels/${id}`, { method: 'PUT', body: input })
  }

  async deleteChannel(id: number): Promise<void> {
    await this.request<void>(`/admin/channels/${id}`, { method: 'DELETE' })
  }

  /** 一键连通测试;探测结论(含失败)总是以 200 返回。 */
  testChannel(id: number): Promise<ChannelTestResult> {
    return this.request<ChannelTestResult>(`/admin/channels/${id}/test`, { method: 'POST' })
  }

  // ---- 网关管理:API key(挂 /admin/keys,需 JWT 会话)----

  async listKeys(): Promise<ApiKeyRecord[]> {
    const body = await this.request<{ keys: ApiKeyRecord[] }>('/admin/keys')
    return body.keys
  }

  /** 创建 key;完整值仅在本响应出现一次。 */
  createKey(input: ApiKeyInput): Promise<CreatedApiKey> {
    return this.request<CreatedApiKey>('/admin/keys', { method: 'POST', body: input })
  }

  revokeKey(id: number): Promise<ApiKeyRecord> {
    return this.request<ApiKeyRecord>(`/admin/keys/${id}/revoke`, { method: 'POST' })
  }

  /** 手工充值;返回更新后的 key(新余额即时可见)。 */
  topUpKey(id: number, amountUsd: number): Promise<ApiKeyRecord> {
    return this.request<ApiKeyRecord>(`/admin/keys/${id}/topup`, {
      method: 'POST',
      body: { amount_usd: amountUsd },
    })
  }

  /** 翻转 Agent 面作用域开关(98 号票);已吊销/已过期的 key 照常可改。 */
  updateApiKeyAgent(id: number, enabled: boolean): Promise<ApiKeyRecord> {
    return this.request<ApiKeyRecord>(`/admin/keys/${id}/agent`, {
      method: 'PUT',
      body: { enabled },
    })
  }

  async keyQuotaLog(id: number): Promise<QuotaEntry[]> {
    const body = await this.request<{ entries: QuotaEntry[] }>(`/admin/keys/${id}/quota-log`)
    return body.entries
  }

  // ---- 网关管理:提示词模板(挂 /admin/prompt-templates,需 JWT 会话)----

  async listPromptTemplates(): Promise<PromptTemplate[]> {
    const body = await this.request<{ templates: PromptTemplate[] }>('/admin/prompt-templates')
    return body.templates
  }

  createPromptTemplate(input: PromptTemplateInput): Promise<PromptTemplate> {
    return this.request<PromptTemplate>('/admin/prompt-templates', { method: 'POST', body: input })
  }

  updatePromptTemplate(id: number, input: PromptTemplateInput): Promise<PromptTemplate> {
    return this.request<PromptTemplate>(`/admin/prompt-templates/${id}`, {
      method: 'PUT',
      body: input,
    })
  }

  async deletePromptTemplate(id: number): Promise<void> {
    await this.request<void>(`/admin/prompt-templates/${id}`, { method: 'DELETE' })
  }

  // ---- 画布(挂 /canvases,需 JWT 会话)----

  /** 画布列表,最新在前;params.ip_id 过滤单个 IP 名下(50 号票详情页)。 */
  async listCanvases(params: ListCanvasesParams = {}): Promise<CanvasSummary[]> {
    const qs = params.ip_id !== undefined ? `?ip_id=${params.ip_id}` : ''
    const body = await this.request<{ canvases: CanvasSummary[] }>(`/canvases${qs}`)
    return body.canvases
  }

  /** 新建画布(50 号票):必带 ip_id;type 缺省 general,原样透传。 */
  createCanvas(input: CreateCanvasInput): Promise<CanvasDetail> {
    return this.request<CanvasDetail>('/canvases', { method: 'POST', body: input })
  }

  getCanvas(id: number): Promise<CanvasDetail> {
    return this.request<CanvasDetail>(`/canvases/${id}`)
  }

  /** 画布部分更新(50 号票 PATCH):改名/改类型/移动 IP 任选。 */
  patchCanvas(id: number, input: PatchCanvasInput): Promise<CanvasDetail> {
    return this.request<CanvasDetail>(`/canvases/${id}`, { method: 'PATCH', body: input })
  }

  renameCanvas(id: number, name: string): Promise<CanvasDetail> {
    return this.patchCanvas(id, { name })
  }

  async deleteCanvas(id: number): Promise<void> {
    await this.request<void>(`/canvases/${id}`, { method: 'DELETE' })
  }

  /** 整图自动保存:expectedVersion 不匹配时后端回答 409 version_conflict
   * (乐观锁,两标签页后保存者收到冲突)。 */
  saveCanvasGraph(id: number, graph: CanvasGraph, expectedVersion: number): Promise<SaveGraphResult> {
    return this.request<SaveGraphResult>(`/canvases/${id}/graph`, {
      method: 'PUT',
      body: { graph, version: expectedVersion },
    })
  }

  // ---- IP 企划(挂 /ips,需 JWT 会话,50 号票)----

  /** IP 列表(带画布数,排序 = IP 与名下画布最近更新取大者,新到旧)。 */
  async listIPs(): Promise<IPRecord[]> {
    const body = await this.request<{ ips: IPRecord[] }>('/ips')
    return body.ips
  }

  createIP(input: CreateIPInput): Promise<IPRecord> {
    return this.request<IPRecord>('/ips', { method: 'POST', body: input })
  }

  getIP(id: number): Promise<IPRecord> {
    return this.request<IPRecord>(`/ips/${id}`)
  }

  /** IP 部分更新;cover_asset_id 显式 0 = 清除封面;style 显式空串 = 清除
   * 画面风格(69 号票)。 */
  patchIP(id: number, input: PatchIPInput): Promise<IPRecord> {
    return this.request<IPRecord>(`/ips/${id}`, { method: 'PATCH', body: input })
  }

  /** 删除 IP:名下有画布或有直接素材时后端 409 ip_not_empty(不级联)。 */
  async deleteIP(id: number): Promise<void> {
    await this.request<void>(`/ips/${id}`, { method: 'DELETE' })
  }

  // ---- 角色库(51 号票,需 JWT 会话;目录挂 /ips/:id/characters,
  //      CRUD 挂 /characters 系)----

  /** IP 的角色目录:完整树一次取全(角色 → 变体 → 图),角色按最近更新
   * 新到旧;cover_asset_id 随行(卡片首图投影)。 */
  async listIPCharacters(ipId: number): Promise<CharacterRecord[]> {
    const body = await this.request<{ characters: CharacterRecord[] }>(`/ips/${ipId}/characters`)
    return body.characters
  }

  /** 建角色(自动带「默认」变体);不存在的 IP 回 404。 */
  createCharacter(ipId: number, input: CreateCharacterInput): Promise<CharacterRecord> {
    return this.request<CharacterRecord>(`/ips/${ipId}/characters`, { method: 'POST', body: input })
  }

  getCharacter(characterId: number): Promise<CharacterRecord> {
    return this.request<CharacterRecord>(`/characters/${characterId}`)
  }

  /** 角色部分更新:字段任选,空串 = 清空可选字段。 */
  patchCharacter(characterId: number, input: PatchCharacterInput): Promise<CharacterRecord> {
    return this.request<CharacterRecord>(`/characters/${characterId}`, { method: 'PATCH', body: input })
  }

  /** 删角色:级联删变体与图行,素材行不动(素材库里仍可见)。 */
  async deleteCharacter(characterId: number): Promise<void> {
    await this.request<void>(`/characters/${characterId}`, { method: 'DELETE' })
  }

  /** 新建造型变体(换装入口)。 */
  createCharacterVariant(characterId: number, input: CreateCharacterVariantInput): Promise<CharacterVariantRecord> {
    return this.request<CharacterVariantRecord>(`/characters/${characterId}/variants`, {
      method: 'POST',
      body: input,
    })
  }

  patchCharacterVariant(variantId: number, input: PatchCharacterVariantInput): Promise<CharacterVariantRecord> {
    return this.request<CharacterVariantRecord>(`/character-variants/${variantId}`, {
      method: 'PATCH',
      body: input,
    })
  }

  /** 删变体(其设定图行随级联消失);最后一个变体回 409 variant_last_one。 */
  async deleteCharacterVariant(variantId: number): Promise<void> {
    await this.request<void>(`/character-variants/${variantId}`, { method: 'DELETE' })
  }

  /** 锚一张设定图到变体(asset_id 引用素材行)。 */
  createCharacterImage(characterId: number, input: CreateCharacterImageInput): Promise<CharacterImageRecord> {
    return this.request<CharacterImageRecord>(`/characters/${characterId}/images`, {
      method: 'POST',
      body: input,
    })
  }

  /** 设定图部分更新:label/sort/换变体(变体必须同角色)。 */
  patchCharacterImage(imageId: number, input: PatchCharacterImageInput): Promise<CharacterImageRecord> {
    return this.request<CharacterImageRecord>(`/character-images/${imageId}`, {
      method: 'PATCH',
      body: input,
    })
  }

  /** 删设定图(只删图行,素材行不动)。 */
  async deleteCharacterImage(imageId: number): Promise<void> {
    await this.request<void>(`/character-images/${imageId}`, { method: 'DELETE' })
  }

  // ---- 无画布任务(70 号票;挂 /ips/:id/tasks)----

  /** 提交 IP 设定图任务:prompt 服务端拼装,任务行落库即返回(queued),
   * 服务端 worker 负责后续;gateway 未配置时 503 gateway_unconfigured。 */
  createIPTask(ipId: number, input: CreateIPTaskInput): Promise<CanvasTask> {
    return this.request<{ task: CanvasTask }>(`/ips/${ipId}/tasks`, {
      method: 'POST',
      body: input,
    }).then((body) => body.task)
  }

  /** 该 IP 的无画布任务(最新在前):兜底枚举;对话框轮询走单查。 */
  async listIPTasks(ipId: number): Promise<CanvasTask[]> {
    const body = await this.request<{ tasks: CanvasTask[] }>(`/ips/${ipId}/tasks`)
    return body.tasks
  }

  /** 单查一个 IP 任务(抽屉对话框轮询);跨 IP / 画布任务答 404。 */
  getIPTask(ipId: number, taskId: string): Promise<CanvasTask> {
    return this.request<{ task: CanvasTask }>(`/ips/${ipId}/tasks/${taskId}`).then(
      (body) => body.task,
    )
  }

  // ---- 场景库(65 号票;目录挂 /ips/:id/scenes,CRUD 挂 /scenes 系)----

  /** 该 IP 的场景目录,完整树一次取全(场景 → 图,updated_at 降序)。 */
  async listIPScenes(ipId: number): Promise<SceneRecord[]> {
    const body = await this.request<{ scenes: SceneRecord[] }>(`/ips/${ipId}/scenes`)
    return body.scenes
  }

  createScene(ipId: number, input: CreateSceneInput): Promise<SceneRecord> {
    return this.request<SceneRecord>(`/ips/${ipId}/scenes`, { method: 'POST', body: input })
  }

  getScene(sceneId: number): Promise<SceneRecord> {
    return this.request<SceneRecord>(`/scenes/${sceneId}`)
  }

  patchScene(sceneId: number, input: PatchSceneInput): Promise<SceneRecord> {
    return this.request<SceneRecord>(`/scenes/${sceneId}`, { method: 'PATCH', body: input })
  }

  async deleteScene(sceneId: number): Promise<void> {
    await this.request<void>(`/scenes/${sceneId}`, { method: 'DELETE' })
  }

  /** 锚一张场景设定图(asset_id 引用素材行)。 */
  createSceneImage(sceneId: number, input: CreateSceneImageInput): Promise<SceneImageRecord> {
    return this.request<SceneImageRecord>(`/scenes/${sceneId}/images`, {
      method: 'POST',
      body: input,
    })
  }

  /** 场景设定图部分更新:label/sort。 */
  patchSceneImage(imageId: number, input: PatchSceneImageInput): Promise<SceneImageRecord> {
    return this.request<SceneImageRecord>(`/scene-images/${imageId}`, {
      method: 'PATCH',
      body: input,
    })
  }

  /** 删场景设定图(只删图行,素材行不动)。 */
  async deleteSceneImage(imageId: number): Promise<void> {
    await this.request<void>(`/scene-images/${imageId}`, { method: 'DELETE' })
  }

  // ---- 道具库(65 号票;目录挂 /ips/:id/props,CRUD 挂 /props 系)----

  /** 该 IP 的道具目录,完整树一次取全(道具 → 图,updated_at 降序)。 */
  async listIPProps(ipId: number): Promise<PropRecord[]> {
    const body = await this.request<{ props: PropRecord[] }>(`/ips/${ipId}/props`)
    return body.props
  }

  createProp(ipId: number, input: CreatePropInput): Promise<PropRecord> {
    return this.request<PropRecord>(`/ips/${ipId}/props`, { method: 'POST', body: input })
  }

  getProp(propId: number): Promise<PropRecord> {
    return this.request<PropRecord>(`/props/${propId}`)
  }

  patchProp(propId: number, input: PatchPropInput): Promise<PropRecord> {
    return this.request<PropRecord>(`/props/${propId}`, { method: 'PATCH', body: input })
  }

  async deleteProp(propId: number): Promise<void> {
    await this.request<void>(`/props/${propId}`, { method: 'DELETE' })
  }

  /** 锚一张道具设定图(asset_id 引用素材行)。 */
  createPropImage(propId: number, input: CreatePropImageInput): Promise<PropImageRecord> {
    return this.request<PropImageRecord>(`/props/${propId}/images`, {
      method: 'POST',
      body: input,
    })
  }

  /** 道具设定图部分更新:label/sort。 */
  patchPropImage(imageId: number, input: PatchPropImageInput): Promise<PropImageRecord> {
    return this.request<PropImageRecord>(`/prop-images/${imageId}`, {
      method: 'PATCH',
      body: input,
    })
  }

  /** 删道具设定图(只删图行,素材行不动)。 */
  async deletePropImage(imageId: number): Promise<void> {
    await this.request<void>(`/prop-images/${imageId}`, { method: 'DELETE' })
  }

  // ---- 音色台账(57 号票,需 JWT 会话;全局作用域,与 IP 无关)----

  /** 音色台账全量(最近更新在前):定制完成的音色行,status 为上游
   * 生命周期(OK 可用);sample/preview_asset_id 是素材行引用(0 = 无)。 */
  async listVoices(): Promise<VoiceRecord[]> {
    const body = await this.request<{ voices: VoiceRecord[] }>('/voices')
    return body.voices
  }

  /** 音色改名(仅本地台账,上游无改名 API)。 */
  patchVoice(voiceId: number, input: PatchVoiceInput): Promise<VoiceRecord> {
    return this.request<VoiceRecord>(`/voices/${voiceId}`, { method: 'PATCH', body: input })
  }

  /** 删除音色:先经网关 delete_voice 成功再删台账行;被角色绑定时后端
   * 409 voice_in_use;网关侧失败原样透传状态与摘要(upstream_error)。 */
  async deleteVoice(voiceId: number): Promise<void> {
    await this.request<void>(`/voices/${voiceId}`, { method: 'DELETE' })
  }

  // ---- 画布生成任务(挂 /canvases/:id/tasks,需 JWT 会话)----

  /** 提交生成任务(文生图 / 图生视频):任务行落库即返回(queued),
   * 服务端 worker 负责后续。 */
  createCanvasTask(canvasId: number, input: CreateCanvasTaskInput): Promise<CanvasTask> {
    return this.request<{ task: CanvasTask }>(`/canvases/${canvasId}/tasks`, {
      method: 'POST',
      body: input,
    }).then((body) => body.task)
  }

  /** 画布的近期任务(最新在前):编辑器加载时对账 + 轮询时同步。 */
  async listCanvasTasks(canvasId: number): Promise<CanvasTask[]> {
    const body = await this.request<{ tasks: CanvasTask[] }>(`/canvases/${canvasId}/tasks`)
    return body.tasks
  }

  /** 失败任务原地重试:同一任务回队,节点绑定不变。 */
  retryCanvasTask(canvasId: number, taskId: string): Promise<CanvasTask> {
    return this.request<{ task: CanvasTask }>(`/canvases/${canvasId}/tasks/${taskId}/retry`, {
      method: 'POST',
    }).then((body) => body.task)
  }

  /** 撤回进行中的任务(12 号票,图生视频):服务端同步取消网关任务并
   * 退回预扣;已终态的任务原样回放。 */
  cancelCanvasTask(canvasId: number, taskId: string): Promise<CanvasTask> {
    return this.request<{ task: CanvasTask }>(`/canvases/${canvasId}/tasks/${taskId}/cancel`, {
      method: 'POST',
    }).then((body) => body.task)
  }

  /** 模型价格摘要(38 号票):目录随行携带,人类人民币单位,仅作展示
   * 与发送前预估,不带任何计费语义(计费永远读服务端价格行)。
   * 88 号票:目录按模型能力过滤 —— 不传 capability = images 档(普通
   * 图片下拉),`{ capability: 'panorama' }` = 全景档(只含声明 panorama
   * 能力的模型,全景节点下拉专用);prices 摘要两档都不按能力收窄。 */
  async listImageModels(opts?: { capability?: 'panorama' }): Promise<ModelCatalog> {
    const query = opts?.capability ? `?capability=${encodeURIComponent(opts.capability)}` : ''
    const body = await this.request<{ models: string[]; prices?: Record<string, ModelPriceSummary> }>(
      `/image-models${query}`,
    )
    return { models: body.models, prices: body.prices ?? {} }
  }

  /** 可用于图生视频的公开模型(按秒计价的 second 轨模型 + 带折算表的视频
   * token 轨模型,名字排序;价格摘要同上,38 号票)。 */
  async listVideoModels(): Promise<ModelCatalog> {
    const body = await this.request<{ models: string[]; prices?: Record<string, ModelPriceSummary> }>(
      '/video-models',
    )
    return { models: body.models, prices: body.prices ?? {} }
  }

  /** 可用于音色定制/台词合成的公开模型(57 号票):audio 能力渠道可服务
   * 且按字符轨配价,名字排序;价格摘要随行(character 轨的
   * cny_per_10k_chars),供创建表单选型与发送前预估。 */
  async listAudioModels(): Promise<ModelCatalog> {
    const body = await this.request<{ models: string[]; prices?: Record<string, ModelPriceSummary> }>(
      '/audio-models',
    )
    return { models: body.models, prices: body.prices ?? {} }
  }

  /** 可用于配乐生成的公开模型(60 号票):music 能力渠道可服务且按次轨
   * 配价,名字排序;价格摘要随行(call 轨的 cny_per_call,一任务一首),
   * 供配乐表单选型与发送前预估。 */
  async listMusicModels(): Promise<ModelCatalog> {
    const body = await this.request<{ models: string[]; prices?: Record<string, ModelPriceSummary> }>(
      '/music-models',
    )
    return { models: body.models, prices: body.prices ?? {} }
  }

  /** 可用于音效生成的公开模型(61 号票):sfx 能力渠道可服务且按秒轨配价,
   * 名字排序;价格摘要随行(second 轨的 cny_per_call,语义 = 元/秒),
   * 供音效表单选型与发送前预估(单价 × 秒)。 */
  async listSfxModels(): Promise<ModelCatalog> {
    const body = await this.request<{ models: string[]; prices?: Record<string, ModelPriceSummary> }>(
      '/sfx-models',
    )
    return { models: body.models, prices: body.prices ?? {} }
  }

  /** 可用于 Agent 会话的技能目录(仅启用,画布侧每次即时读库)。 */
  async listPromptTemplateCatalog(): Promise<PromptTemplateOption[]> {
    const body = await this.request<{ templates: PromptTemplateOption[] }>('/prompt-templates')
    return body.templates
  }

  /** 可用于提示词生成的聊天模型(token 轨计价的公开模型,名字排序;
   * 价格摘要随行,38 号票)。 */
  async listPromptModels(): Promise<ModelCatalog> {
    const body = await this.request<{ models: string[]; prices?: Record<string, ModelPriceSummary> }>(
      '/prompt-models',
    )
    return { models: body.models, prices: body.prices ?? {} }
  }

  /** 生成提示词(Agent 会话,29 号票):canvas/server 把技能渲染文本作
   * 首条指令、拼历史与本轮输入经网关聊天接口生成,同步返回文本。 */
  generatePrompt(canvasId: number, input: GeneratePromptInput): Promise<GeneratePromptResult> {
    return this.request<GeneratePromptResult>(`/canvases/${canvasId}/generate-prompt`, {
      method: 'POST',
      body: input,
    })
  }

  /** 生成提示词的流式变体(31 号票):POST /canvases/:id/generate-prompt/stream,
   * SSE 响应逐帧把增量交给 onDelta,`data: [DONE]` 收尾时返回 { text: 累计
   * 全文, character_section: 本轮注入的设定段(52 号票历史固化,流首帧
   * 才带)};`data: {"error":{code,message}}` 中途失败抛 ApiError。校验类
   * 失败仍是普通 JSON 错误响应(非 2xx → ApiError),流断在半途(无 DONE)
   * 同样抛错。 */
  async generatePromptStream(
    canvasId: number,
    input: GeneratePromptInput,
    onDelta: (delta: string) => void,
  ): Promise<GeneratePromptResult> {
    const headers = new Headers({ 'Content-Type': 'application/json' })
    const token = this.getToken?.()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }
    const res = await this.fetchImpl(`${this.base}/canvases/${canvasId}/generate-prompt/stream`, {
      method: 'POST',
      headers,
      body: JSON.stringify(input),
    })
    if (res.status < 200 || res.status > 299) {
      // 校验失败发生在流打开之前:与 request() 同款错误形状。
      const payload: unknown = await res.json().catch(() => null)
      const { code, message } = errorInfo(payload, res.status)
      if (res.status === 401) {
        throw new UnauthorizedError(code, message)
      }
      throw new ApiError(res.status, code, message)
    }
    if (!res.body) {
      throw new ApiError(res.status, 'error', '响应没有内容流')
    }

    const reader = res.body.getReader()
    const decoder = new TextDecoder()
    let buffer = ''
    let text = ''
    let characterSection: string | undefined
    let finished = false
    for (;;) {
      const { done, value } = await reader.read()
      if (done) {
        break
      }
      buffer += decoder.decode(value, { stream: true })
      let boundary = buffer.indexOf('\n\n')
      while (boundary >= 0) {
        const event = buffer.slice(0, boundary)
        buffer = buffer.slice(boundary + 2)
        boundary = buffer.indexOf('\n\n')

        const dataLine = event.split('\n').find((line) => line.startsWith('data:'))
        if (dataLine === undefined) {
          continue
        }
        const payload = dataLine.slice(5).replace(/^ /, '')
        if (payload === '[DONE]') {
          finished = true
          break
        }
        try {
          const parsed = JSON.parse(payload) as {
            delta?: string
            error?: { code?: string; message?: string }
            character_section?: string
          }
          if (parsed.error) {
            throw new ApiError(502, parsed.error.code ?? 'upstream_error', parsed.error.message ?? '生成失败')
          }
          if (typeof parsed.character_section === 'string') {
            characterSection = parsed.character_section
          }
          if (parsed.delta) {
            text += parsed.delta
            onDelta(parsed.delta)
          }
        } catch (e) {
          if (e instanceof ApiError) {
            throw e
          }
          // 不可解析的帧:后端只发合法 JSON,出现即跳过不打断。
        }
      }
      if (finished) {
        return characterSection === undefined ? { text } : { text, character_section: characterSection }
      }
    }
    // 流断在半途(无 DONE):已交增量不作成功,由调用方决定去留。
    throw new ApiError(502, 'upstream_error', '生成流中断,未收到完成标记')
  }

  /** Agent 五形状 SSE 读循环共享件(91/92 号票评审修复:agentStream 与
   * assistantStream 此前 ~110 行逐字复制,收敛为此私有方法;两公开 API
   * 签名与行为不变)。差异参数化:端点路径、是否解析流首固化段帧(52 号
   * 票形状,仅 Agent 流发送)、error 帧与流中断的文案。 */
  private async agentEventStream(
    path: string,
    body: unknown,
    handlers: AgentStreamHandlers,
    opts: { sectionFrames: boolean; errorFallback: string; interruptMessage: string },
  ): Promise<AgentStreamResult> {
    const headers = new Headers({ 'Content-Type': 'application/json' })
    const token = this.getToken?.()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }
    const res = await this.fetchImpl(`${this.base}${path}`, {
      method: 'POST',
      headers,
      body: JSON.stringify(body),
    })
    if (res.status < 200 || res.status > 299) {
      // 校验失败发生在流打开之前:与 request() 同款错误形状。
      const payload: unknown = await res.json().catch(() => null)
      const { code, message } = errorInfo(payload, res.status)
      if (res.status === 401) {
        throw new UnauthorizedError(code, message)
      }
      throw new ApiError(res.status, code, message)
    }
    if (!res.body) {
      throw new ApiError(res.status, 'error', '响应没有内容流')
    }

    const reader = res.body.getReader()
    const decoder = new TextDecoder()
    let buffer = ''
    let text: string | undefined
    let summary: string | undefined
    let characterSection: string | undefined
    let finished = false
    for (;;) {
      const { done, value } = await reader.read()
      if (done) {
        break
      }
      buffer += decoder.decode(value, { stream: true })
      let boundary = buffer.indexOf('\n\n')
      while (boundary >= 0) {
        const event = buffer.slice(0, boundary)
        buffer = buffer.slice(boundary + 2)
        boundary = buffer.indexOf('\n\n')

        const dataLine = event.split('\n').find((line) => line.startsWith('data:'))
        if (dataLine === undefined) {
          continue
        }
        const payload = dataLine.slice(5).replace(/^ /, '')
        if (payload === '[DONE]') {
          finished = true
          break
        }
        // 流首固化段帧(52 号票):与五形状并存的服务端帧,先于增量;
        // 仅 Agent 流解析(助手流不发该形状)。
        if (opts.sectionFrames) {
          const section = parseCharacterSection(payload)
          if (section !== undefined) {
            characterSection = section
            continue
          }
        }
        const parsed = parseAgentEvent(payload)
        if (parsed === null) {
          // 不可解析的帧:后端只发合法 JSON,出现即跳过不打断。
          continue
        }
        switch (parsed.type) {
          case 'delta':
            handlers.onDelta?.(parsed.text)
            break
          case 'tool_call':
            handlers.onToolCall?.(parsed)
            break
          case 'tool_result':
            handlers.onToolResult?.(parsed)
            break
          case 'done':
            text = parsed.text
            summary = parsed.summary
            break
          case 'error':
            throw new ApiError(
              502,
              parsed.error.code ?? 'upstream_error',
              parsed.error.message ?? opts.errorFallback,
            )
        }
      }
      if (finished) {
        break
      }
    }
    if (text === undefined) {
      // 流断在半途(无 done 事件):已交增量不作成功,由调用方决定去留。
      throw new ApiError(502, 'upstream_error', opts.interruptMessage)
    }
    const result: AgentStreamResult = { text }
    if (summary !== undefined) {
      result.summary = summary
    }
    if (characterSection !== undefined) {
      result.character_section = characterSection
    }
    return result
  }

  /** Agent 工具循环的流式消费(63 号票):POST /canvases/:id/agent/stream,
   * 请求体与 generatePromptStream 相同。事件协议五形状(ADR 0006):delta
   * 逐帧交 onDelta,tool_call/tool_result 交对应回调,done 收尾时返回
   * { text: 最终回答全文, summary?: 工具摘要行, character_section? };error
   * 帧抛 ApiError(502)。流前校验失败仍是普通 JSON 错误(非 2xx →
   * ApiError);流断在半途(无 done)同样抛错,已回调的增量由调用方决定
   * 去留。 */
  async agentStream(
    canvasId: number,
    input: GeneratePromptInput,
    handlers: AgentStreamHandlers = {},
  ): Promise<AgentStreamResult> {
    return this.agentEventStream(`/canvases/${canvasId}/agent/stream`, input, handlers, {
      sectionFrames: true,
      errorFallback: 'Agent 会话失败',
      interruptMessage: 'Agent 流中断,未收到完成标记',
    })
  }

  /** 建助手会话(91 号票):POST /canvases/:id/assistant/sessions。 */
  createAssistantSession(canvasId: number, input: CreateAssistantSessionInput = {}): Promise<{ session: AssistantSession }> {
    return this.request(`/canvases/${canvasId}/assistant/sessions`, {
      method: 'POST',
      body: input,
    })
  }

  /** 助手会话目录(新在前):GET /canvases/:id/assistant/sessions。 */
  listAssistantSessions(canvasId: number): Promise<{ sessions: AssistantSession[] }> {
    return this.request(`/canvases/${canvasId}/assistant/sessions`)
  }

  /** 助手会话详情(含 messages 全文)。 */
  getAssistantSession(canvasId: number, sessionId: number): Promise<{ session: AssistantSession }> {
    return this.request(`/canvases/${canvasId}/assistant/sessions/${sessionId}`)
  }

  /** 改助手会话(面板切授权档 = 改 mode;标题服务端自动生成,一般不手改)。 */
  updateAssistantSession(canvasId: number, sessionId: number, input: UpdateAssistantSessionInput): Promise<{ session: AssistantSession }> {
    return this.request(`/canvases/${canvasId}/assistant/sessions/${sessionId}`, {
      method: 'PATCH',
      body: input,
    })
  }

  /** 删助手会话。 */
  deleteAssistantSession(canvasId: number, sessionId: number): Promise<void> {
    return this.request(`/canvases/${canvasId}/assistant/sessions/${sessionId}`, {
      method: 'DELETE',
    })
  }

  /** 前端回执(91 号票协议扩展):POST .../assistant/sessions/:sid/receipts。
   * 草案工具应用/失败/拒绝后调用;无在途调用答 409 no_pending_call。 */
  sendAssistantReceipt(canvasId: number, sessionId: number, input: AssistantReceiptInput): Promise<void> {
    return this.request(`/canvases/${canvasId}/assistant/sessions/${sessionId}/receipts`, {
      method: 'POST',
      body: input,
    })
  }

  /** 画布助手会话流(91 号票):POST /canvases/:id/assistant/stream。事件
   * 契约与 agentStream 五形状一致;差异 = 草案工具的 tool_call 之后流会
   * 静默等待前端应用与回执(经 sendAssistantReceipt 投递),回执到即
   * tool_result 续跑;回执超时(约 5 分钟)服务端发 error 帧
   * (receipt_timeout)收尾。done 后调用方无需自行持久 —— 服务端按纪律
   * 落会话历史,前端只需把流内容并入本地渲染。读循环走 agentEventStream
   * 共享件(不发固化段帧,故不解析)。 */
  async assistantStream(
    canvasId: number,
    input: AssistantStreamInput,
    handlers: AgentStreamHandlers = {},
  ): Promise<AgentStreamResult> {
    return this.agentEventStream(`/canvases/${canvasId}/assistant/stream`, input, handlers, {
      sectionFrames: false,
      errorFallback: '画布助手会话失败',
      interruptMessage: '助手流中断,未收到完成标记',
    })
  }

  /** 视频反推提示词(13 号票):canvas/server 经网关多模态聊天接口分析
   * 视频,同步返回提示词文本;用量按 token 计费入网关用量日志。 */
  reversePrompt(canvasId: number, input: ReversePromptInput): Promise<ReversePromptResult> {
    return this.request<ReversePromptResult>(`/canvases/${canvasId}/reverse-prompt`, {
      method: 'POST',
      body: input,
    })
  }

  /** 画布分析(17 号票):canvas/server 经网关多模态聊天接口理解视频/
   * 图片,同步返回结构化分镜 markdown;文本由编辑器写入分析节点。 */
  analyzeMedia(canvasId: number, input: AnalyzeInput): Promise<AnalyzeResult> {
    return this.request<AnalyzeResult>(`/canvases/${canvasId}/analyze`, {
      method: 'POST',
      body: input,
    })
  }

  /** 一键翻译歌词(78 号票):canvas/server 经网关聊天接口把歌词翻成中文
   * (逐行对齐、音节贴近保可唱、保留结构标记),同步返回译文;token 轨
   * 计费,来源标记 gen=lyrics-translate;译文由编辑器回填歌词框。 */
  translateLyrics(canvasId: number, input: TranslateLyricsInput): Promise<TranslateLyricsResult> {
    return this.request<TranslateLyricsResult>(`/canvases/${canvasId}/translate-lyrics`, {
      method: 'POST',
      body: input,
    })
  }

  // ---- 素材库(挂 /assets,canvas/server;列表/删除需 JWT 会话,14 号票)----

  /** 素材库列表,最新在前:画布素材面板与管理端素材页共用;sort =
   * 'last_used' 走最近使用序(47 号票挑选场景);scope/ip_id 是 IP 归属
   * 过滤(50 号票,scope='ip' = 本 IP + 全局)。 */
  async listAssets(params: ListAssetsParams = {}): Promise<AssetRecord[]> {
    const query = new URLSearchParams()
    if (params.kind) {
      query.set('kind', params.kind)
    }
    if (params.canvas_id !== undefined) {
      query.set('canvas_id', String(params.canvas_id))
    }
    if (params.scope) {
      query.set('scope', params.scope)
    }
    if (params.ip_id !== undefined) {
      query.set('ip_id', String(params.ip_id))
    }
    if (params.sort) {
      query.set('sort', params.sort)
    }
    if (params.limit !== undefined) {
      query.set('limit', String(params.limit))
    }
    if (params.offset !== undefined) {
      query.set('offset', String(params.offset))
    }
    const qs = query.toString()
    const body = await this.request<{ assets: AssetRecord[] }>(`/assets${qs ? `?${qs}` : ''}`)
    return body.assets
  }

  /** 删除素材(对象文件与行一起消失);引用它的节点显示占位而非报错。 */
  async deleteAsset(id: number): Promise<void> {
    await this.request<void>(`/assets/${id}`, { method: 'DELETE' })
  }

  /** 上传素材(18 号票;24 号票追加音频;50 号票加可选 ipId):multipart
   * 把本机图片/视频/音频送进素材库,响应即新素材行 —— content_url 可直接
   * 落媒体节点或进对话框参考条(与素材面板插入同语义)。kind 声明意图,
   * 服务端按魔数嗅探裁决真实类型;ipId 缺省 = 全局(画布内上传固定传画布
   * 的 IP,IP 详情页上传传该 IP)。 */
  uploadAsset(file: File, kind: 'image' | 'video' | 'audio', ipId?: number): Promise<AssetRecord> {
    const form = new FormData()
    form.set('kind', kind)
    form.set('file', file)
    if (ipId !== undefined) {
      form.set('ip_id', String(ipId))
    }
    return this.request<{ asset: AssetRecord }>('/assets/upload', {
      method: 'POST',
      body: form,
    }).then((body) => body.asset)
  }

  // ---- 网关管理:用量审计(挂 /admin/usage,需 JWT 会话,15 号票)----

  /** 请求级用量日志,最新在前;过滤后的 total 随页返回,驱动分页。 */
  async listUsageLogs(params: ListUsageLogsParams = {}): Promise<UsageLogPage> {
    const qs = usageAuditQuery(params)
    const body = await this.request<UsageLogPage>(`/admin/usage/logs${qs ? `?${qs}` : ''}`)
    return body
  }

  /** 按天/模型/渠道汇总;与列表同一套过滤,数字与明细对账一致。 */
  async usageSummary(params: UsageSummaryParams): Promise<UsageBucket[]> {
    const by = `by=${encodeURIComponent(params.by)}`
    const rest = usageAuditQuery(params)
    const body = await this.request<{ buckets: UsageBucket[] }>(
      `/admin/usage/summary?${rest ? `${by}&${rest}` : by}`,
    )
    return body.buckets
  }

  // ---- 网关管理:存储设置(挂 /admin/settings/storage,需 JWT 会话)----

  /** 存储设置;缺行时后端回答 local 缺省(密钥仅 has_* + 尾 4 位提示)。 */
  async getStorageSettings(): Promise<StorageSettings> {
    const body = await this.request<{ storage: StorageSettings }>('/admin/settings/storage')
    return body.storage
  }

  /** 更新存储设置;空 access_key/secret_key 保留已存密钥,即时生效。 */
  async updateStorageSettings(input: StorageSettingsInput): Promise<StorageSettings> {
    const body = await this.request<{ storage: StorageSettings }>('/admin/settings/storage', {
      method: 'PUT',
      body: input,
    })
    return body.storage
  }

  // ---- 网关管理:桌宠(挂 /admin/pets,需 JWT 会话,94 号票多桌宠)----

  /** 整份多桌宠文档;缺行时后端惰性迁移旧配置或落缺省文档(绿毛球单实体)。 */
  async getPets(): Promise<PetsDocument> {
    const body = await this.request<{ doc: PetsDocument }>('/admin/pets')
    return body.doc
  }

  /** 新建自定义桌宠(服务端生成 uuid id,绿毛球恒居列表首位);上限
   * 绿毛球 + 20 只自定义。 */
  async createPet(input: PetEntryInput): Promise<PetEntry> {
    const body = await this.request<{ pet: PetEntry }>('/admin/pets', {
      method: 'POST',
      body: input,
    })
    return body.pet
  }

  /** 更新单只桌宠(合并语义:未携带字段沿用已存,显式空串/空数组清空);
   * id=default 只收文案字段(形象锁定),保存即时生效,无需重启。 */
  async updatePet(id: string, input: PetEntryInput): Promise<PetEntry> {
    const body = await this.request<{ pet: PetEntry }>(`/admin/pets/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: input,
    })
    return body.pet
  }

  /** 删除自定义桌宠(默认桌宠不可删,后端 409):服务端物理回收其登记的
   * 形象对象;删的是当前桌宠时 active 回落绿毛球。 */
  async deletePet(id: string): Promise<void> {
    await this.request<void>(`/admin/pets/${encodeURIComponent(id)}`, { method: 'DELETE' })
  }

  /** 切换当前桌宠(body {id});切桌宠 = 换皮 + 换人设,画布侧即时生效。 */
  async setPetActive(id: string): Promise<PetsDocument> {
    const body = await this.request<{ doc: PetsDocument }>('/admin/pets/active', {
      method: 'PUT',
      body: { id },
    })
    return body.doc
  }

  /** 上传桌宠形象(网关 admin 面,multipart 字段 file):GIF/WebP/PNG(APNG)
   * 由服务端魔数嗅探裁决,落 uploads/ 前缀返回对象键 —— 桌宠形象是系统
   * 资产,不进创作素材库(别与创作面 uploadAsset 混用,那个落 assets 行)。 */
  uploadPetImage(file: File): Promise<PetImageUpload> {
    const form = new FormData()
    form.set('file', file)
    return this.request<{ image: PetImageUpload }>('/admin/settings/pet/image', {
      method: 'POST',
      body: form,
    }).then((body) => body.image)
  }

  /** 画布侧桌宠配置(canvas JWT 面 GET /pet/config,按请求读表热生效):
   * active 桌宠的投影,canvas-web 消费问候语/chips/缺省模型/形象键。 */
  async getPetConfig(): Promise<PetConfigInfo> {
    const body = await this.request<{ pet: PetConfigInfo }>('/pet/config')
    return body.pet
  }

  // ---- 网关管理:素材哈希回填(挂 /admin/assets/hash-backfill,需 JWT 会话,48 号票)----

  /** 触发哈希回填与去重(幂等:任务在跑时 no-op 回当前进度)。 */
  startHashBackfill(): Promise<HashBackfillProgress> {
    return this.request<HashBackfillProgress>('/admin/assets/hash-backfill', { method: 'POST' })
  }

  /** 读取哈希回填进度快照(轮询用)。 */
  getHashBackfillProgress(): Promise<HashBackfillProgress> {
    return this.request<HashBackfillProgress>('/admin/assets/hash-backfill')
  }

  private async request<T>(path: string, { method = 'GET', body, allow = [] }: RequestOptions = {}): Promise<T> {
    // multipart 表单(上传素材)交给 fetch 自带的多部分编码:手工设
    // Content-Type 反而会丢掉浏览器生成的 boundary。
    const isForm = typeof FormData !== 'undefined' && body instanceof FormData
    const headers = new Headers()
    if (body !== undefined && !isForm) {
      headers.set('Content-Type', 'application/json')
    }
    const token = this.getToken?.()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }

    // multipart 表单原样交给 fetch,JSON 体序列化后出发。
    const outgoingBody = body === undefined ? undefined : isForm ? (body as FormData) : JSON.stringify(body)
    const res = await this.fetchImpl(`${this.base}${path}`, {
      method,
      headers,
      body: outgoingBody,
    })
    if (res.status === 204) {
      // 删除等操作无响应体;json() 会对空体抛错,直接返回。
      return undefined as T
    }
    // 与 Response.ok 等价;自建 fetch 替身只需提供 status 与 json。
    const successful = res.status >= 200 && res.status < 300
    if (successful || allow.includes(res.status)) {
      return (await res.json()) as T
    }
    // 错误响应体允许缺失或不可解析(如代理返回的 HTML/空体),退化为通用错误。
    const payload: unknown = await res.json().catch(() => null)
    const { code, message } = errorInfo(payload, res.status)
    if (res.status === 401) {
      throw new UnauthorizedError(code, message)
    }
    throw new ApiError(res.status, code, message)
  }
}

/** 用量审计的公共查询串:列表与汇总共用同一套过滤,保证两处数字对得上。 */
function usageAuditQuery(params: ListUsageLogsParams): string {
  const query = new URLSearchParams()
  if (params.from) {
    query.set('from', params.from)
  }
  if (params.to) {
    query.set('to', params.to)
  }
  if (params.key_id !== undefined) {
    query.set('key_id', String(params.key_id))
  }
  if (params.channel_id !== undefined) {
    query.set('channel_id', String(params.channel_id))
  }
  if (params.model) {
    query.set('model', params.model)
  }
  if (params.status) {
    query.set('status', params.status)
  }
  if (params.source) {
    query.set('source', params.source)
  }
  if (params.limit !== undefined) {
    query.set('limit', String(params.limit))
  }
  if (params.offset !== undefined) {
    query.set('offset', String(params.offset))
  }
  return query.toString()
}

function errorInfo(payload: unknown, status: number): { code: string; message: string } {
  const err = (payload as ErrorPayload | null)?.error
  return {
    code: err?.code ?? 'error',
    message: err?.message ?? `请求失败 (HTTP ${status})`,
  }
}
