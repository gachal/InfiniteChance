// 画布帮助(68 号票)内容模块的测试:测「内容即数据」的结构规范与两枚
// 快捷键纯函数。内容层测试的对象是规范不变量而非具体文案 —— 改文案/加章
// 只动 canvasHelp.ts,这里保证它不被改破(章末「边界与后续」、块非空、
// 键位表成对)。组件渲染层不测(无 @vue/test-utils,单用户 YAGNI)。
// 96 号票增补:左下提示条退役,钉「退役的信息在帮助里有去处」—— 按领域
// 用语找条目,不钉整句文案。
import { describe, expect, it } from 'vitest'

import {
  boundarySection,
  BOUNDARY_HEADING,
  CANVAS_HELP_DOC,
  isHelpToggleKey,
  keysSection,
  KEYS_HEADING,
  type HelpBlock,
  type HelpChapter,
} from './canvasHelp'

const keyEvent = (over: Partial<KeyboardEvent> = {}): KeyboardEvent =>
  ({ key: 'a', ctrlKey: false, metaKey: false, altKey: false, ...over }) as KeyboardEvent

/** 章内最后一个 heading 之后是否紧跟「边界与后续」段。 */
function boundaryBlocks(chapter: HelpChapter): HelpBlock[] {
  const index = chapter.blocks.map((b) => b.kind === 'heading' && b.text).lastIndexOf(BOUNDARY_HEADING)
  return index === -1 ? [] : chapter.blocks.slice(index)
}

describe('CANVAS_HELP_DOC 结构规范', () => {
  it('文档有标题与至少一章,章 id 唯一、标题非空、块非空', () => {
    expect(CANVAS_HELP_DOC.title.length).toBeGreaterThan(0)
    expect(CANVAS_HELP_DOC.chapters.length).toBeGreaterThanOrEqual(1)
    const ids = CANVAS_HELP_DOC.chapters.map((c) => c.id)
    expect(new Set(ids).size).toBe(ids.length)
    for (const ch of CANVAS_HELP_DOC.chapters) {
      expect(ch.title.length).toBeGreaterThan(0)
      expect(ch.blocks.length).toBeGreaterThan(0)
    }
  })

  it('每章以「边界与后续」收尾:标题块后至少一条边界注记', () => {
    for (const ch of CANVAS_HELP_DOC.chapters) {
      const tail = boundaryBlocks(ch)
      expect(tail.length, `章「${ch.title}」缺「${BOUNDARY_HEADING}」小节`).toBeGreaterThan(1)
      expect(tail[0].kind).toBe('heading')
      expect(tail.slice(1).every((b) => b.kind === 'note')).toBe(true)
    }
  })

  it('所有块的文字与条目非空(列表项、键位对、注记都不得留白)', () => {
    for (const ch of CANVAS_HELP_DOC.chapters) {
      for (const b of ch.blocks) {
        if (b.kind === 'heading' || b.kind === 'p' || b.kind === 'note') {
          expect(b.text.trim().length, `${ch.title} 有空块`).toBeGreaterThan(0)
        } else if (b.kind === 'list') {
          expect(b.items.length, `${ch.title} 有空列表`).toBeGreaterThan(0)
          for (const item of b.items) {
            expect(item.trim().length).toBeGreaterThan(0)
          }
        } else {
          expect(b.entries.length, `${ch.title} 有空键位表`).toBeGreaterThan(0)
          for (const e of b.entries) {
            expect(e.keys.trim().length).toBeGreaterThan(0)
            expect(e.label.trim().length).toBeGreaterThan(0)
          }
        }
      }
    }
  })

  it('章尾公共段组装不漂移:每章尾部逐块等于 keysSection + boundarySection(消复制后仍单源)', () => {
    const tail = [...keysSection(), ...boundarySection()]
    expect(tail.length).toBeGreaterThan(2)
    for (const ch of CANVAS_HELP_DOC.chapters) {
      expect(ch.blocks.slice(-tail.length), `章「${ch.title}」章尾组装漂移`).toEqual(tail)
    }
  })

  it('keysSection/boundarySection 形状:标题块在前,键位表与注记非空', () => {
    expect(keysSection()[0]).toEqual({ kind: 'heading', text: KEYS_HEADING })
    expect(boundarySection()[0]).toEqual({ kind: 'heading', text: BOUNDARY_HEADING })
    const keys = keysSection().filter((b): b is Extract<HelpBlock, { kind: 'keys' }> => b.kind === 'keys')
    expect(keys.length).toBe(1)
    expect(keys[0]?.entries.length).toBeGreaterThan(0)
    const notes = boundarySection().filter((b): b is Extract<HelpBlock, { kind: 'note' }> => b.kind === 'note')
    expect(notes.length).toBeGreaterThan(0)
    expect(notes.length).toBe(boundarySection().length - 1)
  })
})

describe('提示条退役的信息不丢(96 号票)', () => {
  /** 块里的说明文字(列表取条目;键位表不是操作说明,算空)。 */
  function proseOf(block: HelpBlock): string[] {
    if (block.kind === 'list') {
      return block.items
    }
    return block.kind === 'keys' ? [] : [block.text]
  }

  it('「+ 号连线」在「节点与运行总览」章有操作说明:左接上游、右连下游', () => {
    // 左下提示条退役后,它开头那条「+ 号连线」既不是快捷键、键位表里也没有
    // 对应行 —— 必须以说明文字的形式留在讲节点怎么用的那一章。
    const chapter = CANVAS_HELP_DOC.chapters.find((c) => c.id === 'nodes')
    expect(chapter, '缺章 nodes').toBeDefined()
    const explains = (chapter?.blocks ?? []).filter((b) =>
      proseOf(b).some((text) => text.includes('左接上游') && text.includes('右连下游')),
    )
    expect(explains.length).toBeGreaterThan(0)
  })

  it('连线说明不塞进键位表冒充快捷键', () => {
    const keyLabels = keysSection()
      .flatMap((b) => (b.kind === 'keys' ? b.entries : []))
      .map((row) => `${row.keys}${row.label}`)
    expect(keyLabels.length).toBeGreaterThan(0)
    expect(keyLabels.join('\n')).not.toContain('连线')
  })

  it('工具岛「+」是同一份菜单的第二个入口:帮助里查得到它', () => {
    // 添加节点从此不止右键一条路;帮助若只提右键,读的人不知道左缘那枚
    // 白圆「+」是干什么的、从那里加的节点落在哪。
    const all = CANVAS_HELP_DOC.chapters.flatMap((c) => c.blocks).flatMap(proseOf)
    expect(all.some((text) => text.includes('工具岛'))).toBe(true)
  })
})

describe('isHelpToggleKey', () => {
  it('? 键触发(Shift+/ 的 e.key 即 ?)', () => {
    expect(isHelpToggleKey(keyEvent({ key: '?', shiftKey: true }))).toBe(true)
  })

  it('带 ctrl/meta/alt 修饰键不触发(不劫持组合键)', () => {
    expect(isHelpToggleKey(keyEvent({ key: '?', ctrlKey: true }))).toBe(false)
    expect(isHelpToggleKey(keyEvent({ key: '?', metaKey: true }))).toBe(false)
    expect(isHelpToggleKey(keyEvent({ key: '?', altKey: true }))).toBe(false)
  })

  it('其余按键不触发', () => {
    expect(isHelpToggleKey(keyEvent({ key: '/' }))).toBe(false)
    expect(isHelpToggleKey(keyEvent({ key: 'f' }))).toBe(false)
    expect(isHelpToggleKey(keyEvent({ key: 'Escape' }))).toBe(false)
  })
})
