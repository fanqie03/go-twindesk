# Go TwinDesk 开发说明

## 项目目标

Go TwinDesk 是一款轻量的局域网跨设备键鼠共享工具，使用 Go 与 MyGo 构建。优先控制常驻内存、安装包体积和后台资源使用。桌面端支持托盘常驻、设备自动发现、多设备屏幕排列、可信配对和自动重连。通信使用 TLS 1.3。参考 Deskflow 的跨屏交互、inukaasith/twindesk 的产品方向和 egoist/mygo-music 的 MyGo 桌面技术，本项目维护自己的通信协议。

仓库为 GitHub 私有仓库 `fanqie03/go-twindesk`。当前代码版本由 mygo.json 标记为 0.5.1。

仓库维护 Windows（x64 与 ARM64）、Linux（amd64 与 arm64）和 Android 平台。macOS 与 iOS 的源码和打包配置已删除（缺少实体设备与签名条件，无法验收），不要再恢复这些平台的构建入口。

## 平台与角色

| 平台 | 主控能力 | 被控能力 | 备注 |
| --- | --- | --- | --- |
| Windows x64 | 实体键鼠，最多四台对端 | 接收键鼠 | Win32 桌面程序，支持系统托盘与登录启动 |
| Windows ARM64 | 实体键鼠，最多四台对端 | 接收键鼠 | 同源代码，`input_windows.go` 的 INPUT 布局两种架构一致 |
| Linux amd64 / arm64 | 触控板主控 | uinput 接收键鼠 | X11 与 Wayland 均可作为接收端；首次运行 setup-linux-uinput.sh 配置专用组 |
| Android ARM64 / ARMv7 | 手机和平板触控板、TV 遥控器 | 无障碍服务接收键鼠 | UI 需适配手机、平板和电视焦点导航 |

Android UI 根据可用宽度适配手机和大屏。手机采用纵向布局，平板或横屏宽屏采用左右分栏，电视端使用 Leanback 启动入口和遥控器焦点导航。维护 Android 页面时要同时考虑触屏、方向键、确认键和返回键操作。

## 功能优先级与状态

会话确认的功能顺序如下。现有代码和 README 已覆盖这些能力，后续改动应保持此顺序并优先完成真机验证。

### P0

- 可视化屏幕排列，拖动设备调整相邻方向。
- 可信设备管理，配对后保存公钥并允许撤销信任。
- 网络中断后自动重连，重新连接时验证设备身份。
- Windows 实体键鼠主控，与 Android 触控板互连。

### P1

- Android 被控模式，通过无障碍服务接收指针、手势和基础文本输入。
- Windows 登录时启动。
- 桌面和移动端 UI 优化，并适配 Android 手机、平板和 TV。

### P2

- 签名更新：MyGo 的 updater 插件检查签名清单并安装，支持增量包与启动失败回滚。
- Windows 剪贴板同步与局域网传文件：面板按钮、托盘菜单和拖放三个入口共用一套状态，功能可用但真机验证仍未完成。

## 架构和关键文件

- `main_windows.go`、`window_proc_windows.go`、`window_view_windows.go`、`tray_windows.go`、`paint_windows.go`：Windows 入口、消息分发、窗口搭建和托盘界面。
- `board_windows.go`、`layout.go`：多设备屏幕排列、方向与坐标映射。
- `companion.go`：Android 触控板与 TV 界面。
- `input_windows.go`（x64 与 ARM64 共用）、`input_android.go`、`androidinput/`：Windows 输入注入、Android 无障碍接收支持及其平台资源。
- input_linux.go：Linux uinput 接收端、自动发现和 Windows 面板结构对应的 MyGo 桌面界面。
- scripts/setup-linux-uinput.sh：一次配置 uinput 内核模块和专用 uinput 用户组；不授权读取 /dev/input。
- `link.go`、`protocol.go`、`transfer.go`、`receiver.go`：TLS 会话、帧协议、心跳与事件传输。
- `discovery.go`：局域网 UDP 设备发现。
- `trust.go`：可信设备和身份材料持久化。
- `sharing.go`、`sharing_desktop.go`：桌面端剪贴板同步与文件传输，含面板按钮状态同步。
- `updates_desktop.go`：Windows 与 Linux 共用，注册 MyGo 的 updater 插件（`startUpdates`/`checkUpdates` 在 `App.Run` 前接好）；更新配置在 `mygo.json` 的 `updates` 段。
- `settings_desktop.go`：桌面端「设置」窗口（左搜索 + 分组导航、右栏卡片），分「系统」「共享」「更新」三组，「更新」组读写插件偏好并触发 `updater.CheckForUpdates`；入口是面板「⚙ 设置」按钮与托盘「设置…」，`openSettings` 钩子定义在 `sharing.go`。
- `mygo.json`：应用版本、标识符、打包图标（`assets/icon.png`，同时是 Windows exe 图标与 Android 启动图标）、Android TV 横幅配置和签名更新的 `updates`（公钥、GitHub 仓库、增量版本数）。
- `.github/workflows/build.yml`：Windows、Linux 与 Android 打包流程；推送 `v*` 标签时由 `mygo build -upload` 签名并上传归档、清单与增量包到草稿 Release，其余平台的包随后附到同一个草稿，由人确认后发布。
- `.github/workflows/pages.yml`：用 Jekyll 构建 `docs/`，并校验各页 `.html` 与站内链接。
- `scripts/build_all.py`：本机 Windows 构建 + GitHub Android 产物汇总。
- `docs/`：Jekyll 站点，`_config.yml` 定义布局与 `permalink`，各页 Markdown 顶部带 `permalink` 前置数据。`assets/`：项目品牌图形。

## 协议和资源约束

- TCP 24808 使用 TLS 1.3 承载会话，UDP 24808 用于局域网发现。发现广播目前针对私有 IPv4 子网。
- 通过会话校验码完成首次配对，配对后以公钥和角色保存设备信任。
- 心跳用于检测断线。自动重连使用指数退避，最多等待 30 秒，并且只接受已信任的原设备身份。
- 优先复用缓冲区，避免高频事件路径分配大对象。托盘后台状态应保持低 CPU 和内存占用。不要为了常驻功能引入体积较大的通用运行时或依赖，除非有明确需求。
- 更新走 MyGo 的签名更新：`mygo build` 用 `updates.publicKey` 配对的私钥签名归档与 `update-<平台>.json`，客户端只装验签通过的版本，签名绑定应用标识、平台与版本。签名私钥只在 CI Secret 与离线备份里，不进仓库；换掉私钥或公钥都要同步更新客户端与 CI，否则已安装的客户端会停止接收更新。Windows 与 Linux 各自按架构清单分发（`windows-amd64`/`windows-arm64`/`linux-amd64`/`linux-arm64`），更新归档是 tar.gz，`TwinDesk-windows-*.zip` 只用于手动下载。只有 `mygo.Updater.Enabled()` 为真（非开发构建、安装目录可写）才后台检查：Windows 的 exe 目录、Linux 经 `install.sh` 装进 `~/.local/share` 均满足，deb/rpm/PKGBUILD 装的不可写，设置窗口里会显示为不可用。
- 未验证的共享通道（剪贴板 8 MiB、PNG 1600 万像素、单文件 512 MiB）保持原有上限，改动前先确认不会被误当作已交付能力。

## 开发约定

- 修改前先沿用现有平台分层和协议实现，保证旧配置和已配对设备能够继续使用。跨平台代码需使用 Go build tags 隔离平台 API。
- 新增或修改的关键逻辑要写清楚中文注释，说明协议约束、平台限制、资源生命周期或不直观的决策。注释应解释原因，避免逐行复述代码。
- 保持依赖和构建产物精简。不要把签名密钥、配对私钥或个人配置写入仓库。
- UI 改动需保留键盘、触屏和 Android TV 遥控器的可操作性。
- 改动文档时新增 `docs/*.md` 并带 `title`、`permalink` 前置数据；站点由 Jekyll 在 CI 构建，不要提交生成后的 HTML 页面（`docs/index.html` 是手写的独立页面，例外）。
- 剪贴板与文件的入口要保持一致：面板按钮、托盘菜单项、拖放都走 `clipEnabled` 与 `selectedPeer`，新增入口必须同步 `syncShareButtons`。剪贴板按钮始终可点（无目标时提示选设备），发送文件按钮仅在选中设备后启用。
- 品牌图形只在 `brand.go` 维护：它按站点 `docs/assets/twindesk-mark.svg` 的 128 格几何现场光栅化，`paint_windows.go` 的 `paintBrandMark`、`icon_windows.go` 的窗口图标、`trayIcon()` 与 Android 头部都引用它。站点 logo 改动时要同步修改 `brand.go` 的常量与绘制顺序，并用 `BRAND_ASSET=1 go test -run TestBrandAssets` 重新生成 `assets/icon.png`（exe 与 APK 的图标来源）。
- 变更跨版本协议、存储格式、设备身份或更新流程时，检查旧版本兼容与中断恢复行为。

## 构建和本地检查

仓库 `go.mod` 指定 Go 1.27.3 和 MyGo beta.12 依赖。Windows 常用命令如下（ARM64 把平台换成 `windows/arm64`）：

```powershell
go test ./...
go vet ./...
$env:MYGO_UPDATER_PRIVATE_KEY = Get-Content <mygo-update.key>
mygo build -platform windows/amd64 --skip-installer -o dist
Copy-Item dist/windows-amd64/go-twindesk.exe dist/TwinDesk.exe -Force
```

带签名私钥构建时，`mygo build` 额外产出 `go-twindesk-<版本>-windows-<架构>.tar.gz` 与 `update-windows-<架构>.json`（Linux 同理产出 `-linux-<架构>.tar.gz`、`install.sh`、deb/rpm 与 `update-linux-<架构>.json`）；`CHANGELOG.md` 缺少当前版本小节会直接报错，因为清单的更新说明取自那里。

exe 的图标、清单和版本信息来自 `mygo.json` 的 `icon: assets/icon.png`，只有 `mygo build` 会生成并链接 `.syso`；裸 `go build` 产物能跑但没有图标。改了 `brand.go` 后跑 `BRAND_ASSET=1 go test -run TestBrandAssets` 重新生成 `assets/icon.png`（Windows exe 图标与 Android 启动图标同源）。

Android 需要 JDK 21、Android SDK 和 NDK，并按 `docs/build.md` 设置 `TWINDESK_RES` 与 Gradle 初始化资源。

发版只靠标签：先改 `mygo.json` 的 `version` 和 `CHANGELOG.md` 的对应小节，再 `git tag vX.Y.Z && git push origin vX.Y.Z`（标签与版本不一致时工作流会失败）。Windows 与 Linux 作业都用 `mygo build -upload` 签名并把归档、`install.sh`、清单、增量包和 `SHA256SUMS` 传到该标签的草稿 Release，Android 作业随后附上 APK，`attach` 作业补齐 zip、deb、rpm 并合并校验和；草稿不会自动发布，确认资产后执行 `gh release edit vX.Y.Z --draft=false --latest`。需要仓库 Secret `MYGO_UPDATER_PRIVATE_KEY` 与 `mygo.json` 的 `updates.publicKey` 配对。手动触发只产出 Actions 构建产物。

站点用 Jekyll 构建，改动后本地可跑 `bundle exec jekyll build --source docs --destination _site` 验证。

## 交付状态与待验证事项

仓库包含 Windows、Linux 与 Android 构建代码。提交功能实现不等同于完成实体设备验收。仍需在对应设备上验证 Windows 跨屏与触控手感、Linux X11/Wayland 输入注入、Android 手机/平板/TV 遥控、剪贴板与文件传输并发、长时间运行的内存占用，以及签名更新的完整链路（检查、下载、安装、重启、启动失败回滚）。更新按平台清单分发，装错架构的归档会直接起不来。
Linux amd64/arm64 桌面端用 MyGo 重建 Windows 面板的信息结构，发布是用 Release 里的 `install.sh` 装到 `~/.local/share`（该路径可写，因此能自更新），deb/rpm/PKGBUILD 只供包管理器安装、不自更新。接收输入通过 uinput 注入，授权时由 pkexec 执行内嵌的 setup-linux-uinput.sh，pkexec 不可用则把内嵌脚本写到临时文件并提示手动执行；不开放实体键盘读取。当前不提供 Linux 实体键鼠全局捕获和跨屏边缘切换；文本输入仅有 US 键位映射，不支持非 ASCII 字符。X11 与 Wayland 接收功能仍需分别进行实体设备验收。

更完整的用户操作说明、协议限制和平台构建步骤以仓库 `README.md` 为准。
