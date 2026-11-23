// 96 号票接线切片的源码钉(readFileSync 范式,视图无挂载测试,
// editorPassthrough.test.ts / CanvasChrome.neutral.test.ts 同款)。钉的是「接没
// 接上」:右键菜单的外部锚点入口、工具岛与视图胶囊条挂进画布区且事件名与视图
// 处理函数逐一对应、缩放与小地图的接线、撤除件的零残留。组件内部结构与纯函数
// 行为面各在 ToolRail.test.ts / ViewDock.test.ts / viewDock.test.ts。
import { readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

function read(rel: string): string {
  return readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8')
}

const viewSource = read('./CanvasEditorView.vue')
/** 根模板,先剥掉 HTML 注释:最外层 <template> 到最后一个 </template>(节点插槽
 * 是内层 template)。注释里会提到组件名,钉标签不能被它干扰。 */
const markup = viewSource
  .slice(viewSource.indexOf('<template>'), viewSource.lastIndexOf('</template>'))
  .replace(/<!--[\s\S]*?-->/g, '')
const script = viewSource.slice(0, viewSource.indexOf('</script>'))

/** 视图自 viewDock 导入的名字(那条 import 是多行的)。 */
const viewDockImports = (() => {
  const end = script.indexOf("} from '../viewDock'")
  expect(end, '缺 viewDock 的 import').toBeGreaterThan(-1)
  const statement = script.slice(script.lastIndexOf('import {', end), end)
  return [...statement.matchAll(/^\s*(\w+),$/gm)].map((m) => m[1] ?? '')
})()

/** 摘一个顶层函数的源码段(到第一个零列闭括号),断言按函数 scoped。 */
function fnSource(name: string): string {
  const start = script.indexOf(`function ${name}(`)
  expect(start, `缺函数 ${name}`).toBeGreaterThan(-1)
  return script.slice(start, script.indexOf('\n}', start))
}

/** 摘 vue-flow 钩子调用的内联回调体:`onXxx((event) => { … })`,到零列 `})`。 */
function hookBody(name: string): string {
  const start = script.indexOf(`${name}((`)
  expect(start, `缺钩子 ${name}`).toBeGreaterThan(-1)
  return script.slice(start, script.indexOf('\n})', start))
}

/** 模板里某个组件(恰好挂载一次)的开标签。 */
function openTag(name: string): string {
  const tags = [...markup.matchAll(new RegExp(`<${name}\\b[^>]*>`, 'g'))].map((m) => m[0])
  expect(tags, `${name} 的挂载数`).toHaveLength(1)
  return tags[0] ?? ''
}

/** 开标签上的静态属性与绑定(:x / @x / v-x),取不到动态值之外的信息。 */
function attrs(tag: string): Record<string, string> {
  return Object.fromEntries([...tag.matchAll(/([:@#][\w.:-]+|v-[\w:.-]+)="([^"]*)"/g)].map((m) => [m[1] ?? '', m[2] ?? '']))
}

/** 组件 defineEmits 里声明的事件名(模板监听写 kebab-case,这里取驼峰原名)。 */
function declaredEmits(source: string): string[] {
  const block = source.match(/defineEmits<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
  return [...block.matchAll(/^\s+'?([\w:]+)'?: \[/gm)].map((m) => m[1] ?? '')
}

const kebabToCamel = (name: string): string => name.replace(/-([a-z])/g, (_, c: string) => c.toUpperCase())

/** 开标签上的事件接线:{ emit 名(驼峰): 处理表达式 }。 */
function listeners(tag: string): Record<string, string> {
  return Object.fromEntries(
    Object.entries(attrs(tag))
      .filter(([name]) => name.startsWith('@'))
      .map(([name, handler]) => [kebabToCamel(name.slice(1)), handler]),
  )
}

const toolRailSource = read('../components/editor/ToolRail.vue')

describe('工具岛挂进画布区(96 号票)', () => {
  it('挂在 .canvas-wrap 内、</VueFlow> 之后(与 <VueFlow> 同级)、生成对话框之前,只挂一次', () => {
    const rail = markup.indexOf('<ToolRail')
    expect(markup.indexOf('class="canvas-wrap"')).toBeLessThan(rail)
    // 与 <VueFlow> 同级:不在它的插槽里(插槽内容渲染在 .vue-flow 的层叠上下文内,
    // 会被画布内容压住)。
    expect(rail).toBeGreaterThan(markup.lastIndexOf('</VueFlow>'))
    // 同档 --z-canvas-float 时源序在后者在上面:放在生成对话框之前 = 对话框在上。
    expect(rail).toBeLessThan(markup.indexOf('<GenerationComposer'))
    // 上传隐藏 input 是画布区的最后一个子节点:排在它之前即在画布区之内。
    expect(rail).toBeLessThan(markup.indexOf('ref="uploadInputEl"'))
  })

  it('四个事件逐一接上:组件声明的每个 emit 都有处理函数,不多不少', () => {
    expect(Object.keys(listeners(openTag('ToolRail'))).sort()).toEqual(declaredEmits(toolRailSource).sort())
  })

  it('「+」开同一份菜单;三键是右键菜单「面板」段的同一批处理函数,不另写开关', () => {
    expect(listeners(openTag('ToolRail'))).toEqual({
      plus: 'onToolRailPlus',
      toggleAssets: 'toggleAssetPanel',
      toggleRecords: 'toggleRecordsPanel',
      upload: 'triggerUpload',
    })
    // 同一批 = 菜单分发里调的就是这三个标识符(右缘面板互斥纪律随之照旧)。
    const dispatch = fnSource('onContextMenuSelect')
    for (const [kind, handler] of [
      ['toggle-asset', 'toggleAssetPanel'],
      ['toggle-records', 'toggleRecordsPanel'],
      ['upload', 'triggerUpload'],
    ] as const) {
      expect(dispatch).toContain(`if (c.kind === '${kind}') {`)
      expect(dispatch).toContain(`${handler}()`)
    }
  })

  it('上传键直接唤起住在视图持久层的隐藏 file input(同步调用,仍在同一次用户手势内)', () => {
    expect(fnSource('triggerUpload')).toContain('uploadInputEl.value?.click()')
    expect([...markup.matchAll(/ref="uploadInputEl"/g)]).toHaveLength(1)
  })

  it('上传进行中上传键禁用:工具岛接的是右键菜单「上传」条目用的同一个 uploading 状态', () => {
    // 实拍登记:右键菜单那条在上传中禁用,工具岛这条不禁 —— 第二个文件会被
    // onUploadChange 的在途守卫静默丢弃。两个入口读同一个状态。
    expect(bindings(openTag('ToolRail'))).toEqual({ uploading: 'uploading' })
    expect(openTag('CanvasContextMenu')).toContain(':uploading="uploading"')
    // 组件声明的每个 prop 都有绑定,不多不少。
    expect(Object.keys(bindings(openTag('ToolRail'))).sort()).toEqual(
      declaredProps(toolRailSource).map(camelToKebab).sort(),
    )
  })

  it('加载遮罩在时不渲染:遮罩本就挡住画布,岛不浮到它上面去', () => {
    // 97 号票起条件是「!loading 且不在列表视图」的合取,这里只钉加载守卫在前。
    expect(openTag('ToolRail')).toMatch(/v-if="!loading(?:\s|")/)
  })
})

const viewDockSource = read('../components/editor/ViewDock.vue')

/** 组件 defineProps 里声明的 prop 名。 */
function declaredProps(source: string): string[] {
  const block = source.match(/defineProps<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
  return [...block.matchAll(/^\s*(\w+): /gm)].map((m) => m[1] ?? '')
}

const camelToKebab = (name: string): string => name.replace(/([a-z0-9])([A-Z])/g, '$1-$2').toLowerCase()

/** 开标签上的属性绑定(不含事件):{ 名(kebab): 表达式 }。 */
function bindings(tag: string): Record<string, string> {
  return Object.fromEntries(
    Object.entries(attrs(tag))
      .filter(([name]) => name.startsWith(':'))
      .map(([name, value]) => [name.slice(1), value]),
  )
}

describe('视图胶囊条挂进画布区(96 号票)', () => {
  it('挂在 .canvas-wrap 内、</VueFlow> 之后、生成对话框之前,只挂一次;加载遮罩在时不渲染', () => {
    const dock = markup.indexOf('<ViewDock')
    expect(markup.indexOf('class="canvas-wrap"')).toBeLessThan(dock)
    expect(dock).toBeGreaterThan(markup.lastIndexOf('</VueFlow>'))
    expect(dock).toBeLessThan(markup.indexOf('<GenerationComposer'))
    expect(dock).toBeLessThan(markup.indexOf('ref="uploadInputEl"'))
    // 97 号票起条件是「!loading 且不在列表视图」的合取,这里只钉加载守卫在前。
    expect(openTag('ViewDock')).toMatch(/v-if="!loading(?:\s|")/)
  })

  it('组件声明的每个 prop 与 emit 都有对应绑定,不多不少', () => {
    const tag = openTag('ViewDock')
    expect(Object.keys(bindings(tag)).sort()).toEqual(declaredProps(viewDockSource).map(camelToKebab).sort())
    expect(Object.keys(listeners(tag)).sort()).toEqual(declaredEmits(viewDockSource).sort())
  })

  it('接线名:缩放态取 viewport.zoom、小地图态取 minimapOpen;六个事件各接各的处理函数', () => {
    const tag = openTag('ViewDock')
    expect({ ...bindings(tag), ...listeners(tag) }).toEqual({
      zoom: 'viewport.zoom',
      'minimap-open': 'minimapOpen',
      fit: 'fitToView',
      zoomOut: 'onZoomOut',
      zoomIn: 'onZoomIn',
      'update:zoom': 'onDockZoom',
      toggleMinimap: 'toggleMinimap',
      help: 'helpOpen = !helpOpen',
    })
  })
})

/** useVueFlow() 的解构清单(视图与 <VueFlow> 共用的那份 flow 状态里取用了什么)。 */
const flowDestructure = (() => {
  const end = script.indexOf('} = useVueFlow()')
  expect(end).toBeGreaterThan(-1)
  return script.slice(script.lastIndexOf('const {', end), end)
})()

describe('缩放接线(96 号票)', () => {
  it('zoomIn / zoomOut / zoomTo 自 useVueFlow() 解构', () => {
    for (const name of ['fitView', 'viewport', 'zoomIn', 'zoomOut', 'zoomTo']) {
      expect(flowDestructure, name).toMatch(new RegExp(`^\\s*${name},$`, 'm'))
    }
  })

  it('<VueFlow> 的 min/max-zoom 绑 viewDock.ts 的 ZOOM_MIN / ZOOM_MAX,不再写字面量', () => {
    const tag = openTag('VueFlow')
    expect(tag).toContain(':min-zoom="ZOOM_MIN"')
    expect(tag).toContain(':max-zoom="ZOOM_MAX"')
    expect(tag).not.toMatch(/-zoom="[\d.]+"/)
    for (const name of ['ZOOM_MIN', 'ZOOM_MAX']) {
      expect(viewDockImports, name).toContain(name)
    }
  })

  it('F 键与胶囊条回全景共用 fitToView:参数只写一份', () => {
    expect(fnSource('fitToView')).toContain('fitView({ padding: 0.2, maxZoom: 1.2, duration: 250 })')
    // 97 号票起 F 支先过列表视图守卫(守卫形状钉在
    // CanvasEditorView.listViewWiring.test.ts),这里只钉它调的是共用的 fitToView。
    expect(fnSource('onGlobalKeydown')).toMatch(/e\.key === 'f' \|\| e\.key === 'F'\) \{[\s\S]*?fitToView\(\)/)
    expect([...script.matchAll(/fitView\(\{ padding: 0\.2, maxZoom: 1\.2, duration: 250 \}\)/g)]).toHaveLength(1)
  })

  it('缩小 / 放大走 vue-flow 的 zoomOut / zoomIn(固定步进、以视口中心为锚)', () => {
    expect(fnSource('onZoomOut')).toContain('zoomOut()')
    expect(fnSource('onZoomIn')).toContain('zoomIn()')
  })

  it('滑杆:载荷已是画布倍率,直接 zoomTo,不再换算、不带 duration', () => {
    const handler = fnSource('onDockZoom')
    expect(handler).toContain('zoomTo(zoom)')
    expect(handler).not.toContain('sliderToZoom')
    expect(handler).not.toContain('duration')
    // 「载荷已是倍率」是组件侧的契约:ViewDock 的 input 先过 sliderToZoom 再上抛,
    // 视图再除一次 100 就会被钳回下限。
    expect(viewDockSource).toContain("emit('update:zoom', sliderToZoom(")
  })
})

describe('小地图改开关(96 号票)', () => {
  /** <MiniMap> 连同它外面那层定位壳:从壳的开标签起,到 <MiniMap 之前。 */
  const shell = markup.slice(markup.lastIndexOf('<div', markup.indexOf('<MiniMap')), markup.indexOf('<MiniMap'))

  it('由 v-if 开关控制、默认收起:开关态读自 loadMinimapOpen,切换即存', () => {
    // 97 号票起定位壳的条件是「minimapOpen 且不在列表视图」的合取,这里只钉
    // 开关态在前(完整条件在 CanvasEditorView.listViewWiring.test.ts)。
    expect(shell).toMatch(/v-if="minimapOpen(?:\s|")/)
    expect(script).toContain('const minimapOpen = ref(loadMinimapOpen())')
    const toggle = fnSource('toggleMinimap')
    expect(toggle).toContain('minimapOpen.value = !minimapOpen.value')
    expect(toggle).toContain('saveMinimapOpen(minimapOpen.value)')
  })

  it('开着时浮在胶囊条正上方:左缘与胶囊条齐平,底缘 = 胶囊条上缘 + 浮面间距,数值取自 viewDock.ts 常量', () => {
    expect(shell).toContain('left: `${VIEW_DOCK_LEFT}px`')
    expect(shell).toContain('bottom: `${VIEW_DOCK_BOTTOM + VIEW_DOCK_HEIGHT + CANVAS_FLOAT_GAP}px`')
    for (const name of ['VIEW_DOCK_LEFT', 'VIEW_DOCK_BOTTOM', 'VIEW_DOCK_HEIGHT', 'CANVAS_FLOAT_GAP']) {
      expect(viewDockImports, name).toContain(name)
    }
  })

  it('浮面间距不借用对话框专用的名字:viewDock.ts 里不再有 COMPOSER_AVOID_GAP(它也被小地图与胶囊条的间距用)', () => {
    // 名字要如实反映两种用法——对话框避让工具岛 / 胶囊条,以及小地图浮在
    // 胶囊条上方——否则下一个读者会以为改它只影响对话框。
    const viewDock = read('../viewDock.ts')
    expect(viewDock).toContain('export const CANVAS_FLOAT_GAP = 12')
    expect(viewDock).not.toContain('COMPOSER_AVOID_GAP')
  })

  it('定位壳清掉 vue-flow 面板自带的 15px 外边距:小地图自身的边缘才落在常量上', () => {
    const style = viewSource.slice(viewSource.indexOf('<style scoped>'))
    const start = style.indexOf('.canvas-minimap :deep(.vue-flow__panel)')
    expect(start).toBeGreaterThan(-1)
    expect(style.slice(start, style.indexOf('}', start))).toContain('margin: 0')
  })

  it('可拖、可缩放不变;面板锚在自己的左下角,配色与隐藏分组的接线照旧', () => {
    const tag = openTag('MiniMap')
    for (const attr of [
      'position="bottom-left"',
      'pannable',
      'zoomable',
      ':node-color="miniMapNodeColor"',
      ':node-class-name="miniMapNodeClassName"',
    ]) {
      expect(tag).toContain(attr)
    }
  })
})

describe('右键菜单的外部锚点(96 号票)', () => {
  it('<CanvasContextMenu> 仍只有一个挂载位,吃的是 contextMenu 这一个状态', () => {
    const tag = openTag('CanvasContextMenu')
    expect(tag).toContain('v-if="contextMenu"')
    expect(tag).toContain(':x="contextMenu.x"')
    expect(tag).toContain(':y="contextMenu.y"')
    expect(tag).toContain('@select="onContextMenuSelect"')
  })

  it('菜单位置与落点拆开:状态带 anchored 标记', () => {
    expect(script).toContain('const contextMenu = ref<{ x: number; y: number; anchored: boolean } | null>(null)')
  })

  it('画布右键与工具岛「+」调用同一个开菜单函数', () => {
    expect(hookBody('onPaneContextMenu')).toContain('openContextMenu(event.clientX, event.clientY, true)')
    expect(fnSource('onToolRailPlus')).toMatch(/\bopenContextMenu\([^\n]*,\s*false\)/)
  })

  it('画框模式进行中不弹菜单:守卫只写在开菜单函数里,两个入口同受它管', () => {
    const open = fnSource('openContextMenu')
    expect(open).toContain('if (groupDrawActive.value) {')
    expect(hookBody('onPaneContextMenu')).not.toContain('groupDrawActive')
    expect(fnSource('onToolRailPlus')).not.toContain('groupDrawActive')
  })

  it('工具岛「+」的菜单锚在岛的右侧、与「+」纵向对齐:横取按钮右缘、纵取按钮顶', () => {
    const plus = fnSource('onToolRailPlus')
    expect(plus).toContain('anchor.right + TOOL_RAIL_MENU_GAP, anchor.top')
  })

  it('add-node 分支:有落点才把菜单位置传给 addNode,没有就不传第三参', () => {
    const dispatch = fnSource('onContextMenuSelect')
    expect(dispatch).toMatch(/addNode\(c\.nodeType, c\.dataPatch, [^\n]*\banchored\b[^\n]*: undefined\)/)
    expect(dispatch).not.toContain('contextMenu.value!')
  })
})

/** canvas/web/src 下的全部源文件(测试文件不在其列:钉子里本来就要写到这些词)。 */
function sourceFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = `${dir}/${entry.name}`
    if (entry.isDirectory()) {
      return sourceFiles(path)
    }
    return /\.(?:vue|ts|css)$/.test(entry.name) && !/\.test\.ts$/.test(entry.name) ? [path] : []
  })
}
const srcFiles = sourceFiles(fileURLToPath(new URL('../', import.meta.url)))

/** src 里仍含某个词的文件清单(空数组 = 清零)。 */
function filesWith(needle: string): string[] {
  return srcFiles.filter((file) => readFileSync(file, 'utf8').includes(needle))
}

describe('右下缩放控件与交互锁退役(96 号票)', () => {
  it('canvas/web/src 里不再有 <Controls 与 @vue-flow/controls', () => {
    // 范围是整个 src 而不只视图:import、<Controls> 标签、style.css 的样式导入
    // 与 .vue-flow__controls 覆写,漏掉任何一处都算残留。
    expect(srcFiles.length).toBeGreaterThan(50)
    expect(filesWith('<Controls')).toEqual([])
    expect(filesWith('@vue-flow/controls')).toEqual([])
    expect(filesWith('vue-flow__controls')).toEqual([])
  })

  it('package.json 不再声明 @vue-flow/controls', () => {
    // 包清单在包根(本文件在 src/views/ 下,上两级)。
    const pkg = JSON.parse(read('../../package.json')) as Record<string, Record<string, string>>
    expect(pkg.dependencies).not.toHaveProperty('@vue-flow/controls')
    expect(pkg.devDependencies).not.toHaveProperty('@vue-flow/controls')
  })
})

describe('左下快捷键提示条退役(96 号票)', () => {
  it('canvas/web/src 里不再有 hintbar;视图样式里不再有 .hint 规则', () => {
    expect(filesWith('hintbar')).toEqual([])
    const viewStyle = viewSource.slice(viewSource.indexOf('<style scoped>'))
    expect(viewStyle).not.toMatch(/\n\.hint \{/)
  })

  it('删条即长回:模板里没有 <footer>,也不靠高度规则去补那一条的高度', () => {
    expect(markup).not.toMatch(/<footer\b/)
    // 画布区是 .editor 纵向 flex 里唯一的伸缩项,提示条删掉后自然长回。
    const rule = viewSource.slice(viewSource.indexOf('\n.canvas-wrap {'))
    expect(rule.slice(0, rule.indexOf('}'))).toContain('flex: 1;')
    expect(viewSource).not.toMatch(/height:\s*calc\([^)]*\d+px/)
  })
})
