---
title: 快速开始
permalink: /quick-start.html
---

# 快速开始

TwinDesk 让局域网设备共享键鼠。Windows 桌面端可用实体键鼠跨屏控制；Linux 桌面端可用触控板控制对端，也可作为键鼠接收端；Android 提供手机、平板和 TV 触控板。

## 准备设备

让主控端和接收端连接到可信的同一局域网。允许 TwinDesk 访问本地网络。若自动发现不可用，确认防火墙允许 UDP 与 TCP 24808，或在主控端直接输入接收端 IPv4。

## 获取安装包

安装包从仓库 Release 的 `latest` 下载，文件名固定，可直接引用：

- Windows：`TwinDesk-windows-x64.zip`（Intel/AMD 电脑）或 `TwinDesk-windows-arm64.zip`（骁龙等 ARM 电脑），解压后运行 `TwinDesk.exe`，无需安装。拿不准时在「设置 → 系统 → 系统信息」里看「系统类型」。
- Linux：下载对应架构的 tar.gz 并解压后运行 TwinDesk。X11 使用 XTest，Wayland 使用 uinput。默认显示跨屏辅助箭头。
- Android：`TwinDesk-android-arm64.apk`（多数手机、平板和 TV）或 `TwinDesk-android-armv7.apk`（仅支持 32 位 ARM 的老设备）。

每个 Release 附带 `SHA256SUMS`，安装前建议先校验。Windows 端装好之后会自己检查更新（启动后不久一次、之后每天一次），托盘菜单里的「检查更新…」可随时手动检查。

Ubuntu 下载 TwinDesk-linux-amd64.tar.gz 后，在终端运行：

~~~bash
mkdir -p ~/TwinDesk
tar -xzf ~/Downloads/TwinDesk-linux-amd64.tar.gz -C ~/TwinDesk
cd ~/TwinDesk
./TwinDesk
~~~

压缩包内的 `TwinDesk` 已带可执行权限，终端解压后不需要再运行 chmod。如果图形归档管理器解压后提示没有执行权限，在解压目录运行 `chmod +x TwinDesk`，再用 `./TwinDesk` 启动。chmod 作用于解压后的 TwinDesk 文件，不是 .tar.gz 压缩包。ARM64 设备使用 TwinDesk-linux-arm64.tar.gz，步骤相同。

## 建立连接

1. 在接收端点「作为被控设备等待连接」。Android 接收输入前需要在系统无障碍设置中启用 TwinDesk 服务；Linux 如提示缺少权限，点「一键授权并重试」并按系统提示确认。
2. Windows 主控可选择发现的设备或输入 IP 地址；Android 与 Linux 主控输入对端 IP 地址连接。
3. 首次配对时，在一分钟内逐字核对双方的完整校验码。只有码一致且双方准备连接时才分别确认。
4. Windows 主控可在屏幕排列画布拖动对端显示器，指针移过相接区域即可切换，按 F12 返回本机。Android 与 Linux 主控使用触控板操作。

配对后双方保存对端公钥和角色。下次连接将验证已保存的身份。清除可信记录后，下次需要重新核对校验码。

## 平台权限

- Android 接收端需要在系统无障碍设置中启用 TwinDesk 服务。
- Windows 首次连接需要在防火墙提示中允许专用网络访问。
- Linux 在 XTest 不可用时也会尝试 uinput，授权后如仍提示权限不足，请注销并重新登录。详见[用户指南](user-guide.html)。从 Windows 移入 Linux 后，可从原来的边缘移回，或在 Windows 键盘上按 F12。
- Windows 权限隔离可能阻止控制以管理员身份运行的窗口或安全桌面。

进阶平台操作见[用户指南](user-guide.html)。
