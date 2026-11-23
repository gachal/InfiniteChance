// 90 号票:生成对话框无边框重排 + 参数面板化的结构钉子(readFileSync
// 范式,组件无挂载测试,AssetPicker.multiselect.test.ts 同款)。钉三段
// 结构、无边框语义、参数面板两形态、时长滑杆×自动档、¥ 胶囊、展开两档;
// 纯逻辑行为面在 composerPanel.test.ts / useComposerPlacement.test.ts。
// 改结构必须连本钉同改;89 号票 hints 钉(GenerationComposer.hints.test.ts)
// 的提示行文案与出口不受本票影响,两钉并存。
// 95 号票:90 号票的无边框协议收窄为「面板内控件无边框」——壳体补回 1px
// 外缘、主操作换白底,两颗钉同住本文件;画布 chrome 文件集的换色回验钉在
// CanvasChrome.neutral.test.ts,整棵树的在 style.palette.test.ts。
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const composerSource = readFileSync(
  fileURLToPath(new URL('./GenerationComposer.vue', import.meta.url)),
  'utf8',
)
const viewSource = readFileSync(
  fileURLToPath(new URL('../views/CanvasEditorView.vue', import.meta.url)),
  'utf8',
)

/** 摘 const 声明段(到下一个空行),用于 computed 箭头段。 */
function declSource(src: string, name: string): string {
  const start = src.indexOf(`const ${name}`)
  expect(start).toBeGreaterThan(-1)
  const end = src.indexOf('\n\n', start)
  return src.slice(start, end)
}

/** 摘 CSS 规则段(选择器到第一个 `}`),用于 scoped 样式钉。 */
function cssRule(src: string, selector: string): string {
  const start = src.indexOf(selector)
  expect(start).toBeGreaterThan(-1)
  const end = src.indexOf('}', start)
  return src.slice(start, end)
}

describe('三段结构重排(90 号票:动作行 → 输入区 → meta 行)', () => {
  it('顶部动作行:@ 引用 / + 上传 / 库 聚左,展开 toggle 居右', () => {
    expect(composerSource.includes('class="composer-actions"')).toBe(true)
    expect(composerSource.includes('aria-label="插入 @ 引用参考"')).toBe(true)
    expect(composerSource.includes('aria-label="上传参考"')).toBe(true)
    expect(composerSource.includes('aria-label="从素材库挑选参考"')).toBe(true)
    expect(composerSource.includes('class="expand-toggle"')).toBe(true)
    expect(composerSource.includes('@click="insertAtMention"')).toBe(true)
  })

  it('@ 引用按钮复用既有浮层语义:光标处插 @ 后走 syncMention,零新触发判定', () => {
    const body = declSource(composerSource, 'insertAtMention')
    expect(body.includes("emit('update:prompt'")).toBe(true)
    expect(body.includes('syncMention()')).toBe(true)
    // 触发/键盘判定仍全在既有链路:syncMention 与 onPromptKeydown 原样在。
    expect(composerSource.includes('function syncMention')).toBe(true)
    expect(composerSource.includes('function onPromptKeydown')).toBe(true)
  })

  it('参考条收编:ref-add / ref-library 不再在条内,+ / 库 上移动作行(可用面逐字保留)', () => {
    expect(composerSource.includes('class="ref-add"')).toBe(false)
    expect(composerSource.includes('class="ref-library"')).toBe(false)
    const body = declSource(composerSource, 'addRefDisabled')
    expect(body.includes('props.uploading || !videoRefsVacant.value')).toBe(true)
    expect(body.includes('props.uploading || refsFull.value || props.disabledReason')).toBe(true)
  })

  it('大留白输入区:textarea 120/240 两档、resize 手柄移除、宽恒 560 不动', () => {
    expect(composerSource.includes('min-height: 120px')).toBe(true)
    expect(composerSource.includes('min-height: 240px')).toBe(true)
    expect(composerSource.includes('resize: vertical')).toBe(false)
    expect(composerSource.includes('width: 560px')).toBe(true)
    // 展开档挂在 composer 容器类上(placement 两态与样式档同源)。
    expect(composerSource.includes(":class=\"{ disabled: disabledReason !== '', expanded }\"")).toBe(true)
    expect(composerSource.includes('.composer.expanded textarea')).toBe(true)
  })

  it('底部 meta 行:模型下拉 + 参数摘要 + ¥ 胶囊 + 圆形发送单行收纳', () => {
    expect(composerSource.includes('class="composer-meta"')).toBe(true)
    expect(composerSource.includes('class="param-summary"')).toBe(true)
    expect(composerSource.includes('class="cost-pill"')).toBe(true)
    expect(composerSource.includes('class="send"')).toBe(true)
  })

  it('89 号票 hairline 分组退役:composer-foot 与内部 border-top 一并不在', () => {
    expect(composerSource.includes('composer-foot')).toBe(false)
    expect(composerSource.includes('border-top')).toBe(false)
    // 独立预估行退役(¥ 胶囊接棒),meta 行内不再有 estimate 段落。
    expect(composerSource.includes('class="estimate"')).toBe(false)
  })

  it('95 号票壳体外缘:对话框壳补回 1px line-control 描边,填充照旧', () => {
    expect(cssRule(composerSource, '\n.composer {').includes('border: 1px solid var(--line-control);')).toBe(true)
    expect(composerSource.includes('background: rgba(var(--surface-panel-rgb), 0.98)')).toBe(true)
    // 投影弱化为单层极淡(token 词汇表内最轻的一档),玻璃受光面退场。
    expect(composerSource.includes('box-shadow: var(--shadow-control);')).toBe(true)
    expect(composerSource.includes('--glass-highlight')).toBe(false)
    expect(composerSource.includes('--shadow-overlay')).toBe(false)
    // 发送键 89 号票 hover/active 微动效保留。
    expect(composerSource.includes('.send:hover:not(:disabled)')).toBe(true)
    expect(composerSource.includes('.send:active:not(:disabled)')).toBe(true)
  })

  it('主操作白底(95 号票):发送键 36px 圆形不改形,底与字走 primary 一族', () => {
    const send = cssRule(composerSource, '\n.send {')
    expect(send.includes('background: var(--primary);')).toBe(true)
    expect(send.includes('color: var(--primary-ink);')).toBe(true)
    expect(send.includes('border-radius: var(--r-pill);')).toBe(true)
    expect(send.includes('width: 36px;')).toBe(true)
    expect(send.includes('height: 36px;')).toBe(true)
    // hover 升档走 token,不在各处散落字面量。
    expect(cssRule(composerSource, '.send:hover:not(:disabled) {').includes('background: var(--primary-hover);')).toBe(true)
  })

  it('中间件安置:vref-hint / 绑定行预览 / sheet-types 在输入区与 meta 行之间,顺序不变', () => {
    const order = [
      'class="prompt-wrap"',
      'class="vref-hint"',
      'class="prompt-meta"',
      'class="composer-meta"',
    ]
    const at = order.map((s) => composerSource.indexOf(s))
    expect(at.every((i) => i > -1)).toBe(true)
    expect([...at].sort((a, b) => a - b)).toEqual(at)
  })
})

describe('参数面板(90 号票 Q5a/Q10a:摘要按钮 + 弹出面板两形态)', () => {
  it('模式下拉与参数 select 六件套退役:controls select 不在,模型独立下拉留 meta 行', () => {
    expect(composerSource.includes('class="controls"')).toBe(false)
    expect(composerSource.includes('class="mode"')).toBe(false)
    expect(composerSource.includes('class="ratio"')).toBe(false)
    expect(composerSource.includes('class="resolution"')).toBe(false)
    expect(composerSource.includes('class="transparent"')).toBe(false)
    expect(composerSource.includes('class="with-style"')).toBe(false)
    expect(composerSource.includes('class="model"')).toBe(true)
  })

  it('面板段序:模式段(顶部,锁定禁切)→ 比例 → 分辨率通栏 → 背景段仅图片 → 风格行 → 时长段仅视频', () => {
    // 标记全取模板里面板段独有锚点,避免误匹配脚本段/参考条分支。
    const order = [
      'aria-label="生成模式"',
      'ratio-picker',
      'aria-label="分辨率档位"',
      'aria-label="背景"',
      'v-if="styleAvailable"',
      'v-if="isVideo"',
    ]
    const at = order.map((s) => composerSource.indexOf(s))
    expect(at.every((i) => i > -1)).toBe(true)
    expect([...at].sort((a, b) => a - b)).toEqual(at)
    // 模式段锁定:图片生成 chip 在视频节点锁定时禁切(旧 select option 同款)。
    expect(composerSource.includes(':disabled="modeLocked || disabledReason !== \'\'"')).toBe(true)
  })

  it('比例两形态:图片左列竖块、视频网格 tile,形状预览按 w:h 换算', () => {
    expect(composerSource.includes('class="ratio-picker"')).toBe(true)
    expect(composerSource.includes(":class=\"{ 'as-grid': isVideo }\"")).toBe(true)
    expect(composerSource.includes('class="ratio-shape"')).toBe(true)
    expect(composerSource.includes('function ratioShapeStyle')).toBe(true)
    // 「自适应」档位显示自适应(不再用档位表的「自动比例」label)。
    expect(composerSource.includes("'自适应'")).toBe(true)
  })

  it('背景段仅两档:自动 / 透明(「不透明」不是契约值,37 号票 background 仅收 transparent)', () => {
    // 钉引号字面量:档位值里不存在「不透明」(注释里的记述不受限)。
    expect(composerSource.includes("'不透明'")).toBe(false)
    expect(declSource(composerSource, 'backgroundChips').includes("transparent: true")).toBe(true)
  })

  it('时长滑杆×自动档:自动 chip 选中 = 不传 seconds(滑杆隐藏),取消自动 = 默认 5s', () => {
    const body = declSource(composerSource, 'durationAuto')
    expect(body.includes('props.duration === \'\'')).toBe(true)
    expect(composerSource.includes('type="range"')).toBe(true)
    expect(composerSource.includes('class="duration-slider"')).toBe(true)
    expect(composerSource.includes('class="duration-number"')).toBe(true)
    expect(composerSource.includes('@blur="onDurationBlur"')).toBe(true)
    const toggle = declSource(composerSource, 'onAutoChipToggle')
    expect(toggle.includes("autoDurationDefault(durationRange.value)")).toBe(true)
    expect(toggle.includes("emit('update:duration'")).toBe(true)
    // 自动分支落回空串(不传 seconds),非自动分支才是夹紧默认值。
    expect(toggle.includes(": '')")).toBe(true)
  })

  it('¥ 胶囊:amount 短句展示、text 原句进 title,无法预估整颗隐藏', () => {
    expect(composerSource.includes('v-if="estimateInfo"')).toBe(true)
    expect(composerSource.includes(':title="estimateInfo?.text ?? \'\'"')).toBe(true)
    expect(composerSource.includes('{{ estimateInfo.amount }}')).toBe(true)
  })

  it('面板开合状态提升到编辑器:Esc 退栈归 onGlobalKeydown 浮层栈', () => {
    expect(composerSource.includes("'update:panelOpen': [value: boolean]")).toBe(true)
    expect(viewSource.includes('composerPanelOpen')).toBe(true)
    expect(viewSource.includes('if (composerPanelOpen.value) {')).toBe(true)
    // 面板是 composer 内的浮层:垫挡层点击即收(比 Esc 快一拍的鼠标路径)。
    expect(composerSource.includes('class="panel-backdrop"')).toBe(true)
  })
})

describe('面板内控件无边框(95 号票:壳体有外缘,内部控件照旧 transparent 静默融合、hover 才显 wash-soft)', () => {
  it('参数面板壳同款外缘;line-control 描边全文件恰好两处壳体,内部控件与分割线不在', () => {
    expect(cssRule(composerSource, '\n.param-panel {').includes('border: 1px solid var(--line-control);')).toBe(true)
    // 90 号票的 Don't 收窄为「面板内控件无边框」:同一串只许落在两处壳体上。
    expect(composerSource.split('border: 1px solid var(--line-control);').length - 1).toBe(2)
    expect(composerSource.includes('border-top')).toBe(false)
  })

  it('textarea 不再垫 wash-subtle,直接收编容器底色', () => {
    expect(composerSource.includes('--wash-subtle')).toBe(false)
    expect(cssRule(composerSource, '\ntextarea {').includes('background: transparent')).toBe(true)
  })

  it('玩法 / 模型 / vref 角色下拉:基础态透明,hover 才提亮 wash-soft(非 wash-active)', () => {
    const quiet = ['.prompt-meta .preset {', '.composer-meta .model {', '.vref-role {']
    const hover = [
      '.prompt-meta .preset:hover:not(:disabled) {',
      '.composer-meta .model:hover:not(:disabled) {',
      '.vref-role:hover:not(:disabled) {',
    ]
    for (const selector of quiet) {
      const rule = cssRule(composerSource, selector)
      expect(rule.includes('background: transparent')).toBe(true)
      expect(rule.includes('wash-soft')).toBe(false)
      expect(rule.includes('wash-active')).toBe(false)
    }
    for (const selector of hover) {
      expect(cssRule(composerSource, selector).includes('background: var(--wash-soft)')).toBe(true)
    }
  })

  it('参数摘要按钮:同语言收编容器,右缘钉模型 select 同款下拉箭头(长文案在箭头前截断)', () => {
    const rule = cssRule(composerSource, '.param-summary {')
    expect(rule.includes('background: transparent')).toBe(true)
    expect(rule.includes('position: relative')).toBe(true)
    // padding-right 留出箭头位,ellipsis 截断不压箭头。
    expect(rule.includes('padding: 6px 24px 6px 10px')).toBe(true)
    expect(cssRule(composerSource, '.param-summary::after {').includes('clip-path: polygon(0 0, 100% 0, 50% 100%)')).toBe(true)
  })
})
