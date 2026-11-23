// 96 号票:工具岛与视图胶囊条的纯函数层测试。缩放滑杆 ↔ 画布 zoom 的
// 换算与钳制走真单测;小地图开关的 localStorage 存取照 canvasPet.test.ts
// 的 stub 写法(vitest 跑在 node 环境,没有真的 localStorage)。
// 组件渲染层不测(无 @vue/test-utils),源码钉在 components/editor/ 下。
import { afterEach, describe, expect, it, vi } from 'vitest'

import {
  CANVAS_FLOAT_GAP,
  loadMinimapOpen,
  saveMinimapOpen,
  sliderToZoom,
  TOOL_RAIL_LEFT,
  TOOL_RAIL_WIDTH,
  VIEW_DOCK_BOTTOM,
  VIEW_DOCK_HEIGHT,
  VIEW_DOCK_LEFT,
  zoomToSlider,
  ZOOM_MAX,
  ZOOM_MIN,
  ZOOM_SLIDER_MAX,
  ZOOM_SLIDER_MIN,
} from './viewDock'

describe('viewDock 缩放域(96 号票)', () => {
  it('滑杆域 20–200 与缩放上下限 0.2–2 同值(与 <VueFlow> 的 min/max-zoom 一致)', () => {
    // 期望值出自票面(画布缩放上下限 0.2–2),硬编码断言防静默漂移;<VueFlow> 的
    // min/max-zoom 绑的就是这两个常量(接线钉在 CanvasEditorView.wiring.test.ts)。
    expect([ZOOM_SLIDER_MIN, ZOOM_SLIDER_MAX]).toEqual([20, 200])
    expect([ZOOM_MIN, ZOOM_MAX]).toEqual([0.2, 2])
  })

  it('sliderToZoom:画布 zoom = 滑杆百分比 ÷ 100,两端正好落在缩放上下限', () => {
    expect(sliderToZoom(20)).toBe(0.2)
    expect(sliderToZoom(100)).toBe(1)
    expect(sliderToZoom(200)).toBe(2)
    expect(sliderToZoom(73)).toBe(0.73)
  })

  it('sliderToZoom:越界值钳回 [0.2, 2],不外泄到画布缩放边界之外', () => {
    expect(sliderToZoom(0)).toBe(0.2)
    expect(sliderToZoom(19)).toBe(0.2)
    expect(sliderToZoom(201)).toBe(2)
    expect(sliderToZoom(9999)).toBe(2)
    // ±Infinity 也是「越界」:各落到自己那一端。
    expect(sliderToZoom(Number.POSITIVE_INFINITY)).toBe(2)
    expect(sliderToZoom(Number.NEGATIVE_INFINITY)).toBe(0.2)
  })

  it('sliderToZoom:NaN 与非数值一律钳回下限,绝不把 NaN 交给画布', () => {
    expect(sliderToZoom(Number.NaN)).toBe(0.2)
    // 运行时可能混进来的非数值(类型上不该有,入口处兜住)。
    expect(sliderToZoom('abc' as unknown as number)).toBe(0.2)
    expect(sliderToZoom(null as unknown as number)).toBe(0.2)
    expect(sliderToZoom(undefined as unknown as number)).toBe(0.2)
  })

  it('zoomToSlider:画布 zoom → 滑杆整数百分比(四舍五入),条上的百分比读数同值', () => {
    expect(zoomToSlider(0.2)).toBe(20)
    expect(zoomToSlider(1)).toBe(100)
    expect(zoomToSlider(2)).toBe(200)
    expect(zoomToSlider(1.2345)).toBe(123)
    expect(zoomToSlider(0.666)).toBe(67)
  })

  it('zoomToSlider:越界、NaN 与非数值同样钳回,滑杆与读数不出域也不出 NaN', () => {
    expect(zoomToSlider(0.05)).toBe(20)
    expect(zoomToSlider(3)).toBe(200)
    expect(zoomToSlider(Number.NaN)).toBe(20)
    expect(zoomToSlider('abc' as unknown as number)).toBe(20)
  })

  it('来回换算不漂移:滑杆整数百分比经画布 zoom 回到原值', () => {
    // 缩放步进按钮的常见写法是 zoomToSlider(zoom) ± 步长 再回 sliderToZoom,
    // 这条链在域内必须无损。
    for (const slider of [20, 37, 100, 199, 200]) {
      expect(zoomToSlider(sliderToZoom(slider))).toBe(slider)
    }
  })
})

describe('viewDock 小地图开关的 localStorage 存取(跟人不跟画布)', () => {
  // 键名:跟人的偏好,键尾不拼画布 id(对照桌宠的按画布键)。按字面量
  // 核对存了什么,不从被测模块导入键名。
  const KEY = 'infinitechance.canvas.minimap.open'
  const mem = new Map<string, string>()

  afterEach(() => {
    mem.clear()
    vi.unstubAllGlobals()
  })

  function stubStorage(): void {
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => mem.get(k) ?? null,
      setItem: (k: string, v: string) => void mem.set(k, v),
      removeItem: (k: string) => void mem.delete(k),
    })
  }

  it('缺省收起:没显式存过 \'1\' 一律算关', () => {
    stubStorage()
    expect(loadMinimapOpen()).toBe(false)
  })

  it('saveMinimapOpen(true) 才落键且值为 \'1\';键名跟人、不拼画布 id', () => {
    stubStorage()
    saveMinimapOpen(true)
    expect(loadMinimapOpen()).toBe(true)
    // 存了什么、存在哪个键,按字面核对(不从被测模块导入键名)。
    expect([...mem.entries()]).toEqual([[KEY, '1']])
  })

  it('saveMinimapOpen(false) 删键而不是存 \'0\':收起后回到「没存过」的缺省态', () => {
    stubStorage()
    saveMinimapOpen(true)
    saveMinimapOpen(false)
    expect(loadMinimapOpen()).toBe(false)
    expect(mem.has(KEY)).toBe(false)
  })

  it('坏值回落收起:只有字面量 \'1\' 算开', () => {
    stubStorage()
    for (const bad of ['', '0', 'true', 'yes', '2', '1 ', ' 1', '01']) {
      mem.set(KEY, bad)
      expect(loadMinimapOpen(), `存值 ${JSON.stringify(bad)}`).toBe(false)
    }
  })

  it('隐私模式下读写抛错静默:读回落收起、写不抛', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new Error('denied')
      },
      setItem: () => {
        throw new Error('denied')
      },
      removeItem: () => {
        throw new Error('denied')
      },
    })
    expect(loadMinimapOpen()).toBe(false)
    expect(() => saveMinimapOpen(true)).not.toThrow()
    expect(() => saveMinimapOpen(false)).not.toThrow()
  })
})

describe('viewDock 几何常量(96 号票票面数值)', () => {
  it('工具岛宽 56 距左 14;胶囊条高 38 距左 14 距下 14;浮面间距 12', () => {
    // 期望值出自票面,硬编码断言防静默漂移:两件浮面的定位、生成对话框的
    // 避让与小地图到胶囊条的距离都读这组数,改这里必须连组件与避让一起改。
    expect([TOOL_RAIL_WIDTH, TOOL_RAIL_LEFT]).toEqual([56, 14])
    expect([VIEW_DOCK_HEIGHT, VIEW_DOCK_LEFT, VIEW_DOCK_BOTTOM]).toEqual([38, 14, 14])
    expect(CANVAS_FLOAT_GAP).toBe(12)
  })
})
