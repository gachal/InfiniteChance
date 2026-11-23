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

describe('换色回验(画布 chrome 文件集)', () => {
  it('蓝紫系退役 token 零引用:estimate-ink / indigo-soft / accent-ink / accent-soft', () => {
    const retired = ['--estimate-ink', '--indigo-soft', '--accent-ink', '--accent-soft']
    expect(linesWith(readOwn(), retired)).toEqual([])
  })
})
