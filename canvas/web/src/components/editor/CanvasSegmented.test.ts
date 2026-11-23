// 97 号票:胶囊分段控件的源码钉(readFileSync 范式,组件无挂载测试,
// GenerationComposer.panel.test.ts 同款)。钉接口、原生 button 与 aria-pressed
// 语义、95 号票质感 token;改结构必须连本钉同改。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(
  fileURLToPath(new URL('./CanvasSegmented.vue', import.meta.url)),
  'utf8',
)

/** 摘 CSS 规则段(选择器到第一个 `}`),用于 scoped 样式钉。 */
function cssRule(src: string, selector: string): string {
  const start = src.indexOf(selector)
  expect(start).toBeGreaterThan(-1)
  const end = src.indexOf('}', start)
  return src.slice(start, end)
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

describe('CanvasSegmented 接口(97 号票)', () => {
  it('props:options 与 modelValue;emits:update:modelValue —— 选中值住调用方,自身无状态', () => {
    expect(source.includes('options: readonly { value: T; label: string }[]')).toBe(true)
    expect(source.includes('modelValue: T')).toBe(true)
    expect(source.includes("'update:modelValue': [value: T]")).toBe(true)
  })

  it('值类型是泛型 T extends string:调用方的字符串联合经 v-model 原样往返,不退化成 string', () => {
    expect(source.includes('generic="T extends string"')).toBe(true)
  })
})

describe('CanvasSegmented 语义(97 号票)', () => {
  it('原生 button,选中态走 aria-pressed(与 modelValue 比较)', () => {
    expect(source.includes('<button')).toBe(true)
    expect(source.includes('type="button"')).toBe(true)
    expect(source.includes(':aria-pressed="option.value === modelValue"')).toBe(true)
  })

  it('容器 role=group,并转交无障碍名称', () => {
    expect(source.includes('role="group"')).toBe(true)
    expect(source.includes(':aria-label="ariaLabel"')).toBe(true)
  })

  it('点段上抛 update:modelValue(组件内不改状态)', () => {
    expect(source.includes(`@click="emit('update:modelValue', option.value)"`)).toBe(true)
  })

  it('键盘可达靠原生 button:不吞 Tab、不另写键盘处理', () => {
    expect(source.includes('tabindex="-1"')).toBe(false)
    expect(source.includes('@keydown')).toBe(false)
  })
})

describe('CanvasSegmented 质感(95 号票:浮面描边回归,选中段提亮不做白底)', () => {
  it('容器:输入面底色 + 1px line-control 外缘 + 胶囊圆角', () => {
    const rule = cssRule(source, '.segmented {')
    expect(rule.includes('border: 1px solid var(--line-control)')).toBe(true)
    expect(rule.includes('border-radius: var(--r-pill)')).toBe(true)
    expect(rule.includes('background: rgba(var(--surface-raised-rgb)')).toBe(true)
  })

  it('选中段:wash-active 提亮一档 + 白字(text-primary)', () => {
    const rule = cssRule(source, ".segmented button[aria-pressed='true'],")
    expect(rule.includes('background: var(--wash-active)')).toBe(true)
    expect(rule.includes('color: var(--text-primary)')).toBe(true)
  })

  it('不做白底实心:样式块不取主操作色', () => {
    expect(styleBlock(source).includes('--primary')).toBe(false)
  })

  it('样式块零硬编码色值', () => {
    expect(hardcodedColors(styleBlock(source))).toEqual([])
  })

  it('不引用 95 号票删除的 accent-ink / accent-soft', () => {
    expect(source.includes('--accent-ink')).toBe(false)
    expect(source.includes('--accent-soft')).toBe(false)
  })
})
