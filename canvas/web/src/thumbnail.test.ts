import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

import { thumbnailURLOf, useThumbFallback, videoFirstFrameURL } from './thumbnail'

describe('videoFirstFrameURL(视频首帧地址,33 号票)', () => {
  it('补 #t=0.1 媒体片段:<video preload="metadata"> 跳到 0.1 秒渲染首帧', () => {
    expect(videoFirstFrameURL('/api/assets/5/content')).toBe('/api/assets/5/content#t=0.1')
    expect(videoFirstFrameURL('https://cdn.example/a.mp4')).toBe('https://cdn.example/a.mp4#t=0.1')
  })

  it('地址已带 fragment(如 #t=2)→ 原样,不再叠加', () => {
    expect(videoFirstFrameURL('https://cdn.example/a.mp4#t=2')).toBe('https://cdn.example/a.mp4#t=2')
  })

  it('首帧拼法只写一份:节点卡缩略(VideoNode)与列表派生(canvasList)都引用这里', () => {
    // 97 号票的列表派生曾逐字抄了一份 VideoNode 的拼法 —— 两处各自演化时,
    // 节点卡与列表卡的首帧会对不上。
    const web = fileURLToPath(new URL('./', import.meta.url))
    for (const file of ['components/nodes/VideoNode.vue', 'canvasList.ts']) {
      const source = readFileSync(`${web}${file}`, 'utf8')
      expect(source, file).toMatch(/import \{[^}]*\bvideoFirstFrameURL\b[^}]*\} from '[./]*thumbnail'/)
      // 光有 import 不算:拼地址的地方得真的调它(名字后紧跟左括号才是调用)。
      expect(source, file).toMatch(/\bvideoFirstFrameURL\(/)
      expect(source, file).not.toContain('#t=0.1')
    }
  })
})

describe('thumbnailURLOf', () => {
  it('从内容寻址路径派生缩略地址', () => {
    expect(thumbnailURLOf('/api/assets/42/content')).toBe('/api/assets/42/thumb')
  })

  it('带查询串的内容寻址路径同样派生', () => {
    expect(thumbnailURLOf('/api/assets/7/content?download=1')).toBe('/api/assets/7/thumb')
  })

  it('厂商地址、data: URI 与其余路径返回 null(保持原图)', () => {
    expect(thumbnailURLOf('https://vendor.example/img.png')).toBeNull()
    expect(thumbnailURLOf('data:image/png;base64,aGk=')).toBeNull()
    expect(thumbnailURLOf('/api/assets/42/thumb')).toBeNull()
    expect(thumbnailURLOf('')).toBeNull()
  })
})

describe('useThumbFallback', () => {
  it('displayURL 缺省派生缩略,onThumbError 后回落原图', () => {
    const thumbs = useThumbFallback()
    expect(thumbs.displayURL('/api/assets/42/content')).toBe('/api/assets/42/thumb')

    expect(thumbs.onThumbError('/api/assets/42/content')).toBe(true)
    expect(thumbs.displayURL('/api/assets/42/content')).toBe('/api/assets/42/content')
  })

  it('显式传入 thumbnail_url 时直吃字段(AssetRecord 直挂点)', () => {
    const thumbs = useThumbFallback()
    expect(thumbs.displayURL('/api/assets/9/content', '/api/assets/9/thumb')).toBe('/api/assets/9/thumb')
    expect(thumbs.displayURL('/api/assets/9/content', '')).toBe('/api/assets/9/thumb')
    expect(thumbs.onThumbError('/api/assets/9/content')).toBe(true)
    expect(thumbs.displayURL('/api/assets/9/content', '/api/assets/9/thumb')).toBe('/api/assets/9/content')
  })

  it('无缩略地址(厂商地址)的 onThumbError 返回 false 且不记簿', () => {
    const thumbs = useThumbFallback()
    expect(thumbs.displayURL('https://vendor.example/img.png')).toBe('https://vendor.example/img.png')
    expect(thumbs.onThumbError('https://vendor.example/img.png')).toBe(false)
    expect(thumbs.displayURL('https://vendor.example/img.png')).toBe('https://vendor.example/img.png')
  })

  it('已回落的行重复 onThumbError 返回 false(原图自身失败交给调用方)', () => {
    const thumbs = useThumbFallback()
    const url = '/api/assets/1/content'
    expect(thumbs.onThumbError(url)).toBe(true)
    expect(thumbs.onThumbError(url)).toBe(false)
  })

  it('不同原图地址互不传染', () => {
    const thumbs = useThumbFallback()
    expect(thumbs.onThumbError('/api/assets/1/content')).toBe(true)
    expect(thumbs.displayURL('/api/assets/2/content')).toBe('/api/assets/2/thumb')
  })
})
