package main

import (
	"flag"
	"github.com/dlarmor/WoWSync/internal/syncserver"
	"log"
	"net/http"
)

func main() {
	addr := flag.String("addr", ":8787", "listen address")
	flag.Parse()
	log.Printf("WoWSync server listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, syncserver.NewStore().Handler()))
}
