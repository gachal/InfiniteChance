// 95 号票:助手面板新会话首屏的结构钉(readFileSync 范式,组件无挂载测试,
// GenerationComposer.panel.test.ts 同款)。钉五段结构与顺序、兜底与能力
// 说明文案字面、建议 chip 胶囊、问候标题字级的活动范围。改首屏必须连本钉
// 同改;换色回验钉在 CanvasChrome.neutral.test.ts。
import { readdirSync, readFileSync } from 'node:fs'
import { sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const SRC_ROOT = fileURLToPath(new URL('../', import.meta.url))

const panelSource = readFileSync(
  fileURLToPath(new URL('./AssistantPanel.vue', import.meta.url)),
  'utf8',
)

/** src 下全部源文件(相对路径,统一 posix 分隔,排序稳定);测试文件不是
   token 的消费者,不在其列。 */
function sourceFilesUnderSrc(): string[] {
  return readdirSync(SRC_ROOT, { recursive: true })
    .map((entry) => String(entry).split(sep).join('/'))
    .filter((file) => /\.(vue|css|ts|js|scss|less|html)$/.test(file) && !file.endsWith('.test.ts'))
    .sort()
}

/** 摘 CSS 规则段(选择器到第一个 `}`),用于 scoped 样式钉。 */
function cssRule(src: string, selector: string): string {
  const start = src.indexOf(selector)
  expect(start).toBeGreaterThan(-1)
  return src.slice(start, src.indexOf('}', start))
}

/** 摘 const 声明段(到下一个空行),用于 computed 箭头段。 */
function declSource(src: string, name: string): string {
  const start = src.indexOf(`const ${name}`)
  expect(start).toBeGreaterThan(-1)
  return src.slice(start, src.indexOf('\n\n', start))
}

describe('建议 chips(92 号票桌宠接缝,95 号票改胶囊)', () => {
  it('chip 是胶囊:圆角走 r-pill,高 36px', () => {
    const chip = cssRule(panelSource, '\n.chip {')
    expect(chip.includes('border-radius: var(--r-pill);')).toBe(true)
    expect(chip.includes('min-height: 36px;')).toBe(true)
  })
})

/** 能力说明的固定文案(95 号票:沿用 92 号票的兜底句原文,不改字)。 */
const CAPABILITY =
  '新的画布助手会话。让它读取画布结构、批量建节点、改剧本,或在完全授权档下直接提交生成任务。'

/** 新会话首屏的模板块:空态容器起,到线程里第一条消息止。 */
function emptyStateBlock(src: string): string {
  const start = src.indexOf('class="panel-empty"')
  expect(start).toBeGreaterThan(-1)
  return src.slice(start, src.indexOf('class="turn"', start))
}

describe('新会话首屏(95 号票:五段自上而下,整体居中)', () => {
  it('五段齐全且顺序正确:小字问候 → 问候语大标题 → 能力说明 → 建议 chips → 换一批', () => {
    const block = emptyStateBlock(panelSource)
    const order = [
      'class="greeting-hi"',
      'class="greeting"',
      'class="greeting-cap"',
      'class="chip-row"',
      'class="chip shuffle"',
    ]
    const at = order.map((s) => block.indexOf(s))
    expect(at.every((i) => i > -1)).toBe(true)
    expect([...at].sort((a, b) => a - b)).toEqual(at)
  })

  it('「换一批」独立成行:不在 chips 行内', () => {
    const block = emptyStateBlock(panelSource)
    const rowStart = block.indexOf('class="chip-row"')
    expect(block.slice(rowStart, block.indexOf('</div>', rowStart)).includes('chip shuffle')).toBe(false)
  })

  it('大标题 = 桌宠问候语,未配置回兜底「一起来创作点什么?」;能力说明沿用原句且只出现一次', () => {
    const block = emptyStateBlock(panelSource)
    expect(block.includes("{{ props.greeting?.trim() || '一起来创作点什么?' }}")).toBe(true)
    expect(block.split(CAPABILITY).length - 1).toBe(1)
    expect(block).toContain('<p class="greeting-cap">')
  })

  it('管理台「问候语」输入框的占位文案就是兜底问候语:这个字段显示为首屏大标题,不再写成输入框的口吻', () => {
    // 95 号票把问候语的语义收窄为首屏大标题;占位文案是管理员对「这里填什么」
    // 的第一印象,得与兜底一致。admin-web 没有自己的测试,这里读源码钉。
    const admin = readFileSync(
      fileURLToPath(new URL('../../../../admin-web/src/views/PetSettingsView.vue', import.meta.url)),
      'utf8',
    )
    const placeholder = /<Textarea\s+v-model:value="greeting"\s+placeholder="([^"]*)"/.exec(admin)?.[1]
    expect(placeholder).toBe('一起来创作点什么?')
  })

  it('小字问候「Hi,{登录用户名}!」固定不可配置,用户名取自登录会话', () => {
    expect(panelSource.includes('const { client, username } = useAuth()')).toBe(true)
    // 句子在脚本里拼好(「Hi,」+ 用户名 +「!」);模板按多行形式只放这一个插值
    // (singleline-html-element-content-newline 规则;p 的首尾空白节点编译时去除)。
    expect(declSource(panelSource, 'greetingHi')).toContain("`Hi,${username.value ?? ''}!`")
    expect(emptyStateBlock(panelSource)).toMatch(/<p class="greeting-hi">\n\s*\{\{ greetingHi \}\}\s*\n\s*<\/p>/)
  })

  it('字级:大标题 26px / 700 / 行高 1.25 主文字色,小字问候 14px 次级字色,能力说明 13px 弱字色', () => {
    // 纯白 = --text-primary(95 号票起主文字是 #fff);26px 与 14px 两档都是
    // 问候首屏专用 token,不写死字面量。
    const title = cssRule(panelSource, '\n.panel-empty .greeting {')
    expect(title.includes('font-size: var(--fs-greeting);')).toBe(true)
    expect(title.includes('font-weight: 700;')).toBe(true)
    expect(title.includes('line-height: 1.25;')).toBe(true)
    expect(title.includes('color: var(--text-primary);')).toBe(true)
    const hi = cssRule(panelSource, '\n.greeting-hi {')
    expect(hi.includes('font-size: var(--fs-greeting-hi);')).toBe(true)
    expect(hi.includes('color: var(--text-secondary);')).toBe(true)
    const cap = cssRule(panelSource, '\n.greeting-cap {')
    expect(cap.includes('font-size: var(--fs-body);')).toBe(true)
    expect(cap.includes('color: var(--text-muted);')).toBe(true)
  })

  it('整体居中:垂直靠 auto 边距,水平靠居中对齐,chips 行内也居中', () => {
    const empty = cssRule(panelSource, '\n.panel-empty {')
    expect(empty.includes('margin: auto 0;')).toBe(true)
    expect(empty.includes('align-items: center;')).toBe(true)
    expect(empty.includes('text-align: center;')).toBe(true)
    expect(cssRule(panelSource, '\n.chip-row {').includes('justify-content: center;')).toBe(true)
  })
})

describe('问候标题字级的活动范围', () => {
  it('--fs-greeting / --fs-greeting-hi 的消费者只有 AssistantPanel.vue', () => {
    const consumers = sourceFilesUnderSrc()
      .filter((file) => /--fs-greeting/.test(readFileSync(`${SRC_ROOT}/${file}`, 'utf8')))
      // style.css 是 token 定义处,不算消费者。
      .filter((file) => file !== 'style.css')
    expect(consumers).toEqual(['components/AssistantPanel.vue'])
  })
})
