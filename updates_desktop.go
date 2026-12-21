//go:build (linux && !android) || windows

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

// 更新交给 MyGo 的签名更新链路：mygo build 用 mygo.json 里 updates 的公钥对应的
// 私钥签名每个平台的归档与 update-<平台>.json，桌面端只认签名通过的清单，因此不再
// 依赖运行机器上已登录的 GitHub CLI。插件接管检查节奏（启动后不久一次、之后每天
// 一次）、下载进度、跳过此版本与重启更新，替换应用后的回滚也由 mygo 完成。
//
// Windows 与 Linux 桌面端都注册它。Linux 上只有用 install.sh 装进用户目录的版本
// 能写自己，由系统包管理器安装的版本插件会报告不可更新、不后台检查。
//
// 开发构建（go build 或未签名构建）没有随包编译的清单地址，插件不会后台检查，
// 手动检查时说明原因，不会误下载未签名的更新。
func init() {
	startUpdates = func() {
		mygo.Use(updater.New(updater.Options{Language: "zh-Hans"}))
	}
	checkUpdates = updater.CheckForUpdates
}
