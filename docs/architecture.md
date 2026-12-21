---
title: 架构说明
permalink: /architecture.html
---

# 架构说明

## 组件分层

平台输入与窗口能力隔离在平台文件中，协议和状态管理由通用 Go 代码实现。MyGo 提供桌面和 Android 窗口；Android 无障碍服务作为原生资源打包。Windows 桌面端可用实体键鼠跨屏，Linux 桌面端使用触控板控制对端，X11 接收端优先使用 XTest，Wayland 或 XTest 不可用时使用 uinput。Linux 被控端按进入方向和沿边位置定位，向入口外移动时发送 leave 交还控制。Linux 主控端仅支持触控板。

| 区域 | 关键文件 | 职责 |
| --- | --- | --- |
| 界面 | main_windows.go、window_proc_windows.go、window_view_windows.go、tray_windows.go、paint_windows.go、companion.go | Windows 窗口与托盘、Android 触控板和移动 UI |
| 输入 | input_windows.go、input_android.go | 捕获、注入输入和 Android 服务桥接 |
| Linux 输入 | input_linux.go、xtest_linux.go | 动态加载 XTest，必要时通过 pkexec 配置 uinput |
| 屏幕 | screens.go、arrangement.go、crossing.go、display_link.go、board_windows.go | 显示器发现、排列、边界通道和坐标映射 |
| 会话 | link.go、protocol.go、transfer.go、receiver.go、discovery.go、trust.go | TLS、配对、发现、信任和重连 |
| 共享 | sharing.go、sharing_desktop.go | 剪贴板同步和文件传输 |
| 更新 | updates_desktop.go（MyGo 的 updater 插件）、mygo.json 的 updates | Windows 与 Linux 的签名清单检查、下载、安装、失败回滚 |
| 设置 | settings_desktop.go | 左栏分组、右栏卡片；「更新」分组读写 updater.json |
| Android | androidinput/ | 无障碍服务、TV 横幅和 Gradle 资源注入 |

## 连接流程

1. 接收端经 UDP 24808 周期广播设备名；主控端也可手动指定 IPv4。
2. 双方通过 TCP 24808 建立 TLS 1.3 会话。
3. 首次配对期间核对当前会话校验码并明确确认，之后保存对端公钥和角色。
4. 会话协商屏幕与能力信息，随后交换键鼠、心跳及可选共享事件。
5. 断线后清理按键状态。自动重连采用指数退避，最长间隔 30 秒，并只接受原设备身份。

## 屏幕和队列

显示器列表描述每块屏幕的边界和主屏标记。排列按设备身份保存，同机屏幕组保留组内偏移。跨屏边缘按实际相接区段计算，坐标在两端显示器坐标系中映射。实体主控最多协商 8 块显示器；移动端和旧协议退回主屏映射。

队列拥塞时合并连续鼠标位移以限制延迟；按键和按钮事件保持顺序。会话结束时清理仍按下的键。共享队列独立于输入队列，剪贴板上限 8 MiB、PNG 1600 万像素、单文件 512 MiB，接收文件先写临时文件再交给保存对话框。

进一步的协议边界见[安全与隐私](security.html)。
