# 构建与发布

## Windows

~~~powershell
go test ./...
go vet ./...
go build -trimpath -ldflags '-s -w -H=windowsgui' -o dist/TwinDesk.exe .
Compress-Archive -LiteralPath dist/TwinDesk.exe -DestinationPath dist/TwinDesk-windows-x64.zip -Force
~~~

需要 Go 1.27.3 或兼容的更新版本。

## macOS、iOS 与 Android

需要 macOS 和 Xcode 构建 Apple 平台；Android 需要 JDK 21、Android SDK 与 NDK。安装与 go.mod 对应的 MyGo CLI：

~~~bash
go install github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
mygo build -platform darwin/universal
mygo build -platform ios/simulator
mygo build -platform ios
~~~

Android 无障碍资源配置：

~~~bash
export TWINDESK_RES="$PWD/androidinput/res"
export GRADLE_USER_HOME="$PWD/.cache/gradle"
mkdir -p "$GRADLE_USER_HOME/init.d"
cp androidinput/resources.gradle "$GRADLE_USER_HOME/init.d/twindesk.gradle"
mygo build -platform android/arm64
mygo build -platform android/arm
~~~

mygo.json 将 iOS 配置为 unsigned。真机安装需要签名，macOS 发布包需要公证。

## 构建汇总和 Pages

scripts/build_all.py 需要 Python 3.10、Go、Git 和已登录的 GitHub CLI，可汇总桌面与移动工作流产物，并生成 SHA-256 清单：

~~~sh
python scripts/build_all.py
~~~

Mobile builds 工作流可手动触发，生成 Android ARM64、ARMv7 和 iOS unsigned 产物。站点工作流会构建 docs/ 并保留 30 天的 twindesk-project-site 下载产物。当前仓库为私有库，GitHub 返回此套餐不支持 Pages；启用公开站点需要支持私有仓库 Pages 的计划。若仓库调整为公开，可将工作流改为 GitHub Pages 部署。
