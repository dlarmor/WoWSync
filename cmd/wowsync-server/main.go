package main

import (
	"flag"
	"fmt"
	"github.com/dlarmor/WoWSync/internal/logging"
	"github.com/dlarmor/WoWSync/internal/syncserver"
	"log"
	"net/http"
	"os"
)

func main() {
	if closer, err := logging.Setup(); err != nil {
		log.Printf("日志初始化失败: %v", err)
	} else {
		defer closer.Close()
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "backup":
			runBackup(os.Args[2:])
			return
		case "restore":
			runRestore(os.Args[2:])
			return
		case "migrate":
			runMigrate(os.Args[2:])
			return
		}
	}

	addr := flag.String("addr", ":8787", "listen address")
	backend := flag.String("backend", "json", "persistence backend: json|db|memory")
	data := flag.String("data", "wowsync-data.json", "persistent data file or db directory")
	token := flag.String("token", "", "API key, optional for local development")
	cert := flag.String("tls-cert", "", "TLS certificate PEM path")
	key := flag.String("tls-key", "", "TLS private key PEM path")
	flag.Parse()

	var store *syncserver.Store
	var err error
	switch *backend {
	case "json":
		store = syncserver.NewPersistentStore(*data, *token)
	case "db":
		store, err = syncserver.NewStoreWithBackend(&syncserver.DurableDBPersistence{Dir: *data}, *data, *token)
		if err != nil {
			log.Fatal(err)
		}
	case "memory":
		store = syncserver.NewStore()
		store.Token = *token
	default:
		log.Fatalf("unsupported backend %q (expected json, db, or memory)", *backend)
	}

	log.Printf("WoWSync server listening on %s (backend=%s)", *addr, *backend)
	h := store.Handler()
	if (*cert == "") != (*key == "") {
		log.Fatal("--tls-cert and --tls-key must be provided together")
	}
	if *cert != "" {
		log.Fatal(http.ListenAndServeTLS(*addr, *cert, *key, h))
	}
	log.Fatal(http.ListenAndServe(*addr, h))
}

func runBackup(args []string) {
	f := flag.NewFlagSet("backup", flag.ExitOnError)
	data := f.String("data", "wowsync-data.json", "source data file or db directory")
	out := f.String("out", "wowsync-backup.tar.gz", "output backup archive")
	f.Parse(args)
	if err := syncserver.BackupDataDir(*data, *out); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("backup created: %s\n", *out)
}

func runRestore(args []string) {
	f := flag.NewFlagSet("restore", flag.ExitOnError)
	in := f.String("in", "", "input backup archive")
	data := f.String("data", "", "target restore directory")
	f.Parse(args)
	if *in == "" || *data == "" {
		log.Fatal("--in and --data are required")
	}
	if err := syncserver.RestoreDataDir(*in, *data); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("restored to: %s\n", *data)
}

func runMigrate(args []string) {
	f := flag.NewFlagSet("migrate", flag.ExitOnError)
	from := f.String("from-json", "", "legacy JSON data file")
	to := f.String("to-db", "", "target DB directory")
	f.Parse(args)
	if *from == "" || *to == "" {
		log.Fatal("--from-json and --to-db are required")
	}
	if err := syncserver.MigrateJSONToDB(*from, *to); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("migrated %s -> %s\n", *from, *to)
}
