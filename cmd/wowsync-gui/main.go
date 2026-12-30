package main

import (
	_ "embed"
	"flag"
	"github.com/dlarmor/WoWSync/internal/desktop"
	"github.com/dlarmor/WoWSync/internal/logging"
	"github.com/dlarmor/WoWSync/internal/updater"
	"github.com/getlantern/systray"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
)

var version = "dev"

//go:embed icon.png
var trayIcon []byte

func main() {
	if closer, err := logging.Setup(); err != nil {
		log.Printf("日志初始化失败: %v", err)
	} else {
		defer closer.Close()
	}
	auto := flag.Bool("auto-update", true, "install stable updates on startup")
	addr := flag.String("addr", "127.0.0.1:8788", "local desktop UI listen address")
	noOpen := flag.Bool("no-open", false, "do not auto-open browser")
	flag.Parse()

	app := &desktop.App{ConfigPath: desktop.DefaultConfigPath()}
	app.Update.Store(version + " · 自动更新已关闭")
	if *auto && version != "dev" {
		app.Update.Store(version + " · 正在检查更新…")
		go func() {
			msg, err := updater.Run(version, "wowsync-gui", true)
			if err != nil {
				log.Print(err)
				msg = "更新失败，继续使用当前版本"
			}
			app.Update.Store(version + " · " + msg)
		}()
	}
	url := "http://" + *addr
	log.Printf("WoWSync desktop tray UI listening on %s", url)
	if !*noOpen {
		openBrowser(url)
	}
	go func() { log.Fatal(http.ListenAndServe(*addr, app.Handler())) }()
	systray.Run(func() {
		systray.SetIcon(trayIcon)
		systray.SetTitle("WS")
		systray.SetTooltip("WoWSync 同步客户端")
		open := systray.AddMenuItem("打开 WoWSync", "打开管理页面")
		quit := systray.AddMenuItem("退出", "退出客户端")
		go func() {
			for range open.ClickedCh {
				openBrowser(url)
			}
		}()
		go func() {
			<-quit.ClickedCh
			systray.Quit()
			os.Exit(0)
		}()
	}, func() {})
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
