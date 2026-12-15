package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const claudeModelCache = "claude-desktop-models.json"
const claudeProfileID = "8f96d38e-d52e-4dd8-b154-a063b0d18923"

var claudeProfileKeys = []string{"inferenceGatewayBaseUrl", "inferenceGatewayAuthScheme", "inferenceGatewayApiKey", "inferenceProvider", "modelDiscoveryEnabled", "inferenceModels"}
var claudeDesktopMu sync.Mutex

func readDesktopObject(path string) (object, error) {
	data, err := readOptional(path)
	if err != nil || data == nil {
		return nil, err
	}
	v, err := decodeObject(bytes.TrimPrefix(data, []byte("\ufeff")))
	if err != nil {
		return nil, fmt.Errorf("Expected a JSON object in %s", filepath.Base(path))
	}
	return v, nil
}
func writeDesktopObject(path string, value object) error {
	mode := os.FileMode(0600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := writeJSON(path, value); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}
func writeDesktopChange(path string, before, after object, removeEmpty bool) error {
	if removeEmpty && len(after) == 0 {
		if before != nil {
			return removeOptional(path)
		}
		return nil
	}
	if reflect.DeepEqual(before, after) {
		return nil
	}
	return writeDesktopObject(path, after)
}
func copyObject(v object) object {
	out := object{}
	for k, v := range v {
		out[k] = v
	}
	return out
}
func picked(v object, keys []string) object {
	out := object{}
	for _, key := range keys {
		if value, ok := v[key]; ok {
			out[key] = value
		}
	}
	return out
}
func restoredKeys(v object, keys []string, saved object) object {
	out := copyObject(v)
	for _, key := range keys {
		delete(out, key)
	}
	for key, value := range saved {
		out[key] = value
	}
	return out
}
func (a *App) localGatewayKey(name string, strict bool) (string, error) {
	path := a.path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		_, err = file.WriteString(hex.EncodeToString(key))
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return readLocalGatewayKey(path, strict)
}

func readLocalGatewayKey(path string, strict bool) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Invalid local gateway key file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", errors.New("Empty local gateway key")
	}
	if strict {
		decoded, e := hex.DecodeString(value)
		if e != nil || len(decoded) != 32 || strings.ToLower(value) != value {
			return "", errors.New("Invalid local Grok gateway key file")
		}
	}
	return value, nil
}
func (a *App) claudeGatewayKey() (string, error) {
	return a.localGatewayKey("claude-gateway-key", false)
}
func claudeDesktopDirs(home, platform, local string) []string {
	base := filepath.Join(home, "Library", "Application Support")
	if platform == "windows" {
		base = local
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
	} else if platform == "linux" {
		base = filepath.Join(home, ".config")
	} else if platform != "darwin" {
		return nil
	}
	dirs := []string{}
	for _, name := range []string{"Claude", "Claude-3p"} {
		exact := filepath.Join(base, name)
		if platform == "windows" {
			if _, err := os.Stat(exact); errors.Is(err, os.ErrNotExist) {
				entries, _ := os.ReadDir(base)
				names := []string{}
				for _, e := range entries {
					if e.IsDir() && strings.HasPrefix(e.Name(), "Claude") && strings.Contains(e.Name(), "-3p") == strings.Contains(name, "-3p") {
						names = append(names, e.Name())
					}
				}
				sort.Strings(names)
				for _, n := range names {
					candidate := filepath.Join(base, n)
					if _, e := os.Stat(filepath.Join(candidate, "claude_desktop_config.json")); e == nil {
						exact = candidate
						break
					}
				}
			}
		}
		dirs = append(dirs, exact)
	}
	return dirs
}

type claudeDesktopFiles struct {
	Configs       []string
	Profile, Meta string
}

func desktopFiles(dirs []string) (claudeDesktopFiles, error) {
	if len(dirs) != 2 {
		return claudeDesktopFiles{}, errors.New("Invalid Claude Desktop state directories")
	}
	library := filepath.Join(dirs[1], "configLibrary")
	return claudeDesktopFiles{Configs: []string{filepath.Join(dirs[0], "claude_desktop_config.json"), filepath.Join(dirs[1], "claude_desktop_config.json")}, Profile: filepath.Join(library, claudeProfileID+".json"), Meta: filepath.Join(library, "_meta.json")}, nil
}
func readDesktopMeta(path string) (object, error) {
	meta, err := readDesktopObject(path)
	if err != nil {
		return nil, err
	}
	if v, ok := meta["entries"]; ok && arr(v) == nil {
		return nil, errors.New("Expected a Claude configLibrary entries array")
	}
	return meta, nil
}
func claudeDesktopModels(routes []claudeRoute) []any {
	out := []any{}
	for _, r := range routes {
		entry := object{"name": r.ID}
		if r.Name != "" {
			entry["labelOverride"] = r.Name
		}
		if r.BehavesAs != "" && r.MaxEffort != "" {
			entry["behavesAs"] = r.BehavesAs
			entry["maxEffort"] = r.MaxEffort
		}
		if r.Supports1M {
			entry["supports1m"] = true
			entry["prefer1m"] = true
		}
		out = append(out, entry)
		if len(out) == 200 {
			break
		}
	}
	return out
}
func (a *App) claudeDesktopRedirected(profile object) bool {
	return profile != nil && (profile["inferenceProvider"] != "gateway" || profile["inferenceGatewayBaseUrl"] != fmt.Sprintf("http://127.0.0.1:%d/claude-desktop", a.options.Ports.Claude))
}

func (a *App) restoreClaudeDesktop() error {
	claudeDesktopMu.Lock()
	defer claudeDesktopMu.Unlock()
	return a.restoreClaudeDesktopLocked()
}
func (a *App) restoreClaudeDesktopLocked() error {
	journal := a.path("claude-desktop-state.json")
	state, err := readDesktopObject(journal)
	if err != nil || state == nil {
		return err
	}
	target, err := desktopFiles(stringsOf(state["dirs"]))
	if err != nil {
		return err
	}
	configs := []object{}
	for _, path := range target.Configs {
		v, e := readDesktopObject(path)
		if e != nil {
			return e
		}
		configs = append(configs, v)
	}
	meta, err := readDesktopMeta(target.Meta)
	if err != nil {
		return err
	}
	profile, err := readDesktopObject(target.Profile)
	if err != nil {
		return err
	}
	var localKey string
	if profile != nil {
		localKey, err = readLocalGatewayKey(a.path("claude-gateway-key"), false)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if state["phase"] == "active" && a.claudeDesktopRedirected(profile) {
		// The user repurposed this profile at the same ID. Leave it registered
		// and selected as they left it. A loopback key still present in the
		// redirected profile belongs exclusively to the previous destination.
		if localKey != "" && profile["inferenceGatewayApiKey"] == localKey {
			next := copyObject(profile)
			delete(next, "inferenceGatewayApiKey")
			if err = writeDesktopChange(target.Profile, profile, next, false); err != nil {
				return err
			}
		}
		return removeOptional(journal)
	}
	if state["phase"] != "restoring" {
		next := copyObject(state)
		next["phase"] = "restoring"
		if err = writeDesktopObject(journal, next); err != nil {
			return err
		}
	}
	beforeConfigs := arr(state["configs"])
	if len(beforeConfigs) != 2 {
		return errors.New("Invalid Claude Desktop state configs")
	}
	if meta["appliedId"] == claudeProfileID {
		for i, config := range configs {
			if config["deploymentMode"] == "3p" {
				saved := obj(beforeConfigs[i])
				if err = writeDesktopChange(target.Configs[i], config, restoredKeys(config, []string{"deploymentMode"}, obj(saved["fields"])), saved["existed"] != true); err != nil {
					return err
				}
			}
		}
	}
	savedMeta := obj(state["meta"])
	if meta != nil {
		next := copyObject(meta)
		if next["appliedId"] == claudeProfileID {
			next = restoredKeys(next, []string{"appliedId"}, obj(savedMeta["fields"]))
			registered := false
			for _, v := range arr(meta["entries"]) {
				entry := obj(v)
				if entry["id"] != nil && entry["id"] == next["appliedId"] {
					registered = true
				}
			}
			if savedMeta["priorIdRegistered"] == true && !registered {
				delete(next, "appliedId")
				for _, v := range arr(meta["entries"]) {
					id := obj(v)["id"]
					if id != nil && id != claudeProfileID {
						next["appliedId"] = id
						break
					}
				}
			}
		}
		if arr(next["entries"]) != nil {
			entries := []any{}
			for _, v := range arr(next["entries"]) {
				entry := obj(v)
				if entry["id"] != claudeProfileID {
					entries = append(entries, v)
					continue
				}
				saved := obj(savedMeta["entry"])
				if saved == nil {
					continue
				}
				if entry["name"] == "Kobashi" {
					entry = restoredKeys(entry, []string{"name"}, saved)
				}
				entries = append(entries, entry)
			}
			next["entries"] = entries
			if len(entries) == 0 && savedMeta["hadEntries"] != true {
				delete(next, "entries")
			}
		}
		if err = writeDesktopChange(target.Meta, meta, next, savedMeta["existed"] != true); err != nil {
			return err
		}
	}
	if profile != nil {
		saved := obj(state["profile"])
		restore := []string{"inferenceProvider", "inferenceGatewayBaseUrl", "inferenceModels"}
		applied := object{"modelDiscoveryEnabled": true, "inferenceGatewayAuthScheme": "bearer"}
		if localKey != "" {
			applied["inferenceGatewayApiKey"] = localKey
		}
		for field, expected := range applied {
			if profile[field] == expected {
				restore = append(restore, field)
			}
		}
		prior := picked(obj(saved["fields"]), restore)
		if err = writeDesktopChange(target.Profile, profile, restoredKeys(profile, restore, prior), saved["existed"] != true); err != nil {
			return err
		}
	}
	return removeOptional(journal)
}
func (a *App) prepareClaudeDesktop(ctx context.Context, refresh bool) error {
	// The selected profile is snapshotted at Desktop startup. Discover before
	// selecting it: the HTTP discovery list alone cannot set behavesAs/prefer1m.
	raw, err := a.discover(ctx, false)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		log.Printf("Claude Desktop model discovery unavailable: %v", err)
		if refresh {
			return nil
		}
		return a.applyClaudeDesktop(nil, false)
	}
	return a.applyClaudeDesktop(buildClaudeRoutes(raw), refresh)
}

// The launcher owns the action lock. Only prepare the Kobashi picker if the
// user is still using it. A prior CLI-only install may have no journal yet.
func (a *App) refreshClaudeBeforeOpen(ctx context.Context) error {
	state := a.snapshot()
	if !state.Claude || state.Token == "" {
		return nil
	}
	_, err := os.Stat(a.path("claude-desktop-state.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ctx, cancel, _ := a.bindSession(ctx, "claude")
	defer cancel()
	return a.prepareClaudeDesktop(ctx, err == nil)
}

// Publishing is driven by catalog changes, never a synchronous side effect
// of a model-list read or message. Discard superseded work before file I/O.
func (a *App) publishClaudeRoutes(raw []object, version uint64, epoch context.Context) {
	defer a.wg.Done()
	routes := buildClaudeRoutes(raw)
	a.actions.Lock()
	defer a.actions.Unlock()
	a.mu.RLock()
	valid := epoch.Err() == nil && a.catalogVersion == version && a.activeLocked("claude")
	a.mu.RUnlock()
	if valid {
		if err := a.applyClaudeDesktop(routes, true); err != nil {
			a.report(err)
		}
	}
}
func (a *App) applyClaudeDesktop(routes []claudeRoute, refresh bool) error {
	claudeDesktopMu.Lock()
	defer claudeDesktopMu.Unlock()
	return a.applyClaudeDesktopLocked(routes, refresh)
}
func (a *App) applyClaudeDesktopLocked(routes []claudeRoute, refresh bool) error {
	journal := a.path("claude-desktop-state.json")
	state, err := readDesktopObject(journal)
	if err != nil {
		return err
	}
	if refresh && state["phase"] != "active" {
		return nil
	}
	if state["phase"] == "restoring" {
		if err = a.restoreClaudeDesktopLocked(); err != nil {
			return err
		}
		state = nil
	}
	dirs := stringsOf(state["dirs"])
	if len(dirs) == 0 {
		local := ""
		// Respect Windows Known Folder redirection in a normal launch. An
		// explicitly isolated Home must never reach the real user's AppData.
		if home, err := os.UserHomeDir(); err == nil && sameDesktopPath(home, a.options.Home) {
			local = os.Getenv("LOCALAPPDATA")
		}
		dirs = claudeDesktopDirs(a.options.Home, runtime.GOOS, local)
	}
	if dirs == nil {
		return nil
	}
	hasApp := false
	if runtime.GOOS == "darwin" {
		for _, app := range []string{"/Applications/Claude.app", filepath.Join(a.options.Home, "Applications", "Claude.app")} {
			if _, e := os.Stat(app); e == nil {
				hasApp = true
			}
		}
	}
	present := false
	for _, dir := range dirs {
		if _, e := os.Stat(dir); e == nil {
			present = true
		}
	}
	if state == nil && !hasApp && !present {
		return nil
	}
	target, err := desktopFiles(dirs)
	if err != nil {
		return err
	}
	configs := []object{}
	for _, path := range target.Configs {
		v, e := readDesktopObject(path)
		if e != nil {
			return e
		}
		configs = append(configs, v)
	}
	meta, err := readDesktopMeta(target.Meta)
	if err != nil {
		return err
	}
	selected := meta["appliedId"] == claudeProfileID && configs[0]["deploymentMode"] == "3p" && configs[1]["deploymentMode"] == "3p"
	if state["phase"] == "active" && !selected {
		// The journal belongs to an already enabled bridge. A restart is not
		// a fresh opt-in to replace the user's newly selected profile.
		return nil
	}
	profile, err := readDesktopObject(target.Profile)
	if err != nil {
		return err
	}
	nextProfile := copyObject(profile)
	if state["phase"] == "active" && a.claudeDesktopRedirected(profile) {
		// Changing the selected profile's destination is also a manual switch.
		// Never write Copilot rows over the new gateway's model list.
		return nil
	}
	if state["phase"] != "active" || profile == nil {
		key, e := a.claudeGatewayKey()
		if e != nil {
			return e
		}
		nextProfile["inferenceProvider"] = "gateway"
		nextProfile["inferenceGatewayAuthScheme"] = "bearer"
		nextProfile["inferenceGatewayBaseUrl"] = fmt.Sprintf("http://127.0.0.1:%d/claude-desktop", a.options.Ports.Claude)
		nextProfile["inferenceGatewayApiKey"] = key
		nextProfile["modelDiscoveryEnabled"] = true
	} else if !refresh {
		// A live local key makes manual edits to the selected profile
		// distinguishable from a missing server key after disk recovery.
		_, e := readLocalGatewayKey(a.path("claude-gateway-key"), false)
		if errors.Is(e, os.ErrNotExist) {
			key, keyErr := a.claudeGatewayKey()
			if keyErr != nil {
				return keyErr
			}
			nextProfile["inferenceGatewayApiKey"] = key
		} else if e != nil {
			return e
		}
	}
	// Keep only the last picker projection (never credentials or routing
	// records) for an offline restart. A successful empty catalog supersedes
	// it. A cached row can render a picker but cannot authorize inference.
	var snapshot, cached object
	account := a.snapshot().Token
	cacheFile := a.path(claudeModelCache)
	if account != "" {
		cached, _ = readDesktopObject(cacheFile)
	}
	if routes != nil {
		list := claudeDesktopModels(routes)
		if len(list) > 0 {
			nextProfile["inferenceModels"] = list
		} else {
			delete(nextProfile, "inferenceModels")
		}
		if account != "" {
			snapshot = object{"account": digest(account), "models": list}
		}
	} else if account != "" && cached["account"] == digest(account) {
		delete(nextProfile, "inferenceModels")
		// Copy only Kobashi's stable presentation fields while offline.
		// The live gateway still resolves all inference against its raw catalog.
		var rows []any
		for _, item := range arr(cached["models"]) {
			row := obj(item)
			if !claudeRoleID.MatchString(str(row["name"])) {
				continue
			}
			rows = append(rows, picked(row, []string{"name", "labelOverride", "supports1m", "prefer1m", "behavesAs", "maxEffort"}))
			if len(rows) == 200 {
				break
			}
		}
		if len(rows) > 0 {
			nextProfile["inferenceModels"] = rows
		}
	} else {
		delete(nextProfile, "inferenceModels")
	}
	if snapshot != nil {
		if e := writeDesktopChange(cacheFile, cached, snapshot, false); e != nil {
			log.Printf("Claude Desktop picker cache unavailable: %v", e)
		}
	}
	if refresh {
		return writeDesktopChange(target.Profile, profile, nextProfile, false)
	}
	entries := arr(meta["entries"])
	updated := []any{}
	var own object
	registered := false
	for _, v := range entries {
		entry := obj(v)
		if entry["id"] != nil && entry["id"] == meta["appliedId"] {
			registered = true
		}
		if entry["id"] == claudeProfileID {
			own = entry
			entry = copyObject(entry)
			entry["name"] = "Kobashi"
		}
		updated = append(updated, entry)
	}
	if own == nil {
		updated = append(updated, object{"id": claudeProfileID, "name": "Kobashi"})
	}
	if state == nil {
		savedConfigs := []any{}
		for _, config := range configs {
			savedConfigs = append(savedConfigs, object{"existed": config != nil, "fields": picked(config, []string{"deploymentMode"})})
		}
		var savedEntry any
		if own != nil {
			savedEntry = picked(own, []string{"name"})
		}
		state = object{"phase": "applying", "dirs": dirs, "configs": savedConfigs, "profile": object{"existed": profile != nil, "fields": picked(profile, claudeProfileKeys)}, "meta": object{"existed": meta != nil, "hadEntries": entries != nil, "fields": picked(meta, []string{"appliedId"}), "priorIdRegistered": registered, "entry": savedEntry}}
		if err = writeDesktopObject(journal, state); err != nil {
			return err
		}
	}
	apply := func() error {
		if e := writeDesktopChange(target.Profile, profile, nextProfile, false); e != nil {
			return e
		}
		nextMeta := copyObject(meta)
		nextMeta["entries"] = updated
		nextMeta["appliedId"] = claudeProfileID
		if e := writeDesktopChange(target.Meta, meta, nextMeta, false); e != nil {
			return e
		}
		for _, i := range []int{1, 0} {
			next := copyObject(configs[i])
			next["deploymentMode"] = "3p"
			if e := writeDesktopChange(target.Configs[i], configs[i], next, false); e != nil {
				return e
			}
		}
		if state["phase"] != "active" {
			state["phase"] = "active"
			return writeDesktopObject(journal, state)
		}
		return nil
	}
	if err = apply(); err != nil {
		if state["phase"] == "applying" {
			_ = a.restoreClaudeDesktopLocked()
		}
		return err
	}
	return nil
}
