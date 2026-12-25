package adapter

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// LuaTable represents an ordered Lua table supporting string and integer keys.
type LuaTable struct {
	Entries []LuaEntry
}

// LuaEntry is a single key/value pair inside a LuaTable.
type LuaEntry struct {
	Key   any // string, int64, or nil (positional)
	Value any // string, float64, int64, bool, *LuaTable, or nil
}

// Get returns the value for a string key if present.
func (t *LuaTable) Get(key string) (any, bool) {
	if t == nil {
		return nil, false
	}
	for _, e := range t.Entries {
		if k, ok := e.Key.(string); ok && k == key {
			return e.Value, true
		}
	}
	return nil, false
}

// Set inserts or updates a string key in the LuaTable.
func (t *LuaTable) Set(key string, val any) {
	for i := range t.Entries {
		if k, ok := t.Entries[i].Key.(string); ok && k == key {
			t.Entries[i].Value = val
			return
		}
	}
	t.Entries = append(t.Entries, LuaEntry{Key: key, Value: val})
}

// Delete removes a string key if present.
func (t *LuaTable) Delete(key string) {
	out := t.Entries[:0]
	for _, e := range t.Entries {
		if k, ok := e.Key.(string); ok && k == key {
			continue
		}
		out = append(out, e)
	}
	t.Entries = out
}

// Clone deep-copies a LuaTable.
func (t *LuaTable) Clone() *LuaTable {
	if t == nil {
		return nil
	}
	cp := &LuaTable{Entries: make([]LuaEntry, len(t.Entries))}
	for i, e := range t.Entries {
		cp.Entries[i] = LuaEntry{Key: e.Key, Value: cloneLuaValue(e.Value)}
	}
	return cp
}

func cloneLuaValue(v any) any {
	if tb, ok := v.(*LuaTable); ok {
		return tb.Clone()
	}
	return v
}

// SavedVarsFile represents top-level `VarName = <value>` assignments in a WoW SavedVariables file.
type SavedVarsFile struct {
	Order []string
	Vars  map[string]any
}

// ParseSavedVars parses WoW SavedVariables Lua text into structured tables.
func ParseSavedVars(src string) (*SavedVarsFile, error) {
	p := &luaParser{src: src}
	out := &SavedVarsFile{Vars: map[string]any{}}
	for {
		p.skipWSAndComments()
		if p.eof() {
			break
		}
		name, ok := p.readIdent()
		if !ok {
			return nil, fmt.Errorf("expected variable name at offset %d", p.pos)
		}
		p.skipWSAndComments()
		if !p.consume('=') {
			return nil, fmt.Errorf("expected '=' after %s at offset %d", name, p.pos)
		}
		val, err := p.readValue()
		if err != nil {
			return nil, err
		}
		if _, exists := out.Vars[name]; !exists {
			out.Order = append(out.Order, name)
		}
		out.Vars[name] = val
		p.skipWSAndComments()
		p.consume(';')
	}
	return out, nil
}

// Format renders SavedVarsFile back into deterministic WoW SavedVariables Lua.
func (f *SavedVarsFile) Format() string {
	var b strings.Builder
	for i, name := range f.Order {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(name)
		b.WriteString(" = ")
		writeLuaValue(&b, f.Vars[name], 0)
		b.WriteByte('\n')
	}
	return b.String()
}

func writeLuaValue(b *strings.Builder, v any, indent int) {
	switch x := v.(type) {
	case nil:
		b.WriteString("nil")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		b.WriteString(strconv.FormatFloat(x, 'g', -1, 64))
	case string:
		b.WriteString(quoteLuaString(x))
	case *LuaTable:
		if x == nil || len(x.Entries) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		entries := append([]LuaEntry(nil), x.Entries...)
		sort.SliceStable(entries, func(i, j int) bool {
			si, okI := entries[i].Key.(string)
			sj, okJ := entries[j].Key.(string)
			if okI && okJ {
				return si < sj
			}
			return false
		})
		pad := strings.Repeat("\t", indent+1)
		for _, e := range entries {
			b.WriteString(pad)
			switch k := e.Key.(type) {
			case string:
				b.WriteByte('[')
				b.WriteString(quoteLuaString(k))
				b.WriteString("] = ")
			case int64:
				b.WriteByte('[')
				b.WriteString(strconv.FormatInt(k, 10))
				b.WriteString("] = ")
			}
			writeLuaValue(b, e.Value, indent+1)
			b.WriteString(",\n")
		}
		b.WriteString(strings.Repeat("\t", indent))
		b.WriteByte('}')
	default:
		b.WriteString("nil")
	}
}

func quoteLuaString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(s[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

type luaParser struct {
	src string
	pos int
}

func (p *luaParser) eof() bool { return p.pos >= len(p.src) }

func (p *luaParser) skipWSAndComments() {
	for !p.eof() {
		c := p.src[p.pos]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			p.pos++
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "--[[") {
			p.pos += 4
			if idx := strings.Index(p.src[p.pos:], "]]"); idx >= 0 {
				p.pos += idx + 2
			} else {
				p.pos = len(p.src)
			}
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "--") {
			for !p.eof() && p.src[p.pos] != '\n' {
				p.pos++
			}
			continue
		}
		break
	}
}

func (p *luaParser) consume(ch byte) bool {
	if !p.eof() && p.src[p.pos] == ch {
		p.pos++
		return true
	}
	return false
}

func (p *luaParser) readIdent() (string, bool) {
	p.skipWSAndComments()
	if p.eof() {
		return "", false
	}
	start := p.pos
	r := rune(p.src[p.pos])
	if !unicode.IsLetter(r) && r != '_' {
		return "", false
	}
	p.pos++
	for !p.eof() {
		r = rune(p.src[p.pos])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		p.pos++
	}
	return p.src[start:p.pos], true
}

func (p *luaParser) readValue() (any, error) {
	p.skipWSAndComments()
	if p.eof() {
		return nil, fmt.Errorf("unexpected EOF at %d", p.pos)
	}
	switch p.src[p.pos] {
	case '{':
		return p.readTable()
	case '"', '\'':
		return p.readString()
	}
	if strings.HasPrefix(p.src[p.pos:], "[[") {
		p.pos += 2
		idx := strings.Index(p.src[p.pos:], "]]")
		if idx < 0 {
			return nil, fmt.Errorf("unterminated long string")
		}
		s := p.src[p.pos : p.pos+idx]
		p.pos += idx + 2
		return s, nil
	}
	if strings.HasPrefix(p.src[p.pos:], "true") && !isIdentCharAt(p.src, p.pos+4) {
		p.pos += 4
		return true, nil
	}
	if strings.HasPrefix(p.src[p.pos:], "false") && !isIdentCharAt(p.src, p.pos+5) {
		p.pos += 5
		return false, nil
	}
	if strings.HasPrefix(p.src[p.pos:], "nil") && !isIdentCharAt(p.src, p.pos+3) {
		p.pos += 3
		return nil, nil
	}
	return p.readNumber()
}

func isIdentCharAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	r := rune(s[i])
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func (p *luaParser) readString() (string, error) {
	quote := p.src[p.pos]
	p.pos++
	var b strings.Builder
	for !p.eof() {
		c := p.src[p.pos]
		p.pos++
		if c == quote {
			return b.String(), nil
		}
		if c == '\\' && !p.eof() {
			esc := p.src[p.pos]
			p.pos++
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '\\', '"', '\'':
				b.WriteByte(esc)
			default:
				b.WriteByte(esc)
			}
			continue
		}
		b.WriteByte(c)
	}
	return "", fmt.Errorf("unterminated string")
}

func (p *luaParser) readNumber() (any, error) {
	start := p.pos
	if p.src[p.pos] == '-' || p.src[p.pos] == '+' {
		p.pos++
	}
	hasDot := false
	for !p.eof() {
		c := p.src[p.pos]
		if c >= '0' && c <= '9' {
			p.pos++
		} else if c == '.' && !hasDot {
			hasDot = true
			p.pos++
		} else if c == 'e' || c == 'E' {
			hasDot = true
			p.pos++
			if !p.eof() && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
				p.pos++
			}
		} else {
			break
		}
	}
	raw := p.src[start:p.pos]
	if raw == "" || raw == "-" || raw == "+" {
		return nil, fmt.Errorf("invalid number at %d", start)
	}
	if !hasDot {
		if iv, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return iv, nil
		}
	}
	fv, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid number %q: %w", raw, err)
	}
	return fv, nil
}

func (p *luaParser) readTable() (*LuaTable, error) {
	p.pos++ // skip '{'
	t := &LuaTable{}
	var posIdx int64 = 1
	for {
		p.skipWSAndComments()
		if p.eof() {
			return nil, fmt.Errorf("unterminated table")
		}
		if p.consume('}') {
			return t, nil
		}
		var key any
		if p.consume('[') {
			k, err := p.readValue()
			if err != nil {
				return nil, err
			}
			p.skipWSAndComments()
			if !p.consume(']') {
				return nil, fmt.Errorf("expected ']' at %d", p.pos)
			}
			p.skipWSAndComments()
			if !p.consume('=') {
				return nil, fmt.Errorf("expected '=' after key at %d", p.pos)
			}
			key = k
		} else {
			save := p.pos
			if ident, ok := p.readIdent(); ok {
				p.skipWSAndComments()
				if p.consume('=') {
					key = ident
				} else {
					p.pos = save
				}
			} else {
				p.pos = save
			}
		}
		val, err := p.readValue()
		if err != nil {
			return nil, err
		}
		if key == nil {
			key = posIdx
			posIdx++
		}
		t.Entries = append(t.Entries, LuaEntry{Key: key, Value: val})
		p.skipWSAndComments()
		if !p.consume(',') && !p.consume(';') {
			p.skipWSAndComments()
			if !p.consume('}') {
				return nil, fmt.Errorf("expected ',' or '}' at %d", p.pos)
			}
			return t, nil
		}
	}
}
