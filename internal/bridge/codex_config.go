package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Only the previous model_provider assignment can be replaced. The catalog,
// provider and image tool are added only in unoccupied slots. Applied contains
// exclusively our own TOML expressions, never the rest of the user's document.
// PreserveProvider records a compatible legacy table with extra client-owned
// fields: it can be selected but must never be copied into the journal or removed.
type codexConfigJournal struct {
	Version          int    `json:"version"`
	Path             string `json:"path"`
	Previous         string `json:"previousSelection,omitempty"`
	Applied          string `json:"applied"`
	Padding          string `json:"padding,omitempty"`
	AppliedHash      string `json:"appliedHash"`
	BeforeHash       string `json:"beforeHash"`
	LegacyAuth       bool   `json:"legacyAuth,omitempty"`
	PreserveProvider bool   `json:"preserveProvider,omitempty"`
}

func (a *App) codexJournalPath() string { return a.path("codex-config-state.json") }

func (a *App) readCodexJournal(path string) (*codexConfigJournal, error) {
	data, err := readOptional(a.codexJournalPath())
	if err != nil || data == nil {
		return nil, err
	}
	var record codexConfigJournal
	if json.Unmarshal(data, &record) != nil || record.Version != 1 || record.BeforeHash == "" || record.Path != path || record.Applied == "" ||
		!contains([]string{"", "\n", "\n\n", "\r\n", "\r\n\r\n"}, record.Padding) {
		return nil, errors.New("Codex configuration journal does not match the active configuration")
	}
	return &record, nil
}

func writeCodexConfig(path string, before []byte, after string) error {
	if string(before) == after {
		return nil
	}
	current, err := readOptional(path)
	if err != nil {
		return err
	}
	if (current == nil) != (before == nil) || !bytes.Equal(current, before) {
		return errors.New("Codex config.toml changed during preparation and has been preserved")
	}
	if err = writeAtomic(path, []byte(after)); err != nil {
		return err
	}
	current, err = readOptional(path)
	if err != nil {
		return err
	}
	if current == nil || string(current) != after {
		return errors.New("Codex config.toml changed immediately after publication")
	}
	return nil
}

func (a *App) applyCodexConfig(nativeAuth bool) error {
	path := filepath.Join(a.options.CodexHome, "config.toml")
	previous, err := a.readCodexJournal(path)
	if err != nil {
		return err
	}
	if previous != nil {
		// Recover first, including interrupted updates which may still reference
		// another bridge PID. Never overwrite unresolved external modifications.
		if err = a.restoreCodexFiles(); err != nil {
			return err
		}
	}
	source, err := readOptional(path)
	if err != nil {
		return err
	}
	var backup []byte
	current, parseErr := parseCodexTOML(string(source))
	potentialExtended := parseErr == nil && current.reusableExtendedProvider(a.options.Ports.Codex, &nativeAuth)
	if managedConfigAt(string(source), a.options.Ports.Codex) || potentialExtended {
		backup, err = readOptional(path + ".bak")
		if err != nil {
			return err
		}
	}
	args := []string{"--image-mcp", "--home", a.options.Home, "--port-offset", fmt.Sprint(a.options.Ports.Codex - 18921), "--bridge-pid", fmt.Sprint(os.Getpid())}
	candidate, record, err := prepareCodexTOML(string(source), string(backup), a.options.Ports.Codex, a.path("codex-model-catalog.json"), nativeAuth, a.options.Executable, args)
	if err != nil {
		return err
	}
	record.Version, record.Path, record.BeforeHash, record.LegacyAuth = 1, path, digest(string(source)), !nativeAuth
	record.AppliedHash = digest(candidate)
	if err = writeJSON(a.codexJournalPath(), record); err != nil {
		return err
	}
	if err = writeCodexConfig(path, source, candidate); err != nil {
		return err
	}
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
	err = a.models.persistLocked()
	a.models.mu.Unlock()
	return err
}

func (a *App) restoreCodexFiles() error {
	path := filepath.Join(a.options.CodexHome, "config.toml")
	record, err := a.readCodexJournal(path)
	if err != nil {
		return err
	}
	live, err := readOptional(path)
	if err != nil {
		return err
	}
	if record == nil {
		// Pre-journal releases used config.toml.bak. Ignore unrelated stale
		// backups and never restore a selection based on a lone image MCP.
		if !managedConfigAt(string(live), a.options.Ports.Codex) {
			return nil
		}
		backup, err := readOptional(path + ".bak")
		if err != nil {
			return err
		}
		restored, err := legacyCodexBaseline(string(live), string(backup), a.path("codex-model-catalog.json"), a.options.Ports.Codex)
		if err != nil {
			return err
		}
		if _, err = parseCodexTOML(restored); err != nil {
			return err
		}
		if err = writeCodexConfig(path, live, restored); err != nil {
			return err
		}
		native, err := a.nativeAuthPreference()
		if err == nil && !native {
			err = a.restoreLegacyAuth()
		}
		return err
	}
	if live != nil && (digest(string(live)) != record.BeforeHash || record.BeforeHash == record.AppliedHash) {
		restored, conflict := restoreCodexTOML(string(live), *record)
		err = errors.Join(conflict, writeCodexConfig(path, live, restored))
	}
	if record.LegacyAuth {
		// An interrupted apply may not have reached auth.json. A new login or
		// logout also takes precedence over an old legacy backup.
		auth, readErr := readOptional(filepath.Join(a.options.CodexHome, "auth.json"))
		if readErr == nil && managedAuth(auth) {
			readErr = a.restoreLegacyAuth()
		}
		err = errors.Join(err, readErr)
	}
	if err != nil {
		return err
	}
	return removeOptional(a.codexJournalPath())
}
