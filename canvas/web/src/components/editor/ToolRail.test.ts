// 96 号票:工具岛的结构钉子(readFileSync 范式,组件无挂载测试,
// GenerationComposer.panel.test.ts 同款)。钉四枚原生按钮与顺序、title +
// aria-label、emits 声明、「+」载荷形状、z 档走 token、样式零硬编码色值、
// 定位绑 viewDock.ts 的几何常量。纯逻辑行为面在 viewDock.test.ts。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const railSource = readFileSync(
  fileURLToPath(new URL('./ToolRail.vue', import.meta.url)),
  'utf8',
)
const template = railSource.slice(railSource.indexOf('<template>'))
/** 样式块;<style> 之前若还有内容,indexOf 落在 -1,样式钉会直接红。 */
const style = railSource.slice(railSource.indexOf('<style scoped>'))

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

/** 摘模板里全部 <button …> 开标签,按源码顺序(= 自上而下的渲染顺序)。 */
function buttonTags(): string[] {
  return [...template.matchAll(/<button\b[^>]*>/g)].map((m) => m[0])
}

/** 开标签上静态属性的值;动态绑定(:attr="…")取不到,返回 null。 */
function attr(tag: string, name: string): string | null {
  return tag.match(new RegExp(`(?<!:)\\b${name}="([^"]*)"`))?.[1] ?? null
}

/** 摘一个顶层函数的源码段(到第一个零列闭括号),用于行为接线钉。 */
function fnSource(name: string): string {
  const start = railSource.indexOf(`function ${name}`)
  expect(start).toBeGreaterThan(-1)
  return railSource.slice(start, railSource.indexOf('\n}', start))
}

describe('ToolRail 工具岛(96 号票)', () => {
  it('四枚原生按钮,自上而下:「+」→ 素材库 → 生成记录 → 上传', () => {
    const labels = buttonTags().map((tag) => attr(tag, 'aria-label'))
    expect(labels).toEqual(['添加', '素材库', '生成记录', '上传'])
  })

  it('全部是原生 <button type="button">,带 title 与 aria-label;没有别的元素冒充按钮', () => {
    const tags = buttonTags()
    expect(tags).toHaveLength(4)
    for (const tag of tags) {
      expect(attr(tag, 'type'), tag).toBe('button')
      expect(attr(tag, 'title'), tag).toBeTruthy()
      expect(attr(tag, 'aria-label'), tag).toBeTruthy()
    }
    // 点击处理只挂在 <button> 上(数目相等 = 没有 div/span 上挂 @click)。
    expect([...template.matchAll(/@click=/g)]).toHaveLength(tags.length)
  })

  it('emits 声明齐全,四枚按钮各自上抛对应事件', () => {
    const block = railSource.match(/defineEmits<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
    for (const name of ['plus', 'toggleAssets', 'toggleRecords', 'upload']) {
      expect(block, name).toMatch(new RegExp(`\\b${name}: \\[`))
    }
    // 与按钮顺序一一对应:「+」→ 素材库 → 生成记录 → 上传。
    expect([...template.matchAll(/@click="([^"]+)"/g)].map((m) => m[1])).toEqual([
      'onPlus',
      "emit('toggleAssets')",
      "emit('toggleRecords')",
      "emit('upload')",
    ])
  })

  it('「+」的载荷只带菜单锚点用得到的两条边:按钮 client 矩形的右缘与顶缘(量真实渲染矩形,不取事件坐标)', () => {
    const iface = railSource.match(/export interface ToolRailAnchor \{([^}]*)\}/)?.[1] ?? ''
    const fields = [...iface.matchAll(/^\s*(\w+): number$/gm)].map((m) => m[1] ?? '')
    // 菜单开在岛的右侧、与「+」纵向对齐:横取右缘、纵取顶缘——左缘与底缘
    // 没人读,不进载荷。
    expect(fields).toEqual(['right', 'top'])
    const fn = fnSource('onPlus')
    expect(fn).toContain('getBoundingClientRect()')
    for (const side of fields) {
      expect(fn, side).toContain(`${side}: rect.${side}`)
    }
  })

  it('载荷的每个字段视图都读得到:onToolRailPlus 用到的 anchor.* 与载荷字段一一对应', () => {
    const view = readFileSync(
      fileURLToPath(new URL('../../views/CanvasEditorView.vue', import.meta.url)),
      'utf8',
    )
    const start = view.indexOf('function onToolRailPlus(')
    expect(start).toBeGreaterThan(-1)
    const handler = view.slice(start, view.indexOf('\n}', start))
    const iface = railSource.match(/export interface ToolRailAnchor \{([^}]*)\}/)?.[1] ?? ''
    const fields = [...iface.matchAll(/^\s*(\w+): number$/gm)].map((m) => m[1] ?? '')
    const read_ = [...new Set([...handler.matchAll(/\banchor\.(\w+)/g)].map((m) => m[1] ?? ''))]
    expect(read_.sort()).toEqual([...fields].sort())
  })

  it('定位绑 viewDock.ts 的几何常量(距左、宽),CSS 里不再写第二份', () => {
    const root = template.match(/<div\b[^>]*class="tool-rail"[^>]*>/)?.[0] ?? ''
    expect(root).toContain('left: `${TOOL_RAIL_LEFT}px`')
    expect(root).toContain('width: `${TOOL_RAIL_WIDTH}px`')
    expect(railSource).toContain("} from '../../viewDock'")
    // 后续的对话框避让按同一组常量算,样式块里再写一份就会两头漂移。
    expect(cssRule('.tool-rail {')).not.toMatch(/\n\s*(left|width):/)
  })

  it('浮面壳:浮面填充 + 1px --line-control 外缘 + 胶囊圆角,左缘垂直居中', () => {
    const rule = cssRule('.tool-rail {')
    expect(rule).toContain('background: var(--bg-navy)')
    expect(rule).toContain('border: 1px solid var(--line-control)')
    expect(rule).toContain('border-radius: var(--r-pill)')
    expect(rule).toContain('position: absolute')
    expect(rule).toContain('top: 50%')
    expect(rule).toContain('transform: translateY(-50%)')
  })

  it('z-index 领 --z-canvas-float 档位 token,不写字面量', () => {
    // 高于桌宠(7)与画布内容,低于右键菜单(40)、编辑层、帮助与灯箱。
    expect(cssRule('.tool-rail {')).toContain('z-index: var(--z-canvas-float)')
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

  it('白圆「+」是全岛唯一的主操作:40px、--primary 底 + --primary-ink 号;三枚图标键 36px', () => {
    const plus = cssRule('.rail-plus {')
    expect(plus).toContain('width: 40px')
    expect(plus).toContain('height: 40px')
    expect(plus).toContain('background: var(--primary)')
    expect(plus).toContain('color: var(--primary-ink)')
    const key = cssRule('.rail-key {')
    expect(key).toContain('width: 36px')
    expect(key).toContain('height: 36px')
  })

  it('三键是 toggle,不做开启态:没有 aria-pressed,也没有开启态样式', () => {
    expect(template).not.toContain('aria-pressed')
    expect(style).not.toMatch(/aria-pressed|\.is-(?:open|on|active)/)
  })

  it('上传键带 uploading 入参:上传进行中是原生 disabled(右键菜单「上传」条目同款), hover 也不再提亮', () => {
    // 实拍登记:上传进行中再点一次会唤起第二个文件对话框,那个文件被
    // onUploadChange 的在途守卫静默丢弃——入口本身要禁掉。
    const props = railSource.match(/defineProps<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
    expect(props).toMatch(/\buploading: boolean/)
    const upload = buttonTags()[3] ?? ''
    expect(attr(upload, 'aria-label')).toBe('上传')
    expect(upload).toContain(':disabled="uploading"')
    const disabled = cssRule('.rail-key:disabled {')
    expect(disabled).toContain('opacity: 0.4')
    expect(disabled).toContain('cursor: not-allowed')
    // 提亮只在可用时发生:禁用态不响应 hover。
    expect(cssRule('.rail-key:hover:not(:disabled) {')).toContain('background: var(--wash-soft)')
    expect(style).not.toMatch(/\n\.rail-key:hover \{/)
  })

  it('白圆「+」带主按钮微动效:hover 上步 1px、按下回沉 0.985,时长走 150 / 90 两档 token,只在真指针环境生效', () => {
    // transform 的过渡必须挂在按钮基形上:transition 是简写,写进 .rail-plus
    // (0,1,0)会被 .tool-rail button(0,1,1)的那条 transition 整体压掉。
    expect(cssRule('.tool-rail button {')).toContain('transform var(--dur-fast) var(--ease)')
    const press = cssRule('.rail-plus:active:not(:disabled) {')
    expect(press).toContain('transform: translateY(0) scale(0.985)')
    expect(press).toContain('transition-duration: var(--dur-press)')
    // 位移只在真指针环境的 @media 里:触屏不表演。
    const media = style.slice(style.lastIndexOf('@media (hover: hover) and (pointer: fine) {'))
    expect(media).toContain('.rail-plus:hover:not(:disabled) {')
    expect(media).toContain('transform: translateY(-1px)')
    expect(media).toContain('.rail-plus:active:not(:disabled) {')
    expect(style.slice(0, style.indexOf('@media (hover: hover)'))).not.toContain('translateY(-1px)')
    // 组件不自造时长与缓动。
    expect(style).not.toMatch(/(?:transition|animation)(?:-duration)?:[^;]*\d+m?s\b/)
  })
})
