<script setup lang="ts" generic="T extends string">
// 胶囊分段控件(97 号票,全站第一个):一排互斥选项里选一个 —— 容器是输入
// 面底色的胶囊,选中段提亮一档加白字。不做白底实心:白底只留给主操作
// (95 号票「解禁纯白,限定用途」)。选中值住调用方(v-model),自身无状态;
// 顶栏「画布 / 列表」与列表视图的类型胶囊共用本件。
// 语义取 role="group" + aria-pressed(一组切换按钮)而不是 tablist:分段切的
// 是筛选或视图,没有配套的 tabpanel。原生 button,Tab 逐段可达、Enter /
// 空格触发,焦点环走全局 :focus-visible,不另写键盘处理。
defineProps<{
  options: readonly { value: T; label: string }[]
  modelValue: T
  /** 无障碍名称:分段控件脱离上下文读不出含义(如「节点类型」「视图」)。 */
  ariaLabel?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [value: T]
}>()
</script>

<template>
  <div
    class="segmented"
    role="group"
    :aria-label="ariaLabel"
  >
    <button
      v-for="option in options"
      :key="option.value"
      type="button"
      :aria-pressed="option.value === modelValue"
      @click="emit('update:modelValue', option.value)"
    >
      {{ option.label }}
    </button>
  </div>
</template>

<style scoped>
/* 容器 = 输入面(95 号票:比浮面亮半档的「被照到」)+ 1px 控件边界外缘 +
   胶囊圆角;内嵌 3px 让选中段的提亮块与外缘之间留出一圈容器色。 */
.segmented {
  display: inline-flex;
  gap: 2px;
  padding: 3px;
  border: 1px solid var(--line-control);
  border-radius: var(--r-pill);
  background: rgba(var(--surface-raised-rgb), 0.92);
}

/* 未选段静默(透明底 + 次级字);hover 才提亮一档,真指针环境才生效。 */
.segmented button {
  border: none;
  border-radius: var(--r-pill);
  padding: 4px 12px;
  background: transparent;
  color: var(--text-secondary);
  font: inherit;
  font-size: var(--fs-label);
  font-weight: 600;
  line-height: 1.4;
  cursor: pointer;
  transition:
    background-color var(--dur-fast) var(--ease),
    color var(--dur-fast) var(--ease);
}

@media (hover: hover) and (pointer: fine) {
  .segmented button:hover {
    background: var(--wash-soft);
    color: var(--text-primary);
  }
}

/* 选中段:提亮一档(wash-active)+ 白字。写在 hover 规则之后 —— 既悬停又
   选中时选中态说话。 */
.segmented button[aria-pressed='true'],
.segmented button[aria-pressed='true']:hover {
  background: var(--wash-active);
  color: var(--text-primary);
}
</style>
