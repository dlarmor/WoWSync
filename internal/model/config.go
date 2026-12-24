package model

type Scope string

const (
	Account   Scope = "account"
	Character Scope = "character"
	Unknown   Scope = "unknown"
)

type File struct {
	Path, Addon string
	Scope       Scope
	Sha256      string
	Size        int64
}
type Inventory struct {
	Root  string
	Files []File
}
