package syncserver

import (
	"encoding/json"
	"os"
)

// Persistence allows the HTTP service to swap JSON storage for a database or object store.
type Persistence interface {
	Load(*Store) error
	Save(*Store) error
}
type JSONPersistence struct{ Path string }

func (p JSONPersistence) Load(s *Store) error {
	b, e := os.ReadFile(p.Path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	return json.Unmarshal(b, s)
}
func (p JSONPersistence) Save(s *Store) error {
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	tmp := p.Path + ".tmp"
	if e = os.WriteFile(tmp, b, 0600); e != nil {
		return e
	}
	return os.Rename(tmp, p.Path)
}

type MemoryPersistence struct{}

func (MemoryPersistence) Load(*Store) error { return nil }
func (MemoryPersistence) Save(*Store) error { return nil }
