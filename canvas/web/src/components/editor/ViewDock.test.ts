// 96 号票:视图胶囊条的结构钉子(readFileSync 范式,组件无挂载测试,
// GenerationComposer.panel.test.ts 同款)。钉控件与顺序、原生 button +
// title + aria-label、props / emits 声明、滑杆 min/max 绑常量、pointerup
// 主动 blur 的接线、小地图开关按下态、z 档走 token、样式零硬编码色值、
// 定位绑 viewDock.ts 的几何常量。纯逻辑行为面在 viewDock.test.ts。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const dockSource = readFileSync(
  fileURLToPath(new URL('./ViewDock.vue', import.meta.url)),
  'utf8',
)
const template = dockSource.slice(dockSource.indexOf('<template>'))
/** 样式块;<style> 之前若还有内容,indexOf 落在 -1,样式钉会直接红。 */
const style = dockSource.slice(dockSource.indexOf('<style scoped>'))

/** 摘 CSS 规则段(选择器到第一个 `}`),用于 scoped 样式钉
 * (GenerationComposer.panel.test.ts 同款)。 */
function cssRule(selector: string): string {
  const start = style.indexOf(selector)
  expect(start, selector).toBeGreaterThan(-1)
  return style.slice(start, style.indexOf('}', start))
}

/** 具名颜色关键字作值(white / black / red …)。排除前面连着 `-` 或字母的
 * 命中,免得把 token 名(如 `var(--pink)`)当成色值。 */
const colorName =
  /(?<![-\w])(?:white|black|red|blue|green|gray|grey|yellow|orange|purple|silver|ivory|navy|teal|cyan|magenta|gold|pink|brown)\b/i

/** 样式块里每一条声明的值(先剥注释:注释里举例提到的颜色不算数)。 */
function styleValues(): string[] {
  const noComments = style.replace(/\/\*[\s\S]*?\*\//g, '')
  return [...noComments.matchAll(/(?:^|[;{])\s*[a-z-]+\s*:\s*([^;}]*)/g)].map((m) => m[1])
}

/** 按源码顺序逐一往后找一串锚点的位置;缺一个就红(顺序由找法保证)。 */
function positions(anchors: string[]): number[] {
  const at: number[] = []
  let from = 0
  for (const anchor of anchors) {
    const i = template.indexOf(anchor, from)
    expect(i, anchor).toBeGreaterThan(-1)
    at.push(i)
    from = i + anchor.length
  }
  return at
}

/** 摘模板里全部 <button …> 与 <input …> 开标签,按源码顺序(= 从左到右)。 */
function controlTags(): string[] {
  return [...template.matchAll(/<(?:button|input)\b[^>]*>/g)].map((m) => m[0])
}

/** 开标签上静态属性的值;动态绑定(:attr="…")取不到,返回 null。 */
function attr(tag: string, name: string): string | null {
  return tag.match(new RegExp(`(?<!:)\\b${name}="([^"]*)"`))?.[1] ?? null
}

/** 模板里唯一的滑杆(<input type="range">)开标签。 */
function sliderTag(): string {
  const tags = controlTags().filter((tag) => tag.startsWith('<input'))
  expect(tags).toHaveLength(1)
  return tags[0]
}

/** 摘一个顶层函数的源码段(到第一个零列闭括号),用于行为接线钉。 */
function fnSource(name: string): string {
  const start = dockSource.indexOf(`function ${name}`)
  expect(start).toBeGreaterThan(-1)
  return dockSource.slice(start, dockSource.indexOf('\n}', start))
}

describe('ViewDock 视图胶囊条(96 号票)', () => {
  it('控件与顺序:回全景 · 缩小 · 滑杆 · 放大 | 小地图 · 帮助', () => {
    const labels = controlTags().map((tag) => {
      const kind = tag.startsWith('<input') ? 'input' : 'button'
      return `${kind}:${attr(tag, 'aria-label')}`
    })
    expect(labels).toEqual([
      'button:回全景',
      'button:缩小',
      'input:缩放',
      'button:放大',
      'button:小地图',
      'button:帮助',
    ])
  })

  it('五枚原生 <button type="button"> 带 title 与 aria-label;滑杆是原生 <input type="range">', () => {
    const buttons = controlTags().filter((tag) => tag.startsWith('<button'))
    const inputs = controlTags().filter((tag) => tag.startsWith('<input'))
    expect(buttons).toHaveLength(5)
    expect(inputs).toHaveLength(1)
    expect(inputs[0]).toContain('type="range"')
    for (const tag of buttons) {
      expect(attr(tag, 'type'), tag).toBe('button')
      expect(attr(tag, 'title'), tag).toBeTruthy()
      expect(attr(tag, 'aria-label'), tag).toBeTruthy()
    }
    // 点击处理只挂在 <button> 上(数目相等 = 没有 div/span 上挂 @click)。
    expect([...template.matchAll(/@click=/g)]).toHaveLength(buttons.length)
  })

  it('滑杆 min/max 绑 viewDock.ts 导出的常量,不写字面量;滑杆位置与读数同源于 zoomToSlider(zoom)', () => {
    const slider = sliderTag()
    expect(slider).toContain(':min="ZOOM_SLIDER_MIN"')
    expect(slider).toContain(':max="ZOOM_SLIDER_MAX"')
    expect(slider).toContain('step="1"')
    expect(slider).toContain(':value="zoomToSlider(zoom)"')
    expect(dockSource).toContain("} from '../../viewDock'")
    // 百分比读数走同一个换算:读数与滑块位置永远一致。
    expect(template).toContain('{{ zoomToSlider(zoom) }}%')
  })

  it('拖动滑杆:input 即时上抛 update:zoom,载荷是换算并钳制后的画布倍率', () => {
    expect(sliderTag()).toContain('@input="onSliderInput"')
    const fn = fnSource('onSliderInput')
    expect(fn).toContain("emit('update:zoom', sliderToZoom(")
    // 滑杆的 value 是字符串,先转数值再换算。
    expect(fn).toContain('Number(el.value)')
  })

  it('滑杆指针操作结束(pointerup)主动 blur;键盘调整不 blur', () => {
    const slider = sliderTag()
    expect(slider).toContain('@pointerup="onSliderPointerUp"')
    expect(fnSource('onSliderPointerUp')).toContain('.blur()')
    // 全文件的 blur 只此一处,且只由 pointerup 触发:滑杆的 change / 键盘事件上
    // 都不挂 blur,否则方向键一按就失焦、没法连按。
    expect([...dockSource.matchAll(/\.blur\(\)/g)]).toHaveLength(1)
    for (const handler of ['@change', '@keydown', '@keyup', '@blur']) {
      expect(slider, handler).not.toContain(`${handler}=`)
    }
  })

  it('props 与 emits 声明齐全,五枚按钮各自上抛对应事件', () => {
    const propsBlock = dockSource.match(/defineProps<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
    for (const decl of ['zoom: number', 'minimapOpen: boolean']) {
      expect(propsBlock, decl).toMatch(new RegExp(`\\b${decl}`))
    }
    const emitsBlock = dockSource.match(/defineEmits<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
    for (const decl of [
      'fit: \\[\\]',
      'zoomOut: \\[\\]',
      'zoomIn: \\[\\]',
      "'update:zoom': \\[zoom: number\\]",
      'toggleMinimap: \\[\\]',
      'help: \\[\\]',
    ]) {
      expect(emitsBlock, decl).toMatch(new RegExp(decl))
    }
    // 与按钮顺序一一对应:回全景 → 缩小 → 放大 → 小地图 → 帮助。
    expect([...template.matchAll(/@click="([^"]+)"/g)].map((m) => m[1])).toEqual([
      "emit('fit')",
      "emit('zoomOut')",
      "emit('zoomIn')",
      "emit('toggleMinimap')",
      "emit('help')",
    ])
  })

  it('小地图是开关:aria-pressed 跟随 minimapOpen、按下态 --wash-active 底;其余四键无按下态', () => {
    const map = controlTags().find((tag) => attr(tag, 'aria-label') === '小地图') ?? ''
    expect(map).toContain(':aria-pressed="minimapOpen"')
    expect(controlTags().filter((tag) => tag.includes('aria-pressed'))).toHaveLength(1)
    expect(cssRule("[aria-pressed='true']")).toContain('background: var(--wash-active)')
  })

  it('定位绑 viewDock.ts 的几何常量(距左、距下、高),CSS 里不再写第二份', () => {
    const root = template.match(/<div\b[^>]*class="view-dock"[^>]*>/)?.[0] ?? ''
    expect(root).toContain('left: `${VIEW_DOCK_LEFT}px`')
    expect(root).toContain('bottom: `${VIEW_DOCK_BOTTOM}px`')
    expect(root).toContain('height: `${VIEW_DOCK_HEIGHT}px`')
    // 后续的对话框避让按同一组常量算,样式块里再写一份就会两头漂移。
    expect(cssRule('.view-dock {')).not.toMatch(/\n\s*(left|bottom|height):/)
  })

  it('浮面壳:浮面填充 + 1px --line-control 外缘 + 胶囊圆角;z-index 领 --z-canvas-float,不写字面量', () => {
    const rule = cssRule('.view-dock {')
    expect(rule).toContain('position: absolute')
    expect(rule).toContain('background: var(--bg-navy)')
    expect(rule).toContain('border: 1px solid var(--line-control)')
    expect(rule).toContain('border-radius: var(--r-pill)')
    expect(rule).toContain('z-index: var(--z-canvas-float)')
    expect(style).not.toMatch(/z-index:\s*\d/)
  })

  it('样式块零硬编码色值:一律 token', () => {
    const values = styleValues()
    expect(values.length).toBeGreaterThan(0)
    for (const value of values) {
      expect(value, value.trim()).not.toMatch(/#[0-9a-f]{3,8}\b/i)
      expect(value, value.trim()).not.toMatch(/\b(?:rgba?|hsla?)\(\s*(?!var\(--)/i)
      expect(value, value.trim()).not.toMatch(colorName)
    }
  })

  it('一道细竖线分两段:竖线是装饰件,夹在两段之间', () => {
    // 三个锚点按先后顺序逐一往后找,缺一个或顺序颠倒都红。
    expect(positions(['class="dock-seg"', 'class="dock-divider"', 'class="dock-seg"'])).toHaveLength(3)
    expect(template).toMatch(/<span\s+class="dock-divider"\s+aria-hidden="true"\s*\/>/)
    expect(cssRule('.dock-divider {')).toContain('background: var(--line-section)')
  })

  it('百分比读数:11–12px 字阶 token + --text-secondary;滑杆 accent-color 走 --primary', () => {
    const zoomRule = cssRule('.dock-zoom {')
    expect(zoomRule).toMatch(/font-size: var\(--fs-(?:micro|label)\)/)
    expect(zoomRule).toContain('color: var(--text-secondary)')
    expect(cssRule('.dock-slider {')).toContain('accent-color: var(--primary)')
  })
})
