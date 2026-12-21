# Go TwinDesk

<p align="center"><img src="assets/twindesk-mark.svg" alt="Go TwinDesk 标志" width="112"></p>
<p align="center"><strong>一套键鼠，跨过屏幕边缘。</strong><br>在局域网设备之间共享键盘和鼠标。</p>
<p align="center"><a href="https://github.com/fanqie03/go-twindesk/actions/workflows/build.yml">构建状态</a> · <a href="docs/quick-start.md">快速开始</a> · <a href="docs/architecture.md">架构说明</a> · <a href="docs/security.md">安全与隐私</a></p>

TwinDesk 是一款使用 Go 与 [MyGo](https://github.com/egoist/mygo) 构建的局域网跨设备键鼠共享工具：Windows x64 exe 约 14.0 MB、ARM64 exe 约 12.6 MB，压缩包分别约 5.9 MB 和 5.2 MB。托盘常驻内存约 17 MB（任务管理器口径），没有 Electron、WebView 或安装程序。设备直接连接，配对后记住彼此身份；桌面端可将多台电脑排列在画布上，指针移过相接的屏幕边缘即可切换。

> 当前版本 **0.5.2**。维护 Windows（x64 / ARM64）、Linux（amd64 / arm64）与 Android 构建目标。Linux 桌面端可作为触控板主控或通过 XTest / uinput 接收键鼠；Windows 桌面端仍提供实体键鼠跨屏主控和排列画布。macOS 与 iOS 相关代码和打包配置已移除。Linux 被控端支持 X11 / XWayland 辅助光标，移入设备时显示点击穿透箭头，并优化鼠标响应；Linux 真机与桌面环境兼容仍需验收。

## 支持的平台

| 平台 | 主控 | 接收 | 说明 |
| --- | --- | --- | --- |
| Windows x64 | 实体键鼠，最多同时连接四台对端 | 接收键鼠 | Win32 桌面程序、系统托盘、登录启动 |
| Windows ARM64 | 实体键鼠，最多同时连接四台对端 | 接收键鼠 | 高通骁龙等 ARM 设备，与 x64 同源代码 |
| Linux amd64 / arm64 | 触控板主控 | 通过 XTest / uinput 接收键鼠 | X11 优先使用 XTest，Wayland 可在应用内授权 uinput |
| Android ARM64 / ARMv7 | 手机、平板触控板和 TV 遥控器 | 无障碍服务接收键鼠 | 手机、宽屏与 TV 使用适配布局 |

建议连接设备使用相近版本。Windows 实体跨屏和 Android/Linux 触控板控制要求对端运行支持相应协议的版本。

## 开始使用

1. 在需要接收操作的电脑上启动 TwinDesk，选择「作为被控设备等待连接」。
2. 在主控电脑选择发现到的局域网设备，或输入对端 IPv4 地址。
3. 选择设备位置并发起连接。首次配对时，核对两端显示的完整校验码，再分别确认。
4. 在屏幕排列画布上拖动对端屏幕，调整与本机的相邻方向。把指针移向相接边缘即可切换；按 **F12** 返回本机。

更详细的安装、配对和常见问题说明见[快速开始](docs/quick-start.md)。

## 功能

- 局域网自动发现，也可手动填写 IPv4 地址。
- TLS 1.3 加密连接；首次核对配对校验码，之后按公钥身份验证。
- 保存设备信任，支持撤销；会话中断后指数退避重连，并校验原设备身份。
- 桌面端屏幕排列与跨屏坐标映射，支持多显示器布局与四台对端并发。
- Windows 桌面端同步文字和 PNG 剪贴板、发送文件，面板按钮与托盘菜单共用开关。
- Android 触控板、TV 遥控器和无障碍接收。
- Linux 桌面触控板主控、跨屏键鼠接收和辅助光标；X11 使用 XTest，Wayland 使用 uinput。
- 桌面端用 MyGo 的签名更新：启动后不久检查一次、之后每天一次，只安装签名验证通过的版本，支持增量包与失败回滚；Windows 与 Linux 共用，入口在主面板「设置 → 更新」。

## 构建

Windows（x64 / ARM64）需要 Go 1.27.3 或兼容的更新版本，以及与本仓库依赖一致的 MyGo 命令行：

~~~powershell
go test ./...
go vet ./...
$env:MYGO_UPDATER_PRIVATE_KEY = Get-Content <mygo-update.key>
mygo build -platform windows/amd64 --skip-installer -o dist
# ARM64 设备把上面一行换成：mygo build -platform windows/arm64 --skip-installer -o dist
~~~

`MYGO_UPDATER_PRIVATE_KEY` 是签名更新的私钥（`mygo keygen` 生成，必须与 `mygo.json` 的 `updates.publicKey` 配对），带上它构建才会产出可安装的更新归档与签名清单。

Linux 可在 amd64 或 arm64 主机用同一条 `mygo build -platform linux/<架构> --skip-installer -o dist` 命令构建（交叉编译时 `CGO_ENABLED=0`），产物含 `install.sh`、归档、deb/rpm 与签名清单；装进 `~/.local/share` 后可自更新，deb/rpm 由系统包管理器升级。Linux 接收端从原入口边缘移回 Windows，辅助箭头与键鼠输入分开处理；X11 使用 XTest，Wayland 使用 uinput。缺少 uinput 权限可点击「一键授权并重试」。Android 需要 JDK 21、Android SDK 与 NDK。Build packages 工作流会自动完成各平台打包，推送 `v*` 标签时签名上传到草稿 Release，人工确认后发布。详见[构建指南](docs/build.md)。

## 项目文档

`docs` 目录由 Jekyll 构建，每个页面带 `permalink`，输出固定的 `.html` 路径。

- [快速开始](docs/quick-start.md)
- [用户指南](docs/user-guide.md)
- [架构说明](docs/architecture.md)
- [安全与隐私](docs/security.md)
- [构建与发布](docs/build.md)
- [变更记录](CHANGELOG.md)

## 参考项目

产品方向参考 [MyDouyin](https://github.com/margbug01/MyDouyin) 与 [TwinDesk](https://github.com/inukaasith/twindesk)，桌面技术参考 [mygo-music](https://github.com/egoist/mygo-music)，跨屏交互参考 [Deskflow](https://github.com/deskflow/deskflow)。TwinDesk 维护自己的通信协议。

## 许可

本仓库当前未附带开源许可证文件。使用、分发或修改代码前，请先确认仓库所有者给出的授权范围。
