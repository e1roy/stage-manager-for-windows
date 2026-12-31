<p align="center">
  <img src="stage_mgr_go/resources/icon.png" width="128" height="128" alt="Stage Manager for Windows icon">
</p>

<h1 align="center">Stage Manager for Windows</h1>

<p align="center">
  macOS Stage Manager, on Windows.
</p>

<p align="center">
  <a href="README.zh-CN.md">简体中文</a> · <strong>English</strong>
</p>

<p align="center">
  <a href="https://github.com/e1roy/stage-manager-for-windows/releases"><img src="https://img.shields.io/github/v/release/e1roy/stage-manager-for-windows" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/e1roy/stage-manager-for-windows" alt="MIT License"></a>
  <img src="https://img.shields.io/badge/platform-Windows%2010%2F11-0078D4" alt="Windows 10/11">
</p>


<p align="center">
  <a href="https://github.com/user-attachments/assets/d7c72abf-a951-44b9-9254-7b855a17b556">▶ Demo video</a>
</p>

<p align="center">
  <img src="docs/screenshot.png" width="100%" alt="One app in the middle of the screen, the rest tucked away on the left">
</p>

## What it does

Only the app you're using stays on the desktop. Everything else is grouped by app into cards along the screen edge; click a card to switch to it. Each display has its own stage and its own strip, and Alt+Tab and the taskbar keep working.

| At a glance | |
| --- | --- |
| **Platform** | Windows 10 / 11, 64-bit |
| **Install** | Installer from [Releases](https://github.com/e1roy/stage-manager-for-windows/releases/latest), no admin rights needed |
| **Interface** | 简体中文, 繁體中文, English, 日本語 — follows the Windows display language by default |
| **Network** | Only checks GitHub for new versions; can be turned off |
| **License** | [MIT](LICENSE) |

## Features

### The stage and the strip

- **One stage, one strip per display.** Windows belong to the display they're on, and stay beside it when parked, so they never change DPI.
- **By default the windows of one app share a card** (up to three stacked layers) and come and go together; cards shrink as they multiply, then the strip scrolls. Windows you minimize yourself go to the taskbar, not the strip.
- **Switching** works by clicking a card, Alt+Tab, the taskbar, or opening a new window. Windows fly between card and stage; a click during a switch queues rather than drops the request. Clicking the wallpaper clears the stage (Settings → Stage, on by default).
- **Fixed or floating** (Settings → Sidebar, fixed by default): Fixed reserves a screen edge so maximized windows don't cover the strip; Floating shows while there's room, steps aside when covered, and comes back when the pointer reaches that edge. **Left or right, and on or off, per display** (Settings → General); a right-hand strip mirrors the 3D tilt, stacking direction and icon corners. Width, icon size, spacing, vertical position, 3D tilt, animation speed and quality are global sliders.
- **The previous stage** gets a dashed outline in the chosen highlight color (white when the highlight is off), so you can find your way back after a detour. Settings → Sidebar, on by default.
- **Hide windows off the stage** is on by default; turning it off makes the strip a list only and gives the native Windows shortcuts back.
- **Minimize**: by default a minimized window goes to the taskbar as in Windows, and the previous stage returns if nothing is left on the stage. **Minimize sends the stage to the sidebar** (Settings → Stage, off by default) sends the whole stage group to the strip instead and brings back the previous stage; clicks on the title-bar minimize button and the taskbar button are intercepted so the window doesn't first shrink into the taskbar.
- **Win+D / Win+M** clear the stages on every managed display without activating anything; pressing Win+D again leaves them tucked away until you pick a card.

### Cards and grouping

- **Two apps on the stage at once**: drag a card onto the desktop, Shift-click it, or use its right-click menu. Windows are not tiled or resized; each keeps its own place.
- **Right-click a card** to switch to it, add it to the stage, split a group, or close its windows. **Hover a card** and click the round × at its top right to close the app; a card of several apps closes all of their windows.
- **List every stage in the strip, the current one too** (Settings → Sidebar, off by default) keeps the cards in place as you switch: the app on stage keeps its slot as a translucent, grayed "ghost" with a green check; opacity and grayscale are adjustable, and hovering or clicking it just shakes it to say it's already open — except right after you switched to it by its card, when another click takes you back to the stage before (within 10 seconds by default; adjustable, or off). The app leaving the stage returns to its own slot, new apps join at the bottom, and the strip scrolls to a slot out of view. The on-stage card can be split too.
- **Separate windows of the same app** (Settings → Stage, off by default): every window gets its own card and stage, so one click brings back just that window. Apps in the "Apps that keep their windows together" list below it still share one card — File Explorer by default. Add them from running apps or an exe, or use the card's right-click menu, which appears only with this setting on.
- **Exceptions** (Settings → Exceptions): apps Stage Manager leaves alone. Their windows stay on the desktop, get no card and never go to the strip, and opening one leaves the stage as it is — for games, or tools opened briefly such as the TortoiseSVN and TortoiseGit commit dialogs, both listed by default. Add programs from running apps or by browsing an exe, or press **Ctrl+Shift+D** to add the app in front, and again to take it back onto the stage. The shortcut is system-wide, so apps that use the same keys do not get them while Stage Manager runs.
- **Full screen**: in floating mode the strip stays hidden on a display while a full-screen app or an exception is in front there (Settings → Sidebar, on by default).
- **Packaged apps** such as Calculator and Photos wear the icon the Start menu and taskbar show for them.
- **Nothing gets lost.** Off-stage windows are parked just outside the desktop rather than minimized, so they keep their size and state. Every move is journaled: quitting or signing out puts them all back, after a crash the next start restores them from the journal, and the watchdog does the same if the UI thread stops responding. A taskbar thumbnail peek brings one home for a moment, and the tray menu can recover windows that ended up off-screen.

### Dragging and multiple displays

- **Drag a window to another display** and it joins the stage there, with that stage making room; Win+Shift+Arrow moves are followed too. **Drop a window into a strip** to send its app there.
- **Drag a card up or down** to reorder the strip, with the other cards making way as you go.
- **Drag a card into another display's strip** to move the app there without opening it.

### Seeing all your windows

- **Stage window list** (Settings → Sidebar, on by default): when the stage holds more than one window, small live DWM thumbnails are listed top to bottom at the top of the strip, numbered 1/N with the active one highlighted. Each tile is tinted with the main color its window shows (black, white and gray left out), so windows of one app with different title bar colors tell apart. Click one to bring it to the front, hover for its close button, right-click to send its app to the strip. If they don't fit, a "N more" tile opens the overview.
- **All Windows overview**, like Mission Control: spreads out every window on the display; click one to switch to it, hover for its close button, or press Escape. Three ways in: Win+Tab (every display at once, as Task View does; press again to put them back), the panel at the bottom of the strip, or a button over the display's bottom-left corner — only where a centered Windows 11 taskbar leaves that corner free.
- **Frosted panel.** Its opacity and background blur are settings. With the strip on the left and the corner free, the panel and corner button join into one rounded button flush with the screen's left and bottom edges, shown, lit and pressed together. The highlight color for both is picked under Settings → All Windows.

### Settings, tray and updates

- **Settings**: left-click the tray icon. Six panes down the left — General, Sidebar, Stage, All Windows, Exceptions, About — with one row per setting, explanations behind the ⓘ next to each title, and changes applied as you make them.
- **Tray menu**: Recover off-screen windows, Settings, Restart, Quit; Restart and Quit both put every window back first, then Restart starts the app again. `StageManagerForWindows.exe --quit` does the same for a running instance.
- **Updates**: 10 seconds after launch, then every 6 hours, the app reads the one-line `.version` file on GitHub's `main` branch. It only notifies, never downloads or installs: a newer release puts a red dot on the tray icon, in the tray menu and on the About pane, where the local version sits beside the latest one with Check now and Download. Turn it off under Settings → About.
- **Under the hood**: pure Go + [MyGo](https://github.com/egoist/mygo), no cgo and no WebView2; Win32 for the system, Direct3D 11 for the UI.

## Install

Download the installer from [Releases](https://github.com/e1roy/stage-manager-for-windows/releases/latest) and run it. No admin rights needed. Works on Windows 10 and 11 (64-bit).

> [!NOTE]
> The installer isn't signed, so Windows may warn about an unknown publisher. Click "Run anyway".

## How to use

| I want to… | Do this |
| --- | --- |
| Switch apps | Click a card, or use Alt+Tab / the taskbar as usual |
| See every window | Win+Tab, the panel at the bottom of the strip, or the bottom-left corner button; click one to switch, hover for its close button |
| See the stage's windows | The numbered thumbnails at the top of the strip: click to bring forward, right-click to send to the strip |
| Close an app from the strip | Hover its card and click the round ×; a group card closes all its windows |
| Put two apps on the stage | Drag a card onto the desktop, or Shift-click it |
| Split a group | Right-click its card |
| Clear the stage | Click the wallpaper |
| Move an app to another display | Drag its card into that display's strip (or drag its window over there) |
| Open settings | Left-click the tray icon |
| Restart / quit | Right-click the tray icon → Restart / Quit |
| Update | Settings → About → Check now, or Download when the red dot appears |

**Where settings live**

| Pane | What's there |
| --- | --- |
| General | Language, open at login, per-display strip on/off, side and Identify; recover off-screen windows |
| Sidebar | Fixed/Floating style, width, icon size, spacing, card position, 3D perspective; stage window list, previous-stage outline, list every stage (opacity, grayscale) |
| Stage | Hide windows off the stage, click desktop to clear, minimize to the sidebar, separate windows of the same app and its exception list, animation speed/quality, lighter animation on high-DPI displays |
| All Windows | Win+Tab, panel width/height/opacity/blur, corner button width, highlight color |
| Exceptions | Apps left alone |
| About | Local and latest version, Check now, automatic update checks |

## Known issues

- Cards show a still from the moment the window was tucked away; parked windows aren't drawn by Windows, so they don't update live.
- Some games and DRM-protected video can't be captured, so their card shows only the icon on a frosted background; the same happens for a DWM thumbnail that gets no picture.
- Capturing a still can make a few apps flicker (JetBrains IDEs are known); focus moving inside one process no longer triggers a capture.
- Apps running as administrator may not be movable or activatable by a non-elevated Stage Manager.
- Always-on-top windows stay above the stage and aren't managed.
- The stage window list's tile tint is read from the screen, so it doesn't refresh while the strip is off-screen.
- The frosted panel is a snapshot of what was behind it when it appeared: changes behind it while it stays open won't show through.
- Flight take-off and landing can show a brief shadow "pop" where the flying proxy's shadow meets the real DWM shadow.

## Build it yourself

Requires Go 1.27.3 or newer (`GOTOOLCHAIN=auto` downloads it); MyGo's version is in `go.mod`.

```powershell
git clone git@github.com:e1roy/stage-manager-for-windows.git
cd stage-manager-for-windows\stage_mgr_go
go run .
```

The full check-and-build cycle:

```powershell
go build ./...
go vet ./...
go test ./...
go tool mygo vet .
go tool mygo build        # build/windows-amd64/StageManagerForWindows.exe + installer
```

`go tool mygo dev` rebuilds and restarts on changes; `start-stage-manager.bat` at the repo root does the same for a real run with debug logs and frame stats on.

| Document | For |
| --- | --- |
| [stage_mgr_go/README.md](stage_mgr_go/README.md) | Architecture, safe debugging (`STAGEMANAGER_APP_FILTER`, `STAGEMANAGER_DATA_DIR`, `STAGEMANAGER_DEBUG`), build and packaging |
| [docs/CODEMAP.md](docs/CODEMAP.md) | Where each behavior lives and what to change together |
| [AGENTS.md](AGENTS.md) | Rules and constraints for contributors |
| [release-notes/](release-notes/) | What changed in each version, in Chinese and English |

[Issues](https://github.com/e1roy/stage-manager-for-windows/issues) and PRs welcome.

## Other

No data collection. The only network access is reading the `.version` file on GitHub to check for a new release; turning off update checks stops it. [MIT License](LICENSE).

## Acknowledgements

Forked from [renkai9418/stage-bar](https://github.com/renkai9418/stage-bar) — thanks to [@renkai9418](https://github.com/renkai9418) for the original work. Built with [MyGo](https://github.com/egoist/mygo).
