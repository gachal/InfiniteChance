// 97 号票:顶栏「画布 / 列表」分段的源码钉(readFileSync 范式,组件无挂载测试,
// CanvasChrome.neutral.test.ts / ToolRail.test.ts 同款)。钉落点(改名表单的
// v-if / v-else 之外)、纯展示 + 上抛型接线、列表视图下右侧只留保存状态与
// 右对齐支点;分段控件本体在 CanvasSegmented.test.ts,视图侧接线在
// views/CanvasEditorView.listViewWiring.test.ts。改结构必须连本钉同改。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(
  fileURLToPath(new URL('./CanvasTopbar.vue', import.meta.url)),
  'utf8',
)
const script = source.slice(0, source.indexOf('</script>'))
/** 根模板正文,先剥掉 HTML 注释(注释里会提到各段的条件与去留)。 */
const markup = source
  .slice(source.indexOf('<template>'), source.lastIndexOf('</template>'))
  .replace(/<!--[\s\S]*?-->/g, '')

/** 摘 CSS 规则段(选择器到第一个 `}`),用于 scoped 样式钉。 */
function cssRule(src: string, selector: string): string {
  const start = src.indexOf(selector)
  expect(start, `缺规则 ${selector}`).toBeGreaterThan(-1)
  return src.slice(start, src.indexOf('}', start))
}

/** 某个开标签(恰好挂载一次)。 */
function openTag(name: string): string {
  const tags = [...markup.matchAll(new RegExp(`<${name}\\b[^>]*>`, 'g'))].map((m) => m[0])
  expect(tags, `${name} 的挂载数`).toHaveLength(1)
  return tags[0] ?? ''
}

/** 模板里某个位置被几层 <template> 包着(0 = 直接是根元素的孩子;根
 * <template> 自身不计)。 */
function templateDepthAt(index: number): number {
  const before = markup.slice(markup.indexOf('>') + 1, index)
  return [...before.matchAll(/<template\b/g)].length - [...before.matchAll(/<\/template>/g)].length
}

/** 组件 defineProps 里声明的 prop 名。 */
function declaredProps(src: string): string[] {
  const block = src.match(/defineProps<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
  return [...block.matchAll(/^\s*(\w+)\??: /gm)].map((m) => m[1] ?? '')
}

/** 组件 defineEmits 里声明的事件名。 */
function declaredEmits(src: string): string[] {
  const block = src.match(/defineEmits<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
  return [...block.matchAll(/^\s+'?([\w:]+)'?: \[/gm)].map((m) => m[1] ?? '')
}

/** 元素自身的开标签:从 class 往前找到最近的 `<`。 */
function elementOpenTag(cls: string): string {
  const at = markup.indexOf(`class="${cls}"`)
  expect(at, `缺元素 .${cls}`).toBeGreaterThan(-1)
  return markup.slice(markup.lastIndexOf('<', at), markup.indexOf('>', at) + 1)
}

/** 开标签上的属性(静态属性与 :x / @x / v-x 绑定 alike):{ 名: 值 }。 */
function attrs(tag: string): Record<string, string> {
  return Object.fromEntries([...tag.matchAll(/([^\s=/>"']+)="([^"]*)"/g)].map((m) => [m[1] ?? '', m[2] ?? '']))
}

describe('顶栏「画布 / 列表」分段(97 号票:落点)', () => {
  it('画布名之后挂一枚 CanvasSegmented,只挂一次', () => {
    const at = markup.indexOf('<CanvasSegmented')
    expect(at, '缺 <CanvasSegmented>').toBeGreaterThan(markup.indexOf('class="title"'))
    openTag('CanvasSegmented')
  })

  it('在改名表单的 v-if / v-else 之外:两种状态下都在(改名态分段控件不消失)', () => {
    expect(markup).toContain('<template v-if="renaming">')
    expect(markup).toContain('<template v-else>')
    const at = markup.indexOf('<CanvasSegmented')
    // 改名表单态与画布名态各是一个 <template>,分段控件不在任何一层里。
    expect(templateDepthAt(at)).toBe(0)
    expect(at).toBeGreaterThan(markup.indexOf('</template>'))
  })

  it('改名表单不撑满,且宽度按内容算得对:输入框 320 由 width 给,两个按钮不收缩不换行', () => {
    // 回归(真实页面复验抓到):表单去掉 flex: 1 后是顶栏里 flex: 0 1 auto 的
    // flex item,宽度按内容算;输入框写 flex: 0 1 320px 时这 320 不进表单的内容宽
    // (浏览器只计子项的 width,不计 flex-basis)—— 表单被挤到 271.5px,两个按钮
    // 被压成单字换行(宽 37 / 39、高 49)。
    const form = cssRule(source, '\n.rename-form {')
    expect(form).not.toContain('flex: 1;')
    // 表单自己得能比内容窄:min-width: 0 覆盖 flex item 缺省的自动最小宽。
    expect(form).toContain('min-width: 0;')
    const input = cssRule(source, '\n.rename-form input {')
    expect(input).toContain('width: 320px;')
    expect(input).toContain('min-width: 0;')
    // 宽度不走 flex-basis:那正是不进父级内容宽的那一种写法(flex: 0 1 auto
    // 本身没问题,禁的是带长度的基准,如 flex: 0 1 320px / flex-basis: 320px)。
    expect(input).not.toMatch(/flex-basis:\s*[\d.]|flex:\s*[^;]*[\d.]+(?:px|%|em|rem|ch)\b/)
    const buttons = cssRule(source, '\n.rename-form button {')
    expect(buttons).toContain('flex: none;')
    expect(buttons).toContain('white-space: nowrap;')
  })

  it('改名态下顶栏上只有输入框能让位:其余各件不收缩(免得被挤成逐字换行)', () => {
    const siblings = cssRule(source, '\n.topbar:has(> .rename-form) > :not(.rename-form) {')
    expect(siblings).toContain('flex-shrink: 0;')
  })
})

describe('顶栏「画布 / 列表」分段(97 号票:纯展示 + 上抛)', () => {
  it('加 prop listView 与 emit update:listView,顶栏自己不持视图状态', () => {
    expect(declaredProps(script)).toContain('listView')
    expect(declaredEmits(script)).toContain('update:listView')
    // 视图状态住视图:顶栏脚本里没有自己那份 listView,也不给 prop 赋值。
    expect(script).not.toMatch(/\bconst listView\b/)
    expect(script).not.toMatch(/props\.listView\s*=[^=]/)
  })

  it('分段控件:选项「画布 / 列表」,选中值是 listView 的只读镜像,点段上抛', () => {
    const tag = openTag('CanvasSegmented')
    const bound = attrs(tag)
    expect(bound[':options']).toBe('VIEW_OPTIONS')
    expect(bound[':model-value']).toBe("listView ? 'list' : 'canvas'")
    expect(bound['aria-label']).toBe('画布视图')
    expect(bound['@update:model-value']).toBe("emit('update:listView', $event === 'list')")
    expect(script).toContain("{ value: 'canvas', label: '画布' }")
    expect(script).toContain("{ value: 'list', label: '列表' }")
  })
})

describe('列表视图下顶栏右侧只留保存状态(97 号票,裁决 #7)', () => {
  it('「助手」「收起桌宠」与在途任务数都带 !listView 守卫,保存状态不带', () => {
    expect(elementOpenTag('ghost assistant-toggle')).toContain('v-if="!listView"')
    expect(elementOpenTag('ghost pet-toggle')).toContain('v-if="!listView"')
    expect(elementOpenTag('task-state')).toContain('v-if="taskActiveCount > 0 && !listView"')
    expect(elementOpenTag('save-state')).not.toContain('v-if')
  })

  it('画布名照常可点(改名态与视图无关):标题按钮的 v-else 分支不带视图守卫', () => {
    expect(elementOpenTag('title')).not.toContain('listView')
  })

  it('右对齐的支点挪到常驻的右侧包裹元素上:「助手」按钮不渲染时保存状态仍贴右', () => {
    const wrap = markup.indexOf('class="topbar-right"')
    expect(wrap).toBeGreaterThan(-1)
    // 包裹元素常驻(没有 v-if),保存状态在它里面。
    expect(elementOpenTag('topbar-right')).not.toMatch(/\bv-if=|\bv-else/)
    expect(markup.indexOf('class="save-state"')).toBeGreaterThan(wrap)
    expect(markup.indexOf('class="save-state"')).toBeLessThan(markup.indexOf('</header>'))
    expect(cssRule(source, '\n.topbar-right {')).toContain('margin-left: auto;')
    expect(cssRule(source, '\n.assistant-toggle {')).not.toContain('margin-left: auto;')
  })
})
