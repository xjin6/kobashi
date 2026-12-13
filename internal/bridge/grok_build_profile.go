package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	grokBuildPrivateOwner  = "grok-build-v1"
	grokBuildGatewayKeyEnv = "KOBASHI_GROK_API_KEY"
)

type grokBuildPrivateModel struct {
	ID            string
	Parent        string
	Model         string
	Name          string
	Base          string
	Backend       string
	ContextWindow int64
	Vision        bool
	Efforts       []string
}

// grokBuildPrivateConfig translates the managed Grok.app profile into the
// stricter private-inference contract shipped by the supported Grok Build clients. That
// client rejects literal api_key fields, so the loopback key is supplied only
// through the named process environment variable.
func grokBuildPrivateConfig(source string) (string, error) {
	tables, err := grokProfileTables(source)
	if err != nil {
		return "", err
	}
	type section struct {
		id  string
		row *grokSection
	}
	children := []section{}
	for id, row := range tables {
		if id != "" && row.text("app_parent_provider") != "" {
			children = append(children, section{id: id, row: row})
		}
	}
	sort.SliceStable(children, func(i, j int) bool { return children[i].row.bodyStart < children[j].row.bodyStart })
	models := make([]grokBuildPrivateModel, 0, len(children))
	metadata := map[string][]object{}
	for _, child := range children {
		parentID := child.row.text("app_parent_provider")
		parent := tables[parentID]
		if parent == nil {
			return "", errors.New("profile_conflict")
		}
		rows := metadata[parentID]
		if rows == nil {
			if json.Unmarshal([]byte(parent.text("app_models")), &rows) != nil || len(rows) == 0 {
				return "", errors.New("profile_conflict")
			}
			metadata[parentID] = rows
		}
		modelID := child.row.text("model")
		var meta object
		for _, candidate := range rows {
			if str(candidate["id"]) == modelID {
				meta = candidate
				break
			}
		}
		if meta == nil || modelID == "" {
			return "", errors.New("profile_conflict")
		}
		backend := child.row.text("api_backend")
		switch backend {
		case "responses", "messages":
		case "chat", "chat_completions":
			backend = "chat_completions"
		default:
			return "", errors.New("profile_conflict")
		}
		base := child.row.text("base_url")
		if base == "" {
			return "", errors.New("profile_conflict")
		}
		name := str(meta["name"])
		if name == "" {
			name = child.row.text("name")
		}
		if name == "" {
			name = modelID
		}
		efforts := []string{}
		seenEffort := map[string]bool{}
		for _, value := range arr(meta["efforts"]) {
			effort := str(value)
			if row := obj(value); row != nil {
				effort = str(row["id"])
			}
			if effort != "" && !seenEffort[effort] {
				seenEffort[effort] = true
				efforts = append(efforts, effort)
			}
		}
		models = append(models, grokBuildPrivateModel{
			ID:            child.id,
			Parent:        parentID,
			Model:         modelID,
			Name:          name,
			Base:          base,
			Backend:       backend,
			ContextWindow: int64(number(meta["contextWindow"])),
			Vision:        meta["supportsVision"] == true,
			Efforts:       efforts,
		})
	}
	if len(models) == 0 {
		return "", errors.New("no_grok_models")
	}
	routes := tables[""]
	if routes == nil {
		return "", errors.New("profile_conflict")
	}
	defaultID := models[0].ID
	defaultParent := routes.text("default")
	defaultModel := ""
	if tables[defaultParent] != nil {
		defaultModel = tables[defaultParent].text("model")
	}
	for _, model := range models {
		if model.Parent == defaultParent && model.Model == defaultModel {
			defaultID = model.ID
			break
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
	for _, model := range models {
		path := "model." + quote(model.ID)
		lines = append(lines,
			"["+path+"]",
			"name = "+quote(model.Name),
			"model = "+quote(model.Model),
			"base_url = "+quote(model.Base),
			"env_key = "+quote(grokBuildGatewayKeyEnv),
			"api_backend = "+quote(model.Backend),
			"picker = true",
		)
		if model.ContextWindow > 0 {
			lines = append(lines, "context_window = "+strconv.FormatInt(model.ContextWindow, 10))
		}
		lines = append(lines, "vision = "+strconv.FormatBool(model.Vision))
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

func ensureGrokBuildPrivateConfig(directory, source string) (string, error) {
	grokProfileMu.Lock()
	defer grokProfileMu.Unlock()
	content, err := grokBuildPrivateConfig(source)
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
	// This compatibility source exists only in memory. The Grok Build profile is
	// written directly in the private-inference shape and never persists a
	// literal gateway secret in TOML.
	source := grokProfileConfig(providers, base, "environment-only", nil)
	root := a.path("grok-build-desktop")
	config, err := ensureGrokBuildPrivateConfig(root, source)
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
