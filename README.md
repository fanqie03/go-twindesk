# Go TwinDesk

用一套键盘和鼠标操作局域网里的电脑。Windows x64 版基于 Go、MyGo 和 Win32，解压后直接运行。两端直接传输键鼠事件，配对和使用都在局域网内完成。

## 平台与角色

| 平台 | 主控 | 接收 |
| --- | --- | --- |
| Windows x64 | 实体键鼠，最多同时连接四台电脑 | 接收一台主控机 |
| macOS Apple Silicon / Intel | 窗口内触控板和文字输入，单连接 | 通过辅助功能接收键鼠 |
| Android ARM64、iOS | 前台触控板和文字输入，单连接 | 暂无系统级接收 |

建议所有设备使用同一版本。移动端和 Mac 触控板模式需要新版接收端。移动端只在应用里发送用户主动操作的内容。

## Windows 多机使用

1. 主控机和 Windows 接收机运行 TwinDesk.exe。在需要接收输入的电脑上点击「作为被控机等待连接」。
2. 在接有实体键鼠的主控机上，从「局域网设备」选择对方，也可以直接填写其 IPv4 地址。
3. 按照实际摆放位置选择「对端位置」，点击「主控连接」。方向默认为右侧，保存在 %APPDATA%\GoTwinDesk\layout。
4. 在一分钟内核对两台电脑显示的完整校验码，只有两端一致且确实准备连接时才分别确认。每次连接均需确认。
5. 松开按键，移动到选定边缘即可跨屏。在对端从相邻边移回，或按 **F12** 返回。不同分辨率之间按边长比例切换。

6. 配对完成后，选择下一台设备和一个空闲方向，再次连接。四边各能放一台设备，窗口下方列出已连接的方向和地址。跨设备移动需要经过主控机。要移除单台设备，选择其方向后点「断开所选」。托盘菜单可以一次断开全部连接。

关闭窗口或最小化后，程序在系统托盘继续运行。左键恢复，右键可断开或退出。收起窗口时暂停搜索并请求系统回收空闲工作集，已有连接和等待连接继续运行。

## Mac、Android 和 iOS

- Mac 版请选择与处理器匹配的压缩包，解压后打开 TwinDesk.app。当前测试包未经 Apple 公证。接收输入前，在「系统设置 → 隐私与安全性 → 辅助功能」中授权 TwinDesk，再点击「作为被控机等待连接」。按键映射采用 Mac 物理布局，Windows 键对应 Command，Alt 对应 Option。特殊键支持有限。
- 触控板模式下，先在 Windows 或 Mac 上等待连接。在手机或另一台 Mac 上填入电脑 IPv4，点击「连接并使用触控板」，按提示在两端确认。滑动移动指针，轻点单击，按钮支持左右键、滚动、退格、回车和 Esc。文字输入后点击「发送」，每次上限 256 个字符。断开时使用应用内按钮。
- Android 测试 APK 面向 ARM64，使用构建环境的调试签名。iOS 的 simulator.zip 供 Xcode 模拟器使用。未签名 IPA 需要有效的签名和描述文件才能安装到真机。首次访问时请允许本地网络权限。

## 连接与限制

- TCP 24808 承载 TLS 1.3 会话。双方通过当前会话导出的校验码核对身份。每秒心跳，读取超时后释放已转发的按键。
- 等待连接时每 3 秒向私有 IPv4 子网广播设备名，主控机通过 UDP 24808 接收。请在可信局域网使用。广播受限时可手动填写 IP。
- 当前按各台电脑的主屏幕计算边界。Windows 权限隔离可能阻止控制高权限窗口或安全桌面。

## 构建与验证

在 Windows x64 安装 Go 1.27.3 或兼容的更新版本，在仓库根目录运行以下 PowerShell 命令。

~~~powershell
go test ./...
go vet ./...
go build -trimpath -ldflags '-s -w -H=windowsgui' -o dist/TwinDesk.exe .
Compress-Archive -LiteralPath dist/TwinDesk.exe -DestinationPath dist/TwinDesk-windows-x64.zip -Force
~~~

构建产物位于 dist，依赖由 go.mod 和 go.sum 固定。测试覆盖 TLS 双方确认、按键释放、方向与坐标映射、配置持久化和本机 UDP 收发。

## 参考项目

交互参考 [Deskflow](https://github.com/deskflow/deskflow) 和 [TwinDesk](https://github.com/inukaasith/twindesk)，桌面框架参考 [mygo-music](https://github.com/egoist/mygo-music)。本项目使用自己的通信协议。

### 其他平台构建

安装 go.mod 指定版本的 MyGo 命令行工具。macOS 与 iOS 需要 Mac 和 Xcode，Android 需要 JDK 21、Android SDK 和 NDK。在 Bash 中运行对应命令。

~~~bash
go install github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
mygo build -platform darwin/universal
mygo build -platform android/arm64
mygo build -platform ios/simulator
mygo build -platform ios
~~~

也可在 GitHub Actions 中手动运行 Mobile builds，构建结束后从该次运行的 Artifacts 下载移动端包。仓库中 mygo.json 的 ios.distribution 默认为 unsigned。
