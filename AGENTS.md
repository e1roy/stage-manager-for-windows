# AGENTS.md

给接手这个仓库的 agent 的上手说明。先读完这一页，再动代码。

## 一句话

Stage Manager for Windows：在 Windows 10/11 上复刻 macOS“台前调度”。当前应用留在舞台（桌面中央），其他应用按应用分组收进左侧侧边栏；**每台显示器各有一个舞台和侧边栏**。

## 先搞清楚哪些代码是活的

| 路径 | 状态 |
| --- | --- |
| `stage_mgr_go/` | **唯一在维护的实现**。纯 Go + [MyGo](https://github.com/egoist/mygo)，无 cgo、无 WebView。 |
| `StageManager/`、`installer/`、`start-stagebar.bat` | 旧的 C# WPF 版，已从工作区删除（git 中为 staged deletion）。不要复活，也不要照着它改。 |
| `.github/workflows/ci.yml` | **Go 版的 CI**：push 到 `main`、PR、手动触发时跑 build / vet / `mygo vet` / test，再 `mygo build` 并只把安装包留成 artifact；**推版本 tag 时自动发 release，只发布安装包**（见文末“打包”）。 |
| `.version`（根目录） | 一行版本号（如 `0.2.16`），运行中的应用靠读它的 raw 文件知道最新版本（`update.VersionURL`）。**每次发版必须和 `mygo.json` 的 `version` 一起改**，CI 会核对。 |
| `release-notes/<版本>.md` | 该版本的发布说明，中英双语。有它 `gh release create --notes-file` 就用它，没有则由 CI 自动生成。 |
| `README.md`、`README.zh-CN.md`（根目录） | 面向用户：功能、安装、用法、已知问题、致谢（英文/中文两版，改功能时要一起改）。构建、架构与调试在 `stage_mgr_go/README.md`。 |
| `其他项目参考代码/` | 第三方参考项目（StageManagerForWindows，C#），只读参考，**未纳入版本控制，不要 `git add`**。 |
| `docs/CODEMAP.md` | **动手改代码前先读**：逐文件的符号表、核心数据结构、启动/刷新/切换/拖动/概览/舞台窗口列表/检查更新的流程、常见改动落点、调试与测试地图。 |
| `docs/mac 台前调度动画曲线分析.md` | 从 macOS 录屏逐帧测出的切换动画：弹簧参数、弧线路径、与本项目的差别。改 `motion.go`、`flights.go` 的动画前可对照。 |
| `.codebuddy/plans/` | 之前做过的问题分析（如阴影跳变），排查同类问题前值得一读。 |
| `start-stage-manager.bat` | 本地一键：先 `--quit` 旧实例，再编译并启动 `build/windows-amd64/StageManagerForWindows.exe`。 |

## 常用命令

都在 `stage_mgr_go/` 下执行（需要 Go 1.27.3+，`GOTOOLCHAIN=auto` 会自动下载）：

```powershell
go build ./...                # 编译
go vet ./...
go test ./...                 # 单元测试 + 无头界面测试，几秒内跑完
go tool mygo vet .            # MyGo 的 UI 生命周期检查，改 UI 后必须跑
go run .                      # 开发运行
go tool mygo dev              # 改代码自动重编译重启
go tool mygo build            # 产出 build/windows-amd64/StageManagerForWindows.exe 和安装包
```

提交前至少保证 `go build ./... && go vet ./... && go test ./... && go tool mygo vet .` 全部通过。

## 安全地运行它（重要）

Stage Manager for Windows 会把**真实窗口**移到桌面外（“停放”）。开发调试时务必隔离：

```powershell
$env:STAGEMANAGER_APP_FILTER = "notepad,mspaint"   # 只管理这些 exe，不碰你自己的窗口
$env:STAGEMANAGER_DATA_DIR   = "$env:TEMP\stagebar-dev"  # 独立的设置和停放日志
$env:STAGEMANAGER_DEBUG      = "1"                 # 打印决策日志（debugf）
go run .
```

- 结束实例用 `StageManagerForWindows.exe --quit` 或 Ctrl+C，这样会把所有停放的窗口放回。**不要直接 kill 进程**；万一 kill 了，下次启动会按 `parked-windows.json` 日志恢复。
- `STAGEMANAGER_DEBUG` 开启时，第二个实例传 `--debug-hang` 会故意卡住主线程 12 秒，用来验证看门狗。
- `STAGEMANAGER_SNAPSHOT_DIR=<目录> go test ./internal/app -run TestSnapshots` 把侧边栏和设置窗口渲染成 PNG，不用启动应用就能看界面效果。
- 默认数据目录：`%LOCALAPPDATA%\Stage Manager`（`settings.json`、`parked-windows.json`、看门狗写的 `hang-*.log`）。

## 代码地图

逐文件的符号、核心数据结构、完整流程和“改什么动哪里”的对照表在 **`docs/CODEMAP.md`**；下面是压缩版。

```
stage_mgr_go/
  main.go            入口：单实例锁、--quit / --debug-hang、Ctrl+C、数据目录
  mygo.json          应用名、版本、图标、输出目录；mygo build 把版本写进 exe 的资源
  internal/
    winapi/    Win32 薄封装（syscall），无状态。新的系统调用加在这里；通用 DLL/proc 在 procs.go，专用的就近声明
      window.go       HWND/Rect/Point、窗口查询与移动、激活、z 序
      monitor.go      显示器枚举与几何、Scale()
      hooks.go        WinEvent 事件常量与 HookWinEvents
      keyboard.go     Win+Tab 低级键盘钩子（独立线程，只 post 回主线程；回调会被自己注入的按键重入，状态只用原子变量、不加锁，有单测）
      minbutton.go    最小化按钮的低级鼠标钩子（独立线程，按下时用 WM_NCHITTEST 问是不是 HTMINBUTTON，是台前窗口就吞掉这次点击、只 post 回主线程）；也截任务栏上台前窗口的按钮（`SetTaskbarTargets`，按钮位置由 `app/peek.go: aimTaskbar` 用 UI Automation 提前列出）
      pane.go         `NewPane`：不画任何东西、没有重定向位图也没有 D3D 的穿透窗口，只给 DWM 缩略图当宿主（飞行层下面放应用自绘阴影的 `uhwnd`），多大都不占显存（有单测）
      capture.go      PrintWindow 静帧、`CaptureScreen`（读 DWM 合成后的屏幕，舞台窗口列表取色用）；thumbnail.go 是 DWM 缩略图（自绘阴影、peek）
      taskbar.go      任务栏按钮（peek 用）；taskbarcorner.go 是 WindowsBuild / TaskbarCornerFree / IsTaskbar
      process.go（含打包应用的 AppUserModelID：PackageAppID / WindowAppID，取 UWP 图标用）/ version.go / locale.go；proxy.go 读注册表里的系统代理（SystemProxy）
    catalog/   枚举/过滤应用窗口，识别所属应用（含 UWP 宿主），应用显示名；STAGEMANAGER_APP_FILTER 在这里生效
    appshadow/ 自己画阴影的应用（目前只有企业微信）的阴影参数表：按 exe 名和窗口类查，激活/未激活各一套；纯数据，加应用只改这里（文件头写了测量和拟合方法，有单测对照实测值）
    parking/   停放/放回窗口 + 崩溃恢复日志（Park/Unpark/Rehome/Lift/Recover/CollectEscaped）
    stage/     纯逻辑：每台显示器的舞台、侧边栏分组与顺序（不认识窗口，有单测）；`Keep` 打开后侧边栏把舞台上的应用也列成一组，切换时没有卡片换位置（`AllStages`）
    settings/  设置读取、归一化、原子保存（有单测）
    i18n/      界面文字：简体中文、繁体中文、英文、日文各一张 Strings 表，FromLANGID 把 Windows 显示语言映射过来（有单测）
    update/    读 GitHub 上 `main` 的 `.version` raw 文件得到最新版本（`Latest`，不走 api.github.com，它对同一 IP 每小时只给 60 次）、比较版本号（`Newer`），只读不安装；proxy.go 解析 Windows 系统代理（v2rayN、Clash 设的那种），代理连不上时直连（有单测）
    app/       Stage Manager for Windows 本体，全部运行在 MyGo 主线程
      app.go          App/display/group/set 结构、Start、显示器同步、refresh、初始舞台、游离/逃逸窗口
      events.go       WinEvent 处理、前台跟随、点击壁纸、指针轮询、Win+Tab 打开概览
      drag.go         拖动窗口：拖到另一台显示器时那边的舞台让位、松手、拖进侧边栏、Win+Shift+方向键后的跟随
      carddrag.go     拖动卡片：松手去向（aim：回原位/侧边栏内排序/合并到另一张卡片/加入舞台/搬到另一台显示器的侧边栏）、让位布局、moveSet/reorder/merge；在另一张卡片上停 `mergeDwell` 才合并，拖过它的中线（`passCard`）它才让位
      filedrag.go     从其他应用拖着文件在卡片上停 `fileDwell`（500ms）就切换到它：用 MyGo 的 `OnFileDragHover` 只观察、不接收文件；卡片自己滑到静止的指针下不算“拖到”，否则切换后会来回跳（有单测）
      switch.go       舞台切换、真实窗口交接（handover）、切换排队/打断、卡片动作（action/request）
      motion.go       弹簧参数（ω/ζ）与窗口飞行的运动模型 `glide`：打断时继承位置和速度（有单测）；新动画从这里取弹簧，不要就地写参数
      flights.go      每台显示器一层的飞行层：静帧在卡片和舞台间飞行、阴影交接
      veil.go         起飞、落地时盖在窗口四周的屏幕截图：真窗口在它底下来去，再淡掉，阴影交接看不出来（有单测）
      bridge.go       MyGo 1.0 过渡层 `surface`：自绘窗口（侧边栏、触发角、概览、飞行层）分成若干“区”（`region`），各区从普通状态重画（`redrawRegion`，侧边栏的面板和舞台窗口列表用 `strip.redrawFront`；整体 `redraw` 先跑布局 `prepare` 再重画所有区，`prepare` 报告布局有没有变）；根元素接住指针、按各区登记的 `target` 分发（拖动走 `drag`/`release(canceled)` 回调）；测试里只在手动改了状态后用 `frame(tt)`，只发输入用 `tt.Frame()`；按 key 的补间 `to` 是带速度的弹簧、遵守 ReduceMotion；区重画中要改的 `ui.Animated` 用 `aim`/`jumpTo`/`soon` 推到下一帧
      strip.go        侧边栏窗口：摆放、AppBar、浮动显示/隐藏、点击穿透；收到 `TaskbarCreated`（Explorer 重启）后重新占位
      stripview.go    侧边栏界面：卡片、透视、悬停、拖动、右键菜单、悬停时右上角的关闭按钮（关掉整张卡片的窗口）、底部概览面板、上一个舞台的虚线框（`MarkPrevious`）、台前那张卡片的“幽灵”样式（`AllStages`：半透明加灰度、右下角绿色对钩，指针移上去或点击都左右震动一下；刚点卡片切过来的 `StagedBack` 秒内再点它则回到上一个舞台，`App.backTo`）
      autohide.go     浮动侧边栏给全屏应用、以及压住卡片的例外应用窗口让位（`AutoHideSidebar`，例外窗口在别处时照常能唤出）：`fullScreen` 判断全屏（`winapi/fullscreen.go`），事件驱动，`refresh` 兜底
      layout.go       纯几何：卡片布局、窗口叠放、图标位置、右侧镜像；`lean` 让所有卡片共用一个灭点（显示器竖直方向的中线，与 macOS 一致），`sight` 是视距（显示器长边的三分之一，屏幕越大越平缓），侧边栏、飞行层、概览画倾斜的窗口都要带上它，否则交接时会跳（有单测）
      livewindow.go   飞行中的窗口由 DWM 实时显示（`LiveFlights`，默认关）：每扇窗口一张缩略图，画在飞行层**下面**的 `uhwnd` 上，从后往前注册（后注册的在上）；飞行层画后面窗口的静帧、阴影和起飞的 veil 时让出前面实时窗口的位置（`uncovered`/`outside`，前面的窗口在淡出时按比例透出来）。DWM 缩略图不能倾斜，所以卡片附近仍飞静帧，先转平（`liveSpan.turn`）再换成实时画面（`liveSpan.share`）；`liveSpan` 随空中的窗口交给接管它的切换，不重新算，否则角度会跳。要避开被拖窗口（`hole`）时不用，缩略图没法挖洞（有单测）
      media.go        静帧（PrintWindow）与图标缓存、内存预算（Quality / LightFlights）
      rest.go         飞行静帧的闲置压缩：`restAfter` 没用过的飞行图无损压缩（flate）后放掉原图，悬停、切换、打开概览前由 `media.prepare` 在 goroutine 里解压；收起后把内存还给系统；GC 余量 `gcPercent`（有单测）
      idle.go         整屏窗口（飞行层、概览）隐藏 `idleAfter`（45s）后以 8×8 像素短暂显示、画两帧再隐藏，让 MyGo 把整屏大小的交换链缓冲换成小的（`idleWindow`：`hid`/`stop`/`shrink`）
      iconfit.go      裁掉图标四周透明边
      peek.go         任务栏缩略图 peek 时临时放回被停放的窗口
      lineup.go       舞台窗口列表：舞台有多个窗口时在侧边栏顶部列出它们的 DWM 实时缩略图（不用 PrintWindow），指针下的小框按 `lineupLift` 放大、缩略图同步；点击移到最前、悬停关闭、右键收进侧边栏；开关是 `StageList`
      tint.go         舞台窗口列表小框的底色：从屏幕上该窗口的缩略图取色，排除黑/白/灰后按色相直方图找主色，标题栏/状态栏一带加权，再在 OKLCH 里压成同样深的底色（纯逻辑，有单测）
      overview.go     “所有窗口”概览（类 Mission Control）：侧边栏底部按钮打开，铺开本显示器所有窗口（包括例外应用、置顶和最小化的窗口，`overviewWindows`），点选切换舞台；Win+Tab 时每个显示器各开一个（与 Windows 任务视图一致），任意一个收起时全部收起
      corner.go       左下角触发角：Win11 任务栏居中且关闭小组件时，在显示器左下角盖一个不抢焦点的小窗口，靠近时显示标记，点击打开概览；侧边栏在左侧时它与侧边栏底部的概览面板“合体”（`joined`）：面板贴到左边和任务栏顶，触发角与面板同宽，两个窗口一起显示、一起亮、一起按下，画成一个四角圆角的按钮
      glass.go        概览面板（及合体的触发角）的毛玻璃：面板从看不见到出现的那一刻，在 goroutine 里 `CaptureScreen` 截下按钮后面的屏幕，缩小后做三次盒式模糊（近似高斯，耗时与半径无关），面板和触发角各画它的一段；不透明度与模糊半径是设置项 `PanelOpacity` / `PanelBlur`（纯算法有单测）
      notice.go       Ctrl+Shift+D 的提示：窗口四周亮一圈描边、所在显示器底部弹出一条“应用名 已加入台前调度 / 从台前调度中移除”，绿色是加入、红色是移除，1.6s 后淡出；两个窗口都点得穿、不抢焦点
      controls.go     把 MyGo 自带控件的几个词（录制快捷键时的提示等）换成界面语言
      settingsview.go 设置窗口：左侧导航（`nav`，窗口窄于 `compactBelow` 时只留图标）列出通用/侧边栏/舞台/所有窗口/例外/快捷键/关于 七页，页名固定在内容上方；每行只有标题和控件，说明文字和各选项的解释放进标题后 ⓘ 的悬停提示（`form.title`），分组的说明同样（`form.group`）
      tray.go 托盘；debug.go 调试日志、看门狗、帧统计与主线程慢任务计时
      update.go       检查更新：启动 10s 后、之后每 6h 在 goroutine 里读 `.version`，有新版本时给托盘图标画红点、托盘菜单加第一项；设置窗口左侧导航的“关于”和页面按 `a.newer()` 画红点，页面同时显示本地版本和最新版本（`a.published`），旁边有立即再查一次的按钮（检查中置灰）
      *_test.go       无头测试：layout、lineup、stripview、staged、set、corner、flights、phases、iconfit、peek、update、snapshot、settingsview、perf（静止不要帧 + 基准测试）
```

## 核心流程：一次舞台切换

1. 触发：点卡片 → `stripview` 调 `a.request(actPick…)`；Alt+Tab/任务栏 → `events.onWinEvent` → `onForeground` → `settleForeground`；点壁纸 → `switchStage(d, nil, …)`。
2. `switch.go: switchStage` 算出 departing / arriving 窗口。若舞台已被占着（`a.busy()`：`a.hold` 是 `holdSwitch` 或 `holdOverview`），新请求放进 `a.queued` 并 `flights.interrupt`，空中的窗口带着当前速度掉头，不等待。
3. `media.depart` 备好静帧：离场窗口有旧静帧就直接用它起飞，过期的（`staleAfter`）在后台重拍，拍到后飞行画面和卡片原地换新；只有完全没有静帧的窗口才等，最多 150ms（卡死的应用不会拖住切换）。
4. 更新模型 `d.model.Switch` → `arrange` 重建 `d.sets` / `d.onStage` → `flights.run` 开始飞行。
5. `handover` 的回调在飞行中交接真实窗口：`takeOff`（停放离场窗口、激活到场窗口）→ `land`（放回到场窗口）→ `stop`/`done`（收尾，`runQueued` 执行排队的切换）。

另外每 1.5s 有一次兜底 `refresh`，事件驱动的 `refreshSoon` 负责即时响应。

## 必须遵守的约束

- **线程模型**：`App` 的所有状态只在 MyGo 主线程读写。后台 goroutine 的结果必须用 `post(fn)` / `after(d, fn)`（内部是 `mygo.RunOnMain`）回到主线程。WinEvent 钩子在主线程安装和回调。例外是低级键盘/鼠标钩子（`winapi/keyboard.go`、`winapi/minbutton.go`）：它们在自己的线程里跑消息循环，免得主线程一忙全系统打字、点击卡顿，回调里只 `post`；键盘钩子的回调会被它自己注入的按键重入，所以里面不能加锁或等待（状态用原子变量）。鼠标钩子要知道哪些是台前窗口，主线程把 `calm` 的副本放进 `calmShared`（原子指针，整份替换）。不要加锁来“修”并发，正确做法是回到主线程。
- **不要在主线程做可能阻塞的事**：`PrintWindow` 会等目标应用自己绘制，只能在 goroutine 里做并带超时。看门狗在主线程 5 秒无响应时会直接按日志放回所有窗口。
- **坐标**：与系统打交道一律是物理像素（进程是 Per-Monitor V2，`winapi.Rect`）；MyGo 在窗口内按 DIP 绘制（`ui.Rect`）。两者之间的换算集中在 `strip.toScreen`、`display.mon.Scale()` 一类地方，别在别处随手乘 DPI。
- **停放而不是最小化**：隐藏窗口一律走 `parking.Service`（移到同一显示器旁的桌面外，保持 DPI），每次变动写日志。绕过它直接 `SetWindowPos` 移走窗口，崩溃后窗口就回不来了。开启 `HideInactive` 时最小化台前窗口分两种（设置 `MinimizeToStrip`，默认关）：关着时交给 Windows，窗口进任务栏，`settleMinimize` 在舞台上没有别的窗口时换回上一个舞台（`Previous`），否则舞台不变、焦点若落到停放的窗口上就拉回舞台；打开时经 `events.go` 的异步还原再走正常切换，把所在舞台组合收进侧边栏并换回上一个舞台（台前窗口的最小化/还原动画因此一直关着，见 `events.go: syncCalm`，否则会先缩进任务栏再放大回来）。点标题栏的最小化按钮不走这条路：`HookMinButton`（只在 `MinimizeToStrip` 打开时装）在点击到达窗口前吞掉它，直接 `switchStage`，窗口不会先消失再出现；点任务栏上台前窗口的按钮也一样截下（`aimTaskbar`）；Win+Down、不回答 HTMINBUTTON 的自绘标题栏、任务栏按钮还没列出来时的点击仍走异步还原；其他最小化窗口仍交给任务栏。Win+D/Win+M 通过独立低级钩子 `HookWinDesktop` 清空受管理舞台，不切换还原；关闭隐藏非台前窗口时释放钩子。
- **显式状态机**：有先后顺序的生命周期用一个阶段枚举加迁移表表示，不要用几个布尔量拼：`switch.go` 的 `hold`（舞台归谁：无 / 切换 / 概览，`take`/`letGo`）、`flights.go` 的 `tripPhase`（`tripNext`）、`overview.go` 的 `overviewPhase`（`overviewNext`）、`events.go` 的 `minimizeStep`。`trip` 和 `overview` 的迁移一律走 `to(...)`，它拒绝表里没有的迁移，晚到的定时器和事件因此不会把阶段往回拨；`hold` 只能由持有者 `letGo`。新增阶段先改表，再在 `phases_test.go` 里补路线。
- **分层**：`winapi` 不持有应用状态；`stage` 不认识 HWND（规则改动先在 `stage` 里写测试）；纯几何放 `layout.go`。新逻辑放进对应层，别把 Win32 调用塞进 `stage`/`settings`。
- **例外应用不归舞台管**：`settings.Companions` 里的应用由 `App.listWindows` 分到 `a.free`，不进 `a.windows`，所以没有卡片、不拍静帧、不停放、不接管最小化。唯一的例外是概览：它要显示所有窗口，打开期间会给它们拍静帧并停放（全屏的不停放），收起时原样放回，舞台不变。重新列窗口一律用 `a.listWindows()`，不要直接调 `a.cat.Windows()`，也不要在各处零散判断例外。Ctrl+Shift+D（`events.go: toggleException`，用 MyGo 的 `GlobalShortcut` 注册，由 `syncHooks` 统一装卸；按键是设置项 `ExceptionKey`，空为不用，在“快捷键”页录制，录制期间先放开它）切换前台应用是不是例外。
- **依赖**：除 MyGo 外不引入第三方依赖，不用 cgo。Windows 专用文件加 `//go:build windows`。
- **设置**：新增设置项要同时改 `Settings`、`Default()`、`Normalize()`（如有范围）、`Equal/Clone`（如是引用类型）、`settingsview.go` 和 `applySettings`。
- **界面文字**：用户看得到的字一律走 `a.tr()`（`i18n.Strings`），不要在代码里写死中文。新增文字要在 `i18n.Strings` 加字段并补齐四种语言，`TestComplete` 会检查缺失和格式动词是否一致。设置里语言为空表示跟随 Windows 显示语言。

## 代码风格

- 注释用英文完整句子，说明“为什么”和与 macOS/Windows 行为的对应关系，而不是复述代码。参考 `switch.go`、`flights.go` 的写法。
- 命名短而具体（`park`、`fg`、`air`、`landing`），常量旁注明取值理由（如 `takeOffDelay`）。
- 文档（README、本文件、`docs/CODEMAP.md`）用中文。改了用户看得见的行为了：同步两份根 README 的功能列表；新增/移动/改名了文件或流程：同步本文件的代码地图和 `docs/CODEMAP.md`。

## 测试

- 有单测的：`stage`、`settings`、`i18n`、`update`、`winapi/monitor`，以及 `app` 下的 `layout`、`lineup`、`tint`、`stripview`（无头渲染，通过 `App.act` 截获卡片动作）、`staged`（台前卡片、滚动到离场卡片、`arrange` 的分组、拆开台前的组）、`set`、`corner`、`flights`、`phases`（显式状态机的迁移表）、`iconfit`、`peek`、`update`（红点图标）、`snapshot`（要 `STAGEMANAGER_SNAPSHOT_DIR`）、`settingsview`（设置改动不重建页面、焦点不丢）、`perf`（`TestPerfIdle` 断言静止时不再要帧；`-bench` 测每帧耗时）。
- `catalog`、`parking`、飞行动画、窗口交接**没有自动化测试**，改动后需要手动验证：
  - 固定模式和浮动模式各切换几次，包括快速连点打断正在进行的切换；
  - 多显示器（不同 DPI）下切换、把窗口拖到另一台显示器、把窗口拖进侧边栏；
  - 拖卡片到桌面 / Shift+点击合并舞台，右键拆开组合；
  - `--quit` 和强杀后重启，确认所有窗口都回到桌面。
- 动画类问题（闪烁、阴影跳变）靠录屏逐帧看，参考 `.codebuddy/plans/阴影嘭跳变分析_*.md` 的方法。

## 当前进行中 / 已知问题

- 飞行起飞与落地时窗口阴影“嘭”一下跳变：飞行代理的假阴影与真实 DWM 阴影在交接帧叠加。点卡片切换已用 `veil.go` 解决（见下面“起飞、落地的阴影交接”），Alt+Tab、拖动和概览还没有。相关代码在 `flights.go`（`takeOffDelay`、`landingDelay`、`ownShadow`、`shade`）和 `switch.go` 的 `handover`；改这里的时序要录屏逐帧确认。
- 侧边栏显示的是离场时的静帧（Windows 不绘制桌面外的窗口）；`PrintWindow` 拍不到内容的窗口显示为带图标的磨砂卡片。
- 2026-11-03 23:46 桌面停了约 66 秒，Explorer 因 `Windows.UI.Xaml.dll` 崩溃（0xc000027b）；日志里没有拍过外壳窗口，也没有证据表明是我们引起的。曾试过不给 explorer.exe 的窗口（文件资源管理器）拍静帧，但那样它们没有缩小/放大的飞行动画，得不偿失，已撤回。排查同类问题时注意：除了下面 Win+Tab 钩子锁死的那次，`hang-*.log` 里主线程都停在 `GetMessageW`（空闲，不是被我们的代码占住），看门狗报的“卡死”多半是桌面级的消息停滞，不是 Stage Manager 自己卡。
- Win+Tab 钩子：回调里发 `SendInput` 时，Windows 会在同一线程上重入回调（用户很快松开 Tab 就会赶上）。以前持锁发送，重入时自己等自己，钩子线程和关闭流程都永久卡死。现在状态全用原子变量，`held` 在发送前置位，自己发的键用 `dwExtraInfo`（`maskTag`）标记并直接放行。别在钩子回调里加锁、等待或做任何会阻塞的事。
- 以管理员权限运行的窗口，非管理员的 Stage Manager for Windows 可能无法移动或激活。
- Edge 等 Chromium 窗口放回后变成方角、没有阴影：它停放期间自己重算了边框（`WM_NCCALCSIZE`），而 Chromium 找不到所在显示器时会把整个窗口都当成客户区，DWM 就当它没有边框。现在放回（`parking.go` 的 `land`/`homeFlags`）在边框尺寸与停放前不同时（`parked.reframed`，比 `winapi.FrameSize`）带 `SWP_FRAMECHANGED`，让应用按落点重算；没变的窗口不带，免得应用白白重排重画（微信落地时边框闪不是它引起的，见“落地时窗口四周闪”一条）。补送、恢复等不知道原边框的路径仍一律带。判断方法：`DWMWA_EXTENDED_FRAME_BOUNDS` 与 `GetWindowRect` 完全相等（正常窗口两侧和底部各有几像素看不见的缩放边框）。
- 落地时窗口四周闪一圈细框（浅色窗口如微信最明显）：Windows 11 给每个窗口画一圈描边（`#757575`、40% 不透明，200% 缩放下 2 像素，叠在窗口后面的背景上，激活与否相同），`PrintWindow` 的静帧里没有它，飞行画面又盖住了真的那圈。现在飞行画面自己画（`flights.go` 的 `frameLine`、`shade.line`，卡片处为 0、窗口处为 1），与真窗口重叠时让出最外一圈（`layer.draw` 的 `edge`）；宽度取 `winapi.FrameBorder`。微信落地时边框闪是阴影交接造成的，见下面“起飞、落地的阴影交接”。概览（`overview.go`）同样处理；系统设置里给窗口边框上了强调色时颜色对不上。
- `PrintWindow` 会把窗口左、右、下的系统边框（200% 缩放下 2 像素）填成浅灰 `#F3F3F3`，屏幕上看不到这个颜色（那里是 DWM 的描边）；所以 `winapi.Capture` 把描边这一圈整个裁掉，静帧只含描边以内的画面，`flights.go: drawStill`（飞行和概览共用）再按描边宽度画进窗口框内侧，像素与真窗口一一对应。留着这圈，深色窗口飞行时侧边有一条白线；宽度对不上（裁了不缩进，或缩进了没裁），落地时画面会缩放几像素，看起来“收缩一下”。
- 窗口圆角：Windows 11 是 8px，Windows 10 是直角（`winapi.RoundsWindows`，按内部版本 22000 区分）。卡片、飞行、概览里的窗口画面都从 `stillRadius` / `tileRadius` 取圆角，不要就地写数字，否则落地时四角会跳一下。Windows 11 上最大化、贴靠的窗口也是直角，应用还能自己要求直角或小圆角（`winapi.CornerRadius`）：窗口一端的差别记在 `shade.square`，随飞行渐变到卡片的圆角。用窗口区域自绘边框的应用读不到真实圆角，按 8px 画（企业微信实测就是 8px）。
- 起飞、落地的阴影交接（`veil.go`）：飞行层重画到屏幕上的时间与系统移动窗口差 0–2 帧，两者的阴影没法在同一帧里交换，差一帧就两层叠加（变黑）或都没有（变白）；而且系统给深色窗口画的阴影比浅色窗口深得多，飞行阴影只有它的约 40%（浅色约 83%），时机对准了也会跳。所以不再追求同一帧：交接前截下窗口四周的屏幕（`takeVeil`）原样盖上，真窗口在它底下来去，然后淡掉——落地 `veilIn` 120ms，起飞 `veilOut` 60ms、飞行阴影同时淡入。起飞那张在拍静帧时就提前截（`foresee`），不多等。截图只留窗口外面的部分（`punch`）：窗口自己的像素要抠掉，否则窗口缩小飞走后原位会留下一圈旧画面（起飞连描边一起抠，落地留着描边）；侧边栏卡片那一列（`cardColumn`）也抠掉、旁边渐变，否则让位的卡片会被截图盖住、像冻住一样。**实测**（微信深色模式、200% 缩放、120Hz，白底逐帧录屏，“闪”指比静止阴影深 25% 以上，或先变浅 20% 以上再恢复）：之前 24 次往返落地闪 15、起飞闪 3，单帧跳变中位数约 90%；现在 30 次往返落地 0、起飞 0，单帧跳变 8–9%。更早一版（起飞截图没提前）24 次里起飞有 1 次出现一帧很暗，原因未查明，之后没再出现。代价：落地晚约 80ms，这期间窗口四周的画面是静止的。只把飞行阴影自己淡出不行：真阴影是一帧内整个出现的，淡得越多跳得越大。试过也不行的：重画后再移动、帧开始时移动、`DwmFlush` 对齐、用窗口区域裁剪（`layer.cut`）。拖动窗口或 Alt+Tab 跟随的切换（`hole`/`below`）截图会过时，仍用裁剪；概览也没有用 veil。改这里要逐帧录屏、多跑几轮再下结论。
- 概览盖在真窗口、卡片上时（起飞前、落地后）自己不画阴影和描边（`drawTile` 的 `over`），否则两层阴影叠在一起会跳一下。应用自绘的阴影：在 `appshadow` 表里的由飞行和概览直接画，不在表里的飞行时用 DWM 缩略图实时照搬（`ownShadow`），概览里没有。微信用的是系统标准阴影（与同尺寸普通窗口逐像素相同），不需要定制。未处理：点选的窗口一律按激活阴影落地，而 Chromium 这类自绘边框的窗口始终是未激活的阴影。
- 飞行层、概览这类整屏窗口上，不要给会转动或移动的画面套圆角裁剪（`style.Overflow(style.Clip)` 加 `Radius`）：MyGo 的 GPU 渲染器每帧重做裁剪蒙版，5K 屏上每张约 100ms，一次切换从 50 帧掉到 5–15 帧。圆角直接给 `ui.Image` 的 `Radius`。`BenchmarkFlights` 只测 CPU 构建，看不出这种问题；改飞行画法后要看 `debug.log` 里 `flights:` 的帧数。
- 拖动窗口时，飞行层不能压到被拖窗口下面：那样系统很少把飞行层的画面送上屏幕，约 700ms 只有 30–40 帧。现在飞行层留在最上层，每帧避开被拖窗口所在的区域（`flights.go` 的 `hole`），看起来像从它下面飞过。`STAGEMANAGER_DEBUG` 下每次飞行结束记一行 `flights: ...: N frames in ..., longest gap ...`，排查卡顿先看这一行。
- 动画卡顿的排查（`STAGEMANAGER_DEBUG`，`start-stage-manager.bat` 还会打开 `MYGO_FRAME_STATS=1`）：
  - `flights:` / `strip ...:` / `flight layer ...:` / `overview ...:` 行给出帧数、最长间隔（及当时进度或状态）、最长构建时间；`main thread: X took T` 列出占住主线程超过 8ms 的任务；`... took T: a 1ms, b 2ms` 是切换准备阶段的分步计时；`mygo: frame ... took` 是 MyGo 单帧的构建/绘制/提交耗时。
  - 整屏动画一律通过 `surface.redraw()` 驱动 MyGo 的帧循环：MyGo 1.0 会按显示刷新节奏要帧（D3D11 和内存绘制都有），不要自己写 DwmFlush 限速循环，也不要用 `Painter.AnimationFrame` 拼自绘动画。
  - 显示整屏的飞行层要 10–15ms（首次约 50ms），隐藏也要约 10ms：飞行层空了以后留 2 秒（`layerLinger`），启动时、拖卡片开始时提前显示（`standBy`），别在动画进行中显示。
  - 拖卡片时别让其他卡片响应悬停（会按原尺寸截图）；侧边栏内排序时卡片留在侧边栏窗口里画，只有拖出去（加入舞台、去另一台显示器）才交给飞行层。
  - 高分屏上原尺寸截图很大，设置里的“高分屏上减轻动画负担”（`LightFlights`，默认开）按 100% 缩放的清晰度截飞行用的图。
- 点击到起飞之间不要等：切换在 `commit` 之前侧边栏还是旧的，这时再点会点到旧卡片。以前离场窗口的静帧超过 2 秒就等重拍，5K 屏上的实测每次都等满 150ms 超时，最后还是用旧图。按下和松开之间卡片换成了另一张（`hit.slot`）、指针没离开原处时，点击算给现在那张，否则这次点击会丢。
- 飞行落进指针下的卡片时，卡片不能马上响应悬停（`cardState.quiet`）：飞行画面还要在上面盖 `landingDelay`，底下的卡片先放大，飞行画面一撤就会“跳一下、弹出来”。等舞台空闲（`busy` 为假）并且指针移动超过 `stirred` 才放大，期间照常响应点击。
- 拍静帧（`PrintWindow` + `PW_RENDERFULLCONTENT`）会让部分应用闪一下，已确认的有 JetBrains IDE。IDEA 打开“查找引用”等弹窗时，前台会先切到弹窗（`SunAwtWindow`），约 10ms 后又切回主窗口（`SunAwtFrame`）。`events.go: onForeground` 原来会把主窗口当成“刚离开的窗口”去拍静帧，导致每次打开弹窗都闪。现在焦点只在同一进程内移动时不拍（`sameProcess`）。以后新增拍照时机时，不要在用户正在用的、舞台上的窗口上随便拍；`STAGEMANAGER_DEBUG` 下每次拍照都会记一行 `capture [...]`，可以用来排查。
- “侧边栏显示所有舞台”（`settings.AllStages`，默认关）：`stage.Display.Keep` 打开后，台前的应用也是侧边栏里的一张卡片（`set.staged`），切换时离场的应用回自己的槽位、不再占被点卡片的槽位，新应用追加在最下面；台前那张卡片画成“幽灵”（`StagedOpacity` 不透明度、`StagedGray` 灰度，由 `stripview.go` 的 `card` 画）。注意：①`d.sets` 此时包含台前的卡片，凡是“侧边栏里等待的卡片”的逻辑要用 `d.waiting()` 或跳过 `staged`（概览、浮动模式显示条件、周期性刷新静帧都已处理）；②台前窗口的静帧不能周期性重拍（会让 JetBrains 之类的应用闪），只靠离场时拍的那张和指针靠近侧边栏时的 `freshenStage`；③离场卡片的槽位可能在可视区外，`reveal` 在飞行前滚到它（`layout.go: scrollTo`）；④（徽章）MyGo 在倾斜的父层里再反向旋转不会抵消，所以对钩徽章不放进窗口层，而是自己算位置（`turnedPoint`）、自己转半个角；⑤MyGo 的 `Opacity` 是逐图形相乘，叠放的窗口会互相透出来，所以“幽灵”的窗口层用 `Cache()` 当成一张图再整体淡出；`Grayscale()` 只有开关，没有程度，所以灰度是在原图上叠一张灰度副本、按 `StagedGray` 设不透明度；⑥拆开台前的组（`App.split`）不能先改模型再切换：切换可能被丢弃（显示器不归我们管）或被后来的请求接管，模型里舞台就碎成几张“幽灵”卡片。所以 `Split` 跟着请求走（`switchRequest.split`），在 `commit` 里和 `Switch` 同一刻生效；离场的应用从 `heading(d)` 里去掉，正在加入舞台的应用照样加入；⑦点卡片切换（`pick` 发出带 `picked` 的请求）在 `commit` 时记下 `display.pickedAt` 和当时的舞台 `display.picked`，别的方式切换清空它；`StagedBack`（秒，默认 10，0 为关闭）内、舞台仍是那时的舞台，点台前卡片改为 `actPick` 上一个舞台（`switch.go: backTo`），否则照旧震动；期间指针移上去不震动、光标是手形，到点时 `v.after` 补一帧让光标恢复。飞行动画与窗口交接没有自动化测试，改这里要手动验证（见“测试”）。
- 舞台窗口列表（`lineup.go`）的缩略图是 DWM 画在侧边栏窗口之上的：MyGo 画的 tooltip 和遮罩都盖不住它，位置只能每帧用 `placeThumbs` 同步，隐藏时 `dropThumbs`。小框的底色靠 `winapi.CaptureScreen` 读 DWM 合成后的屏幕（不要用 `PrintWindow`，那会让应用重画、闪）；侧边栏不在屏幕上、飞行中、概览中不取色，锁屏时读到纯色就保留旧色。
- 概览面板的毛玻璃（`glass.go`）是面板出现那一刻截的静态画面：面板显示期间后面的内容变了不会跟着变；纯色背景（`blank`）不截。DWM 只能模糊整个窗口，面板只是侧边栏窗口的一部分，所以自己截屏模糊；截屏时机必须在面板还没画出来时（`strip.frosted`），否则会把面板自己截进去。
- 飞行中的实时画面（`livewindow.go`，`LiveFlights`）不要注册在飞行层自己的窗口上：DWM 缩略图会盖住那个窗口画的一切，前面的小窗口、卡片图标、阴影都看不见。在 Windows 11（26200，200% 缩放）上实测：同一窗口上后注册的缩略图在上，更新位置不改变顺序；缩略图自带圆角；也自带窗口描边（半透明），所以与真窗口重叠时要把描边那圈裁掉（`show` 的 `line`），否则两层叠加变深。锁屏时 `CaptureScreen` 读不到东西，可以对承载缩略图的窗口用 `PrintWindow`（`PW_RENDERFULLCONTENT`）来查。Windows 10 和录屏逐帧效果还没有验证：飞行层比缩略图晚 0–2 帧上屏，让出的位置和交叉淡化在移动的边缘可能错开，要录屏看。
- 切换被打断、接管它的切换还在等静帧（`media.depart` 解压或拍照，最多 150ms）时，空中的窗口要留在飞行层上（`flights.handedOver`），等它起飞再交过去；以前当场清掉，窗口会消失，再从桌面外飞进来。
- 舞台清空后把前台交给桌面（`deskTakes`）要在窗口停放之后才判断，不能在请求切换时就定下来：等静帧、等另一台显示器的飞行期间，用户可能已经去了别的窗口。
- 检查更新是唯一的联网行为：只在 `app/update.go` 的 goroutine 里发请求（15s 超时），`go run` 没有版本号或关掉 `CheckUpdates` 时不联网；代理要自己读 `winapi.SystemProxy()`，Go 默认只认环境变量代理。新增联网功能先想想是否真的必要。
- 内存：大头是飞行静帧（5K 屏上每个窗口约 10 MB）。不要用 `ui.Bitmap.ReleasePixels` 省内存：MyGo 的窗口空闲 2 秒就丢掉纹理（`TrimIdle`），下一帧要从 CPU 像素重传，会在主线程上解码而掉帧。`STAGEMANAGER_DEBUG` 下每次收起静帧记一行 `memory: ...`。
- 显存：MyGo 的窗口隐藏后仍留着交换链缓冲（5K 屏每张约 57 MB，一般两张），`TrimIdle` 只放纹理。新增整屏窗口时：只放 DWM 缩略图的用 `winapi.NewPane`；要画东西的接上 `idleWindow`，显示前 `stop()`、隐藏后 `hid()`。缩小必须画两帧、相隔 0.5 秒以上：MyGo 把尺寸变化当成正在拖边框，第一帧仍用旧的大缓冲，之后那帧才换（`idleSettle`），少画一帧显存不降反升。缓冲放掉后的首次切换，起飞前多约 10ms，动画开头偶尔掉一两帧（测得约 10 次里 2 次，间隔 18–22ms），已知并接受。

## Git

- 主分支 `main`，提交信息用 `feat:` / `fix:` / `chore:` / `wip:` 前缀。
- 不要提交 `stage_mgr_go/build/`、`*.exe`、`其他项目参考代码/`、`.codebuddy/`（已在 `.gitignore`）。`.claude/skills/` 是团队共用的 Claude skill，随仓库提交。
- `.bat` 文件保持 CRLF（见 `.gitattributes`），且 bat 里有中文，开头需要 `chcp 65001`。

## 打包

如无明确说明，发布时把 `stage_mgr_go/mygo.json` 的 `version` 加 `0.0.1`（最小递增）提交，然后打 tag 推上去：

```powershell
git tag 0.2.15
git push origin 0.2.15
```

**发版要同时改两处：`stage_mgr_go/mygo.json` 的 `version` 和根目录的 `.version`**（只有版本号一行，如 `0.2.15`），放在同一个提交里。应用检查更新读的是 `main` 上的 `.version`，所以它一到 `main` 用户就会看到“有新版本”，而安装包要等 CI 发完 release 才有。推荐顺序：先只推 tag（`git push origin 0.2.15`，这会带上它指向的提交，但不动 `main`），等 release 发出来，再 `git push origin main`。

CI（`.github/workflows/ci.yml`）会 build / vet / test、`mygo build` 打包，再只把安装包按 `StageManagerForWindows.Setup.<版本>.amd64.exe` 命名，用 `release-notes/<版本>.md` 作说明发成 release；便携版不进入 artifact 或 release。

- `.version`、`mygo.json` 的 `version` 和 tag 三者必须一致，否则 CI 直接失败（前两者每次 push 都核对，tag 只在推 tag 时核对）（`0.2.15` 和 `v0.2.15` 都认；已有 release 用的是不带 `v` 的）。
- 没写 `release-notes/<版本>.md` 也能发，只是说明退化成 GitHub 自动生成的英文条目，发完手改一下即可。
- 不想发版、只想打包：push 到 `main`、开 PR 或者手动 `workflow_dispatch`，产物在 run 的 artifact 里。


## 设计原则

- Avoid unnecessary secondary labels anddescriptions. Let the layout do the explaining. 避免不必要的次级标签和描述。让布局本身来说明。

