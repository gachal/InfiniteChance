/**
 * 视图胶囊条与工具岛的纯函数层(96 号票):缩放滑杆 ↔ 画布 zoom 的换算与
 * 钳制、小地图开关的 localStorage 存取(跟人不跟画布),以及两件浮面的
 * 几何常量。组件(components/editor/ToolRail.vue、ViewDock.vue)只持渲染与
 * 事件,这里持可测的换算与「单一事实源」的数值 —— 桌宠 canvasPet.ts 同款
 * 分层。
 */

// ---- 几何(px)----
// 两件浮面在画布区里的定位读这组数;生成对话框的夹取按它避让(贴左缘的节点
// 会让对话框压到工具岛上,贴底会让它压到胶囊条上),小地图的落位也按它
// 算到胶囊条的距离。
// 组件模板用 :style 绑这些常量而不是在 CSS 里再写一份,避免两头漂移。

/** 工具岛:宽、距画布区左缘。 */
export const TOOL_RAIL_WIDTH = 56
export const TOOL_RAIL_LEFT = 14

/** 「+」弹出的菜单:菜单左上角距「+」按钮右缘。按钮在 56px 的岛里居中
 * (右侧留 8px),所以菜单离岛 8px —— 不贴着岛,也不压住它。 */
export const TOOL_RAIL_MENU_GAP = 16

/** 视图胶囊条:高、距画布区左缘、距画布区底缘。 */
export const VIEW_DOCK_HEIGHT = 38
export const VIEW_DOCK_LEFT = 14
export const VIEW_DOCK_BOTTOM = 14

/** 画布浮面之间的统一间距:生成对话框避让工具岛 / 视图胶囊条,小地图浮在
 * 胶囊条上方,留的都是它(编排裁决 #8 / #11 本就借同一个数——它是浮面之间的
 * 呼吸,不专属于对话框,所以名字不带对话框)。 */
export const CANVAS_FLOAT_GAP = 12

// ---- 缩放滑杆 ↔ 画布 zoom ----

/** 缩放滑杆的取值域(百分比):<input type="range"> 的 min/max 绑这两个,
 * 不写字面量。 */
export const ZOOM_SLIDER_MIN = 20
export const ZOOM_SLIDER_MAX = 200

/** 画布缩放上下限 = 滑杆域 ÷ 100。<VueFlow> 的 :min-zoom / :max-zoom 直接绑
 * 这两个常量(96 号票起不写字面量):滑杆两端与画布自己的边界同源,改滑杆域
 * 就是同时改了两头,不需要再去视图里对账。 */
export const ZOOM_MIN = ZOOM_SLIDER_MIN / 100
export const ZOOM_MAX = ZOOM_SLIDER_MAX / 100

/** 钳进缩放上下限(滑杆只是入口之一,任何来源的 zoom 都不许越出画布边界)。
 * NaN 与非数值先归零再钳 —— 零低于下限,自然落到下限;Math.min/max 对
 * NaN 透传,不先兜住就会把 NaN 原样交给画布。 */
function clampZoom(zoom: number): number {
  const value = typeof zoom === 'number' && !Number.isNaN(zoom) ? zoom : 0
  return Math.min(Math.max(value, ZOOM_MIN), ZOOM_MAX)
}

/** 滑杆值(百分比)→ 画布 zoom,钳进 [ZOOM_MIN, ZOOM_MAX]。 */
export function sliderToZoom(slider: number): number {
  return clampZoom(slider / 100)
}

/** 画布 zoom → 滑杆值(整数百分比,四舍五入),钳进滑杆域;胶囊条上的
 * 百分比读数也取它 —— 读数与滑块位置永远一致,不会出现「读数 73%、
 * 滑块却在别处」。 */
export function zoomToSlider(zoom: number): number {
  return Math.round(clampZoom(zoom) * 100)
}

// ---- localStorage 存取(隐私模式下 try/catch 静默退化:会话内开关照常
// 可用,只是不记忆 —— canvasPet.ts、auth.ts persistToken 同款纪律)----

/** localStorage 键:小地图开关。跟人不跟画布 —— 记的是「这个人习惯开着
 * 小地图」,与哪张画布无关,键尾不拼画布 id(对照桌宠位置/收起态的按
 * 画布键)。 */
const MINIMAP_OPEN_KEY = 'infinitechance.canvas.minimap.open'

/** 回读小地图开关:只在显式存过 '1' 时算开(缺省、坏值、读不了都收起)。 */
export function loadMinimapOpen(): boolean {
  try {
    return localStorage.getItem(MINIMAP_OPEN_KEY) === '1'
  } catch {
    return false
  }
}

/** 存小地图开关:开 = 落 '1';关 = 删键 —— 收起就是缺省态,不另存一个
 * 要与读侧对账的 '0'(桌宠收起态同款)。 */
export function saveMinimapOpen(open: boolean): void {
  try {
    if (open) {
      localStorage.setItem(MINIMAP_OPEN_KEY, '1')
    } else {
      localStorage.removeItem(MINIMAP_OPEN_KEY)
    }
  } catch {
    // 静默:记忆不可用不影响开关本体。
  }
}
