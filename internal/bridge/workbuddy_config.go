package bridge

// The additive models.json ownership algorithm is adapted from CC Switch's
// MIT-licensed workbuddy_config.rs (see THIRD_PARTY_NOTICES.md). WorkBuddy AI
// uses a different product directory, but accepts the same array/object model
// shapes and hot-reloads the file.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type workbuddyDocument struct {
	array  bool
	root   object
	models []any
}

type workbuddyConfigJournal struct {
	Version int               `json:"version"`
	Path    string            `json:"path"`
	Gateway string            `json:"gateway"`
	KeyHash string            `json:"keyHash,omitempty"`
	Entries map[string]string `json:"entries"`
	Routes  map[string]string `json:"routes,omitempty"`
}

func (a *App) workbuddyDataDir() string {
	if a.options.WorkBuddyHome != "" {
		return a.options.WorkBuddyHome
	}
	for _, name := range []string{"WORKBUDDY_CONFIG_DIR", "CODEBUDDY_CONFIG_DIR"} {
		if configured := strings.TrimSpace(os.Getenv(name)); configured != "" {
			return configured
		}
	}
	// WorkBuddy AI is the verified Responses client on both supported OSes.
	// The older Tencent WorkBuddy product uses a different directory and a
	// Chat-only custom-model contract; do not silently target it.
	return filepath.Join(a.options.Home, ".workbuddy-ai")
}

func (a *App) workbuddyConfigPath() string {
	return filepath.Join(a.workbuddyDataDir(), "models.json")
}

func (a *App) workbuddyJournalPath() string { return a.path("workbuddy-config-state.json") }

func (a *App) workbuddyGatewayURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/v1", a.options.Ports.WorkBuddy)
}

func readWorkBuddyDocument(data []byte) (workbuddyDocument, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return workbuddyDocument{array: true, models: []any{}}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return workbuddyDocument{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return workbuddyDocument{}, errors.New("unexpected data after WorkBuddy models.json")
	}
	switch value := value.(type) {
	case []any:
		return workbuddyDocument{array: true, models: value}, nil
	case object:
		models := []any{}
		if raw, exists := value["models"]; exists && raw != nil {
			var ok bool
			models, ok = raw.([]any)
			if !ok {
				return workbuddyDocument{}, errors.New("WorkBuddy models.json models must be an array")
			}
		}
		return workbuddyDocument{root: value, models: models}, nil
	default:
		return workbuddyDocument{}, errors.New("WorkBuddy models.json must be an array or object")
	}
}

func workbuddyModelID(value any) string { return strings.TrimSpace(str(obj(value)["id"])) }
func workbuddyOwned(value any) bool {
	return str(obj(value)[workbuddyOwnerField]) == workbuddyOwnerValue
}

func workbuddyEncryptedKey(value any) bool {
	v := obj(value)
	return number(v["$wbEncrypted"]) == 1 && str(v["envelope"]) != ""
}

func workbuddyEntryDigest(value object) string {
	copy := clone(value)
	// WorkBuddy may replace the local plaintext key with a private encrypted
	// envelope. That is an expected at-rest transformation, not an external edit.
	delete(copy, "apiKey")
	return digest(copy)
}

func readWorkBuddyJournal(path string) (*workbuddyConfigJournal, error) {
	data, err := readOptional(path)
	if err != nil || data == nil {
		return nil, err
	}
	var journal workbuddyConfigJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return nil, err
	}
	if (journal.Version != 1 && journal.Version != 2) || journal.Path == "" || journal.Gateway == "" || journal.Entries == nil {
		return nil, errors.New("invalid WorkBuddy ownership journal")
	}
	if journal.Version == 2 {
		if journal.Routes == nil || len(journal.Routes) != len(journal.Entries) {
			return nil, errors.New("invalid WorkBuddy model route journal")
		}
		for client := range journal.Entries {
			if strings.TrimSpace(journal.Routes[client]) == "" {
				return nil, errors.New("incomplete WorkBuddy model route journal")
			}
		}
	}
	return &journal, nil
}

func (a *App) workbuddyCatalog(raw []object) ([]workbuddyModel, error) {
	models := workbuddyModels(raw)
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil {
		return nil, err
	}
	if journal == nil || journal.Version < 2 {
		return models, nil
	}
	if journal.Path != a.workbuddyConfigPath() || journal.Gateway != a.workbuddyGatewayURL() {
		return nil, errors.New("WorkBuddy ownership journal does not match the active configuration")
	}
	return assignWorkBuddyClientIDs(models, journal.Routes)
}

func restoreWorkBuddyBytes(path string, data []byte) error {
	if data == nil {
		return removeOptional(path)
	}
	return writeAtomic(path, data)
}

func workbuddyLockPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".workbuddy.lock")
}

// Match WorkBuddy's proper-lockfile-compatible sidecar directory: stale after
// ten seconds, retry every 50 ms for at most two seconds. Our update is short,
// so it does not need the client's five-second refresh timer.
func withWorkBuddyLock(ctx context.Context, path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock := workbuddyLockPath(path)
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := os.Mkdir(lock, 0700)
		if err == nil {
			defer os.Remove(lock)
			return fn()
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			// proper-lockfile creates an empty directory. Never recurse or remove
			// a non-directory lookalike.
			if info.IsDir() {
				_ = os.Remove(lock)
				continue
			}
		}
		if time.Now().After(deadline) {
			return errors.New("WorkBuddy is updating models.json; try again")
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func marshalWorkBuddyDocument(document workbuddyDocument) ([]byte, error) {
	var value any
	if document.array {
		value = document.models
	} else {
		if document.root == nil {
			document.root = object{}
		}
		document.root["models"] = document.models
		value = document.root
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func updateWorkBuddyDocument(document workbuddyDocument, entries []object, gateway string, journal *workbuddyConfigJournal) (workbuddyDocument, bool, error) {
	removed := []string{}
	kept := make([]any, 0, len(document.models)+len(entries))
	oldOwned := map[string]object{}
	var encryptedKey any
	desiredKeyHash := ""
	if len(entries) > 0 {
		if key := str(entries[0]["apiKey"]); key != "" {
			desiredKeyHash = digest(key)
		}
	}
	keyRotated := journal != nil && journal.KeyHash != "" && desiredKeyHash != "" && desiredKeyHash != journal.KeyHash
	for _, value := range document.models {
		model := obj(value)
		if !workbuddyOwned(model) {
			kept = append(kept, value)
			continue
		}
		id := workbuddyModelID(model)
		if str(model["url"]) != gateway {
			return document, false, fmt.Errorf("WorkBuddy model %q was edited outside Kobashi", id)
		}
		if journal != nil {
			if expected := journal.Entries[id]; expected != "" && expected != workbuddyEntryDigest(model) {
				return document, false, fmt.Errorf("WorkBuddy model %q was edited outside Kobashi", id)
			}
			if journal.KeyHash != "" && !workbuddyEncryptedKey(model["apiKey"]) {
				key := str(model["apiKey"])
				if (key == "" || digest(key) != journal.KeyHash) && !keyRotated {
					return document, false, fmt.Errorf("WorkBuddy model %q local key was edited outside Kobashi", id)
				}
			}
		}
		removed = append(removed, id)
		oldOwned[id] = model
		if encryptedKey == nil && workbuddyEncryptedKey(model["apiKey"]) {
			encryptedKey = model["apiKey"]
		}
	}
	if journal != nil {
		for id := range journal.Entries {
			if oldOwned[id] == nil {
				return document, false, fmt.Errorf("WorkBuddy model %q was removed outside Kobashi", id)
			}
		}
	}
	if entries == nil && len(removed) == 0 {
		return document, false, nil
	}
	ids := map[string]bool{}
	occupied := map[string]bool{}
	for _, value := range kept {
		if id := workbuddyModelID(value); id != "" {
			occupied[id] = true
		}
	}
	for _, entry := range entries {
		id := workbuddyModelID(entry)
		if id == "" || ids[id] {
			return document, false, errors.New("Kobashi generated an invalid WorkBuddy model ID")
		}
		if occupied[id] {
			if journal != nil && journal.Routes[id] != "" {
				return document, false, fmt.Errorf("WorkBuddy model %q is already owned by the user", id)
			}
			upstream := str(entry[workbuddyUpstreamField])
			if upstream == "" {
				return document, false, errors.New("Kobashi generated a WorkBuddy model without an upstream ID")
			}
			id = workbuddyAliasFallback(id, upstream, occupied)
			entry["id"], entry["name"] = id, id
			entry["relatedModels"] = object{"lite": id, "reasoning": id}
		}
		ids[id], occupied[id] = true, true
		if !keyRotated {
			if previous := oldOwned[id]; previous != nil && workbuddyEncryptedKey(previous["apiKey"]) {
				entry["apiKey"] = previous["apiKey"]
			} else if encryptedKey != nil {
				entry["apiKey"] = encryptedKey
			}
		}
		kept = append(kept, entry)
	}
	document.models = kept
	// A missing or empty allow-list means "show everything" and must stay that
	// way. If the user already has a non-empty allow-list, keep it in sync only
	// for Kobashi-owned IDs so managed models remain visible without hiding any
	// personal or official model.
	if !document.array && document.root != nil {
		if available, ok := document.root["availableModels"].([]any); ok && len(available) > 0 {
			next := []any{}
			for _, value := range available {
				id, stringID := value.(string)
				if stringID && contains(removed, id) && !ids[id] {
					continue
				}
				next = append(next, value)
			}
			for _, entry := range entries {
				id := workbuddyModelID(entry)
				present := false
				for _, value := range next {
					present = present || str(value) == id
				}
				if !present {
					next = append(next, id)
				}
			}
			document.root["availableModels"] = next
		}
	}
	return document, true, nil
}

func (a *App) updateWorkBuddyConfig(ctx context.Context, entries []object) error {
	path := a.workbuddyConfigPath()
	if entries == nil {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return removeOptional(a.workbuddyJournalPath())
		}
	}
	return withWorkBuddyLock(ctx, path, func() error {
		data, err := readOptional(path)
		if err != nil {
			return err
		}
		journalBefore, err := readOptional(a.workbuddyJournalPath())
		if err != nil {
			return err
		}
		document, err := readWorkBuddyDocument(data)
		if err != nil {
			return err
		}
		journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
		if err != nil {
			return err
		}
		if journal != nil && (journal.Path != path || journal.Gateway != a.workbuddyGatewayURL()) {
			return errors.New("WorkBuddy ownership journal does not match the active configuration")
		}
		desiredKeyHash := ""
		if len(entries) > 0 {
			if key := str(entries[0]["apiKey"]); key != "" {
				desiredKeyHash = digest(key)
			}
		}
		document, changed, err := updateWorkBuddyDocument(document, entries, a.workbuddyGatewayURL(), journal)
		if err != nil || !changed {
			if err == nil && entries == nil {
				return removeOptional(a.workbuddyJournalPath())
			}
			return err
		}
		encoded, err := marshalWorkBuddyDocument(document)
		if err != nil {
			return err
		}
		if err = writeAtomic(path, encoded); err != nil {
			return err
		}
		var commitErr error
		if entries == nil {
			commitErr = removeOptional(a.workbuddyJournalPath())
		} else {
			state := workbuddyConfigJournal{Version: 2, Path: path, Gateway: a.workbuddyGatewayURL(), Entries: map[string]string{}, Routes: map[string]string{}}
			state.KeyHash = desiredKeyHash
			if state.KeyHash == "" && journal != nil {
				state.KeyHash = journal.KeyHash
			}
			for _, entry := range entries {
				client := workbuddyModelID(entry)
				upstream := strings.TrimSpace(str(entry[workbuddyUpstreamField]))
				if client == "" || upstream == "" {
					commitErr = errors.New("Kobashi generated an incomplete WorkBuddy model route")
					break
				}
				state.Entries[client] = workbuddyEntryDigest(entry)
				state.Routes[client] = upstream
			}
			if commitErr == nil {
				commitErr = writeJSON(a.workbuddyJournalPath(), state)
			}
		}
		if commitErr == nil {
			return nil
		}
		// models.json and its ownership journal form one logical commit. If the
		// second publication fails, put both exact sources back while still
		// holding WorkBuddy's compatible sidecar lock.
		return errors.Join(commitErr,
			restoreWorkBuddyBytes(path, data),
			restoreWorkBuddyBytes(a.workbuddyJournalPath(), journalBefore))
	})
}

func (a *App) WorkBuddyGatewayKey() (string, error) {
	return a.localGatewayKey("workbuddy-gateway.key", true)
}

func (a *App) injectWorkBuddy(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	raw, err := a.discoverStrict(ctx, false)
	if err != nil {
		return err
	}
	key, err := a.WorkBuddyGatewayKey()
	if err != nil {
		return err
	}
	models, err := a.workbuddyCatalog(raw)
	if err != nil {
		return err
	}
	entries, err := workbuddyConfigEntries(models, a.workbuddyGatewayURL(), key)
	if err != nil {
		return err
	}
	return a.updateWorkBuddyConfig(ctx, entries)
}

func (a *App) restoreWorkBuddy() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return a.updateWorkBuddyConfig(ctx, nil)
}

func workbuddyDesktopSupported() bool { return runtime.GOOS == "darwin" || runtime.GOOS == "windows" }
