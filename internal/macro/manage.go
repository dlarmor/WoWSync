package macro

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var ErrScopeMismatch = errors.New("macro profile scope does not match target file scope")

// MacroEntry represents a single WoW macro block in macros-cache.txt.
type MacroEntry struct {
	Header string `json:"header"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	Body   string `json:"body"`
}

// MacroDiff summarizes macro-level additions, modifications, removals, and unchanged entries.
type MacroDiff struct {
	Added     []string `json:"added"`
	Modified  []string `json:"modified"`
	Removed   []string `json:"removed"`
	Unchanged []string `json:"unchanged"`
}

var headerRe = regexp.MustCompile(`^(VER\s+\d+\s+\S+|MACRO\s+\S+)\s+"([^"]*)"\s+"([^"]*)"\s*$`)

// ParseMacros parses a WoW macros-cache.txt file into individual MacroEntry records.
func ParseMacros(src string) ([]MacroEntry, error) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out []MacroEntry
	var cur *MacroEntry
	var bodyLines []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if cur == nil {
			if trimmed == "" {
				continue
			}
			m := headerRe.FindStringSubmatch(trimmed)
			if m == nil {
				return nil, fmt.Errorf("unexpected macro line %q", trimmed)
			}
			parts := strings.Fields(m[1])
			id := parts[len(parts)-1]
			cur = &MacroEntry{
				Header: m[1],
				ID:     id,
				Name:   m[2],
				Icon:   m[3],
			}
			bodyLines = nil
			continue
		}
		if trimmed == "END" {
			cur.Body = strings.Join(bodyLines, "\n")
			out = append(out, *cur)
			cur = nil
			bodyLines = nil
			continue
		}
		bodyLines = append(bodyLines, line)
	}
	if cur != nil {
		return nil, fmt.Errorf("unterminated macro %q missing END", cur.Name)
	}
	return out, nil
}

// FormatMacros serializes MacroEntry records back to WoW macros-cache.txt format.
func FormatMacros(entries []MacroEntry) string {
	var b strings.Builder
	for _, e := range entries {
		hdr := e.Header
		if hdr == "" {
			id := e.ID
			if id == "" {
				id = "0000000000000001"
			}
			hdr = "VER 3 " + id
		}
		icon := e.Icon
		if icon == "" {
			icon = "INV_MISC_QUESTIONMARK"
		}
		fmt.Fprintf(&b, "%s %q %q\n", hdr, e.Name, icon)
		if e.Body != "" {
			b.WriteString(strings.TrimSuffix(e.Body, "\n"))
			b.WriteByte('\n')
		}
		b.WriteString("END\n")
	}
	return b.String()
}

// UpsertMacro inserts or updates a macro by name in src.
func UpsertMacro(src string, entry MacroEntry) (string, error) {
	entries, err := ParseMacros(src)
	if err != nil {
		return "", err
	}
	for i := range entries {
		if entries[i].Name == entry.Name {
			if entry.Header == "" {
				entry.Header = entries[i].Header
				entry.ID = entries[i].ID
			}
			entries[i] = entry
			return FormatMacros(entries), nil
		}
	}
	if entry.ID == "" {
		entry.ID = fmt.Sprintf("%016x", len(entries)+1)
	}
	entries = append(entries, entry)
	return FormatMacros(entries), nil
}

// PreviewMacros computes macro-level differences between local and remote macros-cache.txt.
func PreviewMacros(localSrc, remoteSrc string) (MacroDiff, error) {
	loc, err := ParseMacros(localSrc)
	if err != nil {
		return MacroDiff{}, err
	}
	rem, err := ParseMacros(remoteSrc)
	if err != nil {
		return MacroDiff{}, err
	}
	locMap := map[string]MacroEntry{}
	for _, e := range loc {
		locMap[e.Name] = e
	}
	remMap := map[string]MacroEntry{}
	for _, e := range rem {
		remMap[e.Name] = e
	}
	diff := MacroDiff{}
	for name, r := range remMap {
		l, ok := locMap[name]
		if !ok {
			diff.Added = append(diff.Added, name)
		} else if l.Body != r.Body || l.Icon != r.Icon {
			diff.Modified = append(diff.Modified, name)
		} else {
			diff.Unchanged = append(diff.Unchanged, name)
		}
	}
	for name := range locMap {
		if _, ok := remMap[name]; !ok {
			diff.Removed = append(diff.Removed, name)
		}
	}
	sort.Strings(diff.Added)
	sort.Strings(diff.Modified)
	sort.Strings(diff.Removed)
	sort.Strings(diff.Unchanged)
	return diff, nil
}

// MergeMacros performs a three-way macro-level merge with conflict detection.
// strategy: "keep-local", "keep-remote", or "keep-both" (default).
func MergeMacros(baseSrc, localSrc, remoteSrc, strategy string) (merged string, conflicts []string, err error) {
	baseList, err := ParseMacros(baseSrc)
	if err != nil {
		return "", nil, err
	}
	locList, err := ParseMacros(localSrc)
	if err != nil {
		return "", nil, err
	}
	remList, err := ParseMacros(remoteSrc)
	if err != nil {
		return "", nil, err
	}
	toMap := func(xs []MacroEntry) map[string]MacroEntry {
		m := make(map[string]MacroEntry, len(xs))
		for _, x := range xs {
			m[x.Name] = x
		}
		return m
	}
	baseM, locM, remM := toMap(baseList), toMap(locList), toMap(remList)
	namesMap := map[string]bool{}
	for k := range locM {
		namesMap[k] = true
	}
	for k := range remM {
		namesMap[k] = true
	}
	var names []string
	for k := range namesMap {
		names = append(names, k)
	}
	sort.Strings(names)

	var out []MacroEntry
	for _, name := range names {
		l, hasL := locM[name]
		r, hasR := remM[name]
		b, hasB := baseM[name]
		switch {
		case hasL && !hasR:
			if !hasB || l.Body != b.Body || l.Icon != b.Icon {
				out = append(out, l)
			}
		case !hasL && hasR:
			if !hasB || r.Body != b.Body || r.Icon != b.Icon {
				out = append(out, r)
			}
		case hasL && hasR:
			if l.Body == r.Body && l.Icon == r.Icon {
				out = append(out, l)
				continue
			}
			lChanged := !hasB || l.Body != b.Body || l.Icon != b.Icon
			rChanged := !hasB || r.Body != b.Body || r.Icon != b.Icon
			if !lChanged && rChanged {
				out = append(out, r)
			} else if lChanged && !rChanged {
				out = append(out, l)
			} else {
				conflicts = append(conflicts, name)
				switch strategy {
				case "keep-remote":
					out = append(out, r)
				case "keep-local":
					out = append(out, l)
				default: // keep-both
					out = append(out, l)
					rCopy := r
					rCopy.Name = name + "_remote"
					out = append(out, rCopy)
				}
			}
		}
	}
	return FormatMacros(out), conflicts, nil
}

func profilePath(root string, scope Scope, profileName string) (string, error) {
	if scope != Account && scope != Character {
		return "", fmt.Errorf("invalid macro scope %q", scope)
	}
	clean := filepath.Clean(profileName)
	if clean == "." || clean == ".." || strings.ContainsAny(clean, `/\`) {
		return "", fmt.Errorf("invalid profile name %q", profileName)
	}
	return filepath.Join(root, ".wowsync-macro-profiles", string(scope), clean+".txt"), nil
}

// SaveProfile saves a macro file as a named profile, isolated by Account vs Character scope.
func SaveProfile(root string, f File, profileName string) error {
	p, err := profilePath(root, f.Scope, profileName)
	if err != nil {
		return err
	}
	data, err := Read(root, f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0600)
}

// SwitchProfile applies a saved macro profile to f, rejecting cross-scope Account/Character switches.
func SwitchProfile(root string, f File, profileName string) error {
	p, err := profilePath(root, f.Scope, profileName)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		otherScope := Character
		if f.Scope == Character {
			otherScope = Account
		}
		if op, oerr := profilePath(root, otherScope, profileName); oerr == nil {
			if _, serr := os.Stat(op); serr == nil {
				return ErrScopeMismatch
			}
		}
		return err
	}
	if err != nil {
		return err
	}
	return Write(root, f, data)
}
