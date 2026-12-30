package logging

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
)

const maxSize int64 = 10 << 20

func DefaultPath() string {
	if p := os.Getenv("WOWSYNC_LOG_FILE"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Logs", "WoWSync", "wowsync.log")
	}
	return filepath.Join(home, ".local", "state", "wowsync", "wowsync.log")
}

func Setup() (io.Closer, error) {
	path := DefaultPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	if st, err := os.Stat(path); err == nil && st.Size() >= maxSize {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	log.SetPrefix("[INFO] ")
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	return f, nil
}
