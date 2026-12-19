---
title: 构建与发布
permalink: /build.html
---

# 构建与发布

仓库只维护 Windows x64 与 Android 两个构建目标。Apple 平台（macOS、iOS）的代码与打包配置已移除：缺少实体设备与签名条件，无法完成验收。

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

必须用 `mygo build`：图标、DPI/控件清单和版本信息由它生成 `.syso` 再链接进 exe，`mygo.json` 的 `icon` 指向 `assets/icon.png`（同一张图也是 Android 启动图标）。直接用 `go build` 编译出的 exe 能运行，但资源管理器里显示默认图标。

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

产物在 `dist/android-*` 下，`mygo.json` 只保留 Android 的 TV 横幅配置。

## GitHub Actions

`Build packages` 工作流负责两个平台的打包：

- 手动触发或推送到 `main` 时，只上传构建产物，用于自查。
- 推送 `v*` 标签时，Windows 与 Android 作业通过后，第三个作业会把 `TwinDesk-windows-x64.zip`、两个 APK 和合并后的 `SHA256SUMS.txt` 附加到同名 Release。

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
