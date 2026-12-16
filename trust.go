package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/egoist/mygo"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// 身份私钥仅保存在用户配置目录。证书可以轮换，设备指纹只取决于公钥。
var identityMu sync.Mutex

func configDir() (string, error) {
	root, err := os.UserConfigDir()
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		root, err = mygo.App.Path(mygo.PathUserData)
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "GoTwinDesk"), nil
}
func identityCertificate() (tls.Certificate, error) {
	identityMu.Lock()
	defer identityMu.Unlock()
	root, err := configDir()
	if err != nil {
		return tls.Certificate{}, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return tls.Certificate{}, err
	}
	path := filepath.Join(root, "identity.der")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return tls.Certificate{}, err
		}
		data, err = x509.MarshalECPrivateKey(k)
		if err != nil {
			return tls.Certificate{}, err
		}
		// 多个实例首次启动时只允许一个创建者，避免覆盖另一实例的身份。
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return tls.Certificate{}, err
		}
		_, err = f.Write(data)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			os.Remove(path)
			return tls.Certificate{}, errors.Join(err, closeErr)
		}
	} else if err != nil {
		return tls.Certificate{}, err
	}
	key, err := x509.ParseECPrivateKey(data)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, err
}

// 信任按角色分开：允许控制本机和允许本机向其发送输入是两个独立授权。
func trustPath(id string, controller bool) (string, error) {
	root, err := configDir()
	if err != nil {
		return "", err
	}
	role := "controller-"
	if controller {
		role = "receiver-"
	}
	return filepath.Join(root, "trusted", role+id), nil
}
func forgetAll() error {
	root, err := configDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "trusted")
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, file := range files {
		if !file.IsDir() {
			if err = os.Remove(filepath.Join(dir, file.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
func (s *session) verifyPeer(c *tls.Conn, state tls.ConnectionState) (bool, error) {
	if len(state.PeerCertificates) == 0 {
		return false, errors.New("缺少对端身份")
	}
	sum := sha256.Sum256(state.PeerCertificates[0].RawSubjectPublicKeyInfo)
	id := hex.EncodeToString(sum[:])
	path, err := trustPath(id, s.host != "")
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	known := err == nil
	if s.pinned != "" && (id != s.pinned || !known) {
		return false, errors.New("重连设备身份不匹配")
	}
	// 交换双方信任状态，任一方忘记设备后都要重新人工配对。
	var flag [1]byte
	if known {
		flag[0] = 1
	}
	if _, err = c.Write(flag[:]); err != nil {
		return false, err
	}
	if _, err = io.ReadFull(c, flag[:]); err != nil {
		return false, err
	}
	if known && flag[0] == 1 {
		s.pinned = id
		return true, nil
	}
	if s.pinned != "" {
		return false, errors.New("对方已取消信任")
	}
	s.candidate = id
	return false, nil
}
func (s *session) remember() error {
	if s.candidate == "" {
		return nil
	}
	path, err := trustPath(s.candidate, s.host != "")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(path, []byte(time.Now().Format(time.RFC3339)), 0600); err != nil {
		return err
	}
	s.pinned = s.candidate
	s.candidate = ""
	return nil
}

// 重连限定为同一会话已经确认的公钥。用户断开时立即停止等待和退避。
func (s *session) run(host string) error {
	if s.host != host {
		s.host = host
	}
	delay := time.Second
	for {
		s.candidate = ""
		err := s.runOnce(host)
		if errors.Is(err, errLocalInput) {
			return err
		}
		if s.ctx.Err() != nil || s.pinned == "" || s.stopped.Load() {
			return err
		}
		if err == nil {
			delay = time.Second
		}
		s.report(fmt.Sprintf("连接中断，%d 秒后重试", int(delay.Seconds())), false)
		select {
		case <-s.ctx.Done():
			return nil
		case <-time.After(delay):
		}
		delay = min(delay*2, 30*time.Second)
	}
}
