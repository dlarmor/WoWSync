package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/dlarmor/WoWSync/internal/adapter"
	"github.com/dlarmor/WoWSync/internal/logging"
	"github.com/dlarmor/WoWSync/internal/macro"
	"github.com/dlarmor/WoWSync/internal/model"
	"github.com/dlarmor/WoWSync/internal/scanner"
	"github.com/dlarmor/WoWSync/internal/syncserver"
	"github.com/dlarmor/WoWSync/internal/updater"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var version = "dev"

type config struct{ Server, Token, Space, Device, Root string }

func cfgPath() string {
	if p := os.Getenv("WOWSYNC_CONFIG"); p != "" {
		return p
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".wowsync.json")
}
func load() config { var c config; b, _ := os.ReadFile(cfgPath()); _ = json.Unmarshal(b, &c); return c }
func save(c config) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(cfgPath(), b, 0600)
}
func main() {
	if closer, err := logging.Setup(); err != nil {
		log.Printf("日志初始化失败: %v", err)
	} else {
		defer closer.Close()
	}
	if len(os.Args) < 2 {
		scan(os.Args[1:])
		return
	}
	switch os.Args[1] {
	case "scan":
		scan(os.Args[2:])
	case "config":
		configure(os.Args[2:])
	case "login":
		login(os.Args[2:])
	case "push":
		push(os.Args[2:])
	case "pull":
		pull(os.Args[2:])
	case "status":
		status(os.Args[2:])
	case "rollback":
		rollback(os.Args[2:])
	case "delete-preview":
		deletePreview(os.Args[2:])
	case "delete":
		deleteSync(os.Args[2:])
	case "audit":
		auditLog(os.Args[2:])
	case "macro":
		macroCmd(os.Args[2:])
	case "flush":
		flushQueue(os.Args[2:])
	case "verify-wow":
		verifyWoW(os.Args[2:])
	case "doctor":
		doctor(os.Args[2:])
	case "update-check":
		updateCheck(os.Args[2:])
	case "self-update":
		selfUpdate(os.Args[2:])
	case "version":
		fmt.Println(version)
	case "watch":
		watch(os.Args[2:])
	default:
		scan(os.Args[1:])
	}
}
func scan(args []string) {
	f := flag.NewFlagSet("scan", flag.ExitOnError)
	root := f.String("root", ".", "WoW root")
	f.Parse(args)
	inv, e := scanner.Scan(*root)
	if e != nil {
		fatal(e)
	}
	out, _ := json.MarshalIndent(inv, "", "  ")
	fmt.Println(string(out))
}
func configure(args []string) {
	f := flag.NewFlagSet("config", flag.ExitOnError)
	root := f.String("root", "", "WoW root")
	server := f.String("server", "http://127.0.0.1:8787", "server URL")
	space := f.String("space", "default", "sync space")
	device := f.String("device", "local", "device name")
	f.Parse(args)
	if _, e := url.ParseRequestURI(*server); e != nil {
		fatal(fmt.Errorf("invalid server URL: %w", e))
	}
	if *space == "" || *device == "" {
		fatal(fmt.Errorf("space and device are required"))
	}
	c := load()
	if *root != "" {
		c.Root = *root
	}
	c.Server = *server
	c.Space = *space
	c.Device = *device
	if e := save(c); e != nil {
		fatal(e)
	}
	fmt.Println(cfgPath())
}
func login(args []string) {
	f := flag.NewFlagSet("login", flag.ExitOnError)
	token := f.String("token", "", "API key")
	f.Parse(args)
	if strings.TrimSpace(*token) == "" {
		fatal(fmt.Errorf("token is required"))
	}
	c := load()
	c.Token = *token
	if e := save(c); e != nil {
		fatal(e)
	}
	fmt.Println("logged in")
}
func push(args []string) {
	if e := doPush(args); e != nil {
		fatal(e)
	}
}
func doPush(args []string) error {
	f := flag.NewFlagSet("push", flag.ExitOnError)
	root := f.String("root", "", "WoW root")
	f.Parse(args)
	c := load()
	if *root != "" {
		c.Root = *root
	}
	if c.Root == "" {
		return fmt.Errorf("configure root first")
	}
	inv, e := scanner.Scan(c.Root)
	if e != nil {
		return e
	}
	files := []syncserver.File{}
	for _, x := range inv.Files {
		if _, ok := adapter.Match(x.Addon); !ok {
			continue
		}
		b, e := os.ReadFile(filepath.Join(c.Root, x.Path))
		if e != nil {
			return e
		}
		if int64(len(b)) > 8<<20 {
			return fmt.Errorf("saved variable %s is %.1f MiB and exceeds the 8 MiB safety limit; large plugin data is not uploaded automatically", x.Path, float64(x.Size)/(1<<20))
		}
		h := sha256.Sum256(b)
		key := x.Path
		parts := strings.Split(filepath.ToSlash(x.Path), "/")
		if x.Scope == model.Account {
			key = "plugin:" + strings.ToLower(x.Addon) + ":public"
		} else if x.Scope == model.Character {
			for i, part := range parts {
				if strings.EqualFold(part, "Account") && i+4 < len(parts) && strings.EqualFold(parts[i+4], "SavedVariables") {
					key = "plugin:" + strings.ToLower(x.Addon) + ":character:" + parts[i+2] + ":" + parts[i+3]
					break
				}
			}
		}
		files = append(files, syncserver.File{Path: x.Path, Addon: x.Addon, Scope: x.Scope, SyncKey: key, Content: string(b), Hash: hex.EncodeToString(h[:])})
	}
	// Macros are versioned alongside addon configuration, preserving account/character scope.
	macros, e := macro.Scan(c.Root)
	if e != nil {
		return e
	}
	for _, x := range macros.Files {
		b, e := macro.Read(c.Root, x)
		if e != nil {
			return e
		}
		scope := model.Account
		if x.Scope == macro.Character {
			scope = model.Character
		}
		h := sha256.Sum256(b)
		files = append(files, syncserver.File{Path: x.Path, Addon: "macros", Scope: scope, Content: string(b), Hash: hex.EncodeToString(h[:])})
	}
	files, e = mergePublicPluginFiles(files)
	if e != nil {
		return e
	}
	q := syncserver.OfflineQueue{Root: c.Root}
	client := syncserver.Client{BaseURL: strings.TrimRight(c.Server, "/"), Token: c.Token}
	// First flush any previously queued offline versions.
	if _, _, ferr := q.Flush(client); ferr != nil {
		if _, qerr := q.Enqueue(c.Space, c.Device, nil, files); qerr != nil {
			return qerr
		}
		return fmt.Errorf("offline: queued locally (%v)", ferr)
	}
	v, conf, e := client.Commit(c.Space, c.Device, nil, files)
	if e != nil {
		if _, qerr := q.Enqueue(c.Space, c.Device, nil, files); qerr != nil {
			return qerr
		}
		return fmt.Errorf("offline: queued locally (%v)", e)
	}
	if len(conf) > 0 {
		return fmt.Errorf("conflicts: %s", strings.Join(conf, ","))
	}
	fmt.Println(v.ID)
	return nil
}
func pull(args []string) {
	f := flag.NewFlagSet("pull", flag.ExitOnError)
	root := f.String("root", "", "WoW root")
	f.Parse(args)
	c := load()
	if *root != "" {
		c.Root = *root
	}
	v, e := syncserver.Client{BaseURL: strings.TrimRight(c.Server, "/"), Token: c.Token}.Download(c.Space)
	if e != nil {
		fatal(e)
	}
	snap, e := syncserver.Apply(c.Root, v)
	if e != nil {
		fatal(e)
	}
	fmt.Printf("applied %s snapshot=%s\n", v.ID, snap)
}
func mergePublicPluginFiles(files []syncserver.File) ([]syncserver.File, error) {
	out := make([]syncserver.File, 0, len(files))
	indexes := map[string]int{}
	for _, f := range files {
		if f.Scope == model.Account && strings.HasPrefix(f.SyncKey, "plugin:") {
			if idx, ok := indexes[f.SyncKey]; ok {
				rule, matched := adapter.Match(f.Addon)
				if !matched {
					continue
				}
				merged, _, err := adapter.MergeSavedVariables(rule.Addon, model.Account, out[idx].Content, f.Content)
				if err != nil {
					return nil, err
				}
				out[idx].Content = merged
				h := sha256.Sum256([]byte(merged))
				out[idx].Hash = hex.EncodeToString(h[:])
				continue
			}
			indexes[f.SyncKey] = len(out)
		}
		out = append(out, f)
	}
	return out, nil
}

func fatal(e error) { fmt.Fprintln(os.Stderr, e); os.Exit(1) }

func flushQueue(args []string) {
	f := flag.NewFlagSet("flush", flag.ExitOnError)
	root := f.String("root", "", "WoW root")
	f.Parse(args)
	c := load()
	if *root != "" {
		c.Root = *root
	}
	if c.Root == "" {
		fatal(fmt.Errorf("configure root first"))
	}
	q := syncserver.OfflineQueue{Root: c.Root}
	committed, rem, e := q.Flush(syncserver.Client{BaseURL: strings.TrimRight(c.Server, "/"), Token: c.Token})
	if e != nil {
		fatal(e)
	}
	fmt.Printf("committed=%d remaining=%d\n", len(committed), len(rem))
}

func status(args []string) {
	c := load()
	fmt.Printf("server=%s space=%s device=%s root=%s\n", c.Server, c.Space, c.Device, c.Root)
	if c.Root == "" {
		return
	}
	inv, e := scanner.Scan(c.Root)
	if e != nil {
		fatal(e)
	}
	fmt.Printf("files=%d\n", len(inv.Files))
}
func rollback(args []string) {
	f := flag.NewFlagSet("rollback", flag.ExitOnError)
	snap := f.String("snapshot", "", "snapshot directory")
	root := f.String("root", "", "WoW root")
	f.Parse(args)
	c := load()
	if *root == "" {
		*root = c.Root
	}
	if *snap == "" {
		fatal(fmt.Errorf("snapshot required"))
	}
	if e := syncserver.RestoreSnapshot(*root, *snap); e != nil {
		fatal(e)
	}
	fmt.Printf("restored %s\n", *snap)
}

func deletePreview(args []string) {
	f := flag.NewFlagSet("delete-preview", flag.ExitOnError)
	root := f.String("root", "", "WoW root")
	f.Parse(args)
	c := load()
	if *root != "" {
		c.Root = *root
	}
	if c.Root == "" {
		fatal(fmt.Errorf("configure root first"))
	}
	v, e := syncserver.Client{BaseURL: strings.TrimRight(c.Server, "/"), Token: c.Token}.Download(c.Space)
	if e != nil {
		fatal(e)
	}
	plan, e := syncserver.PreviewApply(c.Root, v)
	if e != nil {
		fatal(e)
	}
	out, _ := json.MarshalIndent(plan, "", "  ")
	fmt.Println(string(out))
}

func deleteSync(args []string) {
	f := flag.NewFlagSet("delete", flag.ExitOnError)
	root := f.String("root", "", "WoW root")
	confirm := f.String("confirm", "", "must be DELETE to remove missing managed files")
	f.Parse(args)
	if *confirm != "DELETE" {
		fatal(fmt.Errorf("explicit confirmation required: pass --confirm DELETE"))
	}
	c := load()
	if *root != "" {
		c.Root = *root
	}
	if c.Root == "" {
		fatal(fmt.Errorf("configure root first"))
	}
	v, e := syncserver.Client{BaseURL: strings.TrimRight(c.Server, "/"), Token: c.Token}.Download(c.Space)
	if e != nil {
		fatal(e)
	}
	plan, e := syncserver.PreviewApply(c.Root, v)
	if e != nil {
		fatal(e)
	}
	snap, e := syncserver.ApplyWithDeletes(c.Root, v, true)
	if e != nil {
		fatal(e)
	}
	fmt.Printf("applied %s snapshot=%s deleted=%d\n", v.ID, snap, len(plan.Delete))
}

func auditLog(args []string) {
	f := flag.NewFlagSet("audit", flag.ExitOnError)
	root := f.String("root", "", "WoW root")
	f.Parse(args)
	c := load()
	if *root != "" {
		c.Root = *root
	}
	if c.Root == "" {
		fatal(fmt.Errorf("configure root first"))
	}
	entries, e := syncserver.ReadAudit(c.Root)
	if e != nil {
		fatal(e)
	}
	out, _ := json.MarshalIndent(entries, "", "  ")
	fmt.Println(string(out))
}

func macroCmd(args []string) {
	if len(args) == 0 {
		fatal(fmt.Errorf("macro subcommand required: list|set|profile-save|profile-switch|preview"))
	}
	sub := args[0]
	f := flag.NewFlagSet("macro "+sub, flag.ExitOnError)
	root := f.String("root", "", "WoW root")
	fileRel := f.String("file", "", "relative macros-cache.txt path")
	name := f.String("name", "", "macro name")
	icon := f.String("icon", "INV_MISC_QUESTIONMARK", "macro icon")
	body := f.String("body", "", "macro body")
	profile := f.String("profile", "", "macro profile name")
	remoteFile := f.String("remote", "", "remote macros-cache.txt path for preview")
	f.Parse(args[1:])
	c := load()
	if *root != "" {
		c.Root = *root
	}
	if c.Root == "" {
		fatal(fmt.Errorf("configure root first"))
	}
	inv, e := scanner.Scan(c.Root)
	_ = inv
	macros, e := macro.Scan(c.Root)
	if e != nil {
		fatal(e)
	}
	findFile := func(rel string) (macro.File, bool) {
		for _, m := range macros.Files {
			if filepath.ToSlash(m.Path) == filepath.ToSlash(rel) {
				return m, true
			}
		}
		return macro.File{}, false
	}
	switch sub {
	case "list":
		out, _ := json.MarshalIndent(macros.Files, "", "  ")
		fmt.Println(string(out))
	case "set":
		mf, ok := findFile(*fileRel)
		if !ok {
			fatal(fmt.Errorf("macro file not found: %s", *fileRel))
		}
		raw, e := macro.Read(c.Root, mf)
		if e != nil {
			fatal(e)
		}
		updated, e := macro.UpsertMacro(string(raw), macro.MacroEntry{Name: *name, Icon: *icon, Body: *body})
		if e != nil {
			fatal(e)
		}
		if e := macro.Write(c.Root, mf, []byte(updated)); e != nil {
			fatal(e)
		}
		fmt.Println("updated", mf.Path)
	case "profile-save":
		mf, ok := findFile(*fileRel)
		if !ok {
			fatal(fmt.Errorf("macro file not found: %s", *fileRel))
		}
		if e := macro.SaveProfile(c.Root, mf, *profile); e != nil {
			fatal(e)
		}
		fmt.Println("saved profile", *profile, "scope="+string(mf.Scope))
	case "profile-switch":
		mf, ok := findFile(*fileRel)
		if !ok {
			fatal(fmt.Errorf("macro file not found: %s", *fileRel))
		}
		if e := macro.SwitchProfile(c.Root, mf, *profile); e != nil {
			fatal(e)
		}
		fmt.Println("switched profile", *profile)
	case "preview":
		mf, ok := findFile(*fileRel)
		if !ok {
			fatal(fmt.Errorf("macro file not found: %s", *fileRel))
		}
		loc, e := macro.Read(c.Root, mf)
		if e != nil {
			fatal(e)
		}
		rem, e := os.ReadFile(*remoteFile)
		if e != nil {
			fatal(e)
		}
		diff, e := macro.PreviewMacros(string(loc), string(rem))
		if e != nil {
			fatal(e)
		}
		out, _ := json.MarshalIndent(diff, "", "  ")
		fmt.Println(string(out))
	default:
		fatal(fmt.Errorf("unknown macro subcommand %q", sub))
	}
}

func watch(args []string) {
	f := flag.NewFlagSet("watch", flag.ExitOnError)
	interval := f.Duration("interval", 30*time.Second, "poll interval")
	once := f.Bool("once", false, "run one sync cycle")
	marker := f.String("marker", "", "file indicating WoW is running")
	f.Parse(args)
	c := load()
	if c.Root == "" {
		fatal(fmt.Errorf("configure root first"))
	}
	if *marker == "" {
		*marker = filepath.Join(c.Root, ".wowsync-game-running")
	}
	var previous string
	run := func() {
		inv, err := scanner.Scan(c.Root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "watch scan:", err)
			return
		}
		sigBytes, _ := json.Marshal(inv.Files)
		sig := string(sigBytes)
		if sig == previous {
			return
		}
		if _, e := os.Stat(*marker); e == nil {
			fmt.Fprintln(os.Stderr, "WoW appears to be running, skipping sync")
			return
		}
		if e := doPush(nil); e != nil {
			fmt.Fprintln(os.Stderr, "sync skipped:", e)
		} else {
			previous = sig
			fmt.Println("sync completed")
		}
	}
	run()
	if *once {
		return
	}
	t := time.NewTicker(*interval)
	defer t.Stop()
	for range t.C {
		run()
	}
}

func verifyWoW(args []string) {
	f := flag.NewFlagSet("verify-wow", flag.ExitOnError)
	root := f.String("root", "", "WoW _retail_ root")
	f.Parse(args)
	c := load()
	if *root != "" {
		c.Root = *root
	}
	if c.Root == "" {
		fatal(fmt.Errorf("root required"))
	}
	wtf := filepath.Join(c.Root, "WTF", "Account")
	info, err := os.Stat(wtf)
	if err != nil || !info.IsDir() {
		fatal(fmt.Errorf("invalid WoW root %q: missing WTF/Account directory", c.Root))
	}
	inv, err := scanner.Scan(c.Root)
	if err != nil {
		fatal(err)
	}
	macros, _ := macro.Scan(c.Root)
	out, _ := json.MarshalIndent(map[string]any{
		"ok":         true,
		"root":       c.Root,
		"wtfAccount": wtf,
		"svFiles":    len(inv.Files),
		"macroFiles": len(macros.Files),
	}, "", "  ")
	fmt.Println(string(out))
}

func doctor(args []string) {
	c := load()
	report := map[string]any{
		"version": version,
		"os":      runtime.GOOS,
		"arch":    runtime.GOARCH,
		"config":  cfgPath(),
		"server":  c.Server,
		"space":   c.Space,
		"device":  c.Device,
		"root":    c.Root,
	}
	if c.Server != "" {
		start := time.Now()
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(strings.TrimRight(c.Server, "/") + "/healthz")
		if err != nil {
			report["serverHealth"] = "error: " + err.Error()
		} else {
			resp.Body.Close()
			report["serverHealth"] = fmt.Sprintf("status=%d latency_ms=%d", resp.StatusCode, time.Since(start).Milliseconds())
		}
	}
	if c.Root != "" {
		if items, err := (syncserver.OfflineQueue{Root: c.Root}).List(); err == nil {
			report["offlineQueued"] = len(items)
		}
		if entries, err := syncserver.ReadAudit(c.Root); err == nil {
			report["auditEntries"] = len(entries)
		}
	}
	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))
}

func updateCheck(args []string) {
	f := flag.NewFlagSet("update-check", flag.ExitOnError)
	manifest := f.String("manifest", "", "release manifest URL or local JSON path")
	f.Parse(args)
	if *manifest == "" {
		msg, e := updater.Run(version, "wowsync", false)
		if e != nil {
			fatal(e)
		}
		fmt.Println(msg)
		return
	}
	var raw []byte
	var err error
	if strings.HasPrefix(*manifest, "http://") || strings.HasPrefix(*manifest, "https://") {
		resp, rerr := (&http.Client{Timeout: 10 * time.Second}).Get(*manifest)
		if rerr != nil {
			fatal(rerr)
		}
		defer resp.Body.Close()
		var buf [64 * 1024]byte
		n, _ := resp.Body.Read(buf[:])
		raw = buf[:n]
	} else {
		raw, err = os.ReadFile(*manifest)
		if err != nil {
			fatal(err)
		}
	}
	var m struct {
		Version string            `json:"version"`
		URL     string            `json:"url"`
		SHA256  map[string]string `json:"sha256"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		fatal(err)
	}
	platform := runtime.GOOS + "-" + runtime.GOARCH
	out, _ := json.MarshalIndent(map[string]any{
		"current":   version,
		"latest":    m.Version,
		"hasUpdate": m.Version != "" && m.Version != version,
		"platform":  platform,
		"sha256":    m.SHA256[platform],
		"url":       m.URL,
	}, "", "  ")
	fmt.Println(string(out))
}

func selfUpdate(args []string) {
	f := flag.NewFlagSet("self-update", flag.ExitOnError)
	manifest := f.String("manifest", "", "release manifest URL or local JSON path")
	dryRun := f.Bool("dry-run", false, "verify manifest without replacing executable")
	f.Parse(args)
	if *manifest == "" {
		msg, e := updater.Run(version, "wowsync", !*dryRun)
		if e != nil {
			fatal(e)
		}
		fmt.Println(msg)
		return
	}
	raw, err := readManifestOrAsset(*manifest)
	if err != nil {
		fatal(err)
	}
	var m struct {
		Version  string            `json:"version"`
		URL      string            `json:"url"`
		SHA256   map[string]string `json:"sha256"`
		Download map[string]string `json:"download"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		fatal(err)
	}
	platform := runtime.GOOS + "-" + runtime.GOARCH
	if m.Version == "" || m.Version == version {
		fmt.Printf("already up to date (%s)\n", version)
		return
	}
	dl := m.Download[platform]
	wantSHA := strings.ToLower(strings.TrimSpace(m.SHA256[platform]))
	if dl == "" || wantSHA == "" {
		fatal(fmt.Errorf("manifest missing download or sha256 for %s", platform))
	}
	if *dryRun {
		out, _ := json.MarshalIndent(map[string]any{
			"current":  version,
			"latest":   m.Version,
			"platform": platform,
			"download": dl,
			"sha256":   wantSHA,
			"dryRun":   true,
		}, "", "  ")
		fmt.Println(string(out))
		return
	}
	bin, err := readManifestOrAsset(dl)
	if err != nil {
		fatal(err)
	}
	sum := sha256.Sum256(bin)
	gotSHA := hex.EncodeToString(sum[:])
	if gotSHA != wantSHA {
		fatal(fmt.Errorf("sha256 mismatch: got %s want %s", gotSHA, wantSHA))
	}
	exe, err := os.Executable()
	if err != nil {
		fatal(err)
	}
	tmp := exe + ".new"
	if err := os.WriteFile(tmp, bin, 0755); err != nil {
		fatal(err)
	}
	if err := os.Rename(tmp, exe); err != nil {
		_ = os.Remove(tmp)
		fatal(err)
	}
	fmt.Printf("updated %s -> %s (%s)\n", version, m.Version, exe)
}

func readManifestOrAsset(src string) ([]byte, error) {
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		resp, err := (&http.Client{Timeout: 30 * time.Second}).Get(src)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("fetch %s: status %d", src, resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	}
	return os.ReadFile(src)
}
