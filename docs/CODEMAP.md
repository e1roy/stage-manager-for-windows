# 代码地图

给要改这个仓库的人（和 agent）看的导航。分工是这样：

- 根目录 `AGENTS.md`：不能违反的规则、常用命令、当前已知问题。
- 本文件：某个行为在哪、改一处要跟着改哪些、调试和测试从哪下手。
- `stage_mgr_go/README.md`：产品是什么、怎么构建、怎么安全地跑起来。

三份都只描述 `stage_mgr_go/`。仓库里其他文件（`start-stage-manager.bat`、`docs/screenshot.png`）是辅助。

## 分层与依赖

```
main.go                     MyGo 生命周期、单实例、--quit / --debug-hang、数据目录
  │
internal/app                应用本体，全部状态只在 MyGo 主线程
  ├─ internal/stage         纯规则：每台显示器上哪些应用在舞台、侧边栏怎么分组排序（不认识 HWND）
  ├─ internal/settings      设置的读取、归一化、原子保存
  ├─ internal/i18n          四种语言的文字表
  ├─ internal/catalog       枚举窗口 → 归到应用（含 UWP 宿主）、应用名
  ├─ internal/parking       停放 / 放回窗口 + 崩溃恢复日志（原子写入；退出时先 `Close` 拒绝再停放）
  ├─ internal/update        读 main 分支 .version 的最新版本、比较版本、解析系统代理（只读，不下载安装）
  └─ internal/winapi        Win32 薄封装（syscall）：窗口、显示器、钩子、AppBar、静帧、DWM
```

依赖只能从上往下：

| 层 | 可以做 | 不可以做 |
| --- | --- | --- |
| `winapi` | 直接调 Win32、持有句柄 | 持有应用状态、知道舞台或卡片 |
| `catalog` / `parking` | 用 `winapi`，认识窗口 | 知道舞台、卡片、设置界面 |
| `stage` / `settings` / `i18n` / `update` | 纯逻辑，可单测 | 碰 `winapi`、碰 `HWND` |
| `app` | 组合上面全部，跑 MyGo | 把 Win32 细节散落到 UI 绘制里 |

除 MyGo 和 `golang.org/x/image` 外不引入第三方依赖，不用 cgo。Windows 专用文件带 `//go:build windows`。

## 目录

```
stage_mgr_go/
  main.go                入口；单实例锁；Ctrl+C；--quit / --debug-hang
  mygo.json              应用名、identifier、版本、图标、输出目录（build/）
  resources/             icon.png（托盘、窗口、安装包共用）
  internal/
    app/                 见下表
    winapi/              Win32 薄封装
    catalog/             窗口枚举与归属
    parking/             停放与恢复
    stage/               舞台规则（有测）
    settings/            设置（有测）
    i18n/                界面文字（有测）
    update/              读 `.version` 得到最新版本、版本比较、系统代理解析（有测）
```

## internal/app 逐文件

| 文件 | 关键符号 | 负责什么 | 改动时注意 |
| --- | --- | --- | --- |
| `app.go` | `App`、`display`、`group`、`set`、`Start`、`syncDisplays`、`refresh`、`initStage`、`applySettings`、`shutdown`、`post`/`after` | 状态中枢：显示器同步、窗口刷新、初始舞台、空闲补位、`settings` 应用 | 新状态字段加在 `App` / `display` 上，只在主线程读写；后台结果一律走 `post`/`after` |
| `events.go` | `hookEvents`、`onWinEvent`、`onForeground`、`settleForeground`、`desktopClick`、`startPolling`、`poll`、`syncWinTab`/`winTab` | WinEvent 驱动：前台跟随、点壁纸清舞台、指针轮询（浮出侧边栏、peek、触发角）、Win+Tab 概览 | 新增拍照时机要避免拍用户正在用的窗口（JetBrains 弹窗闪一下）；调试日志有 `capture [...]` |
| `switch.go` | `switchStage`/`start`（`switchStage` 包成 `switchRequest` 交给 `start`；忙时排队的也是同一个请求）、`handover`（`takeOff` / `land` / `stop` / `done`）、`switchRequest`（`commit` 改模型：带 `split` 的请求先 `Split` 再 `Switch`，同一刻完成）、`runQueued`、`ended`、`arrange`（同步 `model.Keep(AllStages)`、标出台前的 `set.staged`）、`reveal`（`AllStages` 时离场的卡片回自己的槽位，可能在可视区外，飞行前先滚到它）、`action` 常量（`actPick`…`actFront`/`actUnstage`）、`request`、`requestOverview`、`pick`（请求带 `picked`，`commit` 时记 `display.pickedAt`/`picked`）/`backWithin`/`backTo`（`AllStages` 下刚点卡片切过来的 `StagedBack` 秒内、舞台未变时，再点台前卡片要回到的上一个舞台的卡片）/`join`/`split`（台前的组拆开后最前的应用留台，其余切下去：从 `heading(d)` 里去掉它们，正在加入舞台的应用照样加入；组在切换 `commit` 时才拆，切换被丢弃或接管时舞台不会碎成几张“幽灵”卡片）/`closeApps` | 舞台切换、真实窗口交接、切换排队与打断、卡片与舞台窗口列表的动作分发 | 动画时长常量在 `flights.go`；改交接顺序先看 `handover` 的注释 |
| `motion.go` | `springFollow`/`springRetreat`/`springEmerge`/`springSink`/`springFeedback`、`spring(ω, ζ)`、`precise`、`fading`、`glide`/`glideAt`/`glideRate`、`arc`、`coast` | 所有弹簧参数（角频率 ω、阻尼比 ζ）和窗口飞行的运动模型：飞行与概览的每个窗口共用一条临界阻尼弹簧，每帧只解一次，`pose`/`velocity` 给出位置和速度，被打断时下一段从当前位置、当前速度接着走；`launch` 让静止的窗口快速起步（慢起步会显得点击迟钝），`arc` 是弧线：与 macOS 相同的固定路径，横向位置由缩放进度算出（`arcBend`），来回重合，被打断时偏离路径的部分随同一根弹簧收到 0；`fadeEase`/`fadeOver` 是一次性淡入淡出的曲线，会被指针中途打断的淡入淡出用弹簧 `fading`；`coast` 是带速度淡出的窗口自己停下的位置 | 进场可以略微回弹，离场和窗口飞行不回弹（要和真实窗口对齐）；有单测（`motion_test.go`） |
| `flights.go` | `flights`、`layer`、`flight`、`trip`/`tripPhase`/`tripNext`、`badge`、`pose`、`shade`、`ownShadow`、`around`、`flightTime`/`takeOffDelay`/`landingDelay` | 每台显示器一层的飞行层：静帧在卡片与舞台间飞行、阴影交接、拖动卡片时的让位 | 整屏动画通过 `redraw()` 驱动 MyGo 帧循环（MyGo 按显示刷新节奏要帧）；飞行层要避开被拖窗口（`hole`）；一处时序改动会牵动阴影 |
| `bridge.go` | `surface`（`mount(prepare, build)`/`drawing`/`region`/`layered`/`redraw`/`redrawRegion`/`relayoutSoon`/`laidOut`/`target`/`hovered`/`pressed`/`held`/`after`/`to`/`jump`/`settled`/`aim`/`jumpTo`/`soon`）、`region`、`hit`（`place`/`drag`/`release`/`move`/`slot`：按下后被别的卡片顶替时，原处松开算点中现在那张）、`tween`/`springStep`、`aimAt`、`grown`、`pos`/`posRect`/`fillWindow` | MyGo 1.0 的过渡层。自绘窗口分成若干区，每个区是一个读自己 tick 的 `ui.Dynamic`：`redrawRegion` 只重画一个区，`redraw` 先跑窗口的布局（`prepare`）再重画全部区，`relayoutSoon` 只跑布局（布局里改的 `ui.Animated` 目标自己会动）。`prepare` 返回布局里各区读到的东西是否变了（卡片的 key、空/非空、列表个数和高度），没变就不碰 `laid`，拖卡片时别的卡片让位不会让所有区重画；滚轮滚动也只 `relayoutSoon`。根元素只建一次、接住全部指针输入，按 `layered` 给出的区的上下顺序找各区登记的 `target`，`shift` 让目标跟着整个窗口内容平移（侧边栏滑入滑出）；`place` 让目标按动画值算位置；拖动在指针事件里调 `drag`/`release(canceled)`，卡片当帧跟手；系统收走指针（`PointerCancel`）时 `canceled` 为真，卡片回原位、不执行松手去向。按 key 的补间 `to` 是自己解的弹簧（与 MyGo 同一套参数），换目标时保留速度，ReduceMotion 时非 `NonMotion` 的直接到位。没有用这套的窗口用 `drawing` 当一个区画 | 改了窗口显示的状态要 `redraw()` 或 `redrawRegion`；区重画过程中不能直接写信号（`mygo vet` 会报），改 `ui.Animated` 用 `v.aim`/`v.jumpTo`/`v.soon`，下一帧开头执行；处理函数和 `prepare` 里可以直接 `aimAt`。测试里只有手动改了 App 状态之后才用 `frame(tt)`（`bridge_test.go`，它替被测代码重画所有窗口）；只发了输入（点击、移动、滚轮）就用普通的 `tt.Frame()`，否则会把“输入后忘了重画”的错误盖住 |
| `strip.go` | `strip`、`place`、`applyBounds`、`message`、`poll`、`handOn`（空白处的右键：让开 200ms，用 `winapi.RightClick` 重放给下面的窗口）、`approach`、`setShown`、`setClickThrough`、`edgeOnly`/`lingers`/`restsOut`（`EdgeOnly`：只有指针移到屏幕边缘才滑出）、`holdOpen`（完全藏起时不唤出，正在滑走时滑回来接住窗口）、`peek`（设置页改外观时让浮动侧边栏出来片刻；`preview` 期间压在设置窗口上的部分不接点击、指针在那里也不算停在侧边栏上，直到指针移到它露在外面的部分）、`line` | 侧边栏窗口：物理像素摆放、AppBar（固定模式）、浮动模式滑出/滑入、点击穿透；收到 `TaskbarCreated` 广播（Explorer 重启）时 `AppBar.Forget()` 再 `place()` 重新占位 | 窗口位置是物理像素；DIP 换算只在 `toScreen` 一类地方做；Explorer 重启后新的 shell 不认旧 AppBar |
| `autohide.go` | `updateAutoHide`、`hidesSidebar`、`keptAway`（不看前台，看侧边栏出来的位置上是什么窗口：设置窗口在前台时 `autoHidden` 不算数）、`fullScreen`、`fills` | 浮动侧边栏给全屏应用和压住卡片的例外应用窗口（`strip.under`）让位 | 外壳通知状态不分显示器，先看窗口是否铺满；最大化窗口不算全屏 |
| `stripview.go` | `cardState`、`(*strip).view`、`(*strip).card`、`footer`、`dragPoses`、`windowStill`、`panel`/`showPanel`、`showStrips`、`previousStage`/`previousMark`、`cardCloseSize` | 侧边栏界面（MyGo 1.0）：`view` 用 `surface.mount(layoutPass, …)`；`layoutPass` 算布局、卡片槽位（`strip.boxes`/`keys`）、点击层次，并给已有卡片的 `cardAnims.x/y` 设目标；卡片由 `ui.For` 按 key 生成持久的行（`cardRow`，持有 `cardAnims`：槽位、进场、拖动偏移、震动、倾斜、抬起、幽灵、关闭按钮、名字、虚线框），行里的 `cardBody` 是一个区，只在悬停/按下/松手/状态变化时重画；拖动在 `dragCard`（指针事件里）跟手；侧边栏滑入滑出是 `strip.reveal`（滑入用 `springEmerge`，滑出用不回弹的 `springSink`）；点击层次 `strip.hits` 是卡片停在侧边栏完全滑入时的位置，`strip.over` 判断时减去当前的滑动量 `revealAt()`；概览面板和舞台窗口列表在 `stripFront` 区，只重画它用 `strip.redrawFront()`（所有侧边栏：`App.redrawFronts()`；靠近、触发角悬停、毛玻璃、缩略图、取色、前台变化都只重画这一区），空侧边栏提示在 `stripBack` 区。弹簧的停止精度：MyGo 默认 0.001，远小于一个像素，卡片会多画半秒肉眼看不出的动画，所以位移类用 `precise(…, slidePrecision)`（0.05 DIP），倾斜 0.02 度、抬起 0.0005、淡入淡出 0.002；淡入淡出类（`cardFade`、`fadeQuick`、`ghostFade`、`markFade` 等）带 `NonMotion`，“显示动画”关闭时仍然渐变，位移类直接到位。卡片、3D 透视、悬停、拖动、右键菜单、底部概览面板；悬停时最前窗口右上角出现圆形关闭按钮（`closeButton`，灰色半透明，指针移上去变红），点击 `actClose` 关掉整张卡片的窗口（组合里的全部），按钮画在卡片的窗口层里随卡片倾斜、缩放；上一个舞台（`stage.Display.LastLeft()`，任何方式离开舞台都算，包括最小化）的卡片套主题色虚线框（关掉主题色时为白色）（`settings.MarkPrevious`，默认开），虚线框画在卡片的窗口层里，随卡片倾斜、缩放，落地前不显示，几何在 `layout.go` 的 `markRect`；开了“侧边栏显示所有舞台”（`settings.AllStages`）后，台前的应用也是一张卡片（`set.staged`），画成“幽灵”：窗口层按 `StagedOpacity` 整体淡出（外层 `Opacity`、内层 `Cache()`，因为 MyGo 的不透明度是逐图形相乘，叠放的窗口会透出来）、按 `StagedGray` 在静帧上叠一张灰度副本（`windowStill` 的 `gray`，`Grayscale()` 只有开关），右下角带一个绿色对钩徽章（`stageBadge`：MyGo 没有径向渐变，所以用线性渐变的圆片（左上亮、右下深）、上下两道内阴影、上半部渐隐的白色高光和投在卡片上的阴影叠出玻璃质感，白色粗对钩下面垫一份深绿的副本做浮雕；位置 `layout.go: badgeRect` 取窗口层外框 `markRect` 的内侧下角，大小是应用图标的 0.55 倍（`badgeShare`），颜色取浅薄荷绿到系统绿（不用深绿，免得比幽灵本身还抢眼）、夹在侧边栏窗口里；它是正圆的，不放进窗口层的倾斜里（MyGo 里在倾斜的父层中再反向旋转不会抵消，只会再压扁一次，而整个跟着转会压成椭圆），而是用 `layout.go: turnedPoint` 算出卡片的那个角转过去之后的位置，再绕自己的中心转卡片倾斜角的一半（`badgeTurn`，带 `badgePerspective` 的透视）：既不平贴在倾斜的卡片旁边，又不会被压成椭圆；跟着卡片抬起，不跟着窗口层淡出，只随幽灵出现时弹出），指针移上去和点击都不切换而是左右震动一下（例外：`a.backTo(d, now)` 不为空时点击改为 `actPick` 上一个舞台，此时不因指针移上去震动、光标为手形，并 `v.after` 到期补一帧；`shakeSpring`；指针“刚移上去”靠 `cardState.over` 判上升沿，`shakeGap`（800ms）内不重复，免得震动把卡片从指针下挪开又挪回来，在卡片边缘无限抖下去；`v.jump("shake")` 之后 `v.to` 弹回，表示“当前就是它”）、悬停不倾斜不抬起不拍照也没有关闭按钮，右键菜单没有“切换/加入”，但能“拆开组合”（`App.split`）；随从应用只在设置的“例外”页里选，卡片右键菜单不再有这一项，拖动只能在本侧边栏里排序（`carddrag.go: aimCard`） | 卡片动作不要直接改模型，走 `a.request`（无头测试靠 `App.act` 截获）；`d.sets` 此时含台前的卡片，“等待的卡片”用 `d.waiting()` 或跳过 `staged` |
| `carddrag.go` | `cardDrag`（`over`/`room`/`into`/`madeAt`）、`aim`（`aimBack`/`aimSort`/`aimJoin`/`aimMove`/`aimMerge`）、`aimCard`、`aimInto`、`mergeDwell`、`cardDropAt`、`makeRoom`、`joinReach`、`crossReach`、`moveSet`、`reorder`、`merge` | 拖卡片的去向：回原位、侧边栏内排序、合并到另一张卡片、加入舞台、搬到另一台显示器的侧边栏 | 让位布局与飞行层联动，改一处要连着手动验证 |
| `filedrag.go` | `fileDrag`、`follow`、`followFiles`、`cardAt`、`fileDwell` | 其他应用拖着文件在卡片上停 500ms 就切换到它；`strip.view` 的根元素用 `OnFileDragHover` 只观察、不接收文件，位置由 `poll` 取指针 | 只有指针移动时才算进入一张卡片：切换后别的卡片会滑到静止的指针下 |
| `drag.go` | `drag`、`startDrag`、`cardHome`/`resized`、`dragOver`、`windowMoved`、`followMoved`、`leave`、`stripUnder`、`sendToStrip`、`sendAcross`、`dwell` | 拖真实窗口：跨显示器时那边舞台让位、松手、拖进侧边栏（最大化、贴靠的窗口一拖就还原，回来时是最大化之前的位置；只有对边不动的才算缩放）、Win+Shift+方向键移动后的跟随 | 只有 `HideInactive` 打开时才停放，否则只更新列表 |
| `layout.go` | `stripLayout`、`layoutLineup`、`markRect`、`fitIn`、`mirror`、`panel`、`cardTilts`、`maxStacked`/`maxIcons`/`minCardScale` 等常量 | 纯几何：卡片位置与缩放、窗口叠放、图标位置、右侧镜像；`head` 让卡片避开侧边栏顶部的舞台窗口列表，`at`（设置 `CardsAt`，30%–70%，默认 50%）是卡片组中心在侧边栏上下的位置：卡片仍按整屏的 `at` 处摆放，离列表不到一个卡片间距时才往下让，让到保持一个间距为止、最多到列表下方剩余空间的 `at` 处（卡片少或列表短时不动；动的时候靠 `cardMotion` 滑过去）；`markRect` 是“上一个舞台”虚线框，跟随卡片倾斜和缩放；`lean` 是共用相机：所有卡片的灭点都在显示器竖直方向的中线（`strip.eye`/`layer.eye`/`display.eye`），上面的卡片往下斜、下面的往上斜，MyGo 的原点不能超出元素，所以用旋转前的 `SkewY` 等价实现；`sight` 是视距，取显示器长边（DIP）的三分之一，默认倾斜 6 时斜率与 macOS 一致，各种尺寸的屏幕上下两端斜得一样多；`turnedPoint` 算倾斜后点的位置，`flatHeight` 反过来给指针命中用（`hit.flat`），`seated` 把卡片里靠后的窗口换算成飞行层的位置；`scrollTo` 算出让某张卡片完整进入可视区（列表之下、面板之上）所需的最小滚动量 | 有单测（`layout_test.go`），规则先在这里写并与测试对齐 |
| `livewindow.go` | `liveWindow`、`newLiveWindow`、`liveSpan`（`share`/`turn`）、`flight.shown`、`layer.enliven`、`layer.takeLive`、`layer.uncovered`、`outside` | 打开 `LiveFlights` 时，飞行中的窗口用 DWM 缩略图实时显示，注册在飞行层下面的 `uhwnd` 上；静帧到 `liveSpan.from` 前转平，之后淡出、露出下面的实时画面，到 `full` 只剩实时画面；不高于 `plainStillHeight` 的窗口静帧本来就清晰，不用它 | 从后往前注册，后注册的在上；飞行层画后面的窗口和起飞的 veil 时要让出前面实时窗口的位置；与真窗口重叠时裁掉描边那圈；接管时先挂好新的再放掉旧的（`takeLive`）；每扇窗口只用一张，切片模拟倾斜会掉帧 |
| `media.go` | `media`、`still`、`capture`、`depart`（切换起飞前备好静帧）、`stillHeight`、`flyBudgets`、图标缓存（`icon`/`cachedIcon`/`shellIcon`） | 静帧（`PrintWindow`）与图标、内存预算（按 `Quality`）、`LightFlights`；每个窗口两张图：卡片图只存显示所需的高度（`cardStillHeight`，按 DPI，最少 `leastCardStill`），飞行图另存（低画质为 `plainStillHeight`，`still.full` 表示已按窗口原尺寸拍过）；图标先看是不是打包应用（UWP、商店应用）：`winapi.PackageAppID` 按进程、找不到程序时 `winapi.WindowAppID` 按窗口（挂起的 UWP 框架窗口）拿到 AppUserModelID，用 `shell:AppsFolder\<ID>` 取开始菜单/任务栏上的图标（打包应用的 exe 里多半没有图标，直接取会得到系统的通用程序图标）；否则取 exe 里最大的那张，再退到 shell、窗口图标 | `PrintWindow` 会等目标应用绘制，只能在 goroutine 里做，并且带超时 |
| `rest.go` | `packed`（`pack`/`unpack`）、`media.rest`、`packedAs`、`woken`、`drop`、`giveBack`、`tameHeap` | 飞行图 `restAfter` 没用过就压缩存放（`still.packed`），此时 `still.fly` 就是卡片图；`refresh` 里调用 `rest`，`media.prepare` 负责唤醒 | 压缩、解压、`FreeOSMemory` 都不在主线程；要画飞行图的新代码先经 `prepare` 唤醒，否则只有卡片的清晰度 |
| `idle.go` | `idleWindow`（`hid`/`stop`/`shrink`）、`idleAfter`、`idleSettle` | 飞行层和概览隐藏 45 秒后缩到 8×8 画两帧再隐藏，归还整屏缓冲；下次显示时按原路径放大 | 显示前必须 `stop()`；每一步都重新问 `hidden()`，定时器可能与显示撞上；第二帧不能省（`idleSettle`） |
| `iconfit.go` | `iconBounds` | 按 alpha 裁掉图标四周透明边 | 有单测 |
| `lineup.go` | `lineup`、`lineThumb`、`lineTint`、`stageWindows`、`lineupFor`、`lineupView`/`lineTile`/`lineMore`、`placeThumbs`、`sampleTints`、`overLineup`、`bringForward`、`unstage`、`lineupLift`、`closeButton`（卡片和小框共用的圆形关闭按钮） | 舞台窗口列表（`settings.StageList`，默认开）：舞台有 2 个以上窗口时在侧边栏顶部从上到下列出独立的小框（外面不再包一层），每个小框是序号 `1/N` + 标题 + DWM 实时缩略图，应用图标在小框外侧的下角（与卡片一致，右侧侧边栏镜像到右下角；缩略图区域两侧让出图标那一列，免得 DWM 把图标盖住），当前窗口（`a.fg.prev`，否则最前的）用强调色描边；点击 `actFront`，悬停出现关闭按钮 `actClose`，右键可 `actUnstage`；小框在指针下按 `lineupLift`（6%）绕中心放大、阴影加深，DWM 缩略图同步放大；放不下时最后一行“还有 N 个”打开概览 | 缩略图是 DWM 画在侧边栏窗口之上的，MyGo 画的东西（包括 tooltip）会被盖住，所以不用 tooltip；位置每帧随 `reveal` 平移手动同步；顺序在帧间保持稳定（按应用、再按首次出现），点击改变 z 序时列表不跳；几何在 `layout.go` 的 `layoutLineup`，卡片经 `layoutStrip` 的 `head` 参数让出顶部 |
| `tint.go` | `dominantColor`、`hue`、`toOklch`、`tileTint`、`blank` | 列表小框的底色：`lineup.sampleTints` 每 3s（以及缩略图移动或变大小后 250ms）在 goroutine 里用 `winapi.CaptureScreen` 复制侧边栏上那块缩略图的屏幕像素（DWM 已合成好的，不让应用自己重画，不会闪），按色相直方图找主色：排除近黑、近白和灰，越鲜艳权重越大，上下 10%（标题栏、状态栏）×2.5；彩色像素不足 1.2% 视为没有主色，用默认底色。主色在 OKLCH 里定成同样的明度 0.34，白字在任何色相上都看得清；颜色变化 400ms 渐变 | 侧边栏不在屏幕上、飞行中、概览中不取色；锁屏时复制出来是纯色（`blank`），保留原来的颜色 |
| `overview.go` | `overview`、`ovTile`、`overviewPhase`/`overviewNext`、`openOverview(s)`、`closeOverviews`、`closeWindow`、`accent` | “所有窗口”概览（类 Mission Control）：每台显示器一个窗口，铺开本显示器窗口，点选切换、悬停关闭 | 多显示器同步开关；超时（`overviewTimeout`）必须保证停放的窗口回来；焦点窗口设计见 `newOverview` 注释 |
| `corner.go` | `cornerHint`、`cornerRect`、`cornerNearness`/`boundsNearness`、`cornerBounds`、`joinable`/`strip.setJoined`、`jointView`、`display.flash`、`panelEdge`、`hotCorner`/`cornerReach`/`cornerLinger` | Win11 左下角触发角：不抢焦点的小窗口，靠近显示标记，点击开概览。侧边栏在左侧、任务栏在底部时与侧边栏的概览面板合成一个按钮（`strip.joined`）：面板（`stripview.go: jointFooter`，几何在 `layout.go: jointButton/jointBand/jointGlyph`）贴左边和任务栏顶，触发角从任务栏顶到屏幕底、与面板同宽；悬停/按下经 `strip.footHover/footPress` 与 `cornerHint.hover/pressing` 互通并互相 `redraw`，点击的闪光按 `display.flashAt` 同步；靠近程度都用侧边栏的 `strip.near` | 只有 `winapi.TaskbarCornerFree()` 为真时才盖（轮询里按 1s 缓存，`taskbarCornerFree`）；`a.poll` 先轮询侧边栏再 `watchCorner`，合体时触发角跟着面板出现；合体后 `CornerWidth` 不起作用；判定有单测 |
| `glass.go` | `glass`、`strip.frost`/`reblur`/`buttonScreen`、`frostImage`、`shrinkBy`、`gaussBoxes`、`boxBlur`、`panelFill`、`glassSigma` | 概览面板与合体触发角的毛玻璃：面板从隐藏到出现时（`stripview.go: footer` 里的 `strip.frosted`）在 goroutine 里截下按钮及四周（按最大模糊留边）的屏幕，缩小 1–8 倍后三次横竖盒式模糊（running sum，近似高斯），裁出按钮部分转成 `ui.Bitmap`；面板画上半段，合体触发角画下半段（`Clip` + 圆角）。设置改模糊时 `reblur` 用存下的原图重做 | 只在面板完全隐藏后才重新截，避免把自己截进去；无头测试没有窗口时不截（`s.win == nil`）；算法有单测和 benchmark |
| `notice.go` | `notice`、`noticeWindow`（`show`/`fade`）、`App.tellException`、`ringBounds`、`pillBounds`、`follow`、`joinedTone`/`leftTone` | Ctrl+Shift+D 的提示：窗口描边（左上角带图标）和显示器底部的浮层各一个窗口，绿色是加入台前调度（移出例外），红色是从台前调度中移除（加入例外）；`noticeFor` 后淡出，再按一次在原位换内容并重新计时 | 文案说的是台前调度，与“例外”的加入/移出正好相反，别写反；描边窗口和被圈的窗口一样大，所以接了 `idleWindow`；窗口移动、关闭或不在前台时 `follow`（轮询里调）只收描边，文字留着；最大化时描边画在窗口边缘内侧；几何、文案和淡入淡出有单测 |
| `peek.go` | `peekStart`、`watchTaskbar`、`peekClass` | 任务栏缩略图 peek 时临时放回被停放的窗口 | 只在指针停在该按钮的缩略图上时放回，避免一次放回太多 |
| `controls.go` | `sayControls`、`controlWords` | 用 `mygo/i18n` 的词表覆盖 MyGo 自带控件的文字（`mygo.pressShortcut` 等），启动时和换语言时更新 | 不要用 `mygo.App.SetLocale`：它会连字体和菜单一起换，还会自己存盘 |
| `settingsview.go` | `settingsWindow`、`nav`（左侧导航）、`generalPane`/`stripPane`/`stagePane`/`overviewPane`/`companionsPane`/`shortcutsPane`（MyGo 的 `ShortcutRecorder` 录制快捷键：`recordKey` 期间放开全局快捷键，`keyFree` 试注册，`everyday` 挡掉 Ctrl+C 这类）/`aboutPane`、`apply`、`load`、`form.section`/`group`/`row`/`child`（上面的开关关着时变暗，并把 `disabled` 的 form 交给控件）/`rowAt`（所有行的排版；`sub` 是标题下的一行身份信息，如显示器尺寸）/`title`（标题后的 ⓘ；说明文字和各选项的解释都放进悬停提示，指针停在标题或 ⓘ 上弹出，每行等高） | 设置窗口（Mica，用 MyGo 1.0 的真实控件绑定信号：每个设置项有一个镜像信号（`mirrorOf`/`sw.flag`，按字段地址缓存），控件直接绑它，`apply` 保存后 `sync()` 把所有镜像对齐 `sw.s`，依赖它的行（`form.needs` 变暗/禁用、提示文字、高亮色圈、红点）跟着变，**不重建页面**，键盘焦点不丢；只有 `load()` 和切换语言（`remake`）整体重建、切页时重建当前页、例外/随从列表用窄的 `DynamicOn` 按列表内容重建；各页滚动位置存在 `ScrollState` 里；测试用 `sw.save` 替身代替 `applySettings`，见 `settingsview_test.go`；左侧导航列出通用 / 侧边栏 / 舞台 / 所有窗口 / 例外 / 关于，窗口窄于 `compactBelow` 时只显示图标、名字放进 tooltip；页名固定在内容上方），编辑副本后立即应用；侧边栏页分“显示方式与宽度 / 卡片 / 显示内容”三组（舞台窗口列表、“上一个舞台”标记、所有舞台），所有窗口页管 Win+Tab、底部面板、左下角按钮和高亮颜色，关于页管检查更新并显示红点 | 新设置项：字段 + `Default` + `Normalize` + `Equal`/`Clone` + 对应 pane + `applySettings` |
| `tray.go` | `setUpTray`、`trayMenu` | 托盘图标：左键开设置，右键菜单（找回屏幕外的窗口 / 设置 / 重启 / 退出；重启走 `mygo.App.Relaunch`，先按退出流程放回窗口、释放单实例锁再启动新进程）；有新版本时最上面多一项“新版本 x.y.z…”，带红点图标，点击打开发布页 | 侧边栏和概览都是挂在托盘上的 MyGo flyout |
| `update.go` | `startUpdateChecks`、`checkUpdate`、`newer`、`showUpdate`、`openRelease`、`dotted`/`paintDot`、`firstCheck`/`checkEvery` | 检查更新：启动 10s 后、之后每 6h 在 goroutine 里读 `winapi.SystemProxy()`（Go 默认只认环境变量代理，不认 v2rayN 等设置的系统代理）后调 `update.Latest`（读 `main` 上 `.version` 的 raw 文件，`update.VersionURL`），结果 `post` 回主线程：读到的最新版本存进 `a.published`，比当前新的再存进 `a.latest`；有新版本时托盘图标换成带红点的 64px 版本、tooltip 和菜单第一项写新版本号，设置窗口左侧导航的“关于”与页面按 `a.newer()` 画红点；“关于”页同时列出本地版本和最新版本（最新版本旁有红点和“前往下载”，或灰字） | 关掉 `CheckUpdates` 立即去掉红点；`go run` 没有版本号时不联网；网络不通时状态不变，只置 `checkFailed`，“关于”页显示“无法检测新版本，前往查询最新版”，下次打开设置时重试 |
| `debug.go` | `debugf`、`logToFile`、`watchMainThread`、`DebugHang`、`frameStats`、`stopwatch`、`timed`、`tookLong` | 调试日志、看门狗、帧统计、主线程慢任务计时 | 日志文件名和格式见下文；`tookLong` 会打印主线程超过 8ms 的任务 |

测试文件都和被测代码同包：`layout_test.go`、`lineup_test.go`、`tint_test.go`、`stripview_test.go`、`carddrag_test.go`、`filedrag_test.go`、`drag_test.go`、`set_test.go`、`corner_test.go`、`notice_test.go`、`overview_test.go`（概览列出哪些窗口、点选各类窗口后的舞台和去向）、`flights_test.go`、`motion_test.go`、`iconfit_test.go`、`peek_test.go`、`update_test.go`、`snapshot_test.go`、`perf_test.go`（`TestPerfIdle` 断言侧边栏和概览静止时不再要帧；`TestPerfAnims` 列出悬停、排序、拖动、滑入滑出各重画了哪些区、建了多少节点；`TestPerfReduceMotion` 断言“显示动画”关闭时位移直接到位；`go test -run xxx -bench . -benchmem ./internal/app` 给出侧边栏、概览、飞行层、设置窗口每帧的耗时和分配）、`bridge_test.go`（`frame(tt)`：只在手动改了状态后用）、`stripview_test.go` 里的 `TestStripHitsAfterSlideIn`（侧边栏滑出再滑入后点击层次与卡片对齐）、`settingsview_test.go`（改开关/分段控件后焦点不丢、子项跟着父开关禁用、切页、切语言）。

## 核心数据结构

- `App`（`app.go`）：`settings` / `store`、`cat`（窗口目录）、`park`（停放）、`media`（静帧与图标）、`displays`、`windows`（最近一次列出的窗口）、`hold` + `running` + `queued`（舞台归谁：`holdNone`/`holdSwitch`/`holdOverview`，`busy()`、`take`/`letGo`，见 `switch.go`；`running` 只在 `holdSwitch` 时非空）、`drag` / `cardDrag`、`flights`、`tray`、`settingsUI`、`latest` + `checking` + `checkFailed` + `dotted`（更新检查，`update.go`）。
- `display`（`app.go`）：一台显示器的 `mon`、纯逻辑模型 `model stage.Display`、`strip` 窗口、`sets`（卡片，顶在前）、`onStage`、`cards`（每张卡片的帧间状态）、`scroll`、`layout`、`landing`、`dropPoses`、以 `ov` 表示的概览。
- `group`：一个应用在这台显示器上的窗口，按 z 序，`z` 是它最前面那扇窗口在应用之间的位置。开了 `SplitWindows` 时一个 `group` 只有一扇窗口，`label()` 用窗口标题当卡片名。`set`：一张卡片，可能包含多个一起上/下舞台的应用；`windows` 前面是每个应用的窗口，后面是其余窗口。
- `cardState`（`stripview.go`）：卡片在帧间要记住的拖动偏移、松手去向、飞行起点（`poses`）、`tilt`/`lift`。
- `strip`（`strip.go`）：窗口与其物理矩形、缩放、`shown`/`away`、`clickThrough`、命中的卡片矩形（DIP）、浮动模式的边缘计时。
- `flights` / `layer` / `flight`（`flights.go`）：每台显示器一层，下面垫一个只给 DWM 画应用自绘阴影的空窗口（`uhwnd`，`winapi.NewPane`），`flight` 是从 `from` 到 `to` 的一扇窗口；`trip` 是一次飞行的一组，进度只看 `phase`：`pending → holding → flying → arrived → landed → done`，飞行中或已到达时被接管则进 `stopped`，但时钟不停、窗口继续滑行，直到接管的切换用 `airborne` 取走当时的位置和速度；每扇窗口有自己的时钟（`trip.left`）：接管来的（`flight.turned`）从接管那一刻起继续飞，还盖着真实窗口的等 `takeOffDelay` 后起飞，互不等待，全部到位才落地（`tripNext`，`to` 拒绝表外的迁移）。
- `overview`（`overview.go`）：`phase` 走 `hidden → shooting → showing → holding → opening → open → closing → landing → landed → hidden`；`opening` 之前没有窗口离开桌面，可以直接回 `hidden`（`abort`），之后只能原路飞回（`overviewNext`）；`closing` 途中可以掉头回 `opening`（`turn`）。
- `lineup`（`lineup.go`）：舞台窗口列表跨帧记住的顺序 `order`、每扇窗口的 DWM 缩略图 `lineThumb`、取色结果的 `lineTint`，以及 `sampling`/`wake`（取色进行中与何时重新取）。`strip.line` 是每台显示器的一份。
- `parking.Service`：`Park` / `Unpark` / `UnparkUnder` / `Rehome` / `Lift` / `Lower` / `RestoreAll` / `CollectEscaped` / `Recover` / `Chase` / `Settle`，每次变动写 `parked-windows.json`。
- `stage.Display`：舞台上应用的有序列表、侧边栏的卡片分组、`above`（从哪张卡片上来的）、`recent`（回退用）、`changedAt`（`Settling` 靠它）、`Rekey`（窗口拆开或合回时给舞台和侧边栏里的应用改名，位置不变）、`keep`（`Keep(true)` 后侧边栏把台前的应用也列成一组，在 `sets` 里占一个槽位，`Switch` 不挪任何卡片：离场的应用留在自己的槽位，台前的新组取被点卡片的槽位，加入舞台的取舞台自己的槽位；新应用追加在最下面；`Leave` 原地不动；`Split` 也能拆台前的组：应用先都留在台上，下一次 `Switch` 时各回各的槽位；不 `Keep` 时台前的组不在侧边栏里，拆不了）。
- `catalog.Window`：`App` 是一起上下舞台的单元——应用本身，或开了 `SplitWindows` 时的单扇窗口（`catalog.Unit` = `程序key#HWND`）；`Program` 始终是应用本身，图标缓存（`media.cachedIcon`）和应用名按它。`Catalog.Splits` 由 app 注入，读的是 `App.grouping`。
- `catalog.Catalog`：`Windows()`（可见的应用窗口，z 序）、`Movable()`（所有可能被移走的窗口）、`Name()`；`catalog.ShadowWindow` 找应用自绘的阴影窗口。
- `veil`（`veil.go`）：起飞、落地时盖住窗口四周的屏幕截图，`foresee`/`leavingVeil`（起飞）、`trip.land` 里的 `takeVeil`（落地）取图，`punch` 抠掉窗口自己的像素和侧边栏卡片那一列（`strip.go: cardColumn`），`liftOnceHome` 在真窗口画出来后让它淡掉；`trip.gated` 让起飞等它上屏。
- `appshadow.Shadow`（`internal/appshadow`）：应用自绘阴影的实测参数（`For(exe, class)` 查表，`Look` 是一种状态下的样子）。`flights.go: appShadow` 查到后由 `ownShade` 变成 `shade`，飞行和概览共用；查不到才退回 `ownShadow` 的实时缩略图。

## 关键流程

### 启动

`main.go` 取数据目录 → `app.Start`：加载设置 → `park.Recover()`（上次崩溃留下的窗口先放回）→ 启动看门狗 → 托盘 → 检查更新的定时器（`startUpdateChecks`）→ 飞行层 → `syncDisplays` → `hookEvents` → `startPolling` → 400ms 后 `initStage`（等 AppBar 占位生效再量舞台）→ 1500ms 的兜底 `refresh` tick。

### 一次刷新

`refresh`（事件驱动经 `refreshSoon` 提前）先 `updateAutoHide`，再 `listWindows` 重新列窗口（例外应用分到 `a.free`，不参与后面各步；还停放着的由 `letFree` 放回）→ 每个显示器 `groupsOf` → `parkStrays`（`HideInactive` 时把不在舞台的窗口停放）→ `reparkEscaped` → 重建 `sets`/`onStage` → 重绘侧边栏。设置里的窗口分组（`SplitWindows`/`KeepTogether`）变了时，`refresh` 在没有排队切换时先 `regroup`：`App.grouping` 跟上设置、各显示器 `model.Rekey`，再由 `restageNext` 逐台切换，让拆出去的窗口立刻飞进侧边栏、合回来的窗口回到舞台。`refill` 处理“舞台的应用全关掉了”，按 `recent` 让上一个应用回来；前台是本显示器上的例外应用或全屏应用时先等着，它离开前台后再补。

### 一次切换

1. 触发：卡片 → `request(actPick)`；Alt+Tab/任务栏 → `onForeground`；新窗口 → `settleForeground`；点壁纸 → `switchStage(d, nil, …)`。
2. `switchStage` 算 departing / arriving；`busy()`（切换或概览占着舞台）时放进 `queued` 并 `flights.interrupt`（空中的窗口带着当前速度掉头）。
3. `media.depart` 备好静帧：有旧静帧就直接起飞、过期的后台重拍，完全没有的才等（最多 150ms）；收起的静帧先解压（约 10ms）。
4. 更新 `d.model.Switch` → `arrange` → `flights.run`。
5. `handover.takeOff`（停放离场/激活到场）→ `land`（放回到场窗口）→ `stop`/`done` → `runQueued` / `settleForeground`。

### 最小化与清空舞台

`events.go: onMinimizeStart` 缓存台前窗口所属组合，按设置 `MinimizeToStrip`（默认关）分两路。关着（`minimizeTarget.native`）：等窗口变成最小化，再等 `minimizeSettle`（100ms，期间不跟随前台，Windows 会把前台交给下一个窗口，可能是停放的）后 `settleMinimize`：舞台上没有别的窗口了就 `minimizeTo` 上一个舞台（`stage.Previous`），否则舞台不变，前台落在停放窗口上时激活舞台最前的窗口；这一路不关动画、不装最小化按钮钩子。打开：等待系统最小化后无激活还原，再走 `switchStage` 收进侧边栏，同时换回上一个舞台（`minimizeNext`）；等待期间防止刷新丢失窗口，超时会解除等待。台前窗口的 DWM 动画在开启 `MinimizeToStrip` 时一直关着（`syncCalm`，`refresh` 末尾同步，离开舞台、关掉设置或退出时打开）：最小化事件到达时 DWM 已经在播缩进任务栏的动画，只能提前关；否则用户会看到窗口缩进任务栏、再从任务栏放大回来，然后才飞进侧边栏。切换和概览放回窗口后 700ms 恢复动画时走 `liven`，不会把台前窗口的动画又打开。系统一收到最小化就立刻隐藏窗口，还原再飞走总会“先消失、再出现”，所以点最小化按钮时由 `winapi/minbutton.go: HookMinButton`（低级鼠标钩子，独立线程）提前截下：按下点在台前窗口（`calmShared`）右上角一带时，向指针下的窗口发 `WM_NCHITTEST`（50ms 超时），答 `HTMINBUTTON` 就吞掉按下和松开，松开时仍在按钮上就 `post(minimizeClicked)`，主线程确认它还在舞台上后直接 `switchStage`，否则照常 `Minimize`。`syncMinButton` 与 `syncWinDesktop` 同时启停，另外要求 `MinimizeToStrip`。点任务栏上台前窗口的按钮同样会最小化，也由这个钩子截下：指针移到任务栏上时 `peek.go: aimTaskbar` 在 goroutine 里用 UI Automation 列出按钮（`TaskbarButtons`，每 500ms 一次，离开任务栏就清空），`taskbarTargets` 挑出只有一个窗口、且该窗口在台前（`calm`）的按钮，经 `winapi.SetTaskbarTargets` 交给钩子；按下时该按钮的窗口在前台就吞掉点击，松开仍在按钮上就 `post(minimizeClicked)`。按钮还没列出来时点击照常交给任务栏（走异步还原）。被截下的按钮拖不动（不能拖动重排）。`winapi.HookWinDesktop` 在独立线程截获准确的 Win+D/Win+M 并 `post(clearStages)`；重复清空不还原。`syncWinDesktop` 随隐藏非台前窗口设置启停，退出时卸载，Win+Tab 保持独立。`events_test.go` 和 `keyboard_test.go` 覆盖状态转换与按键规则。 被最小化的舞台由 `switchRequest.minimized` 在 `commit` 时标记为不再自动换回（`stage.Forget`，`Previous` 跳过它，`LastLeft` 不跳过），否则两个窗口轮流最小化会互相换回来；舞台清空后前台交给桌面（`toDesktop` 提出请求，`takeOff` 停放窗口之后由 `deskTakes` 按当时的前台决定，用户已经去了别的窗口就不抢；Win+D/Win+M 也走它；交给 Windows 的最小化在 `settleMinimize` 里处理），免得按键进了停放的窗口。

### 拖动真实窗口

`EventSystemMoveSizeStart` → `startDrag`；跨到另一台显示器 → `dragOver`（等 `dwell` 后那边舞台让位）；`EventSystemMoveSizeEnd` → `windowMoved`：留在本显示器就保持，落到另一台就加入那边的舞台（`sendAcross`），松手在侧边栏带内则 `sendToStrip`。

### 拖动卡片

`stripview` 记录 `cardState`；`carddrag` 每帧算 `aim`：`aimBack`（几乎没动）、`aimSort`（本侧边栏排序）、`aimMerge`（在另一张卡片上停 `mergeDwell`，松手并进去；那张卡片是台前的则加入舞台）、`aimJoin`（拖过 `joinReach` 加入舞台）、`aimMove`（跨过 `crossReach` 进另一台显示器的侧边栏）。让位布局在执行前就按目标位置算好，卡片在侧边栏内排序时不交给飞行层。压在另一张卡片上时（`layout.go: overCard`，未过它的中线 `passCard`）那张卡片先不让位，这时松手仍按最近的槽位排序。

### 概览与 Win+Tab

`requestOverview` → `openOverview`：`newOverview` 造窗口，`overviewWindows` 把本显示器的所有窗口计入 `tiles`（舞台和卡片上的，加上 `catalog.All` 多列出的例外应用、置顶和最小化的窗口），停放后飞行铺开；最小化的窗口在原位淡入淡出，画面用最小化前留下的静帧，没有就画图标；静帧超过 250ms 才拍到的窗口先画图标，到了再由 `media.arrived` → `fillStills` 换上；`close` 选中的窗口切到舞台，其余回卡片；`ovTile.free`（例外、置顶，`leftAlone`）的窗口总是回到桌面原处，选中它只是提到最前，舞台不变；收起途中又按 Win+Tab（或点按钮）时 `reopen`：还在飞就 `turn` 从当前位置带着速度掉头，已经在落地交接就记进 `App.again`，`overviewDone` 后立刻重开；选中最小化的窗口在 `land` 里还原，`uncover` 等它真的还原了再收起概览；`closeWindow` 悬停关闭。Win+Tab 由 `winapi/keyboard.go` 的低级键盘钩子截获（回调会被自己注入的掩码键重入，状态只用原子变量，不能加锁），`post` 回主线程后对每台显示器各开一个概览，任意一处关闭全部关闭。

例外快捷键（设置 `ExceptionKey`，默认 Ctrl+Shift+D，空为不用）由 `events.go: syncExceptionKey` 按 `wantedExceptionKey` 用 `mygo.GlobalShortcut` 注册（有受管理的显示器时才占用，回调已在主线程）→ `toggleException` → `exceptionToggled` 算出新设置 → `applySettings`；移出例外时前台没有变化、不会有事件，所以再调一次 `onForeground` 让它上舞台。最后 `tellException`（`notice.go`）显示提示；没有生效的按键不提示。切换、概览、最小化途中忽略。

### 舞台窗口列表与取色

`strip.stageWindows` 取舞台上的窗口（按应用上舞台的顺序、每个应用的窗口按首次出现，`StageList` 关掉时为空）→ `layoutLineup` 算每个小框和它的缩略图区域 → `lineupView` 画小框，`placeThumbs` 每帧按 `thumbAt` 摆放 DWM 缩略图（DWM 画在侧边栏窗口之上）→ 指针下的小框按 `lineupLift` 放大，缩略图同步放大。缩略图位置或大小变了 250ms 后、之后每 3s，`sampleTints` 用 `winapi.CaptureScreen` 复制屏幕上那块画面，`tint.go` 选主色（排除黑/白/灰），`tintFade` 渐变到新底色。点击发出 `actFront`（`bringForward`），悬停关闭按钮发出 `actClose`，右键发出 `actUnstage`（把应用收进侧边栏）。

### 检查更新与重启

`startUpdateChecks`：启动 10s 后第一次 `checkUpdate`，之后每 `checkEvery`（6h）一次；“关于”页最新版本旁的按钮也调它，可以立刻再查一次（`a.checking` 期间置灰）。它读 `winapi.SystemProxy()`，在 goroutine 里调 `update.Latest`（15s 超时；请求 `raw.githubusercontent.com` 上 `main` 分支根目录的 `.version`，只有一行版本号，不走 api.github.com 的每 IP 每小时 60 次限流；发版时它和 `mygo.json` 一起改，CI 核对），结果 `post` 回主线程：写 `a.published` / `a.latest` / `a.checkFailed`，需要时用 `dotted()` 生成带红点的 64px 托盘图标，托盘菜单与“关于”页据此显示红点。`go run`（没有版本号）或设置里关掉 `CheckUpdates` 时不联网。重启是托盘菜单里的 `mygo.App.Relaunch()`：先按退出流程放回窗口、释放单实例锁，再启动新进程。

### 退出与崩溃恢复

`shutdown` → `park.RestoreAll()`（在关窗口之前）→ `park.Settle()`。停放期间新开的对话框不在日志里，每条回家的路（`Unpark`、`RestoreAll`/`Settle`、`Recover`、`Rescue`）都用 `strays` 找出来带上。看门狗 5 秒无响应时直接按日志放回所有窗口并写 `hang-*.log`，主线程恢复后按当前舞台重新停放。

## 常见改动落点

| 想做的事 | 改这里 | 别忘 |
| --- | --- | --- |
| 新增一个设置项 | `settings.Settings`、`Default()`、`Normalize()`（范围）、`Equal`/`Clone`（引用类型）、`settingsview.go` 对应 pane、`app.applySettings` | 配 i18n 文字；`settings_test.go` 加归一化用例 |
| 新增界面文字 | `i18n.Strings` 加字段 + `zh_hans`/`zh_hant`/`en`/`ja` 四张表 | `TestComplete` 检查缺失与格式动词 |
| 新增 Win32 调用 | `internal/winapi`，通用 DLL/proc 放 `procs.go`，专用的就近声明 | 保持无状态；不要在 `stage`/`settings` 里调 |
| 改卡片外观或布局 | `layout.go`（纯几何，先写测试）+ `stripview.go`（绘制） | 右侧镜像要一起测 |
| 改舞台窗口列表 | `layout.go` 的 `layoutLineup` + `lineup.go`（尺寸、`lineupLift`、`sampleTints` 的节奏） | DWM 缩略图会盖住它下面的 MyGo 内容；`flights.cardPoses` 也要用同一个 `head` |
| 改更新检查 | `app/update.go` 的 `firstCheck`/`checkEvery`/`checkTimeout`/`dotted`，`internal/update`（`VersionURL`、`ReleasesURL`） | 网络请求只在 goroutine；`go run` 没有版本号，不联网；`.version` 的格式或位置变了，旧版本读不到，会显示“无法检测新版本” |
| 改托盘菜单 | `tray.go` 的 `trayMenu` | 文字走 `a.tr()`；重启用 `mygo.App.Relaunch()`，不要自己起进程 |
| 改切换动画节奏 | 曲线在 `motion.go`（`glideRate`、各 `spring…`），时长在 `flights.go` 的 `flightTime`/`takeOffDelay`/`landingDelay`/`fadeTime`，`switch.go` 的 `handover` | 录屏逐帧看阴影有没有跳 |
| 新增卡片动作 | `switch.go` 的 `action` 常量、`request`、具体函数；`stripview.go` 菜单里发起 | `App.act` 让无头测试能截获 |
| 改概览 | `overview.go`（布局常量、`ovTile.at`、`close`/`land`） | 超时必须保证窗口放回；多显示器同步 |
| 改舞台规则 | `stage.go` + `stage_test.go` | 不要在 `app` 里写规则判断 |
| 改“侧边栏显示所有舞台”（台前的幽灵卡片） | 规则在 `stage.go` 的 `Keep`/`switchKept`，外观在 `stripview.go` 的 `card`/`windowStill`，滚到离场卡片在 `switch.go` 的 `reveal` + `layout.go` 的 `scrollTo`，设置在 `settingsview.go` 的侧边栏页 | 台前窗口的静帧不要周期性重拍；飞行与交接没有自动化测试，手动验证：点卡片、快速连点、卡片很多需要滚动、概览里选一个、Shift+点击加入、开关来回切 |

## 调试

| 环境变量 | 作用 |
| --- | --- |
| `STAGEMANAGER_APP_FILTER` | 只管理这些 exe（逗号分隔），开发时不会动到你自己的窗口 |
| `STAGEMANAGER_DATA_DIR` | 设置、停放日志、调试日志的目录（默认 `%LOCALAPPDATA%\Stage Manager`） |
| `STAGEMANAGER_DEBUG` | 输出决策日志到控制台和 `debug.log`（上次的 `debug.prev.log`）；此时第二个实例传 `--debug-hang` 可卡住主线程 12 秒验证看门狗；`flight #N` 行（`debug.go: tripLog`）按窗口给出接管、起飞、到位、落地时刻，`AIR` 是空中接管的，`GROUND` 是等 `takeOffDelay` 的 |
| `STAGEMANAGER_SNAPSHOT_DIR` | `go test ./internal/app -run TestSnapshots` 把侧边栏和设置窗口渲染成 PNG |
| `MYGO_FRAME_STATS` | MyGo 把耗时超过 8ms 的帧的构建/布局/绘制/提交耗时打进日志（`start-stage-manager.bat` 会开） |

日志里值得先看的行：`flights: ... N frames in ..., longest gap ...`、`strip ...:`、`flight layer ...:`、`overview ...:`、`main thread: X took T`、`... took T: a 1ms, b 2ms`、`capture [...]`、`update: latest .../update: ...`（检查更新）、`lineup ...: tints N`（取色）、`lineup: ... clicked`、`strip ...: Explorer restarted, reserving the band again`。

## 测试

| 包 / 文件 | 覆盖 |
| --- | --- |
| `stage` | 舞台与侧边栏规则、`Prune`/`Insert`/`Move`/`Split` |
| `settings` | 归一化、旧设置迁移、保存与读取 |
| `i18n` | 四种语言字段齐全、格式动词一致 |
| `update` | 版本号比较、解析 `.version`（带 BOM、换行、`v` 前缀）与失败情形（限流、404、不是版本号的页面）、系统代理（`ProxyServer`/`ProxyOverride`）解析、经代理请求、代理失效时直连 |
| `app/layout` | 卡片布局、叠放、镜像、图标位置 |
| `app/tint` | 主色：橙/蓝标题栏 + 彩色代码的深色编辑器、白底、灰/黑/白、零星彩色字；OKLCH 换算；不同色相底色明度一致；锁屏纯色判定 |
| `app/lineup` | 舞台窗口列表的几何（放不下时“还有 N 个”）、卡片让出顶部、顺序稳定、点击/右键/关闭按钮发出的动作、关闭开关与概览时隐藏 |
| `app/stripview` | 无头渲染卡片与面板，经 `App.act` 截获动作；上一个舞台的标记跟随切换、关掉设置后消失 |
| `app/staged` | `AllStages`：`arrange` 把台前的卡片列在槽位里、切换不动卡片、开关来回；离场卡片在可视区外时 `reveal` 滚过去；台前卡片点击无反应、菜单里没有切换、只能排序；刚点卡片切过来的 `StagedBack` 秒内再点回到上一个舞台（到点、别的方式切换、设为 0、舞台已变时照旧震动）；半透明与灰度的像素 |
| `app/set` | 跨应用卡片的窗口顺序 |
| `app/corner` | 触发角几何、靠近程度、点击开概览 |
| `app/flights` | `around` 给被拖窗口让出的“洞” |
| `app/phases` | 显式状态机的迁移表：`trip` 与 `overview` 的合法路线、拒绝的迁移，`hold` 只能由持有者释放，`minimizeStep` |
| `app/iconfit`、`app/peek`、`app/update` | 图标裁边、peek 的按钮匹配、托盘红点图标 |
| `app/snapshot` | 需要 `STAGEMANAGER_SNAPSHOT_DIR`，否则跳过 |
| `app/perf` | `TestPerfIdle` 随普通测试跑；基准测试要 `-bench`，改了自绘窗口的绘制后跑一下对比每帧耗时 |
| `winapi/monitor` | 显示器几何与 DPI |

没有自动化测试、必须手动验证的：`catalog`、`parking`、飞行动画、窗口交接、跨显示器拖动、拖动卡片。清单见 `AGENTS.md` 的“测试”一节。

## 容易踩的坑

- 主线程不能做可能阻塞的事（`PrintWindow`、等待别的进程、长循环）。看门狗会在 5 秒后直接动手。
- 不要用锁“修”并发：后台结果用 `post`/`after` 回主线程；例外是 Win+Tab 的低级键盘钩子线程和最小化按钮的低级鼠标钩子线程。
- 隐藏窗口一律走 `parking.Service`，不要自己 `SetWindowPos` 移出桌面，否则崩溃后窗口回不来。
- 坐标：系统侧物理像素，MyGo 窗口内 DIP，换算只在 `strip.toScreen`、`mon.Scale()` 一类地方。
- 自绘窗口（侧边栏、触发角、概览、飞行层）走 `bridge.go` 的 `surface`：改了它们显示的状态要 `redraw()`（或只重画一个区 `redrawRegion`）；侧边栏卡片的位置、倾斜、抬起、淡入淡出走 `cardAnims` 里的 `ui.Animated` + `LivePose`/`LiveOpacity`，动画期间不重画；目标位置在布局（`layoutPass`）里对齐到设备像素（`strip.snap`），停在亚像素上整张卡片会发虚；输入一律在 `target` 上登记，别在画出来的元素上挂 `OnClick`（它们每次重画都是新元素，按下和松开之间被重建就丢了点击）。
- 整屏动画靠 MyGo 帧循环按显示刷新节奏要帧；飞行层空了以后要留 2 秒（`layerLinger`），不要在动画进行中显示整屏窗口。
- 拖动中的窗口上面不要压飞行层（系统很少把被压住的画面送上屏幕），用 `hole` 避开。
- 卡片显示的是静帧，停放中的窗口不会更新；`PrintWindow` 拍不到内容时退化成图标卡片。
- 舞台窗口列表的缩略图是 DWM 画在侧边栏窗口之上的：MyGo 的 tooltip、遮罩都盖不住它，位置只能每帧用 `placeThumbs` 同步；隐藏/移动侧边栏时要 `dropThumbs`。
- 取色用 `winapi.CaptureScreen` 读 DWM 合成后的屏幕，不要改用 `PrintWindow` 让应用重画：那会让应用闪一下。
- 联网只发生在 `app/update.go` 的 goroutine 和 `internal/update` 里；Go 默认只认环境变量代理，所以要自己 `winapi.SystemProxy()` 读系统代理，读不到时才直连。
