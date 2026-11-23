// 95 号票:画布中性化的 token 钉(readFileSync 读源码——style.css 没有挂载
// 测试,GenerationComposer.panel.test.ts 同款范式)。钉 :root 的换值、新增与
// 退役,以及全局协议:氛围层退役、焦点环换白、工作灯蓝只剩运行态。
// 改配色必须连本钉同改;style.css 之外的 accent 清点不在此(整棵树的逐行
// 登记在 style.palette.test.ts)。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const styleSource = readFileSync(
  fileURLToPath(new URL('./style.css', import.meta.url)),
  'utf8',
)
const indexSource = readFileSync(
  fileURLToPath(new URL('../index.html', import.meta.url)),
  'utf8',
)

/** 摘 `:root` 块——token 定义的唯一事实源。 */
function rootBlock(src: string): string {
  const start = src.indexOf(':root {')
  expect(start).toBeGreaterThan(-1)
  return src.slice(start, src.indexOf('\n}', start))
}

/** 摘 token 的定义值(`--x: value;`);未定义回 undefined。 */
function tokenValue(name: string): string | undefined {
  const match = new RegExp(`^\\s*${name}:\\s*([^;]+);`, 'm').exec(
    rootBlock(styleSource),
  )
  return match?.[1]?.trim()
}

/** 取一组 token 的定义值(小写、空白归一),用于整表比对。 */
function tokenTable(names: string[]): Record<string, string | undefined> {
  return Object.fromEntries(
    names.map((name) => [
      name,
      tokenValue(name)?.toLowerCase().replace(/\s+/g, ' '),
    ]),
  )
}

/** 把 `#rrggbb` 形的 token 值解成十进制三元组;未定义或不是六位十六进制回 undefined。 */
function rgb(name: string): number[] | undefined {
  const value = tokenValue(name)
  const match = value && /^#([0-9a-f]{6})$/i.exec(value)
  return match
    ? [0, 2, 4].map((at) => parseInt(match[1].slice(at, at + 2), 16))
    : undefined
}

/** 摘 CSS 规则体(行首选择器到第一个 `}`),用于规则级样式钉。 */
function cssRule(src: string, selector: string): string {
  const opener = new RegExp(`^${selector}\\s*\\{`, 'm').exec(src)
  if (!opener) throw new Error(`style.css 里找不到规则 ${selector}`)
  const start = opener.index + opener[0].length
  return src.slice(start, src.indexOf('}', start))
}

/** 去掉 CSS 注释——钉的是生效声明,注释里提到 token 不算用法。 */
function stripComments(src: string): string {
  return src.replace(/\/\*[\s\S]*?\*\//g, '')
}

describe('主操作 = 白底墨字(95 号票解禁纯白,主操作面用纯白)', () => {
  it('--primary 是纯白、--primary-ink 是墨色', () => {
    expect(rgb('--primary')).toEqual([255, 255, 255])
    expect(rgb('--primary-ink')?.every((channel) => channel <= 0x20)).toBe(true)
  })
})

describe('问候标题字级', () => {
  it('--fs-greeting 恰好定义一次', () => {
    expect(styleSource.match(/^\s*--fs-greeting:\s/gm)?.length).toBe(1)
  })
})

describe('95 号票新增的 token', () => {
  it('有定义且值如票', () => {
    expect(
      tokenTable([
        '--primary',
        '--primary-ink',
        '--primary-hover',
        '--line-selected',
        '--halo-selected',
        '--fs-greeting',
        '--fs-greeting-hi',
      ]),
    ).toEqual({
      '--primary': '#ffffff',
      '--primary-ink': '#111214',
      '--primary-hover': '#e2e2e2',
      '--line-selected': 'rgba(255, 255, 255, 0.72)',
      '--halo-selected': 'rgba(255, 255, 255, 0.18)',
      '--fs-greeting': '26px',
      '--fs-greeting-hi': '14px',
    })
  })
})

describe(':root 换值', () => {
  it('蓝调旧值在 style.css 与 index.html 里清零', () => {
    const oldValues = [
      '#090c14',
      '#0d1524',
      '#10162a',
      '#14284b',
      '#e8eaf2',
      '#cdd7ee',
      '#aab1c5',
      '#8b91a7',
      '#6f7690',
      '#9fb3d9',
      '#a5b4fc',
    ]
    const lowered = (styleSource + indexSource).toLowerCase()
    expect(oldValues.filter((value) => lowered.includes(value))).toEqual([])
  })

  it('中性底与文字灰阶换成票面的值', () => {
    expect(
      tokenTable([
        '--bg-deep',
        '--bg-deep-rgb',
        '--bg-navy',
        '--bg-layer',
        '--surface-card-rgb',
        '--surface-panel-rgb',
        '--surface-raised-rgb',
        '--text-primary',
        '--text-bright',
        '--text-secondary',
        '--text-muted',
        '--text-muted-rgb',
        '--text-faint',
      ]),
    ).toEqual({
      '--bg-deep': '#0f0f0f',
      '--bg-deep-rgb': '15, 15, 15',
      '--bg-navy': '#1d1d1d',
      '--bg-layer': '#141414',
      '--surface-card-rgb': '23, 23, 23',
      '--surface-panel-rgb': '29, 29, 29',
      '--surface-raised-rgb': '34, 34, 34',
      '--text-primary': '#ffffff',
      '--text-bright': '#f0f0f0',
      '--text-secondary': '#a0a0a0',
      '--text-muted': '#8a8a8a',
      '--text-muted-rgb': '138, 138, 138',
      '--text-faint': '#7d7d7d',
    })
  })
})

describe('退役 token', () => {
  it('style.css 里零出现——既无定义,也无残留用法', () => {
    const retired = [
      '--accent-ink',
      '--accent-soft',
      '--estimate-ink',
      '--indigo-soft',
      '--bg-glow',
      '--bg-navy-rgb',
    ]
    const code = stripComments(styleSource)
    expect(retired.filter((name) => code.includes(name))).toEqual([])
  })
})

describe('氛围层', () => {
  it('body 背景规则里没有径向光也没有细噪(留纯平底)', () => {
    const body = stripComments(cssRule(styleSource, 'body'))
    expect(body).not.toContain('radial-gradient')
    expect(body).not.toContain('--noise-tile')
  })

  it('--noise-tile token 保留(两支品牌 band 还在用)', () => {
    expect(rootBlock(styleSource)).toContain('--noise-tile:')
  })
})

describe('95/97 号票评审修复新增的 token', () => {
  // 95 号票换白时,全局焦点环与发送键悬停光晕落成了 :root 之外的白字面量——
  // 两个都没有现成档位(线档最高 0.72,光晕是完整阴影),各给一个语义 token。
  it('--focus-ring 是纯白,--glow-primary 是主按钮悬停的 12px 白光晕', () => {
    expect(
      tokenTable(['--focus-ring', '--glow-primary']),
    ).toEqual({
      '--focus-ring': '#ffffff',
      '--glow-primary': '0 0 12px rgba(255, 255, 255, 0.35)',
    })
  })

  it('--dur-pulse 1.4s / --ease-pulse ease-in-out:运行态呼吸的时长与缓动(组件不得自造)', () => {
    // 97 号票的列表卡角标自写过 pulse 1.4s ease-in-out;收成共享配方后这两个数
    // 只活在 :root。
    expect(tokenTable(['--dur-pulse', '--ease-pulse'])).toEqual({
      '--dur-pulse': '1.4s',
      '--ease-pulse': 'ease-in-out',
    })
  })
})

describe('全局规则', () => {
  it(':focus-visible 焦点环是 2px --focus-ring(白)、offset 2px', () => {
    const focus = stripComments(cssRule(styleSource, ':focus-visible')).replace(
      /\s+/g,
      ' ',
    )
    expect(focus).toContain('outline: 2px solid var(--focus-ring);')
    expect(focus).toContain('outline-offset: 2px;')
  })

  it('工作灯蓝只剩运行态:--accent 的出现次数 = 2 条定义 + 4 处运行态引用(防回流)', () => {
    // 四处引用 = 节点卡运行态描边 1 + 运行胶囊洗色层 2(一层平涂洗色写成
    // linear-gradient(同色, 同色),一行里出现两次)+ 运行胶囊字 1;新增交互一律
    // 走白系。按出现次数数,逐文件的行数清点在 style.palette.test.ts。
    expect(stripComments(styleSource).match(/--accent/g)?.length).toBe(6)
  })
})
