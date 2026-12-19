---
title: 变更记录
permalink: /changelog.html
---

# 变更记录

## 未发布

- Windows 面板的本机地址改为多行只读框：虚拟网卡多时自动换行、超出可滚动，默认出口地址排在最前，也能选中单个地址复制给对端。
- 移除 macOS 与 iOS 的源码、打包配置和文档说明：缺少实体设备与签名条件，无法验收。
- Windows 面板新增独立的「共享」区：「剪贴板同步」按钮始终可点并以 ○/● 与品牌色标示开关状态，「发送文件…」在选中设备后启用，两者与托盘菜单共享同一状态。
- 打包改用 `mygo build`：exe 与 APK 的图标来自 `mygo.json` 的 `assets/icon.png`，资源管理器不再显示默认图标。
- Windows 面板、标题栏图标、托盘图标与 Android 头部统一使用 `brand.go` 按站点 `twindesk-mark.svg` 复刻的品牌图形。
- 新增 `Build packages` 工作流：Windows x64 / ARM64 与 Android ARM64/ARMv7 打包，推送 `v*` 标签时自动发布 Release。
- 新增 Windows ARM64 构建：`input_windows_amd64.go` 改为 `input_windows.go`（两种架构 INPUT 结构同为 40 字节），更新器按进程架构选择 `TwinDesk-windows-x64.zip` 或 `TwinDesk-windows-arm64.zip`。
- 站点恢复 Jekyll 构建，各页固定输出 `*.html`，修复文档链接跳到首页的问题。

## 0.5.0

- 增加跨平台显示器布局协商和动态屏幕坐标映射。
- 改进桌面端屏幕排列、方向切换及 Windows 窗口布局。
- 增加多平台构建汇总脚本和测试覆盖。
- 更新 Android 与移动端控制体验。

## 0.4.0

- 提供桌面端与移动端构建配置。
- 增加可信设备、断线重连、桌面剪贴板与文件传输、Release 更新等能力。
- 增加 Android TV 焦点导航与无障碍接收支持。
