package bridge

// The additive models.json ownership algorithm is adapted from CC Switch's
// MIT-licensed workbuddy_config.rs (see THIRD_PARTY_NOTICES.md). Current
// WorkBuddy AI and domestic WorkBuddy releases use independent product
// directories but accept the same array/object model shapes and hot-reload
// their respective files.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type workbuddyDocument struct {
	array  bool
	root   object
	models []any
}

const (
	workbuddyInternational = "international"
	workbuddyDomestic      = "domestic"
	workbuddyCustom        = "custom"
)

type workbuddyConfigTarget struct {
	Name string
	Path string
}

type workbuddyTargetJournal struct {
	Path    string            `json:"path"`
	KeyHash string            `json:"keyHash,omitempty"`
	Entries map[string]string `json:"entries"`
	// An updater can temporarily remove an edition's activation record.
	// Keep its previous ownership proof, never its launch authorization.
	Deferred bool `json:"deferred,omitempty"`
}

type workbuddyConfigJournal struct {
	Version int                               `json:"version"`
	Path    string                            `json:"path,omitempty"`
	Gateway string                            `json:"gateway"`
	KeyHash string                            `json:"keyHash,omitempty"`
	Entries map[string]string                 `json:"entries,omitempty"`
	Routes  map[string]string                 `json:"routes,omitempty"`
	Targets map[string]workbuddyTargetJournal `json:"targets,omitempty"`
}

type workbuddyRegistryInstall struct {
	Name, Location string
}

func (a *App) explicitWorkBuddyDataDir() string {
	if a.options.WorkBuddyHome != "" {
		return a.options.WorkBuddyHome
	}
	for _, name := range []string{"WORKBUDDY_CONFIG_DIR", "CODEBUDDY_CONFIG_DIR"} {
		if configured := strings.TrimSpace(os.Getenv(name)); configured != "" {
			return configured
		}
	}
	return ""
}

func workbuddyTargetName(path string) string {
	switch strings.ToLower(filepath.Base(filepath.Dir(path))) {
	case ".workbuddy-ai":
		return workbuddyInternational
	case ".workbuddy":
		return workbuddyDomestic
	default:
		return workbuddyCustom
	}
}

func workbuddyPathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func workbuddyPathKey(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func workbuddySamePath(left, right string) bool {
	return workbuddyPathKey(left) == workbuddyPathKey(right)
}

func workbuddyPlainInstallPath(path string, directory bool) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || info.IsDir() != directory || (!directory && !info.Mode().IsRegular()) {
		return false
	}
	if runtime.GOOS == "windows" {
		// Match the launcher even for reparse points without the symlink bit.
		// Comparing path text would also reject ordinary Windows 8.3 names.
		return workbuddyPlainWindowsItem(info)
	}
	resolvedParent, parentErr := filepath.EvalSymlinks(filepath.Dir(path))
	resolved, resolveErr := filepath.EvalSymlinks(path)
	expected := filepath.Join(resolvedParent, filepath.Base(path))
	return parentErr == nil && resolveErr == nil && workbuddySamePath(resolved, expected)
}

func workbuddyRegistryRoots(installs []workbuddyRegistryInstall) map[string][]string {
	roots := map[string][]string{}
	seen := map[string]bool{}
	for _, install := range installs {
		name := strings.ToLower(strings.TrimSpace(install.Name))
		variant := ""
		switch name {
		case "workbuddy ai", "workbuddyai":
			variant = workbuddyInternational
		case "workbuddy":
			variant = workbuddyDomestic
		}
		location := strings.TrimSpace(install.Location)
		if variant == "" || location == "" || strings.ContainsAny(location, "\x00\r\n") {
			continue
		}
		location = filepath.Clean(location)
		if !filepath.IsAbs(location) {
			continue
		}
		if runtime.GOOS == "windows" {
			volume := filepath.VolumeName(location)
			if len(volume) != 2 || volume[1] != ':' || strings.HasPrefix(location, `\\`) {
				continue
			}
		}
		key := variant + "\x00" + strings.ToLower(location)
		if seen[key] {
			continue
		}
		seen[key] = true
		roots[variant] = append(roots[variant], location)
	}
	for variant := range roots {
		sort.Slice(roots[variant], func(i, j int) bool {
			return strings.ToLower(roots[variant][i]) < strings.ToLower(roots[variant][j])
		})
	}
	return roots
}

func (a *App) discoveredWorkBuddyTargets(installs []workbuddyInstall) []workbuddyConfigTarget {
	if configured := a.explicitWorkBuddyDataDir(); configured != "" {
		path := filepath.Join(configured, "models.json")
		name := workbuddyTargetName(path)
		for _, item := range installs {
			if item.Edition == name && item.Reason == "custom_models_unavailable" {
				return nil
			}
		}
		return []workbuddyConfigTarget{{Name: name, Path: path}}
	}
	installed := map[string]bool{}
	for _, item := range installs {
		if item.CanConfigure {
			installed[item.Edition] = true
		}
	}
	realHome, homeErr := os.UserHomeDir()
	isolated := a.workbuddyDiscovery == nil && homeErr == nil && !workbuddySamePath(realHome, a.options.Home)
	candidates := []workbuddyConfigTarget{
		{Name: workbuddyInternational, Path: filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")},
		{Name: workbuddyDomestic, Path: filepath.Join(a.options.Home, ".workbuddy", "models.json")},
	}
	targets := []workbuddyConfigTarget{}
	for _, target := range candidates {
		if installed[target.Name] || (isolated && workbuddyPathExists(filepath.Dir(target.Path))) {
			targets = append(targets, target)
		}
	}
	if len(targets) == 0 && isolated {
		// Isolated homes have no host installation to inspect. Preserve the
		// established single-target default for synthetic tests and development.
		targets = append(targets, candidates[0])
	}
	return targets
}

func appendWorkBuddyJournalTargets(targets []workbuddyConfigTarget, journal *workbuddyConfigJournal) []workbuddyConfigTarget {
	seen := map[string]bool{}
	for _, target := range targets {
		seen[workbuddyPathKey(target.Path)] = true
	}
	if journal != nil {
		if journal.Version < 3 {
			path := filepath.Clean(journal.Path)
			key := workbuddyPathKey(path)
			if path != "." && !seen[key] {
				targets = append(targets, workbuddyConfigTarget{Name: workbuddyTargetName(path), Path: path})
				seen[key] = true
			}
		} else {
			for name, state := range journal.Targets {
				path := filepath.Clean(state.Path)
				key := workbuddyPathKey(path)
				if path != "." && !seen[key] {
					targets = append(targets, workbuddyConfigTarget{Name: name, Path: path})
					seen[key] = true
				}
			}
		}
	}
	return targets
}

func (a *App) validateWorkBuddyJournalTargets(journal *workbuddyConfigJournal) error {
	if journal == nil {
		return nil
	}
	allowed := map[string]string{}
	if configured := a.explicitWorkBuddyDataDir(); configured != "" {
		path := filepath.Join(configured, "models.json")
		allowed[workbuddyPathKey(path)] = workbuddyTargetName(path)
	} else {
		allowed[workbuddyPathKey(filepath.Join(a.options.Home, ".workbuddy-ai", "models.json"))] = workbuddyInternational
		allowed[workbuddyPathKey(filepath.Join(a.options.Home, ".workbuddy", "models.json"))] = workbuddyDomestic
	}
	if journal.Version < 3 {
		if allowed[workbuddyPathKey(journal.Path)] == "" {
			return errors.New("WorkBuddy ownership journal does not match the active configuration")
		}
		return nil
	}
	for name, target := range journal.Targets {
		if expected := allowed[workbuddyPathKey(target.Path)]; expected == "" || expected != name {
			return errors.New("WorkBuddy multi-profile ownership journal does not match the active configuration")
		}
	}
	return nil
}

func (a *App) workbuddyDataDir() string {
	installs := workbuddyProfileCapabilities(a.discoverWorkBuddyInstalls(a.ctx), nil, a.options.Home, a.explicitWorkBuddyDataDir())
	if targets := a.discoveredWorkBuddyTargets(installs); len(targets) > 0 {
		return filepath.Dir(targets[0].Path)
	}
	return filepath.Join(a.options.Home, ".workbuddy-ai")
}

func validateWorkBuddyTargetPath(path string) error {
	parent := filepath.Dir(path)
	if info, err := os.Lstat(parent); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("WorkBuddy profile directory is redirected")
		}
		// macOS exposes trusted temporary/home ancestors through aliases such as
		// /var -> /private/var. Resolve the ancestor first, then require only the
		// profile directory's final component to remain in place. This still
		// rejects a .workbuddy symlink or Windows junction without rejecting the
		// platform's canonical ancestor aliases.
		resolvedAncestor, ancestorErr := filepath.EvalSymlinks(filepath.Dir(parent))
		resolved, resolveErr := filepath.EvalSymlinks(parent)
		expected := filepath.Join(resolvedAncestor, filepath.Base(parent))
		if ancestorErr != nil || resolveErr != nil || !workbuddySamePath(resolved, expected) {
			return errors.New("WorkBuddy profile directory is redirected")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("WorkBuddy models.json is redirected")
		}
		resolvedParent, parentErr := filepath.EvalSymlinks(parent)
		resolved, resolveErr := filepath.EvalSymlinks(path)
		expected := filepath.Join(resolvedParent, filepath.Base(path))
		if parentErr != nil || resolveErr != nil || !workbuddySamePath(resolved, expected) {
			return errors.New("WorkBuddy models.json is redirected")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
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
	// Validate one complete JSON value, including the standard nesting bound,
	// before walking tokens. Invalid UTF-8 must not be rewritten as U+FFFD.
	if !utf8.Valid(trimmed) || !json.Valid(trimmed) {
		return workbuddyDocument{}, errWorkBuddySchema
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	value, err := workbuddyJSONValue(decoder)
	if err != nil {
		return workbuddyDocument{}, err
	}
	var doc workbuddyDocument
	switch value := value.(type) {
	case []any:
		doc = workbuddyDocument{array: true, models: value}
	case object:
		// An empty object or an allow-list alone can precede the first
		// custom model. Do not add a legacy key to an unknown container.
		raw, hasModels := value["models"]
		if _, hasList := value["availableModels"]; !hasModels && !hasList && len(value) != 0 {
			return workbuddyDocument{}, errWorkBuddySchema
		}
		doc = workbuddyDocument{root: value, models: []any{}}
		if raw != nil {
			var ok bool
			doc.models, ok = raw.([]any)
			if !ok {
				return workbuddyDocument{}, errWorkBuddySchema
			}
		}
	default:
		return workbuddyDocument{}, errWorkBuddySchema
	}
	if err := validateWorkBuddyDocument(doc); err != nil {
		return workbuddyDocument{}, err
	}
	return doc, nil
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
	if journal.Gateway == "" {
		return nil, errors.New("invalid WorkBuddy ownership journal")
	}
	switch journal.Version {
	case 1, 2:
		if journal.Path == "" || journal.Entries == nil {
			return nil, errors.New("invalid WorkBuddy ownership journal")
		}
	case 3:
		if len(journal.Targets) == 0 || journal.Routes == nil {
			return nil, errors.New("invalid WorkBuddy multi-profile ownership journal")
		}
		paths := map[string]bool{}
		for name, target := range journal.Targets {
			clean := filepath.Clean(target.Path)
			key := workbuddyPathKey(clean)
			if strings.TrimSpace(name) == "" || clean == "." || !strings.EqualFold(filepath.Base(clean), "models.json") || target.Entries == nil || paths[key] {
				return nil, errors.New("invalid WorkBuddy multi-profile target journal")
			}
			paths[key] = true
			if target.Deferred {
				// Deferred fingerprints can predate the current active catalog.
				// They authorize only validation and surgical restoration.
				for client, hash := range target.Entries {
					if strings.TrimSpace(client) == "" || hash == "" {
						return nil, errors.New("invalid deferred WorkBuddy target journal")
					}
				}
				continue
			}
			if len(target.Entries) != len(journal.Routes) {
				return nil, errors.New("incomplete WorkBuddy multi-profile route journal")
			}
			for client := range target.Entries {
				if strings.TrimSpace(journal.Routes[client]) == "" {
					return nil, errors.New("incomplete WorkBuddy multi-profile route journal")
				}
			}
		}
	default:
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
	if err := a.validateWorkBuddyJournalTargets(journal); err != nil {
		return nil, err
	}
	if journal == nil || journal.Version < 2 {
		return models, nil
	}
	if journal.Gateway != a.workbuddyGatewayURL() {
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

func marshalWorkBuddyJournal(journal *workbuddyConfigJournal) ([]byte, error) {
	if journal == nil {
		return nil, nil
	}
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func publishWorkBuddyTransaction(targets []workbuddyConfigTarget, changed map[string]bool, encoded, before map[string][]byte,
	journalPath string, journalBefore, journalAfter []byte, publish func(string, []byte) error) error {
	written := []string{}
	rollback := func(commitErr error) error {
		errs := []error{commitErr}
		for _, path := range written {
			errs = append(errs, restoreWorkBuddyBytes(path, before[path]))
		}
		errs = append(errs, restoreWorkBuddyBytes(journalPath, journalBefore))
		return errors.Join(errs...)
	}
	for _, target := range targets {
		if !changed[target.Path] {
			continue
		}
		if err := publish(target.Path, encoded[target.Path]); err != nil {
			return rollback(err)
		}
		written = append(written, target.Path)
	}
	if bytes.Equal(journalBefore, journalAfter) {
		return nil
	}
	if journalAfter == nil {
		if err := removeOptional(journalPath); err != nil {
			return rollback(err)
		}
	} else if err := publish(journalPath, journalAfter); err != nil {
		return rollback(err)
	}
	return nil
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
		if info, statErr := os.Lstat(lock); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			// proper-lockfile creates an empty directory. Never recurse or remove
			// a non-directory lookalike.
			if info.IsDir() && os.Remove(lock) == nil {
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

func withWorkBuddyLocks(ctx context.Context, targets []workbuddyConfigTarget, fn func() error) error {
	ordered := make([]workbuddyConfigTarget, 0, len(targets))
	seen := map[string]bool{}
	for _, target := range targets {
		key := workbuddyPathKey(target.Path)
		if !seen[key] {
			ordered = append(ordered, target)
			seen[key] = true
		}
	}
	slices.SortFunc(ordered, func(left, right workbuddyConfigTarget) int {
		return strings.Compare(workbuddyPathKey(left.Path), workbuddyPathKey(right.Path))
	})
	var acquire func(int) error
	acquire = func(index int) error {
		if index == len(ordered) {
			return fn()
		}
		return withWorkBuddyLock(ctx, ordered[index].Path, func() error { return acquire(index + 1) })
	}
	return acquire(0)
}

func workbuddyJournalForTarget(journal *workbuddyConfigJournal, target workbuddyConfigTarget) *workbuddyConfigJournal {
	if journal == nil {
		return nil
	}
	if journal.Version < 3 {
		if !workbuddySamePath(journal.Path, target.Path) {
			return nil
		}
		return journal
	}
	state, ok := journal.Targets[target.Name]
	if !ok || !workbuddySamePath(state.Path, target.Path) {
		ok = false
		for _, candidate := range journal.Targets {
			if workbuddySamePath(candidate.Path, target.Path) {
				state, ok = candidate, true
				break
			}
		}
	}
	if !ok {
		return nil
	}
	return &workbuddyConfigJournal{
		Version: 2,
		Path:    state.Path,
		Gateway: journal.Gateway,
		KeyHash: state.KeyHash,
		Entries: state.Entries,
		Routes:  journal.Routes,
	}
}

func cloneWorkBuddyEntries(entries []object) []object {
	if entries == nil {
		return nil
	}
	cloned := make([]object, len(entries))
	for index, entry := range entries {
		cloned[index] = clone(entry)
	}
	return cloned
}

func stabilizeWorkBuddyEntries(entries []object, documents map[string]workbuddyDocument, persistedRoutes map[string]string) ([]object, error) {
	prepared := cloneWorkBuddyEntries(entries)
	if prepared == nil {
		return nil, nil
	}
	occupied := map[string]bool{}
	for _, document := range documents {
		owned := map[string]bool{}
		for _, value := range document.models {
			id := workbuddyModelID(value)
			if workbuddyOwned(value) {
				owned[id] = true
			} else {
				occupied[id] = true
			}
		}
		// An official model may exist only in this edition's allow-list.
		// Reserve its ID so removing our overlay never removes that grant.
		for _, id := range stringsOf(document.root["availableModels"]) {
			if !owned[id] {
				occupied[id] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, entry := range prepared {
		id := workbuddyModelID(entry)
		upstream := strings.TrimSpace(str(entry[workbuddyUpstreamField]))
		if id == "" || upstream == "" || seen[id] {
			return nil, errors.New("Kobashi generated an invalid WorkBuddy model ID")
		}
		if occupied[id] {
			if persistedRoutes[id] != "" {
				return nil, fmt.Errorf("WorkBuddy model %q is already owned by the user in another edition", id)
			}
			id = workbuddyAliasFallback(id, upstream, occupied)
			entry["id"], entry["name"] = id, id
			entry["relatedModels"] = object{"lite": id, "reasoning": id}
		}
		seen[id], occupied[id] = true, true
	}
	return prepared, nil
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
			if expected := journal.Entries[id]; expected == "" || expected != workbuddyEntryDigest(model) || oldOwned[id] != nil {
				return document, false, fmt.Errorf("WorkBuddy model %q was edited outside Kobashi", id)
			}
			if journal.KeyHash != "" && !workbuddyEncryptedKey(model["apiKey"]) {
				key := str(model["apiKey"])
				// Rotating the local key does not authorize replacing a third
				// value written by the user or a new client-side encoding.
				hash := digest(key)
				if key == "" || (hash != journal.KeyHash && hash != desiredKeyHash) {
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
	// The client can encrypt its keys, reorder rows and compact the JSON.
	// If the effective overlay is unchanged, preserve those bytes verbatim.
	changed := len(removed) != len(entries)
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
		changed = changed || !reflect.DeepEqual(oldOwned[id], entry)
		kept = append(kept, entry)
	}
	// A missing or empty allow-list means "show everything" and must stay that
	// way. If the user already has a non-empty allow-list, keep it in sync only
	// for Kobashi-owned IDs so managed models remain visible without hiding any
	// personal or official model.
	if !document.array && document.root != nil {
		if available, ok := document.root["availableModels"].([]any); ok && len(available) > 0 {
			next := []any{}
			for _, value := range available {
				id, stringID := value.(string)
				if stringID && contains(removed, id) && !occupied[id] {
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
			if !reflect.DeepEqual(available, next) {
				document.root["availableModels"] = next
				changed = true
			}
		}
	}
	if changed {
		document.models = kept
	}
	return document, changed, nil
}

func (a *App) updateWorkBuddyConfig(ctx context.Context, entries []object) error {
	if err := a.recoverWorkBuddyCommit(ctx); err != nil {
		return err
	}
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil {
		return err
	}
	if err := a.validateWorkBuddyJournalTargets(journal); err != nil {
		return err
	}
	if journal != nil && journal.Gateway != a.workbuddyGatewayURL() {
		return errors.New("WorkBuddy ownership journal does not match the active configuration")
	}
	installs := a.discoverWorkBuddyInstalls(ctx)
	status := a.setWorkBuddyCompatibility(installs, journal)
	eligible := a.discoveredWorkBuddyTargets(status)
	targets := appendWorkBuddyJournalTargets(eligible, journal)
	// When the updater swaps files, preserve existing rows and ownership.
	// A changed version alone never retires an edition or deletes its models.
	deferred := map[string]bool{}
	if entries != nil {
		for _, target := range targets[len(eligible):] {
			deferred[target.Name] = true
		}
		if len(eligible) == 0 {
			for _, item := range status {
				if item.Reason == "custom_models_unavailable" {
					return errWorkBuddyCustomModels
				}
			}
			if len(deferred) > 0 || len(installs) > 0 {
				return errWorkBuddyUpdating
			}
			return errWorkBuddyMissing
		}
	}
	if len(targets) == 0 {
		return nil
	}
	targetNames := map[string]string{}
	for _, target := range targets {
		if previous := targetNames[target.Name]; previous != "" && !workbuddySamePath(previous, target.Path) {
			return errors.New("WorkBuddy ownership journal maps one edition to multiple profiles")
		}
		targetNames[target.Name] = target.Path
		if err := validateWorkBuddyTargetPath(target.Path); err != nil {
			return err
		}
	}
	if entries == nil && journal == nil {
		anyConfig := false
		for _, target := range targets {
			anyConfig = anyConfig || workbuddyPathExists(target.Path)
		}
		if !anyConfig {
			return nil
		}
	}
	return withWorkBuddyLocks(ctx, targets, func() error {
		// The active version may have changed while waiting for the client
		// locks. Never promote a stale discovery result to write permission.
		if entries != nil {
			recheck, cancel := context.WithTimeout(ctx, 2*time.Second)
			current := a.discoverWorkBuddyInstalls(recheck)
			err := recheck.Err()
			cancel()
			if err != nil || !slices.Equal(installs, current) {
				a.setWorkBuddyCompatibility(current, journal)
				return errWorkBuddyUpdating
			}
		}
		for _, target := range targets {
			if err := validateWorkBuddyTargetPath(target.Path); err != nil {
				return err
			}
		}
		journalPath := a.workbuddyJournalPath()
		if pending, err := readOptional(a.workbuddyPendingPath()); err != nil || pending != nil {
			return errors.New("WorkBuddy pending transaction appeared during update")
		}
		journalBefore, err := readOptional(journalPath)
		if err != nil {
			return err
		}
		// Re-read after acquiring every target lock so an external journal edit
		// cannot redirect a transaction that was planned from stale ownership.
		lockedJournal, err := readWorkBuddyJournal(journalPath)
		if err != nil {
			return err
		}
		if (journal == nil) != (lockedJournal == nil) || (journal != nil && !bytes.Equal(jsonBytes(journal), jsonBytes(lockedJournal))) {
			return errors.New("WorkBuddy ownership journal changed during update")
		}

		before := map[string][]byte{}
		documents := map[string]workbuddyDocument{}
		for _, target := range targets {
			data, readErr := readOptional(target.Path)
			if readErr != nil {
				return readErr
			}
			document, decodeErr := readWorkBuddyDocument(data)
			if decodeErr != nil {
				return decodeErr
			}
			before[target.Path], documents[target.Path] = data, document
		}

		var persistedRoutes map[string]string
		if journal != nil && journal.Version >= 2 {
			persistedRoutes = journal.Routes
		}
		activeDocuments := map[string]workbuddyDocument{}
		for _, target := range eligible {
			activeDocuments[target.Path] = documents[target.Path]
		}
		prepared, err := stabilizeWorkBuddyEntries(entries, activeDocuments, persistedRoutes)
		if err != nil {
			return err
		}
		desiredKeyHash := ""
		if len(prepared) > 0 {
			if key := str(prepared[0]["apiKey"]); key != "" {
				desiredKeyHash = digest(key)
			}
		}
		encoded := map[string][]byte{}
		changed := map[string]bool{}
		for _, target := range targets {
			var desired []object
			if slices.Contains(eligible, target) {
				desired = cloneWorkBuddyEntries(prepared)
			}
			document, didChange, updateErr := updateWorkBuddyDocument(
				documents[target.Path], desired, a.workbuddyGatewayURL(), workbuddyJournalForTarget(journal, target))
			if updateErr != nil {
				return updateErr
			}
			if deferred[target.Name] {
				// Validate prior ownership before including it in crash recovery,
				// but do not publish changes to a temporarily unavailable client.
				continue
			}
			documents[target.Path] = document
			changed[target.Path] = didChange
			if didChange {
				encoded[target.Path], err = marshalWorkBuddyDocument(document)
				changed[target.Path] = !bytes.Equal(before[target.Path], encoded[target.Path])
				if err != nil {
					return err
				}
			}
		}

		var nextJournal *workbuddyConfigJournal
		if prepared != nil {
			nextJournal = &workbuddyConfigJournal{
				Version: 3,
				Gateway: a.workbuddyGatewayURL(),
				Routes:  map[string]string{},
				Targets: map[string]workbuddyTargetJournal{},
			}
			for _, entry := range prepared {
				client := workbuddyModelID(entry)
				upstream := strings.TrimSpace(str(entry[workbuddyUpstreamField]))
				if client == "" || upstream == "" {
					return errors.New("Kobashi generated an incomplete WorkBuddy model route")
				}
				nextJournal.Routes[client] = upstream
			}
			for _, target := range targets[len(eligible):] {
				if deferred[target.Name] {
					previous := workbuddyJournalForTarget(journal, target)
					nextJournal.Targets[target.Name] = workbuddyTargetJournal{
						Path: target.Path, KeyHash: previous.KeyHash, Entries: previous.Entries, Deferred: true,
					}
				}
			}
			for _, target := range eligible {
				targetState := workbuddyTargetJournal{Path: target.Path, KeyHash: desiredKeyHash, Entries: map[string]string{}}
				if targetState.KeyHash == "" {
					if previous := workbuddyJournalForTarget(journal, target); previous != nil {
						targetState.KeyHash = previous.KeyHash
					}
				}
				for _, value := range documents[target.Path].models {
					if !workbuddyOwned(value) {
						continue
					}
					model := obj(value)
					client := workbuddyModelID(model)
					if nextJournal.Routes[client] == "" {
						return fmt.Errorf("WorkBuddy target %q contains an unexpected managed model %q", target.Name, client)
					}
					targetState.Entries[client] = workbuddyEntryDigest(model)
				}
				if len(targetState.Entries) != len(nextJournal.Routes) {
					return fmt.Errorf("WorkBuddy target %q has an incomplete managed model set", target.Name)
				}
				nextJournal.Targets[target.Name] = targetState
			}
		}

		journalAfter, err := marshalWorkBuddyJournal(nextJournal)
		if err != nil {
			return err
		}
		if err = a.commitWorkBuddy(targets, changed, encoded, before, journalBefore, journalAfter); err != nil {
			return err
		}
		a.setWorkBuddyCompatibility(installs, nextJournal)
		return nil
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
	return a.applyWorkBuddyCatalog(ctx, raw)
}
func (a *App) applyWorkBuddyCatalog(ctx context.Context, raw []object) error {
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
