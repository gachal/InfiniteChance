// 97 号票接线切片的源码钉(readFileSync 范式,视图无挂载测试,
// CanvasEditorView.wiring.test.ts(96 号票)同款)。钉的是「接没接上」:定位
// 共用同一个函数、顶栏分段与视图状态接线、整页覆盖层挂进画布区、「藏而不关」
// 逐件守卫、键盘守卫与 Esc 次序、来回切换视口不变、键位速查与实现对账。
// 组件内部结构各在 CanvasTopbar.test.ts / CanvasListView.test.ts /
// CanvasSegmented.test.ts,派生规则在 canvasList.test.ts。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

import { keysSection } from '../canvasHelp'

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

/** 摘一个顶层 const 声明的源码段(多行写法:到第一个零列闭括号),断言按声明 scoped。 */
function declSource(name: string): string {
  const start = script.indexOf(`const ${name} =`)
  expect(start, `缺声明 ${name}`).toBeGreaterThan(-1)
  return script.slice(start, script.indexOf('\n)', start) + 2)
}

/** 模板里某个组件(恰好挂载一次)的开标签。 */
function openTag(name: string): string {
  const tags = [...markup.matchAll(new RegExp(`<${name}\\b[^>]*>`, 'g'))].map((m) => m[0])
  expect(tags, `${name} 的挂载数`).toHaveLength(1)
  return tags[0] ?? ''
}

/** 开标签上的属性(静态属性与 :x / @x / v-x 绑定一律计入):{ 名: 值 }。 */
function attrs(tag: string): Record<string, string> {
  return Object.fromEntries([...tag.matchAll(/([^\s=/>"']+)="([^"]*)"/g)].map((m) => [m[1] ?? '', m[2] ?? '']))
}

const camelToKebab = (name: string): string => name.replace(/([a-z0-9])([A-Z])/g, '$1-$2').toLowerCase()
const kebabToCamel = (name: string): string => name.replace(/-([a-z])/g, (_, c: string) => c.toUpperCase())

/** 开标签上的属性绑定(不含事件):{ 名(kebab): 表达式 }。 */
function bindings(tag: string): Record<string, string> {
  return Object.fromEntries(
    Object.entries(attrs(tag))
      .filter(([name]) => name.startsWith(':'))
      .map(([name, value]) => [name.slice(1), value]),
  )
}

/** 开标签上的事件接线:{ emit 名(驼峰): 处理表达式 }。 */
function listeners(tag: string): Record<string, string> {
  return Object.fromEntries(
    Object.entries(attrs(tag))
      .filter(([name]) => name.startsWith('@'))
      .map(([name, handler]) => [kebabToCamel(name.slice(1)), handler]),
  )
}

type HelpKeyEntry = Extract<ReturnType<typeof keysSection>[number], { kind: 'keys' }>['entries'][number]

/** 组件 defineProps 里声明的 prop 名。 */
function declaredProps(source: string): string[] {
  const block = source.match(/defineProps<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
  return [...block.matchAll(/^\s*(\w+)\??: /gm)].map((m) => m[1] ?? '')
}

/** 组件 defineEmits 里声明的事件名(模板监听写 kebab-case,这里取驼峰原名)。 */
function declaredEmits(source: string): string[] {
  const block = source.match(/defineEmits<\{([\s\S]*?)\}>\(\)/)?.[1] ?? ''
  return [...block.matchAll(/^\s+'?([\w:]+)'?: \[/gm)].map((m) => m[1] ?? '')
}

const topbarSource = read('../components/editor/CanvasTopbar.vue')
const listViewSource = read('../components/editor/CanvasListView.vue')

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

describe('视图状态住视图(97 号票:不记视图状态,每次进画布默认「画布」)', () => {
  it('listView 是视图里的 ref,缺省 false', () => {
    expect(script).toContain('const listView = ref(false)')
  })

  it('只有一个写入口 setListView:全视图只有它给 listView 赋值(分段、点卡片、空态、Esc 都走它)', () => {
    const writes = [...script.matchAll(/listView\.value\s*=[^=]/g)]
    expect(writes).toHaveLength(1)
    expect(fnSource('setListView')).toContain('listView.value = next')
  })

  it('listView 不进 localStorage:视图脚本里没有任何 localStorage 写入,切视图也不调存取函数', () => {
    expect(script).not.toMatch(/localStorage\s*\.\s*(?:setItem|removeItem)\s*\(/)
    expect(script).not.toMatch(/localStorage\s*\[\s*'[^']*'\s*\]\s*=[^=]/)
    // 视图的持久化都经小模块(loadMinimapOpen / savePetCollapsed 一类):切视图
    // 这条路上不许出现任何 save*。
    expect(fnSource('setListView')).not.toMatch(/\bsave\w*\(/)
  })
})

describe('顶栏「画布 / 列表」分段接视图状态(97 号票)', () => {
  it('<CanvasTopbar> 把 listView 镜像给分段控件,分段事件接切视图的唯一入口', () => {
    const tag = openTag('CanvasTopbar')
    expect(bindings(tag)['list-view']).toBe('listView')
    expect(listeners(tag)['update:listView']).toBe('setListView')
  })

  it('顶栏声明的每个 prop 与 emit 都有对应绑定,不多不少', () => {
    const tag = openTag('CanvasTopbar')
    expect(Object.keys(bindings(tag)).sort()).toEqual(declaredProps(topbarSource).map(camelToKebab).sort())
    expect(Object.keys(listeners(tag)).sort()).toEqual(declaredEmits(topbarSource).sort())
  })
})

describe('整页列表覆盖层挂进画布区(97 号票:画布不卸载、单实例、顶栏保留)', () => {
  it('<CanvasListView v-if="listView && !loading && !loadError && !missing"> 挂在 .canvas-wrap 内、</VueFlow> 之后(与 <VueFlow> 同级),只挂一次', () => {
    const tag = openTag('CanvasListView')
    expect(tag).toContain('v-if="listView && !loading && !loadError && !missing"')
    const at = markup.indexOf('<CanvasListView')
    expect(markup.indexOf('class="canvas-wrap"')).toBeLessThan(at)
    expect(at).toBeGreaterThan(markup.lastIndexOf('</VueFlow>'))
    // 上传隐藏 input 之前 = 画布区之内。
    expect(at).toBeLessThan(markup.indexOf('ref="uploadInputEl"'))
    // 单实例由 v-if 保证:不带 :key 的 v-for 之类的多实例写法。
    expect(tag).not.toContain('v-for')
  })

  it('覆盖层根即壳:画布区是定位包含块(position: relative),覆盖层自己 absolute 铺满', () => {
    const style = viewSource.slice(viewSource.indexOf('<style scoped>'))
    const start = style.indexOf('\n.canvas-wrap {')
    expect(style.slice(start, style.indexOf('}', start))).toContain('position: relative;')
    expect(listViewSource).toContain('z-index: var(--z-editor-layer)')
  })

  it('加载完成才渲染:加载途中切到「列表」,listView 照常置位但覆盖层不出', () => {
    // 实拍登记:覆盖层在编辑层档(z 90),加载遮罩在 z 5 —— 加载途中它盖住
    // 遮罩,拿还没到的空节点数组画出一闪而过的「画布上还没有节点」。
    const condition = conditionOf(openTag('CanvasListView')) ?? ''
    expect(condition).toContain('!loading')
    // 「照常置位」= 切视图不碰加载态;加载结束后覆盖层自己出现,不需要再点一次。
    expect(fnSource('setListView')).not.toMatch(/\bloading\b/)
  })

  it('加载失败与画布缺失也不渲染:错误交给横幅列,覆盖层不把失败说成「画布上还没有节点」', () => {
    // 这两种态下节点数组同样是空的:覆盖层照常渲染就会出「画布上还没有节点」
    // +「回画布」。错误由横幅列(EditorAlerts)照常报——它常驻、在画布区之外,
    // 不受视图切换影响。
    const condition = conditionOf(openTag('CanvasListView')) ?? ''
    expect(condition).toContain('!loadError')
    expect(condition).toContain('!missing')
    const alerts = openTag('EditorAlerts')
    expect(alerts).not.toMatch(/\bv-if=|\bv-show=/)
    expect(markup.indexOf('<EditorAlerts')).toBeGreaterThan(-1)
    expect(markup.indexOf('<EditorAlerts')).toBeLessThan(markup.indexOf('class="canvas-wrap"'))
    // 重试(横幅上的按钮 → loadCanvas)成功后错误态清掉,覆盖层自己出现:
    // 切视图不碰错误态。
    expect(fnSource('setListView')).not.toMatch(/\b(?:loadError|missing)\b/)
  })

  it('组件声明的每个 prop 与 emit 都有对应绑定,不多不少', () => {
    const tag = openTag('CanvasListView')
    expect(Object.keys(bindings(tag)).sort()).toEqual(declaredProps(listViewSource).map(camelToKebab).sort())
    expect(Object.keys(listeners(tag)).sort()).toEqual(declaredEmits(listViewSource).sort())
  })

  it('接线名:节点入参 listNodes、任务状态查法 listTaskStatusOf(脚本里的具名函数,模板不写内联箭头)', () => {
    const tag = openTag('CanvasListView')
    expect(bindings(tag)).toEqual({ nodes: 'listNodes', 'task-status-of': 'listTaskStatusOf' })
    expect(tag).not.toContain('=>')
  })

  it('节点入参取图内节点数组(数组序),类型经 normalizeNodeType 归一而不是断言', () => {
    const nodes = declSource('listNodes')
    expect(nodes).toContain('flowNodes.value.map(')
    expect(nodes).toContain('type: normalizeNodeType(n.type)')
    expect(nodes).not.toContain(' as ')
  })

  it('任务状态查法读 taskSync.byNode:列表角标与节点卡同一张表', () => {
    expect(fnSource('listTaskStatusOf')).toContain('taskSync.byNode.get(nodeId)?.status')
  })

  it('事件接线:select → 回画布并定位,back → 回画布', () => {
    expect(listeners(openTag('CanvasListView'))).toEqual({
      select: 'selectFromList',
      back: 'setListView(false)',
    })
  })

  it('点卡片:先回画布,再走共用的 locateNode', () => {
    const handler = fnSource('selectFromList')
    const back = handler.indexOf('setListView(false)')
    const locate = handler.indexOf('locateNode(nodeId)')
    expect(back).toBeGreaterThan(-1)
    expect(locate).toBeGreaterThan(back)
  })
})

/** 模板里某个组件的全部开标签(挑选链这类多挂载位的组件用)。 */
function tagsOf(name: string): string[] {
  return [...markup.matchAll(new RegExp(`<${name}\\b[^>]*>`, 'g'))].map((m) => m[0])
}

/** 某个开标签上的 v-if / v-else-if 条件表达式。 */
function conditionOf(tag: string): string | undefined {
  return tag.match(/\bv-(?:if|else-if)="([^"]*)"/)?.[1]
}

describe('列表视图下不渲染:小地图 / 工具岛 / 视图胶囊条(97 号票:藏而不关)', () => {
  it('小地图的定位壳:原开关态 minimapOpen 仍在条件里,叠上 !listView', () => {
    const shell = markup.slice(markup.lastIndexOf('<div', markup.indexOf('<MiniMap')), markup.indexOf('<MiniMap'))
    expect(shell).toContain('v-if="minimapOpen && !listView"')
  })

  it('工具岛与视图胶囊条:加载遮罩守卫照旧,叠上 !listView', () => {
    expect(conditionOf(openTag('ToolRail'))).toBe('!loading && !listView')
    expect(conditionOf(openTag('ViewDock'))).toBe('!loading && !listView')
  })
})

describe('列表视图下不渲染:桌宠 / 生成对话框 / 没有在途状态的右缘面板(97 号票:藏而不关)', () => {
  // 助手面板与素材挑选链有在途状态,进列表时保留挂载、只隐藏(见下一个 describe);
  // 这几件没有,维持 v-if。
  it.each([
    ['桌宠', 'CanvasPet', '!petCollapsed && !assistantPanelOpen'],
    ['生成对话框', 'GenerationComposer', 'composerVisible'],
    ['素材面板', 'AssetPanel', 'assetPanelOpen'],
    ['生成记录面板', 'GenerationRecordsPanel', 'recordsPanelOpen'],
    ['Agent 历史面板', 'AgentHistoryPanel', 'historyNode'],
  ] as const)('%s:原开关态原样留在条件里,叠上 !listView', (_name, component, openState) => {
    expect(conditionOf(openTag(component))).toBe(`${openState} && !listView`)
    // 「不渲染」就是 v-if:这几件不许顺手改成 v-show(藏而不关只对在途状态让步)。
    expect(openTag(component)).not.toContain('v-show=')
  })

  it('藏而不关:进列表不改任何面板与挑选态的开关,回画布即恢复', () => {
    const enter = fnSource('setListView')
    expect(enter).not.toContain('closeAllSidePanels')
    expect(enter).not.toMatch(/\b(?:assetPanelOpen|recordsPanelOpen|assistantPanelOpen|composerPickerOpen)\.value = false/)
    expect(enter).not.toMatch(/\b(?:historyNodeId|pickerNodeId|levelPickerNodeId|voicePickerNodeId|coverPickerNodeId|relyricPickerNodeId|panoramaPickerNodeId)\.value = ''/)
  })

  it('全模板的 && !listView 恰好 8 处:小地图、工具岛、胶囊条、桌宠、生成对话框与三块面板', () => {
    // 助手面板与挑选链改走 v-show 后留下的就是这 8 处;多一处少一处都说明有
    // 挂载点被悄悄挪了类。
    const holders = [...markup.matchAll(/<[A-Za-z][\w.-]*\b[^>]*&& !listView[^>]*>/g)].map((m) =>
      m[0].match(/^<([\w.-]+)/)?.[1],
    )
    expect(holders).toEqual([
      'div',
      'ToolRail',
      'ViewDock',
      'CanvasPet',
      'GenerationComposer',
      'AssetPanel',
      'GenerationRecordsPanel',
      'AgentHistoryPanel',
    ])
  })
})

describe('有在途状态的浮面进列表时保留挂载、只隐藏(评审修复:藏而不关)', () => {
  const assistantSource = read('../components/AssistantPanel.vue')
  const pickerSource = read('../components/AssetPicker.vue')

  /** 组件根模板的第一个标签(v-show 要落到根元素上,根不能是 Teleport 或片段)。 */
  function templateRootTag(source: string): string {
    const open = source.indexOf('>', source.indexOf('<template>'))
    return /^<([A-Za-z][\w.-]*)/.exec(source.slice(open + 1).trimLeft())?.[1] ?? ''
  }

  it('助手面板:v-if 仍是它的开关态,叠 v-show="!listView" 只隐藏——输入草稿、在途流与待确认卡切到列表不丢', () => {
    // 这三样都住在组件自己的 ref 里(input / streaming / pending),v-if 卸载即散;
    // 且挂载即续会话(restoreSession)—— 每次回画布重挂都会再走一遍会话恢复。
    const tag = openTag('AssistantPanel')
    expect(conditionOf(tag)).toBe('assistantPanelOpen')
    expect(tag).toContain('v-show="!listView"')
    // v-show 落在根元素上:根是单个 <aside>,不是 Teleport、不是多根片段。
    expect(templateRootTag(assistantSource)).toBe('aside')
    expect(assistantSource).not.toMatch(/<teleport\b/i)
    for (const state of ['const input = ref(', 'const streaming = ref(', 'const pending = ref<']) {
      expect(assistantSource, state).toContain(state)
    }
  })

  it('素材挑选链:7 个 AssetPicker 整条包在一层 v-show="!listView" 里,分支条件回到各自的开关态', () => {
    // 多选的勾选集(checked)住在挑选器组件内存里,组件卸载即散(85 号票 A2)。
    // 一层包裹盖住整条 v-if / v-else-if 链:漏包一支在结构上不可能。
    expect(pickerSource).toContain('const checked = ref(new Map<')
    const first = markup.indexOf('<AssetPicker')
    const wrapStart = markup.lastIndexOf('<div', first)
    const wrapEnd = markup.indexOf('>', wrapStart)
    const wrapper = markup.slice(wrapStart, wrapEnd + 1)
    expect(wrapper).toContain('class="picker-chain"')
    expect(wrapper).toContain('v-show="!listView"')
    expect(wrapper).not.toMatch(/\bv-if=|\bv-else/)
    // 包裹层里只有这 7 支(都是自闭合标签),第一个 </div> 就是包裹层自己的收尾。
    const inner = markup.slice(wrapEnd + 1, markup.indexOf('</div>', wrapEnd))
    expect(inner.match(/<AssetPicker\b/g)).toHaveLength(7)
    expect(inner).not.toMatch(/<(?!\/?AssetPicker\b)[A-Za-z]/)
    expect(tagsOf('AssetPicker').map(conditionOf)).toEqual([
      'composerPickerOpen',
      'pickerNode',
      'levelPickerNode',
      'voicePickerNode',
      'coverPickerNode',
      'relyricPickerNode',
      'panoramaPickerNode',
    ])
    // 包裹层收在它之后第一个标签 = 全屏编辑层(那些层不加守卫,不能被裹进来)。
    expect(markup.slice(markup.indexOf('</div>', wrapEnd))).toMatch(/^<\/div>\s*<PrevizEditorLayer\b/)
  })

  it('全模板的 v-show="!listView" 恰好 2 处:助手面板与挑选链的包裹层', () => {
    expect(
      [...markup.matchAll(/<[A-Za-z][\w.-]*\b[^>]*v-show="!listView"[^>]*>/g)].map((m) =>
        (m[0].match(/class="([^"]*)"/) ?? [])[1] ?? m[0].match(/^<([\w.-]+)/)?.[1],
      ),
    ).toEqual(['AssistantPanel', 'picker-chain'])
  })
})

describe('进列表时取消画布区里的瞬态(97 号票,裁决 #2)', () => {
  it('右键菜单、连线态、画框态、生成对话框的参数面板:它们是临时模式,不悬在被盖住的画布上', () => {
    const enter = fnSource('setListView')
    expect(enter).toContain('closeContextMenu()')
    expect(enter).toContain('connection.cancel()')
    expect(enter).toContain('cancelGroupDraw()')
    expect(enter).toContain('composerPanelOpen.value = false')
  })

  it('只在进列表时取消:回画布不碰这些状态;帮助浮层不在取消之列(叠在列表上无妨)', () => {
    const enter = fnSource('setListView')
    const back = enter.indexOf('if (!next) {')
    expect(back).toBeGreaterThan(-1)
    for (const cancel of ['closeContextMenu()', 'connection.cancel()', 'cancelGroupDraw()', 'composerPanelOpen.value = false']) {
      expect(enter.indexOf(cancel), cancel).toBeGreaterThan(back)
    }
    expect(enter).not.toContain('helpOpen')
  })
})

/** onGlobalKeydown 里从 from 标记到 to 标记之间的源码段(含两端)。 */
function keydownSlice(from: string, to: string): string {
  const start = fnSource('onGlobalKeydown').indexOf(from)
  expect(start, `onGlobalKeydown 缺 ${from}`).toBeGreaterThan(-1)
  const end = fnSource('onGlobalKeydown').indexOf(to, start + from.length)
  expect(end, `onGlobalKeydown 在 ${from} 之后缺 ${to}`).toBeGreaterThan(-1)
  return fnSource('onGlobalKeydown').slice(start, end + to.length)
}

describe('列表视图下的键盘守卫(97 号票,裁决 #3)', () => {
  it('<VueFlow> 的删除键:列表视图下传 null(vue-flow 在 document 上监听 Backspace,会删掉被盖住的选中节点)', () => {
    expect(openTag('VueFlow')).toContain(`:delete-key-code="listView ? null : 'Backspace'"`)
  })

  it.each([
    ['⌘Z 撤销', "if (mod && (e.key === 'z' || e.key === 'Z')) {", "if (mod && (e.key === 'y' || e.key === 'Y')) {", 'undoGraph()'],
    ['⌘Y 重做', "if (mod && (e.key === 'y' || e.key === 'Y')) {", "if (mod && (e.key === 'g' || e.key === 'G')) {", 'redoGraph()'],
    ['⌘G 成组', "if (mod && (e.key === 'g' || e.key === 'G')) {", 'if (isHelpToggleKey(e)) {', 'groupSelectedNodes()'],
    ['F 回全景', "if (e.key === 'f' || e.key === 'F') {", '}', 'fitToView()'],
  ] as const)('%s:支内带 listView 守卫,守卫在动作之前', (_name, from, to, action) => {
    const branch = keydownSlice(from, to)
    const guard = branch.indexOf('listView.value')
    expect(guard, `缺 listView 守卫:${branch}`).toBeGreaterThan(-1)
    expect(branch.indexOf(action), `动作 ${action} 应在守卫之后`).toBeGreaterThan(guard)
  })

  it('⌘Z / ⌘Y / ⌘G 仍被应用吃掉:守卫在 preventDefault 之后,⌘G 不还给浏览器的「查找下一个」', () => {
    for (const [from, to] of [
      ["if (mod && (e.key === 'z' || e.key === 'Z')) {", "if (mod && (e.key === 'y' || e.key === 'Y')) {"],
      ["if (mod && (e.key === 'y' || e.key === 'Y')) {", "if (mod && (e.key === 'g' || e.key === 'G')) {"],
      ["if (mod && (e.key === 'g' || e.key === 'G')) {", 'if (isHelpToggleKey(e)) {'],
    ] as const) {
      const branch = keydownSlice(from, to)
      expect(branch.indexOf('e.preventDefault()')).toBeLessThan(branch.indexOf('listView.value'))
    }
  })

  it('「?」不带守卫:帮助浮层是纯信息,叠在列表上照常可开可收', () => {
    const help = keydownSlice('if (isHelpToggleKey(e)) {', 'if (isTypingTarget(e) || mod || e.altKey) {')
    expect(help).toContain('helpOpen.value = !helpOpen.value')
    expect(help).not.toContain('listView')
  })
})

describe('Esc 回画布(97 号票,裁决 #4:窗口栈加一支)', () => {
  const escapeBranch = (() => {
    const handler = fnSource('onGlobalKeydown')
    const start = handler.indexOf("if (e.key === 'Escape') {")
    expect(start).toBeGreaterThan(-1)
    return handler.slice(start, handler.indexOf('const mod = e.metaKey || e.ctrlKey'))
  })()

  it('位置:右键菜单、帮助之后,面板各支之前', () => {
    const list = escapeBranch.indexOf('if (listView.value) {')
    expect(list).toBeGreaterThan(-1)
    expect(list).toBeGreaterThan(escapeBranch.indexOf('if (contextMenu.value) {'))
    expect(list).toBeGreaterThan(escapeBranch.indexOf('if (helpOpen.value) {'))
    // 面板被藏起时开关态可能仍为真:第一下 Esc 不能去关一个看不见的面板。
    for (const panel of ['assetPanelOpen', 'recordsPanelOpen', 'assistantPanelOpen', 'composerPanelOpen', 'composerPickerOpen', 'pickerNodeId', 'historyNodeId']) {
      expect(list, `应在 ${panel} 支之前`).toBeLessThan(escapeBranch.indexOf(`if (${panel}.value) {`))
    }
  })

  it('列表视图下的次序:先取消顶栏改名态,再回画布;一次按键只做一件事', () => {
    const list = escapeBranch.indexOf('if (listView.value) {')
    const rename = escapeBranch.indexOf('cancelRenaming()', list)
    const back = escapeBranch.indexOf('setListView(false)', list)
    expect(rename).toBeGreaterThan(-1)
    expect(back).toBeGreaterThan(rename)
    // 改名态下第一下 Esc 只取消改名(后面紧跟 return),列表还开着。
    expect(escapeBranch.slice(rename, back)).toMatch(/cancelRenaming\(\)\) \{\n\s*return\n\s*\}/)
  })

  it('画布视图下的 Esc 次序不变:取消改名仍在它原来的位置(面板之后、画框 / 连接态之前)', () => {
    const renames = [...escapeBranch.matchAll(/cancelRenaming\(\)/g)].map((m) => m.index)
    expect(renames).toHaveLength(2)
    const original = renames[1] ?? -1
    expect(original).toBeGreaterThan(escapeBranch.indexOf('if (historyNodeId.value) {'))
    expect(original).toBeLessThan(escapeBranch.indexOf('if (groupDrawActive.value) {'))
  })
})

describe('来回切换视口不变(97 号票)', () => {
  it('切视图不调 fitView、不碰视口:视口靠 vue-flow 自己的状态原样留着', () => {
    const enter = fnSource('setListView')
    expect(enter).not.toMatch(/\b(?:fitView|fitToView|setViewport|setCenter|zoomIn|zoomOut|zoomTo)\b/)
    expect(enter).not.toMatch(/\bviewport\b/)
  })

  it('<VueFlow> 不卸载不隐藏:没有 v-if / v-show,也没有按视图切换的 class / style 绑定', () => {
    const tag = openTag('VueFlow')
    expect(tag).not.toMatch(/\bv-if=|\bv-show=|\bv-else/)
    expect(tag).not.toContain(':style')
    expect(tag).not.toContain(':class')
  })

  it('画布的尺寸规则不带显示开关:藏成 display: none 会让视口 helper 退化成空操作', () => {
    const style = viewSource.slice(viewSource.indexOf('<style scoped>'))
    expect(style).not.toMatch(/\.flow[^{]*\{[^}]*display:\s*none/)
    const start = style.indexOf('\n.flow {')
    expect(start).toBeGreaterThan(-1)
    expect(style.slice(start, style.indexOf('}', start))).toContain('height: 100%;')
  })
})

describe('被盖住的画布不接键盘焦点(97 号票:裁决 #3 的同类补丁)', () => {
  it('<VueFlow> 在列表视图下置 inert:Tab 与输入进不了被盖住的节点(WebKit 上点按钮不移焦点,焦点会留在节点里的输入框)', () => {
    expect(openTag('VueFlow')).toContain(':inert="listView"')
  })
})

describe('键位速查与实现对账(97 号票,裁决 #13)', () => {
  const keys: HelpKeyEntry[] = keysSection().flatMap((block) => (block.kind === 'keys' ? block.entries : []))

  it('帮助浮层的 Esc 条目写明列表视图,位次与窗口栈一致:帮助之后、面板之前', () => {
    const esc = keys.find((entry) => entry.keys === 'Esc')?.label ?? ''
    expect(esc).toMatch(/帮助 → 列表视图 → 面板/)
  })
})
