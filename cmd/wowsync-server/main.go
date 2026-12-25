package main

import (
	"flag"
	"github.com/dlarmor/WoWSync/internal/syncserver"
	"log"
	"net/http"
)

func main() {
	addr := flag.String("addr", ":8787", "listen address")
	data := flag.String("data", "wowsync-data.json", "persistent data file")
	token := flag.String("token", "", "API key, optional for local development")
	flag.Parse()
	log.Printf("WoWSync server listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, syncserver.NewPersistentStore(*data, *token).Handler()))
}
