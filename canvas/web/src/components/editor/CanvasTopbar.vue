<script setup lang="ts">
// 画布顶栏(58 号票阶段一自 CanvasEditorView 抽出):面包屑「IP 名 / 画布名」
// + 画布改名(表单态内聚在本组件)+ 自动保存状态 + 在途任务计数。
// 改名提交上抛给视图调 API;返回上抛由视图路由。91 号票 +「助手」按钮:
// 桌宠(92 号票)缺位时的画布助手面板入口,点击上抛由视图开关面板。
// 92 号票 +「桌宠」开关:收起/唤出桌宠(收起 = 不渲染;状态按画布存
// localStorage,视图持有 petCollapsed 并持久)。
// 97 号票 +「画布 / 列表」分段:画布名之后、改名表单态之外常驻;选中值是
// 视图状态的只读镜像,点段上抛(视图住 listView),本组件不持视图状态。
// 列表视图下右侧只留保存状态。
import { computed, ref } from 'vue'

import CanvasSegmented from './CanvasSegmented.vue'

const props = defineProps<{
  ipId: number
  ipName: string
  canvasName: string
  saveState: string
  taskActiveCount: number
  /** 桌宠当前是否收起(按钮文案随之切换)。 */
  petCollapsed?: boolean
  /** 当前是否在列表视图(97 号票):true =「列表」段选中,右侧只留保存状态。 */
  listView: boolean
}>()

const emit = defineEmits<{
  back: []
  rename: [draft: string]
  assistant: []
  togglePet: []
  /** 「画布 / 列表」分段:请求切到哪个视图(true = 列表)。 */
  'update:listView': [listView: boolean]
}>()

const renaming = ref(false)
const renameDraft = ref('')

/** 「画布 / 列表」两段(顺序即渲染序)。 */
const VIEW_OPTIONS = [
  { value: 'canvas', label: '画布' },
  { value: 'list', label: '列表' },
]

const saveLabel = computed(() => {
  switch (props.saveState) {
    case 'dirty':
      return '有未保存的更改'
    case 'saving':
      return '保存中…'
    case 'saved':
      return '已保存'
    case 'error':
      return '保存失败,将自动重试'
    case 'conflict':
      return '版本冲突'
    default:
      return '所有更改已保存'
  }
})

function commitRename(): void {
  renaming.value = false
  emit('rename', renameDraft.value)
}

/** Escape 取消改名:全局键盘纪律(58 号票前为视图内联状态),由视图的
 * onGlobalKeydown 调用;返回是否发生了取消。 */
function cancelRenaming(): boolean {
  if (!renaming.value) {
    return false
  }
  renaming.value = false
  return true
}

defineExpose({ cancelRenaming })
</script>

<template>
  <header class="topbar">
    <!-- 50 号票面包屑:「IP 名 / 画布名」,IP 段点击回详情页;53 号票 A 段
         撤类型徽章 —— 画布回归通用,类型不再展示。 -->
    <button
      class="ghost breadcrumb-ip"
      type="button"
      :title="ipId > 0 ? `回到「${ipName || 'IP'}」详情` : '回到 IP 列表'"
      @click="emit('back')"
    >
      ← {{ ipId > 0 && ipName ? ipName : 'IP 列表' }}
    </button>
    <span
      v-if="ipId > 0 && ipName"
      class="breadcrumb-sep"
    >/</span>

    <template v-if="renaming">
      <form
        class="rename-form"
        @submit.prevent="commitRename"
      >
        <input
          v-model="renameDraft"
          type="text"
          maxlength="128"
          autofocus
        >
        <button
          class="primary"
          type="submit"
        >
          保存
        </button>
        <button
          class="ghost"
          type="button"
          @click="renaming = false"
        >
          取消
        </button>
      </form>
    </template>
    <template v-else>
      <button
        class="title"
        type="button"
        title="点击重命名"
        @click="renaming = true; renameDraft = canvasName"
      >
        {{ canvasName || '未命名画布' }}
      </button>
    </template>

    <!-- 97 号票:「画布 / 列表」分段 —— 改名表单的 v-if / v-else 之外,改名态
         与常驻态都紧跟画布名。选中值是视图状态的只读镜像,点段上抛。 -->
    <CanvasSegmented
      :options="VIEW_OPTIONS"
      :model-value="listView ? 'list' : 'canvas'"
      aria-label="画布视图"
      @update:model-value="emit('update:listView', $event === 'list')"
    />

    <!-- 右侧组:常驻的包裹元素(没有 v-if),右对齐的支点在它身上 —— 列表视图
         下「助手」「收起桌宠」与在途任务数都不渲染,保存状态仍贴右缘。 -->
    <div class="topbar-right">
      <button
        v-if="!listView"
        class="ghost assistant-toggle"
        type="button"
        title="画布助手:对话修改画布(建/改/删节点、连线、触发生成)"
        @click="emit('assistant')"
      >
        助手
      </button>

      <!-- 92 号票:桌宠收起/唤出开关(收起 = 不渲染;状态按画布记忆)。 -->
      <button
        v-if="!listView"
        class="ghost pet-toggle"
        type="button"
        :title="petCollapsed ? '唤出画布桌宠' : '收起画布桌宠'"
        @click="emit('togglePet')"
      >
        {{ petCollapsed ? '唤出桌宠' : '收起桌宠' }}
      </button>

      <span
        class="save-state"
        :data-state="saveState"
      >
        {{ saveLabel }}
      </span>

      <span
        v-if="taskActiveCount > 0 && !listView"
        class="task-state"
      >
        生成中 {{ taskActiveCount }} 个任务…
      </span>
    </div>
  </header>
</template>

<style scoped>
.breadcrumb-sep {
  color: var(--text-faint);
  font-size: var(--fs-body);
  margin: 0 -4px;
}

.topbar {
  display: flex;
  align-items: center;
  gap: var(--sp-lg);
  padding: 10px 20px;
  border-bottom: 1px solid var(--line-section);
  background: rgba(var(--surface-panel-rgb), 0.9);
}

/* 按钮基形只管形态、不管描边:scoped 编译后 `X button[data-v]` 比
   `.ghost[data-v]` 多一位元素权重,基形若写 border: none 会恒胜次要按钮的
   描边(95 号票前「← IP / 助手 / 桌宠开关」的描边就是这么被压没的)。
   描边归各变体自己声明:.ghost 有 1px line-control,画布名与主操作无。 */
.topbar button {
  border-radius: var(--r-md);
  padding: 7px 12px;
  font-size: var(--fs-label);
  cursor: pointer;
  transition:
    background-color var(--dur-fast) var(--ease),
    border-color var(--dur-fast) var(--ease),
    color var(--dur-fast) var(--ease);
}

.title {
  background: transparent;
  border: none;
  color: inherit;
  font-size: var(--fs-title);
  font-weight: 600;
}

.title:hover {
  background: var(--wash-soft);
}

/* 不撑满剩余宽度(97 号票):表单一撑满,紧随其后的「画布 / 列表」分段在
   改名态会被推到右侧、改完名又跳回画布名旁;右对齐由 .topbar-right 自己
   负责,不再借表单占位。
   表单宽度 = 内容宽 = 输入框 320 + 两道间距 + 两个按钮的自然宽(不写死数字)。
   它是顶栏里 flex: 0 1 auto 的 flex item,要让开的宽度全从这里出:min-width: 0
   覆盖 flex item 缺省的自动最小宽,否则表单根本缩不动。 */
.rename-form {
  display: flex;
  gap: var(--sp-sm);
  min-width: 0;
}

/* 改名态下顶栏上只有输入框能让位:其余各件(面包屑 / 分段控件 / 右侧组)不
   收缩 —— 否则顶栏一窄它们会跟着缩、被挤成逐字换行。空间不够时先缩输入框,
   再不够就溢出(最低可用档以下不做兜底)。 */
.topbar:has(> .rename-form) > :not(.rename-form) {
  flex-shrink: 0;
}

/* 输入框宽 320px、顶栏过窄时可缩(此前靠 flex: 1 + max-width 在撑满的表单里
   长到 320)。320 写成 width 而不是 flex-basis:浏览器把子项的 width 计入父级的
   内容宽,不计 flex-basis —— 写 flex: 0 1 320px 时表单只拿到输入框的内在宽
   (约 180px),再让表单内各项按比例收缩,两个按钮被压成单字换行(真实页面
   复验抓到的回归)。min-width: 0 同理覆盖自动最小宽,缩的时候才轮得到它。 */
.rename-form input {
  flex: 0 1 auto;
  width: 320px;
  min-width: 0;
  background: var(--wash-soft);
  border: 1px solid var(--line-control);
  border-radius: var(--r-md);
  padding: 7px 10px;
  color: inherit;
  font-size: var(--fs-body);
  transition: border-color var(--dur-fast) var(--ease);
}

.rename-form input:focus {
  border-color: var(--line-selected);
  outline: none;
}

/* 两个按钮不收缩、不换行:宽度是自然宽,高度与常态按钮一致。 */
.rename-form button {
  flex: none;
  white-space: nowrap;
}

/* 右侧组(助手 / 桌宠开关 / 保存状态 / 在途任务数):间距与顶栏本体同档。
   右对齐的支点在这个常驻的包裹元素上,不在「助手」按钮上 —— 97 号票起
   列表视图下助手按钮不渲染,支点若还在它身上,保存状态会贴到分段控件
   右边。 */
.topbar-right {
  display: flex;
  align-items: center;
  gap: var(--sp-lg);
  margin-left: auto;
}

.assistant-toggle {
  font-weight: 600;
}

/* 92 号票:桌宠开关紧随助手入口,同族弱按钮 —— 字重与相邻的
   assistant-toggle 同档 600(两者是顶栏上的一组开关,视觉成对;
   500 不在 DESIGN.md 字档 400/600/700 内,评审修复归档)。 */
.pet-toggle {
  font-weight: 600;
}

.save-state {
  margin-left: 0;
  color: var(--text-muted);
  font-size: var(--fs-body);
}

/* 已保存态用次级字色而不是绿(38 号票评审:绿色与图片节点/在途任务
   撞色,状态色不该占用类型色)。 */
.save-state[data-state='saved'] {
  color: var(--text-secondary);
}

.save-state[data-state='error'],
.save-state[data-state='conflict'] {
  color: var(--danger);
}

/* 在途任务 = 活动态,用工作灯蓝(95 号票起它只在干活时亮),不再与图片
   节点的绿色共用。 */
.task-state {
  color: var(--accent);
  font-size: var(--fs-body);
  white-space: nowrap;
}

.primary {
  background: var(--primary);
  color: var(--primary-ink);
  border: none;
  font-weight: 700;
}

.primary:hover {
  background: var(--primary-hover);
}

/* 次要按钮(95 号票):同底 + line-control 描边的 8px 圆角方块,hover 升
   line-action。「← IP 名」「助手」「收起桌宠」与改名「取消」都是它。 */
.ghost {
  background: transparent;
  border: 1px solid var(--line-control);
  color: var(--text-secondary);
}

.ghost:hover {
  border-color: var(--line-action);
  background: var(--wash-soft);
  color: var(--text-primary);
}
</style>
