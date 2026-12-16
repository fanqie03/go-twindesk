# Go TwinDesk

用一套键盘和鼠标操作局域网里的电脑。Windows x64 版基于 Go、MyGo 和 Win32，解压后直接运行。两端直接传输键鼠事件，配对和使用都在局域网内完成。

## Windows 双机使用

1. 两台电脑运行 TwinDesk.exe。在需要接收输入的电脑上点击「作为被控机等待连接」。
2. 在接有实体键鼠的主控机上，从「局域网设备」选择对方，也可以直接填写其 IPv4 地址。
3. 按照实际摆放位置选择「对端位置」，点击「主控连接」。方向默认为右侧，保存在 %APPDATA%\GoTwinDesk\layout。
4. 在一分钟内核对两台电脑显示的完整校验码，只有两端一致且确实准备连接时才分别确认。每次连接均需确认。
5. 松开按键，移动到选定边缘即可跨屏。在对端从相邻边移回，或按 **F12** 返回。不同分辨率之间按边长比例切换。

关闭窗口或最小化后，程序在系统托盘继续运行。左键恢复，右键可断开或退出。收起窗口时暂停搜索并请求系统回收空闲工作集，已有连接和等待连接继续运行。

## 连接与限制

- TCP 24808 承载 TLS 1.3 会话。双方通过当前会话导出的校验码核对身份。每秒心跳，读取超时后释放已转发的按键。
- 等待连接时每 3 秒向私有 IPv4 子网广播设备名，主控机通过 UDP 24808 接收。请在可信局域网使用。广播受限时可手动填写 IP。
- 当前按两台电脑各自的主屏幕计算边界。Windows 权限隔离可能阻止控制高权限窗口或安全桌面。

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
