// 95 号票:画布 chrome 去蓝的回验钉(readFileSync 范式,组件无挂载测试,
// GenerationComposer.panel.test.ts 同款)。范围是画布 chrome 这一组文件 ——
// 95 号票按分区实现时 B2 分区的文件集(三个分区已合并,这里按文件集保留:
// 钉到声明级,比整棵树的回归钉细)。整棵树的收口在 src/style.palette.test.ts。
// 期望值取自票面与编排裁决,不从代码反推。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

/** 画布 chrome 的源文件(相对 canvas/web/src;95 号票 B2 分区的文件集,
 * 分区已合并);测试文件不在其列。 */
const OWNED = [
  'components/GenerationComposer.vue',
  'components/AssetPanel.vue',
  'components/AssetPicker.vue',
  'components/AssetDrawer.vue',
  'components/AssistantPanel.vue',
  'components/AgentHistoryPanel.vue',
  'components/GenerationRecordsPanel.vue',
  'components/editor/CanvasContextMenu.vue',
  'components/editor/CanvasTopbar.vue',
  'components/editor/EditorAlerts.vue',
  'components/editor/EditorToast.vue',
  'views/CanvasEditorView.vue',
]

function readOwn(): Record<string, string> {
  return Object.fromEntries(
    OWNED.map((file) => [
      file,
      readFileSync(fileURLToPath(new URL(`../${file}`, import.meta.url)), 'utf8'),
    ]),
  )
}

/** 逐文件列出含任一关键词的行(「文件:行号 去缩进原文」),空数组 = 清零。 */
function linesWith(sources: Record<string, string>, keywords: string[]): string[] {
  const hits: string[] = []
  for (const [file, src] of Object.entries(sources)) {
    src.split('\n').forEach((line, i) => {
      if (keywords.some((k) => line.includes(k))) {
        hits.push(`${file}:${i + 1} ${line.trim()}`)
      }
    })
  }
  return hits
}

/** 列出引用某关键词的声明及其所在规则的选择器(「选择器 { 声明 }」);
   多行选择器并成一行,@media 内的规则带上外层条件;注释不算声明。 */
function declsWith(sources: Record<string, string>, keyword: string): string[] {
  const out: string[] = []
  for (const [file, raw] of Object.entries(sources)) {
    const src = raw.replace(/\/\*[\s\S]*?\*\//g, '').replace(/\/\/.*$/gm, '')
    let selector = ''
    for (const line of src.split('\n').map((l) => l.trim())) {
      if (line.endsWith('{')) {
        selector = `${selector} ${line.slice(0, -1).trim()}`.trim()
      } else if (line === '}') {
        selector = ''
      } else if (line.endsWith(',')) {
        selector = line
      } else if (line.includes(keyword)) {
        out.push(`${file}  ${selector} { ${line.replace(/;$/, '')} }`)
      }
    }
  }
  return out
}

/** 摘 CSS 规则段(选择器到第一个 `}`),用于 scoped 样式钉
   (GenerationComposer.panel.test.ts 同款助手,测试间不互相 import)。 */
function cssRule(src: string, selector: string): string {
  const start = src.indexOf(selector)
  expect(start).toBeGreaterThan(-1)
  return src.slice(start, src.indexOf('}', start))
}

/** 列出「元素级 button 规则」(选择器以 button 结尾)里声明了 border: none 的
   选择器。scoped 编译后 `X button[data-v]` 比 `.ghost[data-v]` 多一位元素
   权重,这类规则里的 border: none 会恒胜次要按钮自己的描边 —— 95 号票前
   顶栏「← IP / 助手 / 桌宠开关」、助手面板「新建 / 删除 / 拒绝」、告警条
   「重试 / 返回列表」与危险钮的描边就是这么被压没的。 */
function buttonBaseRulesKillingBorder(src: string): string[] {
  const style = src.slice(src.indexOf('<style'))
  return [...style.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
    .filter(([, selectors, body]) =>
      selectors
        .trim()
        .split(',')
        .some((s) => /(^|\s)button\s*$/.test(s.trim()) && /border:\s*none/.test(body)),
    )
    .map(([, selectors]) => selectors.trim())
}

describe('换色回验(画布 chrome 文件集)', () => {
  it('蓝紫系退役 token 零引用:estimate-ink / indigo-soft / accent-ink / accent-soft', () => {
    const retired = ['--estimate-ink', '--indigo-soft', '--accent-ink', '--accent-soft']
    expect(linesWith(readOwn(), retired)).toEqual([])
  })

  it('工作灯蓝只剩运行态两处与右键菜单 .tone-accent 的登记例外', () => {
    // 期望取自票「运行态三类」与编排裁决 #3,不从代码抄:多一处少一处都红。
    // 95 号票起 --accent 只在干活时亮(排队/运行中的状态字、在途任务数),
    // .tone-accent 是 13 tone 的成员,照票不动。
    expect(declsWith(readOwn(), '--accent')).toEqual([
      'components/GenerationRecordsPanel.vue  .status.st-queued, .status.st-running { color: var(--accent) }',
      'components/editor/CanvasContextMenu.vue  .tone-accent { background: rgba(var(--accent-rgb), 0.2) }',
      'components/editor/CanvasContextMenu.vue  .tone-accent { color: var(--accent) }',
      'components/editor/CanvasTopbar.vue  .task-state { color: var(--accent) }',
    ])
  })

  it('素材面板「直接环视」浮层钮的底色走中性 token,不再写死蓝黑三元组', () => {
    const assetPanel = readOwn()['components/AssetPanel.vue'] ?? ''
    expect(assetPanel.includes('16, 21, 31')).toBe(false)
    const start = assetPanel.indexOf('\n.pano-view {')
    expect(start).toBeGreaterThan(-1)
    expect(assetPanel.slice(start, assetPanel.indexOf('}', start))).toContain(
      'background: rgba(var(--surface-raised-rgb), 0.72);',
    )
  })

  it('角色抽屉的音色状态徽章驳回态归失败绯(与节点卡的驳回徽章同款),不再取警报红', () => {
    // 89 号票把 Character / Voice 节点卡的驳回徽章从警报红改归失败绯;抽屉里
    // 绑定音色的这枚是 10-26 基线留下的,当时漏改 —— 两支红的混淆没清干净。
    const rule = cssRule(readOwn()['components/AssetDrawer.vue'] ?? '', '\n.voice-badge.rejected {')
    expect(rule.includes('background: rgba(var(--danger-rgb), 0.16);')).toBe(true)
    expect(rule.includes('color: var(--danger);')).toBe(true)
    expect(rule).not.toContain('--red-signal')
  })
})

describe('主操作 = 白底墨字(--primary / --primary-ink,hover --primary-hover)', () => {
  // 对话框发送键的同款钉在 GenerationComposer.panel.test.ts(连同 36px 圆形)。
  it('助手「批准应用」与发送、顶栏改名「保存」、告警条主按钮、角色抽屉主按钮(含 mini)', () => {
    const sources = readOwn()
    const primaries: Array<[file: string, base: string, hover: string]> = [
      ['components/AssistantPanel.vue', '\n.primary {', '\n.primary:hover:not(:disabled) {'],
      ['components/editor/CanvasTopbar.vue', '\n.primary {', '\n.primary:hover {'],
      ['components/editor/EditorAlerts.vue', '\n.primary {', '\n.primary:hover {'],
      ['components/AssetDrawer.vue', '\n.primary {', '\n.primary:hover:not(:disabled) {'],
      ['components/AssetDrawer.vue', '\n.mini.primary {', '\n.mini.primary:hover:not(:disabled) {'],
    ]
    for (const [file, base, hover] of primaries) {
      const src = sources[file] ?? ''
      const at = `${file} ${base}`
      expect(cssRule(src, base).includes('background: var(--primary);'), at).toBe(true)
      expect(cssRule(src, base).includes('color: var(--primary-ink);'), at).toBe(true)
      expect(cssRule(src, hover).includes('background: var(--primary-hover);'), at).toBe(true)
    }
  })
})

describe('界面件次要按钮:同底 + line-control 描边,hover 升 line-action', () => {
  it('顶栏「← IP」「助手」「收起桌宠」:描边不再被基形压掉', () => {
    const topbar = readOwn()['components/editor/CanvasTopbar.vue'] ?? ''
    expect(buttonBaseRulesKillingBorder(topbar)).toEqual([])
    expect(cssRule(topbar, '\n.ghost {').includes('border: 1px solid var(--line-control);')).toBe(true)
    expect(cssRule(topbar, '\n.ghost:hover {').includes('border-color: var(--line-action);')).toBe(true)
  })

  it('告警条「重试」「返回列表」:描边不再被基形压掉', () => {
    const alerts = readOwn()['components/editor/EditorAlerts.vue'] ?? ''
    expect(buttonBaseRulesKillingBorder(alerts)).toEqual([])
    expect(cssRule(alerts, '\n.ghost {').includes('border: 1px solid var(--line-control);')).toBe(true)
    expect(cssRule(alerts, '\n.ghost:hover {').includes('border-color: var(--line-action);')).toBe(true)
  })

  it('告警条危险钮「以我的版本覆盖」:danger 描边救活(编排裁决 #14)', () => {
    const alerts = readOwn()['components/editor/EditorAlerts.vue'] ?? ''
    expect(buttonBaseRulesKillingBorder(alerts)).toEqual([])
    expect(cssRule(alerts, '\n.danger {').includes('border: 1px solid rgba(var(--danger-rgb), 0.5);')).toBe(true)
  })

  it('助手面板「新建」「删除」「拒绝」与头部「关闭」:次要钮描边是活的', () => {
    const panel = readOwn()['components/AssistantPanel.vue'] ?? ''
    expect(buttonBaseRulesKillingBorder(panel)).toEqual([])
    expect(cssRule(panel, '\n.ghost {').includes('border: 1px solid var(--line-control);')).toBe(true)
    expect(cssRule(panel, '\n.ghost:hover:not(:disabled) {').includes('border-color: var(--line-action);')).toBe(true)
    // 关闭钮是面板头部按钮,与 ghost 同款(此前无描边)。
    expect(cssRule(panel, '\n.close {').includes('border: 1px solid var(--line-control);')).toBe(true)
    expect(cssRule(panel, '\n.close:hover {').includes('border-color: var(--line-action);')).toBe(true)
  })

  it('基形不再统一压 border:主操作与顶栏画布名各自声明 border: none,不露浏览器默认边框', () => {
    const sources = readOwn()
    const borderless: Array<[file: string, selector: string]> = [
      ['components/editor/CanvasTopbar.vue', '\n.primary {'],
      ['components/editor/CanvasTopbar.vue', '\n.title {'],
      ['components/editor/EditorAlerts.vue', '\n.primary {'],
      ['components/AssistantPanel.vue', '\n.primary {'],
    ]
    for (const [file, selector] of borderless) {
      expect(cssRule(sources[file] ?? '', selector).includes('border: none;'), `${file} ${selector}`).toBe(true)
    }
  })

  it('素材卡片动作区「下载」:描边不再被基形压掉;着色实心的「插入」自带无描边', () => {
    const panel = readOwn()['components/AssetPanel.vue'] ?? ''
    // 基形 `.actions button, .actions a` 是元素级规则(0,2,1),恒胜 `.download`
    // (0,2,0)——它不碰 border,描边归各变体自己声明。
    expect(cssRule(panel, '\n.actions button,').includes('border: none')).toBe(false)
    expect(buttonBaseRulesKillingBorder(panel)).toEqual([])
    expect(cssRule(panel, '\n.download {').includes('border: 1px solid var(--line-control);')).toBe(true)
    expect(cssRule(panel, '\n.insert {').includes('border: none;')).toBe(true)
  })
})
