package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

func managedAuth(source []byte) bool {
	var v object
	return json.Unmarshal(source, &v) == nil && len(v) == 1 && v["OPENAI_API_KEY"] == "PROXY_MANAGED"
}
func (a *App) migrateCodexAuth() error {
	path := filepath.Join(a.options.CodexHome, "auth.json")
	live, err := readOptional(path)
	if err != nil || !managedAuth(live) {
		return err
	}
	backup, err := readOptional(path + ".bak")
	if err != nil {
		return err
	}
	// A concurrent native login/logout wins over a legacy migration. Recovery
	// backups survive both paths, matching the current Node implementation.
	current, err := readOptional(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, live) {
		return nil
	}
	if nativeAccountAuth(backup) {
		return writeAtomic(path, backup)
	}
	if err = removeOptional(path); err != nil {
		return err
	}
	a.report(errors.New("Codex ChatGPT login could not be recovered; sign in to Codex again to use the plugin store"))
	return nil
}

func nativeAccountAuth(data []byte) bool {
	var v object
	if json.Unmarshal(data, &v) != nil || v == nil {
		return false
	}
	if mode, ok := v["auth_mode"]; ok && mode != "chatgpt" {
		return false
	}
	if key, ok := v["OPENAI_API_KEY"]; ok && key != nil && key != "" {
		return false
	}
	for _, key := range []string{"access_token", "id_token", "refresh_token"} {
		if strings.TrimSpace(str(nested(v, "tokens", key))) == "" {
			return false
		}
	}
	return true
}

func (a *App) nativeAuthPreference() (bool, error) {
	b, err := readOptional(a.path("codex-native-auth.json"))
	if err != nil {
		return false, err
	}
	if b == nil {
		return true, nil
	}
	var v object
	if json.Unmarshal(b, &v) != nil {
		return false, errors.New("codex-native-auth.json must contain a boolean enabled field")
	}
	enabled, ok := v["enabled"].(bool)
	if !ok {
		return false, errors.New("codex-native-auth.json must contain a boolean enabled field")
	}
	return enabled, nil
}

func (a *App) injectLegacyAuth() error {
	path := filepath.Join(a.options.CodexHome, "auth.json")
	live, err := readOptional(path)
	if err != nil {
		return err
	}
	if live != nil && !managedAuth(live) {
		if err = writeAtomic(path+".bak", live); err != nil {
			return err
		}
	}
	return writeJSON(path, object{"OPENAI_API_KEY": "PROXY_MANAGED"})
}
func (a *App) restoreLegacyAuth() error {
	path := filepath.Join(a.options.CodexHome, "auth.json")
	live, err := readOptional(path)
	if err != nil {
		return err
	}
	saved, err := readOptional(path + ".bak")
	if err != nil {
		return err
	}
	if saved != nil && !managedAuth(saved) && (live == nil || managedAuth(live)) {
		err = writeAtomic(path, saved)
	} else if managedAuth(live) {
		err = removeOptional(path)
	}
	if err != nil {
		return err
	}
	return removeOptional(path + ".bak")
}
func (a *App) migrateCodexEnvironment() error {
	records, err := a.environment()
	if err != nil {
		return err
	}
	_, recordedBase := records["OPENAI_BASE_URL"]
	legacyKey, err := a.readEnvironment("OPENAI_API_KEY")
	if err != nil {
		return err
	}
	if err = a.restoreEnvironment([]string{"OPENAI_API_KEY", "OPENAI_BASE_URL"}); err != nil {
		return err
	}
	live, err := a.readEnvironment("OPENAI_API_KEY")
	if err != nil {
		return err
	}
	if live != nil && *live == "PROXY_MANAGED" {
		if err = a.writeEnvironment("OPENAI_API_KEY", nil); err != nil {
			return err
		}
	}
	if !recordedBase && legacyKey != nil && *legacyKey == "PROXY_MANAGED" {
		base, err := a.readEnvironment("OPENAI_BASE_URL")
		if err != nil {
			return err
		}
		if base != nil && *base == fmt.Sprintf("http://127.0.0.1:%d/v1", a.options.Ports.Codex) {
			return a.writeEnvironment("OPENAI_BASE_URL", nil)
		}
	}
	return nil
}
func (a *App) injectCodex() error {
	state := a.snapshot()
	if !state.Codex || state.Token == "" {
		return nil
	}
	nativeAuth, err := a.nativeAuthPreference()
	if err != nil {
		return err
	}
	a.models.setAccount(state.Token)
	if len(a.models.visible()) == 0 {
		if err := a.models.ensureSession(a.ctx); err != nil {
			log.Printf("Codex startup discovery unavailable; preparing recovery catalog: %v", err)
		}
		a.models.waitForProbes(a.ctx)
	}
	return a.commitCodex(state, nativeAuth)
}

func (a *App) commitCodex(state session, nativeAuth bool) error {
	var err error
	if a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	if a.snapshot().Token != state.Token || !a.snapshot().Codex {
		return errors.New("account changed during Codex preparation")
	}
	// This deliberately retains the v3.1.3 Codex configuration lifecycle.
	// Later bridges continue to use their newer ownership journals, while Codex
	// keeps the field/table backup and restore behavior proven on user machines.
	if nativeAuth {
		if err = a.migrateCodexAuth(); err != nil {
			return err
		}
		if err = a.migrateCodexEnvironment(); err != nil {
			return err
		}
	} else if err = a.injectLegacyAuth(); err != nil {
		return err
	}
	a.models.mu.Lock()
	a.models.persistLocked()
	a.models.mu.Unlock()
	if err = os.MkdirAll(a.options.CodexHome, 0700); err != nil {
		return err
	}
	configPath := filepath.Join(a.options.CodexHome, "config.toml")
	source, err := readOptional(configPath)
	if err != nil {
		return err
	}
	if source != nil && !managedConfig(string(source)) {
		if err = writeAtomic(configPath+".bak", source); err != nil {
			return err
		}
	} else if source == nil {
		backup, readErr := readOptional(configPath + ".bak")
		if readErr != nil {
			return readErr
		}
		source = backup
		if managedConfig(string(source)) {
			source = []byte(restoreConfig(string(source), "", a.path("codex-model-catalog.json")))
		}
	}
	args := []string{"--image-mcp", "--home", a.options.Home, "--port-offset", fmt.Sprint(a.options.Ports.Codex - 18921), "--bridge-pid", fmt.Sprint(os.Getpid())}
	if err = writeAtomic(configPath, []byte(injectConfigOptions(string(source), a.options.Ports.Codex, a.path("codex-model-catalog.json"), nativeAuth, a.options.Executable, args))); err != nil {
		return err
	}
	env := map[string]string{"NO_PROXY": "127.0.0.1,localhost"}
	if runtime.GOOS == "darwin" {
		env["no_proxy"] = "127.0.0.1,localhost"
	}
	if !nativeAuth {
		env["OPENAI_API_KEY"] = "PROXY_MANAGED"
		env["OPENAI_BASE_URL"] = fmt.Sprintf("http://127.0.0.1:%d/v1", a.options.Ports.Codex)
	}
	if err = a.injectEnvironment(env); err != nil {
		return err
	}
	a.startWatcher()
	return nil
}
func (a *App) restoreCodex() error {
	a.models.pause()
	configPath := filepath.Join(a.options.CodexHome, "config.toml")
	nativeAuth, err := a.nativeAuthPreference()
	if err != nil {
		return err
	}
	if !nativeAuth {
		if err = a.restoreLegacyAuth(); err != nil {
			return err
		}
	}
	live, err := readOptional(configPath)
	if err != nil {
		return err
	}
	backup, err := readOptional(configPath + ".bak")
	if err != nil {
		return err
	}
	if live != nil {
		err = writeAtomic(configPath, []byte(restoreConfig(string(live), string(backup), a.path("codex-model-catalog.json"))))
	} else if backup != nil {
		recovered := string(backup)
		if managedConfig(recovered) {
			recovered = restoreConfig(recovered, "", a.path("codex-model-catalog.json"))
		}
		err = writeAtomic(configPath, []byte(recovered))
	}
	if err != nil {
		return err
	}
	return errors.Join(
		removeOptional(configPath+".bak"),
		removeOptional(a.path("codex-config-state.json")),
		a.restoreEnvironment([]string{"NO_PROXY", "no_proxy", "OPENAI_API_KEY", "OPENAI_BASE_URL"}),
	)
}

var claudeOverrides = []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "ANTHROPIC_API_KEY", "ANTHROPIC_CUSTOM_HEADERS"}
var errInvalidJSONConfiguration = errors.New("invalid JSON configuration")

func readSettingsObject(path string) (object, []byte, error) {
	return readSettingsObjectWithRetry(path, readOptional, time.Sleep)
}

// Claude and other configuration tools can truncate and rewrite settings.json
// in place. A read between those writes is not evidence of a broken config.
// Retry only JSON syntax failures, always reopening the file; permission/I/O
// errors, absent files and valid JSON with the wrong shape keep their existing
// semantics. Extra waiting is bounded to 370 ms. Persistent invalid input is
// returned unchanged with the original diagnostic, never repaired or replaced.
func readSettingsObjectWithRetry(path string, read func(string) ([]byte, error), wait func(time.Duration)) (object, []byte, error) {
	delays := [...]time.Duration{20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond}
	for attempt := 0; ; attempt++ {
		b, err := read(path)
		if err != nil {
			return nil, b, err
		}
		v := object{}
		if b != nil {
			v, err = decodeObject(b)
			if err != nil {
				if !json.Valid(b) && attempt < len(delays) {
					wait(delays[attempt])
					continue
				}
				return nil, b, fmt.Errorf("%w: %s", errInvalidJSONConfiguration, path)
			}
		}
		if env, ok := v["env"]; ok && obj(env) == nil {
			return nil, b, fmt.Errorf("configuration env must be an object: %s", path)
		}
		return v, b, nil
	}
}
func (a *App) injectClaude() error {
	raw, _ := a.discover(a.ctx, false)
	return a.applyClaudeCatalog(raw)
}
func (a *App) applyClaudeCatalog(raw []object) error {
	settingsError := a.injectClaudeSettings()
	if settingsError != nil && !errors.Is(settingsError, errInvalidJSONConfiguration) {
		return settingsError
	}
	var routes []claudeRoute
	if raw != nil {
		routes = buildClaudeRoutes(raw)
	}
	desktopError := a.applyClaudeDesktop(routes, false)
	if desktopError != nil {
		// A failed Desktop transaction rolls itself back. If the CLI write had
		// succeeded, restore it too so a failed toggle never leaves half-owned
		// configuration behind.
		if settingsError == nil {
			return errors.Join(desktopError, a.restoreClaudeSettings())
		}
		return errors.Join(settingsError, desktopError)
	}
	if settingsError == nil {
		return nil
	}
	if errors.Is(settingsError, errInvalidJSONConfiguration) {
		// Desktop and CLI configuration are independent entry points. A broken
		// user CLI file must remain byte-for-byte untouched, but must not prevent
		// the valid Desktop profile from bypassing the first-party sign-in page.
		log.Printf("Kobashi: Claude CLI configuration unavailable; Desktop profile remains active: %v", settingsError)
		return nil
	}
	return settingsError
}

func (a *App) injectClaudeSettings() error {
	path := filepath.Join(a.options.Home, ".claude", "settings.json")
	live, source, err := readSettingsObject(path)
	if err != nil {
		return err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", a.options.Ports.Claude)
	env := obj(live["env"])
	hadEnv := env != nil
	if env == nil {
		env = object{}
		live["env"] = env
	}
	journal := a.path("claude-cli-state.json")
	previous, err := readDesktopObject(journal)
	if err != nil {
		return err
	}
	managed := env["ANTHROPIC_BASE_URL"] == base && env["ANTHROPIC_AUTH_TOKEN"] == "PROXY_MANAGED"
	if previous != nil {
		if previous["base"] != base || obj(previous["previous"]) == nil {
			return errors.New("Claude settings journal does not match this gateway")
		}
		if managed {
			return nil
		} // Preserve external changes to optional overrides.
		if previous["before"] != digest(source) {
			return errors.New("Claude settings changed since their last update")
		}
	} else {
		from := env
		if managed {
			// Only a proven legacy injection may use the old sidecar backup.
			saved, _, e := readSettingsObject(path + ".bak")
			if e != nil {
				return e
			}
			from = obj(saved["env"])
			hadEnv = from != nil
		}
		keys := append([]string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN"}, claudeOverrides...)
		record := object{"base": base, "before": digest(source), "previous": picked(from, keys), "hadEnv": hadEnv, "legacy": managed}
		if err := writeJSON(journal, record); err != nil {
			return err
		}
	}
	env["ANTHROPIC_BASE_URL"] = base
	env["ANTHROPIC_AUTH_TOKEN"] = "PROXY_MANAGED"
	for _, key := range claudeOverrides {
		delete(env, key)
	}
	return writeClaudeSettings(path, source, live)
}

func writeClaudeSettings(path string, before []byte, after object) error {
	current, err := readOptional(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(before, current) || (before == nil) != (current == nil) {
		return errors.New("Claude settings changed during preparation")
	}
	return writeJSON(path, after)
}

func (a *App) restoreClaude() error {
	_, journalError := os.Stat(a.path("claude-desktop-state.json"))
	hadDesktopState := journalError == nil
	desktopError := a.restoreClaudeDesktop()
	settingsError := a.restoreClaudeSettings()
	if settingsError != nil && errors.Is(settingsError, errInvalidJSONConfiguration) && hadDesktopState && desktopError == nil {
		// The invalid file could not have been written by this enable operation;
		// preserve it exactly while allowing the owned Desktop profile to restore.
		log.Printf("Kobashi: Claude CLI configuration remains invalid and unchanged while Desktop profile is restored: %v", settingsError)
		return nil
	}
	return errors.Join(desktopError, settingsError)
}

func (a *App) restoreClaudeSettings() error {
	path := filepath.Join(a.options.Home, ".claude", "settings.json")
	live, source, err := readSettingsObject(path)
	if err != nil {
		return err
	}
	journal := a.path("claude-cli-state.json")
	record, err := readDesktopObject(journal)
	if err != nil {
		return err
	}
	env := obj(live["env"])
	base := fmt.Sprintf("http://127.0.0.1:%d", a.options.Ports.Claude)
	var previous object
	if record == nil {
		if env["ANTHROPIC_BASE_URL"] != base || env["ANTHROPIC_AUTH_TOKEN"] != "PROXY_MANAGED" {
			return nil
		}
		saved, _, err := readSettingsObject(path + ".bak")
		if err != nil {
			return err
		}
		previous = obj(saved["env"])
	} else {
		previous = obj(record["previous"])
		if record["base"] != base || previous == nil {
			return errors.New("Claude settings recovery record is invalid")
		}
		if source == nil || (record["legacy"] != true && record["before"] == digest(source)) {
			return removeOptional(journal)
		}
	}
	if env == nil {
		return removeOptional(journal)
	}
	for key, expected := range map[string]string{"ANTHROPIC_BASE_URL": fmt.Sprintf("http://127.0.0.1:%d", a.options.Ports.Claude), "ANTHROPIC_AUTH_TOKEN": "PROXY_MANAGED"} {
		if env[key] != expected {
			continue
		}
		if value, ok := previous[key]; ok {
			env[key] = value
		} else {
			delete(env, key)
		}
	}
	for _, key := range claudeOverrides {
		if _, exists := env[key]; !exists {
			if value, ok := previous[key]; ok {
				if env == nil {
					env = object{}
					live["env"] = env
				}
				env[key] = value
			}
		}
	}
	if len(env) == 0 && record["hadEnv"] != true {
		delete(live, "env")
	}
	if err = writeClaudeSettings(path, source, live); err != nil {
		return err
	}
	if record == nil || record["legacy"] == true {
		if err = removeOptional(path + ".bak"); err != nil {
			return err
		}
	}
	return removeOptional(journal)
}

type environmentRecord struct {
	Previous *string `json:"previous"`
	Injected string  `json:"injected"`
}

func (a *App) environment() (map[string]environmentRecord, error) {
	data, err := readOptional(a.path("environment.json"))
	if err != nil {
		return nil, err
	}
	out := map[string]environmentRecord{}
	if data != nil {
		err = json.Unmarshal(data, &out)
		if err == nil && out == nil {
			return nil, errors.New("invalid Codex environment journal")
		}
	}
	return out, err
}
func (a *App) injectEnvironment(values map[string]string) error {
	records, err := a.environment()
	if err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(values)) {
		value := values[key]
		previous, err := a.readEnvironment(key)
		if err != nil {
			return err
		}
		if (key == "NO_PROXY" || key == "no_proxy") && previous != nil && *previous != "" {
			parts := strings.Split(*previous, ",")
			for _, required := range strings.Split(value, ",") {
				found := false
				for _, part := range parts {
					if strings.TrimSpace(part) == required {
						found = true
						break
					}
				}
				if !found {
					parts = append(parts, required)
				}
			}
			value = strings.Join(parts, ",")
		}
		record, exists := records[key]
		if !exists || previous == nil || *previous != record.Injected {
			record = environmentRecord{Previous: previous}
		}
		record.Injected = value
		records[key] = record
		// Journal before mutation so cleanup remains possible after a failure.
		if err = writeJSON(a.path("environment.json"), records); err != nil {
			return err
		}
		if err = a.writeEnvironment(key, &value); err != nil {
			return err
		}
	}
	return nil
}
func (a *App) restoreEnvironment(keys []string) error {
	records, err := a.environment()
	if err != nil {
		return err
	}
	for _, key := range keys {
		record, exists := records[key]
		if !exists {
			continue
		}
		live, err := a.readEnvironment(key)
		if err != nil {
			return err
		}
		if live != nil && *live == record.Injected {
			if key == "OPENAI_API_KEY" && record.Previous != nil && *record.Previous == "PROXY_MANAGED" {
				record.Previous = nil
			}
			if err = a.writeEnvironment(key, record.Previous); err != nil {
				return err
			}
		}
		delete(records, key)
		if err = writeJSON(a.path("environment.json"), records); err != nil {
			return err
		}
	}
	if len(records) == 0 {
		return removeOptional(a.path("environment.json"))
	}
	return nil
}

func (a *App) readEnvironment(key string) (*string, error) {
	if a.options.ReadEnvironment != nil {
		return a.options.ReadEnvironment(key)
	}
	return readUserEnvironment(key)
}
func (a *App) writeEnvironment(key string, value *string) error {
	if a.options.WriteEnvironment != nil {
		return a.options.WriteEnvironment(key, value)
	}
	return writeUserEnvironment(key, value)
}
