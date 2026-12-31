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

https://github.com/user-attachments/assets/f4daac9c-b26c-4e96-9bc8-a819a0c0be8e


macOS Stage Manager, recreated on Windows right down to how switching feels.

- **Moves like the Mac**: the flight curve and arc are matched to a macOS recording, frame by frame. [See how it was measured](docs/mac%20台前调度动画曲线分析.md) (in Chinese)
- **Keeps your habits**: Alt+Tab and the taskbar work as usual.
- **Multiple displays**: each one has its own stage.
- **Windows come back as they were**: same size, same place, and all back on the desktop when you quit.

## Install

Download the installer from [Releases](https://github.com/e1roy/stage-manager-for-windows/releases/latest) and run it. It works on 64-bit Windows 10 and 11, and doesn't need admin rights.

> [!NOTE]
> The installer isn't signed, so Windows may warn about an unknown publisher. Click "Run anyway".

## Getting started

Once it's running, click a card at the edge of the screen to switch apps. Drag a card onto the desktop to keep two apps on stage together, or hold it over another card for a moment and let go to group the two. Drag files onto a card and wait a moment: its app comes on stage, ready for you to drop them. Press Win+Tab to see every window.

Left-click the tray icon to open the settings, where you can change the strip's position, size and behavior. If there are apps you'd rather leave alone, such as games, add them under Exceptions, or press Ctrl+Shift+D (you can change it under Shortcuts) with the app in front; press it again to bring the app back. A red or green outline and a short message confirm the change.

## Good to know

- Cards show each window as it looked when it stepped aside, not a live view. Some games and protected videos show only an icon.
- Apps running as administrator may not step aside or switch properly.
- A few apps, such as JetBrains IDEs, may flicker briefly when their picture is taken.

## Privacy

No data is collected. The app only goes online to check GitHub for a new version, and you can turn that off in the settings.

## Feedback and contributing

Found a problem or have an idea? [Open an issue](https://github.com/e1roy/stage-manager-for-windows/issues). If you'd like to work on the code, the [developer guide](stage_mgr_go/README.md) (in Chinese) has the full feature reference and build instructions. The [release notes](release-notes/) cover what changed in each version.

## Acknowledgements

This project grew out of [stage-bar](https://github.com/renkai9418/stage-bar) by [@renkai9418](https://github.com/renkai9418), and its interface is built with [MyGo](https://github.com/egoist/mygo). Some features, such as grouping cards and switching apps while dragging files, draw on [@wangzzyy](https://github.com/wangzzyy)'s [fork](https://github.com/wangzzyy/stage-manager-for-windows). Thanks to them all.

Released under the [MIT License](LICENSE).
