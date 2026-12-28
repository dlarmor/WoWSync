package main

import (
	"flag"
	"github.com/dlarmor/WoWSync/internal/desktop"
	"github.com/dlarmor/WoWSync/internal/updater"
	"log"
	"net/http"
	"os/exec"
	"runtime"
)

var version = "dev"

func main() {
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
	log.Fatal(http.ListenAndServe(*addr, app.Handler()))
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
