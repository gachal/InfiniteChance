<script setup lang="ts">
// 列表视图(97 号票):同一张画布的另一种看法 —— 整页只读覆盖层,把画布上
// 全部内容节点按新到旧排成卡片网格,顶部一行类型胶囊筛选。纯展示:点卡片
// 上抛 select(编辑器切回画布、选中并居中),空画布的「回画布」上抛 back;
// 不做删除、编辑、下载、重试、多选、拖拽。派生判定全在 canvasList.ts。
//
// 根元素即覆盖层壳:不 Teleport、自身纵向滚动、盖住所在的画布区容器
// (position: relative 的 .canvas-wrap),顶栏不受影响;接线方只需 v-if 把它
// 放进画布区。Esc 返回与快捷键守卫由接线方(编辑器)处理,不在本组件。
import { computed, reactive, ref } from 'vue'

import type { CanvasTaskStatus } from '@infinitechance/api'

import { CANVAS_LIST_FILTERS, deriveCanvasList, isCanvasListEmpty } from '../../canvasList'
import type { CanvasListCard, CanvasListFilter, CanvasListNode } from '../../canvasList'
import { useThumbFallback } from '../../thumbnail'
import CanvasSegmented from './CanvasSegmented.vue'

const props = defineProps<{
  /** 画布节点数组(图内数组序;分组框不列)。 */
  nodes: CanvasListNode[]
  /** 节点 id → 绑定任务的状态(视图传 taskSync.byNode 的读法);在途与
   * 失败据此出角标,没绑任务回 undefined。 */
  taskStatusOf: (nodeId: string) => CanvasTaskStatus | undefined
}>()

const emit = defineEmits<{
  /** 点卡片:请求切回画布、选中并居中该节点。 */
  select: [id: string]
  /** 空画布的「回画布」。 */
  back: []
}>()

/** 当前类型筛选;只活在本次列表会话内(不落 localStorage,组件重建即回「全部」)。 */
const filter = ref<CanvasListFilter>('all')

const emptyCanvas = computed(() => isCanvasListEmpty(props.nodes))
const cards = computed(() => deriveCanvasList(props.nodes, filter.value, props.taskStatusOf))
const filterLabel = computed(
  () => CANVAS_LIST_FILTERS.find((f) => f.value === filter.value)?.label ?? '',
)

// 缩略图走 49 号票的回落簿(GenerationRecordsPanel 同款:整面一本):内容寻址
// 地址先派生缩略,缩略失败回落原图,原图也失败才记进 broken、落「素材不可用」
// 占位。broken 按缩略地址记 —— 节点重新生成后地址换新,旧标记自然失效,
// 不需要清理。
const thumbs = useThumbFallback()
const broken = reactive(new Set<string>())

function isBroken(card: CanvasListCard): boolean {
  return card.thumb !== null && broken.has(card.thumb.url)
}

function onThumbError(url: string): void {
  if (!thumbs.onThumbError(url)) {
    broken.add(url)
  }
}
</script>

<template>
  <div
    class="list-view"
    role="region"
    aria-label="画布节点列表"
  >
    <!-- 空画布:一句话 + 一个按钮;筛选胶囊不出(没有可筛的东西)。 -->
    <div
      v-if="emptyCanvas"
      class="empty"
    >
      <p>画布上还没有节点</p>
      <button
        type="button"
        class="back"
        @click="emit('back')"
      >
        回画布
      </button>
    </div>

    <template v-else>
      <header class="list-head">
        <CanvasSegmented
          v-model="filter"
          :options="CANVAS_LIST_FILTERS"
          aria-label="按节点类型筛选"
        />
      </header>

      <!-- 筛选后为空:画布上有节点,只是没有该类型 —— 胶囊留着可切换。 -->
      <p
        v-if="cards.length === 0"
        class="no-match"
      >
        画布上没有「{{ filterLabel }}」类型的节点。
      </p>

      <ul
        v-else
        class="grid"
      >
        <li
          v-for="card in cards"
          :key="card.id"
        >
          <button
            type="button"
            class="card"
            :data-type="card.type"
            :title="card.text || undefined"
            @click="emit('select', card.id)"
          >
            <!-- 缩略位:图片走缩略回落链,视频取首帧,其余类型落类型占位。 -->
            <div class="thumb">
              <img
                v-if="card.thumb?.kind === 'image' && !isBroken(card)"
                :src="thumbs.displayURL(card.thumb.url)"
                alt=""
                loading="lazy"
                @error="onThumbError(card.thumb.url)"
              >
              <video
                v-else-if="card.thumb?.kind === 'video' && !isBroken(card)"
                :src="card.thumb.url"
                muted
                preload="metadata"
                @error="broken.add(card.thumb.url)"
              />
              <div
                v-else
                class="placeholder"
                aria-hidden="true"
              >
                {{ isBroken(card) ? '素材不可用' : card.typeLabel }}
              </div>
            </div>
            <div class="meta">
              <span class="type">{{ card.typeLabel }}</span>
              <span
                v-if="card.text !== ''"
                class="text"
              >{{ card.text }}</span>
            </div>
            <span
              v-if="card.badge"
              class="badge"
              :data-status="card.badge.status"
            >{{ card.badge.label }}</span>
          </button>
        </li>
      </ul>
    </template>
  </div>
</template>

<style scoped>
/* 覆盖层壳:盖住所在的画布区容器(position: relative),自身纵向滚动 ——
   它是画布的兄弟而不是子节点,滚轮不会触发画布缩放;不透明的画布底色把
   底下的画布整个挡住。z 取编辑层档位:在右键菜单之上,帮助浮层 / 灯箱 /
   toast 之下。淡入同全屏编辑层(layer-in,只做透明度)。 */
.list-view {
  position: absolute;
  inset: 0;
  z-index: var(--z-editor-layer);
  overflow-y: auto;
  padding: var(--sp-lg) var(--sp-xl);
  background: var(--bg-deep);
  color: var(--text-primary);
  font-size: var(--fs-body);
  animation: layer-in var(--dur) var(--ease);
}

.list-head {
  margin-bottom: var(--sp-lg);
}

/* 响应式网格:列宽不小于约 200px,行满自动换行;间距 12px。 */
.grid {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: var(--sp-md);
}

/* 同一行的卡片等高:格子里的卡片撑满行高,缩略位上下对齐。 */
.grid li {
  display: grid;
}

/* 卡片 = 95 号票质感:浮面填充 + 1px 控件边界外缘 + 12px 圆角;静止无影。 */
.card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: var(--sp-sm);
  min-width: 0;
  padding: var(--sp-sm);
  background: rgba(var(--surface-panel-rgb), 0.92);
  border: 1px solid var(--line-control);
  border-radius: var(--r-xl);
  color: var(--text-primary);
  font: inherit;
  font-size: var(--fs-body);
  text-align: left;
  cursor: pointer;
  transition:
    border-color var(--dur-fast) var(--ease),
    transform var(--dur-fast) var(--ease);
}

/* 指针必答:hover 描边升一档 + 抬 2px,不加影(阴影只属于模态);真指针
   环境才生效。 */
@media (hover: hover) and (pointer: fine) {
  .card:hover {
    border-color: var(--line-action);
    transform: translateY(-2px);
  }
}

/* 缩略位:统一 16:9 裁切(图片产物 / 全景 2:1 / 视频首帧都落同一个框)。
   用 grid 让子件填满格子 —— 百分比高度对格子恒可解析,不依赖 aspect-ratio
   箱的百分比高度规则。 */
.thumb {
  display: grid;
  width: 100%;
  aspect-ratio: 16 / 9;
  overflow: hidden;
  border-radius: var(--r-md);
  background: var(--wash-subtle);
}

.thumb img,
.thumb video {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

/* 类型占位:无缩略的类型(音频、Agent、分析、预演台、角色、规划、音色)与
   素材已不可用的节点。 */
.placeholder {
  display: grid;
  place-items: center;
  font-weight: 600;
  color: var(--text-muted);
}

.meta {
  display: grid;
  gap: var(--sp-xs);
  justify-items: start;
}

/* 类型标签:与生成记录面板 kind 徽章同族的浅色小标。 */
.type {
  padding: 1px 6px;
  border-radius: var(--r-sm);
  background: var(--wash-fill);
  color: var(--text-secondary);
  font-size: var(--fs-label);
}

/* 文字一至两行截断;长串没有空格时按字符断开,不撑破卡片。 */
.text {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  overflow-wrap: anywhere;
}

/* 状态角标:浮在缩略位右上角。在途 = 工作灯蓝(节点卡运行 pill 同款配方:
   accent 衬底 + accent 字),失败 = 失败绯(节点卡失败态同款)。衬底压在
   深色胶囊上 —— 角标叠在缩略图上,纯透明衬底压不住亮图。 */
.badge {
  position: absolute;
  top: calc(var(--sp-sm) + var(--sp-xs));
  right: calc(var(--sp-sm) + var(--sp-xs));
  padding: 3px 10px;
  border-radius: var(--r-pill);
  background-color: rgba(var(--surface-panel-rgb), 0.92);
  background-image: linear-gradient(rgba(var(--accent-rgb), 0.18), rgba(var(--accent-rgb), 0.18));
  color: var(--accent);
  font-size: var(--fs-label);
  font-weight: 600;
  white-space: nowrap;
  pointer-events: none;
}

.badge[data-status='failed'] {
  background-image: linear-gradient(rgba(var(--danger-rgb), 0.18), rgba(var(--danger-rgb), 0.18));
  color: var(--danger);
}

/* 生成中的呼吸(全局 pulse,节点卡运行 pill 同款);reduced-motion 下静止,
   状态仍由角标文字承载。 */
@media (prefers-reduced-motion: no-preference) {
  .badge[data-status='running'] {
    animation: pulse 1.4s ease-in-out infinite;
  }
}

/* 空画布:居中一句话 + 主操作「回画布」(空画布上唯一的动作)。 */
.empty {
  display: grid;
  gap: var(--sp-md);
  place-content: center;
  justify-items: center;
  min-height: 100%;
}

.empty p,
.no-match {
  margin: 0;
  color: var(--text-muted);
}

.back {
  border: none;
  border-radius: var(--r-md);
  padding: 7px 14px;
  background: var(--primary);
  color: var(--primary-ink);
  font: inherit;
  font-size: var(--fs-body);
  font-weight: 700;
  cursor: pointer;
  transition: background-color var(--dur-fast) var(--ease);
}

@media (hover: hover) and (pointer: fine) {
  .back:hover {
    background: var(--primary-hover);
  }
}
</style>
