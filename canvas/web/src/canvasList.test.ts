// 列表视图派生(97 号票)的纯函数测试:倒序 / 剔除分组 / 类型筛选与「其他」
// 归并 / 文字回落链 / 状态角标 / 缩略来源 —— 票面「纯函数单测」验证点。
import { describe, expect, it } from 'vitest'

import type { CanvasTaskStatus } from '@infinitechance/api'

import type { CanvasNodeData, CanvasNodeType } from './graph'
import { initialData, NODE_TYPE_LABEL } from './graph'
import { CANVAS_LIST_FILTERS, deriveCanvasList, isCanvasListEmpty } from './canvasList'
import type { CanvasListCard, CanvasListFilter, CanvasListNode } from './canvasList'

function node(id: string, type: CanvasNodeType, data: CanvasNodeData): CanvasListNode {
  return { id, type, data }
}

/** 无任务:节点都没有绑定任务(角标恒不出现)。 */
const noTasks = (): undefined => undefined

/** 单节点画布派生出的那张卡片(无任务;筛选缺省「全部」)。 */
function cardOf(
  type: CanvasNodeType,
  data: CanvasNodeData,
  filter: CanvasListFilter = 'all',
): CanvasListCard | undefined {
  return deriveCanvasList([node('x', type, data)], filter, noTasks)[0]
}

describe('deriveCanvasList(97 号票)', () => {
  it('新到旧 = 图内数组倒序', () => {
    const cards = deriveCanvasList(
      [
        node('a', 'agent', { text: '' }),
        node('b', 'image', { url: '' }),
        node('c', 'video', { url: '' }),
      ],
      'all',
      noTasks,
    )
    expect(cards.map((c) => c.id)).toEqual(['c', 'b', 'a'])
  })

  it('倒序不动入参(画布节点数组换新不改入参纪律)', () => {
    const nodes = [
      node('a', 'agent', { text: '' }),
      node('b', 'image', { url: '' }),
      node('c', 'video', { url: '' }),
    ]
    deriveCanvasList(nodes, 'all', noTasks)
    expect(nodes.map((n) => n.id)).toEqual(['a', 'b', 'c'])
  })

  it('分组框不列(组织装饰,非内容节点)', () => {
    const cards = deriveCanvasList(
      [
        node('a', 'agent', { text: '' }),
        node('g', 'group', { title: '分组', color: 'sky', memberIds: ['b'] }),
        node('b', 'image', { url: '' }),
      ],
      'all',
      noTasks,
    )
    expect(cards.map((c) => c.id)).toEqual(['b', 'a'])
  })

  it('空数组 → 空列表', () => {
    expect(deriveCanvasList([], 'all', noTasks)).toEqual([])
  })
})

/** 13 种内容节点各一个 + 一个分组的画布(顺序即图内数组序)。 */
const allTypes: CanvasListNode[] = [
  node('n-agent', 'agent', { text: '' }),
  node('n-image', 'image', { url: '' }),
  node('n-video', 'video', { url: '' }),
  node('n-analysis', 'analysis', { text: '' }),
  node('n-previz', 'previz', { objects: [], cameras: [] }),
  node('n-character', 'character', { character_id: 0 }),
  node('n-storyboard', 'storyboard', { cuts: [] }),
  node('n-name', 'name', { pages: [] }),
  node('n-level', 'level', { name: '新关卡', beats: [], asset_ids: [] }),
  node('n-voice', 'voice', { mode: 'design', name: '' }),
  node('n-audio', 'audio', { asset_id: 0 }),
  node('n-script', 'script', { text: '' }),
  node('n-group', 'group', { title: '分组', color: 'sky', memberIds: [] }),
  node('n-panorama', 'panorama', { ref_asset_id: 0 }),
]

/** 该筛选下留下的卡片 id(倒序,无任务)。 */
function idsOf(filter: CanvasListFilter): string[] {
  return deriveCanvasList(allTypes, filter, noTasks).map((c) => c.id)
}

describe('类型筛选(97 号票)', () => {
  it('「全部」列出 13 种内容节点(倒序),分组不在内', () => {
    expect(idsOf('all')).toEqual([
      'n-panorama',
      'n-script',
      'n-audio',
      'n-voice',
      'n-level',
      'n-name',
      'n-storyboard',
      'n-character',
      'n-previz',
      'n-analysis',
      'n-video',
      'n-image',
      'n-agent',
    ])
  })

  it('「图片」只留图片节点', () => {
    expect(idsOf('image')).toEqual(['n-image'])
  })

  it('「视频」只留视频节点', () => {
    expect(idsOf('video')).toEqual(['n-video'])
  })

  it('「音频」只留音频节点', () => {
    expect(idsOf('audio')).toEqual(['n-audio'])
  })

  it('「其他」归并除图片/视频/音频外的全部类型(全景、Agent、角色等)', () => {
    expect(idsOf('other')).toEqual([
      'n-panorama',
      'n-script',
      'n-voice',
      'n-level',
      'n-name',
      'n-storyboard',
      'n-character',
      'n-previz',
      'n-analysis',
      'n-agent',
    ])
  })
})

describe('文字回落链(97 号票:标题类字段 → prompt 首行 → voice_prompt 首行 / 音频 text 首行 → Agent text 首行 → 留空)', () => {
  it('图片节点取 prompt', () => {
    expect(cardOf('image', { url: '', prompt: '一只猫' })?.text).toBe('一只猫')
  })

  it('多行 prompt 只取首行(到第一个换行为止并 trim)', () => {
    const prompt = '  一只猫,坐在窗台上  \n电影感光线\n35mm'
    expect(cardOf('image', { url: '', prompt })?.text).toBe('一只猫,坐在窗台上')
  })

  it.each([
    ['CRLF', '第一行\r\n第二行'],
    ['单独 CR', '第一行\r第二行'],
    ['U+2028 行分隔符', '第一行\u2028第二行'],
  ])('换行不分种类(%s):都只取首行', (_name, prompt) => {
    expect(cardOf('image', { url: '', prompt })?.text).toBe('第一行')
  })

  it.each(['video', 'audio'] as const)('%s 节点与图片同取 prompt 首行', (type) => {
    expect(cardOf(type, { asset_id: 0, prompt: '一段配乐\n轻快' })?.text).toBe('一段配乐')
  })

  it('音频节点没有 prompt(如 tts 来源)→ 回落 text 首行:它是用户敲的台词,与 Agent 的 text 同类', () => {
    const card = cardOf('audio', { asset_id: 0, source: 'tts', text: '这是台词的第一行\n第二句' })
    expect(card?.text).toBe('这是台词的第一行')
  })

  it('音频节点 prompt 空白(算没有)→ 同样回落 text 首行', () => {
    const card = cardOf('audio', { asset_id: 0, prompt: ' \n ', text: '黄昏的海边,浪声\n远处有汽笛' })
    expect(card?.text).toBe('黄昏的海边,浪声')
  })

  it('音频节点有 prompt 时 prompt 优先,text 不抢', () => {
    const card = cardOf('audio', { asset_id: 0, prompt: '一段轻快的配乐', text: '不该出现的台词' })
    expect(card?.text).toBe('一段轻快的配乐')
  })

  it('音频节点 prompt 与 text 都没有(或全空白)→ 留空', () => {
    expect(cardOf('audio', { asset_id: 0 })?.text).toBe('')
    expect(cardOf('audio', { asset_id: 0, text: ' \n ' })?.text).toBe('')
  })

  it.each<[CanvasNodeType, CanvasNodeData, string]>([
    ['storyboard', { cuts: [], title: '开场:雨夜' }, '开场:雨夜'],
    ['name', { pages: [], title: '第一话' }, '第一话'],
    ['script', { text: '正文', title: '第3集剧本' }, '第3集剧本'],
  ])('%s 节点取 title', (type, data, expected) => {
    expect(cardOf(type, data)?.text).toBe(expected)
  })

  it('关卡节点取 name', () => {
    expect(cardOf('level', { name: '序章:苏醒', beats: [], asset_ids: [] })?.text).toBe('序章:苏醒')
  })

  it('音色节点取 name', () => {
    const card = cardOf('voice', { mode: 'design', name: '温柔少女', voice_prompt: '清亮的女声' })
    expect(card?.text).toBe('温柔少女')
  })

  it('音色 name 空白(算没有)→ 回落 voice_prompt 首行', () => {
    const card = cardOf('voice', { mode: 'design', name: '   ', voice_prompt: '清亮的女声\n二十岁左右' })
    expect(card?.text).toBe('清亮的女声')
  })

  it('Agent 节点取 text 首行(提示词草稿)', () => {
    const card = cardOf('agent', { text: '写一段雨夜追逐的分镜\n要求节奏紧凑' })
    expect(card?.text).toBe('写一段雨夜追逐的分镜')
  })

  it('分析节点的 text 是分析结果、不是提示词:不取,留空', () => {
    expect(cardOf('analysis', { text: '画面里有三个人……' })?.text).toBe('')
  })

  it.each<[CanvasNodeType, CanvasNodeData]>([
    ['character', { character_id: 7 }],
    ['panorama', { ref_asset_id: 3, url: '/api/assets/9/content', asset_id: 9 }],
    ['previz', { objects: [], cameras: [] }],
  ])('%s 节点没有可显示的标题或提示词:留空', (type, data) => {
    expect(cardOf(type, data)?.text).toBe('')
  })

  it('空串与全空白都算没有:分镜 title 空白 → 留空;图片 prompt 空白 → 留空', () => {
    expect(cardOf('storyboard', { cuts: [], title: ' \n ' })?.text).toBe('')
    expect(cardOf('image', { url: '', prompt: '\n  ' })?.text).toBe('')
  })

  it('每种内容类型按新建缺省数据(initialData)都能派出卡片,文字是字符串', () => {
    for (const type of Object.keys(NODE_TYPE_LABEL) as CanvasNodeType[]) {
      if (type === 'group') {
        continue
      }
      expect(typeof cardOf(type, initialData(type))?.text, `类型 ${type}`).toBe('string')
    }
  })
})

describe('状态角标(97 号票:只在途与失败时出现,用词对齐节点卡)', () => {
  it('排队中(queued)出角标,用词同节点卡 pill', () => {
    const [card] = deriveCanvasList([node('i', 'image', { url: '' })], 'all', () => 'queued')
    expect(card.badge).toEqual({ status: 'queued', label: '排队中…' })
  })

  it('生成中(running)出角标;状态按节点 id 查,没绑任务的节点不出角标', () => {
    const statuses = new Map<string, CanvasTaskStatus>([['v', 'running']])
    const cards = deriveCanvasList(
      [node('v', 'video', { url: '' }), node('i', 'image', { url: '' })],
      'all',
      (id) => statuses.get(id),
    )
    expect(cards.map((c) => [c.id, c.badge])).toEqual([
      ['i', null],
      ['v', { status: 'running', label: '生成中…' }],
    ])
  })

  it('失败(failed)出角标,用词同节点卡失败态的兜底文案', () => {
    const [card] = deriveCanvasList([node('i', 'image', { url: '' })], 'all', () => 'failed')
    expect(card.badge).toEqual({ status: 'failed', label: '生成失败' })
  })

  it.each<[string, CanvasTaskStatus | undefined]>([
    ['已成功', 'succeeded'],
    ['已取消', 'canceled'],
    ['没有绑定任务', undefined],
  ])('%s 的节点不出角标', (_name, status) => {
    const [card] = deriveCanvasList([node('i', 'image', { url: '' })], 'all', () => status)
    expect(card.badge).toBeNull()
  })
})

describe('卡片身份(97 号票)', () => {
  it('卡片带节点 id、类型与类型标签(NODE_TYPE_LABEL)', () => {
    const [card] = deriveCanvasList([node('n-image', 'image', { url: '' })], 'all', noTasks)
    expect(card).toMatchObject({ id: 'n-image', type: 'image', typeLabel: '图片' })
  })
})

describe('缩略来源(97 号票)', () => {
  it('图片节点有产物 → 取产物原址(渲染层经 thumbnail.ts 派生缩略)', () => {
    expect(cardOf('image', { url: '/api/assets/12/content', asset_id: 12 })?.thumb).toEqual({
      kind: 'image',
      url: '/api/assets/12/content',
    })
  })

  it('全景节点有产物 → 取产物原址(与图片同走缩略链路)', () => {
    const data = { ref_asset_id: 3, url: '/api/assets/9/content', asset_id: 9 }
    expect(cardOf('panorama', data)?.thumb).toEqual({ kind: 'image', url: '/api/assets/9/content' })
  })

  it('视频节点有产物 → 首帧地址:补 #t=0.1 媒体片段(VideoNode 同款)', () => {
    const card = cardOf('video', { url: '/api/assets/5/content', asset_id: 5 })
    expect(card?.thumb).toEqual({ kind: 'video', url: '/api/assets/5/content#t=0.1' })
  })

  it('视频地址已自带 fragment(如 #t=2)→ 原样,不再叠加', () => {
    const card = cardOf('video', { url: 'https://cdn.example/a.mp4#t=2' })
    expect(card?.thumb).toEqual({ kind: 'video', url: 'https://cdn.example/a.mp4#t=2' })
  })

  it.each(['image', 'video', 'panorama'] as const)(
    '%s 节点还没有产物(url 空)→ 无缩略,落类型占位',
    (type) => {
      expect(cardOf(type, initialData(type))?.thumb).toBeNull()
    },
  )

  it('预演台不取最新渲染帧:票面定为类型占位', () => {
    const card = cardOf('previz', {
      objects: [],
      cameras: [],
      latest: { url: '/api/assets/3/content', asset_id: 3 },
    })
    expect(card?.thumb).toBeNull()
  })

  it.each([
    'audio',
    'agent',
    'analysis',
    'character',
    'storyboard',
    'name',
    'level',
    'voice',
    'script',
  ] as const)('%s 节点没有缩略:落类型占位', (type) => {
    expect(cardOf(type, initialData(type))?.thumb).toBeNull()
  })
})

describe('isCanvasListEmpty(97 号票:空画布与「筛选后为空」是两种空态)', () => {
  it('没有节点 → 空画布', () => {
    expect(isCanvasListEmpty([])).toBe(true)
  })

  it('只有分组框也算空画布(分组不列)', () => {
    const canvas = [node('g', 'group', { title: '分组', color: 'sky', memberIds: [] })]
    expect(isCanvasListEmpty(canvas)).toBe(true)
  })

  it('有内容节点 → 不是空画布', () => {
    const canvas = [
      node('g', 'group', { title: '分组', color: 'sky', memberIds: ['a'] }),
      node('a', 'agent', { text: '' }),
    ]
    expect(isCanvasListEmpty(canvas)).toBe(false)
  })
})

describe('CANVAS_LIST_FILTERS(97 号票:顶部一行类型胶囊)', () => {
  it('五个胶囊,顺序即渲染序:全部 / 图片 / 视频 / 音频 / 其他', () => {
    expect(CANVAS_LIST_FILTERS).toEqual([
      { value: 'all', label: '全部' },
      { value: 'image', label: '图片' },
      { value: 'video', label: '视频' },
      { value: 'audio', label: '音频' },
      { value: 'other', label: '其他' },
    ])
  })
})
