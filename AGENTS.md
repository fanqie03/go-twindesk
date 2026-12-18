# Go TwinDesk 开发说明

## 项目目标

Go TwinDesk 是一款轻量的局域网跨设备键鼠共享工具，使用 Go 与 MyGo 构建。优先控制常驻内存、安装包体积和后台资源使用。桌面端支持托盘常驻、设备自动发现、多设备屏幕排列、可信配对、自动重连、剪贴板与文件传输。通信使用 TLS 1.3。参考 Deskflow 的跨屏交互、inukaasith/twindesk 的产品方向和 egoist/mygo-music 的 MyGo 桌面技术，本项目维护自己的通信协议。

仓库为 GitHub 私有仓库 `fanqie03/go-twindesk`。当前代码版本由 mygo.json 标记为 0.5.0。

## 平台与角色

| 平台 | 主控能力 | 被控能力 | 备注 |
| --- | --- | --- | --- |
| Windows x64 | 实体键鼠，最多四台对端 | 接收键鼠 | Win32 桌面程序，支持系统托盘与登录启动 |
| macOS arm64 / amd64 | 实体键鼠跨屏、触控板 | 辅助功能接收键鼠 | 操作系统需要授予输入监控和辅助功能权限 |
| Android ARM64 / ARMv7 | 手机和平板触控板、TV 遥控器 | 无障碍服务接收键鼠 | UI 需适配手机、平板和电视焦点导航 |
| iOS arm64 | 前台触控板和文字输入 | 不提供系统级键鼠接收 | 真机安装需要签名 |

Android UI 根据可用宽度适配手机和大屏。手机采用纵向布局，平板或横屏宽屏采用左右分栏，电视端使用 Leanback 启动入口和遥控器焦点导航。维护 Android 页面时要同时考虑触屏、方向键、确认键和返回键操作。

## 功能优先级与状态

会话确认的功能顺序如下。现有代码和 README 已覆盖这些能力，后续改动应保持此顺序并优先完成真机验证。

### P0

- 可视化屏幕排列，拖动设备调整相邻方向。
- 可信设备管理，配对后保存公钥并允许撤销信任。
- 网络中断后自动重连，重新连接时验证设备身份。
- macOS 实体键鼠主控，与 Windows 双向跨屏。

### P1

- Windows 与 macOS 间同步文字和 PNG 剪贴板内容。
- Android 被控模式，通过无障碍服务接收指针、手势和基础文本输入。
- Windows 与 macOS 登录时启动。
- 桌面和移动端 UI 优化，并适配 Android 手机、平板和 TV。

### P2

- 通过局域网连接发送文件。
- 检查 GitHub Release 并校验更新资产后升级。

## 架构和关键文件

- `main_windows.go`、`window_proc_windows.go`、`window_view_windows.go`、`tray_windows.go`、`paint_windows.go`：Windows 入口、消息分发、窗口搭建和托盘界面。
- `board_windows.go`、`layout.go`：多设备屏幕排列、方向与坐标映射。
- `control_darwin.go`、`input_darwin.go`：macOS 实体输入捕获与注入。
- `companion.go`、`mobile.go`：移动端和 macOS 触控板界面。
- `input_android.go`、`androidinput/`：Android 无障碍接收支持及其平台资源。
- `link.go`、`protocol.go`、`transfer.go`、`receiver.go`：TLS 会话、帧协议、心跳与事件传输。
- `discovery.go`：局域网 UDP 设备发现。
- `trust.go`：可信设备和身份材料持久化。
- `sharing.go`、`sharing_desktop.go`：剪贴板同步和文件传输。
- `updates_desktop.go`：桌面端 GitHub Release 检查和更新。
- `mygo.json`：应用版本、标识符和移动平台配置。
- `.github/workflows/mobile.yml`：移动平台构建流程。
- `scripts/build_all.py`：一键多平台构建、移动端工作流调度和产物汇总脚本。`docs/`：用户指南、架构、安全与构建文档以及 GitHub Pages 项目站点。`assets/`：项目品牌图形。

## 协议和资源约束

- TCP 24808 使用 TLS 1.3 承载会话，UDP 24808 用于局域网发现。发现广播目前针对私有 IPv4 子网。
- 通过会话校验码完成首次配对，配对后以公钥和角色保存设备信任。
- 心跳用于检测断线。自动重连使用指数退避，最多等待 30 秒，并且只接受已信任的原设备身份。
- 文字和 PNG 剪贴板单次上限为 8 MiB，PNG 限制为 1600 万像素。单个文件上限为 512 MiB，接收使用临时文件。
- 优先复用缓冲区，避免高频事件路径分配大对象。托盘后台状态应保持低 CPU 和内存占用。不要为了常驻功能引入体积较大的通用运行时或依赖，除非有明确需求。
- 更新流程需验证资产大小和 SHA-256，并保留失败回滚能力。

## 开发约定

- 修改前先沿用现有平台分层和协议实现，保证旧配置和已配对设备能够继续使用。跨平台代码需使用 Go build tags 隔离平台 API。
- 新增或修改的关键逻辑要写清楚中文注释，说明协议约束、平台限制、资源生命周期或不直观的决策。注释应解释原因，避免逐行复述代码。
- 保持依赖和构建产物精简。不要把签名密钥、配对私钥或个人配置写入仓库。
- UI 改动需保留键盘、触屏和 Android TV 遥控器的可操作性。
- 变更跨版本协议、存储格式、设备身份或更新流程时，检查旧版本兼容与中断恢复行为。

## 构建和本地检查

仓库 `go.mod` 指定 Go 1.27.3 和 MyGo beta.12 依赖。Windows x64 常用命令如下：

```powershell
go test ./...
go vet ./...
go build -trimpath -ldflags '-s -w -H=windowsgui' -o dist/TwinDesk.exe .
```

跨平台构建需要相应工具链。macOS/iOS 需要 macOS 与 Xcode，Android 需要 JDK 21、Android SDK 和 NDK，并按 `README.md` 设置 `TWINDESK_RES` 与 Gradle 初始化资源。`mygo.json` 当前将 iOS 配置为 unsigned。

## 交付状态与待验证事项

仓库包含 Windows、macOS、Android 和 iOS 构建代码，`dist/v0.4.0/` 留有各平台构建产物。提交功能实现不等同于完成实体设备验收。仍需在对应设备上验证 Windows 与 macOS 双向跨屏、Android 手机/平板/TV 的遥控体验、剪贴板与文件传输并发、长时间运行的内存占用，以及更新失败回滚。iOS 真机包需要正式签名，macOS 发布包还需公证。

更完整的用户操作说明、协议限制和平台构建步骤以仓库 `README.md` 为准。
