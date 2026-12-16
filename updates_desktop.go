//go:build windows || (darwin && !ios)

package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/egoist/mygo"
	"go/version"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed mygo.json
var appConfig []byte

const repo = "fanqie03/go-twindesk"

var checking atomic.Bool

// 私有仓库的访问权由已登录的 GitHub CLI 管理。只从正式 Release 选择当前架构。
func checkRelease(manual bool) {
	if !checking.CompareAndSwap(false, true) {
		return
	}
	defer checking.Store(false)
	var config struct{ Version string }
	if json.Unmarshal(appConfig, &config) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	raw, err := githubCommand(ctx, "api", "repos/"+repo+"/releases/latest").Output()
	if err != nil {
		if manual {
			shareNotice("请确认已通过 GitHub CLI 登录、有私有库访问权限且仓库存在正式 Release。")
		}
		return
	}
	var release struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			ID           int64
			Name, Digest string
			Size         int64
		}
	}
	if json.Unmarshal(raw, &release) != nil {
		return
	}
	remote := "go" + strings.TrimPrefix(release.Tag, "v")
	if !version.IsValid(remote) || version.Compare(remote, "go"+config.Version) <= 0 {
		if manual {
			shareNotice("当前已是最新版本 · " + config.Version)
		}
		return
	}
	name := "TwinDesk-windows-x64.zip"
	if runtime.GOOS == "darwin" {
		name = "TwinDesk-macOS-" + runtime.GOARCH + ".zip"
	}
	for _, asset := range release.Assets {
		if asset.Name != name || asset.Size < 1 || asset.Size > 128<<20 || !strings.HasPrefix(asset.Digest, "sha256:") {
			continue
		}
		result, err := mygo.Dialog.Message(mygo.MessageOptions{Title: "TwinDesk 更新", Message: "发现 " + release.Tag, Detail: "校验下载内容后替换应用，下次启动时生效。", Buttons: []string{"稍后", "下载并更新"}, CancelButton: 0})
		if err != nil || result.Button != 1 {
			return
		}
		if err := installRelease(asset.ID, asset.Digest, asset.Size); err != nil {
			shareNotice("更新失败：" + err.Error())
			return
		}
		shareNotice("更新已安装，请退出并重新打开 TwinDesk。")
		return
	}
	if manual {
		shareNotice("新版本尚未提供当前架构的可校验压缩包。")
	}
}

func installRelease(id int64, digest string, size int64) error {
	target, err := os.Executable()
	if err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		if !strings.HasSuffix(target, ".app/Contents/MacOS/TwinDesk") {
			return errors.New("请从 TwinDesk.app 启动")
		}
		target = filepath.Dir(filepath.Dir(filepath.Dir(target)))
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), ".twindesk-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "release.zip")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", fmt.Sprintf("repos/%s/releases/assets/%d", repo, id), "-H", "Accept: application/octet-stream")
	hash := sha256.New()
	cmd.Stdout = io.MultiWriter(f, hash)
	err = cmd.Run()
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.Size() != size || digest != "sha256:"+hex.EncodeToString(hash.Sum(nil)) {
		return errors.New("SHA-256 校验失败")
	}
	src := filepath.Join(dir, filepath.Base(target))
	if runtime.GOOS == "darwin" {
		if err := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", path, dir).Run(); err != nil {
			return err
		}
		src = filepath.Join(dir, "TwinDesk.app")
		if _, err := os.Stat(filepath.Join(src, "Contents/MacOS/TwinDesk")); err != nil {
			return err
		}
	} else if err := unpackWindows(path, src); err != nil {
		return err
	}
	// 两步替换在同一卷完成，安装失败时还原原始程序。保留可恢复的备份路径。
	return swapApplication(src, target)
}

func swapApplication(src, target string) error {
	backup := target + ".previous"
	if _, err := os.Lstat(backup); err == nil {
		// 保留旧备份，重复升级使用独立路径，避免覆盖用户文件。
		backup = fmt.Sprintf("%s.previous-%d", target, time.Now().UnixNano())
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(src, target); err != nil {
		return errors.Join(err, os.Rename(backup, target))
	}
	return nil
}
func unpackWindows(path, dest string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, item := range z.File {
		if item.Name != "TwinDesk.exe" || item.UncompressedSize64 > 128<<20 {
			continue
		}
		src, err := item.Open()
		if err != nil {
			return err
		}
		defer src.Close()
		dst, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, src)
		return errors.Join(err, dst.Close())
	}
	return errors.New("压缩包缺少 TwinDesk.exe")
}
