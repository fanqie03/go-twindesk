---
title: 变更记录
permalink: /changelog.html
---

# 变更记录

## 0.5.3

- 更新机制改用 MyGo 的签名更新：`mygo build` 用 `mygo.json` 里 `updates` 的公钥对应的私钥签名每个平台的归档与 `update-<平台>.json`，客户端只接受签名通过的版本，不再依赖本机 GitHub CLI 登录，也不再自己解压 zip、改名替换 exe。Windows 与 Linux 桌面端共用同一条链路。
- 检查节奏改为启动后不久一次、之后每天一次；手动检查收进主面板右上角的「设置 → 更新」，托盘菜单的「设置…」进入同一个窗口，开发构建不会后台检查。
- 新增「设置」窗口：左栏搜索框与分组导航，右栏为卡片式内容，分为「系统」「共享」「更新」三组；「更新」组可开关自动检查与自动下载、显示上次检查时间与当前版本，并提供「检查更新」按钮。
- 更新窗口显示版本说明、下载进度，可跳过此版本或稍后提醒；装好后提示重启进入新版本，新版本启动失败会自动还原上一个版本。
- 支持增量更新：`mygo build` 会为最近几个版本生成差分包，客户端优先只下差分包，失败回退全量。
- 更新说明取自本文件的版本小节，图标取自 `mygo.json` 的 `assets/icon.png`。
- Windows 面板的本机地址改为多行只读框：虚拟网卡多时自动换行、超出可滚动，默认出口地址排在最前，也能选中单个地址复制给对端。
- 移除 macOS 与 iOS 的源码、打包配置和文档说明：缺少实体设备与签名条件，无法验收。
- Windows 面板新增独立的「共享」区：「剪贴板同步」按钮始终可点并以 ○/● 与品牌色标示开关状态，「发送文件…」在选中设备后启用，两者与托盘菜单共享同一状态。
- Linux 桌面端改为用 Release 里的 `install.sh` 安装到 `~/.local/share`（并注册应用菜单项），装进用户目录后可自更新；`deb`、`rpm` 与 `PKGBUILD` 仍随发布提供，由系统包管理器升级，这类安装会显示更新不可用。
- Linux 缺少 uinput 权限时，pkexec 失败提示改为读取内嵌脚本写出的临时文件路径，不再假设安装包里带着 `setup-linux-uinput.sh`。
- 打包改用 `mygo build`：exe 与 APK 的图标来自 `mygo.json` 的 `assets/icon.png`，资源管理器不再显示默认图标。
- Windows 面板、标题栏图标、托盘图标与 Android 头部统一使用 `brand.go` 按站点 `twindesk-mark.svg` 复刻的品牌图形。
- 新增 `Build packages` 工作流：Windows x64 / ARM64、Linux amd64 / arm64 与 Android ARM64/ARMv7 打包，推送 `v*` 标签时由 Windows 与 Linux 作业签名并上传归档与清单，随后把 deb/rpm/zip/APK 附到同一个草稿 Release。
- 新增 Windows ARM64 构建：`input_windows_amd64.go` 改为 `input_windows.go`（两种架构 INPUT 结构同为 40 字节），更新按平台清单分发 `windows-amd64` 与 `windows-arm64`。
- 站点恢复 Jekyll 构建，各页固定输出 `*.html`，修复文档链接跳到首页的问题。


## 0.5.2

- 更正 Windows exe、Linux/Android 下载包大小和 Windows 托盘常驻内存说明，并补充 Ubuntu 解压后执行权限的处理步骤。
- Linux 被控端新增跨屏辅助光标，可穿透点击并异步跟随最新位置，减少虚拟机中的光标拖尾。
- Linux 接收端逐条处理鼠标移动、按键和拖动，保留跨屏返回与点击顺序。
- X11 使用 XTest，Wayland 使用 uinput 绝对坐标设备显示鼠标位置。
- 修复 Windows 多设备控制时按 F12 返回后，另一设备可能立即重新接管的问题。

## 0.5.0

- 增加跨平台显示器布局协商和动态屏幕坐标映射。
- 改进桌面端屏幕排列、方向切换及 Windows 窗口布局。
- 增加多平台构建汇总脚本和测试覆盖。
- 更新 Android 与移动端控制体验。

## 0.4.0

- 提供桌面端与移动端构建配置。
- 增加可信设备、断线重连、桌面剪贴板与文件传输、Release 更新等能力。
- 增加 Android TV 焦点导航与无障碍接收支持。
