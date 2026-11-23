// 95 号票:画布 chrome 去蓝的回验钉(readFileSync 范式,组件无挂载测试,
// GenerationComposer.panel.test.ts 同款)。回验只看本分区(B2)的独占文件
// —— 另两分区(底座与文档 / 节点卡与全屏层)在合并前仍有蓝调残留,全仓库
// 收口由合并后的收口环节做。期望值取自票面与编排裁决,不从代码反推。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

/** 本分区独占的源文件(相对 canvas/web/src);测试文件不在其列。 */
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
})
