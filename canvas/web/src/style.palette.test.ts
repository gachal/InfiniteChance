// 95 号票收口:画布中性化的树级回归钉。三个分区(底座 / 节点卡与全屏层 /
// 画布 chrome)各自的钉只看自己的文件集;换色合并后由本钉从整棵树守住——
// 任何文件把退役 token、蓝调旧值或工作灯蓝字面量带回来都该红。
//
// 口径与票的 grep 回验一致(readFileSync 读源码,组件无挂载测试):
// - 范围 = src 下的 .vue / .ts / .css + index.html;测试文件不在其列——钉与
//   测试数据里合法地写着退役 token 名与旧值。
// - 不去注释:注释里提到也算出现(grep 同样连注释一起数),钉绿 ⟺ 回验干净。
// 期望值取自票面与编排裁决,不从代码反推。改配色必须连本钉同改。
import { readdirSync, readFileSync } from 'node:fs'
import { sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const WEB_ROOT = fileURLToPath(new URL('../', import.meta.url))

/** 会被打进产物的全部源文件(相对 canvas/web,统一 posix 分隔,按路径排序):
 * src 下的 .vue / .ts / .css,外加 index.html。测试文件不是 token 的消费者。 */
function sourceFiles(): string[] {
  const underSrc = readdirSync(`${WEB_ROOT}src`, { recursive: true })
    .map((entry) => `src/${String(entry).split(sep).join('/')}`)
    .filter((file) => /\.(vue|ts|css)$/.test(file) && !file.endsWith('.test.ts'))
    .sort()
  return ['index.html', ...underSrc]
}

const SOURCES: Array<[file: string, source: string]> = sourceFiles().map((file) => [
  file,
  readFileSync(`${WEB_ROOT}${file}`, 'utf8'),
])

/** 命中 pattern 的文件(去重,路径序)。 */
function filesMatching(pattern: RegExp): string[] {
  return [
    ...new Set(SOURCES.filter(([, source]) => pattern.test(source)).map(([file]) => file)),
  ]
}

/** 逐行列出命中 pattern 的行:「文件  去缩进的原文」,文件按路径序、行按出现序,
 * 结果稳定可比对。lowercase 只转原文不转路径——色值写法不分大小写,路径分。 */
function linesMatching(pattern: RegExp, lowercase = false): string[] {
  return SOURCES.flatMap(([file, source]) =>
    source
      .split('\n')
      .filter((line) => pattern.test(line))
      .map((line) => `${file}  ${lowercase ? line.trim().toLowerCase() : line.trim()}`),
  )
}

/** 白名单外的命中文件——子集语义(命中文件集 ⊆ 白名单),空数组 = 通过。 */
function outsideWhitelist(pattern: RegExp, allowed: ReadonlySet<string>): string[] {
  return filesMatching(pattern).filter((file) => !allowed.has(file))
}

/** `--accent` 一族的逐行登记(相对 canvas/web)。95 号票起工作灯蓝只在干活时亮:
 * 除 :root 的两条定义与右键菜单的类型色外,在册的都是运行态。按行登记而不是
 * 按文件白名单——多一行少一行、哪一行换了写法都红。条目按路径序(与
 * linesMatching 的输出同序);kind 说明该文件那几处归哪一类。 */
const ACCENT_LINES: ReadonlyArray<{ file: string; lines: readonly string[]; kind: string }> = [
  {
    file: 'src/components/GenerationRecordsPanel.vue',
    lines: ['color: var(--accent);'],
    kind: '运行态③:排队 / 运行中的状态字',
  },
  {
    file: 'src/components/editor/CanvasContextMenu.vue',
    lines: ['background: rgba(var(--accent-rgb), 0.2);', 'color: var(--accent);'],
    kind: '登记例外:.tone-accent(13 tone 之一,类型色照票不动——编排裁决 #3)',
  },
  {
    file: 'src/components/editor/CanvasTopbar.vue',
    lines: ['color: var(--accent);'],
    kind: '运行态②:顶栏在途任务数',
  },
  {
    file: 'src/components/nodes/AnalysisNode.vue',
    lines: ['border-color: rgba(var(--accent-rgb), 0.85);', 'color: var(--accent);'],
    kind: '运行态①:分析节点的运行态描边与「分析中…」胶囊字',
  },
  {
    file: 'src/style.css',
    lines: [
      '--accent: #7aa2f7;',
      '--accent-rgb: 122, 162, 247;',
      'border-color: rgba(var(--accent-rgb), 0.85);',
      'background-image: linear-gradient(rgba(var(--accent-rgb), 0.18), rgba(var(--accent-rgb), 0.18));',
      'color: var(--accent);',
    ],
    kind: ':root 定义 ×2 + 运行态①(节点卡运行态描边、运行胶囊的洗色层与字)',
  },
]

/** 白色字面量:#fff / #ffffff / rgb(a)(255, 255, 255, …) / 色名 white。色名两侧
 * 不接单词字符或连字符——white-space 这类属性名里的 white 不是色值。 */
const WHITE_LITERAL = /#fff\b|#ffffff\b|rgba?\(\s*255\s*,\s*255\s*,\s*255\b|(?<![\w-])white(?![\w-])/i

const styleCss = SOURCES.find(([file]) => file === 'src/style.css')?.[1] ?? ''

/** style.css 里 :root 之外的正文:token 定义处可以写白,正文一律引用。 */
function styleOutsideRoot(): string {
  const start = styleCss.indexOf(':root {')
  const end = styleCss.indexOf('\n}', start)
  expect(start).toBeGreaterThan(-1)
  expect(end).toBeGreaterThan(start)
  return styleCss.slice(0, start) + styleCss.slice(end)
}

/** 整棵树里 :root 之外的白字面量命中行(「文件  去缩进的原文」):style.css
 * 只看 :root 块之外,其余文件看全文(含注释,口径同 grep 回验)。 */
function whiteLinesOutsideRoot(): string[] {
  return SOURCES.flatMap(([file, source]) => {
    const text = file === 'src/style.css' ? styleOutsideRoot() : source
    return text
      .split('\n')
      .filter((line) => WHITE_LITERAL.test(line))
      .map((line) => `${file}  ${line.trim()}`)
  })
}

describe('白色字面量只许出现在 :root', () => {
  it('整棵树只剩六处在册存量,其余一律走 token', () => {
    // 在册存量 = 95 号票换白之前就有的,不在评审修复清单内、也不属于三张票的
    // 改动面,去留待编排裁决:IP 封面回落字(IpListView / IpDetailView,压在企划
    // 渐变上)、组框调色板的色块描边(GroupNode)、桌宠缺省形象的高光(CanvasPet,
    // 形象不是界面)。收掉一处就从这里删一行;新增任何一处都红。
    expect(whiteLinesOutsideRoot()).toEqual([
      'src/components/CanvasPet.vue  inset 4px 6px 10px rgba(255, 255, 255, 0.28),',
      'src/components/nodes/GroupNode.vue  border: 1px solid rgba(255, 255, 255, 0.35);',
      'src/components/nodes/GroupNode.vue  border-color: rgba(255, 255, 255, 0.8);',
      'src/views/IpDetailView.vue  color: rgba(255, 255, 255, 0.82);',
      'src/views/IpDetailView.vue  color: rgba(255, 255, 255, 0.82);',
      'src/views/IpListView.vue  color: rgba(255, 255, 255, 0.82);',
    ])
  })
})

/** 组件样式里画出来的焦点环:值不是 none 的 outline 声明(按行匹配)。否定前瞻
 * 紧跟冒号——写成「先吃空格再前瞻」会被空格的回绕绕过去。 */
const DRAWN_OUTLINE = /^[ \t]*outline:(?![ \t]*none[ \t]*;)[ \t]*[^;]+;/

describe('焦点环只有全局一处(DESIGN.md:组件不再自写 focus 样式)', () => {
  it('style.css 之外没有任何组件自己画 outline——只许 outline: none 把全局环压掉、改用描边表焦点', () => {
    // 输入件「压掉全局环、描边转 --line-selected」是登记过的豁免;自己调一支
    // 更柔的 outline 不是(AgentNode 两处 textarea 曾这么写)。全局 :focus-visible
    // 的 2px 白环本身钉在 style.tokens.test.ts。
    const drawn = SOURCES.filter(([file]) => file !== 'src/style.css').flatMap(([file, source]) =>
      source
        .split('\n')
        .filter((line) => DRAWN_OUTLINE.test(line))
        .map((line) => `${file}  ${line.trim()}`),
    )
    expect(drawn).toEqual([])
  })
})

describe('运行态呼吸(pulse)只写一份', () => {
  it('animation: pulse 的声明整棵树只有共享配方那一条,时长与缓动取 token', () => {
    // 节点卡运行 pill(媒体族与分析节点)与列表卡状态角标同一条规则;agent-tool-pulse
    // 是另一支关键帧(工具步骤点),不在此列。
    expect(linesMatching(/animation:\s*pulse\b/)).toEqual([
      'src/style.css  animation: pulse var(--dur-pulse) var(--ease-pulse) infinite;',
    ])
  })
})

/** 问候两档字级的定义处与唯一消费者。 */
const GREETING_FILES: ReadonlySet<string> = new Set([
  'src/style.css',
  'src/components/AssistantPanel.vue',
])

describe('退役 token 零引用', () => {
  it('--estimate-ink / --indigo-soft / --bg-glow / --bg-navy-rgb / --accent-ink / --accent-soft 在整棵树不出现', () => {
    // 按前缀匹配:`--indigo-soft` 同时盖住 `--indigo-soft-rgb`,`--estimate-ink`
    // 与 `--bg-glow` 同理盖住各自的 -rgb 派生。
    const retired = [
      '--estimate-ink',
      '--indigo-soft',
      '--bg-glow',
      '--bg-navy-rgb',
      '--accent-ink',
      '--accent-soft',
    ]
    expect(linesMatching(new RegExp(retired.join('|')))).toEqual([])
  })
})

describe(':root 旧值零出现(不分大小写)', () => {
  it('4 个蓝调底色、5 个蓝灰文字与 2 支退役 token 的值在整棵树清零', () => {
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
    expect(linesMatching(new RegExp(oldValues.join('|'), 'i'))).toEqual([])
  })
})

describe('--accent 一族逐行在册(95 号票:工作灯蓝只在干活时亮)', () => {
  it('整棵树的命中行与登记逐行相等:11 行 = 2 条定义 + 7 处运行态 + .tone-accent 2 处登记例外', () => {
    // 列表视图的在途角标自评审修复起取全局共享配方 .run-pill,组件里不再出现
    // --accent;运行胶囊的洗色层与字只在 style.css 的那一份配方里。
    expect(linesMatching(/--accent/)).toEqual(
      ACCENT_LINES.flatMap((entry) => entry.lines.map((line) => `${entry.file}  ${line}`)),
    )
  })

  it.each(ACCENT_LINES.map((entry) => [entry.file, entry.lines.length, entry.kind] as const))(
    '%s:%i 行 —— %s',
    (file) => {
      const source = SOURCES.find(([name]) => name === file)?.[1] ?? ''
      expect(source.split('\n').filter((line) => line.includes('--accent')).length).toBe(
        ACCENT_LINES.find((entry) => entry.file === file)?.lines.length,
      )
    },
  )
})

describe('警报红只作类型色板成员(--red-signal 逐行在册)', () => {
  it('整棵树的命中行 = :root 两条定义 + 组框调色板 1 行 + 右键菜单 .tone-red 2 行;驳回与告警都不取它', () => {
    // 89 号票起节点卡身份退役,驳回与告警一律走失败绯(DESIGN.md「混用两支红」)。
    // 角色抽屉里绑定音色的驳回徽章曾是最后一处例外(10-26 基线遗留,评审修复
    // 轮改归失败绯)——多出一行,就是又有谁把它当告警色借走了。
    expect(linesMatching(/--red-signal/)).toEqual([
      'src/components/editor/CanvasContextMenu.vue  background: rgba(var(--red-signal-rgb), 0.16);',
      'src/components/editor/CanvasContextMenu.vue  color: var(--red-signal);',
      'src/components/nodes/GroupNode.vue  --tone-rgb: var(--red-signal-rgb);',
      'src/style.css  --red-signal: #f87171;',
      'src/style.css  --red-signal-rgb: 248, 113, 113;',
    ])
  })
})

describe('问候标题字级只给助手首屏', () => {
  it('--fs-greeting / --fs-greeting-hi 的引用文件 ⊆ { style.css, AssistantPanel.vue }', () => {
    // 前缀匹配:`--fs-greeting` 盖住 `--fs-greeting-hi`。
    expect(outsideWhitelist(/--fs-greeting/, GREETING_FILES)).toEqual([])
  })
})

describe('工作灯蓝的字面量不外流', () => {
  it('#7aa2f7 / 122, 162, 247 只许出现在 :root 的两条定义与小地图 Agent 类型色', () => {
    // 用色一律走 var(--accent-rgb),写死字面量等于绕过 token。裸的 7aa2f7 也算
    // (3D 舞台的 0x 写法),两侧不接十六进制位——不误伤更长的哈希串。
    expect(linesMatching(/(?<![0-9a-f])7aa2f7(?![0-9a-f])|122,\s*162,\s*247/i, true)).toEqual(
      [
        'src/style.css  --accent: #7aa2f7;',
        'src/style.css  --accent-rgb: 122, 162, 247;',
        "src/views/CanvasEditorView.vue  return '#7aa2f7'",
      ],
    )
  })
})
