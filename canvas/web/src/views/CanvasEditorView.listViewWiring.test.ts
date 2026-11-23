// 97 号票接线切片的源码钉(readFileSync 范式,视图无挂载测试,
// CanvasEditorView.wiring.test.ts(96 号票)同款)。钉的是「接没接上」:定位
// 共用同一个函数、顶栏分段与视图状态接线、整页覆盖层挂进画布区、「藏而不关」
// 逐件守卫、键盘守卫与 Esc 次序。组件内部结构各在 CanvasTopbar.test.ts /
// CanvasListView.test.ts / CanvasSegmented.test.ts,派生规则在 canvasList.test.ts。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

function read(rel: string): string {
  return readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8')
}

const viewSource = read('./CanvasEditorView.vue')
/** 根模板,先剥掉 HTML 注释:最外层 <template> 到最后一个 </template>(节点插槽
 * 是内层 template)。注释里会提到组件名与条件,钉标签不能被它干扰。 */
const markup = viewSource
  .slice(viewSource.indexOf('<template>'), viewSource.lastIndexOf('</template>'))
  .replace(/<!--[\s\S]*?-->/g, '')
const script = viewSource.slice(0, viewSource.indexOf('</script>'))

/** 摘一个顶层函数的源码段(到第一个零列闭括号),断言按函数 scoped。 */
function fnSource(name: string): string {
  const start = script.indexOf(`function ${name}(`)
  expect(start, `缺函数 ${name}`).toBeGreaterThan(-1)
  return script.slice(start, script.indexOf('\n}', start))
}

describe('定位共用同一个函数(97 号票:生成记录「定位」与列表点卡片同款)', () => {
  it('locateNode 按节点 id 定位:找节点 → 清旧选区 → 唯一选中 → 收到该节点', () => {
    const locate = fnSource('locateNode')
    expect(locate).toContain('const node = findNode(nodeId)')
    expect(locate).toContain('removeSelectedNodes(getSelectedNodes.value)')
    expect(locate).toContain('addSelectedNodes([node])')
    expect(locate).toContain('void fitView({ nodes: [nodeId], padding: 1, maxZoom: 1.2, duration: 300 })')
  })

  it('生成记录「定位」转成一行转发:吃任务行、取 node_id 调 locateNode,自己不再定位', () => {
    const forward = fnSource('locateRecordTask')
    expect(forward).toContain('locateNode(task.node_id)')
    expect(forward).not.toContain('fitView(')
  })

  it('定位参数只写一份:全视图只有 locateNode 里那一次「收到单节点」的 fitView', () => {
    expect([...script.matchAll(/fitView\(\{ nodes: \[/g)]).toHaveLength(1)
    expect(fnSource('locateNode')).toContain('fitView({ nodes: [nodeId]')
  })
})
