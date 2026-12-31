<p align="center">
  <img src="stage_mgr_go/resources/icon.png" width="128" height="128" alt="Stage Manager for Windows 图标">
</p>

<h1 align="center">Stage Manager for Windows</h1>

<p align="center">
  把 macOS 的“台前调度”带到 Windows。
</p>

<p align="center">
  <strong>简体中文</strong> · <a href="README.md">English</a>
</p>

<p align="center">
  <a href="https://github.com/e1roy/stage-manager-for-windows/releases"><img src="https://img.shields.io/github/v/release/e1roy/stage-manager-for-windows" alt="最新版本"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/e1roy/stage-manager-for-windows" alt="MIT 许可证"></a>
  <img src="https://img.shields.io/badge/platform-Windows%2010%2F11-0078D4" alt="Windows 10/11">
</p>

https://github.com/user-attachments/assets/f4daac9c-b26c-4e96-9bc8-a819a0c0be8e

在 Windows 上还原 macOS 的台前调度，连切换的手感也向 Mac 看齐。

- **动画对齐 Mac**：逐帧分析 macOS 录屏，对齐飞行的曲线和弧线。[看看怎么测的](docs/mac%20台前调度动画曲线分析.md)
- **不改变习惯**：Alt+Tab 和任务栏照常使用。
- **多显示器**：每台显示器各有自己的舞台。
- **窗口原样回来**：大小和位置都不变，退出后全部回到桌面。

## 安装

从 [Releases](https://github.com/e1roy/stage-manager-for-windows/releases/latest) 下载安装包，双击运行。支持 64 位的 Windows 10 和 11，不需要管理员权限。

> [!NOTE]
> 安装包没有签名，Windows 可能提示“未知发布者”，点“仍要运行”即可。

## 开始使用

启动后，点屏幕边上的卡片就能切换应用。把卡片拖到桌面上，两个应用就会一起留在台前；把卡片拖到另一张卡片上停一下再松手，它们会合成一组。拖着文件在卡片上停一下，那个应用就会来到台前，接着把文件放进去即可。按 Win+Tab 可以看到所有窗口。

侧边栏的位置、大小和其他习惯都可以调整，左键点托盘图标打开设置。游戏之类不想被收起的应用，加到“例外”里就好，也可以在它的窗口里按 Ctrl+Shift+D（可以在“快捷键”里修改），再按一次移出，窗口描边和底部的提示会告诉你结果：红色是移除，绿色是加入台前调度。

## 使用前了解

- 卡片上是窗口收起时的画面，不会实时更新；部分游戏和受版权保护的视频只能显示图标。
- 以管理员身份运行的应用，可能无法被收起或切换。
- 拍下窗口画面时，少数应用可能会闪一下，例如 JetBrains 的 IDE。

## 隐私

不收集任何数据。应用只会联网到 GitHub 检查新版本，可以在设置里关掉。

## 反馈与参与

遇到问题或有想法，欢迎提 [Issue](https://github.com/e1roy/stage-manager-for-windows/issues)。想参与开发，请看[开发文档](stage_mgr_go/README.md)，里面有完整的功能说明和构建方法。每个版本的变化见[发布说明](release-notes/)。

## 致谢

本项目源自 [@renkai9418](https://github.com/renkai9418) 的 [stage-bar](https://github.com/renkai9418/stage-bar)，界面使用 [MyGo](https://github.com/egoist/mygo) 构建。部分功能参考了 [@wangzzyy](https://github.com/wangzzyy) 的 [fork](https://github.com/wangzzyy/stage-manager-for-windows)，例如合并卡片、拖着文件切换应用。感谢他们的工作。

以 [MIT 许可证](LICENSE)开源。
