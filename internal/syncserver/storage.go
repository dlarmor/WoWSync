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

type storeSnapshot struct {
	SchemaVersion  int                      `json:"schemaVersion"`
	Users          map[string]User          `json:"users"`
	Spaces         map[string]Space         `json:"spaces"`
	Tokens         map[string]string        `json:"tokens"`
	TokenRecords   map[string]TokenRecord   `json:"tokenRecords,omitempty"`
	RefreshIndex   map[string]string        `json:"refreshIndex,omitempty"`
	Devices        map[string]Device        `json:"devices,omitempty"`
	Invites        map[string]Invite        `json:"invites,omitempty"`
	RecoveryTokens map[string]RecoveryToken `json:"recoveryTokens,omitempty"`
	Versions       map[string][]Version     `json:"versions,omitempty"`
	Latest         map[string]Version       `json:"latest,omitempty"`
}

func snapshotFromStore(s *Store) storeSnapshot {
	versions := make(map[string][]Version, len(s.versions))
	for space, list := range s.versions {
		versions[space] = make([]Version, len(list))
		for i, v := range list {
			v.Files = append([]File(nil), v.Files...)
			versions[space][i] = v
		}
	}
	latest := make(map[string]Version, len(s.latest))
	for space, v := range s.latest {
		v.Files = append([]File(nil), v.Files...)
		latest[space] = v
	}
	return storeSnapshot{
		SchemaVersion:  CurrentSchemaVersion,
		Users:          s.Users,
		Spaces:         s.Spaces,
		Tokens:         s.Tokens,
		TokenRecords:   s.TokenRecords,
		RefreshIndex:   s.RefreshIndex,
		Devices:        s.Devices,
		Invites:        s.Invites,
		RecoveryTokens: s.RecoveryTokens,
		Versions:       versions,
		Latest:         latest,
	}
}

func applySnapshotToStore(s *Store, snap storeSnapshot) {
	if snap.Users != nil {
		s.Users = snap.Users
	}
	if snap.Spaces != nil {
		s.Spaces = snap.Spaces
	}
	if snap.Tokens != nil {
		s.Tokens = snap.Tokens
	}
	if snap.TokenRecords != nil {
		s.TokenRecords = snap.TokenRecords
	}
	if snap.RefreshIndex != nil {
		s.RefreshIndex = snap.RefreshIndex
	}
	if snap.Devices != nil {
		s.Devices = snap.Devices
	}
	if snap.Invites != nil {
		s.Invites = snap.Invites
	}
	if snap.RecoveryTokens != nil {
		s.RecoveryTokens = snap.RecoveryTokens
	}
	if snap.Versions != nil {
		s.versions = snap.Versions
	}
	if snap.Latest != nil {
		s.latest = snap.Latest
	}
	s.ensureAuthMaps()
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
	var snap storeSnapshot
	if e = json.Unmarshal(b, &snap); e != nil {
		return e
	}
	applySnapshotToStore(s, snap)
	return nil
}
func (p JSONPersistence) Save(s *Store) error {
	b, e := json.Marshal(snapshotFromStore(s))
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
