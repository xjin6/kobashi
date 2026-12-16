package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

const (
	grokBuildPrivateOwner  = "grok-build-v1"
	grokBuildGatewayKeyEnv = "KOBASHI_GROK_API_KEY"
)

// A client updater can replace the installation at the same path while
// signature checks or model discovery are in progress. Keep this snapshot
// local to a single click. A retry must verify the new installation afresh.
type grokBuildInstall struct {
	executable string
	files      map[string]os.FileInfo
}

func snapshotGrokBuild(executable string, metadata ...string) *grokBuildInstall {
	app := &grokBuildInstall{executable: executable, files: make(map[string]os.FileInfo)}
	for _, file := range append(metadata, executable) {
		if checkGrokFile(file, false) != nil {
			return nil
		}
		// File.Stat records the Windows file ID at snapshot time. A path
		// Stat can defer the lookup until SameFile, after a replacement.
		f, err := os.Open(file)
		if err != nil {
			return nil
		}
		info, err := f.Stat()
		f.Close()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		app.files[file] = info
	}
	return app
}

func (app *grokBuildInstall) unchanged() bool {
	if app == nil || len(app.files) == 0 {
		return false
	}
	for file, before := range app.files {
		after, err := os.Lstat(file)
		if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			return false
		}
	}
	return true
}

// Build consumes the same typed catalog as Grok.app. The process receives
// the loopback key via env_key. This renderer never accepts a literal key.
func grokBuildPrivateConfig(providers []grokProvider, base string) (string, error) {
	if len(providers) == 0 {
		return "", errors.New("no_grok_models")
	}
	if base == "" {
		return "", errors.New("profile_conflict")
	}
	defaultID := ""
	for i, p := range providers {
		if len(p.Models) == 0 || (p.Backend != "responses" && p.Backend != "chat_completions") {
			return "", errors.New("profile_conflict")
		}
		if i == 0 {
			selected := p.selected()
			for index, model := range p.Models {
				if model.ID == selected.ID {
					defaultID = p.childID(index, nil)
					break
				}
			}
		}
	}
	quote := func(value string) string { return string(jsonBytes(value)) }
	lines := []string{
		"# Managed by Kobashi for the isolated Grok Build profile.",
		"# The gateway key is process-local and is never stored in this file.",
		"[kobashi]",
		"owner = " + quote(grokBuildPrivateOwner),
		"",
		"[models]",
		"default = " + quote(defaultID),
		"",
	}
	for _, provider := range providers {
		for index, model := range provider.Models {
			path := "model." + quote(provider.childID(index, nil))
			lines = append(lines,
				"["+path+"]",
				"name = "+quote(model.Name),
				"model = "+quote(model.ID),
				"base_url = "+quote(base),
				"env_key = "+quote(grokBuildGatewayKeyEnv),
				"api_backend = "+quote(provider.Backend),
				"picker = true",
			)
			if model.ContextWindow > 0 {
				lines = append(lines, "context_window = "+strconv.FormatInt(model.ContextWindow, 10))
			}
			lines = append(lines, "vision = "+strconv.FormatBool(model.Vision != nil && *model.Vision))
			if len(model.Efforts) == 0 {
				lines = append(lines, "supports_reasoning_effort = false", "")
				continue
			}
			lines = append(lines, "supports_reasoning_effort = true", "")
			for i, effort := range model.Efforts {
				lines = append(lines,
					"[["+path+".reasoning_efforts]]",
					"id = "+quote(effort),
					"value = "+quote(effort),
					"label = "+quote(grokBuildEffortLabel(effort)),
				)
				if i == 0 {
					lines = append(lines, "default = true")
				}
				lines = append(lines, "")
			}
		}
	}
	return strings.Join(lines, "\n"), nil
}

func grokBuildEffortLabel(value string) string {
	runes := []rune(strings.ReplaceAll(value, "_", " "))
	if len(runes) > 0 {
		runes[0] = unicode.ToUpper(runes[0])
	}
	return string(runes)
}

func grokBuildOwnedConfig(source string) bool {
	scan := scanToml(source)
	for _, table := range scan.tables {
		if strings.TrimSpace(table.path) != "kobashi" {
			continue
		}
		for _, assignment := range scan.assignments {
			if assignment.table == table && assignment.key == "owner" && assignmentValue(source, assignment) == grokBuildPrivateOwner {
				return true
			}
		}
	}
	return false
}

func ensureGrokBuildPrivateConfig(directory string, providers []grokProvider, base string) (string, error) {
	grokProfileMu.Lock()
	defer grokProfileMu.Unlock()
	content, err := grokBuildPrivateConfig(providers, base)
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(directory)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(root)
	if err = os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(root, "private-inference.toml")
	if err = checkGrokFile(root, true); errors.Is(err, os.ErrNotExist) {
		stage, stageErr := os.MkdirTemp(parent, ".grok-build-profile-")
		if stageErr != nil {
			return "", stageErr
		}
		defer os.RemoveAll(stage)
		profile := filepath.Join(stage, "profile")
		if stageErr = os.Mkdir(profile, 0700); stageErr != nil {
			return "", stageErr
		}
		if stageErr = writeAtomic(filepath.Join(profile, "private-inference.toml"), []byte(content)); stageErr != nil {
			return "", stageErr
		}
		if _, stageErr = os.Lstat(root); errors.Is(stageErr, os.ErrNotExist) {
			if stageErr = os.Rename(profile, root); stageErr == nil {
				return path, nil
			}
		}
		if stageErr = checkGrokFile(root, true); stageErr != nil {
			return "", errors.New("profile_conflict")
		}
	} else if err != nil {
		return "", errors.New("profile_conflict")
	}
	if err = checkGrokFile(root, true); err != nil {
		return "", errors.New("profile_conflict")
	}
	if err = checkGrokFile(path, false); err != nil {
		return "", errors.New("profile_conflict")
	}
	before, err := os.ReadFile(path)
	if err != nil || !grokBuildOwnedConfig(string(before)) {
		return "", errors.New("profile_conflict")
	}
	if err = replaceGrokFile(path, before, []byte(content)); err != nil {
		return "", err
	}
	return path, nil
}

func (a *App) PrepareGrokBuildProfile(ctx context.Context) (string, string, string, error) {
	ctx, cancel, stale := a.bindSession(ctx, "grok")
	defer cancel()
	if state := a.snapshot(); state.Token == "" || !state.Grok || stale() || ctx.Err() != nil {
		return "", "", "", gatewayFailure(401, "bridge_not_ready")
	}
	catalog, err := a.discoverStrict(ctx, false)
	a.mu.RLock()
	defer a.mu.RUnlock()
	if stale() || ctx.Err() != nil {
		return "", "", "", gatewayFailure(401, "bridge_not_ready")
	}
	if err != nil {
		return "", "", "", errors.New("catalog_unavailable")
	}
	providers, err := grokDesktopProviders(listGrokModels(catalog))
	if err != nil {
		return "", "", "", err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d/v1", a.options.Ports.Grok)
	root := a.path("grok-build-desktop")
	config, err := ensureGrokBuildPrivateConfig(root, providers, base)
	if err != nil {
		if err.Error() == "profile_conflict" || err.Error() == "no_grok_models" {
			return "", "", "", err
		}
		return "", "", "", errors.New("profile_unavailable")
	}
	key, err := a.GrokGatewayKey()
	if err != nil {
		return "", "", "", errors.New("profile_unavailable")
	}
	return root, config, key, nil
}
