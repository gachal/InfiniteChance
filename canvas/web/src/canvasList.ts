/**
 * 列表视图(97 号票)的派生纯函数:把画布节点数组投影成只读卡片条目 ——
 * 倒序(新到旧)、剔除分组、类型筛选与「其他」归并、文字回落链、状态角标、
 * 缩略来源。组件(CanvasListView)只做渲染与事件,这里集中可单测的判定。
 *
 * 口径(见 CONTEXT.md「列表视图」与 issues/97-canvas-list-view.md):
 * - 节点没有独立创建时间,「新到旧」= 图内数组倒序(撤销与重放后以当时
 *   数组序为准,不承诺严格时间序);
 * - 分组框是组织装饰、不是内容节点,不列;
 * - 任务态不在节点 data 上,由调用方注入「节点 id → 任务状态」查法。
 */
import type { CanvasTaskStatus } from '@infinitechance/api'

import { NODE_TYPE_LABEL } from './graph'
import type { CanvasNodeData, CanvasNodeType } from './graph'

/** 列表派生的最小输入形状:只读 id / type / data 三个语义字段,position 等
 * 运行时装饰不读。type 取归一后的类型(视图读图时已过 normalizeNodeType);
 * vue-flow 节点的 type 在类型层是 string,接线处需要一次断言 —— 与视图里
 * 通行的 `node.data as XxxNodeData` 同款信任级别。 */
export interface CanvasListNode {
  id: string
  type: CanvasNodeType
  data: CanvasNodeData
}

/** 一张卡片的全部显示数据(渲染层不再回头读节点 data)。 */
export interface CanvasListCard {
  id: string
  type: CanvasNodeType
  /** 类型标签(NODE_TYPE_LABEL)。 */
  typeLabel: string
  /** 标题或提示词首行;都没有 = 空串(渲染层留白)。 */
  text: string
  /** 状态角标;无任务或已是终态(成功 / 取消)= null。 */
  badge: CanvasListBadge | null
  /** 缩略来源;null = 类型占位。 */
  thumb: CanvasListThumb
}

/** 类型胶囊的筛选值:「其他」= 除图片 / 视频 / 音频外的全部类型。 */
export type CanvasListFilter = 'all' | 'image' | 'video' | 'audio' | 'other'

/** 顶部一行类型胶囊:顺序即渲染序(组件直接喂给 CanvasSegmented)。 */
export const CANVAS_LIST_FILTERS: readonly { value: CanvasListFilter; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'image', label: '图片' },
  { value: 'video', label: '视频' },
  { value: 'audio', label: '音频' },
  { value: 'other', label: '其他' },
]

/** 内容节点 = 除分组框外的一切(分组是组织装饰,不列)—— 剔除与空画布
 * 判定共用这一条规则。 */
function isContentNode(node: CanvasListNode): boolean {
  return node.type !== 'group'
}

/** 节点的筛选归属:图片 / 视频 / 音频各自成类,其余(含全景)一律归「其他」。 */
function categoryOf(type: CanvasNodeType): Exclude<CanvasListFilter, 'all'> {
  return type === 'image' || type === 'video' || type === 'audio' ? type : 'other'
}

/** 文字回落链(按类型的候选字段,顺序即回落顺序;空数组 = 该类型恒留空)。
 * analysis 的 text 是分析结果、不是提示词,不进链;character 的名字不在
 * data 里(不去角色目录查);panorama / previz 没有提示词字段。audio 的
 * text 是用户敲的台词(tts 来源没有 prompt),与 Agent 的 text 同类:没有
 * prompt 时回落到它的首行。 */
const TEXT_FIELDS: Record<CanvasNodeType, readonly string[]> = {
  agent: ['text'],
  image: ['prompt'],
  video: ['prompt'],
  analysis: [],
  previz: [],
  character: [],
  storyboard: ['title'],
  name: ['title'],
  level: ['name'],
  voice: ['name', 'voice_prompt'],
  audio: ['prompt', 'text'],
  script: ['title'],
  group: [],
  panorama: [],
}

/** 换行:CRLF / CR / LF 与两个 Unicode 行分隔符 ——「首行」一律到它为止。 */
const LINE_BREAK = /\r\n|\r|\n|\u2028|\u2029/

/** 读 data 上一个字段:data 是 13 个接口的无判别联合,按 node.type 收窄
 * 只能靠断言;这里统一走一次宽松读取(data 缺席也不抛)。 */
function fieldOf(data: unknown, field: string): unknown {
  return (data as Record<string, unknown> | undefined | null)?.[field]
}

/** 字符串字段的原值;不是字符串 = 空串(与「没有」同义)。 */
function stringOf(data: unknown, field: string): string {
  const value = fieldOf(data, field)
  return typeof value === 'string' ? value : ''
}

/** 一个字符串字段的首行(到第一个换行为止并 trim);不是字符串、空串或
 * 全空白都算「没有」,回落链继续往下走。 */
function lineOf(data: unknown, field: string): string {
  return stringOf(data, field).split(LINE_BREAK)[0].trim()
}

/** 卡片文字:回落链上第一个非空的字段;全空 = 空串。 */
function textOf(node: CanvasListNode): string {
  for (const field of TEXT_FIELDS[node.type]) {
    const line = lineOf(node.data, field)
    if (line !== '') {
      return line
    }
  }
  return ''
}

/** 状态角标:只在途(排队 / 生成中)与失败时有;成功 / 取消 / 无任务不出。 */
export interface CanvasListBadge {
  status: 'queued' | 'running' | 'failed'
  /** 用词对齐节点卡:在途 pill 与失败态的兜底文案。 */
  label: string
}

/** 角标用词,对齐节点卡:在途 pill(「排队中…」「生成中…」)与失败态的兜底
 * 文案(「生成失败」)—— Image / Video / Panorama / Audio 四节点同款。 */
const BADGE_LABEL: Record<CanvasListBadge['status'], string> = {
  queued: '排队中…',
  running: '生成中…',
  failed: '生成失败',
}

function badgeOf(status: CanvasTaskStatus | undefined): CanvasListBadge | null {
  return status === 'queued' || status === 'running' || status === 'failed'
    ? { status, label: BADGE_LABEL[status] }
    : null
}

/** 缩略来源:image = 产物原址(渲染层经 thumbnail.ts 派生缩略并挂回落簿),
 * video = 已补首帧片段的地址;null = 没有可做缩略的东西(渲染层落类型占位)。 */
export type CanvasListThumb = { kind: 'image' | 'video'; url: string } | null

/** 视频首帧技巧(33 号票,VideoNode 同款):补媒体片段 #t=0.1 让浏览器跳到
 * 0.1 秒渲染该帧;地址已带 fragment 时不动。 */
function videoFirstFrameURL(url: string): string {
  return url.includes('#') ? url : `${url}#t=0.1`
}

function thumbOf(node: CanvasListNode): CanvasListThumb {
  const url = stringOf(node.data, 'url')
  if (url === '') {
    return null
  }
  if (node.type === 'video') {
    return { kind: 'video', url: videoFirstFrameURL(url) }
  }
  return node.type === 'image' || node.type === 'panorama' ? { kind: 'image', url } : null
}

/** 空画布 = 画布上没有内容节点(只有分组框也算空)。渲染层据此区分「空
 * 画布」与「筛选后为空」:前者出「回画布」,后者只换一句轻量说明。 */
export function isCanvasListEmpty(nodes: readonly CanvasListNode[]): boolean {
  return !nodes.some(isContentNode)
}

/** 图内节点数组 → 卡片条目(新到旧)。filter 是类型胶囊的当前筛选值;
 * taskStatusOf 是「节点 id → 任务状态」查法,在途与失败的角标据此产出。 */
export function deriveCanvasList(
  nodes: readonly CanvasListNode[],
  filter: CanvasListFilter,
  taskStatusOf: (nodeId: string) => CanvasTaskStatus | undefined,
): CanvasListCard[] {
  return nodes
    .filter(isContentNode)
    .filter((n) => filter === 'all' || categoryOf(n.type) === filter)
    .map((n) => ({
      id: n.id,
      type: n.type,
      typeLabel: NODE_TYPE_LABEL[n.type],
      text: textOf(n),
      badge: badgeOf(taskStatusOf(n.id)),
      thumb: thumbOf(n),
    }))
    .reverse()
}
