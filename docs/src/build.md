# 构建与发布

仓库只维护 Windows x64 与 Android 两个构建目标。Apple 平台（macOS、iOS）的代码与打包配置已移除：缺少实体设备与签名条件，无法完成验收。

## Windows

需要 Go 1.27.3 或兼容的更新版本：

~~~powershell
go test ./...
go vet ./...
go build -trimpath -ldflags '-s -w -H=windowsgui' -o dist/TwinDesk.exe .
Compress-Archive -LiteralPath dist/TwinDesk.exe -DestinationPath dist/TwinDesk-windows-x64.zip -Force
~~~

也可以用 MyGo CLI 生成带版本信息和图标的产物：

~~~powershell
go install github.com/egoist/mygo/cmd/mygo@(go list -m -f '{{.Version}}' github.com/egoist/mygo)
go tool mygo build -platform windows/amd64 -skip-installer -o dist
~~~

## Android

需要 JDK 21、Android SDK 与 NDK。无障碍服务是原生资源，构建前要把 Gradle 初始化脚本注入到 Gradle 用户目录：

~~~bash
go install github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
export TWINDESK_RES="$PWD/androidinput/res"
export GRADLE_USER_HOME="$PWD/.cache/gradle"
mkdir -p "$GRADLE_USER_HOME/init.d"
cp androidinput/resources.gradle "$GRADLE_USER_HOME/init.d/twindesk.gradle"
go tool mygo build -platform android/arm64
go tool mygo build -platform android/arm
~~~

产物在 `dist/android-*` 下。`mygo.json` 只保留 Android 的 TV 横幅配置。

## GitHub Actions

`Build packages` 工作流同时负责两个平台的打包，可手动触发，推送 `v*` 标签时还会把产物附加到 GitHub Release：

- Windows 作业在 `windows-latest` 上执行测试、构建、压缩并生成 `SHA256SUMS.txt`。
- Android 作业在 `ubuntu-latest` 上构建 ARM64 与 ARMv7 APK，并用 `aapt` 校验 TV 启动入口和无障碍服务声明。

## 站点

`docs/src` 下的 Markdown 用脚本渲染成 `docs` 目录里的静态页面，生成物随仓库提交：

~~~sh
python scripts/build_docs.py
~~~

`docs/index.html` 与各文档页都是纯静态文件，托管方按目录直出即可，不依赖 Jekyll。站点工作流只在推送到 `main` 时验证生成结果并保留下载产物。
