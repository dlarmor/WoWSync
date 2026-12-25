package main

import (
	"flag"
	"github.com/dlarmor/WoWSync/internal/desktop"
	"log"
	"net/http"
	"os/exec"
	"runtime"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8788", "local desktop UI listen address")
	noOpen := flag.Bool("no-open", false, "do not auto-open browser")
	flag.Parse()

	app := &desktop.App{ConfigPath: desktop.DefaultConfigPath()}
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
