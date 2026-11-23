<script setup lang="ts">
// 画布编辑器:vue-flow 六类节点(Agent/图片/视频/分析;29 号票提示词
// 节点升级为 Agent 并就地迁移;39 号票追加预演台;52 号票追加角色引用
// 节点)、节点旁 + 按钮的两击连线(30 号票)、整图防抖自动保存与版本冲突
// 处理(09 号票);文生图任务编排的客户端侧(10 号票):生成动作 → 结果
// 节点先落库再提交 → 轮询任务 → 产物写回节点。
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowReactive, watch, type Ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Background } from '@vue-flow/background'
import { MiniMap } from '@vue-flow/minimap'
import { VueFlow, useVueFlow, type Connection, type Edge, type GraphNode, type NodeChange } from '@vue-flow/core'

import {
  ApiError,
  type AssetRecord,
  type CanvasDetail,
  type CanvasTask,
  type CanvasTaskStatus,
  type CharacterRecord,
  type CharacterVariantRecord,
  type ModelPriceSummary,
  type PetConfigInfo,
  type PromptTemplateOption,
  type PropRecord,
  type SceneRecord,
  type VoiceRecord,
} from '@infinitechance/api'

import { useAuth } from '../auth'
import {
  type AgentChatMedia,
  type AgentChatMessage,
  type AgentNodeData,
  agentCharacterInjection,
  appendAgentTurn,
  type CharacterNodeData,
  initialData,
  isCanvasNodeType,
  NODE_TYPE_LABEL,
  normalizeNodeType,
  type AudioNodeData,
  type CanvasNodeData,
  type CanvasNodeType,
  type LevelNodeData,
  type MediaNodeData,
  type NameNodeData,
  type NamePage,
  type PanoramaNodeData,
  type PrevizNodeData,
  type ScriptNodeData,
  type StoryboardCut,
  type StoryboardNodeData,
  type VoiceNodeData,
  type GroupNodeData,
} from '../graph'
import {
  clampUserGroupSize,
  defaultGroupData,
  type DragMembershipPlan,
  groupForLandedNode,
  groupFrameSize,
  groupIdsToUnselect,
  type GroupColorToken,
  type GroupFrame,
  type GroupMembership,
  type GroupResizeCorner,
  GROUP_MIN_HEIGHT,
  GROUP_MIN_WIDTH,
  GROUP_PADDING,
  type NodeBox,
  NOMINAL_NODE_HEIGHT,
  NOMINAL_NODE_WIDTH,
  nodeCenter,
  planCreateGroupSelection,
  pruneGroupsAfterRemoval,
  resolveDragMembership,
  type SelectionSource,
  unionMemberBounds,
} from '../canvasGroup'
import {
  type PendingAgentMedia,
  type AgentMediaKind,
  hasAgentMediaSlot,
  nextAgentMediaId,
} from '../agentMedia'
import {
  type AgentToolStep,
  applyAgentToolResult,
  scriptDraftFromPayload,
  setAgentToolApplier,
  storyboardDraftFromPayload,
  styleFromPayload,
  upsertAgentToolStep,
} from '../agentTools'
import { canConnect, legalEdgeLabels } from '../connection'
import { canAddLevelAsset, toggleLevelAsset } from '../level'
import { RELYRIC_STRENGTH_DEFAULT } from '../music'
import { PANO_SCENE_TYPE, panoramaSyncPatch, uploadPanoramaCapture } from '../panorama'
import {
  appendComposerRef,
  appendNodeDraftRef,
  appendVideoRef,
  audioSyncPatch,
  carryNodeDraft,
  composerImageUrls,
  composerRefFromAsset,
  composerVideoRefs,
  composeSize,
  defaultVideoRefRole,
  dropNodeDraft,
  durationRangeFor,
  isReferenceRole,
  isRelayableRef,
  MAX_COMPOSER_REFS,
  mediaSyncPatch,
  nodeDraftFor,
  parseDurationInput,
  patchNodeDraft,
  resultNodeData,
  taskUrlFor,
  videoRefFromAsset,
  VIDEO_REFS_TOTAL_CAP,
  VIDEO_ROLE_CAPS,
  withVideoRefRole,
  type ComposerElement,
  type ComposerNodeDraft,
  type ComposerRef,
  type VideoComposerRef,
  type VideoRefKind,
  type VideoRefRole,
} from '../composer'
import { characterImageContentURL } from '../characters'
import { buildCutFramePrompt, buildCutVideoPrompt, frameContentURL } from '../storyboard'
import {
  mergeImageElementPick,
  mergeVideoElementPick,
  resolveElementNames,
  type ElementCatalog,
  type ElementPickResult,
} from '../element'
import {
  applyElementPickToDraft,
  composeSendPrompt,
  elementPickNotice,
  elementPickRejectNotice,
} from '../composerElements'
import { buildCutVideoPrefill } from '../cutVideo'
import { buildPaletteEntries, buildPaletteLine } from '../palette'
import { buildEntrancePrefill, cutPrefillNotice, cutPrefillVideoRefs } from '../videoPrefill'
import { SHEET_TYPES, buildSheetPrompt, latestVariantImage, pickCutCharacterRefs } from '../sheet'
import type { SheetCharacterFacts } from '../sheet'
import { useAutosave } from '../composables/useAutosave'
import { useCanvasTasks } from '../composables/useCanvasTasks'
import { isHelpToggleKey } from '../canvasHelp'
import type { CanvasListNode } from '../canvasList'
import { isTypingTargetEl } from '../keyboardGuard'
import { assetContentURL } from '../thumbnail'
import { useConnection } from '../composables/useConnection'
import {
  type AssistantEdgePair,
  type AssistantHost,
  type AssistantTriggerTaskDraft,
  type AssistantUpdateNodesDraft,
} from '../assistantPanel'
import { canInsertRecord } from '../records'
import { cascadeAnchor, newNodeAnchor } from '../placement'
import { loadPetCollapsed, savePetCollapsed } from '../canvasPet'
import {
  CANVAS_FLOAT_GAP,
  loadMinimapOpen,
  saveMinimapOpen,
  TOOL_RAIL_MENU_GAP,
  VIEW_DOCK_BOTTOM,
  VIEW_DOCK_HEIGHT,
  VIEW_DOCK_LEFT,
  ZOOM_MAX,
  ZOOM_MIN,
} from '../viewDock'
import { useComposerPlacement } from '../composables/useComposerPlacement'
import { useEditorToast } from '../composables/useEditorToast'
import CanvasTopbar from '../components/editor/CanvasTopbar.vue'
import EditorAlerts from '../components/editor/EditorAlerts.vue'
import CanvasContextMenu from '../components/editor/CanvasContextMenu.vue'
import CanvasListView from '../components/editor/CanvasListView.vue'
import ToolRail, { type ToolRailAnchor } from '../components/editor/ToolRail.vue'
import ViewDock from '../components/editor/ViewDock.vue'
import EditorToast from '../components/editor/EditorToast.vue'
import type { ContextMenuItem } from '../canvasContextMenu'
import AssetPanel from '../components/AssetPanel.vue'
import AssistantPanel from '../components/AssistantPanel.vue'
import CanvasPet from '../components/CanvasPet.vue'
import AgentHistoryPanel from '../components/AgentHistoryPanel.vue'
import AssetPicker from '../components/AssetPicker.vue'
import GenerationComposer from '../components/GenerationComposer.vue'
import GenerationRecordsPanel from '../components/GenerationRecordsPanel.vue'
import MediaLightbox from '../components/MediaLightbox.vue'
import PanoramaViewer from '../components/PanoramaViewer.vue'
import CanvasHelpModal from '../components/CanvasHelpModal.vue'
import PrevizEditorLayer from '../components/PrevizEditorLayer.vue'
import StoryboardEditorLayer from '../components/StoryboardEditorLayer.vue'
import NameEditorLayer from '../components/NameEditorLayer.vue'
import ScriptEditorLayer from '../components/ScriptEditorLayer.vue'
import AgentNode from '../components/nodes/AgentNode.vue'
import AnalysisNode from '../components/nodes/AnalysisNode.vue'
import CharacterNode from '../components/nodes/CharacterNode.vue'
import ImageNode from '../components/nodes/ImageNode.vue'
import LevelCard from '../components/nodes/LevelCard.vue'
import NameNode from '../components/nodes/NameNode.vue'
import PrevizNode from '../components/nodes/PrevizNode.vue'
import ScriptNode from '../components/nodes/ScriptNode.vue'
import StoryboardNode from '../components/nodes/StoryboardNode.vue'
import VideoNode from '../components/nodes/VideoNode.vue'
import AudioNode from '../components/nodes/AudioNode.vue'
import VoiceNode from '../components/nodes/VoiceNode.vue'
import PanoramaNode from '../components/nodes/PanoramaNode.vue'
import GroupNode from '../components/nodes/GroupNode.vue'

const route = useRoute()
const router = useRouter()
const { client, clearSession } = useAuth()

const canvasId = Number(route.params.id)

// useVueFlow 在组件挂载前调用:编辑器拥有这个 flow 实例,
// toObject/addNodes 等操作与 <VueFlow> 渲染共享同一份状态。
const {
  addEdges,
  addNodes,
  addSelectedNodes,
  edges: flowEdges,
  findNode,
  fitView,
  getSelectedNodes,
  nodes: flowNodes,
  onConnect,
  onEdgesChange,
  onEdgeContextMenu,
  onMoveStart,
  onNodeClick,
  onNodeContextMenu,
  onNodeDrag,
  onNodeDragStart,
  onNodeDragStop,
  onPaneClick,
  onPaneContextMenu,
  onSelectionEnd,
  removeNodes,
  removeSelectedNodes,
  screenToFlowCoordinate,
  setEdges,
  setNodes,
  toObject,
  updateNode,
  updateNodeData,
  viewport,
  vueFlowRef,
  zoomIn,
  zoomOut,
  zoomTo,
} = useVueFlow()

const canvasName = ref('')
// IP 归属(50 号票):面包屑「IP 名 / 画布名」的数据源;ipId 同时是编辑器
// 内全部上传的固定归属(画布内上传传画布 IP,不可改)。uploadIPId 是全部
// uploadAsset 调用的归属参数单一来源(0 = 无 IP 维度,按全局上传)。
// 53 号票 A 段:画布回归通用,类型值不再读写展示(canvases.type 列冻结保留)。
const canvasIPID = ref(0)
const uploadIPId = computed(() => canvasIPID.value || undefined)
const canvasIPName = ref('')
const loadError = ref('')
const loading = ref(true)
const missing = ref(false)

const autosave = useAutosave({
  save: (expectedVersion) => client.saveCanvasGraph(canvasId, snapshot(), expectedVersion),
})

/** 程序化连线与两击连线(30 号票)共用的落边形状:id 形制
 * `e-{source}-{target}`,Handle 锚点缺省(null)= 节点左右缘中点。 */
function connectNodes(source: string, target: string): void {
  addEdges([
    {
      id: `e-${source}-${target}`,
      source,
      target,
      sourceHandle: null,
      targetHandle: null,
    },
  ])
}

// ---- 撤销/重做与轻提示(38 号票评审 P1)----

// 撤销栈 = 整图快照(snapshot() 的输出形状)的环形队列:每个编辑边界
// (markChanged 的调用点)防抖 600ms 后入栈一帧 —— 拖动节点与流式文本
// 只在停手时占一帧;上限 50 帧。undo/redo 以 setNodes/setEdges 整图回放,
// 回放期间的变更事件照常 markDirty(落库语义不变)但不再入栈。
const undoStack: ReturnType<typeof snapshot>[] = []
const redoStack: ReturnType<typeof snapshot>[] = []
let historyArmed = false
let historyTimer: ReturnType<typeof setTimeout> | undefined
let applyingSnapshot = false

function scheduleHistoryCapture(): void {
  if (applyingSnapshot || !historyArmed) {
    return
  }
  if (historyTimer !== undefined) {
    clearTimeout(historyTimer)
  }
  historyTimer = setTimeout(() => {
    historyTimer = undefined
    pushHistory()
  }, 600)
}

function pushHistory(): void {
  if (applyingSnapshot) {
    return
  }
  const snap = snapshot()
  const top = undoStack[undoStack.length - 1]
  if (top && JSON.stringify(top) === JSON.stringify(snap)) {
    return
  }
  undoStack.push(snap)
  if (undoStack.length > 50) {
    undoStack.shift()
  }
  redoStack.length = 0
}

/** 整图加载/重载后重置基线:栈里只留当前帧,redo 清空。 */
function resetHistory(): void {
  undoStack.length = 0
  redoStack.length = 0
  historyArmed = true
  undoStack.push(snapshot())
}

function applyGraphSnapshot(s: ReturnType<typeof snapshot>): void {
  applyingSnapshot = true
  setNodes(s.nodes.map((n) => ({ ...n })))
  setEdges(s.edges.map((e) => ({ ...e })) as unknown as Edge[])
  // 74 号票:redo 回放的删除不经 nodes-change,草稿键在这里对账。
  pruneNodeDrafts()
  void nextTick().finally(() => {
    applyingSnapshot = false
  })
  autosave.markDirty()
}

function undoGraph(): void {
  if (undoStack.length < 2) {
    return
  }
  redoStack.push(undoStack.pop()!)
  applyGraphSnapshot(undoStack[undoStack.length - 1])
}

function redoGraph(): void {
  const s = redoStack.pop()
  if (!s) {
    return
  }
  undoStack.push(s)
  applyGraphSnapshot(s)
}

/** 编辑边界的统一入口:标脏 + 排一次撤销快照。 */
function markChanged(): void {
  autosave.markDirty()
  scheduleHistoryCapture()
}

// 轻提示(38 号票评审):删除可撤销提示、非法连线反馈共用,4 秒自动消退。
const { notice, show: showNotice } = useEditorToast()

// ---- 生成任务(10 号票文生图,12 号票图生视频)----

// 生图/图生视频模型目录(38 号票起随行带价格摘要;拉取失败置失败位,
// 对话框进入禁态说明原因,不再静默蒸发 —— 评审 P1)。
const imageModels = ref<string[]>([])
const videoModels = ref<string[]>([])
const imagePrices = ref<Record<string, ModelPriceSummary>>({})
const videoPrices = ref<Record<string, ModelPriceSummary>>({})
// 全景档目录(88 号票):/image-models?capability=panorama 只含声明
// panorama 能力的模型,全景节点下拉专用;缺省物化 watch 兜住空名单过渡。
const panoramaModels = ref<string[]>([])
const imageCatalogFailed = ref(false)
const videoCatalogFailed = ref(false)
const modelCatalogsLoaded = ref(false)
// 音频目录(57 号票):字符轨合成模型(/audio-models,网关代理),音色
// 创建表单的模型下拉与台词预估共用。enrollment(定制按次价)不在字符轨
// 目录里,从 image-models 的按次轨投影取(voice-enrollment 配了价就在)。
// 配乐目录(60 号票):按次配乐模型(/music-models),音频节点创作态表单
// 下拉与预估共用。音效目录(61 号票):按秒音效模型(/sfx-models),
// source='sfx' 创作态表单下拉与预估共用。
const audioModels = ref<string[]>([])
const audioPrices = ref<Record<string, ModelPriceSummary>>({})
const musicModels = ref<string[]>([])
const musicPrices = ref<Record<string, ModelPriceSummary>>({})
const sfxModels = ref<string[]>([])
const sfxPrices = ref<Record<string, ModelPriceSummary>>({})
const enrollmentPrice = computed(() => imagePrices.value['voice-enrollment'])

/** 拉取生图/视频模型目录:成功写名单与价格摘要,失败置失败位(对话框
 * 禁态 + 重试入口指向这里)。 */
function refreshModelCatalogs(): void {
  imageCatalogFailed.value = false
  videoCatalogFailed.value = false
  void client
    .listImageModels()
    .then((catalog) => {
      imageModels.value = catalog.models
      imagePrices.value = catalog.prices
    })
    .catch(() => {
      imageCatalogFailed.value = true
    })
    .finally(() => {
      modelCatalogsLoaded.value = true
    })
  void client
    .listVideoModels()
    .then((catalog) => {
      videoModels.value = catalog.models
      videoPrices.value = catalog.prices
    })
    .catch(() => {
      videoCatalogFailed.value = true
    })
  // 全景档(88 号票):失败静默 —— 全景下拉可能为空,缺省物化 watch
  // 兜住(不在册回落首项;全空则等目录到齐),不拦主 composer。
  void client
    .listImageModels({ capability: 'panorama' })
    .then((catalog) => {
      panoramaModels.value = catalog.models
    })
    .catch(() => {
      /* 目录失败静默保持旧值:全景下拉可能为空,重试随窗口聚焦 */
    })
  void client
    .listAudioModels()
    .then((catalog) => {
      audioModels.value = catalog.models
      audioPrices.value = catalog.prices
    })
    .catch(() => {
      /* 目录失败静默保持旧值:创建表单下拉可能为空,重试随窗口聚焦 */
    })
  void client
    .listMusicModels()
    .then((catalog) => {
      musicModels.value = catalog.models
      musicPrices.value = catalog.prices
    })
    .catch(() => {
      /* 目录失败静默保持旧值:创作态下拉可能为空,重试随窗口聚焦 */
    })
  void client
    .listSfxModels()
    .then((catalog) => {
      sfxModels.value = catalog.models
      sfxPrices.value = catalog.prices
    })
    .catch(() => {
      /* 目录失败静默保持旧值:创作态下拉可能为空,重试随窗口聚焦 */
    })
}

/** 产物落位与提示词回填:成功任务的补丁(对账逻辑在 composer.ts 的
 * mediaSyncPatch / audioSyncPatch)写进绑定节点;节点是否存在以图为准
 * —— 结果节点在提交任务前已先落库,这里不负责物化,也不复活被删除的
 * 节点;产物本体在素材库里,重开可查。27 号票:节点缺 prompt/model 而
 * 任务行有时一并补写,旧产物重开画布轮询到任务行后自动长出提示词。
 * 音频节点走 audioSyncPatch 专属形状(57 号票评审 F2:chars 回填,
 * asset_id 是唯一产物引用,不落 url)。 */
function syncTaskToCanvas(task: CanvasTask): void {
  const node = findNode(task.node_id)
  if (!node) {
    // 结果节点被删:直通生成的回填/锚定预约随之作废,不残留。
    cutFramePending.delete(task.node_id)
    sheetPending.delete(task.node_id)
    return
  }
  if (node.type === 'audio') {
    const audio = node.data as AudioNodeData
    const patch = audioSyncPatch(task, audio)
    if (patch) {
      updateNodeData(task.node_id, patch)
      markChanged()
    }
    return
  }
  if (node.type === 'panorama') {
    // 81 号票:全景产物回填节点自身,重新生成 = 原地替换(旧产物留素材
    // 库);对账判定在 panoramaSyncPatch,与媒体节点的「补空缺」不同型。
    const patch = panoramaSyncPatch(task, node.data as PanoramaNodeData)
    if (patch) {
      updateNodeData(task.node_id, patch)
      markChanged()
    }
    return
  }
  const data = node.data as MediaNodeData | undefined
  if (!data) {
    return
  }
  const patch = mediaSyncPatch(task, data)
  if (patch) {
    updateNodeData(task.node_id, patch)
    markChanged()
  }
  // 分镜画面直通生成的回填:该图片节点是画面槽「生成」落的结果节点,
  // 任务成功且产物带素材行时,把素材 id 回填来源分镜板的对应 cut —— 生成
  // 即配画,不必再经素材库挑一遍。cut 下标越界(生成期间删过 cut)静默
  // 放弃,不误配到别的镜。
  const frameTarget = cutFramePending.get(task.node_id)
  if (frameTarget && task.kind === 'image' && task.status === 'succeeded') {
    cutFramePending.delete(task.node_id)
    const assetId = (findNode(task.node_id)?.data as MediaNodeData | undefined)?.asset_id ?? 0
    const board = findNode(frameTarget.storyboardId)
    const boardData = board?.data as StoryboardNodeData | undefined
    if (assetId > 0 && boardData && frameTarget.cutIndex < boardData.cuts.length) {
      updateNodeData(frameTarget.storyboardId, {
        cuts: boardData.cuts.map((c, i) =>
          i === frameTarget.cutIndex ? { ...c, asset_id: assetId } : c,
        ),
      })
      markChanged()
    }
  }
  if (task.kind === 'voice' && task.status === 'succeeded') {
    // 音色部署完成:台账行已由 worker 落库,目录刷新点亮节点卡面。
    void refreshVoices()
  }
  // 设定图锚定(70 号票入口一):任务成功且产物带素材行时,按发送时冻结
  // 的 (角色, 变体, label) 自动锚进角色库 —— 同 label 多张并存不覆盖
  // (character_images 既有语义);失败静默留素材,可从抽屉手动锚兜底。
  const sheetTarget = sheetPending.get(task.node_id)
  if (sheetTarget && task.kind === 'image' && task.status === 'succeeded' && task.asset_id > 0) {
    sheetPending.delete(task.node_id)
    void anchorSheetImage(sheetTarget, task.asset_id)
  }
}

/** 设定图自动锚:POST /characters/:cid/images(asset_id + variant_id +
 * label = 所选类型),成功后刷新角色目录(引用卡画廊即时可见)。失败不
 * 拦产物展示 —— 素材在库,抽屉里可手动锚。 */
async function anchorSheetImage(
  target: { characterId: number; variantId: number; label: string },
  assetId: number,
): Promise<void> {
  try {
    await client.createCharacterImage(target.characterId, {
      variant_id: target.variantId,
      asset_id: assetId,
      label: target.label,
    })
    await refreshIPCharacters()
    showNotice(`设定图已锚进角色库(${target.label})`)
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '设定图锚定失败,可稍后从抽屉手动锚'
  }
}

/** 生成记录面板的数据源(28 号票):useCanvasTasks 每张任务表的同步快照
 * (新到旧,与节点轮询同拍)—— 面板开着时新任务完成,行内状态随之翻成
 * 终态;提交/重试/取消的单条快照即时合并,不等下一轮拉取。 */
const taskRecords = ref<CanvasTask[]>([])

const taskSync = useCanvasTasks({
  fetchTasks: () => client.listCanvasTasks(canvasId),
  retryTask: (taskId) => client.retryCanvasTask(canvasId, taskId),
  cancelTask: (taskId) => client.cancelCanvasTask(canvasId, taskId),
  onTask: syncTaskToCanvas,
  onTasks: (tasks) => {
    taskRecords.value = tasks
  },
})

const generating = ref(false)
const generateError = ref('')
const retryingNode = ref('')
const cancelingNode = ref('')

/** 图片任务的统一提交路径(10 号票纪律;21 号票起对话框发送走这里):结果节点与连线先入图并立即落库(autosave flush 跳过防抖),再
 * 提交任务 —— 浏览器随后关闭,任务与节点都在服务端/图里,重开不丢。
 * 21 号票修订:source 是空占位图片节点(无产物、无任务绑定)时直接作
 * 为结果节点填入 —— 右键菜单添加的图片节点即从零生成的锚点,不再新建;
 * 有产物或任务历史的节点,结果落其右侧新节点并连线(自动选中,参考条
 * 切到新产物,迭代链连续)。imageUrls 非空 = 图生图(服务端按有无参考
 * 分流 generations/edits)。27 号票:两条落点都把 prompt/model 写进结果
 * 节点 —— 失败任务同样保留,重试时可见当时生成的是什么。 */
async function submitImageTask(payload: {
  prompt: string
  model: string
  size?: string
  background?: string
  imageUrls?: string[]
  sourceNodeId: string
  /** 设定图锚定预约(70 号票):非空 = 本任务是入口一「生成设定图」,
   * 任务成功后按 (角色, 变体, label) 自动锚进角色库。 */
  sheet?: { characterId: number; variantId: number; label: string }
}): Promise<void> {
  if (generating.value) {
    return
  }
  const source = findNode(payload.sourceNodeId)
  if (!source) {
    return
  }
  const sourceData = source.data as MediaNodeData | undefined
  const fillsSource =
    source.type === 'image' &&
    (sourceData?.url ?? '') === '' &&
    !taskSync.byNode.get(source.id)
  generating.value = true
  generateError.value = ''
  try {
    let targetNodeId = source.id
    if (!fillsSource) {
      nodeSeq += 1
      targetNodeId = `image-${Date.now()}-${nodeSeq}`
      // 新结果节点成为唯一选中(addNodes 的入参类型不带选中位,落图后
      // 用 store 的选区动作补上)。
      removeSelectedNodes(getSelectedNodes.value)
      addNodes([
        {
          id: targetNodeId,
          type: 'image',
          position: { x: source.position.x + 320, y: source.position.y },
          data: resultNodeData(payload.prompt, payload.model),
        },
      ])
      const added = findNode(targetNodeId)
      if (added) {
        addSelectedNodes([added])
      }
      connectNodes(source.id, targetNodeId)
    } else {
      updateNodeData(source.id, { prompt: payload.prompt, model: payload.model })
    }
    // 填入路径同样要 flush:锚点节点多半还在防抖窗口里没落库,任务必须
    // 等图持久化后再提交;已全部落库时多一次 markDirty 只是无变化的版本
    // 推进,无实际代价(flush 在 idle 态返回 false,不能省掉 markDirty)。
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      generateError.value = '画布尚未保存成功,生成任务未提交;请先解决保存问题'
      return
    }
    const task = await client.createCanvasTask(canvasId, {
      node_id: targetNodeId,
      kind: 'image',
      prompt: payload.prompt,
      model: payload.model,
      ...(payload.size ? { size: payload.size } : {}),
      ...(payload.background ? { background: payload.background } : {}),
      ...(payload.imageUrls && payload.imageUrls.length > 0 ? { image_urls: payload.imageUrls } : {}),
    })
    taskSync.track(task)
    // 发送成功随迁(74 号票,2026-11-03 用户裁决):产物节点自动选中后
    // composer 显示严格不变 —— 来源节点图片模式草稿(prompt+refs)整体
    // 复制给产物节点草稿键,迁「成功时刻」最新值;此后编辑只落产物节点,
    // 不回写来源。来源等待期被删 → 草稿键已清,无草稿可迁,回落自然生效。
    if (!fillsSource) {
      carryNodeDraft(imageDrafts, source.id, targetNodeId)
    }
    // 设定图锚定预约在发送成功后冻结(label = 发送时所选类型):任务成功
    // 在 syncTaskToCanvas 兑现,结果节点被删即作废(同 cutFramePending)。
    if (payload.sheet) {
      sheetPending.set(targetNodeId, payload.sheet)
    }
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '生成任务提交失败,请稍后再试'
  } finally {
    generating.value = false
  }
}

// ---- 生成对话框(21 号票图片模式;24 号票视频模式)----

const wrapEl = ref<HTMLDivElement | null>(null)
const topbarRef = ref<InstanceType<typeof CanvasTopbar> | null>(null)

// 模式:选中视频节点时锁定视频生成,选中图片节点默认图片模式、可切视频
// (切过去时节点产物自动进参考条、默认角色「首帧」)。两模式各一套草稿,
// 互不清空(ADR 0002);提示词与上传参考条自 74 号票起按「节点 × 模式」存
// (见下方「节点草稿」段),参数留全局 sticky。
const composerMode = ref<'image' | 'video'>('image')

// 图片模式 sticky 参数(74 号票定案 2):模型/比例/分辨率/透明背景/带 IP 风格
// 不随选中切换、按模式全局保留上次使用值 —— 新建节点沿用,与节点无关。
// 比例 × 分辨率在发送时经 composeSize 组合成 size 串(双自动 = 不传);透明
// 背景开关(37 号票)默认关、发送时折成 background 参数。
const composerModel = ref('')
const composerRatio = ref('')
const composerResolution = ref('')
const composerTransparent = ref(false)
// 「带 IP 风格」开关(69 号票):与透明背景同款、默认关,图片与视频两模式各
// 存一份;发送时经 styledSendPrompt 把风格段拼在提示词前部。
const composerWithStyle = ref(false)
// 选中节点的产物 chip 可被用户移除: detachment 只针对当前选中,选中
// 一变(切到别的图)即复位。
const detachedFromSelection = ref(false)
const refUploading = ref(false)

// 视频模式 sticky 参数(24 号票;74 号票同款口径):模型/时长/比例/分辨率/带
// IP 风格按模式全局保留上次使用值。
const videoModel = ref('')
const videoDuration = ref('')
const videoRatio = ref('')
const videoResolution = ref('')
const videoWithStyle = ref(false)
const detachedVideoFromSelection = ref(false)

/** 对话框的上下文 = 最近选中的图片或视频节点(多选时取数组末位);空 =
 * 未选中(对话框不出现,Agent/分析节点不唤起 —— 维持现状)。 */
const composerNode = computed(() => {
  const selected = getSelectedNodes.value.filter(
    (n) => n.type === 'image' || n.type === 'video',
  )
  return selected.length > 0 ? selected[selected.length - 1] : null
})

/** 视频节点锁定视频模式;图片节点默认图片模式。 */
const composerModeLocked = computed(() => composerNode.value?.type === 'video')

watch(
  () => composerNode.value?.id ?? '',
  () => {
    detachedFromSelection.value = false
    detachedVideoFromSelection.value = false
    composerMode.value = composerModeLocked.value ? 'video' : 'image'
  },
)

// ---- 节点草稿(74 号票):提示词 + 上传参考条按「节点 × 模式」存 ----
//
// 两张会话内存 Map(image/video 各一张,按 nodeId 键),不落 localStorage/
// 服务端。选中哪个节点就显示哪个节点的草稿:A 写一半切 B 再切回,各自未发
// 送的编辑都在。右键菜单新建节点无草稿 → 回落 data.prompt(无则空)+ 空上传
// 条,参数沿用上面的 sticky 值;存量旧节点同规(回落到卡片上展示的提示词,
// 产物 chip 由 composerRefs 从 data.url 派生)。首次编辑即「接管」为该节点
// 草稿(patchNodeDraft 把回落值一并物化),此后草稿优先于 data;发送成功不
// 清草稿(27 号票),键位从模式改为节点。直通入口(cut→画面/视频、设定图、
// 角色登场)先 addSelectedNodes 再同步写这四个 computed,composerNode 同步
// 重算指向新节点,整条覆盖的就是它的草稿。删除节点由 onFlowNodesChange 按
// id 清键、整图回放(undo/redo、服务器图覆盖)由 pruneNodeDrafts 对账。
// shallowReactive:每次写都整体替换草稿对象,不需要深层代理。
const imageDrafts = shallowReactive(new Map<string, ComposerNodeDraft<ComposerRef>>())
const videoDrafts = shallowReactive(new Map<string, ComposerNodeDraft<VideoComposerRef>>())
const composerNodeId = computed(() => composerNode.value?.id ?? '')
const composerNodeData = computed(() => composerNode.value?.data as MediaNodeData | undefined)

/** 节点草稿单字段的读写访问器工厂(标准轴 DRY):四个同形可写 computed
 * (两模式 × prompt/refs)收成一个工厂 —— 读 = 当前选中节点在该模式
 * Map 下的草稿字段,写 = patchNodeDraft 接管后覆盖该字段。 */
function draftPart<R, K extends keyof ComposerNodeDraft<R>>(
  drafts: Map<string, ComposerNodeDraft<R>>,
  key: K,
) {
  return computed<ComposerNodeDraft<R>[K]>({
    get: () => nodeDraftFor(drafts, composerNodeId.value, composerNodeData.value)[key],
    set: (value) =>
      patchNodeDraft(drafts, composerNodeId.value, composerNodeData.value, {
        [key]: value,
      } as Partial<ComposerNodeDraft<R>>),
  })
}

const composerPrompt = draftPart(imageDrafts, 'prompt')
// 本会话上传的参考图(素材引用);选中节点产物作为 chips 由下方归并。
const uploadedRefs = draftPart(imageDrafts, 'refs')
const videoPrompt = draftPart(videoDrafts, 'prompt')
const uploadedVideoRefs = draftPart(videoDrafts, 'refs')

/** 单张草稿 Map 的对账循环:图里已不存在的节点清键(两模式共用)。 */
function pruneDraftMap<R>(drafts: Map<string, ComposerNodeDraft<R>>): void {
  for (const id of [...drafts.keys()]) {
    if (!findNode(id)) {
      dropNodeDraft(drafts, id)
    }
  }
}

/** 整图回放(undo/redo、服务器图覆盖)不经 nodes-change,这里按现存节点对账:
 * 图里已不存在的节点,其草稿一并清掉(74 号票定案 6,防 Map 泄漏)。 */
function pruneNodeDrafts(): void {
  pruneDraftMap(imageDrafts)
  pruneDraftMap(videoDrafts)
}

watch(
  () => imageModels.value,
  (list) => {
    if (!list.includes(composerModel.value)) {
      composerModel.value = list.length > 0 ? list[0] : ''
    }
  },
  { immediate: true },
)

watch(
  () => videoModels.value,
  (list) => {
    if (!list.includes(videoModel.value)) {
      videoModel.value = list.length > 0 ? list[0] : ''
    }
  },
  { immediate: true },
)

/** 生效参考图 = 选中节点产物(未拆下时)+ 本会话上传,收编规则走
 * composer 纯函数(去重、data URI 不收、上限 9)。 */
const composerRefs = computed<ComposerRef[]>(() => {
  const node = composerNode.value
  const data = node?.data as MediaNodeData | undefined
  let list: ComposerRef[] = []
  if (!detachedFromSelection.value && node && data?.url && isRelayableRef(data.url)) {
    list = appendComposerRef(list, { url: data.url, asset_id: data.asset_id })
  }
  for (const up of uploadedRefs.value) {
    list = appendComposerRef(list, up)
  }
  return list
})

/** 视频参考条(24 号票):选中节点产物按种类落默认角色 —— 图片产物 →
 * 首帧(12 号票图生视频语义平移)、视频产物 → 参考视频;上传条目按上传
 * 时定下的角色进条。收编规则走 appendVideoRef(角色上限、去重)。 */
const videoComposerRefs = computed<VideoComposerRef[]>(() => {
  const node = composerNode.value
  const data = node?.data as MediaNodeData | undefined
  let list: VideoComposerRef[] = []
  if (!detachedVideoFromSelection.value && node && data?.url && isRelayableRef(data.url)) {
    const kind: VideoRefKind = node.type === 'video' ? 'video' : 'image'
    const role: VideoRefRole = node.type === 'video' ? 'reference_video' : 'first_frame'
    list = appendVideoRef(list, { url: data.url, kind, role, asset_id: data.asset_id })
  }
  for (const up of uploadedVideoRefs.value) {
    list = appendVideoRef(list, up)
  }
  return list
})

/** 对话框只在选中图片/视频节点时存在(21 号票修订:打开画布即常驻底部
 * 中央的形态已按用户反馈移除);右键菜单添加节点并选中它,对话框随之出现
 * —— 空视频占位节点即纯文生视频的锚点。目录拉取失败或未配价时对话框
 * 保留但禁用并说明原因(38 号票评审,替换旧的「无模型即隐藏」)。 */
const composerVisible = computed(() => composerNode.value !== null)

// 对话框消失(取消选中)时素材挑选面板与参数面板随行关闭 —— 都是对话框
// 的伴生浮层(90 号票:参数面板开合也在此收口)。
watch(composerVisible, (visible) => {
  if (!visible) {
    composerPickerOpen.value = false
    composerPanelOpen.value = false
  }
})

// 90 号票:对话框的展开态与参数面板开合是编辑器级 UI 状态,不入草稿 ——
// expanded 喂给 placement 常规/展开两态估高;panelOpen 参与 onGlobalKeydown
// 的 Esc 浮层退栈(后开先关),组件只渲染 toggle、面板与垫挡层。
const composerExpanded = ref(false)
const composerPanelOpen = ref(false)

/** 对话框禁用原因:空 = 正常可用。目录未加载完(首屏竞态)不算失败。 */
const composerDisabledReason = computed(() => {
  if (composerMode.value === 'video') {
    if (videoCatalogFailed.value) {
      return '视频模型目录拉取失败(网关或画布服务不可达),生成暂不可用'
    }
    if (modelCatalogsLoaded.value && videoModels.value.length === 0) {
      return '没有已配价的视频模型:请在管理台「模型价格」配置按秒或视频 token 轨价格'
    }
    return ''
  }
  if (imageCatalogFailed.value) {
    return '生图模型目录拉取失败(网关或画布服务不可达),生成暂不可用'
  }
  if (modelCatalogsLoaded.value && imageModels.value.length === 0) {
    return '没有已配价的生图模型:请在管理台「模型价格」配置按次价格'
  }
  return ''
})

/** 悬浮定位:贴选中节点正下方(视口变换 + 节点尺寸换算成画布区坐标,
 * 拖动/缩放/图片加载都跟随),并 clamp 在画布区内。90 号票起 clamp 的估算
 * 高度按 模式 × 常规/展开 两态取档(展开态输入区翻倍,贴边更收紧)。
 * 58 号票阶段一抽到 useComposerPlacement。 */
const composerStyle = useComposerPlacement({
  node: composerNode,
  mode: composerMode,
  expanded: composerExpanded,
  wrapEl,
  viewport,
})

/** 参考条移除(图片模式):第 0 位且来自选中节点 = 拆下产物 chip(发送
 * 退化为文生图,连线仍建立);其余按上传列表移除。 */
function onRemoveRef(index: number): void {
  const node = composerNode.value
  const data = node?.data as MediaNodeData | undefined
  const hasSelectionChip =
    !detachedFromSelection.value && !!(node && data?.url && isRelayableRef(data.url))
  if (hasSelectionChip && index === 0) {
    detachedFromSelection.value = true
    return
  }
  const uploadIndex = hasSelectionChip ? index - 1 : index
  uploadedRefs.value = uploadedRefs.value.filter((_, i) => i !== uploadIndex)
}

/** 参考条移除(视频模式):同款纪律,拆下的是当前选中节点的产物 chip。 */
function onRemoveVideoRef(index: number): void {
  const node = composerNode.value
  const data = node?.data as MediaNodeData | undefined
  const hasSelectionChip =
    !detachedVideoFromSelection.value && !!(node && data?.url && isRelayableRef(data.url))
  if (hasSelectionChip && index === 0) {
    detachedVideoFromSelection.value = true
    return
  }
  const uploadIndex = hasSelectionChip ? index - 1 : index
  uploadedVideoRefs.value = uploadedVideoRefs.value.filter((_, i) => i !== uploadIndex)
}

/** 视频参考条上切换角色(24 号票):图片 chip 可在首帧/尾帧/参考图间切。
 * 选中节点的产物 chip 是计算值,改角色 = 物化进上传列表(原位拆下,新位
 * 按 appendVideoRef 的上限纪律收编);同一 URL 已在上传列表里时(先上传
 * 过、又选中了同款产物)物化会被去重挡下,回退为改既有上传条目的角色,
 * 让切换总是生效。上传 chip 用 withVideoRefRole 原地换角色。 */
function onSetVideoRefRole(index: number, role: VideoRefRole): void {
  const node = composerNode.value
  const data = node?.data as MediaNodeData | undefined
  const hasSelectionChip =
    !detachedVideoFromSelection.value && !!(node && data?.url && isRelayableRef(data.url))
  if (hasSelectionChip && index === 0) {
    const url = data!.url!
    const next = appendVideoRef(uploadedVideoRefs.value, {
      url,
      kind: 'image',
      role,
      asset_id: data!.asset_id,
    })
    if (next !== uploadedVideoRefs.value) {
      uploadedVideoRefs.value = next
      detachedVideoFromSelection.value = true
      return
    }
    const existing = uploadedVideoRefs.value.findIndex((r) => r.url === url)
    if (existing >= 0) {
      uploadedVideoRefs.value = withVideoRefRole(uploadedVideoRefs.value, existing, role)
      detachedVideoFromSelection.value = true
    }
    return
  }
  const uploadIndex = hasSelectionChip ? index - 1 : index
  uploadedVideoRefs.value = withVideoRefRole(uploadedVideoRefs.value, uploadIndex, role)
}

/** 参考图上传(图片模式):复用 18 号票素材入库,内容寻址引用进列表(与
 * 素材面板插入同语义),顺带获得转存与跨画布复用。归属时点(74 号票定案
 * 6):条目落「上传发起时选中节点」的草稿,await 之前捕获节点 id;完成时
 * 该节点已被删 → 静默跳过(无家可归属),不被完成时的选中节点收编。 */
async function onComposerUpload(file: File): Promise<void> {
  if (refUploading.value) {
    return
  }
  if (composerMode.value === 'video') {
    await onComposerUploadVideo(file)
    return
  }
  const nodeId = composerNodeId.value
  refUploading.value = true
  generateError.value = ''
  try {
    const a = await client.uploadAsset(file, 'image', uploadIPId.value)
    const node = findNode(nodeId)
    if (!node) {
      return
    }
    appendNodeDraftRef(
      imageDrafts,
      nodeId,
      node.data as MediaNodeData | undefined,
      { url: a.content_url, asset_id: a.id },
      appendComposerRef,
    )
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '上传失败,请稍后再试'
  } finally {
    refUploading.value = false
  }
}

/** 视频参考的种类按浏览器 MIME 判断,缺失时按扩展名兜底;服务端按魔数
 * 嗅探最终裁决,这里的判断只为选对 kind 字段与立即反馈。 */
function videoUploadKindOf(file: File): VideoRefKind {
  if (file.type.startsWith('video/')) {
    return 'video'
  }
  if (file.type.startsWith('audio/')) {
    return 'audio'
  }
  if (file.type.startsWith('image/')) {
    return 'image'
  }
  if (/\.(mp4|m4v|webm|mov|avi)$/i.test(file.name)) {
    return 'video'
  }
  if (/\.(mp3|wav|m4a|ogg|flac)$/i.test(file.name)) {
    return 'audio'
  }
  return 'image'
}

/** 视频参考条满员预检(42 号票守卫,上传与素材库挑选共用):该 kind 按
 * 默认角色能否再收一条,不能收时返回用户文案,能收返回 null。 */
function videoRefCapBlocked(refs: VideoComposerRef[], kind: VideoRefKind): string | null {
  const role = defaultVideoRefRole(refs, kind)
  const roleFull = refs.filter((r) => r.role === role).length >= VIDEO_ROLE_CAPS[role]
  const totalFull = refs.filter((r) => isReferenceRole(r.role)).length >= VIDEO_REFS_TOTAL_CAP
  if (!roleFull && !totalFull) {
    return null
  }
  return totalFull && !roleFull
    ? '参考条已满员(参考图/参考视频/参考音频合计最多 9 条)'
    : kind === 'image'
      ? '图片参考已满员(首帧/尾帧各 1,参考图最多 9)'
      : `${kind === 'video' ? '视频' : '音频'}参考已满员`
}

/** 参考上传(视频模式):图片/视频/音频入库后按默认角色进条(defaultVideoRefRole:
 * 图片在首帧空缺时默认首帧,否则参考图;视频/音频角色固定)。上传前先按
 * 「默认角色能否收下」预检(42 号票:含参考条目合计 ≤9 的总量守卫),该
 * 条目必被拒时直接报错不传字节,免得上传成素材却在参考条上拒收(留下
 * 孤儿素材行)。归属时点(74 号票定案 6):与图片模式同款 —— 发起时捕获
 * 节点 id,默认角色也按发起时该节点的参考条快照(refs)定;完成时节点
 * 已删则静默跳过。 */
async function onComposerUploadVideo(file: File): Promise<void> {
  if (refUploading.value) {
    return
  }
  const kind = videoUploadKindOf(file)
  const refs = videoComposerRefs.value
  const blocked = videoRefCapBlocked(refs, kind)
  if (blocked) {
    generateError.value = blocked
    return
  }
  const nodeId = composerNodeId.value
  refUploading.value = true
  generateError.value = ''
  try {
    const a = await client.uploadAsset(file, kind, uploadIPId.value)
    const node = findNode(nodeId)
    if (!node) {
      return
    }
    appendNodeDraftRef(
      videoDrafts,
      nodeId,
      node.data as MediaNodeData | undefined,
      { url: a.content_url, kind, role: defaultVideoRefRole(refs, kind), asset_id: a.id },
      appendVideoRef,
    )
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '上传失败,请稍后再试'
  } finally {
    refUploading.value = false
  }
}

// ---- 素材库挑选(47 号票):对话框两模式从素材库直接落参考条 ----

const composerPickerOpen = ref(false)

/** kind 白名单随模式:图片模式仅图片;视频模式图/视频/音频三类(顶部
 * 过滤档,「全部」= 三类)。 */
const composerPickerKinds = computed<Array<'image' | 'video' | 'audio'>>(() =>
  composerMode.value === 'video' ? ['image', 'video', 'audio'] : ['image'],
)

/** 面板说明行随模式;带 IP 归属时才有资产视图(角色/场景/道具),一并说明
 * 那里挑出的是元素(71 号票:带名称、视频模式恒参考图)。85 号票顺带说明
 * 多选能力(群像场次跨变体勾多张一次拉入)。 */
const composerPickerHint = computed(() => {
  const library = canvasIPID.value > 0
  if (composerMode.value === 'video') {
    return library
      ? '素材视图点选按默认角色挂为参考;角色/场景/道具视图点选挂为元素(带名称,恒为参考图);再点取消。多选模式可跨变体勾选多张一次拉入。'
      : '点选按默认角色挂为参考,再点取消;图片条目的角色可在条上切换。多选模式可勾选多张一次拉入。'
  }
  return library
    ? '点选挂为参考图;角色/场景/道具视图点选挂为元素(带名称);再点取消。多选模式可跨变体勾选多张一次拉入。'
    : '点选挂为参考图,再点取消。多选模式可勾选多张一次拉入。'
})

/** 已选高亮 = 当前模式参考条上的素材 id(选中节点产物 + 上传/挑选条目)。 */
const composerPickerSelectedIds = computed<number[]>(() => {
  const ids = composerMode.value === 'video' ? videoComposerRefs.value : composerRefs.value
  return ids.map((r) => r.asset_id).filter((id): id is number => id != null)
})

function toggleComposerPicker(): void {
  composerPickerOpen.value = !composerPickerOpen.value
  if (composerPickerOpen.value) {
    // 面板同占画布右缘,互斥打开(32 号票纪律;81 号票评审修复:全景挑选
    // 面板同列互斥组,漏清会双开叠层)。
    assetPanelOpen.value = false
    recordsPanelOpen.value = false
    assistantPanelOpen.value = false
    historyNodeId.value = ''
    pickerNodeId.value = ''
    levelPickerNodeId.value = ''
    panoramaPickerNodeId.value = ''
  }
}

/** 从参考条摘掉一条素材挑选:选中节点产物 chip 按 asset_id 拆下
 * (detached 语义与移除按钮同款),上传/挑选条目按 asset_id 移除。 */
function detachComposerAsset(a: AssetRecord): void {
  if (composerMode.value === 'video') {
    const node = composerNode.value
    const data = node?.data as MediaNodeData | undefined
    const hasSelectionChip =
      !detachedVideoFromSelection.value && !!(node && data?.url && isRelayableRef(data.url))
    if (hasSelectionChip && data?.asset_id === a.id) {
      detachedVideoFromSelection.value = true
      return
    }
    uploadedVideoRefs.value = uploadedVideoRefs.value.filter((r) => r.asset_id !== a.id)
    return
  }
  const node = composerNode.value
  const data = node?.data as MediaNodeData | undefined
  const hasSelectionChip =
    !detachedFromSelection.value && !!(node && data?.url && isRelayableRef(data.url))
  if (hasSelectionChip && data?.asset_id === a.id) {
    detachedFromSelection.value = true
    return
  }
  uploadedRefs.value = uploadedRefs.value.filter((r) => r.asset_id !== a.id)
}

/** 素材库点选(对话框):已在条上 = 摘下;不在 = 按 44 号票默认角色规则
 * 落条(多选连选逐条应用:空白条多选图时第一张落首帧、其余落参考图),
 * 上限守卫与上传同款,超限整条拒收。资产视图点选带 element(71 号票)走
 * 元素合并;「同一张图再点 = 取消」两路共用上面的已选判定。 */
function onComposerPickToggle(a: AssetRecord, element?: ComposerElement): void {
  const selectedIds = composerPickerSelectedIds.value
  if (selectedIds.includes(a.id)) {
    detachComposerAsset(a)
    return
  }
  if (element) {
    pickComposerElement(a, element)
    return
  }
  if (composerMode.value === 'video') {
    const refs = videoComposerRefs.value
    const blocked = videoRefCapBlocked(refs, a.kind as VideoRefKind)
    if (blocked) {
      generateError.value = blocked
      return
    }
    uploadedVideoRefs.value = appendVideoRef(uploadedVideoRefs.value, videoRefFromAsset(a, refs))
    return
  }
  uploadedRefs.value = appendComposerRef(uploadedRefs.value, composerRefFromAsset(a))
}

/** 资产视图点选 = 元素 chip(71 号票 B3):合并对「生效参考条」算 —— 上限
 * 与去重要算上选中产物 chip(它是生效条的一部分,漏算会放行超限与重复图),
 * 结果经 applyElementPickToDraft 落回上传
 * 草稿(产物 chip 是计算值,不写进草稿、detached 标记不动)。视频模式恒参考
 * 图;同实体换图出 toast 报实时显示名;拒收沿用参考条满员的横幅出口。 */
function pickComposerElement(a: AssetRecord, element: ComposerElement): void {
  const pick = { url: a.content_url, asset_id: a.id, element }
  if (composerMode.value === 'video') {
    const visible = videoComposerRefs.value
    const result = mergeVideoElementPick(visible, pick)
    if (result.action === 'rejected') {
      generateError.value = elementPickRejectNotice('video', visible, pick.url)
      return
    }
    uploadedVideoRefs.value = applyElementPickToDraft(uploadedVideoRefs.value, visible, result)
    toastElementPick(result)
    return
  }
  const visible = composerRefs.value
  const result = mergeImageElementPick(visible, pick)
  if (result.action === 'rejected') {
    generateError.value = elementPickRejectNotice('image', visible, pick.url)
    return
  }
  uploadedRefs.value = applyElementPickToDraft(uploadedRefs.value, visible, result)
  toastElementPick(result)
}

/** 元素点选的轻提示:名字按合并后的条实时解析(多变体同条时带「·变体名」)。 */
function toastElementPick(result: ElementPickResult<ComposerRef | VideoComposerRef>): void {
  const name =
    result.index === undefined ? null : (resolveElementNames(result.refs, elementCatalog.value)[result.index] ?? null)
  const text = elementPickNotice(result.action, name)
  if (text !== '') {
    showNotice(text)
  }
}

/** 挑选面板多选确认(85 号票 A):按勾选序逐条走既有单选链,不加新合并
 * 逻辑 —— 元素载荷走 pickComposerElement(mergeElementPick 既有守卫:同
 * 实体替换/同图取消/去重/上限整条拒收,拒收横幅与替换 toast 沿用既有出口,
 * 逐条应用时守卫面对的是前一条已生效的最新条),散图载荷(素材平铺视图勾
 * 的)走 onComposerPickToggle 的追加/摘下路径。 */
function onComposerPickConfirm(picks: { asset: AssetRecord; element?: ComposerElement }[]): void {
  for (const { asset, element } of picks) {
    if (element) {
      pickComposerElement(asset, element)
    } else {
      onComposerPickToggle(asset)
    }
  }
}

/** 草稿更新的模式分发:video 分支写视频草稿,image 分支写图片草稿
 * (两套草稿独立,切换不清空)。 */
function onDraftUpdate(
  videoSet: (v: string) => void,
  imageSet: (v: string) => void,
  value: string,
): void {
  if (composerMode.value === 'video') {
    videoSet(value)
  } else {
    imageSet(value)
  }
}

/** 「带 IP 风格」开关的模式分发(69 号票):写当前模式那一份草稿。 */
function onWithStyleUpdate(value: boolean): void {
  if (composerMode.value === 'video') {
    videoWithStyle.value = value
  } else {
    composerWithStyle.value = value
  }
}

/** 对话框发送:按模式分流。图片模式 —— 选中图片节点产物即参考图(可拆
 * 下),有参考走图生图、无参考走文生图(空占位锚点直接填入),比例×分
 * 辨率组合成 size。视频模式 —— 参考组合交给 submitVideoTask(空参考 =
 * 文生视频),时长「自动」不传 seconds,分辨率档位串直接作 size,比例
 * 走 ratio。发送成功草稿全保留(27 号票,推翻 21/24 号票「成功后清空
 * 提示词」定案):改一版直接重发即迭代链;提示词已随提交落到结果节点,
 * 「清空防丢」的前提不复存在。 */
async function onComposerSend(): Promise<void> {
  const node = composerNode.value
  if (!node || generating.value) {
    return
  }
  if (composerMode.value === 'video') {
    const prompt = videoPrompt.value.trim()
    if (prompt === '' || videoModel.value === '') {
      return
    }
    const vRange = durationRangeFor(videoModel.value)
    const parsed = parseDurationInput(videoDuration.value, vRange)
    if (parsed === null) {
      generateError.value = `时长需为 ${vRange.min} 到 ${vRange.max} 之间的整数,留空表示自动`
      return
    }
    const refs = composerVideoRefs(videoComposerRefs.value)
    // 71 号票 B5:风格段之后插绑定行(元素名 ↔ 图N),全文随任务行落库。
    await submitVideoTask({
      prompt: composeSendPrompt(
        prompt,
        videoWithStyle.value,
        ipStyle.value,
        videoComposerRefs.value,
        videoRefNames.value,
        'video',
      ),
      model: videoModel.value,
      seconds: parsed === '' ? undefined : parsed,
      size: videoResolution.value === '' ? undefined : videoResolution.value,
      ratio: videoRatio.value === '' ? undefined : videoRatio.value,
      videoRefs: refs.length > 0 ? refs : undefined,
      sourceNodeId: node.id,
    })
    return
  }
  const prompt = composerPrompt.value.trim()
  if (prompt === '' || composerModel.value === '') {
    return
  }
  const urls = composerImageUrls(composerRefs.value)
  // 设定图锚定预约(70 号票):发送时冻结 label = 所选类型(此后改类型
  // 不影响已发任务),随提交落 sheetPending。
  const preset = activeSheetPreset.value
  await submitImageTask({
    prompt: composeSendPrompt(
      prompt,
      composerWithStyle.value,
      ipStyle.value,
      composerRefs.value,
      composerRefNames.value,
      'image',
    ),
    model: composerModel.value,
    size: composeSize(composerRatio.value, composerResolution.value) || undefined,
    background: composerTransparent.value ? 'transparent' : undefined,
    imageUrls: urls.length > 0 ? urls : undefined,
    sourceNodeId: node.id,
    sheet:
      preset && preset.nodeId === node.id
        ? { characterId: preset.characterId, variantId: preset.variantId, label: composerSheetType.value }
        : undefined,
  })
}

/** 失败任务的原地重试:同一任务回队,节点绑定不变。 */
async function onRetry(nodeId: string): Promise<void> {
  const task = taskSync.byNode.get(nodeId)
  if (!task || retryingNode.value !== '') {
    return
  }
  retryingNode.value = nodeId
  try {
    await taskSync.retry(task.id)
  } catch (e) {
    if (!taskSync.isRetryConflict(e)) {
      generateError.value = e instanceof ApiError ? e.message : '重试失败,请稍后再试'
    }
  } finally {
    retryingNode.value = ''
  }
}

/** 进行中视频任务的原地取消(12 号票):服务端同步取消网关任务并退预扣。 */
async function onCancelVideo(nodeId: string): Promise<void> {
  const task = taskSync.byNode.get(nodeId)
  if (!task || cancelingNode.value !== '') {
    return
  }
  cancelingNode.value = nodeId
  try {
    await taskSync.cancel(task.id)
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '取消失败,请稍后再试'
  } finally {
    cancelingNode.value = ''
  }
}

/** 视频任务的统一提交路径(24 号票对话框视频模式;发送落点与图片模式
 * 同款纪律):结果视频节点与连线先入图并立即落库(autosave flush 跳过
 * 防抖),再提交任务。空视频占位锚点(右键菜单「视频」,无产物、无任务
 * 绑定)发送直接填入本节点 —— 纯文生视频由此落脚;有产物或任务绑定的
 * 视频节点发送落右侧新视频节点并连线(自动选中,参考条随之切换);图片
 * 节点上切视频模式发送恒落新视频节点(图片锚点装不下视频产物,连线表达
 * 迭代来源)。videoRefs 非空 = 结构化参考(空 = 文生视频),服务端解引
 * 用;seconds 缺省 = 自动(厂商缺省);分辨率档位串直接作 size。27 号
 * 票:两条落点都把 prompt/model 写进结果视频节点。 */
async function submitVideoTask(payload: {
  prompt: string
  model: string
  size?: string
  ratio?: string
  seconds?: number
  videoRefs?: { url: string; kind: VideoRefKind; role: VideoRefRole }[]
  sourceNodeId: string
}): Promise<void> {
  if (generating.value) {
    return
  }
  const source = findNode(payload.sourceNodeId)
  if (!source) {
    return
  }
  const sourceData = source.data as MediaNodeData | undefined
  const fillsSource =
    source.type === 'video' && (sourceData?.url ?? '') === '' && !taskSync.byNode.get(source.id)
  generating.value = true
  generateError.value = ''
  try {
    let targetNodeId = source.id
    if (!fillsSource) {
      nodeSeq += 1
      targetNodeId = `video-${Date.now()}-${nodeSeq}`
      removeSelectedNodes(getSelectedNodes.value)
      addNodes([
        {
          id: targetNodeId,
          type: 'video',
          position: { x: source.position.x + 320, y: source.position.y },
          data: resultNodeData(payload.prompt, payload.model),
        },
      ])
      const added = findNode(targetNodeId)
      if (added) {
        addSelectedNodes([added])
      }
      connectNodes(source.id, targetNodeId)
    } else {
      updateNodeData(source.id, { prompt: payload.prompt, model: payload.model })
    }
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      generateError.value = '画布尚未保存成功,生成任务未提交;请先解决保存问题'
      return
    }
    const task = await client.createCanvasTask(canvasId, {
      node_id: targetNodeId,
      kind: 'video',
      prompt: payload.prompt,
      model: payload.model,
      ...(payload.size ? { size: payload.size } : {}),
      ...(payload.ratio ? { ratio: payload.ratio } : {}),
      ...(payload.seconds !== undefined ? { seconds: payload.seconds } : {}),
      ...(payload.videoRefs && payload.videoRefs.length > 0
        ? { video_refs: payload.videoRefs }
        : {}),
    })
    taskSync.track(task)
    // 发送成功随迁(74 号票,2026-11-03 用户裁决):与图片模式同款 ——
    // 视频模式草稿从来源节点整体复制给产物节点,composer 显示严格不变;
    // image 发送迁 image Map、video 发送迁 video Map,两轨不串。
    if (!fillsSource) {
      carryNodeDraft(videoDrafts, source.id, targetNodeId)
    }
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '生成任务提交失败,请稍后再试'
  } finally {
    generating.value = false
  }
}

// ---- Agent 会话(29 号票)与视频反推(13 号票)----

// 技能与聊天模型目录。服务端按请求读表,管理端的增删改即刻生效;
// 这里负责前端目录的新鲜度:窗口重新聚焦时刷新(管理端常在另一窗口
// 操作),技能失效导致生成失败时也立即刷新,让失效 chip 当场收回。
const promptTemplates = ref<PromptTemplateOption[]>([])
const promptModels = ref<string[]>([])
const promptGenerating = ref(false)
const videoReverseGenerating = ref(false)

let refreshingCatalogs = false
async function refreshCatalogs(): Promise<void> {
  if (refreshingCatalogs) {
    return
  }
  refreshingCatalogs = true
  try {
    const [templates, models] = await Promise.all([
      client.listPromptTemplateCatalog(),
      client.listPromptModels(),
    ])
    promptTemplates.value = templates
    promptModels.value = models.models
  } catch {
    /* 目录拉不到就保持现状,不打扰画布编辑 */
  } finally {
    refreshingCatalogs = false
  }
}

// ---- 本 IP 角色目录(52 号票)----

// 角色引用节点与 Agent 角色 chip 共用的目录源:按画布 ip_id 拉全树
// (51 号票目录 API)。节点只存 character_id 不存快照,渲染数据全从这
// 份目录解析 —— 目录刷新(重开画布/窗口聚焦)后角色改名、换封面、加
// 变体,节点即变,这就是「不存快照」的实证面。加载失败保持空目录:
// 节点落「角色不可用」占位(可换绑/删节点),不拦画布其他编辑。
const ipCharacters = ref<CharacterRecord[]>([])

async function refreshIPCharacters(): Promise<void> {
  if (canvasIPID.value <= 0) {
    return
  }
  try {
    ipCharacters.value = await client.listIPCharacters(canvasIPID.value)
  } catch {
    /* 拉不到就保持现状,下次聚焦再试 */
  }
}

// ---- 本 IP 场景/道具目录与元素显示名(71 号票)----

// 元素 chip 只存 entityId(角色另带 variantId),名称渲染与发送时从 IP 目录
// 实时取(52 号票不存快照精神):角色走上方 ipCharacters,场景/道具照其先例
// 补两份目录 —— 画布加载后拉一次、窗口聚焦刷新、两类各自失败静默保旧值。
// 实体或变体已删 → 解析为 null,chip 退化无名参考图(名称角标消失、不进
// 绑定行)。
const ipScenes = ref<SceneRecord[]>([])
const ipProps = ref<PropRecord[]>([])

async function refreshIPScenesAndProps(): Promise<void> {
  if (canvasIPID.value <= 0) {
    return
  }
  const ipId = canvasIPID.value
  await Promise.all([
    client.listIPScenes(ipId).then(
      (list) => {
        ipScenes.value = list
      },
      () => {
        /* 拉不到就保持现状,下次聚焦再试 */
      },
    ),
    client.listIPProps(ipId).then(
      (list) => {
        ipProps.value = list
      },
      () => {
        /* 同上 */
      },
    ),
  ])
}

const elementCatalog = computed<ElementCatalog>(() => ({
  characters: ipCharacters.value,
  scenes: ipScenes.value,
  props: ipProps.value,
}))

/** 两模式参考条的元素显示名(与条目同序同长;null = 无名)。编辑器解析后
 * 下传对话框(组件不直连 API),发送拼装用同一份。 */
const composerRefNames = computed(() => resolveElementNames(composerRefs.value, elementCatalog.value))
const videoRefNames = computed(() => resolveElementNames(videoComposerRefs.value, elementCatalog.value))

// ---- 本 IP 画面风格(69 号票)----

// 画布所属 IP 的画面风格(ips.style):直通生成预填(cut 画面 / cut→视频)
// 与 composer「带 IP 风格」开关的唯一来源。按请求读表先例(角色目录同款):
// 画布加载后拉一次、窗口聚焦刷新 —— IP 编辑对话框改风格后下一次预填即用
// 新值;空串 = 未定(不拼不显示)。
const ipStyle = ref('')

async function refreshIPStyle(): Promise<void> {
  if (canvasIPID.value <= 0) {
    return
  }
  try {
    const ip = await client.getIP(canvasIPID.value)
    ipStyle.value = ip.style ?? ''
  } catch {
    /* 拉不到就保持现状,下次聚焦再试 */
  }
}

// ---- 音色台账目录(57 号票,全局作用域)----

// 音色节点卡面与角色绑定 picker 共用的目录源:节点只存 ledger_id 不存
// 快照(角色节点同哲学),状态/试听随目录刷新。kind=voice 任务 succeeded
// 时由任务同步回调刷新(部署完成 → 台账行落库 → 节点亮起)。
const voicesCatalog = ref<VoiceRecord[]>([])

async function refreshVoices(): Promise<void> {
  try {
    voicesCatalog.value = await client.listVoices()
  } catch {
    /* 拉不到就保持现状,下次聚焦再试 */
  }
}

/** 角色节点绑定/换绑:data 只写 character_id(52 号票「不存快照」)。 */
function onCharacterBind(nodeId: string, characterId: number): void {
  updateNodeData(nodeId, { character_id: characterId } satisfies Partial<CharacterNodeData>)
  markChanged()
}

/** 落图节点 = 素材插入语义(52 号票):选中设定图按 asset_id + 内容寻址
 * 路径插为独立图片节点落视口中心,不复制字节、不连线 —— 设定图进生成
 * 链的桥(落图后经对话框参考条/首帧消费)。 */
function onCharacterLandImage(image: { asset_id: number }): void {
  insertAssetRef('image', image.asset_id, characterImageContentURL(image.asset_id))
  showNotice('已把设定图落为图片节点(视口中心)')
}

// ---- 音色闭环(57 号票)----

/** 音色表单事实落盘:updateNodeData 浅合并 + markChanged(表单逐键
 * 上抛,自动保存免费获得 —— 与絵コンテ板名同链)。 */
function onVoiceFormChange(nodeId: string, patch: Partial<VoiceNodeData>): void {
  updateNodeData(nodeId, patch)
  markChanged()
}

// 音色节点创建表单的提交路径:create task 绑本节点(表单即在节点上,
// 无结果节点要先落库的问题 —— 数据已随整图 JSON 持久化);照生图纪律
// 先 markChanged + flush 再提交,防抖窗口里的表单编辑必须先落图。
const voiceSubmitting = ref(false)

async function submitVoiceTask(nodeId: string): Promise<void> {
  const node = findNode(nodeId)
  const data = node?.data as VoiceNodeData | undefined
  if (!node || !data || voiceSubmitting.value) {
    return
  }
  voiceSubmitting.value = true
  try {
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      showNotice('画布尚未保存成功,任务未提交;请先解决保存问题')
      return
    }
    const task = await client.createCanvasTask(canvasId, {
      node_id: nodeId,
      kind: 'voice',
      prompt: data.preview_text ?? '',
      model: data.target_model ?? '',
      voice: {
        mode: data.mode,
        name: data.name,
        target_model: data.target_model ?? '',
        preview_text: data.preview_text ?? '',
        ...(data.mode === 'design' && data.voice_prompt ? { voice_prompt: data.voice_prompt } : {}),
        ...(data.mode === 'clone' && data.sample_asset_id ? { sample_asset_id: data.sample_asset_id } : {}),
      },
    })
    taskSync.track(task)
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '音色创建任务提交失败,请稍后再试')
  } finally {
    voiceSubmitting.value = false
  }
}

// 配乐/歌曲节点创作态的提交路径(60 号票;62 号票增补歌曲):kind=music
// 任务绑本节点(表单就在节点上,数据已随整图 JSON 持久化);照音色先例先
// markChanged + flush 再提交,防抖窗口里的表单编辑必须先落图。人声歌曲
// (instrumental=false)提交前先把 source:'song' 与歌词落节点 —— 'song'
// 兼作创作意图标记,audioSyncPatch 对账时不覆盖;产物由 audioSyncPatch 按
// 配乐/歌曲对(account)回填(prompt/model/lyrics/source),节点从表单态
// 翻产物态。
const musicSubmitting = ref(false)

/** 配乐/歌曲/音效创作表单的事实变更(逐键上抛 → updateNodeData 浅合并
 * 落盘,自动保存免费获得;与音色表单同一纪律)。 */
function onMusicFormChange(nodeId: string, patch: Partial<AudioNodeData>): void {
  updateNodeData(nodeId, patch)
  markChanged()
}

async function submitMusicTask(nodeId: string): Promise<void> {
  const node = findNode(nodeId)
  const data = node?.data as AudioNodeData | undefined
  if (!node || !data || musicSubmitting.value) {
    return
  }
  musicSubmitting.value = true
  try {
    // 62 号票:source:'song' = 人声歌曲意图(instrumental=false),先落节
    // 点再 flush;纯空白歌词按未携带处理(模型自动写词)。
    const instrumental = data.source !== 'song'
    if (!instrumental) {
      updateNodeData(nodeId, { source: 'song', lyrics: data.lyrics ?? '' } satisfies Partial<AudioNodeData>)
    }
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      showNotice('画布尚未保存成功,任务未提交;请先解决保存问题')
      return
    }
    const task = await client.createCanvasTask(canvasId, {
      node_id: nodeId,
      kind: 'music',
      prompt: data.prompt ?? '',
      model: data.model ?? '',
      instrumental,
      ...(!instrumental && (data.lyrics ?? '').trim() !== '' ? { lyrics: data.lyrics ?? '' } : {}),
    })
    taskSync.track(task)
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '配乐任务提交失败,请稍后再试')
  } finally {
    musicSubmitting.value = false
  }
}

// 音效节点创作态的提交路径(61 号票):kind=sfx 任务绑本节点,秒数与描述
// 已随表单变更落节点(source:'sfx' 是「音效」入口的创作意图标记,
// audioSyncPatch 对账时不覆盖);照配乐先例先 markChanged + flush 再提交,
// 防抖窗口里的表单编辑必须先落图;产物由 audioSyncPatch 按 sfx 对账
// (prompt/model/seconds 回填),节点从表单态翻产物态。
const sfxSubmitting = ref(false)

async function submitSfxTask(nodeId: string): Promise<void> {
  const node = findNode(nodeId)
  const data = node?.data as AudioNodeData | undefined
  if (!node || !data || sfxSubmitting.value) {
    return
  }
  sfxSubmitting.value = true
  try {
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      showNotice('画布尚未保存成功,任务未提交;请先解决保存问题')
      return
    }
    const task = await client.createCanvasTask(canvasId, {
      node_id: nodeId,
      kind: 'sfx',
      prompt: data.prompt ?? '',
      model: data.model ?? '',
      seconds: data.seconds ?? 0,
    })
    taskSync.track(task)
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '音效任务提交失败,请稍后再试')
  } finally {
    sfxSubmitting.value = false
  }
}

/** 音频节点创作态提交的分发(61 号票;78 号票增翻唱;79 号票增同曲换词):
 * source='sfx' 走音效链、source='cover' 走翻唱链、source='relyric' 走同曲
 * 换词链,其余(配乐/歌曲)走配乐链 —— 节点侧表单已按 source 分叉,这里
 * 同款分流。 */
function submitAudioTask(nodeId: string): void {
  const data = findNode(nodeId)?.data as AudioNodeData | undefined
  if (data?.source === 'sfx') {
    void submitSfxTask(nodeId)
  } else if (data?.source === 'cover') {
    void submitCoverTask(nodeId)
  } else if (data?.source === 'relyric') {
    void submitRelyricTask(nodeId)
  } else {
    void submitMusicTask(nodeId)
  }
}

// 克隆样本:本机上传 kind=audio 入素材库(服务端魔数裁决),成功回写
// sample_asset_id;失败轻提示,节点侧表单保持可再选。
const voiceUploading = ref(false)

async function onVoiceSampleFile(nodeId: string, file: File): Promise<void> {
  if (voiceUploading.value) {
    return
  }
  voiceUploading.value = true
  try {
    const a = await client.uploadAsset(file, 'audio', uploadIPId.value)
    updateNodeData(nodeId, { sample_asset_id: a.id } satisfies Partial<VoiceNodeData>)
    markChanged()
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '样本上传失败,请稍后再试')
  } finally {
    voiceUploading.value = false
  }
}

// 克隆样本的素材库挑选面板(与右缘面板互斥纪律一致,开时关其他面板)。
const voicePickerNodeId = ref('')
const voicePickerNode = computed(() =>
  voicePickerNodeId.value ? findNode(voicePickerNodeId.value) ?? null : null,
)
const voicePickerSelectedIds = computed<number[]>(() => {
  const data = voicePickerNode.value?.data as VoiceNodeData | undefined
  const id = data?.sample_asset_id ?? 0
  return id > 0 ? [id] : []
})

function openVoicePicker(nodeId: string): void {
  voicePickerNodeId.value = nodeId
  assetPanelOpen.value = false
  recordsPanelOpen.value = false
  assistantPanelOpen.value = false
  composerPickerOpen.value = false
  historyNodeId.value = ''
  pickerNodeId.value = ''
  levelPickerNodeId.value = ''
  panoramaPickerNodeId.value = ''
}

function closeVoicePicker(): void {
  voicePickerNodeId.value = ''
}

function onVoicePickToggle(nodeId: string, a: AssetRecord): void {
  if (a.kind !== 'audio') {
    return
  }
  const data = findNode(nodeId)?.data as VoiceNodeData | undefined
  if (!data) {
    return
  }
  const next = data.sample_asset_id === a.id ? 0 : a.id
  updateNodeData(nodeId, { sample_asset_id: next } satisfies Partial<VoiceNodeData>)
  markChanged()
}

// 翻唱节点创作态的提交路径(78 号票):kind=music 任务绑本节点,参考
// 音频按 ref_asset_id 拼素材内容寻址路径随请求上送(服务端解出真实地址
// 落任务行,素材 id 不进任务行);翻唱恒人声(instrumental:false —— 翻唱
// 是演唱,歌词留空即模型自动写词),表单事实已随整图 JSON 持久化;照配
// 乐先例先 markChanged + flush 再提交,产物由 audioSyncPatch 按 cover 对账
// (prompt/model/lyrics 回填,source:'cover' 不覆盖)。
const coverSubmitting = ref(false)

async function submitCoverTask(nodeId: string): Promise<void> {
  const node = findNode(nodeId)
  const data = node?.data as AudioNodeData | undefined
  if (!node || !data || coverSubmitting.value) {
    return
  }
  coverSubmitting.value = true
  try {
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      showNotice('画布尚未保存成功,任务未提交;请先解决保存问题')
      return
    }
    const refAssetId = data.ref_asset_id ?? 0
    const lyrics = (data.lyrics ?? '').trim()
    const task = await client.createCanvasTask(canvasId, {
      node_id: nodeId,
      kind: 'music',
      prompt: data.prompt ?? '',
      model: data.model ?? '',
      instrumental: false,
      ...(refAssetId > 0 ? { audio_ref: `/api/assets/${refAssetId}/content` } : {}),
      ...(lyrics !== '' ? { lyrics: data.lyrics ?? '' } : {}),
    })
    taskSync.track(task)
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '翻唱任务提交失败,请稍后再试')
  } finally {
    coverSubmitting.value = false
  }
}

// 翻唱参考音频:本机上传 kind=audio 入素材库(服务端魔数裁决),成功回写
// ref_asset_id;失败轻提示,节点侧表单保持可再选。
const coverRefUploading = ref(false)

async function onCoverRefFile(nodeId: string, file: File): Promise<void> {
  if (coverRefUploading.value) {
    return
  }
  coverRefUploading.value = true
  try {
    const a = await client.uploadAsset(file, 'audio', uploadIPId.value)
    updateNodeData(nodeId, { ref_asset_id: a.id } satisfies Partial<AudioNodeData>)
    markChanged()
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '参考音频上传失败,请稍后再试')
  } finally {
    coverRefUploading.value = false
  }
}

// 翻唱参考音频的素材库挑选面板(音频过滤,与音色样本挑选同范式;互斥
// 纪律一致:开时关其他面板)。
const coverPickerNodeId = ref('')
const coverPickerNode = computed(() =>
  coverPickerNodeId.value ? findNode(coverPickerNodeId.value) ?? null : null,
)
const coverPickerSelectedIds = computed<number[]>(() => {
  const data = coverPickerNode.value?.data as AudioNodeData | undefined
  const id = data?.ref_asset_id ?? 0
  return id > 0 ? [id] : []
})

function openCoverPicker(nodeId: string): void {
  coverPickerNodeId.value = nodeId
  assetPanelOpen.value = false
  recordsPanelOpen.value = false
  assistantPanelOpen.value = false
  composerPickerOpen.value = false
  historyNodeId.value = ''
  pickerNodeId.value = ''
  levelPickerNodeId.value = ''
  voicePickerNodeId.value = ''
  relyricPickerNodeId.value = ''
  panoramaPickerNodeId.value = ''
}

function closeCoverPicker(): void {
  coverPickerNodeId.value = ''
}

function onCoverPickToggle(nodeId: string, a: AssetRecord): void {
  if (a.kind !== 'audio') {
    return
  }
  const data = findNode(nodeId)?.data as AudioNodeData | undefined
  if (!data) {
    return
  }
  // 恰好 1 条:点选即绑、再点取消(换选 = 点新的一条)。
  const next = data.ref_asset_id === a.id ? 0 : a.id
  updateNodeData(nodeId, { ref_asset_id: next } satisfies Partial<AudioNodeData>)
  markChanged()
}

// 同曲换词节点创作态的提交路径(79 号票,submitCoverTask 克隆分叉;80
// 号票加 cover_strength):kind=music 任务绑本节点,参考原曲按 ref_asset_id
// 拼素材内容寻址路径恒带上送(服务端解出真实地址落任务行)、新歌词恒带
// (词是身份必需,表单必填校验保证)、风格描述非空才送(选填,空 = 不送);
// cover_strength 恒显式送 —— 与「prompt 非空才送」不同,strength 是数值型
// 没有空串歧义,缺省 0.55 也显式送(80 号票定案 8;节点缺值以缺省常量
// 兜底);instrumental 恒显式 false —— 不送会被网关缺省物化 true,
// 「instrumental:true 携带歌词」撞互斥 400(78 号票先例);照翻唱先例先
// markChanged + flush 再提交,产物由 audioSyncPatch 按 relyric 对账
// (prompt/model/lyrics/strength 回填,source:'relyric' 不覆盖)。
const relyricSubmitting = ref(false)

async function submitRelyricTask(nodeId: string): Promise<void> {
  const node = findNode(nodeId)
  const data = node?.data as AudioNodeData | undefined
  if (!node || !data || relyricSubmitting.value) {
    return
  }
  relyricSubmitting.value = true
  try {
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      showNotice('画布尚未保存成功,任务未提交;请先解决保存问题')
      return
    }
    const refAssetId = data.ref_asset_id ?? 0
    const prompt = (data.prompt ?? '').trim()
    const task = await client.createCanvasTask(canvasId, {
      node_id: nodeId,
      kind: 'music',
      model: data.model ?? '',
      instrumental: false,
      ...(refAssetId > 0 ? { audio_ref: `/api/assets/${refAssetId}/content` } : {}),
      ...(prompt !== '' ? { prompt } : {}),
      lyrics: data.lyrics ?? '',
      cover_strength: data.strength ?? RELYRIC_STRENGTH_DEFAULT,
    })
    taskSync.track(task)
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '同曲换词任务提交失败,请稍后再试')
  } finally {
    relyricSubmitting.value = false
  }
}

// 同曲换词参考原曲:本机上传 kind=audio 入素材库(服务端魔数裁决),成功
// 回写 ref_asset_id;失败轻提示,节点侧表单保持可再选(79 号票照翻唱链
// 克隆,在途旗标分立)。
const relyricRefUploading = ref(false)

async function onRelyricRefFile(nodeId: string, file: File): Promise<void> {
  if (relyricRefUploading.value) {
    return
  }
  relyricRefUploading.value = true
  try {
    const a = await client.uploadAsset(file, 'audio', uploadIPId.value)
    updateNodeData(nodeId, { ref_asset_id: a.id } satisfies Partial<AudioNodeData>)
    markChanged()
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '参考原曲上传失败,请稍后再试')
  } finally {
    relyricRefUploading.value = false
  }
}

// 同曲换词参考原曲的素材库挑选面板(音频过滤,翻唱挑选面板同范式;互斥
// 纪律一致:开时关其他面板)。
const relyricPickerNodeId = ref('')
const relyricPickerNode = computed(() =>
  relyricPickerNodeId.value ? findNode(relyricPickerNodeId.value) ?? null : null,
)
const relyricPickerSelectedIds = computed<number[]>(() => {
  const data = relyricPickerNode.value?.data as AudioNodeData | undefined
  const id = data?.ref_asset_id ?? 0
  return id > 0 ? [id] : []
})

function openRelyricPicker(nodeId: string): void {
  relyricPickerNodeId.value = nodeId
  assetPanelOpen.value = false
  recordsPanelOpen.value = false
  assistantPanelOpen.value = false
  composerPickerOpen.value = false
  historyNodeId.value = ''
  pickerNodeId.value = ''
  levelPickerNodeId.value = ''
  voicePickerNodeId.value = ''
  coverPickerNodeId.value = ''
  panoramaPickerNodeId.value = ''
}

function closeRelyricPicker(): void {
  relyricPickerNodeId.value = ''
}

function onRelyricPickToggle(nodeId: string, a: AssetRecord): void {
  if (a.kind !== 'audio') {
    return
  }
  const data = findNode(nodeId)?.data as AudioNodeData | undefined
  if (!data) {
    return
  }
  // 恰好 1 条:点选即绑、再点取消(换选 = 点新的一条)。
  const next = data.ref_asset_id === a.id ? 0 : a.id
  updateNodeData(nodeId, { ref_asset_id: next } satisfies Partial<AudioNodeData>)
  markChanged()
}

// 参考音频节点事件的 source 分发(79 号票):ref-file / pick-ref 是 cover
// 与 relyric 共用的节点事件(都操作 ref_asset_id 与 audio 上传),按节点
// source 分流到各自链路(在途旗标分立,上传/提交互不误禁);translate 操
// 作 lyrics 字段与 source 无关,翻唱/同曲换词共用 onCoverTranslate。
function onAudioRefFile(nodeId: string, file: File): void {
  const data = findNode(nodeId)?.data as AudioNodeData | undefined
  if (data?.source === 'relyric') {
    void onRelyricRefFile(nodeId, file)
  } else {
    void onCoverRefFile(nodeId, file)
  }
}

// ---- 全景节点(81 号票,第十四种节点类型):创作态表单在节点上,提交
// = kind=image + scene_type=3d_panorama 的 canvas_task 绑本节点 ----

// 全景创作表单的事实变更(逐键上抛 → updateNodeData 浅合并落盘,自动保存
// 免费获得;与音色/音频表单同一纪律)。
function onPanoramaFormChange(nodeId: string, patch: Partial<PanoramaNodeData>): void {
  updateNodeData(nodeId, patch)
  markChanged()
}

// 参考场景图:本机上传 kind=image 入素材库,成功回写 ref_asset_id;失败
// 轻提示,节点侧表单保持可再选。
const panoramaRefUploading = ref(false)

async function onPanoramaRefFile(nodeId: string, file: File): Promise<void> {
  if (panoramaRefUploading.value) {
    return
  }
  panoramaRefUploading.value = true
  try {
    const a = await client.uploadAsset(file, 'image', uploadIPId.value)
    updateNodeData(nodeId, { ref_asset_id: a.id } satisfies Partial<PanoramaNodeData>)
    markChanged()
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '参考图上传失败,请稍后再试')
  } finally {
    panoramaRefUploading.value = false
  }
}

// 参考场景图的素材库挑选面板(cover/relyric picker 同款纪律):恰好 1 条,
// 点选即绑、再点取消;开时按右缘面板互斥组关其他面板。
const panoramaPickerNodeId = ref('')
const panoramaPickerNode = computed(() =>
  panoramaPickerNodeId.value ? findNode(panoramaPickerNodeId.value) ?? null : null,
)
const panoramaPickerSelectedIds = computed<number[]>(() => {
  const data = panoramaPickerNode.value?.data as PanoramaNodeData | undefined
  const id = data?.ref_asset_id ?? 0
  return id > 0 ? [id] : []
})

function openPanoramaPicker(nodeId: string): void {
  panoramaPickerNodeId.value = nodeId
  assetPanelOpen.value = false
  recordsPanelOpen.value = false
  assistantPanelOpen.value = false
  composerPickerOpen.value = false
  historyNodeId.value = ''
  pickerNodeId.value = ''
  levelPickerNodeId.value = ''
  voicePickerNodeId.value = ''
  coverPickerNodeId.value = ''
  relyricPickerNodeId.value = ''
}

function closePanoramaPicker(): void {
  panoramaPickerNodeId.value = ''
}

function onPanoramaPickToggle(nodeId: string, a: AssetRecord): void {
  if (a.kind !== 'image') {
    return
  }
  const data = findNode(nodeId)?.data as PanoramaNodeData | undefined
  if (!data) {
    return
  }
  // 恰好 1 条:点选即绑、再点取消(换选 = 点新的一条)。
  const next = data.ref_asset_id === a.id ? 0 : a.id
  updateNodeData(nodeId, { ref_asset_id: next } satisfies Partial<PanoramaNodeData>)
  markChanged()
}

// 全景创作态的提交路径(81 号票,固定契约):kind=image 任务绑本节点,
// **prompt 恒空串**(上游原生全景不吃提示词)、scene_type 恒显式送
// '3d_panorama'、image_urls 恒恰好 1 条(参考场景图按素材内容寻址路径,
// 服务端解出真实地址);n 由服务端 worker 恒按 1 出图(前端契约不携带)。
// 照音色/音频先例先 markChanged + flush 再提交,防抖窗口里的表单编辑必须
// 先落图;产物由 panoramaSyncPatch 回填节点自身(重新生成 = 原地替换,
// 旧产物留素材库)。
const panoramaSubmitting = ref(false)

async function submitPanoramaTask(nodeId: string): Promise<void> {
  const node = findNode(nodeId)
  const data = node?.data as PanoramaNodeData | undefined
  // 在途任务(排队/生成中)不接受重复提交;失败/取消是终态,节点重按
  // 「生成全景」发新任务(或失败行走原地重试)。
  const active = taskSync.byNode.get(nodeId)
  if (
    !node ||
    !data ||
    panoramaSubmitting.value ||
    (active && (active.status === 'queued' || active.status === 'running'))
  ) {
    return
  }
  if (!(data.ref_asset_id > 0) || (data.model ?? '') === '') {
    showNotice('先配一张参考场景图并选择模型,再生成全景')
    return
  }
  panoramaSubmitting.value = true
  try {
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      showNotice('画布尚未保存成功,任务未提交;请先解决保存问题')
      return
    }
    const task = await client.createCanvasTask(canvasId, {
      node_id: nodeId,
      kind: 'image',
      prompt: '',
      model: data.model ?? '',
      image_urls: [assetContentURL(data.ref_asset_id)],
      scene_type: PANO_SCENE_TYPE,
    })
    taskSync.track(task)
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '全景任务提交失败,请稍后再试')
  } finally {
    panoramaSubmitting.value = false
  }
}

// ---- 全景球面查看层(81 号票):编辑器级单实例,产物态整卡点击 /
// 「直接环视」置位素材 id;贴图按它拼 /api/assets/{id}/content 同源地址。 ----

const panoramaViewerAssetId = ref<number | null>(null)

function openPanoramaViewer(assetId: number): void {
  if (assetId > 0) {
    panoramaViewerAssetId.value = assetId
  }
}

function openAudioRefPicker(nodeId: string): void {
  const data = findNode(nodeId)?.data as AudioNodeData | undefined
  if (data?.source === 'relyric') {
    openRelyricPicker(nodeId)
  } else {
    openCoverPicker(nodeId)
  }
}

// 「英→中」翻译(78 号票确认式):调翻译端点,译文回填替换歌词框,人工
// 可再改;空框禁用(按钮侧),这里再挡一道。模型取 /prompt-models 目录
// 首项(token 轨聊天模型目录,翻译与生成提示词同族计费);79 号票起翻唱
// 与同曲换词共用(操作 lyrics 字段,与 source 无关)。
const translatingNodeId = ref('')

async function onCoverTranslate(nodeId: string): Promise<void> {
  const data = findNode(nodeId)?.data as AudioNodeData | undefined
  const text = (data?.lyrics ?? '').trim()
  const model = promptModels.value[0] ?? ''
  if (!data || text === '' || translatingNodeId.value !== '') {
    return
  }
  // 模型目录为空是环境异常,显式反馈而非静默吞掉;空歌词框仍按「空框
  // 禁用」语义静默(按钮侧已禁用,这里只是兜底)。
  if (model === '') {
    showNotice('暂无可用聊天模型,请先在管理台配置提示词模型')
    return
  }
  translatingNodeId.value = nodeId
  try {
    const result = await client.translateLyrics(canvasId, { text: data.lyrics ?? '', model })
    updateNodeData(nodeId, { lyrics: result.text } satisfies Partial<AudioNodeData>)
    markChanged()
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '歌词翻译失败,请稍后再试')
  } finally {
    translatingNodeId.value = ''
  }
}

// 台词合成(消费闭环):先落右侧音频节点 + voice→audio 边并入图(生图
// 纪律),flush 后提交 kind=tts 任务绑音频节点 —— 浏览器随后关闭,节点、
// 连线与任务都在。
const speechSubmitting = ref(false)

async function onVoiceSpeech(nodeId: string, payload: { text: string; instruction: string }): Promise<void> {
  const node = findNode(nodeId)
  const data = node?.data as VoiceNodeData | undefined
  if (!node || !data || !data.ledger_id || speechSubmitting.value) {
    return
  }
  speechSubmitting.value = true
  try {
    nodeSeq += 1
    const audioId = `audio-${Date.now()}-${nodeSeq}`
    removeSelectedNodes(getSelectedNodes.value)
    addNodes([
      {
        id: audioId,
        type: 'audio',
        position: { x: node.position.x + 380, y: node.position.y },
        data: { asset_id: 0, source: 'tts', text: payload.text } satisfies AudioNodeData,
      },
    ])
    const added = findNode(audioId)
    if (added) {
      addSelectedNodes([added])
    }
    connectNodes(nodeId, audioId)
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      showNotice('画布尚未保存成功,任务未提交;请先解决保存问题')
      return
    }
    const task = await client.createCanvasTask(canvasId, {
      node_id: audioId,
      kind: 'tts',
      prompt: payload.text,
      model: data.target_model ?? '',
      tts: {
        voice_ledger_id: data.ledger_id,
        text: payload.text,
        ...(payload.instruction ? { instruction: payload.instruction } : {}),
      },
    })
    taskSync.track(task)
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '台词合成任务提交失败,请稍后再试')
  } finally {
    speechSubmitting.value = false
  }
}

// 删除音色:二次确认后先经网关 delete_voice 成功再删台账行(服务端序);
// 成功后节点回表单态(台账引用清空,可再建),目录刷新。节点本身仅
// 表单事实,不动整图其他部分。
const deletingVoice = ref(false)

async function onDeleteVoice(nodeId: string): Promise<void> {
  const data = findNode(nodeId)?.data as VoiceNodeData | undefined
  const ledgerId = data?.ledger_id ?? 0
  if (!ledgerId || deletingVoice.value) {
    return
  }
  if (!window.confirm(`删除音色「${data?.name || ledgerId}」?上游与台账将一并删除,不可恢复。`)) {
    return
  }
  deletingVoice.value = true
  try {
    await client.deleteVoice(ledgerId)
    updateNodeData(nodeId, { ledger_id: undefined, status: undefined } satisfies Partial<VoiceNodeData>)
    markChanged()
    void refreshVoices()
    showNotice('音色已删除')
  } catch (e) {
    if (e instanceof ApiError && e.code === 'voice_in_use') {
      showNotice('音色仍被角色绑定,请先在角色详情中解除绑定')
    } else {
      showNotice(e instanceof ApiError ? e.message : '删除音色失败,请稍后再试')
    }
  } finally {
    deletingVoice.value = false
  }
}

/** Agent 会话的一轮(29 号票;31 号票起走流式;32 号票带媒体;63 号票起
 * 走 Agent 工具循环端点):输入作本轮主题/修改意见,media 为本轮附件引用,
 * 服务端把技能渲染文本作首条指令、拼历史与本轮输入,带工具定义经网关
 * 流式循环生成。delta 实时写节点文本区(不标脏,autosave 防抖不被高频
 * 打扰);tool_call/tool_result 落过程时间线(UI 态),写图类 tool_result
 * 由前端经 applyAgentToolResult 落图(ADR 0006 单一写者),应用失败显式
 * 报错不静默;收尾一次性落盘 —— 成功追加对话历史(20 轮上限截断最旧,
 * 媒体随轮进历史;assistant 轮 = 最终回答全文 + 工具摘要行,循环中间帧
 * 不入持久历史)、持久固化设定段(52 号票历史固化)、清空待发附件并沿
 * 连线自动投递,失败保留已流出文本与待发附件(不回滚、不追加历史不投递)。
 * 技能刚被删/停用时立刻刷新目录,悬空 chip 当场收回。 */
async function onGeneratePrompt(
  nodeId: string,
  payload: {
    template_id?: number
    topic: string
    model: string
    media: AgentChatMedia[]
    history: AgentChatMessage[]
    character_ids: number[]
    character_section?: string
  },
): Promise<void> {
  if (promptGenerating.value) {
    return
  }
  const node = findNode(nodeId)
  if (!node || payload.topic === '' || payload.model === '') {
    return
  }
  promptGenerating.value = true
  generateError.value = ''
  agentActiveNodeId.value = nodeId
  agentToolSteps.value = []
  agentLayout = null
  // 流中途失败时已到手的增量(text)用于保留部分文本;成功路径以 done
  // 事件的累计全文为准。
  let text = ''
  try {
    const full = await client.agentStream(
      canvasId,
      {
        node_id: nodeId,
        ...(payload.template_id != null ? { template_id: payload.template_id } : {}),
        topic: payload.topic,
        model: payload.model,
        ...(payload.media.length > 0 ? { media: payload.media } : {}),
        ...(payload.history.length > 0 ? { history: payload.history } : {}),
        // 角色注入(52 号票历史固化):有固化段回传固化段,否则首轮带
        // character_ids 取最新数据渲染。
        ...agentCharacterInjection(payload.character_ids, payload.character_section),
      },
      {
        onDelta: (delta) => {
          text += delta
          updateNodeData(nodeId, { text })
        },
        onToolCall: (ev) => {
          agentToolSteps.value = upsertAgentToolStep(agentToolSteps.value, ev)
        },
        onToolResult: (ev) => {
          agentToolSteps.value = upsertAgentToolStep(agentToolSteps.value, ev)
          // 写图类结果由前端落图(ADR 0006):未注册应用器而有 payload 的
          // 结果显式报错,不静默丢弃。
          const applyError = applyAgentToolResult(ev.name, ev.payload)
          if (applyError) {
            generateError.value = applyError
          }
        },
      },
    )
    // 持久纪律(63 号票):assistant 轮 = 最终回答全文 + 工具调用摘要行;
    // 摘要行只进历史(会话面板可见做了什么),文本区保持纯回答 —— 投递
    // 到下游的是干净产物。
    const assistant = full.summary ? `${full.text}\n\n${full.summary}` : full.text
    const messages = appendAgentTurn(payload.history, payload.topic, assistant, payload.media)
    updateNodeData(nodeId, {
      text: full.text,
      messages,
      character_section: full.character_section || undefined,
    })
    // 发送成功即清空进历史:待发附件的引用已随本轮进 messages。
    clearAgentAttachments(nodeId)
    markChanged()
    deliverPromptFrom(nodeId)
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '提示词生成失败,请稍后再试'
    // 技能刚被删除/停用时本地目录已过期:立刻刷新,悬空 chip 当场收回。
    if (e instanceof ApiError && (e.status === 404 || e.code === 'template_disabled')) {
      void refreshCatalogs()
    }
    // 流中途失败:已流出文本保留在节点并落盘(重开画布可见当时进展);
    // 待发附件一并保留,修正后可直接重发。
    if (text !== '') {
      markChanged()
    }
  } finally {
    promptGenerating.value = false
  }
}

// Agent 会话在途的工具过程(63 号票,UI 态不入节点 data):只绑定发起
// 发送的那个节点,时间线在会话结束(含失败)后保留到下次发送。
const agentActiveNodeId = ref('')
const agentToolSteps = ref<AgentToolStep[]>([])

// ===== Agent 工具落图应用器(66 号票,ADR 0006 单一写者) =====

/** 同一轮会话里多个产物的集中布局状态(发送开始归零):锚点只在首个产物
 * 时取一次,后续产物都从同一锚点按网格密集铺开 —— 列内自上而下、满
 * AGENT_LAYOUT_ROWS 行换列。原「上一新节点右侧 + 对角线级联」会随产物
 * 连选把锚点带走,一串产物沿对角线甩散(用户反馈,66 号票口径修正)。 */
let agentLayout: { base: { x: number; y: number }; x: number; y: number; rows: number } | null = null

/** 网格步进常量:剧本卡与分镜卡同为 340 宽、高约 130-170(缩略条
 * overflow-x 不换行),列宽/行高留一道缝即可;4 行换列。 */
const AGENT_LAYOUT_COL_WIDTH = 380
const AGENT_LAYOUT_ROW_HEIGHT = 210
const AGENT_LAYOUT_ROWS = 4

/** Agent 产物的落位锚:首个产物取当前选中节点右侧(产物与工作对象相邻,
 * 与 dropFrameNode 的落图习惯一致;偏移 420 ≥ Agent 卡加宽后的 380,选中
 * Agent 节点发起生成也不叠卡),无选中落视口中心(与右键菜单落节点同规);
 * 此后本次发送内的产物不再跟随选中,统一从该锚点网格步进。 */
function agentProducedPosition(): { x: number; y: number } {
  if (agentLayout == null) {
    const selected = getSelectedNodes.value
    const base =
      selected.length > 0
        ? { x: selected[selected.length - 1].position.x + 420, y: selected[selected.length - 1].position.y }
        : viewportCenterPosition()
    agentLayout = { base, x: base.x, y: base.y, rows: 0 }
  }
  const pos = { x: agentLayout.x, y: agentLayout.y }
  agentLayout.y += AGENT_LAYOUT_ROW_HEIGHT
  agentLayout.rows += 1
  if (agentLayout.rows >= AGENT_LAYOUT_ROWS) {
    agentLayout.x += AGENT_LAYOUT_COL_WIDTH
    agentLayout.y = agentLayout.base.y
    agentLayout.rows = 0
  }
  return pos
}

/** Agent 产物节点落图(addNode 的工具版):整节点草案原子落进本地图状态,
 * 新节点即选中(与 addNode 同);addNodes 触发 'add' 变更事件已 markDirty,
 * autosave 链接管落库。不连边 —— script 不作任何连线端点(64 号票),
 * 絵コンテ落点也没有来源语义。 */
function addAgentProducedNode(type: CanvasNodeType, data: CanvasNodeData): void {
  nodeSeq += 1
  const id = `${type}-${Date.now()}-${nodeSeq}`
  addNodes([{ id, type, position: agentProducedPosition(), data }])
  removeSelectedNodes(getSelectedNodes.value)
  const added = findNode(id)
  if (added) {
    addSelectedNodes([added])
  }
  // 落点自动入组(72 号票 C4):Agent 产物落点中心在组框内即成成员。
  adoptLandedNode(id)
}

/** save_outline / save_script:script 节点草案(64 号票载体,payload =
 * title+text);校验不过抛错,由 applyAgentToolResult 显式上报。 */
function applyAgentScriptDraft(payload: unknown): void {
  const draft = scriptDraftFromPayload(payload)
  const data: ScriptNodeData = { title: draft.title, text: draft.text }
  addAgentProducedNode('script', data)
}

/** save_storyboard:絵コンテ节点草案(cuts 为 53 号票结构 + 67 号票
 * shot/character_ids,画面 asset_id 恒空 → 卡面「未配画面」占位)。
 * 73 号票:brief trim 后非空才落 StoryboardNodeData.brief,旧 payload
 * 无键不落、旧板不受影响。 */
function applyAgentStoryboardDraft(payload: unknown): void {
  const draft = storyboardDraftFromPayload(payload)
  const data: StoryboardNodeData = { title: draft.title, cuts: draft.cuts }
  if (draft.brief !== undefined) {
    data.brief = draft.brief
  }
  addAgentProducedNode('storyboard', data)
}

// 库表/只读类工具(create_*/list_assets/read_source):后端已直写或只读,
// 前端无可落图之物 —— 注册空应用器。这令 63 号票「有 payload 却无应用器
// = 显式报错」的契约只对真正的版本偏差(客户端缺工具)触发,而不是误伤
// 带回执 payload 的库表类结果。
const AGENT_NOOP_APPLY_TOOLS = ['create_character', 'create_scene', 'create_prop', 'list_assets', 'read_source']
for (const name of AGENT_NOOP_APPLY_TOOLS) {
  setAgentToolApplier(name, () => {})
}
setAgentToolApplier('save_outline', applyAgentScriptDraft)
setAgentToolApplier('save_script', applyAgentScriptDraft)
setAgentToolApplier('save_storyboard', applyAgentStoryboardDraft)
// set_style(69 号票):库表类,后端已写 ips.style;回执只刷新本地风格
// 缓存(本画布所属 IP 才认),让同一编辑器会话里下一次直通预填即用新值
// —— UI 态,不落图、不入节点 data(工具帧不进持久会话历史,63 号票)。
setAgentToolApplier('set_style', (payload) => {
  const receipt = styleFromPayload(payload)
  if (receipt.ipId === canvasIPID.value) {
    ipStyle.value = receipt.style
  }
})
onBeforeUnmount(() => {
  // 编辑器实例卸载即注销应用器:闭包持着旧图状态,残留会写进重挂后的
  // 新编辑器(63 号票 setAgentToolApplier(name, null) 的注销语义)。
  for (const name of [...AGENT_NOOP_APPLY_TOOLS, 'save_outline', 'save_script', 'save_storyboard', 'set_style']) {
    setAgentToolApplier(name, null)
  }
})

/** 技能变更(选中/移除/悬空收回)= 开新会话:写 skill_id 并清空对话
 * 历史与未发送附件,连带清角色 chip 与固化段(52 号票:换技能清历史
 * 重算,注入的角色设定随会话一起作废 —— 固化段属会话状态,同作废,
 * 新会话首轮按最新角色数据重新渲染);文本草稿保留,已投递文本不受影响。 */
function onSkillChange(nodeId: string, skillId: number | null): void {
  updateNodeData(nodeId, {
    ...(skillId != null ? { skill_id: skillId } : { skill_id: undefined }),
    messages: [],
    character_ids: undefined,
    character_section: undefined,
  })
  clearAgentAttachments(nodeId)
  markChanged()
}

/** 投递(29 号票推模式):把 Agent 节点当前文本写进所有下游连线上的媒体
 * 节点 prompt 字段(产物 url/asset_id 不动,仅覆盖 prompt;下游含分析
 * 节点时只投媒体节点);无下游媒体节点时结果只留本节点。生成成功自动
 * 投递一次,手改后可点「投递」重推。 */
function deliverPromptFrom(agentNodeId: string): number {
  const node = findNode(agentNodeId)
  const data = node?.data as AgentNodeData | undefined
  const text = data?.text.trim() ?? ''
  if (!node || text === '') {
    return 0
  }
  let delivered = 0
  for (const edge of toObject().edges) {
    if (edge.source !== agentNodeId) {
      continue
    }
    const target = findNode(edge.target)
    if (target && (target.type === 'image' || target.type === 'video')) {
      updateNodeData(target.id, { prompt: text })
      delivered += 1
    }
  }
  if (delivered > 0) {
    markChanged()
  }
  return delivered
}

function onDeliver(agentNodeId: string): void {
  deliverPromptFrom(agentNodeId)
}

/** Agent 节点的「投递」按钮可用性 = 下游连线上存在媒体节点(按连线源
 * 汇总,供节点禁用态)。 */
const downstreamHasMedia = computed(() => {
  const isMedia = new Set<string>()
  const typeOf = (id: string) => flowNodes.value.find((n) => n.id === id)?.type
  for (const edge of flowEdges.value) {
    const t = typeOf(edge.target)
    if (t === 'image' || t === 'video') {
      isMedia.add(edge.source)
    }
  }
  return isMedia
})

// ---- Agent 媒体附件与会话历史面板(32 号票)----

// 待发附件按节点 id 分桶(编辑器持有的 UI 态,不入节点 data/整图 JSON):
// 选中/挑选即上传,发送成功/换技能/新会话清空对应桶。
const agentAttachments = ref<Record<string, PendingAgentMedia[]>>({})

function agentAttachmentsOf(nodeId: string): PendingAgentMedia[] {
  return agentAttachments.value[nodeId] ?? []
}

function setAgentAttachments(nodeId: string, list: PendingAgentMedia[]): void {
  agentAttachments.value = { ...agentAttachments.value, [nodeId]: list }
}

function clearAgentAttachments(nodeId: string): void {
  if (!agentAttachments.value[nodeId]?.length) {
    return
  }
  const next = { ...agentAttachments.value }
  delete next[nodeId]
  agentAttachments.value = next
}

const agentUploading = ref(false)

const AGENT_CAP_MESSAGES: Record<AgentMediaKind, string> = {
  image: '单条消息最多 4 张图片,请先移除或开新会话',
  video: '单条消息最多 1 个视频,请先移除或开新会话',
}

/** Agent 节点的本机附件上传(32 号票,选中即上传):逐个文件入素材库,
 * 上传中/失败的 chip 留在输入区可移除;超限的文件直接报错不传字节(与
 * 服务端「单条 ≤4 图 + ≤1 视频」同款前置纪律)。 */
async function onAgentAttachFiles(nodeId: string, files: File[]): Promise<void> {
  if (agentUploading.value) {
    return
  }
  agentUploading.value = true
  try {
    for (const file of files) {
      const kind = uploadKindOf(file)
      const list = agentAttachmentsOf(nodeId)
      if (!hasAgentMediaSlot(list, kind)) {
        generateError.value = AGENT_CAP_MESSAGES[kind]
        continue
      }
      const pending: PendingAgentMedia = { id: nextAgentMediaId(), kind, state: 'uploading' }
      setAgentAttachments(nodeId, [...agentAttachmentsOf(nodeId), pending])
      try {
        const a = await client.uploadAsset(file, kind, uploadIPId.value)
        setAgentAttachments(
          nodeId,
          agentAttachmentsOf(nodeId).map((m) =>
            m.id === pending.id ? { ...m, state: 'ready', ref: a.content_url, assetId: a.id } : m,
          ),
        )
      } catch (e) {
        setAgentAttachments(
          nodeId,
          agentAttachmentsOf(nodeId).map((m) =>
            m.id === pending.id
              ? { ...m, state: 'failed', error: e instanceof ApiError ? e.message : '上传失败,请稍后再试' }
              : m,
          ),
        )
      }
    }
  } finally {
    agentUploading.value = false
  }
}

/** 素材库点选(32 号票):选中即挂待发附件(ready,内容寻址引用,与上
 * 传两路引用形状一致),再点取消;超限拒收与上传入口同一套纪律。 */
function onAgentPickToggle(nodeId: string, a: AssetRecord): void {
  if (a.kind !== 'image' && a.kind !== 'video') {
    return
  }
  const list = agentAttachmentsOf(nodeId)
  const existing = list.find((m) => m.assetId === a.id)
  if (existing) {
    setAgentAttachments(nodeId, list.filter((m) => m.id !== existing.id))
    return
  }
  if (!hasAgentMediaSlot(list, a.kind)) {
    generateError.value = AGENT_CAP_MESSAGES[a.kind]
    return
  }
  setAgentAttachments(nodeId, [
    ...list,
    { id: nextAgentMediaId(), kind: a.kind, state: 'ready', ref: a.content_url, assetId: a.id },
  ])
}

function onAgentDetach(nodeId: string, id: number): void {
  setAgentAttachments(nodeId, agentAttachmentsOf(nodeId).filter((m) => m.id !== id))
}

/** 新会话(32 号票显式入口):清空对话历史、未发送附件、角色 chip 与
 * 固化段(52 号票:新会话不背旧会话的注入配置,固化段同作废),技能
 * 不变 —— 此前唯一清历史途径是换技能,太隐蔽。 */
function onAgentNewSession(nodeId: string): void {
  updateNodeData(nodeId, { messages: [], character_ids: undefined, character_section: undefined })
  clearAgentAttachments(nodeId)
  markChanged()
}

/** Agent 角色 chip 变更(52 号票):选择序落节点 data,换技能/新会话由
 * 上面两个入口连带清空。chip 变更即注入配置变更,固化段一并作废 ——
 * 下一轮按当前选择重新取最新角色数据渲染(已发送轮次的文本不受影响,
 * 历史固化只保护已发生的对话)。 */
function onAgentCharactersChange(nodeId: string, ids: number[]): void {
  updateNodeData(nodeId, {
    character_ids: ids.length > 0 ? ids : undefined,
    character_section: undefined,
  })
  markChanged()
}

// 会话历史 / 素材选择面板的节点绑定:点哪个 Agent 节点开谁的;与素材库、
// 生成记录面板同占画布右缘,四方互斥。
const historyNodeId = ref('')
const pickerNodeId = ref('')

const historyNode = computed(() => (historyNodeId.value ? findNode(historyNodeId.value) ?? null : null))
const pickerNode = computed(() => (pickerNodeId.value ? findNode(pickerNodeId.value) ?? null : null))

const historyMessages = computed<AgentChatMessage[]>(() => {
  const data = historyNode.value?.data as AgentNodeData | undefined
  return data?.messages ?? []
})

const pickerSelectedIds = computed<number[]>(() =>
  agentAttachmentsOf(pickerNodeId.value)
    .map((m) => m.assetId)
    .filter((id): id is number => id != null),
)

function openAgentHistory(nodeId: string): void {
  if (historyNodeId.value === nodeId) {
    historyNodeId.value = ''
    return
  }
  historyNodeId.value = nodeId
  pickerNodeId.value = ''
  assetPanelOpen.value = false
  recordsPanelOpen.value = false
  assistantPanelOpen.value = false
  composerPickerOpen.value = false
  levelPickerNodeId.value = ''
  panoramaPickerNodeId.value = ''
}

function openAgentPicker(nodeId: string): void {
  if (pickerNodeId.value === nodeId) {
    pickerNodeId.value = ''
    return
  }
  pickerNodeId.value = nodeId
  historyNodeId.value = ''
  assetPanelOpen.value = false
  recordsPanelOpen.value = false
  assistantPanelOpen.value = false
  composerPickerOpen.value = false
  levelPickerNodeId.value = ''
  panoramaPickerNodeId.value = ''
}

/** 清空会话(历史面板顶部按钮):与新会话同一语义,清后节点可重新开始。 */
function clearAgentHistory(nodeId: string): void {
  onAgentNewSession(nodeId)
}

/** 反推/派生的落图纪律(11/13 号票共用,29 号票落点改 Agent):生成的
 * 提示词恒落为新 Agent 节点,与来源节点连线(派生关系可见),图由自动
 * 保存收尾;新会话无历史,文本可手编后投递下游媒体节点。 */
function landAgentNode(sourceNodeId: string, text: string): void {
  const node = findNode(sourceNodeId)
  if (!node) {
    return
  }
  nodeSeq += 1
  const newId = `agent-${Date.now()}-${nodeSeq}`
  addNodes([
    {
      id: newId,
      type: 'agent',
      position: { x: node.position.x + 260, y: node.position.y },
      data: { text } satisfies AgentNodeData,
    },
  ])
  connectNodes(sourceNodeId, newId)
}

/** 视频反推提示词(13 号票):以视频节点持有的地址为输入,经网关多模态
 * 聊天同步分析;结果恒落为新 Agent 节点并与视频节点连线(29 号票,原为
 * 「新提示词节点」;连线不变),可手编后投递下游媒体节点形成闭环。 */
async function onReversePrompt(
  videoNodeId: string,
  payload: { model: string },
): Promise<void> {
  if (videoReverseGenerating.value) {
    return
  }
  const node = findNode(videoNodeId)
  const data = node?.data as MediaNodeData | undefined
  if (!node || !data?.url || payload.model === '') {
    return
  }
  videoReverseGenerating.value = true
  generateError.value = ''
  try {
    const result = await client.reversePrompt(canvasId, {
      node_id: videoNodeId,
      video_url: data.url,
      model: payload.model,
    })
    landAgentNode(videoNodeId, result.text)
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '视频反推失败,请稍后再试'
  } finally {
    videoReverseGenerating.value = false
  }
}

// ---- 画布分析(17 号票)----

// 在途分析绑定到分析节点 id:来源节点上的按钮只看「有没有分析在跑」,
// 分析节点自己则按 id 命中「分析中…」占位。一次只跑一个分析(聊天动作
// 无取消语义,连点只会多花钱)。
const analyzingNode = ref('')

/** 执行一次分析:以来源节点的产物地址发起同步调用,文本写入分析节点。
 * 失败时分析节点保留(文本为空),由横幅报错 —— 空节点可原地重新分析
 * 或删除(选中 + Delete)。 */
async function runAnalysis(
  sourceNodeId: string,
  analysisNodeId: string,
  payload: { model: string },
): Promise<void> {
  const source = findNode(sourceNodeId)
  const media = source?.data as MediaNodeData | undefined
  if (!source || !media?.url || payload.model === '') {
    return
  }
  if (source.type !== 'video' && source.type !== 'image') {
    return
  }
  analyzingNode.value = analysisNodeId
  generateError.value = ''
  try {
    const result = await client.analyzeMedia(canvasId, {
      node_id: analysisNodeId,
      media_url: media.url,
      media_kind: source.type,
      model: payload.model,
    })
    updateNodeData(analysisNodeId, { text: result.text, model: payload.model })
    markChanged()
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '分析失败,请稍后再试'
  } finally {
    analyzingNode.value = ''
  }
}

/** 视频/图片节点上的「分析」动作:分析节点与连线先入图并立即落盘
 * (flush 跳过防抖),再发起同步调用 —— 与生成任务「结果节点先落库再
 * 提交」同一纪律,分析比反推慢,用户需要看到占位。 */
async function onAnalyzeAction(
  sourceNodeId: string,
  payload: { model: string },
): Promise<void> {
  if (analyzingNode.value !== '') {
    return
  }
  const source = findNode(sourceNodeId)
  if (!source || (source.type !== 'video' && source.type !== 'image')) {
    return
  }
  nodeSeq += 1
  const analysisId = `analysis-${Date.now()}-${nodeSeq}`
  addNodes([
    {
      id: analysisId,
      type: 'analysis',
      position: { x: source.position.x + 260, y: source.position.y },
      data: initialData('analysis'),
    },
  ])
  connectNodes(sourceNodeId, analysisId)
  markChanged()
  const saved = await autosave.flush()
  if (!saved) {
    generateError.value = '画布尚未保存成功,分析未发起;请先解决保存问题'
    return
  }
  await runAnalysis(sourceNodeId, analysisId, payload)
}

/** 空分析节点的原地重新分析:经连线找回来源媒体节点,不新建节点。 */
async function onReanalyze(
  analysisNodeId: string,
  payload: { model: string },
): Promise<void> {
  if (analyzingNode.value !== '') {
    return
  }
  const sourceId = toObject().edges.find((e) => e.target === analysisNodeId)?.source
  if (!sourceId) {
    return
  }
  await runAnalysis(sourceId, analysisNodeId, payload)
}

// ---- 预演台(39 号票)----

// 渲染帧上传在途的节点 id('' = 无):渲染本身是本地 WebGL 零计费,耗时
// 在上传素材库这一步,节点按钮随此标记禁用。
const previzRendering = ref('')

// 40 号票:全屏预演台编辑层绑定的节点('' = 关闭)。编辑层不卸载画布,
// 场景改动仍走 onPrevizSceneChange 同一条落盘链;节点被删时 computed
// 就地关层(与 Agent 历史面板同款兜底)。
const previzEditorNodeId = ref('')
const previzEditorNode = computed(() => {
  const node = previzEditorNodeId.value ? findNode(previzEditorNodeId.value) : undefined
  return node ? { id: node.id, data: node.data as PrevizNodeData } : null
})

/** 预演台场景数据落盘:updateNodeData 浅合并(objects/cameras/
 * active_camera_id 整包替换),自动保存免费获得(27 号票「数据随身」)。 */
function onPrevizSceneChange(
  nodeId: string,
  patch: { objects: PrevizNodeData['objects']; cameras: PrevizNodeData['cameras']; active_camera_id?: string },
): void {
  updateNodeData(nodeId, patch)
  markChanged()
}

/** 渲染帧入库(39 号票 Q6):WebGL 画布 toBlob 出的 PNG 经
 * /api/assets/upload 进素材库(服务端魔数裁决,键落 uploads/ 档,与用户
 * 上传同义),成功后把素材引用写回节点 latest —— 媒体区/灯箱/落画布都
 * 吃这个引用;后端零改动。 */
async function onPrevizRender(nodeId: string, blob: Blob): Promise<void> {
  if (previzRendering.value !== '') {
    return
  }
  previzRendering.value = nodeId
  generateError.value = ''
  try {
    const file = new File([blob], 'previz.png', { type: 'image/png' })
    const a = await client.uploadAsset(file, 'image', uploadIPId.value)
    updateNodeData(nodeId, { latest: { url: a.content_url, asset_id: a.id } })
    markChanged()
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '渲染帧上传失败,请稍后再试'
  } finally {
    previzRendering.value = ''
  }
}

/** 落画布(39 号票 Q7):最新渲染帧落为新图片节点并连线 —— 复用产物落位
 * +连线语义,可多次,每次渲染的帧各自成节点;图片节点持有 uploads/ 档
 * 素材引用,喂生成链(对话框参考条/首帧)全链照旧。 */
function onPrevizDrop(nodeId: string): void {
  const node = findNode(nodeId)
  const data = node?.data as PrevizNodeData | undefined
  if (!node || !data?.latest?.url) {
    return
  }
  nodeSeq += 1
  const newId = `image-${Date.now()}-${nodeSeq}`
  removeSelectedNodes(getSelectedNodes.value)
  addNodes([
    {
      id: newId,
      type: 'image',
      position: { x: node.position.x + 380, y: node.position.y },
      data: { url: data.latest.url, asset_id: data.latest.asset_id, note: '' } satisfies MediaNodeData,
    },
  ])
  const added = findNode(newId)
  if (added) {
    addSelectedNodes([added])
  }
  connectNodes(nodeId, newId)
  // addNodes/连线各自触发变更事件,那边已 markDirty,这里无需重复。
}

// ---- 絵コンテ(53 号票)----

// 53 号票:全屏分镜编辑层绑定的节点('' = 关闭)。与预演台编辑层同族:
// 不卸载画布,cut 改动走 onStoryboardSceneChange 同一条落盘链;节点被删
// 时 computed 就地关层。
const storyboardEditorNodeId = ref('')
const storyboardEditorNode = computed(() => {
  const node = storyboardEditorNodeId.value ? findNode(storyboardEditorNodeId.value) : undefined
  return node ? { id: node.id, data: node.data as StoryboardNodeData } : null
})

// 画面槽本机上传在途(编辑器级全局,任一在途即禁用各槽上传按钮)。
const storyboardUploading = ref(false)

/** cut/板名/全片基调数据落盘:updateNodeData 浅合并(cuts 整包替换,数组
 * 换新由编辑层纯函数保证;brief 同包替换,73 号票),自动保存免费获得
 * (整图 JSON 随节点 data 先例)。 */
function onStoryboardSceneChange(
  nodeId: string,
  patch: { title: string; cuts: StoryboardCut[]; brief?: string },
): void {
  updateNodeData(nodeId, patch)
  markChanged()
}

/** 板名编辑(板卡输入框逐键上抛):与编辑层同一条落盘链。 */
function onStoryboardTitleChange(nodeId: string, title: string): void {
  updateNodeData(nodeId, { title })
  markChanged()
}

/** 画面槽本机上传的共享骨架(絵コンテ/ネーム同构,评审合并):在途守卫 →
 * /api/assets/upload 入素材库(挂画布 IP,键落 uploads/ 档)→ apply 以节点
 * data 现值为准生成补丁回填(编辑层在途改动不丢)→ 失败统一报错;节点已
 * 被删(编辑层开着时删节点的窄窗)静默丢弃,素材行删除后槽落「素材不可用」
 * 占位(既有契约)。关卡卡不走这里:满员预检与回填拒收是另一套守卫语义,
 * 硬套要改行为,维持独立实现。 */
async function uploadFrameAsset(
  inFlight: Ref<boolean>,
  nodeId: string,
  file: File,
  apply: (data: unknown, assetId: number) => Record<string, unknown>,
): Promise<void> {
  if (inFlight.value) {
    return
  }
  inFlight.value = true
  generateError.value = ''
  try {
    const a = await client.uploadAsset(file, 'image', uploadIPId.value)
    const data = findNode(nodeId)?.data
    if (data) {
      updateNodeData(nodeId, apply(data, a.id))
      markChanged()
    }
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '上传失败,请稍后再试'
  } finally {
    inFlight.value = false
  }
}

/** 落图节点的共享骨架(53/54 号票同构,评审合并):槽画面落为右侧新图片
 * 节点(asset 引用 + 内容寻址,prompt 空)并连线(来源边);多次落图沿
 * 出边数纵向级联偏移防叠卡;无画面的槽在入口已禁用,这里再守一道。 */
function dropFrameNode(nodeId: string, assetIdOf: (data: unknown) => number): void {
  const node = findNode(nodeId)
  const assetId = node ? assetIdOf(node.data) : 0
  if (!node || assetId <= 0) {
    return
  }
  nodeSeq += 1
  const newId = `image-${Date.now()}-${nodeSeq}`
  const lane = flowEdges.value.filter((e) => e.source === nodeId).length
  removeSelectedNodes(getSelectedNodes.value)
  addNodes([
    {
      id: newId,
      type: 'image',
      position: { x: node.position.x + 380, y: node.position.y + lane * 120 },
      data: { url: frameContentURL(assetId), asset_id: assetId, note: '' } satisfies MediaNodeData,
    },
  ])
  const added = findNode(newId)
  if (added) {
    addSelectedNodes([added])
  }
  connectNodes(nodeId, newId)
  // addNodes/连线各自触发变更事件,那边已 markDirty,这里无需重复。
}

/** 画面槽本机上传:经 uploadFrameAsset 入库,成功后按素材 id 回填本 cut
 * —— 与预演台渲染帧同语义。 */
function onStoryboardUpload(nodeId: string, cutIndex: number, file: File): Promise<void> {
  return uploadFrameAsset(storyboardUploading, nodeId, file, (raw, assetId) => {
    const data = raw as StoryboardNodeData
    return { cuts: data.cuts.map((c, i) => (i === cutIndex ? { ...c, asset_id: assetId } : c)) }
  })
}

/** 落图节点(53 号票,预演台落画布同构):cut 画面落为图片节点并连线
 * (storyboard → 图片来源边);机制在上方 dropFrameNode。 */
function onStoryboardDrop(nodeId: string, cutIndex: number): void {
  dropFrameNode(nodeId, (raw) => (raw as StoryboardNodeData).cuts[cutIndex]?.asset_id ?? 0)
}

/** 编辑层 upload 事件的落点(双参数事件经命名 handler 中转,避开模板
 * 闭包里的可空收窄):节点已被删(编辑层开着时删节点的窄窗)就静默丢弃。 */
function onStoryboardLayerUpload(cutIndex: number, file: File): void {
  const editor = storyboardEditorNode.value
  if (editor) {
    void onStoryboardUpload(editor.id, cutIndex, file)
  }
}

/** cut→视频直通(67 号票,53 号票遗留收编):落空视频节点 + 絵コンテ→
 * 视频来源边(dropFrameNode 同款骨架:沿出边数级联偏移防叠卡),随后
 * 预填视频草稿并关闭编辑层让位对话框 —— 提示词按 画面描述/景别/运镜/台词
 * 拼装(storyboard.buildCutVideoPrompt)、时长预填 cut 秒数(未定为 0/空 =
 * 留「自动」);参考条按 71 号票修正预填(cutVideo.buildCutVideoPrefill):
 * cut 有画面 = 画面作真首帧、出场角色设定图不注入(首帧与全模态参考互斥,
 * Seedance / MiniMax H3 三家必拒混用);无画面 = 设定图以元素 chip 注入
 * (恒参考图、默认变体)。人工确认后才发送(花钱操作人工确认,总案 Q5):
 * 这里只落节点与预填,不发任务。 */
function onStoryboardGenerateVideo(nodeId: string, cutIndex: number): void {
  const node = findNode(nodeId)
  const board = node?.data as StoryboardNodeData | undefined
  const cut = board?.cuts[cutIndex]
  if (!node || !cut) {
    return
  }
  nodeSeq += 1
  const newId = `video-${Date.now()}-${nodeSeq}`
  const lane = flowEdges.value.filter((e) => e.source === nodeId).length
  removeSelectedNodes(getSelectedNodes.value)
  addNodes([
    {
      id: newId,
      type: 'video',
      position: { x: node.position.x + 380, y: node.position.y + lane * 120 },
      data: { url: '', note: '' } satisfies MediaNodeData,
    },
  ])
  const added = findNode(newId)
  if (added) {
    addSelectedNodes([added])
  }
  connectNodes(nodeId, newId)
  // 预填 = 写视频草稿(composer 是「选中驱动 + 草稿 refs」模型,新节点无
  // 产物、选中 chip 不产生):参考条整条替换,本动作的预填语义就是「这个
  // cut 的首帧/出场角色」,不带其他会话残留;选中切换的 watch 会把拆下标记
  // 与模式(锁视频)一并复位,这里只写草稿。
  // 69 号票:IP 已定画面风格时风格段拼在提示词最前(空 = 不拼)。
  // 73 号票:分镜板的 brief 作全片基调段拼在风格段之后(签名新序
  // cut, brief, style;brief 非空恒拼,不受 composer「带 IP 风格」开关管)。
  // 84 号票 B3:角色配色段(绑定变体配色,无画面路径才拼)经 prefill
  // 带回,插风格段之后 —— 有画面路径 prefill.paletteLine 恒空(71 互斥)。
  const prefill = buildCutVideoPrefill(cut, ipCharacters.value, VIDEO_REFS_TOTAL_CAP)
  videoPrompt.value = buildCutVideoPrompt(cut, board?.brief ?? '', ipStyle.value, prefill.paletteLine)
  videoDuration.value = cut.seconds ? String(cut.seconds) : ''
  // 71 号票 A2(修 70 号票 C 节):首帧与参考互斥判定在纯函数层;角色无图
  // 静默跳过,超上限按序截断,有画面而标了出场角色时说明未注入原因。
  uploadedVideoRefs.value = cutPrefillVideoRefs(prefill)
  const notice = cutPrefillNotice(prefill)
  if (notice !== '') {
    showNotice(notice)
  }
  // 收编辑层:生成对话框贴新视频节点正下方,全屏编辑层开着会挡住它。
  storyboardEditorNodeId.value = ''
}

// ---- 分镜画面直通生成 ----

// 结果图片节点 → 来源 cut 的回填预约(仅本次会话内存态):任务成功在
// syncTaskToCanvas 里兑现,节点被删即作废。
const cutFramePending = new Map<string, { storyboardId: string; cutIndex: number }>()

/** cut→画面直通(用户反馈补 53 号票缺口):画面槽「生成」= 落空图片节点
 * + 分镜→图片来源边(EDGE_MATRIX 既有),选中驱动对话框进图片模式,提示
 * 词预填 buildCutFramePrompt(画面描述/景别);人工确认后才发送(花钱操作
 * 总案 Q5),任务成功后产物素材自动回填本 cut。收编辑层让位对话框,与
 * cut→视频直通同手势。70 号票 C:出场角色设定图按 character_ids 序进
 * 参考条(不进 prompt),无图角色静默跳过,超 9 截断 + toast。 */
function onStoryboardGenerateFrame(nodeId: string, cutIndex: number): void {
  const node = findNode(nodeId)
  const board = node?.data as StoryboardNodeData | undefined
  const cut = board?.cuts[cutIndex]
  if (!node || !cut) {
    return
  }
  nodeSeq += 1
  const newId = `image-${Date.now()}-${nodeSeq}`
  const lane = flowEdges.value.filter((e) => e.source === nodeId).length
  removeSelectedNodes(getSelectedNodes.value)
  addNodes([
    {
      id: newId,
      type: 'image',
      position: { x: node.position.x + 380, y: node.position.y + lane * 120 },
      data: { url: '', note: '' } satisfies MediaNodeData,
    },
  ])
  const added = findNode(newId)
  if (added) {
    addSelectedNodes([added])
  }
  connectNodes(nodeId, newId)
  cutFramePending.set(newId, { storyboardId: nodeId, cutIndex })
  // 69 号票:IP 已定画面风格时风格段拼在提示词最前(空 = 不拼)。
  // 73 号票:brief 全片基调段 + 画质约束尾段同吃(生图直通与视频直通
  // 口径一致,签名新序 cut, brief, style)。84 号票 B2:出场角色按绑定
  // 变体配色拼「角色配色」段(与参考图挑选同源解析、互不依赖 —— 无图
  // 角色的配色照拼,无配色角色跳过不占行)。
  const paletteLine = buildPaletteLine(
    buildPaletteEntries(ipCharacters.value, cut.character_ids ?? [], cut.character_variants),
  )
  composerPrompt.value = buildCutFramePrompt(cut, board?.brief ?? '', ipStyle.value, paletteLine)
  // 出场角色注入(70 号票 C;83 号票取图规则更新):整条替换参考条 ——
  // 预填序 = character_ids 序(素材内容寻址引用),变体解析 = cut 绑定
  // 优先 → 默认变体回落;预填可手动移除。
  const { picks, dropped } = pickCutCharacterRefs(
    ipCharacters.value,
    cut.character_ids ?? [],
    MAX_COMPOSER_REFS,
    cut.character_variants,
  )
  uploadedRefs.value = picks.map((p) => ({
    url: characterImageContentURL(p.assetId),
    asset_id: p.assetId,
  }))
  if (dropped > 0) {
    showNotice(`${dropped} 个角色设定图未带上(参考上限 9)`)
  }
  storyboardEditorNodeId.value = ''
}

// ---- 角色设定图生成(70 号票入口一)----

// 设定图预填上下文,绑到本次落的结果图片节点(composer 是「选中驱动」
// 模型:选到别的节点预填即失效,不靠 watch 清理);类型草稿与提示词同族。
interface SheetPreset {
  nodeId: string
  characterId: number
  variantId: number
  facts: SheetCharacterFacts
}
const sheetPreset = ref<SheetPreset | null>(null)
const composerSheetType = ref<string>(SHEET_TYPES[0])

/** 生效中的设定图预填:仅当预填的节点仍被选中(composer 正贴着它)。 */
const activeSheetPreset = computed(() =>
  sheetPreset.value && composerNode.value?.id === sheetPreset.value.nodeId ? sheetPreset.value : null,
)

// 结果图片节点 → 锚定预约(仅本会话内存态,照 cutFramePending 先例):
// 发送时冻结 (角色, 变体, label),任务成功在 syncTaskToCanvas 兑现;
// 刷新丢映射不自动锚,产物素材在库、可从抽屉手动锚(票面 B6 定案)。
const sheetPending = new Map<string, { characterId: number; variantId: number; label: string }>()

/** 入口一「生成设定图」(角色引用卡动作):落空图片节点 + 角色→图片
 * 来源边(67 号票直通生成范式,节点与边先入图落盘)+ composer 预填 ——
 * 类型默认三视图、变体 = 卡片当前选中变体、提示词 = TS 模板拼装(四件套
 * + 变体名/服装 + 风格段)、参考条按 B3 预填(变体已存设定图默认带最近
 * 一张,可手动移除)。人工确认后才发送(花钱操作总案 Q5)。 */
/** 直通生成的落节点骨架(源右侧 380px、按出边数纵向级联的既有形态):
 * 落一个空产物节点 + 来源边 + 选中(选中切换的 watch 负责对话框模式锁定
 * 与拆下标记复位)。返回新节点 id;源节点不存在返回 null。生成设定图与
 * 生成登场视频两条直通先用,其余历史落点后续票据再收。 */
function spawnProductNode(sourceId: string, type: Extract<CanvasNodeType, 'image' | 'video'>): string | null {
  const node = findNode(sourceId)
  if (!node) {
    return null
  }
  nodeSeq += 1
  const newId = `${type}-${Date.now()}-${nodeSeq}`
  const lane = flowEdges.value.filter((e) => e.source === sourceId).length
  removeSelectedNodes(getSelectedNodes.value)
  addNodes([
    {
      id: newId,
      type,
      position: { x: node.position.x + 380, y: node.position.y + lane * 120 },
      data: { url: '', note: '' } satisfies MediaNodeData,
    },
  ])
  const added = findNode(newId)
  if (added) {
    addSelectedNodes([added])
  }
  connectNodes(sourceId, newId)
  // 落点自动入组(72 号票 C4):直通生成落点中心在组框内即成成员 ——
  // 把一组生成链圈进分组后,迭代产物自动留组的关键体验。
  adoptLandedNode(newId)
  return newId
}

function onCharacterGenerateSheet(
  nodeId: string,
  p: { character: CharacterRecord; variant: CharacterVariantRecord },
): void {
  const newId = spawnProductNode(nodeId, 'image')
  if (newId === null) {
    return
  }
  const facts: SheetCharacterFacts = {
    name: p.character.name,
    alias: p.character.alias || undefined,
    description: p.character.description || undefined,
    detail: p.character.detail || undefined,
    variantName: p.variant.name,
    variantNote: p.variant.note || undefined,
    palette: p.variant.palette || undefined,
  }
  sheetPreset.value = { nodeId: newId, characterId: p.character.id, variantId: p.variant.id, facts }
  composerSheetType.value = SHEET_TYPES[0]
  // 69 号票:IP 已定画面风格时风格段拼在提示词最前(空 = 不拼)。
  composerPrompt.value = buildSheetPrompt(SHEET_TYPES[0], facts, ipStyle.value)
  // B3 参考图默认:变体已存设定图时默认带最近一张进参考条(素材内容寻址
  // 引用);整条替换 —— 本动作的预填语义就是「以该变体现状为参考」,不带
  // 会话残留。可手动移除(拆 chip 即文生图重 roll)。
  const latest = latestVariantImage(p.variant)
  uploadedRefs.value = latest
    ? [{ url: characterImageContentURL(latest.asset_id), asset_id: latest.asset_id }]
    : []
}

/** 设定图类型切换:重拼提示词(模板换段,四件套/变体/风格段不变);
 * 用户已在框内手改的文字被预填语义覆盖 —— 类型选择本身就是改预填。 */
function onSheetTypeChange(type: string): void {
  composerSheetType.value = type
  const preset = activeSheetPreset.value
  if (preset) {
    composerPrompt.value = buildSheetPrompt(type, preset.facts, ipStyle.value)
  }
}

// ---- 角色登场视频直通(71 号票 D1)----

/** 角色引用卡「生成登场视频」:经 spawnProductNode 落空**视频**节点 + 角色
 * →视频来源边 + 选中(选中切换的 watch 自动把模式锁成视频、复位拆下标记);
 * 视频草稿预填走纯函数 buildEntrancePrefill —— 参考条整条替换为该角色元素
 * chip(变体 = 卡片当前选中变体,取图与 cut 注入共用 pickVariantAssetId),
 * 取不到图不带 chip 并提示先生成设定图;提示词 = 单角色登场玩法预设填名,
 * IP 风格段拼最前。时长/比例/分辨率不动;人工确认后才发送(花钱操作总案
 * Q5)。 */
function onCharacterGenerateEntrance(
  nodeId: string,
  p: { character: CharacterRecord; variant?: CharacterVariantRecord },
): void {
  const newId = spawnProductNode(nodeId, 'video')
  if (newId === null) {
    return
  }
  const prefill = buildEntrancePrefill(p.character, p.variant, ipStyle.value)
  videoPrompt.value = prefill.prompt
  uploadedVideoRefs.value = prefill.refs
  if (prefill.notice !== '') {
    showNotice(prefill.notice)
  }
}

// ---- ネーム(54 号票)----

// 54 号票:全屏ネーム编辑层绑定的节点('' = 关闭)。与絵コンテ编辑层
// 同族:不卸载画布,页/格改动走 onNameSceneChange 同一条落盘链;节点被
// 删时 computed 就地关层。
const nameEditorNodeId = ref('')
const nameEditorNode = computed(() => {
  const node = nameEditorNodeId.value ? findNode(nameEditorNodeId.value) : undefined
  return node ? { id: node.id, data: node.data as NameNodeData } : null
})

// 画面槽本机上传在途(编辑器级全局,任一在途即禁用各槽上传按钮)。
const nameUploading = ref(false)

/** 页/格/板名数据落盘:updateNodeData 浅合并(pages 整包替换,数组换新由
 * 编辑层纯函数保证),自动保存免费获得(整图 JSON 随节点 data 先例)。 */
function onNameSceneChange(
  nodeId: string,
  patch: { title: string; pages: NamePage[] },
): void {
  updateNodeData(nodeId, patch)
  markChanged()
}

/** 板名编辑(板卡输入框逐键上抛):与编辑层同一条落盘链。 */
function onNameTitleChange(nodeId: string, title: string): void {
  updateNodeData(nodeId, { title })
  markChanged()
}

/** 画面槽本机上传:经 uploadFrameAsset 入库,成功后按素材 id 回填本格
 * —— 与絵コンテ上传同语义。 */
function onNameUpload(
  nodeId: string,
  pageIndex: number,
  panelIndex: number,
  file: File,
): Promise<void> {
  return uploadFrameAsset(nameUploading, nodeId, file, (raw, assetId) => {
    const data = raw as NameNodeData
    return {
      pages: data.pages.map((p, i) =>
        i === pageIndex
          ? {
              ...p,
              panels: p.panels.map((n, j) => (j === panelIndex ? { ...n, asset_id: assetId } : n)),
            }
          : p,
      ),
    }
  })
}

/** 落图节点(54 号票,絵コンテ落图同构):格画面落为图片节点并连线
 * (name → 图片来源边,storyboard 同族);机制在上方 dropFrameNode。 */
function onNameDrop(nodeId: string, pageIndex: number, panelIndex: number): void {
  dropFrameNode(
    nodeId,
    (raw) => (raw as NameNodeData).pages[pageIndex]?.panels[panelIndex]?.asset_id ?? 0,
  )
}

/** 编辑层 upload/drop 事件的落点(多参数事件经命名 handler 中转,避开
 * 模板闭包里的可空收窄):节点已被删(编辑层开着时删节点的窄窗)就静默
 * 丢弃。 */
function onNameLayerUpload(pageIndex: number, panelIndex: number, file: File): void {
  const editor = nameEditorNode.value
  if (editor) {
    void onNameUpload(editor.id, pageIndex, panelIndex, file)
  }
}

function onNameLayerDrop(pageIndex: number, panelIndex: number): void {
  const editor = nameEditorNode.value
  if (editor) {
    onNameDrop(editor.id, pageIndex, panelIndex)
  }
}

// ---- 剧本(64 号票)----

// 全屏剧本编辑层绑定的节点('' = 关闭)。与絵コンテ/ネーム编辑层同族:
// 不卸载画布,标题/正文整包走 onScriptSceneChange 同一条落盘链;节点被删
// 时 computed 就地关层。
const scriptEditorNodeId = ref('')
const scriptEditorNode = computed(() => {
  const node = scriptEditorNodeId.value ? findNode(scriptEditorNodeId.value) : undefined
  return node ? { id: node.id, data: node.data as ScriptNodeData } : null
})

/** 剧本标题/正文数据落盘:updateNodeData 浅合并(编辑层整包上抛),自动
 * 保存免费获得(整图 JSON 随节点 data 先例;30 万字大文本 autosave 全量
 * 提交是 64 号票已接受的代价,不做优化)。 */
function onScriptSceneChange(nodeId: string, patch: { title: string; text: string }): void {
  updateNodeData(nodeId, patch)
  markChanged()
}

// ---- 关卡卡(55 号票)----

// 55 号票:关卡卡**卡内直接编辑不开编辑层**(53 号票定案),字段补丁由
// 卡面逐键/逐动作上抛,这里走同一条 updateNodeData + markChanged 落盘链
// (整图 JSON 随节点 data,自动保存免费获得)。
function onLevelChange(nodeId: string, patch: Partial<LevelNodeData>): void {
  updateNodeData(nodeId, patch)
  markChanged()
}

// 画面槽本机上传在途(编辑器级全局,任一在途即禁用各卡上传入口)。
const levelUploading = ref(false)

// 画面槽素材挑选面板绑定的节点 id('' = 关闭):与素材库、生成记录、
// 对话框挑选、Agent 选择等右缘面板互斥(32 号票纪律)。
const levelPickerNodeId = ref('')
const levelPickerNode = computed(() =>
  levelPickerNodeId.value ? findNode(levelPickerNodeId.value) ?? null : null,
)

const levelPickerSelectedIds = computed<number[]>(
  () => (levelPickerNode.value?.data as LevelNodeData | undefined)?.asset_ids ?? [],
)

function openLevelPicker(nodeId: string): void {
  if (levelPickerNodeId.value === nodeId) {
    levelPickerNodeId.value = ''
    return
  }
  levelPickerNodeId.value = nodeId
  assetPanelOpen.value = false
  recordsPanelOpen.value = false
  assistantPanelOpen.value = false
  composerPickerOpen.value = false
  historyNodeId.value = ''
  pickerNodeId.value = ''
  panoramaPickerNodeId.value = ''
}

/** 画面槽挑选点选:已在槽中 = 摘下;不在 = 追加,满员整条拒收并提示
 * (9 上限守卫,与参考图口径一致)。 */
function onLevelPickToggle(nodeId: string, a: AssetRecord): void {
  if (a.kind !== 'image') {
    return
  }
  const data = findNode(nodeId)?.data as LevelNodeData | undefined
  if (!data) {
    return
  }
  const next = toggleLevelAsset(data.asset_ids, a.id)
  if (next === data.asset_ids && !data.asset_ids.includes(a.id)) {
    generateError.value = '画面槽已满(最多 9 张),请先移除一张'
    return
  }
  updateNodeData(nodeId, { asset_ids: next })
  markChanged()
}

/** 画面槽本机上传:上传前按当前槽位预检(满员直接报错不传字节,免得
 * 上传成素材却在槽上拒收 —— 42 号票前置纪律);入库挂画布 IP(键落
 * uploads/ 档),成功后按素材 id 回填画面槽,回填以节点 data 现值为准
 * (上传在途的卡内改动不丢),素材行删除后槽落「素材不可用」占位。 */
async function onLevelUpload(nodeId: string, file: File): Promise<void> {
  if (levelUploading.value) {
    return
  }
  const data = findNode(nodeId)?.data as LevelNodeData | undefined
  if (!data || !canAddLevelAsset(data.asset_ids)) {
    generateError.value = '画面槽已满(最多 9 张),请先移除一张'
    return
  }
  levelUploading.value = true
  generateError.value = ''
  try {
    const a = await client.uploadAsset(file, 'image', uploadIPId.value)
    const fresh = findNode(nodeId)?.data as LevelNodeData | undefined
    if (fresh) {
      const next = toggleLevelAsset(fresh.asset_ids, a.id)
      if (next !== fresh.asset_ids) {
        updateNodeData(nodeId, { asset_ids: next })
        markChanged()
      } else {
        generateError.value = '画面槽已满(最多 9 张),请先移除一张'
      }
    }
  } catch (e) {
    generateError.value = e instanceof ApiError ? e.message : '上传失败,请稍后再试'
  } finally {
    levelUploading.value = false
  }
}

// ---- 两击连线(30 号票)----

// 连线唯一入口 = 节点旁常驻 + 按钮:点击进入连接态,预连线跟随鼠标,点
// 目标节点完成(方向按 + 在左/右自动定),Esc/点空白/点非法节点取消。
// 合法矩阵见 connection.ts;历史已存边不清洗不校验,程序化连线(反推落
// 节点、对话框发送、分析动作)不经此路径照常直连。
const connection = useConnection({
  nodes: () => flowNodes.value,
  onCommit: ({ source, target }) => {
    // 同向边已存在时不重复建(id 形制与程序化连线一致,重复会串 id);
    // 意图已表达,连接态照常退出。
    const exists = flowEdges.value.some((e) => e.source === source && e.target === target)
    if (!exists) {
      connectNodes(source, target)
    }
  },
  // 非法目标点击的可见反馈(38 号票评审:替换静默取消);合法清单运行时
  // 从 EDGE_MATRIX 派生(connection.legalEdgeLabels),矩阵加边文案自动跟上。
  onReject: ({ sourceType, targetType }) => {
    const label = (t?: string) => NODE_TYPE_LABEL[normalizeNodeType(t)] ?? t ?? '未知节点'
    showNotice(
      `「${label(sourceType)}」→「${label(targetType)}」不可连线(合法:${legalEdgeLabels()})`,
    )
  },
})
const connecting = computed(() => connection.active.value)

/** 预连线起点:+ 所在节点在「连下游」时锚右缘中点、「接上游」时锚左缘
 * 中点(画布区屏幕坐标,随视口缩放平移跟随 —— 与对话框悬浮同一换算)。 */
const previewAnchor = computed(() => {
  const p = connection.pending.value
  if (!p) {
    return null
  }
  const node = findNode(p.nodeId)
  if (!node) {
    return null
  }
  const vp = viewport.value
  const w = node.dimensions?.width ?? 200
  const h = node.dimensions?.height ?? 160
  return {
    x: vp.x + (node.position.x + (p.side === 'right' ? w : 0)) * vp.zoom,
    y: vp.y + (node.position.y + h / 2) * vp.zoom,
  }
})

// 连接态下点击节点只表达连线意图:暂关选区(elements-selectable),点击
// 经 onNodeClick 进状态机;点空白经 onPaneClick 取消(vue-flow 自带的
// 清空选区与其不冲突)。框选/拖动节点手势保持原样,不与连接态抢语义。
// 非连接态的修饰键点组在这里摘除(票 E1,见上方选区过滤三机制)。
onNodeClick(({ event, node }) => {
  if (connection.pending.value) {
    connection.clickNode(node.id)
    return
  }
  if (isGroupNode(node) && (event.shiftKey || event.metaKey || event.ctrlKey)) {
    stripGroupsBySource([node], 'modifierClick')
  }
})
onPaneClick(() => {
  connection.cancel()
})

// ---- 右键上下文菜单(76 号票)----
// 右键画布空白处弹出取代底部工具栏的四段菜单;右键位置即新节点落点
// (条目执行时 client 锚点换算 flow 坐标后落位,级联在 flow 空间从该
// 锚点起算)。节点/连线
// 右键仅抑制浏览器默认菜单、不弹任何东西(节点右键动作留待另票);
// typing target(节点内输入框/文本域)内右键保留原生菜单(复制粘贴)。
// 画框模式激活期间 pane 被 overlay 劫持,右键不弹菜单(画框优先)。
// 96 号票:工具岛「+」是同一份菜单的第二个入口,与画布右键走同一个
// openContextMenu —— 守卫、贴边翻转、Esc 档、点外关闭逐项相同,只是不带落点。

/** 菜单打开态(非空 = 开着)。x / y 是菜单左上角的期望位置(client 坐标,
 * 贴边时由菜单组件钳制);anchored = 这个位置同时是新节点落点 —— 画布右键
 * 为真(右键位置即落点),工具岛「+」为假(没有右键坐标,走无锚点落位)。 */
const contextMenu = ref<{ x: number; y: number; anchored: boolean } | null>(null)

function closeContextMenu(): void {
  contextMenu.value = null
}

/** 开菜单的唯一入口(画布右键与工具岛「+」共用):画框模式进行中不弹(画框
 * 优先)—— 两个入口同受这一条守卫,不另设特例。 */
function openContextMenu(x: number, y: number, anchored: boolean): void {
  if (groupDrawActive.value) {
    return
  }
  contextMenu.value = { x, y, anchored }
}

onPaneContextMenu((event) => {
  event.preventDefault()
  openContextMenu(event.clientX, event.clientY, true)
})

/** 工具岛「+」:菜单开在岛的右侧、与「+」纵向对齐(锚点 = 按钮的 client
 * 矩形);只给屏幕位置、不给落点 —— 自工具岛添加的节点落当前视口中心。 */
function onToolRailPlus(anchor: ToolRailAnchor): void {
  openContextMenu(anchor.right + TOOL_RAIL_MENU_GAP, anchor.top, false)
}

// ---- 视图胶囊条(96 号票)----
// 回全景 / 缩放 / 小地图开关 / 帮助的入口在左下角的胶囊条上;几何与滑杆换算在
// viewDock.ts,组件(components/editor/ViewDock.vue)只持渲染与事件,这里只接动作。

/** 回全景:快捷键 F 与胶囊条共用这一套参数。被撤除的旧缩放控件走的是
 * vue-flow 默认参数(padding 0.1、无动画),与 F 不是一套 —— 两套并存到此
 * 收成一套,不再各写一份。 */
function fitToView(): void {
  void fitView({ padding: 0.2, maxZoom: 1.2, duration: 250 })
}

/** 缩小 / 放大:vue-flow 的固定步进(÷1.2 / ×1.2,以视口中心为锚),与被撤除
 * 的旧控件同手感。 */
function onZoomOut(): void {
  void zoomOut()
}

function onZoomIn(): void {
  void zoomIn()
}

/** 拖动滑杆:载荷是组件换算并钳制过的画布倍率(sliderToZoom 在 ViewDock 里
 * 已经做过一次,这里再除 100 就被钳回下限了);不带 duration —— 带了过渡,
 * 滑块会滞后于指针、拖快时回跳。 */
function onDockZoom(zoom: number): void {
  void zoomTo(zoom)
}

// 小地图默认收起;开关跟人不跟画布(存 localStorage,坏值回落收起,存取在
// viewDock.ts),开着时浮在胶囊条正上方(定位见模板里的定位壳)。
const minimapOpen = ref(loadMinimapOpen())

function toggleMinimap(): void {
  minimapOpen.value = !minimapOpen.value
  saveMinimapOpen(minimapOpen.value)
}

// ---- 列表视图(97 号票)----
// 同一张画布的另一种看法:顶栏「画布 / 列表」分段切入的整页只读覆盖层
// (CanvasListView),盖住画布区、顶栏保留。状态住这里、不落 localStorage
// —— 组件重建即回「画布」。来回切换不碰 <VueFlow>(不卸载、不改尺寸与
// 显示、不调 fitView):视口靠 vue-flow 自己的状态原样留着;把画布藏成
// display: none 会让视口 helper 退化成空操作,回画布后 fitView / 定位都
// 不生效。列表视图下画布 chrome 一概不可见,分两种挂法 —— 藏而不关,面板的
// 开关态原样保留,回画布即恢复:
// · 没有在途状态的(小地图 / 工具岛 / 胶囊条 / 桌宠 / 生成对话框 / 素材 /
//   生成记录 / Agent 历史面板)不渲染:v-if 的条件里叠上 !listView;
// · 有在途状态的(助手面板 / 素材挑选链)保留挂载、只隐藏:助手面板叠
//   v-show,挑选链包在一层 v-show 里 —— 前者的输入草稿、在途流、待确认卡,
//   后者多选的勾选集都住在组件里,卸载即散。
const listView = ref(false)

/** 切视图的唯一入口(顶栏分段、点卡片、空态「回画布」、Esc 都走这里)。 */
function setListView(next: boolean): void {
  listView.value = next
  if (!next) {
    return
  }
  // 进列表时取消画布区里的瞬态:右键菜单 / 连线态 / 画框态 / 生成对话框的
  // 参数面板是临时模式,悬在被盖住的画布上会让 Esc 次序变复杂。面板的开关
  // 态不动(藏而不关,见段注释);帮助浮层也不动 —— 它是纯信息,叠在列表
  // 上无妨,Esc 先收它再回画布。
  closeContextMenu()
  connection.cancel()
  cancelGroupDraw()
  composerPanelOpen.value = false
}

/** 列表视图的节点入参(图内数组序)。视图里唯一的节点数组是 vue-flow 的
 * flowNodes(类型层 type 是 string;normalizeNodes 带类型的结果只喂给
 * setNodes、不留存),这里经 normalizeNodeType 归一成 CanvasNodeType ——
 * 与小地图配色 / isGroupNode 同款读法,不做断言。只投影 id / type / data
 * 三个语义字段,派生判定在 canvasList.ts。 */
const listNodes = computed<CanvasListNode[]>(() =>
  flowNodes.value.map((n) => ({ id: n.id, type: normalizeNodeType(n.type), data: n.data })),
)

/** 节点 id → 绑定任务的状态(列表角标的数据源):读任务同步的 byNode 表,
 * 与节点卡 `:task="taskSync.byNode.get(id)"` 同一张。写成脚本里的具名函数
 * 是为了引用稳定 —— 模板内联箭头每次重渲染都换新,会让列表的派生白算。 */
function listTaskStatusOf(nodeId: string): CanvasTaskStatus | undefined {
  return taskSync.byNode.get(nodeId)?.status
}

/** 点列表卡片:回画布并定位该节点(生成记录「定位」同一个 locateNode)。 */
function selectFromList(nodeId: string): void {
  setListView(false)
  locateNode(nodeId)
}

onNodeContextMenu(({ event }) => {
  if (isTypingTargetEl(event.target as HTMLElement | null)) {
    return
  }
  event.preventDefault()
})

onEdgeContextMenu(({ event }) => {
  event.preventDefault()
})

// 画布平移/缩放即关(move 事件族的起点;F 回全景等程序化视口变更同样触发)。
onMoveStart(() => {
  closeContextMenu()
})

/** 上传链防脱附(76 号票评审,机制选型:持久层方案):隐藏 file input
 * 住本视图常驻模板(菜单一关组件即卸载,挂组件里会让 change 发在脱附
 * 元素上,Wails WebView 有风险),change 处理沿用 onUploadChange 原链
 * 零变化;菜单条目经 select 命令走到这里再触发,emit 链同步、仍在同一次
 * 用户手势内,原生文件对话框照常弹出。 */
const uploadInputEl = ref<HTMLInputElement | null>(null)

function triggerUpload(): void {
  uploadInputEl.value?.click()
}

/** 菜单条目分发:落节点按入口带不带落点(画布右键:右键位置即落点;工具岛
 * 「+」:无锚点,落视口中心);分组进画框模式;素材库/生成记录/帮助保持既有
 * toggle 语义;上传触发持久层 file input。 */
function onContextMenuSelect(item: ContextMenuItem): void {
  const c = item.command
  if (c.kind === 'add-node') {
    // 菜单组件 select 先于 close 上抛,此刻菜单必还开着(onPick 内两连 emit
    // 同步执行,close 的置空在本函数返回后才发生)。
    const menu = contextMenu.value
    addNode(c.nodeType, c.dataPatch, menu?.anchored ? { x: menu.x, y: menu.y } : undefined)
    return
  }
  if (c.kind === 'group-draw') {
    toggleGroupDraw()
    return
  }
  if (c.kind === 'toggle-asset') {
    toggleAssetPanel()
    return
  }
  if (c.kind === 'toggle-records') {
    toggleRecordsPanel()
    return
  }
  if (c.kind === 'upload') {
    triggerUpload()
    return
  }
  helpOpen.value = !helpOpen.value
}

/** 预连线跟随:画布区屏幕坐标(与预连线 overlay 同一坐标系)。 */
function onCanvasMouseMove(e: MouseEvent): void {
  if (!connection.pending.value) {
    return
  }
  const rect = wrapEl.value?.getBoundingClientRect()
  if (!rect) {
    return
  }
  connection.moveTo({ x: e.clientX - rect.left, y: e.clientY - rect.top })
}

/** 窗口级快捷键(38 号票评审扩展):Esc 逐层退出(灯箱开着时让位给它
 * 自己的 Esc,33 号票;列表视图下回画布,97 号票);F 适配视图;Cmd/Ctrl+Z
 * 撤销、Shift+Z 或 Y 重做;「?」开帮助浮层(68 号票)。输入控件内(输入框/
 * 文本域/下拉/可编辑区)让位给浏览器原生行为 —— 文本编辑的撤销归输入框自己。
 * 列表视图下作用于画布的键(⌘Z / ⌘Y / ⌘G / F)各自让位,只有「?」照常。 */
function isTypingTarget(e: KeyboardEvent): boolean {
  return isTypingTargetEl(e.target as HTMLElement | null)
}

function onGlobalKeydown(e: KeyboardEvent): void {
  if (e.key === 'Escape') {
    if (lightbox.value) {
      return // 灯箱自己处理 Esc(33 号票),这里不叠加动作。
    }
    if (panoramaViewerAssetId.value !== null) {
      return // 全景查看层自己处理 Esc(81 号票),这里不叠加动作。
    }
    // 76 号票:右键菜单是最新开的临时浮层,后开先关 —— 它开着时全视口
    // 垫挡住一切画布交互,天然处于浮层栈顶。
    if (contextMenu.value) {
      closeContextMenu()
      return
    }
    if (helpOpen.value) {
      helpOpen.value = false // 帮助浮层是栈顶浮层,先收(68 号票)。
      return
    }
    // 97 号票:列表视图的 Esc 回画布。排在右键菜单、帮助之后(它们若叠在
    // 列表上开着,先收),面板各支之前 —— 面板被藏起时开关态可能仍为真
    // (藏而不关),不能让第一下 Esc 去关一个看不见的面板。次序:先取消顶栏
    // 改名态(列表视图下改名照常可用),再回画布;一次按键只做一件事。
    if (listView.value) {
      if (topbarRef.value?.cancelRenaming()) {
        return
      }
      setListView(false)
      return
    }
    if (assetPanelOpen.value) {
      assetPanelOpen.value = false
      return
    }
    if (recordsPanelOpen.value) {
      recordsPanelOpen.value = false
      return
    }
    if (assistantPanelOpen.value) {
      assistantPanelOpen.value = false
      return
    }
    // 90 号票:参数面板是对话框内的浮层,Esc 栈顶先收(垫挡层点击同款);
    // 它是 composer 的伴生浮层,与素材挑选面板同段位、先于其收。
    if (composerPanelOpen.value) {
      composerPanelOpen.value = false
      return
    }
    if (composerPickerOpen.value) {
      composerPickerOpen.value = false
      return
    }
    if (pickerNodeId.value) {
      pickerNodeId.value = ''
      return
    }
    if (levelPickerNodeId.value) {
      levelPickerNodeId.value = ''
      return
    }
    // 81 号票:全景参考挑选面板与既有 picker 同族,Esc 栈顶先收。
    if (panoramaPickerNodeId.value) {
      panoramaPickerNodeId.value = ''
      return
    }
    if (historyNodeId.value) {
      historyNodeId.value = ''
      return
    }
    if (topbarRef.value?.cancelRenaming()) {
      return
    }
    // 72 号票:画框模式与连接态同族 —— Esc 取消,不落组。
    if (groupDrawActive.value) {
      cancelGroupDraw()
      return
    }
    if (connection.pending.value) {
      connection.cancel()
      return
    }
    const selected = getSelectedNodes.value
    if (selected.length > 0) {
      removeSelectedNodes(selected)
    }
    return
  }
  const mod = e.metaKey || e.ctrlKey
  // 97 号票:列表视图是只读覆盖层,画布被盖住 —— ⌘Z / ⌘Y / ⌘G 与下面的 F
  // 各自带 listView 守卫:撤销、重做、成组会改被盖住的图,F 会动视口(来回
  // 切换视口不变)。守卫放在 preventDefault 之后:键照旧被应用吃掉(⌘G 不
  // 还给浏览器的「查找下一个」),只是动作不落到画布上。
  if (mod && (e.key === 'z' || e.key === 'Z')) {
    if (isTypingTarget(e)) {
      return
    }
    e.preventDefault()
    if (listView.value) {
      return
    }
    if (e.shiftKey) {
      redoGraph()
    } else {
      undoGraph()
    }
    return
  }
  if (mod && (e.key === 'y' || e.key === 'Y')) {
    if (isTypingTarget(e)) {
      return
    }
    e.preventDefault()
    if (listView.value) {
      return
    }
    redoGraph()
    return
  }
  // 72 号票:⌘G 框选成组、⌘Shift+G 解组选中的组。mac 上 Shift 会把 key
  // 变大写,'g'/'G' 都要判;浏览器 ⌘G = 查找下一个,必须 preventDefault。
  if (mod && (e.key === 'g' || e.key === 'G')) {
    if (isTypingTarget(e)) {
      return
    }
    e.preventDefault()
    if (listView.value) {
      return
    }
    if (e.shiftKey) {
      const group = getSelectedNodes.value.find((n) => isGroupNode(n))
      if (group) {
        ungroupNode(group.id)
      }
    } else {
      groupSelectedNodes()
    }
    return
  }
  if (isHelpToggleKey(e)) {
    if (isTypingTarget(e)) {
      return
    }
    // 「?」= 开关式 toggle(68 号票评审):开着即收(与 Esc 等价);
    // 开路径加守卫 —— 灯箱(z100)与四个全屏编辑层(z90)在场时不叠开,
    // 帮助 z95 在灯箱之下、编辑层之上,压层且 Esc 让位会一次双收(这些层
    // 开着时遮罩挡指针,帮助本就开不到它们前面;关路径无需守卫)。
    if (
      !helpOpen.value &&
      (lightbox.value ||
        panoramaViewerAssetId.value !== null ||
        previzEditorNode.value ||
        storyboardEditorNode.value ||
        nameEditorNode.value ||
        scriptEditorNode.value)
    ) {
      return
    }
    helpOpen.value = !helpOpen.value
    return
  }
  if (isTypingTarget(e) || mod || e.altKey) {
    return
  }
  if (e.key === 'f' || e.key === 'F') {
    if (!listView.value) {
      fitToView()
    }
  }
}

// 持久化文档:只保留语义字段,vue-flow 的内部装饰不落库。
function snapshot() {
  const doc = toObject()
  return {
    nodes: doc.nodes.map((n) => ({
      id: n.id,
      type: n.type,
      position: { x: n.position.x, y: n.position.y },
      data: n.data as CanvasNodeData,
    })),
    edges: doc.edges.map((e) => ({
      id: e.id,
      source: e.source,
      target: e.target,
      sourceHandle: e.sourceHandle ?? null,
      targetHandle: e.targetHandle ?? null,
    })),
  }
}

// 尺寸/选中态变更不改变持久化文档,不触发保存。删除给出可撤销提示
// (38 号票评审:误删零恢复的焦虑由撤销栈兜底,提示把这条路告诉用户);
// 删除同时做组侧悬空清理(72 号票:成员删则各组摘除其 id,组删只删组
// 节点、成员原地保留 —— 删组 = 解组,提示按「已解组」口径,票 E2)。
// 本 handler 挂在 <VueFlow> 的 @nodes-change 模板事件上:vue-flow 1.48.2
// 的事件钩子先跑 emitter 再跑 listeners(默认变更 applier 是 listener),
// 到达时删除尚未应用、findNode 还能读到被删节点 —— 组删除得以就地识别
// 为解组;useVueFlow 的 onNodesChange hook 在 applier 之后,那时节点已
// 从 store 移除,识别不了。
function onFlowNodesChange(changes: NodeChange[]): void {
  const removals = changes.filter((c) => c.type === 'remove').map((c) => c.id)
  if (removals.length > 0) {
    pruneDanglingGroupMembers(removals)
    // 74 号票:被删节点的 composer 草稿(两模式)随行清键,防 Map 泄漏。
    for (const id of removals) {
      dropNodeDraft(imageDrafts, id)
      dropNodeDraft(videoDrafts, id)
    }
    if (removals.some((id) => isGroupNode(findNode(id)))) {
      showNotice('已解组,成员原地保留,⌘Z / Ctrl+Z 可撤销')
    } else {
      showNotice('已删除节点,⌘Z / Ctrl+Z 可撤销')
    }
  }
  if (changes.some((c) => c.type === 'add' || c.type === 'remove' || c.type === 'position')) {
    markChanged()
  }
}
onEdgesChange((changes) => {
  if (changes.some((c) => c.type === 'add' || c.type === 'remove')) {
    markChanged()
  }
})
onConnect((params: Connection) => {
  addEdges([{ ...params }])
})

// 节点内容编辑(Agent 文本草稿)不产生变更事件:由节点上抛,这里落到
// flow 状态并标记脏。
function onTextChange(nodeId: string, text: string): void {
  updateNodeData(nodeId, { text })
  markChanged()
}

// ---- 画布分组(72 号票)----
// 组 = 第十三种节点类型(type 'group',组织装饰):成员关系单源存组侧
// data.memberIds,成员节点 data 零改动;归属判定锚点恒为节点包围盒中心
// (拖入加入/拖出脱离/跨组换组/落点入组四处同一锚点);框实际尺寸 =
// max(用户设定尺寸 data.w/h, 成员包围盒 + 24px 内边距)。纯函数在
// canvasGroup.ts,本区段只做 flow 状态的读写与编辑边界收口(markChanged)。

/** 拖动中的节点 id(整组移动/归属高亮期间置位):这些节点不计入成员
 * 包围盒 —— 拖动中框不实时扩,释放结算后一次性 expand/回落(票 C2)。 */
const draggingNodeIds = ref<Set<string>>(new Set())

/** 拖动中「松手将加入」的组 id 集合(实时高亮,票 C2)。 */
const hoverJoinGroupIds = ref<Set<string>>(new Set())

/** 逐组渲染尺寸:groupFrameSize(用户 data.w/h, 成员包围盒+内边距,
 * 组原点锚定 —— 框从组 position 向右下生长包住成员)。成员盒子用实时
 * position + dimensions(未量出按近似值回落)。 */
const groupFrameSizes = computed<Record<string, { width: number; height: number }>>(() => {
  const dragging = draggingNodeIds.value
  const sizes: Record<string, { width: number; height: number }> = {}
  for (const node of flowNodes.value) {
    if (normalizeNodeType(node.type) !== 'group') {
      continue
    }
    const data = node.data as GroupNodeData
    const members: NodeBox[] = []
    for (const id of data.memberIds ?? []) {
      if (dragging.has(id)) {
        continue
      }
      const m = findNode(id)
      if (!m) {
        continue
      }
      members.push({
        x: m.position.x,
        y: m.position.y,
        width: m.dimensions?.width ?? NOMINAL_NODE_WIDTH,
        height: m.dimensions?.height ?? NOMINAL_NODE_HEIGHT,
      })
    }
    sizes[node.id] = groupFrameSize(data, members, { x: node.position.x, y: node.position.y })
  }
  return sizes
})

function isGroupNode(node: { type?: string | null } | undefined): boolean {
  return !!node && normalizeNodeType(node.type) === 'group'
}

/** 节点盒子(包围盒判定的输入):dimensions 未量出按近似宽高回落。 */
function nodeBoxOf(node: GraphNode): NodeBox {
  return {
    x: node.position.x,
    y: node.position.y,
    width: node.dimensions?.width ?? NOMINAL_NODE_WIDTH,
    height: node.dimensions?.height ?? NOMINAL_NODE_HEIGHT,
  }
}

/** 图内各组当前的成员清单(组侧单源)。 */
function collectGroupMemberships(): GroupMembership[] {
  return flowNodes.value
    .filter((n) => isGroupNode(n))
    .map((n) => ({ id: n.id, memberIds: [...((n.data as GroupNodeData).memberIds ?? [])] }))
}

/** 图内各组当前的框矩形(position + 渲染尺寸)。 */
function collectGroupFrames(): GroupFrame[] {
  return collectGroupMemberships().map((g) => {
    const node = findNode(g.id)
    const size = groupFrameSizes.value[g.id]
    return {
      id: g.id,
      x: node?.position.x ?? 0,
      y: node?.position.y ?? 0,
      width: size?.width ?? GROUP_MIN_WIDTH,
      height: size?.height ?? GROUP_MIN_HEIGHT,
    }
  })
}

/** 归属计划落图:有变化的组才写 data;updateNodeData 直改不发变更事件,
 * 组语义改动必须自己 markChanged(与 onTextChange 同款纪律)。 */
function applyMembershipPlan(plan: DragMembershipPlan): void {
  if (plan.groupUpdates.length === 0) {
    return
  }
  for (const g of plan.groupUpdates) {
    updateNodeData(g.id, { memberIds: g.memberIds })
  }
  markChanged()
}

/** 节点删除后的组侧悬空清理:被删组自身跳过(组删只删组节点),其余组
 * 摘除被删成员 id。markChanged 由同一批 remove 变更事件收口,不重复调。 */
function pruneDanglingGroupMembers(removedIds: string[]): void {
  const removed = new Set(removedIds)
  const live = collectGroupMemberships().filter((g) => !removed.has(g.id))
  for (const g of pruneGroupsAfterRemoval(live, removedIds)) {
    updateNodeData(g.id, { memberIds: g.memberIds })
  }
}

// 组不参与框选与多选(票 E1),三条机制分来源收口(口径见 canvasGroup
// 的 groupIdsToUnselect 注释,vue-flow 1.48.2 dist 实证):
// - 多选集合(选中数 > 1,⌘/Ctrl 点选与框选拖动途中都汇到这里)恒摘组;
// - 框选终局(selectionEnd):框选结果恒无组 —— 只扫中单个组时选中数
//   = 1,watch 兜不住,必须在这里摘;
// - 修饰键点选(click 事件的 shiftKey/metaKey/ctrlKey 修饰位):vue-flow
//   内部 handleNodeClick 先更新选中再发 nodeClick,这里摘除即抵消;
// - 纯单击点选单选放行(组只走点选,票 E1)。
// 不用 selectable:false:那会连点选一起关掉(vue-flow isSelectable 门控
// 点选与框选共用)。
function stripGroupsBySource(selected: GraphNode[], source: SelectionSource): void {
  const ids = groupIdsToUnselect(
    selected.map((n) => ({ id: n.id, isGroup: isGroupNode(n) })),
    source,
  )
  if (ids.length === 0) {
    return
  }
  removeSelectedNodes(selected.filter((n) => ids.includes(n.id)))
}

watch(getSelectedNodes, (selected) => {
  if (selected.length > 1) {
    stripGroupsBySource(selected, 'modifierClick')
  }
})

onSelectionEnd(() => {
  stripGroupsBySource(getSelectedNodes.value, 'boxSelect')
})

// 拖动三钩:起点记组节点位移基线(整组移动用)与拖动集合;拖动中逐帧
// 算「松手将加入」高亮 + 组成员随组位移;停手一次结算整组位移与逐节点
// 归属(票 C1-C5)。只挂 nodeDrag 三钩,不挂 selectionDrag(框选后拖的
// 是选择矩形,同一 useDrag 双发,两个都挂会结算两遍)。
let groupDragOrigin: {
  id: string
  x: number
  y: number
  members: Map<string, { x: number; y: number }>
} | null = null

onNodeDragStart(({ node, nodes }) => {
  draggingNodeIds.value = new Set(nodes.map((n) => n.id))
  hoverJoinGroupIds.value = new Set()
  if (!isGroupNode(node)) {
    return
  }
  // 组位移基线:成员原位快照(随动结算按「原位 + delta」幂等,不叠加)。
  // 已在拖动集合里的成员(理论上不会出现 —— 多选摘组)一并跳过防双动。
  const members = new Map<string, { x: number; y: number }>()
  const dragged = new Set(nodes.map((n) => n.id))
  for (const id of (node.data as GroupNodeData).memberIds ?? []) {
    if (dragged.has(id)) {
      continue
    }
    const m = findNode(id)
    if (m) {
      members.set(id, { x: m.position.x, y: m.position.y })
    }
  }
  groupDragOrigin = { id: node.id, x: node.position.x, y: node.position.y, members }
})

onNodeDrag(({ nodes }) => {
  const frames = collectGroupFrames()
  const nextHover = new Set<string>()
  for (const n of nodes) {
    if (isGroupNode(n)) {
      continue
    }
    const gid = groupForLandedNode({ type: n.type, center: nodeCenter(n.position, n.dimensions) }, frames)
    if (gid) {
      nextHover.add(gid)
    }
  }
  hoverJoinGroupIds.value = nextHover
  // 拖组整组移动(票 C5):原生只拖组节点自己,成员按「原位 + delta」
  // 逐帧跟随;updateNode 直改不发事件,停手统一 markChanged。
  if (groupDragOrigin) {
    const group = findNode(groupDragOrigin.id)
    if (!group) {
      groupDragOrigin = null
      return
    }
    const dx = group.position.x - groupDragOrigin.x
    const dy = group.position.y - groupDragOrigin.y
    for (const [id, origin] of groupDragOrigin.members) {
      updateNode(id, { position: { x: origin.x + dx, y: origin.y + dy } })
    }
  }
})

onNodeDragStop(({ nodes }) => {
  // 1) 拖组收尾:成员终位再兜一次(防最后一帧 onNodeDrag 丢失),位移
  //    非零才 markChanged。
  if (groupDragOrigin) {
    const group = findNode(groupDragOrigin.id)
    if (group) {
      const dx = group.position.x - groupDragOrigin.x
      const dy = group.position.y - groupDragOrigin.y
      if (dx !== 0 || dy !== 0) {
        for (const [id, origin] of groupDragOrigin.members) {
          updateNode(id, { position: { x: origin.x + dx, y: origin.y + dy } })
        }
        markChanged()
      }
    }
    groupDragOrigin = null
  }
  // 2) 归属结算(票 C1-C3):被拖非组节点逐个按中心判定 —— 入框加入、
  //    出框脱离、跨组换组;多选拖动逐节点独立;组节点跳过(组不吸纳组)。
  const frames = collectGroupFrames()
  const dragged = nodes
    .filter((n) => !isGroupNode(n))
    .map((n) => ({ id: n.id, type: n.type, center: nodeCenter(n.position, n.dimensions) }))
  if (dragged.length > 0) {
    applyMembershipPlan(resolveDragMembership(dragged, frames, collectGroupMemberships()))
  }
  // 3) 清场:高亮与拖动集合先清,组框按最终成员一次性 expand/回落。
  hoverJoinGroupIds.value = new Set()
  draggingNodeIds.value = new Set()
})

/** 框选成组(票 B1):⌘G —— 所选普通节点进新组(跨组成员一律换组,组
 * 节点排除),组框自动包住所选节点(包围盒 + 内边距;该尺寸即用户设定
 * 尺寸落 data.w/h)。新组不自动选中(组只走点选)。 */
function groupSelectedNodes(): void {
  const selected = getSelectedNodes.value
  const plan = planCreateGroupSelection(selected.map((n) => n.id), collectGroupMemberships())
  if (plan.memberIds.length === 0) {
    return
  }
  const boxes = selected.filter((n) => plan.memberIds.includes(n.id)).map((n) => nodeBoxOf(n))
  const bounds = unionMemberBounds(boxes)
  const size = clampUserGroupSize(
    bounds ? bounds.maxX - bounds.minX + GROUP_PADDING * 2 : GROUP_MIN_WIDTH,
    bounds ? bounds.maxY - bounds.minY + GROUP_PADDING * 2 : GROUP_MIN_HEIGHT,
  )
  nodeSeq += 1
  addNodes([
    {
      id: `group-${Date.now()}-${nodeSeq}`,
      type: 'group',
      position: {
        x: (bounds?.minX ?? 0) - GROUP_PADDING,
        y: (bounds?.minY ?? 0) - GROUP_PADDING,
      },
      data: { ...defaultGroupData(), memberIds: plan.memberIds, w: size.width, h: size.height },
    },
  ])
  // 跨组换组的旧组侧:updateNodeData 不发事件,这里补 markChanged(与
  // addNodes 的 'add' 变更在防抖窗口合并成一帧快照,⌘Z 一步回滚)。
  for (const g of plan.updatedGroups) {
    updateNodeData(g.id, { memberIds: g.memberIds })
  }
  if (plan.updatedGroups.length > 0) {
    markChanged()
  }
}

/** 解组(票 E2):删组 = 解组,成员原地保留 —— removeNodes 走 vue-flow
 * 删除(组无边可连带),remove 变更事件在 @nodes-change(见 onFlowNodesChange)
 * 收口「已解组」提示与 markChanged;成员 data 本就不带组侧字段,零改动。 */
function ungroupNode(groupId: string): void {
  if (!isGroupNode(findNode(groupId))) {
    return
  }
  removeNodes([groupId])
}

// ---- 分组标题栏动作(票 E3)----

function onGroupTitleChange(groupId: string, title: string): void {
  updateNodeData(groupId, { title })
  markChanged()
}

function onGroupColorChange(groupId: string, color: GroupColorToken): void {
  updateNodeData(groupId, { color })
  markChanged()
}

// ---- 四角 resize(票 D4):只改用户设定尺寸,成员不动(GroupResizeCorner
// 与 GroupNode 同源 canvasGroup,防双份手抄漂移)----

let groupResizeActive: { id: string; corner: GroupResizeCorner } | null = null
const groupResizeStarts = new Map<string, { x: number; y: number; w: number; h: number }>()

function onGroupResizeStart(groupId: string, corner: GroupResizeCorner): void {
  const node = findNode(groupId)
  if (!node) {
    return
  }
  const size = groupFrameSizes.value[groupId]
  groupResizeActive = { id: groupId, corner }
  groupResizeStarts.set(groupId, {
    x: node.position.x,
    y: node.position.y,
    w: size?.width ?? GROUP_MIN_WIDTH,
    h: size?.height ?? GROUP_MIN_HEIGHT,
  })
}

function onGroupResizeMove(groupId: string, dx: number, dy: number): void {
  const active = groupResizeActive
  const start = groupResizeStarts.get(groupId)
  if (!active || active.id !== groupId || !start) {
    return
  }
  let w: number
  let h: number
  if (active.corner === 'nw') {
    w = start.w - dx
    h = start.h - dy
  } else if (active.corner === 'ne') {
    w = start.w + dx
    h = start.h - dy
  } else if (active.corner === 'sw') {
    w = start.w - dx
    h = start.h + dy
  } else {
    w = start.w + dx
    h = start.h + dy
  }
  const size = clampUserGroupSize(w, h)
  // W/N 向 resize 锚定对边:按夹紧后的实际增量补偿左上角(SE 向原点不动)。
  const anchorW = active.corner === 'ne' || active.corner === 'se'
  const anchorH = active.corner === 'sw' || active.corner === 'se'
  updateNode(groupId, {
    position: {
      x: anchorW ? start.x : start.x + (start.w - size.width),
      y: anchorH ? start.y : start.y + (start.h - size.height),
    },
  })
  updateNodeData(groupId, { w: size.width, h: size.height })
}

function onGroupResizeEnd(groupId: string): void {
  if (groupResizeActive?.id !== groupId) {
    return
  }
  groupResizeActive = null
  groupResizeStarts.delete(groupId)
  markChanged()
}

// ---- 落点自动入组(票 C4)----
// 四个落点入口(右键菜单添加 / 素材插入 / 直通生成 / Agent 产物)尾部各调
// 一次:落点中心在组框内即成成员(跨组换组同款结算);组节点不被吸纳;
// 任务产物回写位置不变,不走这里。

function adoptLandedNode(nodeId: string): void {
  const node = findNode(nodeId)
  if (!node || isGroupNode(node)) {
    return
  }
  const frames = collectGroupFrames()
  if (frames.length === 0) {
    return
  }
  const center = nodeCenter(node.position, node.dimensions)
  if (!groupForLandedNode({ type: node.type, center }, frames)) {
    return
  }
  applyMembershipPlan(
    resolveDragMembership([{ id: nodeId, type: node.type, center }], frames, collectGroupMemberships()),
  )
}

// ---- 画框模式(票 B2)----
// 右键菜单「分组」条目进入:劫持画布区拖动画出矩形,单次生效(画完即退),
// Esc 取消 —— 两击连线的「激活态一次性交互」同构范式
// (useConnection):激活期暂关选区,overlay 层受理指针。矩形两端 client
// 坐标经 screenToFlowCoordinate 换算成图坐标(入参是 client 坐标,勿先
// 减容器 rect);画出的矩形 = 空组的用户设定尺寸(不吸纳框内已有节点)。

const groupDrawActive = ref(false)
const groupDrawRect = ref<{ x1: number; y1: number; x2: number; y2: number } | null>(null)
let groupDrawOrigin: { x: number; y: number } | null = null

function toggleGroupDraw(): void {
  if (groupDrawActive.value) {
    cancelGroupDraw()
    return
  }
  groupDrawActive.value = true
  groupDrawRect.value = null
  groupDrawOrigin = null
}

function cancelGroupDraw(): void {
  groupDrawActive.value = false
  groupDrawRect.value = null
  groupDrawOrigin = null
}

function groupDrawLocalRect(clientX: number, clientY: number): { x1: number; y1: number; x2: number; y2: number } | null {
  const rect = wrapEl.value?.getBoundingClientRect()
  const origin = groupDrawOrigin
  if (!rect || !origin) {
    return null
  }
  return { x1: origin.x - rect.left, y1: origin.y - rect.top, x2: clientX - rect.left, y2: clientY - rect.top }
}

function onGroupDrawMouseDown(e: MouseEvent): void {
  if (e.button !== 0) {
    return
  }
  groupDrawOrigin = { x: e.clientX, y: e.clientY }
  groupDrawRect.value = groupDrawLocalRect(e.clientX, e.clientY)
  window.addEventListener('mousemove', onGroupDrawMouseMove)
  window.addEventListener('mouseup', onGroupDrawMouseUp)
}

function onGroupDrawMouseMove(e: MouseEvent): void {
  if (!groupDrawOrigin) {
    return
  }
  groupDrawRect.value = groupDrawLocalRect(e.clientX, e.clientY)
}

function onGroupDrawMouseUp(e: MouseEvent): void {
  window.removeEventListener('mousemove', onGroupDrawMouseMove)
  window.removeEventListener('mouseup', onGroupDrawMouseUp)
  const origin = groupDrawOrigin
  groupDrawOrigin = null
  groupDrawRect.value = null
  groupDrawActive.value = false // 单次生效即退出激活态
  if (!origin) {
    return
  }
  // 屏幕位移过小(点一下)按取消处理,不落零尺寸组。
  if (Math.hypot(e.clientX - origin.x, e.clientY - origin.y) < 8) {
    return
  }
  const a = screenToFlowCoordinate(origin)
  const b = screenToFlowCoordinate({ x: e.clientX, y: e.clientY })
  const size = clampUserGroupSize(Math.abs(a.x - b.x), Math.abs(a.y - b.y))
  nodeSeq += 1
  addNodes([
    {
      id: `group-${Date.now()}-${nodeSeq}`,
      type: 'group',
      position: { x: Math.min(a.x, b.x), y: Math.min(a.y, b.y) },
      data: { ...defaultGroupData(), w: size.width, h: size.height },
    },
  ])
  // 空组照票 B2 不吸纳框内已有节点;addNodes 的 'add' 变更已 markDirty。
}

const groupDrawRectStyle = computed(() => {
  const r = groupDrawRect.value
  if (!r) {
    return {}
  }
  return {
    left: `${Math.min(r.x1, r.x2)}px`,
    top: `${Math.min(r.y1, r.y2)}px`,
    width: `${Math.abs(r.x2 - r.x1)}px`,
    height: `${Math.abs(r.y2 - r.y1)}px`,
  }
})

let nodeSeq = 0

/** 无锚点落位(33 号票):新节点落当前视口中心。锚点按容器 client 矩形
 * 计算后经 screenToFlowCoordinate 换算成图坐标 —— 画布平移缩放到哪里,
 * 新节点都出现在眼前的同一位置;级联偏移在 newNodeAnchor 里叠加。
 * 容器矩形取不到(理论只在未挂载时)退回旧图坐标基点。 */
function viewportCenterPosition(): { x: number; y: number } {
  const count = toObject().nodes.length
  const rect = vueFlowRef.value?.getBoundingClientRect()
  if (!rect) {
    return { x: 140 + (count % 8) * 48, y: 120 + (count % 8) * 48 }
  }
  return screenToFlowCoordinate(newNodeAnchor(rect, count))
}

/** 落一个新节点。anchor 是可选的屏幕(client)坐标锚点:76 号票右键
 * 菜单的落点语义「右键位置即新节点落点」—— 锚点先经
 * screenToFlowCoordinate 换算成 flow 图坐标,级联在 **flow 空间**从该
 * 锚点起算(与视口中心路径的 newNodeAnchor 语义一致:缩放≠1 时 flow
 * 步长恒为 48px,屏幕步长随缩放);不传(素材/记录插入、直通生成等
 * 既有调用方)仍落视口中心,行为不变。 */
function addNode(
  type: CanvasNodeType,
  dataPatch?: Partial<AudioNodeData>,
  anchor?: { x: number; y: number },
): void {
  nodeSeq += 1
  const id = `${type}-${Date.now()}-${nodeSeq}`
  addNodes([
    {
      id,
      type,
      position: anchor
        ? cascadeAnchor(screenToFlowCoordinate(anchor), toObject().nodes.length)
        : viewportCenterPosition(),
      // 61 号票:入口可携带初始创作意图(音效入口带 source:'sfx'),
      // 浅合并进 initialData —— 其余入口不传,行为不变。
      data: { ...initialData(type), ...dataPatch } as CanvasNodeData,
    },
  ])
  // 新节点成为唯一选中:空图片/视频占位节点即从零生成的锚点(24 号票),
  // 添加后对话框随即贴上(模式按节点类型自动定),不再要求用户多点一下。
  // Agent/分析节点选中也无害 —— 对话框只认图片/视频节点。
  removeSelectedNodes(getSelectedNodes.value)
  const added = findNode(id)
  if (added) {
    addSelectedNodes([added])
  }
  // 落点自动入组(72 号票 C4):落点中心在组框内即成成员。
  adoptLandedNode(id)
  // addNodes 会产生 'add' 变更事件,那里已 markDirty;这里无需重复。
}

/** 小地图节点配色:与节点描边色同源(Agent 蓝/图片绿/视频黄/分析紫/
 * 预演台粉/角色青/絵コンテ橙/ネーム天蓝/关卡红/剧本金),38 号票评审补
 * 的导航面沿用同一语义色系。 */
function miniMapNodeColor(node: { type?: string | null }): string {
  switch (normalizeNodeType(node.type ?? undefined)) {
    case 'agent':
      return '#7aa2f7'
    case 'image':
      return '#4ade80'
    case 'video':
      return '#facc15'
    case 'previz':
      return '#f472b6'
    case 'character':
      return '#2dd4bf'
    case 'storyboard':
      return '#fb923c'
    case 'name':
      return '#38bdf8'
    case 'level':
      return '#f87171'
    case 'voice':
      return '#5eead4'
    case 'audio':
      return '#a78bfa'
    case 'script':
      return '#d3b571'
    case 'panorama':
      // 81 号票:全景节点青色系(#67e8f9),与卡头/360° 角标/菜单 sky tone 同族。
      return '#67e8f9'
    case 'group':
      // 72 号票:组节点不进 minimap(大色块喧宾夺主),配合
      // miniMapNodeClassName 的 minimap-group 类整块隐藏。
      return 'transparent'
    default:
      return '#a78bfa'
  }
}

/** 72 号票:minimap 隐藏组节点 —— node-class-name 把类名绑到 minimap 的
 * <rect> 上,display:none 在全局 style.css。 */
function miniMapNodeClassName(node: { type?: string | null }): string {
  return normalizeNodeType(node.type ?? undefined) === 'group' ? 'minimap-group' : ''
}

// ---- 媒体预览灯箱(33 号票)----

/** 当前灯箱内容(null = 关闭);编辑器级单实例,媒体节点点击媒体区置位。
 * 触发侧组件已保证只在产物成功落位时上抛,这里只兜一层空 url。nodeId =
 * 触发预览的源节点(41 号票截帧落画布要用;图片灯箱无截帧入口,字段空置)。 */
const lightbox = ref<{ kind: 'image' | 'video'; url: string; nodeId: string } | null>(null)

function openPreview(kind: 'image' | 'video', url: string, nodeId: string): void {
  if (url) {
    lightbox.value = { kind, url, nodeId }
  }
}

/** 全景查看层截图入素材库(81 号票定案 8):当前取景 JPEG 经共享上传流
 * (uploadPanoramaCapture,文件名/kind 约定在 panorama.ts 一处)走
 * /api/assets/upload 入库(键落 uploads/ 档,挂画布 IP)—— **仅进素材库
 * 不落节点**(连拍多角度不堆画布,要用经素材面板/参考条「库」入口取);
 * 连续截不关层,toast 确认;失败文案走轻提示。 */
async function onPanoramaCapture(blob: Blob): Promise<void> {
  try {
    await uploadPanoramaCapture((file, kind, ipId) => client.uploadAsset(file, kind, ipId), blob, uploadIPId.value)
    showNotice('全景截图已入素材库(仅入库,不落画布)')
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '截图上传失败,请稍后再试')
  }
}

/** 灯箱截帧落画布(41 号票):当前帧 JPEG 经 /api/assets/upload 入素材库
 * (服务端魔数裁决,键落 uploads/ 档,与用户上传/预演台渲染帧同义)→ 源
 * 视频节点右侧落图片节点 + 媒体→媒体来源边(帧提取复用迭代来源边,不新增
 * 边类型);连截按源节点已有出边数纵向级联偏移防叠卡,每帧独立上传独立
 * 成节点;addNodes/连线各自触发变更事件,那边已 markDirty。 */
async function onLightboxCapture(blob: Blob, seconds: number): Promise<void> {
  const sourceId = lightbox.value?.nodeId ?? ''
  const source = sourceId ? findNode(sourceId) : undefined
  if (!source) {
    showNotice('源节点已不存在,截帧未落画布')
    return
  }
  try {
    const file = new File([blob], `frame-${seconds.toFixed(1)}s.jpg`, { type: 'image/jpeg' })
    const a = await client.uploadAsset(file, 'image', uploadIPId.value)
    nodeSeq += 1
    const newId = `image-${Date.now()}-${nodeSeq}`
    const lane = flowEdges.value.filter((e) => e.source === sourceId).length
    removeSelectedNodes(getSelectedNodes.value)
    addNodes([
      {
        id: newId,
        type: 'image',
        position: { x: source.position.x + 380, y: source.position.y + lane * 120 },
        data: { url: a.content_url, asset_id: a.id, note: '' } satisfies MediaNodeData,
      },
    ])
    const added = findNode(newId)
    if (added) {
      addSelectedNodes([added])
    }
    // 上传在途时源节点可能被删(关灯箱后删除的窄窗):帧照落(上传已花),
    // 连线只在源仍存在时落 —— connectNodes 不校验存在性,悬空边会随整图
    // JSON 持久化,加载侧 setEdges 原样灌入也不清洗。
    const sourceAlive = !!findNode(sourceId)
    if (sourceAlive) {
      connectNodes(sourceId, newId)
    }
    // 落点自动入组(72 号票 C4):截帧落点与其他落点同规。
    adoptLandedNode(newId)
    showNotice(
      sourceAlive
        ? `已截帧 ${seconds.toFixed(1)}s 并落为图片节点`
        : `已截帧 ${seconds.toFixed(1)}s 落为图片节点(源节点已被删除,未连线)`,
    )
  } catch (e) {
    showNotice(e instanceof ApiError ? e.message : '截帧上传失败,请稍后再试')
  }
}

// ---- 素材库面板(14 号票)与生成记录面板(28 号票)----

const assetPanelOpen = ref(false)
const recordsPanelOpen = ref(false)

// 帮助浮层(68 号票):右键菜单「帮助」条目 / 快捷键「?」开,Esc 栈顶先收;
// 开关不进右缘面板互斥组(它是居中模态,遮罩本身挡住画布交互)。
const helpOpen = ref(false)

// 面板同占画布右缘,互斥打开(32 号票起含 Agent 的历史/素材选择面板与
// 47 号票的对话框素材挑选面板)。
function toggleAssetPanel(): void {
  assetPanelOpen.value = !assetPanelOpen.value
  if (assetPanelOpen.value) {
    recordsPanelOpen.value = false
    assistantPanelOpen.value = false
    composerPickerOpen.value = false
    historyNodeId.value = ''
    pickerNodeId.value = ''
    levelPickerNodeId.value = ''
    panoramaPickerNodeId.value = ''
  }
}

function toggleRecordsPanel(): void {
  recordsPanelOpen.value = !recordsPanelOpen.value
  if (recordsPanelOpen.value) {
    assetPanelOpen.value = false
    assistantPanelOpen.value = false
    composerPickerOpen.value = false
    historyNodeId.value = ''
    pickerNodeId.value = ''
    levelPickerNodeId.value = ''
    panoramaPickerNodeId.value = ''
  }
}

// 画布助手面板(91 号票):同一右缘互斥组。开合入口 = 顶栏「助手」按钮
// 与桌宠单击(92 号票;两者开合语义相区别 —— 顶栏 toggle 反转,桌宠单击
// 只开不关)。openAssistantPanel 是互斥组唯一的开面板入口:开自己、关
// 其余全部右缘状态(91 号票曾在此把 assistantPanelOpen 自己关掉,面板
// 打不开 —— 92 号票接线时修正)。
const assistantPanelOpen = ref(false)

/** 右缘互斥清屏单点(91/92 号票评审收敛):关掉全部右缘面板与挑选态。
 * 新代码路径一律走这里;toggleAssetPanel/toggleRecordsPanel 等既有入口
 * 的同形散点是存量债,另票收编,不在本次回改范围。 */
function closeAllSidePanels(): void {
  assistantPanelOpen.value = false
  assetPanelOpen.value = false
  recordsPanelOpen.value = false
  composerPickerOpen.value = false
  historyNodeId.value = ''
  pickerNodeId.value = ''
  levelPickerNodeId.value = ''
  panoramaPickerNodeId.value = ''
}

/** 开助手面板并同步右缘互斥(桌宠单击与顶栏开关共用):先清屏再开自己。 */
function openAssistantPanel(): void {
  closeAllSidePanels()
  assistantPanelOpen.value = true
}

function toggleAssistantPanel(): void {
  if (assistantPanelOpen.value) {
    assistantPanelOpen.value = false
    return
  }
  openAssistantPanel()
}

// ---- 桌宠(92 号票):化身壳状态 ----

// 配置自 canvas GET /pet/config(settings 只读 reader 按请求读表热生效;
// 拉取失败保持 null = CSS 缺省形象 + 兜底文案,桌宠是化妆层不打扰画布)。
const petConfig = ref<PetConfigInfo | null>(null)

// 收起态按画布存 localStorage(键含画布 id;收起 = 不渲染,非仅隐藏),
// setup 同步读一次(渲染前就位,避免闪现)。
const petCollapsed = ref(loadPetCollapsed(canvasId))

function togglePetCollapsed(): void {
  petCollapsed.value = !petCollapsed.value
  savePetCollapsed(canvasId, petCollapsed.value)
}

/** 桌宠单击 = 唤出助手面板(只开不关:面板已开时保持开,与顶栏 toggle
 * 相区别);互斥组同步收在 openAssistantPanel 里。面板开期间桌宠不渲染
 * (模板 v-if 联动),关面板自动回来。 */
function openAssistantFromPet(): void {
  if (!assistantPanelOpen.value) {
    openAssistantPanel()
  }
}

// 桌宠配置加载:失败静默保持现状(桌宠是化妆层,不打扰画布编辑;窗口
// 重新聚焦时随目录一起刷新 —— 管理端改配置即刻可见,服务端本就按请求
// 读表热生效)。
let refreshingPetConfig = false
async function refreshPetConfig(): Promise<void> {
  if (refreshingPetConfig) {
    return
  }
  refreshingPetConfig = true
  try {
    petConfig.value = await client.getPetConfig()
  } catch {
    /* 保持上次配置或 null(CSS 缺省形象),不弹错 */
  } finally {
    refreshingPetConfig = false
  }
}

// ---- 画布助手的应用器面(91 号票,ADR 0006 前端唯一写者)----
// 面板持协议(草案解析/回执),视图持落图动作:全部经 addNodes/
// updateNodeData/removeNodes/setEdges → markChanged 走 autosave 链,不绕过
// 自动保存;trigger_task 走 composer 提交链(markChanged → flush →
// createCanvasTask → taskSync.track,与生成对话框完全同链路,计费/来源
// 标记零新改动)。
const assistantHost: AssistantHost = {
  applyCreateNodes(draft) {
    const created: { index: number; id: string }[] = []
    const errors: string[] = []
    // from/to 联合引用解析:number = 本批下标(按已建清单),string = 既有 id。
    const resolve = (ref: number | string): string | undefined =>
      typeof ref === 'number' ? created.find((c) => c.index === ref)?.id : ref
    draft.nodes.forEach((spec, index) => {
      if (!isCanvasNodeType(spec.type)) {
        errors.push(`节点 ${index + 1}:未知类型 ${spec.type}`)
        return
      }
      nodeSeq += 1
      const id = `${spec.type}-${Date.now()}-${nodeSeq}`
      // 坐标缺省 = 前端视口落位(级联偏移照既有语义;给了 x/y 原样落)。
      const anchor =
        spec.x !== undefined && spec.y !== undefined
          ? { x: spec.x, y: spec.y }
          : cascadeAnchor(viewportCenterPosition(), toObject().nodes.length + index)
      const data: Record<string, unknown> = { ...initialData(spec.type) }
      if (spec.title !== undefined) data.title = spec.title
      if (spec.prompt !== undefined) data.prompt = spec.prompt
      if (spec.text !== undefined) data.text = spec.text
      addNodes([{ id, type: spec.type, position: anchor, data: data as CanvasNodeData }])
      created.push({ index, id })
      adoptLandedNode(id)
    })
    draft.edges.forEach((edge, i) => {
      const from = resolve(edge.from)
      const to = resolve(edge.to)
      if (from === undefined || to === undefined) {
        errors.push(`连线 ${i + 1}:引用的下标或节点不存在`)
        return
      }
      const sourceType = findNode(from)?.type
      const targetType = findNode(to)?.type
      if (!canConnect(sourceType, targetType)) {
        errors.push(
          `连线 ${i + 1}(${NODE_TYPE_LABEL[sourceType as CanvasNodeType] ?? sourceType ?? '?'} → ${NODE_TYPE_LABEL[targetType as CanvasNodeType] ?? targetType ?? '?'}):不是合法的连线组合;合法组合:${legalEdgeLabels()}`,
        )
        return
      }
      connectNodes(from, to)
    })
    if (created.length > 0 || draft.edges.length > 0) {
      markChanged()
    }
    return { nodes: created, errors }
  },
  applyUpdateNodes(draft: AssistantUpdateNodesDraft) {
    const errors: string[] = []
    let updated = 0
    for (const op of draft.nodes) {
      if (!findNode(op.id)) {
        errors.push(`节点「${op.id}」不存在,已跳过`)
        continue
      }
      const patch: Record<string, unknown> = {}
      if (op.title !== undefined) patch.title = op.title
      if (op.prompt !== undefined) patch.prompt = op.prompt
      if (op.text !== undefined) patch.text = op.text
      updateNodeData(op.id, patch as Partial<MediaNodeData> & Partial<ScriptNodeData>)
      updated += 1
    }
    if (updated > 0) {
      markChanged()
    }
    return { updated, errors }
  },
  applyDeleteNodes(ids: string[]) {
    const known = ids.filter((id) => findNode(id) !== undefined)
    const missing = ids.length - known.length
    if (known.length > 0) {
      removeNodes(known)
      // 草稿键对账(删节点既有纪律,4099 行同款)。
      pruneNodeDrafts()
      markChanged()
    }
    const errors = missing > 0 ? [`${missing} 个节点不存在,已跳过`] : []
    return { deleted: known.length, errors }
  },
  applyConnect(pairs: AssistantEdgePair[]) {
    const errors: string[] = []
    let applied = 0
    pairs.forEach((pair, i) => {
      const sourceType = findNode(pair.source)?.type
      const targetType = findNode(pair.target)?.type
      if (!canConnect(sourceType, targetType)) {
        errors.push(
          `连线 ${i + 1}(${NODE_TYPE_LABEL[sourceType as CanvasNodeType] ?? sourceType ?? '?'} → ${NODE_TYPE_LABEL[targetType as CanvasNodeType] ?? targetType ?? '?'}):不是合法的连线组合;合法组合:${legalEdgeLabels()}`,
        )
        return
      }
      connectNodes(pair.source, pair.target)
      applied += 1
    })
    if (applied > 0) {
      markChanged()
    }
    return { applied, errors }
  },
  applyDisconnect(pairs: AssistantEdgePair[]) {
    const errors: string[] = []
    let applied = 0
    const doomed: Edge[] = []
    pairs.forEach((pair, i) => {
      const matches = flowEdges.value.filter(
        (e) => (e.id === `e-${pair.source}-${pair.target}`) || (e.source === pair.source && e.target === pair.target),
      )
      if (matches.length === 0) {
        errors.push(`连线 ${i + 1}(${pair.source} → ${pair.target}):画布上没有这条连线`)
        return
      }
      doomed.push(...matches)
      applied += 1
    })
    if (doomed.length > 0) {
      const doomedIds = new Set(doomed.map((e) => e.id))
      setEdges(flowEdges.value.filter((e) => !doomedIds.has(e.id)))
      markChanged()
    }
    return { applied, errors }
  },
  async submitTask(draft: AssistantTriggerTaskDraft): Promise<{ task_id: string }> {
    if (!findNode(draft.node_id)) {
      throw new Error(`节点「${draft.node_id}」不存在,任务未提交`)
    }
    // composer 提交链完全同构(74 号票纪律):先落库再提交,防抖窗口里的
    // 改动必须先到图;flush 失败拒发。
    markChanged()
    const saved = await autosave.flush()
    if (!saved) {
      throw new Error('画布尚未保存成功,生成任务未提交;请先解决保存问题')
    }
    const task = await client.createCanvasTask(canvasId, {
      node_id: draft.node_id,
      kind: draft.kind,
      prompt: draft.prompt,
      model: draft.model,
      ...(draft.size ? { size: draft.size } : {}),
      ...(draft.ratio ? { ratio: draft.ratio } : {}),
      ...(draft.background ? { background: draft.background } : {}),
      ...(draft.seconds ? { seconds: draft.seconds } : {}),
      ...(draft.scene_type ? { scene_type: draft.scene_type } : {}),
      ...(draft.image_urls && draft.image_urls.length > 0 ? { image_urls: draft.image_urls } : {}),
      ...(draft.video_refs && draft.video_refs.length > 0 ? { video_refs: draft.video_refs } : {}),
    })
    taskSync.track(task)
    // 产物写回既有节点(taskSync 回填),无新建结果节点 → 无草稿随迁面。
    return { task_id: task.id }
  },
}

/** set_style 回执(复用工具,后端已直写 ips 表):按请求读表刷新本地
 * 风格缓存 —— 读表自证画布当前所属 IP(69 号票语义),面板零特判。 */
function onAssistantStyleChanged(): void {
  void refreshIPStyle()
}

/** 素材引用落画布的公共落点(素材面板插入、生成记录插入共用,28 号票):
 * 节点持有素材的内容寻址引用(asset_id + content_url),不复制字节,跨画布
 * 复用同一素材。 */
function insertAssetRef(kind: 'image' | 'video', assetId: number, contentUrl: string): void {
  nodeSeq += 1
  const type: CanvasNodeType = kind === 'video' ? 'video' : 'image'
  const id = `${type}-${Date.now()}-${nodeSeq}`
  addNodes([
    {
      id,
      type,
      position: viewportCenterPosition(),
      data: { url: contentUrl, asset_id: assetId, note: '' } satisfies MediaNodeData,
    },
  ])
  // 落点自动入组(72 号票 C4):素材插入落点中心在组框内即成成员。
  adoptLandedNode(id)
}

/** 音频素材的插入落点(57 号票):音频节点持 asset_id,内容寻址路径由
 * 展示层按 id 拼装;24 号票「音频不落画布」随音频节点翻案。60 号票起
 * 落 source='insert'(来源判别:素材插入)。 */
function insertAudioAsset(assetId: number): void {
  nodeSeq += 1
  const id = `audio-${Date.now()}-${nodeSeq}`
  addNodes([
    {
      id,
      type: 'audio',
      position: viewportCenterPosition(),
      data: { asset_id: assetId, source: 'insert' } satisfies AudioNodeData,
    },
  ])
  // 落点自动入组(72 号票 C4)。
  adoptLandedNode(id)
}

/** 素材插入:从素材库把历史产物放进当前画布。音频落音频节点(57 号票
 * 翻案),图片/视频落媒体节点。 */
function insertAsset(a: AssetRecord): void {
  if (a.kind === 'audio') {
    insertAudioAsset(a.id)
    return
  }
  insertAssetRef(a.kind === 'video' ? 'video' : 'image', a.id, a.content_url)
}

// ---- 生成记录面板的动作(28 号票)----

/** 按节点 id 定位:画布平移到该节点并把它设为唯一选中(缩放钳在至多
 * 1.2);节点已被删时静默降级为无操作,不报错。生成记录「定位」(28 号票)
 * 与列表视图点卡片(97 号票)共用这一个函数,行为完全同款。 */
function locateNode(nodeId: string): void {
  const node = findNode(nodeId)
  if (!node) {
    return
  }
  removeSelectedNodes(getSelectedNodes.value)
  addSelectedNodes([node])
  void fitView({ nodes: [nodeId], padding: 1, maxZoom: 1.2, duration: 300 })
}

/** 点记录行:定位并选中任务绑定的节点(node_id 悬空时无操作)。 */
function locateRecordTask(task: CanvasTask): void {
  locateNode(task.node_id)
}

/** 记录行「插入画布」:成功节点已删或想再放一份时,以素材内容寻址引用落
 * 新节点 —— 与素材面板插入同一语义(守卫复用 canInsertRecord 的判定,
 * taskUrlFor 在 asset_id > 0 时恒为内容寻址路径)。 */
function insertRecordTask(task: CanvasTask): void {
  if (!canInsertRecord(task)) {
    return
  }
  if (task.kind === 'tts') {
    // 台词合成产物落音频节点(57 号票;素材行是产物本体,asset_id 引用)。
    insertAudioAsset(task.asset_id)
    return
  }
  insertAssetRef(task.kind === 'video' ? 'video' : 'image', task.asset_id, taskUrlFor(task))
}

// ---- 本机素材上传(18 号票)----

const uploading = ref(false)

/** 上传种类按浏览器 MIME 判断,缺失时按扩展名兜底;服务端按魔数嗅探最
 * 终裁决,这里的判断只为选对 kind 字段与立即反馈。 */
function uploadKindOf(file: File): 'image' | 'video' {
  if (file.type.startsWith('video/')) {
    return 'video'
  }
  if (file.type.startsWith('image/')) {
    return 'image'
  }
  return /\.(mp4|m4v|webm|mov|avi)$/i.test(file.name) ? 'video' : 'image'
}

/** 右键菜单「上传」:本机文件进素材库,成功后落媒体节点 —— 与素材面板插
 * 入同一语义(asset_id + 内容寻址),节点先上图,自动保存收尾。 */
async function onUploadChange(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = '' // 复位,同一文件下次选择仍触发 change。
  if (!file || uploading.value) {
    return
  }
  uploading.value = true
  generateError.value = ''
  try {
    const a = await client.uploadAsset(file, uploadKindOf(file), uploadIPId.value)
    insertAsset(a)
  } catch (err) {
    generateError.value = err instanceof ApiError ? err.message : '上传失败,请稍后再试'
  } finally {
    uploading.value = false
  }
}

async function loadCanvas(): Promise<void> {
  loading.value = true
  loadError.value = ''
  missing.value = false
  try {
    const detail = await client.getCanvas(canvasId)
    await applyServerGraph(detail)
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) {
      clearSession()
      await router.replace({ name: 'login' })
      return
    }
    if (e instanceof ApiError && e.status === 404) {
      missing.value = true
    } else {
      loadError.value = e instanceof ApiError ? e.message : '无法连接画布服务,请确认后端已启动'
    }
  } finally {
    loading.value = false
  }
}

/** 以服务器返回的整图为权威覆盖本地(初次加载与冲突重载共用)。 */
async function applyServerGraph(detail: CanvasDetail): Promise<void> {
  canvasName.value = detail.name
  canvasIPID.value = detail.ip_id
  canvasIPName.value = detail.ip_name
  setNodes(normalizeNodes(detail))
  setEdges(detail.graph.edges as unknown as Edge[])
  // 74 号票:冲突重载以服务器图为权威,本地未保存的节点消失 → 草稿对账清键。
  pruneNodeDrafts()
  await nextTick()
  // 水合触发的同步变更事件先落地,再认版本,避免把加载当成编辑。
  autosave.setVersion(detail.version)
  // 读旧图的就地迁移(29 号票):存在 prompt 等旧类型值时立即触发一次
  // 保存,让 agent 新值落库,而不是等下一次用户编辑才持久化。
  const hasLegacyType = detail.graph.nodes.some(
    (raw) => normalizeNodeType((raw as { type?: string }).type) !== (raw as { type?: string }).type,
  )
  if (hasLegacyType) {
    markChanged()
  }
  // 撤销基线 = 服务器图落位后的这一帧(含上面的就地迁移),redo 清空。
  resetHistory()
  void fitView({ padding: 0.2, maxZoom: 1.2, duration: 120 })
}

function normalizeNodes(detail: CanvasDetail) {
  return detail.graph.nodes.map((raw) => {
    const node = raw as {
      id: string
      type?: string
      position: { x: number; y: number }
      data?: CanvasNodeData
    }
    // 读图归一(29 号票):类型值 prompt 就地映射为 agent,自动保存后
    // 落库为新值;历史连线不清洗。
    const type = normalizeNodeType(node.type)
    return {
      id: node.id,
      type,
      position: { x: node.position.x, y: node.position.y },
      data: node.data ?? initialData(type),
    }
  })
}

// ---- 版本冲突的两个出口 ----

const resolvingConflict = ref(false)

/** 放弃本地修改,回到服务器版本。 */
async function reloadServerVersion(): Promise<void> {
  if (resolvingConflict.value) {
    return
  }
  resolvingConflict.value = true
  try {
    const detail = await client.getCanvas(canvasId)
    await applyServerGraph(detail)
  } catch {
    // 重载失败保持 conflict 态,横幅仍在,可再次尝试。
  } finally {
    resolvingConflict.value = false
  }
}

/** 以本地内容覆盖服务器:取服务器当前版本号重发一帧。 */
async function overwriteServer(): Promise<void> {
  if (resolvingConflict.value) {
    return
  }
  resolvingConflict.value = true
  try {
    const detail = await client.getCanvas(canvasId)
    autosave.setVersion(detail.version)
    markChanged()
  } catch {
    // 同上:保持 conflict 态。
  } finally {
    resolvingConflict.value = false
  }
}

// ---- 画布改名(编辑器内)----

async function commitRename(draft: string): Promise<void> {
  const name = draft.trim()
  if (!name || name === canvasName.value) {
    return
  }
  try {
    const renamed = await client.renameCanvas(canvasId, name)
    canvasName.value = renamed.name
  } catch (e) {
    loadError.value = e instanceof ApiError ? e.message : '重命名失败,请稍后再试'
  }
}

// 未保存更改离开页面前提醒(冲突/失败态同样有未落库内容)。
function beforeUnload(e: BeforeUnloadEvent): void {
  const state = autosave.state.value
  if (state === 'dirty' || state === 'saving' || state === 'error' || state === 'conflict') {
    e.preventDefault()
    e.returnValue = ''
  }
}

onMounted(() => {
  // 任务同步必须等整图加载落地之后再开始:抢先回来的一次同步会被
  // applyServerGraph 的 setNodes 整个覆盖掉。角色目录同理 —— ip_id 要
  // 等画布详情回来才有。
  void loadCanvas().finally(() => {
    void taskSync.start()
    void refreshIPCharacters()
    void refreshIPScenesAndProps()
    void refreshIPStyle()
    void refreshVoices()
  })
  refreshModelCatalogs()
  void refreshCatalogs()
  void refreshPetConfig()
  window.addEventListener('focus', refreshCatalogs)
  window.addEventListener('focus', refreshPetConfig)
  window.addEventListener('focus', refreshIPCharacters)
  window.addEventListener('focus', refreshIPScenesAndProps)
  window.addEventListener('focus', refreshIPStyle)
  window.addEventListener('focus', refreshVoices)
  window.addEventListener('beforeunload', beforeUnload)
  window.addEventListener('keydown', onGlobalKeydown)
})
onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', beforeUnload)
  window.removeEventListener('focus', refreshCatalogs)
  window.removeEventListener('focus', refreshPetConfig)
  window.removeEventListener('focus', refreshIPCharacters)
  window.removeEventListener('focus', refreshIPScenesAndProps)
  window.removeEventListener('focus', refreshIPStyle)
  window.removeEventListener('focus', refreshVoices)
  window.removeEventListener('keydown', onGlobalKeydown)
  if (historyTimer !== undefined) {
    clearTimeout(historyTimer)
  }
  taskSync.stop()
})

/** 右键上下文菜单的添加两组(53 号票定案随迁到菜单,ADR 0005 组织下沉):
 * 「创作」= 媒介生产节点(analysis 仍仅由动作创建,不经菜单);「规划」
 * = 规划工件节点(絵コンテ + ネーム + 关卡 + 剧本)。纯展示分组,无
 * 语义过滤 —— 全节点全画布可用(53 号票 A 段)。 */
function backToList(): void {
  // 面包屑的 IP 段是主出口;ip_id=0(防御态)兜底回 IP 层。
  if (canvasIPID.value > 0) {
    void router.push({ name: 'ip-detail', params: { id: canvasIPID.value } })
    return
  }
  void router.push({ name: 'ips' })
}
</script>

<template>
  <div class="editor">
    <CanvasTopbar
      ref="topbarRef"
      :ip-id="canvasIPID"
      :ip-name="canvasIPName"
      :canvas-name="canvasName"
      :save-state="autosave.state.value"
      :task-active-count="taskSync.activeCount.value"
      :pet-collapsed="petCollapsed"
      :list-view="listView"
      @back="backToList"
      @rename="commitRename"
      @assistant="toggleAssistantPanel"
      @toggle-pet="togglePetCollapsed"
      @update:list-view="setListView"
    />

    <EditorAlerts
      :generate-error="generateError"
      :load-error="loadError"
      :missing="missing"
      :autosave-state="autosave.state.value"
      :resolving-conflict="resolvingConflict"
      @dismiss-generate="generateError = ''"
      @reload-server="reloadServerVersion"
      @overwrite-server="overwriteServer"
      @retry="loadCanvas"
      @back="backToList"
    />

    <div
      ref="wrapEl"
      class="canvas-wrap"
      @mousemove="onCanvasMouseMove"
    >
      <div
        v-if="loading"
        class="canvas-loading"
      >
        加载画布…
      </div>
      <!-- 97 号票:删除键在列表视图下传 null —— vue-flow 在 document 上监听
           Backspace、会删掉被盖住的选中节点;null 让它的按键过滤器恒假,回
           画布显式写回 'Backspace'。列表视图下整棵画布置 inert:被盖住的节点
           仍可聚焦 —— Tab 会走进看不见的节点、回车触发它们身上的动作,WebKit
           上点按钮不移焦点、焦点还会留在节点里的输入框里接着写。inert 只掐
           交互与焦点,不改尺寸与显示(视口 helper 不受影响);文档级按键监听
           不受它管,所以删除键仍要上面那条守卫。 -->
      <VueFlow
        class="flow"
        :min-zoom="ZOOM_MIN"
        :max-zoom="ZOOM_MAX"
        :nodes-connectable="false"
        :elements-selectable="!connecting && !groupDrawActive"
        :delete-key-code="listView ? null : 'Backspace'"
        :inert="listView"
        @nodes-change="onFlowNodesChange"
      >
        <Background :gap="24" />
        <!-- 96 号票:小地图默认收起,开关在视图胶囊条;开着时浮在胶囊条正上方。
             小地图本体是 38 号票评审引入(画布变大后回全景不再只能靠刷新或
             记录面板定位),深色主题在全局 style.css 覆写;同处右下角的缩放
             控件与交互锁 96 号票退役,放大 / 缩小 / 回全景并入视图胶囊条。
             <MiniMap> 不透传 style / class(inheritAttrs: false,只把 position 与
             class 交给内层面板),偏移经外层定位壳给:左缘与胶囊条齐平,底缘 =
             胶囊条上缘 + 一档浮面间距(CANVAS_FLOAT_GAP,与生成对话框的避让
             间距同一个常量)。97 号票:列表视图下
             不渲染(藏而不关 —— 开关态照旧,回画布即恢复)。 -->
        <div
          v-if="minimapOpen && !listView"
          class="canvas-minimap"
          :style="{
            left: `${VIEW_DOCK_LEFT}px`,
            bottom: `${VIEW_DOCK_BOTTOM + VIEW_DOCK_HEIGHT + CANVAS_FLOAT_GAP}px`,
          }"
        >
          <MiniMap
            position="bottom-left"
            pannable
            zoomable
            :node-color="miniMapNodeColor"
            :node-class-name="miniMapNodeClassName"
          />
        </div>
        <template #node-agent="nodeProps">
          <AgentNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :skills="promptTemplates"
            :chat-models="promptModels"
            :characters="ipCharacters"
            :prompt-generating="promptGenerating"
            :has-downstream="downstreamHasMedia.has(nodeProps.id)"
            :attachments="agentAttachments[nodeProps.id] ?? []"
            :tool-activity="agentActiveNodeId === nodeProps.id ? agentToolSteps : undefined"
            :history-open="historyNodeId === nodeProps.id"
            :picker-open="pickerNodeId === nodeProps.id"
            :connect-state="connection.stateOf(nodeProps.id)"
            @text-change="onTextChange(nodeProps.id, $event)"
            @send="onGeneratePrompt(nodeProps.id, $event)"
            @skill-change="onSkillChange(nodeProps.id, $event)"
            @characters-change="onAgentCharactersChange(nodeProps.id, $event)"
            @deliver="onDeliver(nodeProps.id)"
            @attach-files="onAgentAttachFiles(nodeProps.id, $event)"
            @detach-attachment="onAgentDetach(nodeProps.id, $event)"
            @open-picker="openAgentPicker(nodeProps.id)"
            @open-history="openAgentHistory(nodeProps.id)"
            @new-session="onAgentNewSession(nodeProps.id)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <template #node-image="nodeProps">
          <ImageNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :task="taskSync.byNode.get(nodeProps.id) ?? null"
            :retrying="retryingNode === nodeProps.id"
            :chat-models="promptModels"
            :analyzing="analyzingNode !== ''"
            :connect-state="connection.stateOf(nodeProps.id)"
            @retry="onRetry(nodeProps.id)"
            @analyze="onAnalyzeAction(nodeProps.id, $event)"
            @preview="openPreview('image', nodeProps.data.url ?? '', nodeProps.id)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <template #node-video="nodeProps">
          <VideoNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :task="taskSync.byNode.get(nodeProps.id) ?? null"
            :retrying="retryingNode === nodeProps.id"
            :canceling="cancelingNode === nodeProps.id"
            :chat-models="promptModels"
            :reverse-generating="videoReverseGenerating"
            :analyzing="analyzingNode !== ''"
            :connect-state="connection.stateOf(nodeProps.id)"
            @retry="onRetry(nodeProps.id)"
            @cancel="onCancelVideo(nodeProps.id)"
            @reverse-prompt="onReversePrompt(nodeProps.id, $event)"
            @analyze="onAnalyzeAction(nodeProps.id, $event)"
            @preview="openPreview('video', nodeProps.data.url ?? '', nodeProps.id)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <template #node-analysis="nodeProps">
          <AnalysisNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :chat-models="promptModels"
            :analyzing="analyzingNode === nodeProps.id"
            :connect-state="connection.stateOf(nodeProps.id)"
            @analyze="onReanalyze(nodeProps.id, $event)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <!-- 40 号票:预演台帧卡,整卡点击进全屏编辑层;渲染上传与落画布在编辑器侧。 -->
        <template #node-previz="nodeProps">
          <PrevizNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :connect-state="connection.stateOf(nodeProps.id)"
            @edit="previzEditorNodeId = nodeProps.id"
            @drop="onPrevizDrop(nodeProps.id)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <!-- 52 号票角色引用节点;70 号票口径修订、71 号票扩视频:仅可作生成
             来源边的源(右 + 连图片/视频节点),绑定/换绑、落图与「生成设定
             图」「生成登场视频」动作经事件回编辑器。 -->
        <template #node-character="nodeProps">
          <CharacterNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :characters="ipCharacters"
            :voices="voicesCatalog"
            :connect-state="connection.stateOf(nodeProps.id)"
            @bind="onCharacterBind(nodeProps.id, $event)"
            @land-image="onCharacterLandImage($event)"
            @generate-sheet="onCharacterGenerateSheet(nodeProps.id, $event)"
            @generate-entrance="onCharacterGenerateEntrance(nodeProps.id, $event)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <!-- 53 号票:絵コンテ板卡,整卡点击进全屏编辑层;板名卡上直编,
             落图与画面三入口在编辑层。 -->
        <template #node-storyboard="nodeProps">
          <StoryboardNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :connect-state="connection.stateOf(nodeProps.id)"
            @edit="storyboardEditorNodeId = nodeProps.id"
            @title-change="onStoryboardTitleChange(nodeProps.id, $event)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <!-- 54 号票:ネーム板卡,整卡点击进全屏编辑层;板名卡上直编,
             落图与画面三入口在编辑层。 -->
        <template #node-name="nodeProps">
          <NameNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :connect-state="connection.stateOf(nodeProps.id)"
            @edit="nameEditorNodeId = nodeProps.id"
            @title-change="onNameTitleChange(nodeProps.id, $event)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <!-- 55 号票:关卡卡,卡内直接编辑不开编辑层(53 号票定案);
             字段补丁/上传/素材挑选面板经事件回编辑器;不渲染把手,
             不参与连线。 -->
        <template #node-level="nodeProps">
          <LevelCard
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :uploading="levelUploading"
            @change="onLevelChange(nodeProps.id, $event)"
            @upload="onLevelUpload(nodeProps.id, $event)"
            @open-picker="openLevelPicker(nodeProps.id)"
          />
        </template>
        <!-- 64 号票:剧本卡,卡面只折叠摘要(标题/摘要行/字数),整卡
             点击进全屏编辑层;不渲染把手,不作任何连线的源与目标。 -->
        <template #node-script="nodeProps">
          <ScriptNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            @edit="scriptEditorNodeId = nodeProps.id"
          />
        </template>
        <!-- 57 号票:音色节点(创建表单内联卡上,只渲染右把手连音频)与
             音频节点(台词合成产物/面板插入的载体,只渲染左把手)。 -->
        <template #node-voice="nodeProps">
          <VoiceNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :voices="voicesCatalog"
            :audio-models="audioModels"
            :audio-prices="audioPrices"
            :enrollment-price="enrollmentPrice"
            :task="taskSync.byNode.get(nodeProps.id) ?? null"
            :retrying="retryingNode === nodeProps.id"
            :deleting="deletingVoice"
            :connect-state="connection.stateOf(nodeProps.id)"
            @form-change="onVoiceFormChange(nodeProps.id, $event)"
            @submit="submitVoiceTask(nodeProps.id)"
            @retry="onRetry(nodeProps.id)"
            @connect-start="connection.start(nodeProps.id, $event)"
            @sample-file="onVoiceSampleFile(nodeProps.id, $event)"
            @pick-sample="openVoicePicker(nodeProps.id)"
            @speech="onVoiceSpeech(nodeProps.id, $event)"
            @delete-voice="onDeleteVoice(nodeProps.id)"
          />
        </template>
        <template #node-audio="nodeProps">
          <AudioNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :task="taskSync.byNode.get(nodeProps.id) ?? null"
            :retrying="retryingNode === nodeProps.id"
            :music-models="musicModels"
            :music-prices="musicPrices"
            :music-submitting="musicSubmitting"
            :sfx-models="sfxModels"
            :sfx-prices="sfxPrices"
            :sfx-submitting="sfxSubmitting"
            :cover-submitting="coverSubmitting"
            :cover-ref-uploading="coverRefUploading"
            :relyric-submitting="relyricSubmitting"
            :relyric-ref-uploading="relyricRefUploading"
            :translating="translatingNodeId === nodeProps.id"
            :connect-state="connection.stateOf(nodeProps.id)"
            @retry="onRetry(nodeProps.id)"
            @form-change="onMusicFormChange(nodeProps.id, $event)"
            @submit="submitAudioTask(nodeProps.id)"
            @ref-file="onAudioRefFile(nodeProps.id, $event)"
            @pick-ref="openAudioRefPicker(nodeProps.id)"
            @translate="onCoverTranslate(nodeProps.id)"
            @connect-start="connection.start(nodeProps.id, $event)"
          />
        </template>
        <!-- 81 号票:全景节点 —— 创作态表单内联(参考 chip + 模型 + 生成),
             产物态整卡点击进查看层;不渲染把手,不作任何连线端点;选中不
             唤起生成对话框(composerNode 只认 image/video)。 -->
        <template #node-panorama="nodeProps">
          <PanoramaNode
            :id="nodeProps.id"
            :type="nodeProps.type"
            :data="nodeProps.data"
            :task="taskSync.byNode.get(nodeProps.id) ?? null"
            :retrying="retryingNode === nodeProps.id"
            :image-models="panoramaModels"
            :image-prices="imagePrices"
            :submitting="panoramaSubmitting"
            :ref-uploading="panoramaRefUploading"
            @form-change="onPanoramaFormChange(nodeProps.id, $event)"
            @submit="submitPanoramaTask(nodeProps.id)"
            @retry="onRetry(nodeProps.id)"
            @ref-file="onPanoramaRefFile(nodeProps.id, $event)"
            @pick-ref="openPanoramaPicker(nodeProps.id)"
            @view="openPanoramaViewer($event)"
          />
        </template>
        <!-- 72 号票:分组节点(组织装饰)—— 渲染尺寸按 max(用户尺寸,
             成员包围盒+内边距)在编辑器算好传入;标题/色板/解组/resize
             事件回编辑器收 markChanged。不渲染把手,不作连线端点。 -->
        <template #node-group="nodeProps">
          <GroupNode
            :id="nodeProps.id"
            :data="nodeProps.data"
            :width="groupFrameSizes[nodeProps.id]?.width ?? 260"
            :height="groupFrameSizes[nodeProps.id]?.height ?? 160"
            :selected="nodeProps.selected"
            :will-join="hoverJoinGroupIds.has(nodeProps.id)"
            @title-change="onGroupTitleChange(nodeProps.id, $event)"
            @color-change="onGroupColorChange(nodeProps.id, $event)"
            @resize-start="onGroupResizeStart(nodeProps.id, $event)"
            @resize-move="(dx, dy) => onGroupResizeMove(nodeProps.id, dx, dy)"
            @resize-end="onGroupResizeEnd(nodeProps.id)"
            @ungroup="ungroupNode(nodeProps.id)"
          />
        </template>
      </VueFlow>
      <!-- 97 号票:列表视图 —— 整页只读覆盖层,盖住画布区(顶栏与横幅列保留)。
           不 Teleport、与 <VueFlow> 同级:画布不卸载、尺寸不变(藏成 display: none
           会让视口 helper 失效,回画布后 fitView / 定位都不生效),来回切换视口
           原样留着。点卡片 = 回画布 + 定位(生成记录「定位」同一个 locateNode);
           空态「回画布」、顶栏「画布」段与 Esc 同走 setListView(false)。
           listView 照常置位,覆盖层要等加载成功才渲染 —— 以下三态都不出:
           · 加载途中:覆盖层在编辑层档、盖得住加载遮罩,会拿还没到的空节点
             数组闪一下空态;
           · 加载失败 / 画布缺失:节点数组同样是空的,照常渲染等于把失败说成
             「画布上还没有节点」;错误由横幅列照常报(重试成功后这里自己出现)。 -->
      <CanvasListView
        v-if="listView && !loading && !loadError && !missing"
        :nodes="listNodes"
        :task-status-of="listTaskStatusOf"
        @select="selectFromList"
        @back="setListView(false)"
      />
      <!-- 96 号票:工具岛 —— 创建与面板的常驻入口(组件内部 absolute 定位、领
           --z-canvas-float)。三键接右键菜单「面板」段的同一批处理函数(toggle
           语义,右缘面板互斥照旧);「+」经 onToolRailPlus 开同一份菜单,自这里
           添加的节点落视口中心。上传进行中上传键禁用,接的是右键菜单「上传」
           条目用的同一个 uploading。加载遮罩在时不渲染:遮罩本就挡着画布交互,
           岛浮到它上面会让加载途中添加的节点被随后的整图覆盖吞掉。97 号票:
           列表视图下不渲染(藏而不关)。 -->
      <ToolRail
        v-if="!loading && !listView"
        :uploading="uploading"
        @plus="onToolRailPlus"
        @toggle-assets="toggleAssetPanel"
        @toggle-records="toggleRecordsPanel"
        @upload="triggerUpload"
      />
      <!-- 96 号票:视图胶囊条 —— 视图导航的常驻入口(组件内部 absolute 定位、领
           --z-canvas-float,源序同工具岛在生成对话框之前)。缩放态喂 viewport.zoom;
           帮助键与右键菜单「帮助」条目是同一句 toggle(「?」键开路径上「灯箱 /
           编辑层在场不叠开」的守卫只对键盘有意义:那些层在场时遮罩本来就挡住
           了按钮)。97 号票:列表视图下不渲染(藏而不关)。 -->
      <ViewDock
        v-if="!loading && !listView"
        :zoom="viewport.zoom"
        :minimap-open="minimapOpen"
        @fit="fitToView"
        @zoom-out="onZoomOut"
        @zoom-in="onZoomIn"
        @update:zoom="onDockZoom"
        @toggle-minimap="toggleMinimap"
        @help="helpOpen = !helpOpen"
      />
      <!-- 92 号票:画布桌宠(化身壳,右下缺省驻位;收起 = 不渲染)。
           单击唤出助手面板,拖动改位置(按画布存 localStorage),与
           vue-flow 无交互、不进节点层(--z-pet 独立档)。
           2026-11-19 增补:助手面板开着时桌宠不渲染、关面板自动回来
           (顶栏入口开面板同样生效),不变量 = 面板开 ⟺ 桌宠不渲染。
           97 号票:从这里往下的画布区浮面在列表视图下都不可见 —— 藏而不关:
           各自的开关态原样保留,回画布即恢复。桌宠 / 生成对话框 / 素材 /
           生成记录 / Agent 历史面板没有在途状态,不渲染(v-if 条件叠上
           !listView);助手面板与素材挑选链有,保留挂载、只隐藏(v-show,
           各自挂载点有注释)。 -->
      <CanvasPet
        v-if="!petCollapsed && !assistantPanelOpen && !listView"
        :canvas-id="canvasId"
        :config="petConfig"
        @activate="openAssistantFromPet"
      />
      <!-- 30 号票:连接态预连线(画布区屏幕坐标;pointer-events none,
           不挡任何底层交互)。 -->
      <svg
        v-if="connecting && previewAnchor && connection.pointer.value"
        class="connect-preview"
      >
        <line
          :x1="previewAnchor.x"
          :y1="previewAnchor.y"
          :x2="connection.pointer.value.x"
          :y2="connection.pointer.value.y"
        />
        <circle
          :cx="connection.pointer.value.x"
          :cy="connection.pointer.value.y"
          r="5"
        />
      </svg>
      <!-- 72 号票:画框模式 overlay —— 劫持画布区指针画矩形(连接预览同档
           z,层内 pointer-events 只在激活期存在),松手落空组。 -->
      <div
        v-if="groupDrawActive"
        class="group-draw-layer"
        @mousedown.prevent="onGroupDrawMouseDown"
        @contextmenu.prevent
      >
        <div
          v-if="groupDrawRect"
          class="group-draw-rect"
          :style="groupDrawRectStyle"
        />
      </div>
      <GenerationComposer
        v-if="composerVisible && !listView"
        :style="composerStyle"
        :mode="composerMode"
        :mode-locked="composerModeLocked"
        :image-models="imageModels"
        :video-models="videoModels"
        :prices="composerMode === 'video' ? videoPrices : imagePrices"
        :disabled-reason="composerDisabledReason"
        :refs="composerRefs"
        :video-refs="videoComposerRefs"
        :ref-names="composerRefNames"
        :video-ref-names="videoRefNames"
        :prompt="composerMode === 'video' ? videoPrompt : composerPrompt"
        :model="composerMode === 'video' ? videoModel : composerModel"
        :ratio="composerMode === 'video' ? videoRatio : composerRatio"
        :resolution="composerMode === 'video' ? videoResolution : composerResolution"
        :transparent="composerTransparent"
        :ip-style="ipStyle"
        :with-style="composerMode === 'video' ? videoWithStyle : composerWithStyle"
        :sheet-types="activeSheetPreset ? SHEET_TYPES : undefined"
        :sheet-type="composerSheetType"
        :duration="videoDuration"
        :generating="generating"
        :uploading="refUploading"
        :expanded="composerExpanded"
        :panel-open="composerPanelOpen"
        @update:expanded="composerExpanded = $event"
        @update:panel-open="composerPanelOpen = $event"
        @update:mode="composerMode = $event"
        @update:prompt="onDraftUpdate(($v) => (videoPrompt = $v), ($v) => (composerPrompt = $v), $event)"
        @update:model="onDraftUpdate(($v) => (videoModel = $v), ($v) => (composerModel = $v), $event)"
        @update:ratio="onDraftUpdate(($v) => (videoRatio = $v), ($v) => (composerRatio = $v), $event)"
        @update:resolution="onDraftUpdate(($v) => (videoResolution = $v), ($v) => (composerResolution = $v), $event)"
        @update:transparent="composerTransparent = $event"
        @update:with-style="onWithStyleUpdate"
        @update:sheet-type="onSheetTypeChange"
        @update:duration="videoDuration = $event"
        @remove-ref="composerMode === 'video' ? onRemoveVideoRef($event) : onRemoveRef($event)"
        @set-ref-role="onSetVideoRefRole"
        @preview-ref="openPreview($event.kind, $event.url, '')"
        @upload="onComposerUpload"
        @pick-assets="toggleComposerPicker"
        @retry-catalogs="refreshModelCatalogs"
        @send="onComposerSend"
      />
      <AssetPanel
        v-if="assetPanelOpen && !listView"
        :ip-id="canvasIPID || undefined"
        :upload-ip-id="canvasIPID || undefined"
        @insert="insertAsset"
      />
      <GenerationRecordsPanel
        v-if="recordsPanelOpen && !listView"
        :tasks="taskRecords"
        @locate="locateRecordTask"
        @insert="insertRecordTask"
      />
      <!-- 91 号票:画布助手面板(右缘互斥组)。host = 视图的应用器面
           (落图走 autosave、任务走 composer 提交链);set_style 回执上抛
           刷新本地风格缓存。92 号票接缝:桌宠配置的问候语/建议 chips/
           缺省模型作新会话首屏与模型初值(热生效)。
           评审修复(95/97):进列表时保留挂载、只隐藏 —— 输入草稿、在途流与
           「先询问我」待确认卡都住在组件里,v-if 卸载即散;且面板挂载即续
           会话,每次回画布重挂都会再走一遍会话恢复。v-if 仍是它的开关态,
           v-show 只把根元素藏成 display: none(不可聚焦、不拦截点击)。 -->
      <AssistantPanel
        v-if="assistantPanelOpen"
        v-show="!listView"
        :canvas-id="canvasId"
        :prompt-models="promptModels"
        :host="assistantHost"
        :greeting="petConfig?.greeting ?? ''"
        :chips="petConfig?.chips ?? []"
        :default-model="petConfig?.model ?? ''"
        @style-changed="onAssistantStyleChanged"
        @close="assistantPanelOpen = false"
      />
      <!-- 32 号票:Agent 会话历史面板与素材选择面板,绑定单个 Agent 节点
           (按节点 id 换 key 重挂),节点被删时随 computed 自动消失。 -->
      <AgentHistoryPanel
        v-if="historyNode && !listView"
        :key="`history-${historyNode.id}`"
        :messages="historyMessages"
        @clear="clearAgentHistory(historyNode.id)"
        @close="historyNodeId = ''"
      />
      <!-- 47 号票:对话框素材挑选面板(与 composer 伴生,key 带模式 --
           模式切换重挂,白名单与过滤档随行重置);32 号票 Agent 素材选择
           面板泛化为同一组件。两面板互斥(右缘面板纪律)。
           评审修复(95/97):整条链包在一层 v-show 里 —— 进列表时保留挂载、
           只隐藏。多选的勾选集住在挑选器组件内存里(85 号票 A2,卸载即散),
           卸载会把勾到一半的素材丢掉;分支条件只写各自的开关态,漏包一支在
           结构上不可能。包裹层是零尺寸的静态 div,面板自己 absolute 定位。 -->
      <div
        v-show="!listView"
        class="picker-chain"
      >
        <AssetPicker
          v-if="composerPickerOpen"
          :key="`composer-picker-${composerMode}`"
          title="挑选参考素材"
          :kind-whitelist="composerPickerKinds"
          :hint="composerPickerHint"
          :selected-asset-ids="composerPickerSelectedIds"
          :ip-id="canvasIPID || undefined"
          :multi-select="true"
          @toggle="onComposerPickToggle"
          @confirm="onComposerPickConfirm"
          @close="composerPickerOpen = false"
        />
        <AssetPicker
          v-else-if="pickerNode"
          :key="`picker-${pickerNode.id}`"
          title="选择参考素材"
          :kind-whitelist="['image', 'video']"
          hint="点选挂为会话附件,再点取消;单条消息 ≤4 图 + ≤1 视频。"
          :selected-asset-ids="pickerSelectedIds"
          :ip-id="canvasIPID || undefined"
          @toggle="onAgentPickToggle(pickerNode.id, $event)"
          @close="pickerNodeId = ''"
        />
        <!-- 55 号票:关卡卡画面槽的素材挑选面板(scope=ip 默认),节点被删
             时随 computed 自动消失。 -->
        <AssetPicker
          v-else-if="levelPickerNode"
          :key="`level-picker-${levelPickerNode.id}`"
          title="挑选画面参考"
          :kind-whitelist="['image']"
          hint="点选挂为关卡画面参考,再点取消;画面槽最多 9 张。"
          :selected-asset-ids="levelPickerSelectedIds"
          :ip-id="canvasIPID || undefined"
          @toggle="onLevelPickToggle(levelPickerNode.id, $event)"
          @close="levelPickerNodeId = ''"
        />
        <!-- 57 号票:音色克隆样本的挑选面板(白名单仅音频),点选即绑样本,
             再点取消;≤10MB 与音频种类的前置守卫在节点表单侧。 -->
        <AssetPicker
          v-else-if="voicePickerNode"
          :key="`voice-picker-${voicePickerNode.id}`"
          title="挑选声音样本"
          :kind-whitelist="['audio']"
          hint="点选挂为克隆样本,再点取消;建议 10–20 秒清晰人声。"
          :selected-asset-ids="voicePickerSelectedIds"
          :ip-id="canvasIPID || undefined"
          @toggle="onVoicePickToggle(voicePickerNode.id, $event)"
          @close="closeVoicePicker"
        />
        <!-- 78 号票:翻唱参考音频的挑选面板(白名单仅音频),点选即绑、
             再点取消(恰好 1 条);不做大小/时长守卫(上游裁决 4xx 透出)。 -->
        <AssetPicker
          v-else-if="coverPickerNode"
          :key="`cover-picker-${coverPickerNode.id}`"
          title="挑选参考音频"
          :kind-whitelist="['audio']"
          hint="点选挂为翻唱参考(恰好 1 条),再点取消;以它为旋律/编曲基底重新演唱。"
          :selected-asset-ids="coverPickerSelectedIds"
          :ip-id="canvasIPID || undefined"
          @toggle="onCoverPickToggle(coverPickerNode.id, $event)"
          @close="closeCoverPicker"
        />
        <!-- 79 号票:同曲换词参考原曲的挑选面板(白名单仅音频),点选即绑、
             再点取消(恰好 1 条);不做大小/时长守卫(上游裁决 4xx 透出)。 -->
        <AssetPicker
          v-else-if="relyricPickerNode"
          :key="`relyric-picker-${relyricPickerNode.id}`"
          title="挑选参考原曲"
          :kind-whitelist="['audio']"
          hint="点选挂为参考原曲(恰好 1 条),再点取消;同曲换词以它锁定旋律、按新歌词重唱。"
          :selected-asset-ids="relyricPickerSelectedIds"
          :ip-id="canvasIPID || undefined"
          @toggle="onRelyricPickToggle(relyricPickerNode.id, $event)"
          @close="closeRelyricPicker"
        />
        <!-- 81 号票:全景参考场景图的挑选面板(白名单仅图片),点选即绑、
             再点取消(恰好 1 条);不做尺寸守卫 —— 人像/物体由上游场景审核
             400 透出。 -->
        <AssetPicker
          v-else-if="panoramaPickerNode"
          :key="`panorama-picker-${panoramaPickerNode.id}`"
          title="挑选参考场景图"
          :kind-whitelist="['image']"
          hint="点选挂为全景参考(恰好 1 条),再点取消;须为场景图,人像/物体会被上游拒绝。"
          :selected-asset-ids="panoramaPickerSelectedIds"
          :ip-id="canvasIPID || undefined"
          @toggle="onPanoramaPickToggle(panoramaPickerNode.id, $event)"
          @close="closePanoramaPicker"
        />
      </div>
      <!-- 97 号票:往下的全屏层(四个编辑层 / 全景查看层 / 灯箱)不加 !listView
           守卫 —— 它们 fixed 铺满全视口、连顶栏一起盖住,开着时点不到顶栏的
           「列表」段,与列表视图无法并存。 -->
      <!-- 40 号票:预演台全屏编辑层(Teleport 到 body),场景改动走同一条
           scene-change 落盘链;渲染帧大图经编辑器级灯箱打开(灯箱入口收进
           编辑层,33 号票对图片/视频节点不变)。 -->
      <PrevizEditorLayer
        v-if="previzEditorNode"
        :key="`previz-${previzEditorNode.id}`"
        :data="previzEditorNode.data"
        :rendering="previzRendering === previzEditorNode.id"
        :render-busy="previzRendering !== ''"
        @scene-change="onPrevizSceneChange(previzEditorNode.id, $event)"
        @render="onPrevizRender(previzEditorNode.id, $event)"
        @drop="onPrevizDrop(previzEditorNode.id)"
        @preview="openPreview('image', previzEditorNode.data.latest?.url ?? '', previzEditorNode.id)"
        @close="previzEditorNodeId = ''"
      />
      <!-- 53 号票:絵コンテ全屏编辑层(Teleport 到 body),cut/板名整包
           走同一条 scene-change 落盘链;画面三入口(素材库/上传/落图)在
           层内,素材挑选面板挂层右缘;67 号票增出场角色标注(本 IP 角色
           目录)与「生成视频」直通(落节点+来源边+对话框预填)。 -->
      <StoryboardEditorLayer
        v-if="storyboardEditorNode"
        :key="`storyboard-${storyboardEditorNode.id}`"
        :data="storyboardEditorNode.data"
        :ip-id="canvasIPID || undefined"
        :uploading="storyboardUploading"
        :characters="ipCharacters"
        @scene-change="onStoryboardSceneChange(storyboardEditorNode.id, $event)"
        @upload="onStoryboardLayerUpload"
        @drop="onStoryboardDrop(storyboardEditorNode.id, $event)"
        @generate-video="onStoryboardGenerateVideo(storyboardEditorNode.id, $event)"
        @generate-frame="onStoryboardGenerateFrame(storyboardEditorNode.id, $event)"
        @close="storyboardEditorNodeId = ''"
      />
      <!-- 54 号票:ネーム全屏编辑层(Teleport 到 body),页/格/板名整包
           走同一条 scene-change 落盘链;画面三入口(素材库/上传/落图)在
           层内,素材挑选面板挂层右缘。 -->
      <NameEditorLayer
        v-if="nameEditorNode"
        :key="`name-${nameEditorNode.id}`"
        :data="nameEditorNode.data"
        :ip-id="canvasIPID || undefined"
        :uploading="nameUploading"
        @scene-change="onNameSceneChange(nameEditorNode.id, $event)"
        @upload="onNameLayerUpload"
        @drop="onNameLayerDrop"
        @close="nameEditorNodeId = ''"
      />
      <!-- 64 号票:剧本全屏编辑层(Teleport 到 body),标题/正文整包走
           同一条 scene-change 落盘链;超 30 万字上限在层内提示分段粘贴。 -->
      <ScriptEditorLayer
        v-if="scriptEditorNode"
        :key="`script-${scriptEditorNode.id}`"
        :data="scriptEditorNode.data"
        @scene-change="onScriptSceneChange(scriptEditorNode.id, $event)"
        @close="scriptEditorNodeId = ''"
      />
      <!-- 81 号票:全景球面查看层,编辑器级单实例(Teleport 到 body,z 90
           族编辑层档);产物态整卡点击 / 「直接环视」置位素材 id,Esc 与
           「返回」双路退出(组件内自处理);截图事件在此入素材库
           (uploads 档,仅入库不落节点),失败文案走轻提示。 -->
      <PanoramaViewer
        v-if="panoramaViewerAssetId !== null"
        :asset-id="panoramaViewerAssetId"
        @close="panoramaViewerAssetId = null"
        @capture="onPanoramaCapture"
        @capture-error="showNotice($event)"
      />
      <!-- 33 号票:媒体预览灯箱,编辑器级单实例(Teleport 到 body);41 号票
           截帧事件在此入素材 + 落画布,失败文案走轻提示。参考条 chip 的预览
           (nodeId 空)无源节点,截帧入口收起。 -->
      <MediaLightbox
        v-if="lightbox"
        :kind="lightbox.kind"
        :url="lightbox.url"
        :can-capture="!!lightbox.nodeId"
        @close="lightbox = null"
        @capture="onLightboxCapture"
        @capture-error="showNotice($event)"
      />
      <!-- 38 号票评审:轻提示(删除可撤销 / 非法连线反馈),自动消退。 -->
      <EditorToast :text="notice" />
      <!-- 68 号票:画布帮助浮层,编辑器级单实例(Teleport 到 body);
           Esc 由上方全局栈收(栈顶先收),组件自身只管遮罩/✕/焦点。 -->
      <CanvasHelpModal
        v-if="helpOpen"
        @close="helpOpen = false"
      />
      <!-- 76 号票:右键上下文菜单,编辑器级单实例(Teleport 到 body);
           Esc 由上方全局栈收(栈顶先收),平移缩放经 onMoveStart 收,
           组件自身只管点外即关、条目执行即关与贴边翻转。 -->
      <CanvasContextMenu
        v-if="contextMenu"
        :x="contextMenu.x"
        :y="contextMenu.y"
        :uploading="uploading"
        @select="onContextMenuSelect"
        @close="closeContextMenu"
      />
      <!-- 76 号票评审:上传链防脱附 —— 隐藏 file input 住本持久层(原
           CanvasToolbar/菜单组件内聚版会随宿主卸载脱附),change 直接
           走 onUploadChange,落档语义不变。 -->
      <input
        ref="uploadInputEl"
        class="upload-input"
        type="file"
        accept="image/*,video/*"
        @change="onUploadChange"
      >
    </div>
  </div>
</template>

<style scoped>
.editor {
  display: flex;
  flex-direction: column;
  height: 100vh;
}

/* 顶栏/横幅/轻提示样式已随组件拆分迁出(58 号票阶段一):
   CanvasTopbar / EditorAlerts / EditorToast;底部工具栏 76 号票退场。 */

/* 画布区是 .editor 纵向 flex 里唯一的伸缩项:左下快捷键提示条 96 号票退役
   (键位速查在帮助浮层)后高度自然长回,不另写高度规则。 */
.canvas-wrap {
  position: relative;
  flex: 1;
  min-height: 0;
}

.canvas-loading {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  color: var(--text-muted);
  z-index: var(--z-canvas-loading);
}

.flow {
  width: 100%;
  height: 100%;
}

/* 30 号票:连接态预连线,盖在画布上但不接收任何指针事件。95 号票:连线
   预览由工作灯蓝换白系(选中 = 白;蓝只在节点干活时亮)——线与指针圆点同取
   选中描边档。 */
.connect-preview {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  z-index: var(--z-connect-preview);
}

.connect-preview line {
  stroke: var(--line-selected);
  stroke-width: 2;
  stroke-dasharray: 6 4;
}

.connect-preview circle {
  fill: var(--line-selected);
}

/* 72 号票:画框模式 overlay(劫持画布区指针画矩形),z 领连接预览同档
   —— 素材/记录面板(z6)仍在它之上不受阻。矩形即空组的用户设定尺寸。 */
.group-draw-layer {
  position: absolute;
  inset: 0;
  cursor: crosshair;
  z-index: var(--z-connect-preview);
}

.group-draw-rect {
  position: absolute;
  border: 1px dashed var(--line-action);
  border-radius: var(--r-xl);
  background: var(--wash-soft);
  pointer-events: none;
}

/* 96 号票:小地图定位壳 —— 零尺寸的定位点,<MiniMap>(vue-flow 面板,absolute)
   以它的左下角落在这里。面板自带的 15px 外边距在这里清掉:偏移已由壳上的
   常量给足,再叠一层外边距小地图就不在胶囊条正上方了。 */
.canvas-minimap {
  position: absolute;
}

.canvas-minimap :deep(.vue-flow__panel) {
  margin: 0;
}

/* 76 号票评审:上传隐藏 file input 住持久层,视觉不可见即可(原
   CanvasToolbar .upload-input 同款)。 */
.upload-input {
  display: none;
}
</style>
