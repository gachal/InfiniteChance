// 97 号票:列表视图(整页只读覆盖层)的源码钉(readFileSync 范式,组件无挂载
// 测试,GenerationComposer.panel.test.ts 同款)。钉接口、覆盖层壳、卡片是原生
// button、两种空态文案、缩略图链路、角标 token、零硬编码色值;派生规则本身
// 的行为钉在 src/canvasList.test.ts。改结构必须连本钉同改。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(
  fileURLToPath(new URL('./CanvasListView.vue', import.meta.url)),
  'utf8',
)

/** 摘 CSS 规则段(选择器到第一个 `}`),用于 scoped 样式钉。 */
function cssRule(src: string, selector: string): string {
  const start = src.indexOf(selector)
  expect(start).toBeGreaterThan(-1)
  const end = src.indexOf('}', start)
  return src.slice(start, end)
}

/** <template> 块正文(模板文案钉的作用域:脚本注释不计入)。 */
function templateBlock(src: string): string {
  const open = src.indexOf('>', src.indexOf('<template>'))
  const end = src.lastIndexOf('</template>')
  expect(open).toBeGreaterThan(-1)
  expect(end).toBeGreaterThan(open)
  return src.slice(open + 1, end)
}

/** <style> 块正文(样式钉的作用域:注释与模板文案不计入)。 */
function styleBlock(src: string): string {
  const open = src.indexOf('>', src.indexOf('<style'))
  const end = src.lastIndexOf('</style>')
  expect(open).toBeGreaterThan(-1)
  expect(end).toBeGreaterThan(open)
  return src.slice(open + 1, end)
}

/** 样式里的硬编码色值:hex、rgb()/hsl() 字面量、色名。transparent 是「不填」
 * 的关键字而非色值,不计;white-space 这类属性名里的 white 不是色名。 */
function hardcodedColors(css: string): string[] {
  const pattern =
    /#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?)\(\s*(?!var\()[^)]*\)|(?<![\w-])(?:white|black|red|green|blue|gr[ae]y|yellow|orange|purple|pink|cyan|magenta)(?![\w-])/gi
  return [...css.matchAll(pattern)].map((m) => m[0])
}

describe('CanvasListView 接口(97 号票)', () => {
  it('props:画布节点数组与任务状态查法;emits:select(点卡片)与 back(回画布)', () => {
    expect(source.includes('nodes: CanvasListNode[]')).toBe(true)
    expect(source.includes('taskStatusOf: (nodeId: string) => CanvasTaskStatus | undefined')).toBe(true)
    expect(source.includes('select: [id: string]')).toBe(true)
    expect(source.includes('back: []')).toBe(true)
  })

  it('派生判定走 canvasList.ts(倒序 / 筛选 / 文字 / 角标 / 缩略 / 空画布),组件不另写一套', () => {
    expect(source.includes("from '../../canvasList'")).toBe(true)
    expect(source.includes('deriveCanvasList(props.nodes, filter.value, props.taskStatusOf)')).toBe(true)
    expect(source.includes('isCanvasListEmpty(props.nodes)')).toBe(true)
  })
})

describe('CanvasListView 覆盖层壳(97 号票:盖住画布区,顶栏保留)', () => {
  it('根元素:绝对定位铺满所在容器,z 走编辑层档位,自身纵向滚动,画布底色', () => {
    const rule = cssRule(source, '.list-view {')
    expect(rule.includes('position: absolute')).toBe(true)
    expect(rule.includes('inset: 0')).toBe(true)
    expect(rule.includes('z-index: var(--z-editor-layer)')).toBe(true)
    expect(rule.includes('overflow-y: auto')).toBe(true)
    expect(rule.includes('background: var(--bg-deep)')).toBe(true)
  })

  it('网格:列宽不小于约 200px、行满自动换行,间距 12px', () => {
    const rule = cssRule(source, '.grid {')
    expect(rule.includes('grid-template-columns: repeat(auto-fill, minmax(200px, 1fr))')).toBe(true)
    expect(rule.includes('gap: var(--sp-md)')).toBe(true)
  })
})

describe('CanvasListView 卡片(97 号票:纯展示)', () => {
  it('类型胶囊用 CanvasSegmented:选项走共享常量,v-model 接组件内的筛选', () => {
    expect(source.includes('<CanvasSegmented')).toBe(true)
    expect(source.includes('v-model="filter"')).toBe(true)
    expect(source.includes(':options="CANVAS_LIST_FILTERS"')).toBe(true)
  })

  it('卡片是原生 button:点卡片上抛 select(节点 id),title 带全文(没有文字就不落 title)', () => {
    expect(source.includes('class="card"')).toBe(true)
    expect(source.includes(`@click="emit('select', card.id)"`)).toBe(true)
    expect(source.includes(':title="card.text || undefined"')).toBe(true)
    // 模板里的 button 一律显式 type="button"(缺省会落成提交键)。
    const buttons = source.match(/<button\b/g) ?? []
    expect(buttons.length).toBeGreaterThan(0)
    expect(source.match(/type="button"/g)).toHaveLength(buttons.length)
  })

  it('类型标签取 NODE_TYPE_LABEL(经派生条目的 typeLabel)', () => {
    expect(source.includes('{{ card.typeLabel }}')).toBe(true)
  })

  it('缩略图走 thumbnail.ts 链路:图片经 useThumbFallback 派生缩略并挂回落;视频取首帧', () => {
    expect(source.includes("import { useThumbFallback } from '../../thumbnail'")).toBe(true)
    expect(source.includes('thumbs.displayURL(card.thumb.url)')).toBe(true)
    expect(source.includes('thumbs.onThumbError(')).toBe(true)
    expect(source.includes('<video')).toBe(true)
    expect(source.includes('preload="metadata"')).toBe(true)
  })
})

describe('CanvasListView 两种空态(97 号票:空画布与筛选后为空要分开)', () => {
  it('空画布:一句话「画布上还没有节点」+「回画布」按钮(上抛 back)', () => {
    expect(templateBlock(source).includes('画布上还没有节点')).toBe(true)
    expect(templateBlock(source).includes(`@click="emit('back')"`)).toBe(true)
    expect(source.includes('v-if="emptyCanvas"')).toBe(true)
  })

  it('筛选后为空:带当前筛选名的轻量说明,不复用空画布文案、不出「回画布」', () => {
    const tpl = templateBlock(source)
    expect(tpl.includes('画布上没有「{{ filterLabel }}」类型的节点。')).toBe(true)
    expect(source.includes('v-if="cards.length === 0"')).toBe(true)
    expect(tpl.match(/画布上还没有节点/g)).toHaveLength(1)
    expect(tpl.match(/回画布/g)).toHaveLength(1)
  })
})

describe('CanvasListView 质感(95 号票:浮面描边回归)', () => {
  it('卡片:浮面填充 + 1px 控件边界外缘 + 12px 圆角', () => {
    const rule = cssRule(source, '.card {')
    expect(rule.includes('border: 1px solid var(--line-control)')).toBe(true)
    expect(rule.includes('border-radius: var(--r-xl)')).toBe(true)
    expect(rule.includes('background: rgba(var(--surface-panel-rgb)')).toBe(true)
  })

  it('状态角标:有角标数据才渲染;在途外观取全局运行态胶囊 .run-pill(与节点卡运行 pill 同一份配方),失败用节点卡失败态同款 token', () => {
    expect(source.includes('v-if="card.badge"')).toBe(true)
    expect(source.includes(':data-status="card.badge.status"')).toBe(true)
    // 洗色层、字色、胶囊形、内边距、标签字号与呼吸都在共享配方里(时长与缓动
    // 走 token);组件只叠自己的部分——角标浮在缩略图上,底色层换成深色胶囊。
    expect(source).toContain('class="badge run-pill"')
    const badge = cssRule(source, '.badge {')
    expect(badge.includes('background-color: rgba(var(--surface-panel-rgb), 0.92)')).toBe(true)
    for (const own of ['--accent', 'animation', 'padding:', 'border-radius', 'font-size']) {
      expect(badge.includes(own), `角标自己声明了 ${own}`).toBe(false)
    }
    const failed = cssRule(source, ".badge[data-status='failed'] {")
    expect(failed.includes('rgba(var(--danger-rgb)')).toBe(true)
    expect(failed.includes('color: var(--danger)')).toBe(true)
  })
})

describe('CanvasListView 边界(97 号票)', () => {
  it('筛选状态只活在组件内:缺省「全部」,不落浏览器本地存储', () => {
    expect(source.includes("ref<CanvasListFilter>('all')")).toBe(true)
    expect(source.includes('getItem(')).toBe(false)
    expect(source.includes('setItem(')).toBe(false)
  })

  it('纯展示:模板里没有下载、重试、多选、拖拽', () => {
    const tpl = templateBlock(source)
    expect(tpl.includes(' download')).toBe(false)
    expect(tpl.includes('重试')).toBe(false)
    expect(tpl.includes('draggable')).toBe(false)
    expect(tpl.includes('checkbox')).toBe(false)
  })

  it('样式块零硬编码色值', () => {
    expect(hardcodedColors(styleBlock(source))).toEqual([])
  })

  it('不自带运行态配方,也不引用被 95 号票删除的 accent-ink / accent-soft:样式块零 --accent、零 pulse', () => {
    const style = styleBlock(source)
    expect(style).not.toContain('--accent')
    expect(style).not.toMatch(/\bpulse\b/)
    expect(style).not.toContain('ease-in-out')
  })
})

describe('零新依赖(97 号票:缩略图复用 thumbnail.ts,分段控件与列表视图零 npm 依赖)', () => {
  it('canvas/web/package.json 没有基线之外的新依赖', () => {
    const pkg = JSON.parse(
      readFileSync(new URL('../../../package.json', import.meta.url), 'utf8'),
    ) as Record<string, Record<string, string>>
    const baseline = [
      '@infinitechance/api',
      '@infinitechance/ui',
      '@types/three',
      '@vue-flow/background',
      '@vue-flow/controls',
      '@vue-flow/core',
      '@vue-flow/minimap',
      '@vitejs/plugin-vue',
      'eslint',
      'eslint-plugin-vue',
      'three',
      'typescript',
      'typescript-eslint',
      'vite',
      'vitest',
      'vue',
      'vue-eslint-parser',
      'vue-router',
      'vue-tsc',
    ]
    const names = Object.keys({ ...pkg.dependencies, ...pkg.devDependencies })
    expect(names.filter((name) => !baseline.includes(name))).toEqual([])
  })
})
