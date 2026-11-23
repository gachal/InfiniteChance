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

/** `--accent` 一族的登记出处(相对 canvas/web)。95 号票起工作灯蓝只在干活时
 * 亮,所以除 :root 定义与右键菜单的类型色外,在册的都是运行态。 */
const ACCENT_FILES: ReadonlySet<string> = new Set([
  // :root 的两条定义 + 节点卡运行态描边与呼吸胶囊(全局共享段)
  'src/style.css',
  // 分析节点运行态描边与「分析中」胶囊字
  'src/components/nodes/AnalysisNode.vue',
  // 生成记录里排队 / 运行中的状态字
  'src/components/GenerationRecordsPanel.vue',
  // 顶栏在途任务数
  'src/components/editor/CanvasTopbar.vue',
  // 右键菜单 .tone-accent:13 tone 之一,类型色照票不动(编排裁决 #3)
  'src/components/editor/CanvasContextMenu.vue',
  // 97 号票列表视图的在途状态角标,运行态的同款呈现——文件在并行分支上,
  // 合并后会进来
  'src/components/editor/CanvasListView.vue',
])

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

describe('--accent 一族只许出现在白名单文件', () => {
  it('有 --accent / --accent-rgb 的文件 ⊆ 在册清单(95 号票:工作灯蓝只在干活时亮)', () => {
    expect(outsideWhitelist(/--accent/, ACCENT_FILES)).toEqual([])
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
