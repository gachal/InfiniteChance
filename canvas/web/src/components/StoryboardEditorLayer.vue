<script setup lang="ts">
// 絵コンテ全屏编辑层(53 号票,预演台编辑层 40 号票范式):编辑器级单
// 实例浮层(Teleport 到 body,ADR 0002 同族),全屏遮挡时画布不卸载,
// cut 改动整包走 scene-change → updateNodeData → autosave 落盘链。
// 垂直 cut 列表:序号(显示时生成 1..N,不持久)+ 画面槽(共享组件
// StoryboardFrameSlot:素材库/上传/落图/生成四入口)+ 时长输入(失焦夹紧)+
// 台词/音效多行 + 景别 chip 组(67 号票,白名单单选)+ 运镜 chip 组
// (前端白名单多选)+ 出场角色标注(67 号票,本 IP 角色目录多选浮层,
// AgentNode 角色 chip 同范式;只存引用不存快照,目录刷新即变)+ 一行
// 备注 + 生成视频/上移/下移/删除;底部「+ cut」。cut 可删到空(板是画布
// 工作件非库实体);排序用按钮不做拖拽(40 号票编辑层手势冲突教训)。
// 73 号票:cut 列表之前加板级「全片基调」多行文本域(brief,三段写法
// 视觉基调/场景与空间坐标/音效总纲),随 scene-change 整包落盘。
// 83 号票:出场角色 chip 内逐角色变体下拉(cut→变体精确绑定,只存引用
// 不存快照;所选变体已删解析回落默认变体并显示回落态)。
// Esc/返回按钮双路等价,Esc 刻意走元素级(层上可再开编辑器级灯箱,两层
// 同听 window 会一次全关)。素材挑选面板(AssetPicker)挂在层右缘:点选
// 即设为本 cut 画面,再点取消。
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'

import type { AssetRecord, CharacterRecord } from '@infinitechance/api'

import type { StoryboardCut, StoryboardNodeData } from '../graph'
import {
  CAMERA_MOVE_OPTIONS,
  SHOT_SIZE_OPTIONS,
  appendCut,
  clampSecondsInput,
  moveCut,
  pruneCutVariantOrphans,
  removeCut,
  setCutVariantBinding,
  setShotSize,
  toggleCameraMove,
} from '../storyboard'
import { toggleCharacterChip } from '../characters'
import { resolveCutVariant } from '../sheet'
import { followMove, followRemove } from '../list'
import AssetPicker from './AssetPicker.vue'
import StoryboardFrameSlot from './StoryboardFrameSlot.vue'

const props = defineProps<{
  data: StoryboardNodeData
  /** 「本 IP」归属(素材挑选面板的 scope=ip 缺省;编辑器传画布 IP)。 */
  ipId?: number
  /** 本机上传在途(编辑器级状态),画面槽上传按钮随之禁用。 */
  uploading: boolean
  /** 本 IP 角色目录(67 号票出场角色标注的候选清单;画布 IP 缺角色时
   * 浮层落空态引导)。 */
  characters: CharacterRecord[]
}>()

const emit = defineEmits<{
  /** cut/板名/全片基调整包变更,编辑器 updateNodeData 落盘(数组换新;
   * brief 同包替换,73 号票)。 */
  'scene-change': [patch: { title: string; cuts: StoryboardCut[]; brief?: string }]
  /** 画面槽本机上传:编辑器入库后按素材 id 回填本 cut。 */
  upload: [cutIndex: number, file: File]
  /** 落图节点:cut 画面落为图片节点并连线(编辑器处理)。 */
  drop: [cutIndex: number]
  /** 分镜画面直通生成:编辑器落空图片节点 + 来源边,打开生成对话框预填
   * (画面描述/景别;人工确认后才发送),任务成功后产物素材自动回填本
   * cut —— 生成即配画,不必再经素材库挑一遍。 */
  'generate-frame': [cutIndex: number]
  /** cut→视频直通(67 号票):编辑器落空视频节点 + 来源边,打开生成
   * 对话框预填(人工确认后才发送),本层随之关闭让位对话框。 */
  'generate-video': [cutIndex: number]
  /** 关闭编辑层,返回画布(原位不丢)。 */
  close: []
}>()

/** cut 数据统一出口:整包上抛(数组换新,纯函数纪律),由编辑器落盘。
 * brief 默认带 props.data.brief(73 号票全片基调;旧板无字段时缺省空串,
 * 编辑过一次即落键)。 */
function emitScene(
  patch: Partial<{ title: string; cuts: StoryboardCut[]; brief: string }> = {},
): void {
  emit('scene-change', {
    title: patch.title ?? props.data.title ?? '',
    cuts: patch.cuts ?? props.data.cuts,
    brief: patch.brief ?? props.data.brief ?? '',
  })
}

/** 全片基调多行编辑(73 号票定案 B):层顶部文本域,随 scene-change 整包
 * 落盘;brief 非空时直通拼装恒拼「全片基调:」段(不受「带 IP 风格」
 * 开关管)。 */
function onBriefInput(value: string): void {
  emitScene({ brief: value })
}

function patchCut(index: number, patch: Partial<StoryboardCut>): void {
  emitScene({ cuts: props.data.cuts.map((c, i) => (i === index ? { ...c, ...patch } : c)) })
}

function onLinesInput(index: number, value: string): void {
  patchCut(index, { lines: value })
}

function onSecondsBlur(index: number, raw: string): void {
  // 时长失焦夹紧:空/非法回到未填(汇总时跳过),负数/越界/小数夹紧取整。
  patchCut(index, { seconds: clampSecondsInput(raw) })
}

function onNoteInput(index: number, value: string): void {
  patchCut(index, { note: value })
}

function onCameraChip(index: number, move: string): void {
  const cut = props.data.cuts[index]
  if (cut) {
    patchCut(index, toggleCameraMove(cut, move))
  }
}

function onShotChip(index: number, shot: string): void {
  const cut = props.data.cuts[index]
  if (cut) {
    patchCut(index, setShotSize(cut, shot))
  }
}

// ---- 出场角色标注(67 号票):本 IP 角色目录多选浮层(AgentNode 角色
// chip 同范式),点选即标注、再点取消,连选保持浮层开着;chip 可删。
// 只存角色 id 不存快照 —— 目录里已删/跨 IP 的悬空 id 随目录刷新收回
// (AgentNode 悬空收回同语义)。生成注入二期,本票只落标注字段。
// 83 号票:chip 内逐角色加变体下拉(cut→变体精确绑定),选项按本 IP
// 角色目录实时取;所选变体已删时解析回落默认变体(resolveCutVariant)
// 并显示回落态,悬空绑定键保留待用户换档覆写(不静默清洗)。

/** 正在标注出场角色的 cut 下标(null = 浮层关着)。 */
const castFor = ref<number | null>(null)

function toggleCastOverlay(index: number): void {
  castFor.value = castFor.value === index ? null : index
}

/** 已选角色的 chip 投影(评审修复轮收敛:每角色一次 resolveCutVariant,
 * 徽记/v-for/下拉值/回落徽记共用同一份 —— 此前下拉值与回落态各自解析,
 * 每角色 chip 三次)。无绑定 = 跟随默认变体(值 0、无回落态),不调解析;
 * 绑定可解析 = 绑定变体 id;绑定已删 = 值 0 + 回落态(resolveCutVariant
 * 已回落默认变体)。 */
interface CastChip {
  character: CharacterRecord
  variantValue: number
  variantFellBack: boolean
}

function buildCastChips(cut: StoryboardCut, characters: CharacterRecord[]): CastChip[] {
  const chips: CastChip[] = []
  for (const id of cut.character_ids ?? []) {
    const c = characters.find((ch) => ch.id === id)
    if (!c) {
      continue
    }
    const bound = cut.character_variants?.[c.id]
    if (bound === undefined) {
      chips.push({ character: c, variantValue: 0, variantFellBack: false })
      continue
    }
    const { variant, fellBack } = resolveCutVariant(c, bound)
    chips.push({
      character: c,
      variantValue: fellBack ? 0 : variant?.id ?? 0,
      variantFellBack: fellBack,
    })
  }
  return chips
}

/** 逐 cut 的 chips(cuts 变更整体重算;模板徽记/v-for 共用同一份,不再
 * 重复解析)。目录里找不到的悬空 id 不显示,由下方 watch 收回。 */
const castChipList = computed(() =>
  props.data.cuts.map((cut) => buildCastChips(cut, props.characters)),
)

function onCastChip(index: number, characterId: number): void {
  const cut = props.data.cuts[index]
  if (!cut) {
    return
  }
  const removing = (cut.character_ids ?? []).includes(characterId)
  // 移除角色标注时随手清掉它的变体绑定(setCutVariantBinding 清到空整键
  // 不落);新增标注不动绑定簿(无映射 = 跟随默认变体)。
  patchCut(index, {
    character_ids: toggleCharacterChip(cut.character_ids ?? [], characterId),
    ...(removing
      ? { character_variants: setCutVariantBinding(cut.character_variants, characterId, 0) }
      : {}),
  })
}

function onCastVariantChange(index: number, characterId: number, raw: string): void {
  const cut = props.data.cuts[index]
  if (!cut) {
    return
  }
  patchCut(index, {
    character_variants: setCutVariantBinding(cut.character_variants, characterId, Number(raw)),
  })
}

// 目录刷新后把各 cut 的悬空角色 id 收回(只在真有悬空时整包上抛,避免
// 无谓落盘)。83 号票:角色标注被收回时,其变体绑定条目随之孤儿收回
// (pruneCutVariantOrphans,角色不在场绑定无主);「变体已删但角色仍在
// 场」的绑定键保留 —— 编辑层要显示回落态,不在此清洗。
watch(
  () => props.characters,
  (list) => {
    const dangling = props.data.cuts.some((c) =>
      (c.character_ids ?? []).some((id) => !list.some((ch) => ch.id === id)),
    )
    if (!dangling) {
      return
    }
    emitScene({
      cuts: props.data.cuts.map((c) => {
        const ids = c.character_ids
        if (!ids) {
          return c
        }
        const kept = ids.filter((id) => list.some((ch) => ch.id === id))
        const variants = pruneCutVariantOrphans(c.character_variants, kept)
        return kept.length === ids.length && variants === c.character_variants
          ? c
          : { ...c, character_ids: kept, character_variants: variants }
      }),
    })
  },
)

function addCut(): void {
  emitScene({ cuts: appendCut(props.data.cuts) })
}

function removeCutAt(index: number): void {
  // 无「最后不可删」守卫:cut 可删到空(与角色变体守卫相反,53 号票定案)。
  emitScene({ cuts: removeCut(props.data.cuts, index) })
  // 面板下标跟随(与ネーム层同语义,list.ts 纯函数):删的正是面板行 →
  // 关面板;删更早的 cut → 面板行前移一位,不静默改绑下一 cut(评审修复)。
  pickerFor.value = followRemove(pickerFor.value, index)
  castFor.value = followRemove(castFor.value, index)
}

function moveCutAt(index: number, delta: -1 | 1): void {
  const moved = moveCut(props.data.cuts, index, delta)
  emitScene({ cuts: moved })
  // 未动(越界交换)面板不动;动了则被移行跟到新位、被换的相邻行同步换位
  // (list.ts followMove,评审修复补齐相邻行跟随)。
  const p = pickerFor.value
  if (moved !== props.data.cuts && p !== null) {
    pickerFor.value = followMove(p, index, delta)
  }
  const c = castFor.value
  if (moved !== props.data.cuts && c !== null) {
    castFor.value = followMove(c, index, delta)
  }
}

// ---- 素材挑选面板(层右缘,AssetPicker 复用)----

/** 正在挑画面的 cut 下标(null = 面板关着)。 */
const pickerFor = ref<number | null>(null)

function openPicker(index: number): void {
  pickerFor.value = pickerFor.value === index ? null : index
}

/** 已选高亮 = 当前 cut 的画面素材;点选即设置(再点取消),无专用
 * 「设为分镜画面」动作(53 号票零新交互)。 */
const pickerSelectedIds = computed<number[]>(() => {
  const i = pickerFor.value
  if (i === null) {
    return []
  }
  const assetId = props.data.cuts[i]?.asset_id ?? 0
  return assetId > 0 ? [assetId] : []
})

function onPickerToggle(a: AssetRecord): void {
  const i = pickerFor.value
  if (i === null) {
    return
  }
  const current = props.data.cuts[i]?.asset_id ?? 0
  patchCut(i, { asset_id: current === a.id ? 0 : a.id })
}

// ---- 打开时收焦点、Esc 关闭并归还(PrevizEditorLayer 同款)----

const rootEl = ref<HTMLDivElement | null>(null)
let opener: HTMLElement | null = null

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    // 层内浮层开着时先收浮层(右缘面板 Esc 纪律同款):出场角色浮层 →
    // 素材挑选面板 → 关层。
    if (castFor.value !== null) {
      castFor.value = null
      return
    }
    if (pickerFor.value !== null) {
      pickerFor.value = null
      return
    }
    emit('close')
  }
}

onMounted(() => {
  opener = (document.activeElement as HTMLElement | null) ?? null
  rootEl.value?.focus()
})
onBeforeUnmount(() => {
  opener?.focus?.()
})
</script>

<template>
  <Teleport to="body">
    <div
      ref="rootEl"
      class="layer"
      tabindex="-1"
      @keydown.esc="onKeydown"
    >
      <header class="bar">
        <button
          class="back"
          type="button"
          title="关闭分镜编辑,返回画布(Esc)"
          @click="emit('close')"
        >
          ← 返回画布
        </button>
        <span class="title">
          分镜<span v-if="data.title"> · {{ data.title }}</span>
        </span>
        <span class="meta">{{ data.cuts.length }} cut</span>
      </header>

      <div class="body">
        <div class="cuts">
          <!-- 全片基调(73 号票,板级):多行三段写法 —— 视觉基调(场景
               氛围/色彩光源)/ 场景与空间坐标(地点、各主体站位、机位
               相对动作的方位、同框纪律)/ 音效总纲(底/中/顶层分层);
               brief 非空时 cut→视频/图片直通在画面风格段之后恒拼
               「全片基调:」段,不受「带 IP 风格」开关管。 -->
          <label class="field brief">
            <span>全片基调</span>
            <textarea
              :value="data.brief ?? ''"
              rows="4"
              placeholder="全片基调(可选,多行三段):①视觉基调——氛围、色彩光源;②场景与空间坐标——地点布局、各主体站位、机位相对动作的方位、同框纪律;③音效总纲——底层/中层/顶层分层"
              @input="onBriefInput(($event.target as HTMLTextAreaElement).value)"
            />
          </label>

          <p
            v-if="data.cuts.length === 0"
            class="empty"
          >
            空板 —— cut 可删到空;按下方「+ cut」继续分镜。
          </p>

          <section
            v-for="(cut, i) in data.cuts"
            :key="i"
            class="cut"
          >
            <div class="cut-no">
              {{ i + 1 }}
            </div>

            <div class="cut-main">
              <div class="cut-frame">
                <StoryboardFrameSlot
                  :asset-id="cut.asset_id"
                  :uploading="uploading"
                  @pick="openPicker(i)"
                  @upload="emit('upload', i, $event)"
                  @drop="emit('drop', i)"
                  @generate="emit('generate-frame', i)"
                />
              </div>

              <div class="cut-fields">
                <div class="field-row">
                  <label class="field seconds">
                    <span>时长(秒)</span>
                    <input
                      type="text"
                      inputmode="decimal"
                      :value="cut.seconds ?? ''"
                      placeholder="未定"
                      title="失焦夹紧:空 = 未定(汇总跳过),负数/越界/小数取整夹紧"
                      @change="onSecondsBlur(i, ($event.target as HTMLInputElement).value)"
                    >
                  </label>
                  <span class="field note">
                    <span>备注</span>
                    <input
                      type="text"
                      :value="cut.note"
                      placeholder="一行备注(可选)"
                      @input="onNoteInput(i, ($event.target as HTMLInputElement).value)"
                    >
                  </span>
                </div>

                <label class="field lines">
                  <span>台词 / 音效</span>
                  <textarea
                    :value="cut.lines"
                    rows="3"
                    placeholder="台词、音效、音乐注记(多行)"
                    @input="onLinesInput(i, ($event.target as HTMLTextAreaElement).value)"
                  />
                </label>

                <!-- 景别(67 号票):白名单单选 —— 一个镜头一个景别,与
                     运镜多选区分;点已选清除(可回到未定)。 -->
                <div class="field shot">
                  <span>景别</span>
                  <div class="chips">
                    <button
                      v-for="s in SHOT_SIZE_OPTIONS"
                      :key="s"
                      type="button"
                      class="chip"
                      :class="{ on: cut.shot === s }"
                      :title="cut.shot === s ? `取消「${s}」` : `设为「${s}」`"
                      @click="onShotChip(i, s)"
                    >
                      {{ s }}
                    </button>
                  </div>
                </div>

                <div class="field camera">
                  <span>运镜</span>
                  <div class="chips">
                    <button
                      v-for="m in CAMERA_MOVE_OPTIONS"
                      :key="m"
                      type="button"
                      class="chip"
                      :class="{ on: cut.camera_moves.includes(m) }"
                      :title="cut.camera_moves.includes(m) ? `移除「${m}」` : `加「${m}」`"
                      @click="onCameraChip(i, m)"
                    >
                      {{ m }}
                    </button>
                  </div>
                </div>

                <!-- 出场角色(67 号票):标注入口 = 多选浮层,点选即标注
                     (连选不收浮层),已选成可删 chip;引用角色库不存快照,
                     生成注入二期。83 号票:chip 内逐角色变体下拉(cut→变体
                     精确绑定,「默认变体」档 = 清绑定;所选变体已删显示
                     回落徽记,解析已回落默认变体)。 -->
                <div class="field cast">
                  <span>出场角色</span>
                  <div class="cast-row">
                    <button
                      type="button"
                      class="cast-toggle"
                      :class="{ on: castFor === i }"
                      :title="castFor === i ? '收起角色目录' : '标注本镜头出场角色(可多选)'"
                      @click="toggleCastOverlay(i)"
                    >
                      从角色目录标注{{ castChipList[i]?.length ? `(${castChipList[i]?.length})` : '' }}
                    </button>
                    <span
                      v-for="chip in castChipList[i] ?? []"
                      :key="chip.character.id"
                      class="cast-chip"
                    >
                      <span
                        class="cast-name"
                        :title="chip.character.alias ? `${chip.character.name}(${chip.character.alias})` : chip.character.name"
                      >{{ chip.character.name }}</span>
                      <select
                        class="cast-variant"
                        :value="chip.variantValue"
                        :aria-label="`${chip.character.name}的变体`"
                        :title="chip.variantFellBack ? '所选变体已删,取图已回落默认变体' : '本镜头取该变体的设定图;默认变体 = 不指定'"
                        @change="onCastVariantChange(i, chip.character.id, ($event.target as HTMLSelectElement).value)"
                      >
                        <option
                          :value="0"
                          title="不指定变体,取图跟随默认变体"
                        >
                          默认变体
                        </option>
                        <option
                          v-for="v in chip.character.variants"
                          :key="v.id"
                          :value="v.id"
                        >
                          {{ v.name }}
                        </option>
                      </select>
                      <span
                        v-if="chip.variantFellBack"
                        class="cast-fallback"
                        title="所选变体已删,取图已回落默认变体;换档后解除"
                      >回落</span>
                      <button
                        type="button"
                        class="cast-x"
                        title="移除本角色的出场标注"
                        @click="onCastChip(i, chip.character.id)"
                      >
                        ×
                      </button>
                    </span>
                  </div>
                  <!-- 角色目录多选浮层(AgentNode 角色浮层同形):连选 +
                       已选高亮;空目录落引导态。 -->
                  <div
                    v-if="castFor === i"
                    class="cast-overlay"
                  >
                    <ul class="cast-list">
                      <li
                        v-for="c in characters"
                        :key="c.id"
                        :class="{ on: (cut.character_ids ?? []).includes(c.id) }"
                        @mousedown.prevent="onCastChip(i, c.id)"
                      >
                        <span class="cast-line">
                          <span class="cast-item-name">{{ c.name }}<template v-if="c.alias">({{ c.alias }})</template></span>
                          <span
                            v-if="(cut.character_ids ?? []).includes(c.id)"
                            class="cast-badge"
                          >已选</span>
                        </span>
                        <span
                          v-if="c.description"
                          class="cast-desc"
                        >{{ c.description }}</span>
                      </li>
                      <li
                        v-if="characters.length === 0"
                        class="cast-empty"
                      >
                        本 IP 还没有角色,先到 IP 详情页创建
                      </li>
                    </ul>
                  </div>
                </div>
              </div>
            </div>

            <div class="cut-actions">
              <button
                type="button"
                class="primary"
                title="落空视频节点并连线,打开生成对话框预填(画面自动进首帧、时长预填本 cut 秒数;人工确认后才发送)"
                @click="emit('generate-video', i)"
              >
                生成视频
              </button>
              <button
                type="button"
                :disabled="i === 0"
                title="上移本 cut(序号自动重排)"
                @click="moveCutAt(i, -1)"
              >
                ↑ 上移
              </button>
              <button
                type="button"
                :disabled="i === data.cuts.length - 1"
                title="下移本 cut(序号自动重排)"
                @click="moveCutAt(i, 1)"
              >
                ↓ 下移
              </button>
              <button
                type="button"
                class="danger"
                title="删除本 cut(板可删到空;素材行不动)"
                @click="removeCutAt(i)"
              >
                删除
              </button>
            </div>
          </section>

          <button
            class="add-cut"
            type="button"
            title="追加一个空 cut"
            @click="addCut"
          >
            + cut
          </button>
        </div>

        <!-- 素材挑选面板挂层右缘(AssetPicker 复用,scope=ip 缺省):
             点选即设为正在编辑的 cut 画面,再点取消。 -->
        <AssetPicker
          v-if="pickerFor !== null"
          :key="`storyboard-picker-${pickerFor}`"
          class="layer-picker"
          title="选为分镜画面"
          :kind-whitelist="['image']"
          hint="点选设为本 cut 画面,再点一次取消;生成产物即素材行,按最近使用排序就近可得。"
          :selected-asset-ids="pickerSelectedIds"
          :ip-id="ipId"
          @toggle="onPickerToggle"
          @close="pickerFor = null"
        />
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.layer {
  position: fixed;
  inset: 0;
  z-index: var(--z-editor-layer);
  display: flex;
  flex-direction: column;
  background: var(--bg-layer);
  color: var(--text-bright);
  font-size: var(--fs-body);
  animation: layer-in var(--dur) var(--ease);
}

.layer:focus {
  outline: none;
}

/* ---- 顶栏 ---- */

.bar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 14px;
  border-bottom: 1px solid var(--line-section);
  background: rgba(var(--surface-card-rgb), 0.95);
}

.bar .title {
  font-weight: 600;
  color: var(--orange);
}

.bar .meta {
  color: var(--text-muted);
  font-size: var(--fs-label);
}

.bar button {
  border: 1px solid var(--line-control);
  border-radius: var(--r-md);
  padding: 6px 12px;
  font-size: var(--fs-label);
  cursor: pointer;
  background: var(--wash-soft);
  color: var(--text-bright);
  white-space: nowrap;
}

.bar button:hover {
  border-color: rgba(var(--orange-rgb), 0.6);
}

/* 返回钮是这一层的出口:悬停取选中档,压过同栏类型色钮的 0.6——取
   --line-action(0.28)会比它们淡,层级就反了。 */
.bar .back:hover {
  border-color: var(--line-selected);
}

/* ---- 主体:垂直 cut 列表 ---- */

.body {
  position: relative;
  flex: 1;
  display: flex;
  min-height: 0;
}

.cuts {
  flex: 1;
  min-width: 0;
  overflow-y: auto;
  padding: 16px 16px 28px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  max-width: 900px;
  margin: 0 auto;
  width: 100%;
  box-sizing: border-box;
}

.empty {
  margin: 0;
  color: var(--text-muted);
}

.cut {
  display: grid;
  grid-template-columns: 36px 1fr;
  gap: 12px;
  border: 1px solid var(--line-control);
  border-radius: var(--r-xl);
  padding: 12px;
  background: var(--wash-subtle);
}

.cut-no {
  display: grid;
  place-items: start center;
  padding-top: 4px;
  font-size: 16px;
  font-weight: 700;
  color: var(--orange);
}

.cut-main {
  display: grid;
  grid-template-columns: 240px 1fr;
  gap: 14px;
  min-width: 0;
}

.cut-fields {
  display: grid;
  gap: 10px;
  align-content: start;
  min-width: 0;
}

.field {
  display: grid;
  gap: 4px;
  font-size: var(--fs-label);
  color: var(--text-muted);
}

.field input,
.field textarea {
  background: var(--wash-soft);
  border: 1px solid var(--line-control);
  border-radius: var(--r-md);
  padding: 6px 10px;
  color: inherit;
  font-size: var(--fs-body);
  width: 100%;
  box-sizing: border-box;
}

.field textarea {
  resize: vertical;
  white-space: pre-wrap;
}

.field input:focus,
.field textarea:focus {
  outline: none;
  border-color: rgba(var(--orange-rgb), 0.6);
}

.field-row {
  display: grid;
  grid-template-columns: 110px 1fr;
  gap: 10px;
}

.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.chip {
  border: 1px solid var(--line-control);
  border-radius: var(--r-pill);
  padding: 3px 12px;
  font-size: var(--fs-label);
  cursor: pointer;
  background: transparent;
  color: var(--text-secondary);
}

.chip:hover {
  border-color: rgba(var(--orange-rgb), 0.6);
}

.chip.on {
  background: rgba(var(--orange-rgb), 0.18);
  border-color: rgba(var(--orange-rgb), 0.65);
  color: var(--orange);
  font-weight: 600;
}

/* ---- 出场角色(67 号票):标注按钮 + 已选 chip + 目录多选浮层 ---- */

.cast {
  position: relative;
}

.cast-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.cast-toggle {
  border: 1px dashed var(--line-control);
  border-radius: var(--r-pill);
  padding: 3px 12px;
  font-size: var(--fs-label);
  cursor: pointer;
  background: transparent;
  color: var(--text-secondary);
}

.cast-toggle:hover,
.cast-toggle.on {
  border-color: rgba(var(--orange-rgb), 0.6);
  color: var(--orange);
}

.cast-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid rgba(var(--orange-rgb), 0.5);
  border-radius: var(--r-pill);
  padding: 2px 4px 2px 10px;
  font-size: var(--fs-label);
  color: var(--orange);
  background: rgba(var(--orange-rgb), 0.1);
  max-width: 200px;
}

.cast-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cast-x {
  border: none;
  background: transparent;
  color: inherit;
  cursor: pointer;
  font-size: var(--fs-body);
  line-height: 1;
  padding: 0 4px;
}

/* 83 号票:chip 内变体下拉(轻量原生 select,与 cast-chip 同族配色)+
 * 回落态徽记(所选变体已删,解析已回落默认变体)。 */
.cast-variant {
  max-width: 96px;
  border: 1px solid rgba(var(--orange-rgb), 0.35);
  border-radius: var(--r-pill);
  padding: 1px 4px;
  font-size: var(--fs-micro);
  background: transparent;
  color: inherit;
  cursor: pointer;
}

.cast-variant:focus {
  outline: none;
  border-color: rgba(var(--orange-rgb), 0.7);
}

.cast-fallback {
  flex-shrink: 0;
  border-radius: var(--r-pill);
  padding: 0 6px;
  font-size: var(--fs-micro);
  background: rgba(var(--danger-rgb), 0.16);
  color: var(--danger);
  cursor: help;
}

.cast-overlay {
  position: absolute;
  top: calc(100% + 4px);
  left: 0;
  min-width: 260px;
  max-width: 360px;
  background: rgba(var(--surface-panel-rgb), 0.98);
  border: 1px solid rgba(var(--orange-rgb), 0.45);
  border-radius: var(--r-lg);
  box-shadow: var(--shadow-dialog-strong);
  padding: 6px;
  z-index: var(--z-drawer);
}

.cast-list {
  list-style: none;
  margin: 0;
  padding: 0;
  max-height: 180px;
  overflow-y: auto;
  display: grid;
  gap: 2px;
}

.cast-list li {
  display: grid;
  gap: 2px;
  border-radius: var(--r-md);
  padding: 6px 8px;
  cursor: pointer;
}

.cast-list li.on {
  background: rgba(var(--orange-rgb), 0.16);
}

.cast-list li.cast-empty {
  cursor: default;
  color: var(--text-muted);
  font-size: var(--fs-micro);
}

.cast-line {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.cast-item-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--fs-label);
}

.cast-badge {
  flex-shrink: 0;
  border-radius: var(--r-pill);
  padding: 0 6px;
  font-size: var(--fs-micro);
  background: rgba(var(--orange-rgb), 0.2);
  color: var(--orange);
}

.cast-desc {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-muted);
  font-size: var(--fs-micro);
}

.cut-actions {
  grid-column: 2;
  display: flex;
  gap: 6px;
  justify-content: flex-end;
}

.cut-actions button {
  border: 1px solid var(--line-control);
  border-radius: var(--r-md);
  padding: 4px 10px;
  font-size: var(--fs-label);
  cursor: pointer;
  background: transparent;
  color: var(--text-secondary);
  white-space: nowrap;
}

.cut-actions button:hover:not(:disabled) {
  border-color: rgba(var(--orange-rgb), 0.6);
  color: inherit;
}

/* cut 的主操作是描边式:白字 + line-action 描边、不实心(95 号票;原工作灯
   蓝)。悬停仍走上方通用的暮橙描边规则(它权重更高)。 */
.cut-actions .primary {
  border-color: var(--line-action);
  color: var(--text-primary);
  font-weight: 600;
}

.cut-actions button:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.cut-actions .danger {
  border-color: rgba(var(--danger-rgb), 0.4);
  color: var(--danger);
}

.add-cut {
  align-self: flex-start;
  border: 1px dashed rgba(var(--orange-rgb), 0.5);
  border-radius: var(--r-lg);
  padding: 8px 18px;
  font-size: var(--fs-body);
  font-weight: 600;
  cursor: pointer;
  background: transparent;
  color: var(--orange);
}

.add-cut:hover {
  background: rgba(var(--orange-rgb), 0.12);
}

/* 素材挑选面板:AssetPicker 原为编辑器右缘浮层,这里锚在层右缘。 */
.layer-picker {
  position: absolute;
}
</style>
