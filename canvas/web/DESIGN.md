---
name: 无限画布 (InfiniteChance Canvas)
description: 深夜工作室——单用户 ACG IP 打造平台的创作画布视觉体系
colors:
  bg-deep: "#0f0f0f"
  bg-navy: "#1d1d1d"
  bg-layer: "#141414"
  surface-card: "rgba(23, 23, 23, 0.92)"
  surface-panel: "rgba(29, 29, 29, 0.92)"
  surface-raised: "#222222"
  text-primary: "#ffffff"
  text-bright: "#f0f0f0"
  text-secondary: "#a0a0a0"
  text-muted: "#8a8a8a"
  text-faint: "#7d7d7d"
  primary: "#ffffff"
  primary-ink: "#111214"
  line-selected: "rgba(255, 255, 255, 0.72)"
  halo-selected: "rgba(255, 255, 255, 0.18)"
  accent: "#7aa2f7"
  success: "#4ade80"
  danger: "#ff8f8f"
  amber: "#facc15"
  sky: "#38bdf8"
  violet: "#a78bfa"
  pink: "#f472b6"
  teal: "#2dd4bf"
  teal-light: "#5eead4"
  orange: "#fb923c"
  red-signal: "#f87171"
  ip-indigo: "#243b8f"
  ip-violet: "#57348a"
  ip-wine: "#8a2f5c"
typography:
  display:
    fontFamily: "'Instrument Sans', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', system-ui, -apple-system, sans-serif"
    fontSize: "clamp(28px, 4vw, 42px)"
    fontWeight: 700
    lineHeight: 1.2
    letterSpacing: "normal"
  greeting:
    fontFamily: "'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', system-ui, -apple-system, sans-serif"
    fontSize: "26px"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "normal"
  title:
    fontFamily: "'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', system-ui, -apple-system, sans-serif"
    fontSize: "15px"
    fontWeight: 600
    lineHeight: 1.4
    letterSpacing: "normal"
  body:
    fontFamily: "'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', system-ui, -apple-system, sans-serif"
    fontSize: "13px"
    fontWeight: 400
    lineHeight: 1.5
    letterSpacing: "normal"
  label:
    fontFamily: "'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', system-ui, -apple-system, sans-serif"
    fontSize: "12px"
    fontWeight: 600
    lineHeight: 1.4
    letterSpacing: "normal"
  micro:
    fontFamily: "'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', system-ui, -apple-system, sans-serif"
    fontSize: "11px"
    fontWeight: 400
    lineHeight: 1.4
    letterSpacing: "normal"
rounded:
  sm: "6px"
  md: "8px"
  lg: "10px"
  xl: "12px"
  pill: "999px"
spacing:
  xs: "4px"
  sm: "8px"
  md: "12px"
  lg: "16px"
  xl: "24px"
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.primary-ink}"
    hoverBackgroundColor: "#e2e2e2"
    rounded: "{rounded.md}"
  button-send:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.primary-ink}"
    rounded: "{rounded.pill}"
    size: "36px"
  button-ghost:
    backgroundColor: "transparent"
    border: "1px solid rgba(255, 255, 255, 0.14)"
    textColor: "{colors.text-secondary}"
    rounded: "{rounded.md}"
  node-card:
    backgroundColor: "{colors.surface-card}"
    textColor: "{colors.text-primary}"
    rounded: "{rounded.xl}"
    padding: "10px 12px"
  port-dot:
    backgroundColor: "{colors.surface-panel}"
    textColor: "{colors.text-secondary}"
    rounded: "{rounded.pill}"
    size: "24px"
---

# Design System: 无限画布 (InfiniteChance Canvas)

## Overview

**Creative North Star: "深夜工作室"**

这是一个只在深夜亮灯的单人工作室:整间屋子是中性炭黑,不带一点蓝——画布底 `#0f0f0f` 一片纯平,纵深只靠点阵给(95 号票起 86 号票的径向天光、左下微光与整幅细噪退役)。白是你要碰的东西:可点击件的白系描边、主操作的白底、选中的白描边、键盘焦点的白环。其上的面板是半透明的深色玻璃,靠 1px 细描边勾出轮廓而不是靠阴影托起;浮面比节点卡亮一层。色彩在这里从不装饰:每一种颜色都在值班——白是交互与选中,工作灯蓝只在任务运行时亮,绿是成功,红是失败;89 号票起节点卡不再带类型身份色,全画布统一一种深色卡面,没有语义的颜色不出现。

气质是安静克制的:11–13px 的高密度小字、600 字重的标签、紧凑的 8px 圆角,信息密度明显优先于留白——这是工具,不是海报。但克制里有两处刻意的高光:品牌渐变(深蓝→紫→酒红,135°)只出现在 IP 企划的身份时刻(卡片墙封面、空态徽标),像工作室里唯一一件永久陈列;单色画布上,工作灯蓝只照运行中的节点,选中的卡由白描边认领——「谁是谁」靠标题与内容辨认,灯只照正在干活的卡。

**Key Characteristics:**

- 中性炭黑纯平底 + 点阵,`color-scheme: dark`;纯白解禁但限定用途——只用于文字、主操作面、选中描边、焦点环,不作大面积底色(95 号票)
- 深色玻璃面板 + 白系透明 hairline 描边,平面靠描边不靠阴影;浮面 `rgba(29,29,29,…)` 自 95 号票起比节点卡 `rgba(23,23,23,0.92)` 亮。浮层壳一律有 1px 白系外缘,「无边框」只指生成对话框面板内的控件(见「生成对话框」签名组件段)
- **单色节点卡(89 号票立,95 号票修订)**:全画布一种深色卡面 + 白系描边档位;白 = 选中,工作灯蓝 = 运行中,失败绯 = 失败——选中与运行从此可分辨(类型色板保留在组框调板、composer 元素小标等非节点卡面)
- 高密度小字(11–13px)、600 字重层级、系统中文字体栈零加载;品牌时刻另有一支自托管 Latin 展示字(见 Typography)
- 阴影只给真正浮起的层(灯箱/侧滑/编辑层),浮起即模态
- 8px 圆角为骨、999px 胶囊为饰,圆而不泡

## Colors

调色板是中性炭黑:近黑的底、中性灰阶的文字、白是主操作与选中,工作灯蓝只在运行时亮,外加一套各司其职的信号色与类型色。95 号票起全站没有蓝调的底色与蓝灰的文字——蓝只剩三种身份:运行态的工作灯、功能色、品牌色。所有色值都为深底调过,没有从浅色主题移植的痕迹。

### Primary

- **主操作白 Primary** (#ffffff 底 + #111214 字,hover #e2e2e2;token `--primary` / `--primary-ink` / `--primary-hover`):发送、生成、保存、批准应用一类主按钮的配色,也是全图唯一允许的纯白实底;参考序号徽章、挑选器计数圆、参数面板分段选中与复选框/滑杆的 `accent-color` 同取这支白
- **选中白** (`--line-selected` rgba(255,255,255,.72) 描边 + `--halo-selected` rgba(255,255,255,.18) 外晕):节点选中、连线起点高亮(描边与外晕同节点选中态,取同一对 token)、连线预览的线与指针圆点(只取描边档)、选中边、端口与输入件焦点描边——选中不占蓝。另有两条独立的白 token:键盘焦点环 `--focus-ring`、主按钮悬停光晕 `--glow-primary`(见 Buttons)
- **工作灯蓝 Accent** (#7aa2f7):只在干活时亮——运行中节点的描边与呼吸 pill、顶栏在途任务数、生成记录里排队/运行中的状态字。它是深夜工作室的工作灯:亮,但只照正在干活的卡。它自 95 号票起不再是全局交互色,焦点环、按钮、连线起点、链接一律白系。登记在册的唯一例外:右键菜单的 `.tone-accent`(Agent 条目,13 tone 之一)仍建在这支 token 上——那是类型色,去留待用户另定

### Secondary

- **企划渐变** (#243b8f → #57348a → #8a2f5c,135° 线性):IP 企划的身份色,只用于 IP 封面、IP 卡片墙空态徽标、IP 详情页头图。这是品牌色,不是功能色,不许挪作按钮或状态。

### Tertiary(信号色 / 组框与元素语义色)

节点卡自 89 号票起单色化,不再以颜色表身份;类型色板 token 保留,继续值班于组框调板(72 号票,用户可选)、composer 元素类型小标等非节点卡面:

- **工作灯蓝 Accent** (#7aa2f7):运行态专用——运行中节点描边与呼吸 pill(89 号票:运行态从类型色亮起改归工作灯)、顶栏在途任务数、生成记录排队/运行中的状态字;另在右键菜单 13 tone 里作 Agent 条目的类型色
- **信号绿** (#4ade80):任务成功 + 连线合法目标
- **琥珀黄** (#facc15):部署中/契约提示一类弱警示(VoiceNode 部署徽章、Panorama 比例提示、composer 目录禁态与参考契约小字)
- **设定青** (#2dd4bf):composer 元素类型小标(元素 chip、@ 列表类型注记、设定图类型选中)
- **寂静金** (#d3b571):视频素材标签与声纹克隆提示的识别色——低饱和,不与琥珀警报混用(剧本节点卡身份自 89 号票退役)
- **失败绯** (#ff8f8f):错误文案、失败状态、驳回徽章(Character/Voice 的 rejected 也归此,两支红的混淆就此清掉)
- **警报红** (#f87171):只作类型色板成员存留——组框八色调板之一、右键菜单 13 tone 之一(关卡与「同曲换词」条目的类型色);节点卡身份自 89 号票退役,不再与失败绯抢语义,关卡卡自己的告警走失败绯
- **雾靛 / 罗兰紫 / 夜樱粉 / 暮橙 / 晴空蓝**(#a5b4fc / #a78bfa / #f472b6 / #fb923c / #38bdf8):原分析/音频/预演台/分镜/分镜稿节点身份色,89 号票自节点卡退役。其中雾靛的 token(`--indigo-soft`)只长在蓝底 chip 与品牌角光上,95 号票随去蓝一并退役;其余四支 token 保留待他面复用

### Neutral

- **底与浮面**:bg-deep #0f0f0f(画布与应用底,纯平)、bg-navy #1d1d1d(浮面壳的底色——右键菜单、帮助浮层、工具岛与视图胶囊条;旧名沿用)、bg-layer #141414(全屏编辑层工作台底,比浮面沉一级)。86 号票的径向天光与左下微光 95 号票退役;细噪(--noise-tile,全站唯一 effect,永不动画)只出现在两支品牌 band——IP masthead 与 IP 详情 ip-head(暗页内缩亮带:白 wash 角光 + 企划紫角光 + 细噪 + hairline),每页至多一支。登录页 ground 的 halo(标后光晕)保留,三层径向自 95 号票起是白 wash。
- **卡面玻璃** surface-card rgba(23, 23, 23, 0.92):节点卡面
- **面板玻璃** surface-panel rgba(29, 29, 29, 0.92):浮面、控件、小地图、端口圆点
- **提亮面** surface-raised rgba(34, 34, 34):hover 反馈与浮起小件(控件 hover、chip 删除钮、灯箱按钮)——比面板亮半档的「被照到」
- **正文字** #ffffff / 亮字 #f0f0f0:主内容文字。名字与明度相反——「亮字」比「正文字」略暗:95 号票正文取了纯白,亮字停在略暗的一档;token 名不改,别照字面取用
- **次级字** #a0a0a0 / 弱字 #8a8a8a / 极弱字 #7d7d7d:标签、说明、禁用态文字;对浮面 #1d1d1d 的对比度约 6.5 : 4.9 : 4.1
- **失败绯** #ff8f8f:错误文案、失败状态、「素材不可用」占位(警报红 #f87171 是类型色板成员,别混)
- **安静信息字**:价格预估、已保存态、右键菜单一级入口这类「是信息,不是警报」的文字,以及中性容器动作,自 95 号票起一律次级字色 #a0a0a0(原预估灰蓝 #9fb3d9 是蓝调,随去蓝退役);容器底取白 wash

### Named Rules

**The 只在值班时亮规则。** 颜色只承载语义:类型身份、状态、交互。不允许无语义的装饰色;想加一点颜色时,先回答它替用户省了哪次辨认。

**The 成本不惊扰规则。** 价格预估永远用次级字色(#a0a0a0)小字,失败绯(#ff8f8f)只留给失败。钱要可见,但不必看起来像出错。

## Typography

**Display Font:** 系统中文栈——'PingFang SC' / 'Hiragino Sans GB' / 'Microsoft YaHei' / system-ui
**Body Font:** 同上(界面单一字体栈,零加载成本,桌面版与浏览器渲染一致)
**Brand Display Font(86 号票增补):** 'Instrument Sans'(可变字 wdth+wght,自托管 woff2 latin 子集,`--font-display`)——只用于品牌时刻:登录页字标、IP 列表 masthead kicker;500 字重、-2.8% 字距、96% stretch,中文不落web字体
**Label/Mono Font(86 号票增补):** 'DM Mono'(自托管 400/500,`--font-mono`)——点缀用:登录页拼贴的参数 pill、mono 数字时刻;界面正文与代码不换栈

**Character:** 务实的工具字体姿态——不追字体的表现力,靠字号与字重做层级。中文界面在 11–13px 的小字号下依然清晰,是整个高密度布局成立的前提。品牌展示字只在品牌时刻点亮,不进入任何工具面。

### Hierarchy

- **Display**(700,clamp(28px, 4vw, 42px),1.2):只出现在 IP 企划的身份时刻——卡片墙标题、空态徽标、详情页头。画布里没有 display 字;画布里唯一超过 Title 档的界面字是下面这档问候标题。
- **Greeting 问候标题**(700,26px,1.25,居中,正文字色;`--fs-greeting`):只出现在助手面板新会话首屏——大标题取桌宠配置的「问候语」,未配置兜底「一起来创作点什么?」。它上方固定一行「Hi,{登录用户名}!」(14px 次级字色,`--fs-greeting-hi`),下方一行 13px 弱字的能力说明。
- **Title**(600,15px,1.4):面板标题、节点卡标题、对话框标题。
- **Body**(400,13px,1.5):节点卡正文、对话框表单、说明文案。节点卡基准字号即 13px。
- **Label**(600,12px,1.4):全站最常用的层级——字段标签、按钮、chip、表头。121 处 12px + 64 处 600 字重的用量重心在这里。
- **Micro**(400,11px,1.4):占位提示、辅助注脚、徽章内的次级信息。

### Named Rules

**The 600 就够规则。** 层级靠 600 对 400 的对比建立,700 只留给 Display、问候标题与主按钮字符。不引入更多字重档位。

**The 深夜小字规则。** 界面文字 11–15px(字阶 token:--fs-micro 11 / --fs-label 12 / --fs-body 13 / --fs-title 15,另有两档问候专用 --fs-greeting 26 / --fs-greeting-hi 14),15px 是上限(Title 档);超过它的只有两处——IP 身份时刻的 Display,与助手面板新会话首屏的问候标题(26px,全应用仅此一处)。这套小字是 **1920×1080 设计基准下的密度承诺**——大屏的价值是同屏信息量而非字更大。这不是缩小的理由,是密度的承诺。

## Layout

画布即桌面:全视口工作区,纯平炭黑底与点阵直接可见,节点浮在其上。没有页面网格——空间组织单位是节点与视口。

- **节点宽度按类型定宽**:视频 220px、Agent/分析/角色/图片 260–280px、音频 300px、预演台/分镜/分镜稿/关卡/音色 340px;高度随内容。新节点落位分两路:画布右键菜单添加的落右键点;工具岛「+」添加、素材库/生成记录插入与上传落当前视口中心(级联偏移)。
- **画布 chrome 的落位**:工具岛贴画布区左缘垂直居中,视图胶囊条在左下角,小地图(开着时)浮在胶囊条正上方——几何的单一事实源是 `viewDock.ts`,组件用 `:style` 绑常量,CSS 里不写第二份;生成对话框的夹取也按同一组常量避让这两件浮面。
- **列表视图(97 号票)**:盖住整个画布区的整页只读覆盖层,顶栏与横幅列保留,由顶栏「画布 / 列表」分段切入(见「列表视图」段)
- **密度**:节点内边距 10px 12px,卡片间距靠画布自由摆放;侧滑面板与对话框内的表单行距用 spacing md(12px)。
- **面板宽度族**:右侧滑面板(素材库/生成记录/Agent 历史/素材挑选)一律 `--w-panel` 380px,角色抽屉最宽 `--w-drawer` 400px;生成对话框 560px、IP 页对话框 440/520px 不属侧滑族。
- **浮层系**:生成对话框贴选中节点悬浮(560px 宽,不贴边、不全高,控件浮影);素材 / 生成记录 / Agent 历史 / 素材挑选 / 助手面板是右侧滑面板(全高贴右缘、侧滑影、从右滑入);灯箱、全景查看层与四个编辑层(预演台 / 分镜 / 分镜稿 / 剧本)是全屏 Teleport 浮层——`fixed` 铺满全视口、连顶栏一起盖住(灯箱带全屏浮层影,全景查看层与编辑层整幅铺满、不投影);右键菜单与帮助浮层是 Teleport 到 body 的临时浮层(带对话框影);列表视图是画布区内的整页覆盖层(不 Teleport、顶栏保留)。浮层不一律全高贴边,也不一律带影——阴影只跟着模态走(见 Elevation)
- **响应式与分辨率基准**:桌面浏览器是唯一目标形态(移动端明确不支持),无断点系统。**1920×1080 为设计基准,1440×900 为最低可用档;低于最低可用不做任何兜底(破就破)**——窗口缩放由画布缩放(滚轮/pinch)承担,不做布局重排。桌面壳(Wails)画布主窗最小窗同步锁定 1440×900。

## Elevation & Depth

**浮起即模态**:静止的界面是平的。节点卡、面板内容、顶栏在静止时只靠 1px 白系透明描边和半透明玻璃底区分层级,不加阴影。阴影是"这一层是模态的"的信号,只出现在三种真正浮起的东西上:全屏灯箱/编辑层、侧滑面板、悬浮控件(工具岛、视图胶囊条、小地图)。深度感的日常载体是描边亮度与玻璃透明度,不是投影。

### Shadow Vocabulary

阴影词汇与 z-index 档位表以 `style.css` 的 `:root` token 为单一事实源(`--shadow-control/slide/dialog/dialog-strong/overlay/overlay-strong`;z-index 十三档 `--z-*`,新浮层先去那里领档,不许自造数值),语义注释见 token 行内注释:

- **控件浮影** (`--shadow-control`):工具岛、视图胶囊条与小地图——常驻但不属于画布平面的悬浮件(96 号票起两件浮面接了 vue-flow 缩放控件的班)
- **侧滑影** (`--shadow-slide`):右侧滑面板与角色抽屉,光源感来自左侧画布
- **对话框影** (`--shadow-dialog` / `--shadow-dialog-strong`):中浮层与对话框内弹层(@ 引用浮层、参数面板);生成对话框本体自 90 号票起弱化为单层极淡的控件浮影 `--shadow-control`(面板内控件无边框协议,壳体仍有 1px 外缘,见「生成对话框」段)
- **全屏浮层影** (`--shadow-overlay` / `--shadow-overlay-strong`):灯箱与编辑层——最重的层级用最重的影

### Named Rules

**The 浮起即模态规则。** 阴影是模态性的信号:一个元素带阴影,它就在打断用户的工作流(灯箱/编辑层/对话框/侧滑)。静止内容永不带阴影;想给卡片加影时,先问它凭什么打断用户。

**The 描边即轮廓规则。** 平面元素的轮廓一律用白系透明描边勾出,不用灰色实线、不用阴影兜底。描边只设四档(`--line-section` 0.08 分区 / `--line-control` 0.14 控件边界 / `--line-action` 0.28 可点击件 / `--line-selected` 0.72 选中;选中外晕另设 `--halo-selected` 0.18),底纹同理只设四档(`--wash-subtle/soft/fill/active`)——档位语义的单一事实源在 `style.css` 的 `:root`。

## Motion(基础过渡包)

深夜工作室不表演动效——东西只是「被灯照到」和「就位」。全套过渡统一走 58 号票立的基础过渡包(86 号票对齐 skill 节奏并增补,`style.css` `:root`),组件不得自造 duration/easing:

- **时长档**:`--dur-fast` 150ms(hover 进入/描边与底色反馈)、`--dur-out` 120ms(hover 收回)、`--dur-press` 90ms(按下)、`--dur` 180ms(灯箱遮罩淡入、toast、编辑层淡入)、`--dur-slow` 260ms(面板滑入、对话框弹入)、`--dur-image` 600ms / `--dur-image-out` 400ms(封面海报呼吸,skill 图像节奏)、`--dur-pulse` 1.4s(运行态呼吸循环)。
- **缓动三档**:`--ease` cubic-bezier(0.22, 0.61, 0.36, 1)——深夜缓出,只出不动进;`--ease-enter` cubic-bezier(0.22, 1, 0.36, 1)——入场专用 settle 曲线,普通过渡不走它;`--ease-pulse` ease-in-out——只给循环呼吸用(对称起伏,不是出入场曲线)。
- **入场语义**:滑入的从右来(translateX 24px),弹入的轻轻上浮归位(translateY 8px + scale 0.98),遮罩类只做透明度;退场不做动画(工具要快关)。
- **按钮微动效(skill 数字)**:实心主按钮 hover 上步 1px、按下回沉 scale 0.985;链接卡 lift 2px、封面 zoom 1.02–1.03;只在 `(hover: hover) and (pointer: fine)` 生效。
- **常动件必配暂停**:任何持续 >5s 的循环动画(登录页拼贴轮换)必须带暂停盘,reduced-motion 下静止显示首帧组。**桌宠缺省形象豁免**(2026-11-19 用户裁决:暂停盘压住形象观感,移除;reduced-motion 静止守卫保留)。
- **编排级动效(连线动画、入场编排)不在本体系内,另票处理。**

## Shapes

圆角语言是"圆而不泡":默认 8px(控件、按钮、输入框,全站用量最大),容器级 12px(节点卡、灯箱图框、大面板),小型浮层 10px(小地图),输入类小件 6px。胶囊 999px 专属于:连线端口圆点(24px)、chip、圆形主按钮(生成对话框发送键 36px、工具岛白圆「+」40px)——胶囊是"端口/标签/击发"的形状语义,不用于普通容器;例外只有 96 号票的两枚单轴长条悬浮壳(工具岛、视图胶囊条)与工具岛上的三枚 36px 圆形图标键,以及 97 号票的胶囊分段控件(容器是胶囊形的小控件,见对应两段)。描边一律 1px,没有 2px 边框;分割线是 rgba(255,255,255,0.08) 的 border-bottom。没有斜切、噪点、纹理——细噪只出现在 IP masthead 与 ip-head 两支品牌 band;形式语言全靠圆角档位 + 描边透明度两套刻度表达。

## Components

### Buttons

- **Shape:** 圆形主按钮两枚——生成对话框发送键 36px、工具岛白圆「+」40px(96 号票);其余主按钮 8px 圆角,只换色不改形。界面件上的次要按钮(顶栏「← IP 名」「助手」「收起桌宠」、各面板头部按钮、告警条按钮、灯箱与全景查看层动作钮)是「同底 + `--line-control` 描边」的 8px 圆角方块;工具岛三键与视图胶囊条的键是无描边图标钮(透明底 + 次级字色,hover 才显 `--wash-soft` 底,见对应两段)
- **Primary:** 白底 #ffffff(`--primary`)+ 墨字 #111214(`--primary-ink`),字重 700;hover 落 `--primary-hover` #e2e2e2。悬停光晕只有生成对话框发送键带(12px,`--glow-primary`)
- **Hover / Focus:** 次要按钮 hover 描边升 `--line-action`。焦点统一走全局 `:focus-visible`(2px `--focus-ring` 白 outline,offset 2px,只在键盘导航出现);自己压掉全局环、改用描边表焦点的输入件把描边转 `--line-selected`(自带光晕的表单另把光晕转 `--halo-selected`,见 Inputs)。白环压在白底主按钮上时,靠 offset 露出的底色隔开
- **Ghost / 次级:** 透明底(与所在面板同色)+ `--line-control` 描边 + 次级字色 #a0a0a0,hover 描边升 `--line-action`;危险操作用失败绯文字而非红底。灯箱与全景查看层的动作钮是浮面变体:底保持面板色 0.85、字取亮字 #f0f0f0,不收成透明——圆角与描边档位同款
- **Disabled:** opacity 0.4 + cursor: not-allowed,不改色

### Chips

- **Style:** 胶囊 999px,白系透明底(0.08–0.12),12px 字,可带类型色文字或小圆点;助手面板新会话首屏的建议 chip 高 36px。例外:带缩略图的附件 chip(Agent 节点的 `.media-chip`、全景节点的参考图 chip)用 8px——拍成胶囊会把里面的方图衬得很怪
- **State:** 选中态描边转白系 `--line-action` 或类型色;面板里的筛选与选中态同取 `--wash-active` 底 + `--line-action` 描边;参考条 chip 点击接灯箱预览

### Cards / Containers

- **Corner Style:** 12px(节点卡)、10px(小地图)
- **Background:** surface-card rgba(23, 23, 23, 0.92)——0.92 的不透明度保住画布内容的隐约透底,又不让背景点阵干扰正文
- **Shadow Strategy:** 静止无影(见 Elevation)
- **Border:** 1px 白系描边——节点卡 `--line-control`(0.14 档),中性容器按语义取分区档或控件边界档;hover 升 `--line-action`,节点选中升 `--line-selected`
- **Internal Padding:** 10px 12px(节点卡);面板内容 12–16px

### Inputs / Fields

- **Style:** 深底(surface 同族)+ 1px 白系描边(0.12–0.16 档)+ 8px 圆角,13px 字
- **Focus:** 自己压掉全局环、改用描边表焦点的输入件把描边转 `--line-selected`,没写焦点规则的靠全局 `:focus-visible` 白环兜底;3px `--halo-selected` 外晕只在自带光晕的三处表单(登录、角色抽屉、IP 页);全屏编辑层里的字段照旧取该层的类型色
- **Error / Disabled:** 错误文案用失败绯 #ff8f8f 12px 列在字段下方;禁用 opacity 0.4

### Navigation

- **创建与面板入口:** 工具岛(96 号票,见下)与画布右键上下文菜单(76/77 号票)两个入口并存,弹的是同一份四分区菜单——一级分区入口「创作 / 规划 / 组织 / 面板」是中性件(白 wash 底 + 次级字色),hover 展开二级条目。这不是恢复 76 号票退役的通栏底部工具栏:「工具栏」一词只指那一条,左缘的工具岛与左下的视图胶囊条都不叫工具栏
- **侧滑面板:** 右侧全高滑入,面板玻璃底 + 侧滑影,头部 15px/600 标题 + 分割线
- **端口圆点:** 24px 胶囊,面板玻璃底 + 0.28 白描边,悬浮在节点左右边缘外半枚;hover 描边升 `--line-selected`、文字转白

### 工具岛(96 号票)

画布左缘垂直居中的竖向常驻胶囊,是创建与面板的常驻入口;与画布右键菜单并存,「助手」「收起桌宠」入口留在顶栏,不上岛。

- **落位与几何:** 距画布区左缘 14px、宽 56px,垂直居中,常驻不可收起;数值取自 `viewDock.ts`(`TOOL_RAIL_LEFT` / `TOOL_RAIL_WIDTH`),组件用 `:style` 绑定
- **自上而下:** ① 白圆「+」(40px,主操作白 `--primary` 底 + `--primary-ink` 号,全岛唯一的主操作;带主按钮微动效——hover 上步 1px、按下回沉 0.985,时长 `--dur-fast` / `--dur-press`,只在真指针环境生效)② 素材库 ③ 生成记录 ④ 上传(36px 圆形图标键,`--text-secondary` 色、透明底,hover 显 `--wash-soft` 底 + `--text-primary`)
- **「+」:** 弹出与右键菜单同体的四分区菜单(创作 / 规划 / 组织 / 面板)。菜单开在岛的右侧、与「+」纵向对齐(左上角距「+」右缘 16px,即离岛 8px);贴边翻转、Esc、点外关闭、画框模式进行中不弹,与右键入口走同一个开菜单函数。自工具岛添加的节点没有右键坐标,落当前视口中心(级联偏移)
- **三键:** toggle 语义,与右键菜单「面板」段共用同一批处理函数(右缘面板互斥照旧),不做开启态标记;上传直接唤起画布视图里的隐藏 file input,上传进行中上传键禁用(原生 `disabled`,与右键菜单「上传」条目读同一个状态)
- **壳与层级:** 浮面填充 `--bg-navy` + 1px `--line-control` 外缘 + 胶囊圆角 + 控件浮影;z 领 `--z-canvas-float`——高于桌宠(7)与画布内容,低于右键菜单(40)、编辑层、帮助浮层与灯箱;与生成对话框同档,模板源序在对话框之前(对话框在上)。加载遮罩在时不渲染
- **图标:** 仓库自绘的内联图标集(`CanvasIcons.vue`:24 画布、1.5px 描边、`currentColor`、不填充),零 npm 依赖;悬停用原生 `title`,全部是原生 `<button type="button">` + `aria-label`,焦点走全局 `:focus-visible`

### 视图胶囊条(96 号票)

画布左下角的悬浮胶囊,装视图导航。不叫「工具条」,免与退役的底部工具栏混淆。

- **落位与几何:** 距画布区左缘 14px、距底缘 14px、高 38px,单条胶囊,一道细竖线(`--line-section`)分两段;数值取自 `viewDock.ts`(`VIEW_DOCK_LEFT` / `VIEW_DOCK_BOTTOM` / `VIEW_DOCK_HEIGHT`)
- **第一段(视图):** 回全景 · 缩小 · 缩放滑杆 · 放大,后随百分比读数。回全景与快捷键 F 共用同一套参数(padding 0.2、maxZoom 1.2、250ms);缩小 / 放大是 vue-flow 的固定步进(÷1.2 / ×1.2,以视口中心为锚)。滑杆域 20%–200% 就是画布缩放上下限(`<VueFlow>` 的 min/max-zoom 与滑杆两端同源于 `viewDock.ts` 的 `ZOOM_MIN` / `ZOOM_MAX`),拖动即时缩放、以视口中心为锚、不带过渡;读数与滑块位置同由 `zoomToSlider(zoom)` 换算,永远一致。滑杆是原生 `<input type="range">` + `accent-color: var(--primary)`;它是指针件,`pointerup` 后主动让出焦点(否则键盘守卫把它算作「正在输入」,F / ? / ⌘Z 会一直失效)
- **第二段:** 小地图开关(全条唯一带按下态的键,`aria-pressed` 驱动 `--wash-active` 底)· 帮助「?」
- **小地图:** 默认收起;开关状态存浏览器本地、跟人不跟画布(键 `infinitechance.canvas.minimap.open`,坏值回落收起)。开着时浮在胶囊条正上方——左缘与胶囊条齐平(14px),底缘 = 胶囊条上缘 + 12px(浮面间距 `CANVAS_FLOAT_GAP`,与生成对话框的避让间距是同一个常量;距画布区底缘 64px);可拖、可缩放不变;12 色节点配色仍是 38 号票的语义色,中性化另定
- **随之上场的让位:** 右下角 vue-flow 缩放控件(放大 / 缩小 / 回全景)并入本条,「交互锁」退役不另找入口,`@vue-flow/controls` 依赖随之摘除;左下快捷键提示条退役,画布区高度自然长回(键位速查与「+ 号连线」的说明在帮助浮层);桌宠留在右下,不再被压
- **壳与层级:** 与工具岛同族——浮面填充 + 1px `--line-control` 外缘 + 胶囊圆角 + 控件浮影,`--z-canvas-float` 档;键是 28px 的 8px 圆角图标钮;加载遮罩在时同样不渲染
- **生成对话框的避让:** 对话框贴选中节点时的夹取为这两件浮面预留空间——左界 = 工具岛右缘 + 12px,下界 = 胶囊条上缘 + 12px(都是 `CANVAS_FLOAT_GAP`,与小地图到胶囊条的距离同一个常量),宽度不变(560)只限位移范围;1440×900 的最低可用档下,选中贴左缘或贴底的节点,对话框都不压到它们

### 列表视图(97 号票)

同一张画布的另一种看法:顶栏「画布 / 列表」分段切入的整页只读覆盖层,把画布上全部内容节点(分组框不列)按图内数组倒序排成卡片网格,顶部一行类型胶囊筛选。与「生成记录」的分工:列表看**画布上有什么**(节点),生成记录看**跑过什么任务**。

- **落位:** 盖住画布区,顶栏与横幅列保留。不 Teleport——覆盖层(`components/editor/CanvasListView.vue`)是画布区容器(`.canvas-wrap`,`position: relative`)里与 `<VueFlow>` 同级的绝对定位层,`inset: 0`、自身纵向滚动、画布底色 `--bg-deep`、淡入同全屏编辑层。画布不卸载、不改尺寸与显示,来回切换视口原样留着(藏成 `display: none` 会让画布的视口 helper 失效)。覆盖层要等加载成功才渲染——加载途中(它盖得住加载遮罩,会拿还没到的空节点数组闪一下空态)、加载失败与画布缺失(节点数组同样是空的,照常渲染等于把失败说成「画布上还没有节点」;错误由横幅列照常报)三态都不出;切到「列表」时视图状态照常置位,重试成功后覆盖层自己出现
- **层级:** z 领 `--z-editor-layer`(90,编辑层档)——在右键菜单(40)与画布浮面之上,在帮助浮层(95)、灯箱(100)与轻提示(120)之下;「?」照常可叠开
- **顶栏:** 分段控件紧跟画布名,改名态照常可用——改名表单不撑满剩余宽度,宽度就是内容宽(输入框 320px + 间距 + 两个按钮的自然宽,不写死数字),两个按钮不换行、不压缩,分段控件紧跟表单而不是被推到右侧;顶栏过窄时只有输入框收缩,顶栏上其余各件不缩。列表视图下右侧只留保存状态(「助手」「收起桌宠」与在途任务数不渲染),右对齐的支点在常驻的 `.topbar-right` 包裹元素上而不在「助手」按钮上
- **卡片:** 浮面填充(surface-panel 0.92)+ 1px `--line-control` 外缘 + 12px 圆角,静止无影;hover 描边升 `--line-action` 并抬 2px(真指针环境)。缩略位 16:9 裁切——图片与全景走 `thumbnail.ts` 缩略回落链,视频取首帧(`<video …#t=0.1 preload="metadata">`),其余类型落类型占位,素材彻底不可用落「素材不可用」;下方是类型标签与标题或提示词首行(两行截断)。状态角标浮在缩略位右上角:在途 = 工作灯蓝,取全局运行态胶囊 `.run-pill`(节点卡运行 pill 同一份配方,只在底色层叠一层深色胶囊——角标压在缩略图上,纯透明衬底压不住亮图);失败 = 失败绯(`--danger`),是列表自己的变体。只在在途与失败时出现——95 号票「运行态」里节点运行态的同款呈现
- **网格与筛选:** 列宽不小于约 200px、间距 12px,行满自动换行,整页滚动;类型胶囊「全部 / 图片 / 视频 / 音频 / 其他」(「其他」= 除图片、视频、音频外的全部类型),筛选只活在本次列表会话内
- **两种空态:** 空画布 = 一句话「画布上还没有节点」+ 主操作「回画布」;筛选后为空 = 带筛选名的轻量说明,胶囊保留
- **只读边界:** 点卡片 = 切回画布、选中并居中该节点(与生成记录「定位」同一个函数);Esc、点「画布」段、空画布的「回画布」都回画布。不提供新建、删除、编辑、下载、重试、多选、拖拽;列表视图下作用于画布的键(Backspace / ⌘Z / ⌘Y / ⌘G / F)一概让位,被盖住的画布置 `inert`,Tab 走不进看不见的节点。视图状态不记,每次进画布默认「画布」
- **藏而不关:** 列表视图下工具岛、视图胶囊条、小地图、桌宠、生成对话框与右缘面板(素材 / 生成记录 / 助手 / Agent 历史 / 素材挑选链)都不可见,各自的开关态原样保留,回画布即恢复。挂法分两种:没有在途状态的(前五件,加素材 / 生成记录 / Agent 历史面板)不渲染;**有在途状态的保留挂载、只隐藏**——助手面板叠 `v-show`(输入草稿、在途流与「先询问我」待确认卡都住在组件里;面板挂载即续会话,卸载重挂会丢草稿并再走一遍会话恢复),素材挑选链整条包在一层 `v-show` 里(多选的勾选集住在挑选器组件内存里,卸载即散)。`display: none` 下不可聚焦、不拦截点击;回画布时这两件会重放一次滑入(`panel-in`)。进列表时只取消画布区里的瞬态(右键菜单 / 连线态 / 画框态 / 对话框参数面板)
- **Esc 次序:** 灯箱 → 右键菜单 → 帮助 → 列表视图(先取消顶栏改名态,再回画布)→ 面板,一次按键只做一件事。灯箱与全屏编辑层 fixed 铺满全视口、连顶栏一起盖住,与列表视图无法并存,不加守卫

### 胶囊分段控件(97 号票)

全站第一个「胶囊分段」控件(`components/editor/CanvasSegmented.vue`):一排互斥选项里选一个,容器自带底色、内部高亮一段。顶栏「画布 / 列表」与列表视图的类型胶囊共用。

- **质感:** 容器 = 输入面底色(surface-raised 0.92,比浮面亮半档的「被照到」)+ 1px `--line-control` 外缘 + 胶囊圆角,内嵌 3px 让选中段与外缘之间留一圈容器色。未选段透明底 + 次级字色,hover 才提亮一档(`--wash-soft`);选中段提亮一档(`--wash-active`)+ 白字(`--text-primary`),既悬停又选中时选中态说话。不做白底实心——白底只留给主操作
- **形态:** 段是原生 `<button type="button">`,12px / 600 字、`4px 12px` 内边距;容器 `role="group"` 并转交无障碍名称,选中态走 `aria-pressed`——不取 tablist,分段切的是筛选或视图,没有配套的 tabpanel。Tab 逐段可达、Enter / 空格触发,焦点环走全局 `:focus-visible`,不另写键盘处理
- **接线:** 纯展示 + 上抛型——`options` / `modelValue` 两个 prop 与 `update:modelValue` 一个 emit,选中值住调用方(v-model),自身无状态;值类型走泛型,调用方的字符串联合原样往返

### 节点卡(签名组件)

13 种节点共享同一卡面骨架,89 号票起样式收编为 `style.css` 全局共享段(「One card style」落地):surface-card 玻璃底、12px 圆角、10px 12px 内边距、13px 基准字号、`--line-control` 白系描边,组件 scoped 只留宽度与独有内部件。**单色画布协议**:静止 0.14 档;hover 升 0.28 档(skill「指针必答」,真指针环境才生效);选中 = 白描边(`--line-selected` 0.72)+ 2px 白晕(`--halo-selected` 0.18);运行中 = 工作灯蓝 0.85 + 工作灯蓝胶囊 pill 呼吸(全局共享配方 `.run-pill`,`pulse` 取 `--dur-pulse` / `--ease-pulse`,reduced-motion 下静止)——选中与运行自此可分辨(95 号票);排队 = 虚线描边;失败 = 失败绯 0.6 + 失败绯文案。标题统一亮字 600,无类型色、无灯牌点——「谁是谁」靠标题与内容辨认;类型定宽(220–380px)与连线三态(起点白系选中档 / 合法目标信号绿 / 非法目标降透明 + 灰阶 + 虚线)不变。媒体族四节点(Image/Video/Panorama/Audio,根类含 `media`)的占位/失败/重试/运行 pill 共享件也收在全局段,以 `.node.media` 限命名空间;运行 pill 的胶囊配方另以全局类 `.run-pill` 开放给节点卡之外(列表卡的状态角标取同一份),运行中的呼吸只有一条全局规则——媒体族、分析节点的「分析中…」与 `.run-pill` 都走它,`.node.media` 之外不复用其余共享件。组框(72 号票)仍以八色调板区分多个组——那是功能色,不是节点身份色。**卡内嵌控件自 90 号票起同走填充代描边协议**(与生成对话框对齐):模型下拉与复制/分析/反推/取消等内联按钮 = wash-soft 填充零描边、hover 提亮 wash-active;提示词区(MediaPrompt)与分析报告文本块 = wash-subtle 弱底零描边(composer textarea 已收编容器底色,卡内件仍 wash-subtle);表单 `.field`/输入框去描边,焦点靠全局 focus-visible 白色轮廓;例外是角色卡绑定下拉与关卡卡字段——它们保留 1px `--line-control` 描边,只换焦点色。不在其列:占位虚线与任务态描边(卡面骨架语义)、浮层族(技能浮层/@ 引用)、91 号票与 AssistantPanel 逐字归一的共享族(chip/media-chip/tool)、琥珀/绯红语义提示描边。

### 生成对话框(签名组件,90 号票面板内无边框协议)

生成对话框的「无边框」自 95 号票起收窄到**面板内控件**:壳体带 1px `--line-control` 外缘(浮层壳一律有外缘),近实面板填充(surface-panel @0.98)与单层极淡的控件浮影照旧(悬浮层贴着密集线稿,一点断开还是要留);90 号票**收编退役**的底部 hairline 分组(`.composer-foot` 描边 + 参数栏)不回来,对话框内部无分割线。内部控件同语言:wash 填充代描边(设定图 chips 等交互件;vref 角色下拉、玩法下拉、meta 行的模型下拉与参数摘要按钮以及 textarea 进一步**收编容器底色**——transparent 静默融合,hover 才显常色 wash-soft,参数摘要按钮右缘带模型下拉同款下拉箭头),语义色描边例外保留(目录禁态的琥珀警示);对话框内的浮层分层待遇分档:@ 引用浮层与技能浮层不属于本协议,白系 `--line-action` 细描边 + 对话框影以与面板本体分层;参数面板同样带 1px `--line-control` 外缘 + 对话框影,面板内的分段与比例控件照旧无边框。结构三段:顶部动作行(@ 引用 / + 上传 / 库 图标钮聚左、展开 toggle 居右)→ 大留白输入区(textarea 常规 120 / 展开 240 两档,resize 手柄移除,宽恒 560px)→ 底部 meta 行(模型带价下拉 · 参数摘要按钮 · ¥ 成本胶囊 · 圆形发送键——主操作白底);参数收纳进弹出面板——分段 chips 族(选中实心主操作白)+ 比例网格带形状预览(图片左列竖块、视频网格 tile 两形态),时长 = 自动 chip + 滑杆 + 数字输入。贴节点的夹取(`useComposerPlacement`)自 96 号票起为工具岛与视图胶囊条预留避让区(宽度不变,只限位移范围,见「视图胶囊条」)。

### IP 企划面(签名时刻)

IP 卡片墙与详情页是全站唯一允许"海报感"的地方:企划渐变(#243b8f → #57348a → #8a2f5c,135°)铺封面与空态徽标,Display 档大字(28–42px)在此出现。86 号票升级:masthead 升 band 面板(暗页内缩亮带:白 wash 角光 ×2 + 企划紫角光 + 细噪 + hairline——95 号票去蓝,原 accent / 雾靛角光改白 wash),kicker 用品牌展示字(Instrument Sans 大写字距),h1 下一条 64px 企划渐变 bar——渐变的品牌笔触收束成一条线,不再漫漶。空态给画面:hairline 迷你画布(三枚类型色节点 + 虚线连线),替代纯文字。离开 IP 身份时刻,渐变与大字都不该再出现。87 号票补详情页:ip-head 升本页唯一一支 band(配方同 masthead),kicker + 64px 渐变 bar 照用;封面升 320px 框内大海报,hover 呼吸 600/400;画布区双列网格卡(lift 2px + 描边升档,hover 无影)、空态沿用迷你画布;时间戳 meta 用 DM Mono 点缀(mono 数字时刻);band 一次性入场(520ms `--ease-enter`),reduced-motion 静止。

### 登录面(品牌门面,86 号票)

登录/初始化共用 triptych 外壳(deal.mjs software 产):左 headline 列(字标 Instrument Sans 逐行出罩入场 + 中文宽字距行 + 一句 claim)、中作品拼贴(两组件 2.8s 交叉淡化轮换,件 = 画布自家节点卡缩微景:白系 line-control 描边 + 端口圆点 + glass 高光(89 号票起节点卡无类型色描边,拼贴同步),件内零动画;暂停盘 32px 右下常驻)、右表单列(平板玻璃面板,主按钮是主操作白底墨字)。ground = halo(标后光晕,三层白 wash 径向)。拼贴是页面唯一常动物,「show the real thing」——展示的永远是画布自己的 UI 语汇,不放虚构插画。

## Do's and Don'ts

### Do:

- **Do** 把纯白留给文字、主操作面、选中描边与焦点环;表达「可交互」用白系描边档位,不借工作灯蓝
- **Do** 白色一律取 token,不在 `:root` 之外写白字面量(`#fff` / `rgba(255,255,255,…)`):先在现有档位里取视觉最近的一档,确实没有对应档位的才在 `:root` 新增语义明确的 token
- **Do** 用白系透明描边勾轮廓:分区 rgba(255,255,255,0.08)、控件 0.12–0.16、可点击件 0.28
- **Do** 新节点复用 style.css 节点共享骨架段:scoped 只声明宽度与独有内部件,任务态走 `data-task`,不为卡面挑新身份色(89 号票)
- **Do** 把阴影留给灯箱、编辑层、侧滑面板与悬浮控件;普通卡片保持平面
- **Do** 价格与用量信息用次级字色 #a0a0a0 的 12px 小字,安静可见
- **Do** 焦点指示统一交给全局 `:focus-visible`(2px 白,offset 2px),组件不再自写 focus 样式
- **Do** 状态可辨不只靠透明度:非法连线目标 = 降透明 + 灰阶 + 虚线描边三管齐下

### Don't:

- **Don't** 使用无语义的装饰色;每种颜色必须能回答"它替用户省了哪次辨认"
- **Don't** 给节点卡引入类型身份色:画布 chrome 单色,颜色只留状态语义(选中 = 白,运行 = 工作灯蓝,失败 = 失败绯);组框调板与 composer 元素小标是仅有的例外(89 号票)
- **Don't** 给生成对话框的面板内控件加回描边或内部分割线:面板内控件靠填充代描边,投影只用控件浮影单层(90 号票);壳体与参数面板的 1px 外缘是规定动作(95 号票),对话框内浮层与语义警示(目录禁态琥珀)也不在此列
- **Don't** 把企划渐变(#243b8f→#57348a→#8a2f5c)用于按钮、状态或 IP 时刻之外的任何地方
- **Don't** 在静止卡片上加阴影,或用阴影替代描边做层级
- **Don't** 混用两支红:失败绯 #ff8f8f 是错误/失败/驳回,警报红 #f87171 只作类型色板成员存留(组框调色板、右键菜单 tone),不再是节点卡身份色(89 号票)
- **Don't** 在界面字上引入 webfont 或在 15px 以上再加界面字级(唯一例外:助手面板新会话首屏的问候标题 26px,95 号票);字重只用 400/600/700 三档(86 号票修订:品牌时刻的 Latin 展示字 'Instrument Sans' 与点缀 mono 'DM Mono' 例外——自托管、latin 子集、永不进入工具面正文字)
- **Don't** 使用纯黑(#000),或把纯白(#fff)用作大面积底色:纯白自 95 号票解禁,只限文字、主操作面、选中描边、焦点环;底与面保持中性炭黑,「深底与浅字都在蓝调色域内」的旧约束随之作废
- **Don't** 给 hover 中的卡片加阴影:lift 2px + 描边升档就是悬浮反馈的全部,阴影仍只属于模态(浮起即模态不因 hover 破例,86 号票裁定)
- **Don't** 让常动的东西没有暂停盘,或在 reduced-motion 下不停(86 号票增补;桌宠缺省形象豁免暂停盘,2026-11-19 用户裁决)
