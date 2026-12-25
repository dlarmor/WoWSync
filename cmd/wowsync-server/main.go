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
	cert := flag.String("tls-cert", "", "TLS certificate PEM path")
	key := flag.String("tls-key", "", "TLS private key PEM path")
	flag.Parse()
	log.Printf("WoWSync server listening on %s", *addr)
	h := syncserver.NewPersistentStore(*data, *token).Handler()
	if (*cert == "") != (*key == "") {
		log.Fatal("--tls-cert and --tls-key must be provided together")
	}
	if *cert != "" {
		log.Fatal(http.ListenAndServeTLS(*addr, *cert, *key, h))
	}
	log.Fatal(http.ListenAndServe(*addr, h))
}
