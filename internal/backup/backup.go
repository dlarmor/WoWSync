package backup

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func Create(source, root string) (string, error) {
	st, err := os.Stat(source)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", fmt.Errorf("source is a directory")
	}
	dir := filepath.Join(root, time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err = os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, filepath.Base(source))
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	if err = out.Close(); err != nil {
		return "", err
	}
	return dst, nil
}
func Restore(snapshot, target string) error {
	in, err := os.Open(snapshot)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := target + ".wowsync.tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}
