package updater

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"
)

const base = "https://github.com/dlarmor/WoWSync/releases/"

var stable = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func newer(a, b string) bool {
	x, y := stable.FindStringSubmatch(a), stable.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

func fetch(url string, limit int64) ([]byte, error) {
	client := http.Client{Timeout: 90 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 {
			return fmt.Errorf("invalid redirect")
		}
		return nil
	}}
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("无法连接 GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit || len(data) == 0 {
		return nil, fmt.Errorf("下载内容异常")
	}
	return data, nil
}

func Run(current, name string, install bool) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	return run(current, name, exe, install, fetch)
}

func run(current, name, exe string, install bool, get func(string, int64) ([]byte, error)) (string, error) {
	if !stable.MatchString(current) {
		return "", fmt.Errorf("仅支持正式版本更新")
	}
	raw, err := get(base+"latest/download/updates.json", 65536)
	if err != nil {
		return "", err
	}
	var manifest struct {
		Version string
		SHA256  map[string]string
	}
	if json.Unmarshal(raw, &manifest) != nil || !stable.MatchString(manifest.Version) {
		return "", fmt.Errorf("更新清单无效")
	}
	v := manifest.Version
	if !newer(v, current) {
		return "已是最新版本", nil
	}
	asset := name + "-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		asset += ".exe"
	}
	want := manifest.SHA256[asset]
	if len(want) != 64 {
		return "", fmt.Errorf("缺少当前平台的更新包")
	}
	if !install {
		return "发现新版本 " + v, nil
	}
	data, err := get(base+"download/"+v+"/"+asset, 64<<20)
	if err != nil {
		return "", err
	}
	if len(data) == 0 || fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return "", fmt.Errorf("更新文件校验失败")
	}
	if err = replace(exe, data); err != nil {
		return "", err
	}
	return "已安装 " + v + "，重启客户端生效", nil
}

func replace(exe string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(exe), ".wowsync-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0755)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return os.Rename(f.Name(), exe)
	}
	// Windows cannot overwrite a running executable.
	old := exe + ".previous"
	if err = os.Rename(exe, old); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), exe); err != nil {
		if rollback := os.Rename(old, exe); rollback != nil {
			return fmt.Errorf("%w; restore %s: %v", err, old, rollback)
		}
	}
	return err
}
