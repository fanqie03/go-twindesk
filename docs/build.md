---
title: 构建与发布
permalink: /build.html
---

# 构建与发布

仓库维护 Windows（x64 与 ARM64）、Linux（amd64 与 arm64）和 Android 构建目标。Apple 平台（macOS、iOS）的代码与打包配置已移除：缺少实体设备与签名条件，无法完成验收。

## Windows

需要 Go 1.27.3 或兼容的更新版本，以及与本仓库依赖版本一致的 MyGo 命令行：

~~~powershell
{% raw %}go install github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo){% endraw %}
go test ./...
go vet ./...
mygo build -platform windows/amd64 --skip-installer -o dist
Copy-Item dist/windows-amd64/go-twindesk.exe dist/TwinDesk.exe -Force
Compress-Archive -LiteralPath dist/TwinDesk.exe -DestinationPath dist/TwinDesk-windows-x64.zip -Force
~~~

ARM64 设备（高通骁龙等 Windows on ARM）把平台换成 `-platform windows/arm64`，产物在 `dist/windows-arm64`，压缩包叫 `TwinDesk-windows-arm64.zip`。两个架构共用同一份输入注入实现：Windows x64 与 ARM64 的 `INPUT` 结构都是 40 字节，指针同宽，不需要分别维护。

必须用 `mygo build`：图标、DPI/控件清单和版本信息由它生成 `.syso` 再链接进 exe，`mygo.json` 的 `icon` 指向 `assets/icon.png`（同一张图也是 Android 启动图标）。直接用 `go build` 编译出的 exe 能运行，但资源管理器里显示默认图标。

## Linux

Linux 桌面版使用 MyGo 原生窗口，MyGo 后端支持 amd64 与 arm64。可直接构建当前主机架构：

~~~bash
{% raw %}
go install github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
mygo build -platform linux/amd64 --skip-installer -o dist
# ARM64 主机使用 linux/arm64
{% endraw %}
~~~

Linux 版可以通过触控板连接其他 TwinDesk 设备，也可以作为接收端。X11 优先动态加载 libXtst.so.6。Wayland 或 XTest 不可用时使用 uinput，可由 pkexec 执行内嵌的 setup-linux-uinput.sh 配置权限，也可手动运行包内脚本。内核加载 uinput，建立独立 uinput 组并授权该组写 /dev/uinput。不授予读取 /dev/input 的权限。若当前会话未能通过 setfacl 取得权限，需注销并重新登录。Linux 被控端支持从入口边缘返回 Windows，主控端仅支持触控板。文本输入使用 US 键位映射，非 ASCII 字符暂不支持。

## Android

需要 JDK 21、Android SDK 与 NDK。无障碍服务是原生资源，构建前要把 Gradle 初始化脚本注入到 Gradle 用户目录：

~~~bash
{% raw %}go install github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
export TWINDESK_RES="$PWD/androidinput/res"
export GRADLE_USER_HOME="$PWD/.cache/gradle"
mkdir -p "$GRADLE_USER_HOME/init.d"
cp androidinput/resources.gradle "$GRADLE_USER_HOME/init.d/twindesk.gradle"
mygo build -platform android/arm64
mygo build -platform android/arm{% endraw %}
~~~

产物固定落在 `dist/android/`（apk 与 aab），两个架构会写同一个目录，**必须一个架构构完就改名搬走再构下一个**，否则后一次会覆盖前一次。`mygo.json` 只保留 Android 的 TV 横幅配置。

## GitHub Actions

`Build packages` 工作流按架构矩阵打包（Windows x64/ARM64、Linux amd64/arm64、Android ARM64/ARMv7）：

- 手动触发或推送到 `main` 时，只上传构建产物，用于自查。
- 推送 `v*` 标签时，Windows、Linux 和 Android 构建都通过后，Release 作业会上传 Windows zip、Linux tar.gz、两个 APK 和合并后的 `SHA256SUMS.txt`。

打一个正式包只需要推标签：

~~~bash
git tag v0.5.0
git push origin v0.5.0
~~~

不需要额外密钥：工作流用内置 `GITHUB_TOKEN` 创建 Release，`permissions: contents: write` 已在工作流里声明。想改版本号时先更新 `mygo.json` 的 `version` 再打标签。

## 站点

`docs` 目录由 Jekyll 构建：`_config.yml` 指定布局与 `permalink`，各页 Markdown 顶部带有 `permalink` 前置数据，输出固定的 `*.html` 路径，因此站内链接不会回退到首页。

~~~bash
bundle exec jekyll build --source docs --destination _site
~~~

站点工作流用 `actions/jekyll-build-pages` 构建 `docs`，并在构建后检查 `quick-start.html`、`user-guide.html`、`architecture.html`、`security.html`、`build.html`、`changelog.html` 是否都生成出来。
