<script setup lang="ts">
// 分析节点(17 号票):对来源媒体(视频/图片)的结构化理解,由来源节点
// 上的「分析」动作创建并连线。MVP 文本只读展示(pre-wrap + 复制);空
// 节点(分析在途,或上次分析失败)可原地重新分析 —— 模型默认沿用上次
// 生成用的(data.model)。删除走画布通用交互(选中 + Backspace,
// vue-flow 默认 deleteKeyCode)。
import { computed, ref, watch } from 'vue'
import { Handle, Position } from '@vue-flow/core'

import type { AnalysisNodeData } from '../../graph'
import type { ConnectSide, ConnectState } from '../../composables/useConnection'
import NodePorts from './NodePorts.vue'

const props = defineProps<{
  id: string
  type: string
  data: AnalysisNodeData
  /** 可用的 token 轨聊天模型(编辑器从 /prompt-models 拉取)。 */
  chatModels: string[]
  /** 本节点的分析请求在途(编辑器级状态)。 */
  analyzing: boolean
  /** 连接态展示态(30 号票):origin/valid/dimmed,缺省 = 正常渲染。 */
  connectState?: ConnectState
}>()

const emit = defineEmits<{
  analyze: [payload: { model: string }]
  /** 左 + 按钮点击(30 号票两击连线):analysis 只接上游,不作连线源,
   * 不渲染右 +。 */
  'connect-start': [side: ConnectSide]
}>()

const hasText = computed(() => props.data.text.trim().length > 0)

const model = ref('')
watch(
  () => props.chatModels,
  (list) => {
    if (list.includes(props.data.model ?? '')) {
      model.value = props.data.model as string
      return
    }
    if (!list.includes(model.value)) {
      model.value = list.length > 0 ? list[0] : ''
    }
  },
  { immediate: true },
)

const canAnalyze = computed(() => model.value !== '' && !props.analyzing)

function submitAnalyze(): void {
  if (!canAnalyze.value) {
    return
  }
  emit('analyze', { model: model.value })
}

// 复制成功是转瞬的反馈:两秒后回到「复制」。
const copied = ref(false)
let copiedTimer: ReturnType<typeof setTimeout> | undefined
async function copyText(): Promise<void> {
  try {
    await navigator.clipboard.writeText(props.data.text)
    copied.value = true
    clearTimeout(copiedTimer)
    copiedTimer = setTimeout(() => {
      copied.value = false
    }, 2000)
  } catch {
    /* 剪贴板不可用(非安全上下文等):静默,按钮原样 */
  }
}
</script>

<template>
  <div
    class="node analysis"
    :class="connectState ? `connect-${connectState}` : undefined"
    :data-state="analyzing ? 'working' : hasText ? 'done' : 'empty'"
  >
    <header>分析</header>
    <div
      v-if="analyzing"
      class="placeholder working"
    >
      <span class="pill">分析中…</span>
      <small>分镜分析可能需要一两分钟</small>
    </div>
    <template v-else-if="hasText">
      <div class="report">
        {{ data.text }}
      </div>
      <div class="report-meta">
        <small>{{ data.model || '已完成' }}</small>
        <button
          class="copy"
          type="button"
          @click="copyText"
        >
          {{ copied ? '已复制' : '复制' }}
        </button>
      </div>
    </template>
    <div
      v-else
      class="placeholder empty"
    >
      <span>未得到分析结果</span>
      <small>上次分析未完成或已失败</small>
      <div
        v-if="chatModels.length > 0"
        class="redo-row"
      >
        <select
          v-model="model"
          title="分析用的聊天模型"
        >
          <option
            v-for="m in chatModels"
            :key="m"
            :value="m"
          >
            {{ m }}
          </option>
        </select>
        <button
          class="redo"
          type="button"
          :disabled="!canAnalyze"
          title="用所选模型重新分析来源媒体"
          @click="submitAnalyze"
        >
          重新分析
        </button>
      </div>
      <small
        v-else
        class="no-models"
      >
        暂无可用聊天模型
      </small>
    </div>
    <!-- 30 号票:只渲染左 + —— 合法矩阵里 analysis 不作任何连线的源
         (仅作为媒体节点的分析目标);Handle 已视觉隐藏,仅作边端点锚点。 -->
    <NodePorts
      :sides="['left']"
      @start="emit('connect-start', $event)"
    />

    <Handle
      type="source"
      :position="Position.Right"
    />
    <Handle
      type="target"
      :position="Position.Left"
    />
  </div>
</template>

<style scoped>
/* 89 号票起卡面骨架/标题走 style.css 节点共享骨架段;本节点用
   data-state(非媒体族的 data-task),工作态保留 scoped 规则、
   色彩归工作灯蓝。 */
.node {
  width: 260px;
}

.node[data-state='working'] {
  border-style: dashed;
  border-color: rgba(var(--accent-rgb), 0.85);
}

/* 报告只读展示:pre-wrap 保留模型输出的 markdown 换行与缩进;
 * 填充代描边(composer textarea 同款),零描边。 */
.report {
  max-height: 220px;
  overflow-y: auto;
  white-space: pre-wrap;
  word-break: break-word;
  line-height: 1.55;
  background: var(--wash-subtle);
  border: none;
  border-radius: var(--r-lg);
  padding: 8px;
}

.report-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 6px;
}

.report-meta small {
  color: var(--text-muted);
  font-size: var(--fs-micro);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 无边框协议(composer expand-toggle 同款):填充代描边,wash 交互。 */
.copy {
  flex-shrink: 0;
  border: none;
  border-radius: var(--r-md);
  padding: 4px 10px;
  font-size: var(--fs-label);
  cursor: pointer;
  background: var(--wash-soft);
  color: var(--text-secondary);
  transition:
    background-color var(--dur-fast) var(--ease),
    color var(--dur-fast) var(--ease);
}

.copy:hover {
  background: var(--wash-active);
  color: var(--text-primary);
}

.placeholder {
  display: grid;
  gap: 4px;
  justify-items: center;
  padding: 18px 8px;
  border: 1px dashed var(--line-action);
  border-radius: var(--r-md);
  color: var(--text-muted);
}

.placeholder span {
  font-weight: 600;
}

.placeholder small {
  font-size: var(--fs-micro);
}

/* 「分析中…」只留字色;运行中的呼吸由 style.css 的运行态胶囊规则统一给
   (.node[data-state='working'] .pill),时长与缓动在那里取 token。 */
.placeholder .pill {
  color: var(--accent);
}

.redo-row {
  display: flex;
  gap: 6px;
  margin-top: 6px;
  width: 100%;
}

.redo-row select {
  flex: 1;
  min-width: 0;
  background: var(--wash-soft);
  border: none;
  border-radius: var(--r-md);
  padding: 6px 8px;
  color: inherit;
  font-size: var(--fs-label);
  cursor: pointer;
  transition: background-color var(--dur-fast) var(--ease);
}

.redo-row select:hover {
  background: var(--wash-active);
}

.redo {
  flex-shrink: 0;
  background: var(--wash-soft);
  border: none;
  border-radius: var(--r-md);
  padding: 6px 12px;
  font-size: var(--fs-label);
  font-weight: 600;
  cursor: pointer;
  color: var(--text-secondary);
  transition:
    background-color var(--dur-fast) var(--ease),
    color var(--dur-fast) var(--ease);
}

.redo:hover:not(:disabled) {
  background: var(--wash-active);
  color: var(--text-primary);
}

.redo:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.no-models {
  color: var(--text-muted);
}
</style>
