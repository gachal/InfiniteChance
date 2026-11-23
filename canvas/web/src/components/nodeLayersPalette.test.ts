// 95 号票(画布中性化:配色去蓝 + 白主操作)节点卡与全屏层的行为边界钉。
// 组件无挂载测试,按 GroupNode.test.ts / GenerationComposer.panel.test.ts 的
// 源码断言范式读 <style> 块钉规则 —— tsc/构建过 ≠ 样式存在。只钉行为边界,
// 不逐行钉换色:逐行换色以票的附表为准,全仓库的 accent 清点由收口环节的
// 树级钉承担。改这些边界必须连本钉同改。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

/** 读组件源码的 <style> 块:钉的是规则,模板与脚本里的同名字串不算数。 */
function styleOf(path: string): string {
  const source = readFileSync(fileURLToPath(new URL(path, import.meta.url)), 'utf8')
  const start = source.indexOf('<style')
  expect(start, `组件没有 <style> 块:${path}`).toBeGreaterThan(-1)
  return source.slice(start, source.indexOf('</style>', start))
}

/** 摘顶层 CSS 规则段(行首选择器到第一个 `}`):行首锚定,避开注释与
 * 复合选择器里的同名字串。 */
function cssRule(style: string, selector: string): string {
  const start = style.indexOf(`\n${selector} {`)
  expect(start, `规则不存在:${selector}`).toBeGreaterThan(-1)
  return style.slice(start, style.indexOf('}', start))
}

/** 行首选择器的出现次数(查重复规则用)。 */
function ruleCount(style: string, selector: string): number {
  return style.split(`\n${selector} {`).length - 1
}

/** [源码路径, 同卡是否有 `.action:hover:not(:disabled)` 白字规则]。全景
 * 节点有这条规则且权重高于 `.action.primary`,悬停态须把字色钉回墨色;
 * 另两卡没有竞争规则,不需要。 */
const PRIMARY_ACTIONS: Array<[string, boolean]> = [
  ['./nodes/AudioNode.vue', false],
  ['./nodes/VoiceNode.vue', false],
  ['./nodes/PanoramaNode.vue', true],
]

describe('主操作面 = 白底墨字(95 号票:--primary 一族由 style.css 定义)', () => {
  const PRIMARY_HOVER = '.action.primary:hover:not(:disabled)'

  describe.each(PRIMARY_ACTIONS)('%s 的 .action.primary', (path, hasPlainHover) => {
    const style = styleOf(path)

    it('底走 --primary、字走 --primary-ink,不再借工作灯蓝', () => {
      const rule = cssRule(style, '.action.primary')
      expect(rule.includes('background: var(--primary)')).toBe(true)
      expect(rule.includes('color: var(--primary-ink)')).toBe(true)
      expect(rule.includes('--accent')).toBe(false)
    })

    it('悬停底走 --primary-hover;字色钉回墨色仅在有白字竞争规则时声明', () => {
      const rule = cssRule(style, PRIMARY_HOVER)
      expect(rule.includes('background: var(--primary-hover)')).toBe(true)
      expect(rule.includes('color: var(--primary-ink)')).toBe(hasPlainHover)
    })

    it('悬停规则只有一条(裁决 #16:全景节点的重复规则已并)', () => {
      expect(ruleCount(style, PRIMARY_HOVER)).toBe(1)
    })
  })

  it('Agent 节点「生成」键:只换色不改形,仍无悬停规则', () => {
    const style = styleOf('./nodes/AgentNode.vue')
    const rule = cssRule(style, '.generate')
    expect(rule.includes('background: var(--primary)')).toBe(true)
    expect(rule.includes('color: var(--primary-ink)')).toBe(true)
    expect(rule.includes('--accent')).toBe(false)
    expect(ruleCount(style, '.generate:hover')).toBe(0)
  })
})

describe('次要按钮 = 同底 + 控件描边的 8px 方块,悬停升档(95 号票)', () => {
  it('灯箱动作钮(截帧 / 下载 / 关闭):8px 圆角 + --line-control 描边,悬停升 --line-action', () => {
    const style = styleOf('./MediaLightbox.vue')
    const rule = cssRule(style, '.action')
    expect(rule.includes('border-radius: var(--r-md)')).toBe(true)
    expect(rule.includes('border: 1px solid var(--line-control)')).toBe(true)
    expect(cssRule(style, '.action:hover').includes('border-color: var(--line-action)')).toBe(true)
  })

  it('帮助浮层关闭钮:圆角已是 8px,悬停描边补升 --line-action', () => {
    const style = styleOf('./CanvasHelpModal.vue')
    expect(cssRule(style, '.help-close').includes('border-radius: var(--r-md)')).toBe(true)
    expect(cssRule(style, '.help-close').includes('border: 1px solid var(--line-control)')).toBe(true)
    expect(cssRule(style, '.help-close:hover').includes('border-color: var(--line-action)')).toBe(true)
  })

  it('全景查看层动作钮(返回 / 关闭 / 截图):8px 圆角 + --line-control 描边,悬停升 --line-action', () => {
    const style = styleOf('./PanoramaViewer.vue')
    const rule = cssRule(style, '.viewer-btn')
    expect(rule.includes('border-radius: var(--r-md)')).toBe(true)
    expect(rule.includes('border: 1px solid var(--line-control)')).toBe(true)
    expect(cssRule(style, '.viewer-btn:hover').includes('border-color: var(--line-action)')).toBe(true)
    // 取景比例下拉是输入件:1px 描边照旧,不在次要按钮的收形范围内。
    expect(cssRule(style, '.viewer-ratio select').includes('border: 1px solid var(--line-control)')).toBe(true)
  })
})

describe('失败态的绯描边是活的(DESIGN.md 无边框协议的豁免档:绯红语义提示描边)', () => {
  it('全景节点参考图 chip 的 broken 态:基形照协议无描边,变体整条自带 1px 绯描边', () => {
    // 参考图加载失败的错误态。基形 .chip 写了 border: none(90 号票卡内控件
    // 填充代描边),变体只写 border-color 会是死声明——描边归变体整条自带。
    const style = styleOf('./nodes/PanoramaNode.vue')
    expect(cssRule(style, '.chip').includes('border: none;')).toBe(true)
    expect(cssRule(style, '.chip.broken').includes('border: 1px solid rgba(var(--danger-rgb), 0.4);')).toBe(true)
  })
})

describe('编辑层顶栏「返回」钮:悬停描边压过同栏的类型色钮(95 号票)', () => {
  // 同栏其它钮悬停走各自编辑层的类型色 0.6。返回钮换白后只升 --line-action
  // (0.28)就比它们淡——层级与换色前(工作灯蓝 0.7)相反,所以升到选中档。
  it.each([
    ['./StoryboardEditorLayer.vue'],
    ['./PrevizEditorLayer.vue'],
    ['./ScriptEditorLayer.vue'],
    ['./NameEditorLayer.vue'],
  ])('%s:.bar .back:hover 升 --line-selected', (path) => {
    const rule = cssRule(styleOf(path), '.bar .back:hover')
    expect(rule.includes('border-color: var(--line-selected);')).toBe(true)
  })
})

describe('选中态的底纹取激活档(95 号票裁决 §二:选中 / 开启态用 --wash-active)', () => {
  it('角色卡变体 tab 选中:底走 --wash-active,描边 --line-action,字主文字色', () => {
    // 实现时照附表落成了 --wash-fill(常规档);裁决写明选中 / 开启态取激活档,
    // 且表与裁决冲突以裁决为准(95/97 号票评审修复轮改回)。
    const rule = cssRule(styleOf('./nodes/CharacterNode.vue'), '.variant-tabs button.on')
    expect(rule.includes('background: var(--wash-active);')).toBe(true)
    expect(rule.includes('border-color: var(--line-action);')).toBe(true)
    expect(rule.includes('color: var(--text-primary);')).toBe(true)
  })
})

describe('工作灯蓝只留给运行态(95 号票)', () => {
  const style = styleOf('./nodes/AnalysisNode.vue')

  it('分析节点运行态描边与「分析中」胶囊字仍是工作灯蓝 —— 换色时不要顺手清掉', () => {
    const working = cssRule(style, ".node[data-state='working']")
    expect(working.includes('border-color: rgba(var(--accent-rgb), 0.85)')).toBe(true)
    expect(cssRule(style, '.placeholder .pill').includes('color: var(--accent)')).toBe(true)
  })
})

describe('chip 圆角:文字 chip 胶囊,带缩略图的保留 8px(95 号票裁决 #15)', () => {
  it.each([
    ['./nodes/AgentNode.vue', '.chip'],
    ['./nodes/AgentNode.vue', '.chip-target'],
    ['./nodes/AudioNode.vue', '.chip'],
    ['./nodes/VoiceNode.vue', '.chip'],
  ])('%s 的 %s 是文字 chip:胶囊', (path, selector) => {
    expect(cssRule(styleOf(path), selector).includes('border-radius: var(--r-pill)')).toBe(true)
  })

  // 8px 的例外以「里面装着缩略图」为前提:拍成胶囊会把方图衬得很怪。
  it.each([
    ['./nodes/AgentNode.vue', '.media-chip', '.media-chip img'],
    ['./nodes/PanoramaNode.vue', '.chip', '.chip img'],
  ])('%s 的 %s 内含缩略图(%s 在场):保留 8px', (path, selector, thumb) => {
    const style = styleOf(path)
    expect(ruleCount(style, thumb)).toBe(1)
    expect(cssRule(style, selector).includes('border-radius: var(--r-md)')).toBe(true)
  })
})
