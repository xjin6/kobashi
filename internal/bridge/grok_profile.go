package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type grokProvider struct {
	ID, Name, Backend, Active string
	Models                    []grokProfileModel
}

// Both native clients project the same reviewed model list. Native-only
// settings can be retained during refresh without influencing Grok Build.
type grokProfileModel struct {
	ID, Name       string
	ContextWindow  int64
	Vision         *bool
	Efforts        []string
	nativeSettings object
}

func (m grokProfileModel) nativeEfforts() []object {
	var result []object
	for _, id := range m.Efforts {
		row := object{"id": id, "name": id}
		for _, old := range arr(m.nativeSettings["efforts"]) {
			if obj(old)["id"] == id {
				for k, v := range obj(old) {
					row[k] = v
				}
			}
		}
		result = append(result, row)
	}
	return result
}
func (m grokProfileModel) MarshalJSON() ([]byte, error) {
	row := copyObject(m.nativeSettings)
	row["id"], row["name"] = m.ID, m.Name
	delete(row, "supportsVision")
	delete(row, "contextWindow")
	delete(row, "efforts")
	if m.ContextWindow > 0 {
		row["contextWindow"] = m.ContextWindow
	}
	if m.Vision != nil {
		row["supportsVision"] = *m.Vision
	}
	if len(m.Efforts) > 0 {
		row["efforts"] = m.nativeEfforts()
	}
	return json.Marshal(row)
}

func (p grokProvider) selected() grokProfileModel {
	for _, m := range p.Models {
		if m.ID == p.Active {
			return m
		}
	}
	return p.Models[0]
}
func (p grokProvider) childID(index int, children map[string]string) string {
	if id := children[p.Models[index].ID]; id != "" {
		return id
	}
	return p.ID + "__" + strconv.Itoa(index+1)
}

var grokProfileMu sync.Mutex
var grokParentID = regexp.MustCompile(`^kobashi-(?:responses|chat)(?:-fixed)?$`)

const nodeDashboardGrokBase = "http://127.0.0.1:18922/grok/v1"

func grokDesktopProviders(catalog object) ([]grokProvider, error) {
	if arr(catalog["data"]) == nil {
		return nil, errors.New("Invalid model list from the Grok gateway")
	}
	providers := []grokProvider{}
	groups := map[string]int{}
	seen := map[string]bool{}
	for _, v := range arr(catalog["data"]) {
		model := obj(v)
		id := str(model["id"])
		if model["owned_by"] != "xai" || id == "" || seen[id] {
			continue
		}
		paths := stringsOf(model["supported_endpoints"])
		backend := ""
		if contains(paths, "/responses") || contains(paths, "/v1/responses") {
			backend = "responses"
		} else if contains(paths, "/chat/completions") || contains(paths, "/v1/chat/completions") {
			backend = "chat_completions"
		}
		if backend == "" {
			continue
		}
		seen[id] = true
		efforts := []string{}
		seenEffort := map[string]bool{}
		for _, effort := range stringsOf(model["reasoning_efforts"]) {
			if strings.TrimSpace(effort) != "" && !seenEffort[effort] {
				seenEffort[effort] = true
				efforts = append(efforts, effort)
			}
		}
		group := backend + ":" + strconv.FormatBool(len(efforts) > 0)
		index, exists := groups[group]
		if !exists {
			provider := grokProvider{ID: "kobashi-chat", Name: "Kobashi · GitHub Copilot (Chat Completions)", Backend: backend}
			if backend == "responses" {
				provider.ID = "kobashi-responses"
				provider.Name = "Kobashi · GitHub Copilot (Responses)"
			}
			index = len(providers)
			groups[group] = index
			providers = append(providers, provider)
		}
		name := str(model["display_name"])
		if name == "" {
			name = id
		}
		row := grokProfileModel{ID: id, Name: name, Efforts: efforts}
		if n := number(model["context_window"]); n > 0 && n == float64(int64(n)) {
			row.ContextWindow = int64(n)
		}
		if vision, ok := model["supports_vision"].(bool); ok {
			row.Vision = &vision
		}
		providers[index].Models = append(providers[index].Models, row)
	}
	if len(providers) == 0 {
		return nil, errors.New("no_grok_models")
	}
	for i, p := range providers {
		if len(p.Models[0].Efforts) == 0 {
			if _, ok := groups[p.Backend+":true"]; ok {
				providers[i].ID += "-fixed"
				providers[i].Name += " · Fixed effort"
			}
		}
	}
	return providers, nil
}
func grokProfileConfig(providers []grokProvider, base, key string, children map[string]string) string {
	ids, sections := []string{}, []string{}
	section := func(id string, fields object, order []string) {
		ids = append(ids, id)
		sections = append(sections, "[model."+id+"]")
		for _, name := range order {
			if value, ok := fields[name]; ok {
				sections = append(sections, name+" = "+string(jsonBytes(value)))
			}
		}
		sections = append(sections, "")
	}
	commonOrder := []string{"base_url", "api_key", "api_backend", "app_provider_mode", "supports_reasoning_effort", "name", "model", "app_models", "app_parent_provider", "context_window", "app_supports_vision", "app_efforts"}
	for _, provider := range providers {
		first := provider.selected()
		common := object{"base_url": base, "api_key": key, "api_backend": provider.Backend, "app_provider_mode": "generic", "supports_reasoning_effort": len(first.Efforts) > 0}
		parent := copyObject(common)
		parent["name"] = provider.Name
		parent["model"] = first.ID
		parent["app_models"] = string(jsonBytes(provider.Models))
		if n := first.ContextWindow; n > 0 {
			parent["context_window"] = n
		}
		if first.Vision != nil {
			parent["app_supports_vision"] = strconv.FormatBool(*first.Vision)
		}
		if len(first.Efforts) > 0 {
			parent["app_efforts"] = string(jsonBytes(first.nativeEfforts()))
		}
		section(provider.ID, parent, commonOrder)
		for i, model := range provider.Models {
			child := copyObject(common)
			child["name"] = model.Name
			child["model"] = model.ID
			child["app_parent_provider"] = provider.ID
			if model.ContextWindow > 0 {
				child["context_window"] = model.ContextWindow
			}
			id := provider.childID(i, children)
			section(id, child, commonOrder)
		}
	}
	defaultID := string(jsonBytes(providers[0].ID))
	rows := []string{"[models]", "default = " + defaultID, "allowed_models = " + string(jsonBytes(ids))}
	for _, slot := range []string{"image_description", "web_search", "session_summary", "prompt_suggestion"} {
		rows = append(rows, slot+" = "+defaultID)
	}
	rows = append(rows, "")
	return strings.Join(append(rows, sections...), "\n")
}

type grokSection struct {
	table     *tomlTable
	bodyStart int
	fields    map[string]*tomlAssignment
	source    string
}

func (s *grokSection) text(key string) string {
	if s == nil || s.fields[key] == nil {
		return ""
	}
	return assignmentValue(s.source, s.fields[key])
}
func grokProfileTables(source string) (map[string]*grokSection, error) {
	scan := scanToml(source)
	sections := map[string]*grokSection{}
	pattern := regexp.MustCompile(`^(?:model|"model"|'model')\s*\.\s*(?:([\w-]+)|"([\w.-]+)"|'([\w.-]+)')$`)
	models := regexp.MustCompile(`^(?:models|"models"|'models')$`)
	foreign := regexp.MustCompile(`^(?:model|"model"|'model')\s*\.`)
	for _, t := range scan.tables {
		if strings.HasPrefix(strings.TrimSpace(source[t.start:t.end]), "[[") {
			continue
		}
		name := strings.TrimSpace(t.path)
		id := ""
		if match := pattern.FindStringSubmatch(name); match != nil {
			id = match[1] + match[2] + match[3]
		} else if models.MatchString(name) {
			id = ""
		} else if foreign.MatchString(name) {
			id = name
		} else {
			continue
		}
		if sections[id] != nil {
			return nil, errors.New("profile_conflict")
		}
		body := t.start
		if newline := strings.IndexByte(source[t.start:t.end], '\n'); newline >= 0 {
			body += newline + 1
		} else {
			body = t.end
		}
		s := &grokSection{table: t, bodyStart: body, fields: map[string]*tomlAssignment{}, source: source}
		for _, a := range scan.assignments {
			if a.table == t {
				if s.fields[a.key] != nil {
					return nil, errors.New("profile_conflict")
				}
				s.fields[a.key] = a
			}
		}
		sections[id] = s
	}
	return sections, nil
}
func grokAllowedModels(raw string) ([]string, error) {
	values := []string{}
	state := "open"
	for i := 0; i < len(raw); {
		c := raw[i]
		if strings.ContainsRune(" \r\n\t", rune(c)) {
			i++
			continue
		}
		if c == '#' {
			if n := strings.IndexByte(raw[i:], '\n'); n >= 0 {
				i += n + 1
				continue
			}
			i = len(raw)
			continue
		}
		if state == "open" && c == '[' {
			state = "value"
			i++
			continue
		}
		if (state == "value" || state == "comma") && c == ']' {
			state = "end"
			i++
			continue
		}
		if state == "comma" && c == ',' {
			state = "value"
			i++
			continue
		}
		if state == "value" && (c == '\'' || c == '"') {
			start := i
			i++
			closed := false
			for i < len(raw) {
				if c == '"' && raw[i] == '\\' {
					i += 2
					continue
				}
				if raw[i] == c {
					closed = true
					i++
					break
				}
				if raw[i] == '\r' || raw[i] == '\n' {
					break
				}
				i++
			}
			if !closed || i > len(raw) {
				return nil, errors.New("profile_conflict")
			}
			token := raw[start:i]
			var value string
			if c == '\'' {
				value = token[1 : len(token)-1]
			} else if json.Unmarshal([]byte(token), &value) != nil {
				return nil, errors.New("profile_conflict")
			}
			values = append(values, value)
			state = "comma"
			continue
		}
		return nil, errors.New("profile_conflict")
	}
	if state != "end" {
		return nil, errors.New("profile_conflict")
	}
	return values, nil
}

type grokEdit struct {
	start, end int
	text       string
	seq        int
}

func refreshGrokConfig(source string, settings object, providers []grokProvider, base, key string) (string, string, error) {
	fail := func() (string, string, error) { return "", "", errors.New("profile_conflict") }
	existing, err := grokProfileTables(source)
	if err != nil {
		return "", "", err
	}
	owned := map[string]bool{}
	children := map[string]string{}
	ownedBase := func(s *grokSection) bool {
		return s != nil && (s.text("base_url") == nodeDashboardGrokBase ||
			s.text("base_url") == "http://127.0.0.1:18924/v1" ||
			s.text("base_url") == base)
	}
	for id, row := range existing {
		backend := "chat_completions"
		if strings.HasPrefix(id, "kobashi-responses") {
			backend = "responses"
		}
		if grokParentID.MatchString(id) && ownedBase(row) && row.text("app_provider_mode") == "generic" && row.text("api_backend") == backend && grokModelID.MatchString(row.text("model")) && row.text("app_models") != "" {
			owned[id] = true
		}
	}
	routes := existing[""]
	if len(owned) == 0 || routes == nil {
		return fail()
	}
	for id, row := range existing {
		parent := row.text("app_parent_provider")
		if !grokParentID.MatchString(parent) || !owned[parent] {
			continue
		}
		model := row.text("model")
		if !ownedBase(row) || row.text("app_provider_mode") != "generic" || !grokModelID.MatchString(model) || children[model] != "" {
			return fail()
		}
		children[model] = id
		owned[id] = true
	}
	for id, row := range existing {
		if id != "" && !owned[id] {
			if field := row.fields["base_url"]; field != nil {
				raw := strings.TrimSpace(strings.SplitN(source[field.start:field.end], "=", 2)[1])
				if !regexp.MustCompile(`^(?:""|'')\s*(?:#[^\r\n]*)?$`).MatchString(raw) {
					return fail()
				}
			}
		}
	}
	oldDefault := routes.text("default")
	if !owned[oldDefault] {
		return fail()
	}
	oldDefaultModel := existing[oldDefault].text("model")
	if settings["sessionDataMode"] != "independent" || settings["officialAuxInject"] != false {
		return fail()
	}
	current := map[string]bool{}
	for _, p := range providers {
		for _, m := range p.Models {
			current[m.ID] = true
		}
	}
	if chosen := str(settings["modelId"]); chosen != "" && !current[chosen] && !owned[chosen] && !grokModelID.MatchString(chosen) {
		return fail()
	}
	for i := range providers {
		provider := &providers[i]
		parent := existing[provider.ID]
		if parent != nil && !owned[provider.ID] {
			return fail()
		}
		previous := []object{}
		if parent != nil {
			if json.Unmarshal([]byte(parent.text("app_models")), &previous) != nil || previous == nil {
				return fail()
			}
			for _, m := range provider.Models {
				if m.ID == parent.text("model") {
					provider.Active = parent.text("model")
				}
			}
		}
		for _, row := range provider.Models {
			id := row.ID
			if children[id] != "" {
				continue
			}
			h := sha256.Sum256([]byte(id))
			child := provider.ID + "__kb-" + hex.EncodeToString(h[:10])
			if existing[child] != nil {
				return fail()
			}
			children[id] = child
		}
		previousOrder := map[string]int{}
		for i, m := range previous {
			previousOrder[str(m["id"])] = i
		}
		for j, row := range provider.Models {
			if idx, ok := previousOrder[row.ID]; ok {
				saved := previous[idx]
				provider.Models[j].nativeSettings = saved
				if name := str(saved["name"]); name != "" {
					provider.Models[j].Name = name
				}
			}
		}
		sort.SliceStable(provider.Models, func(i, j int) bool {
			a, okA := previousOrder[provider.Models[i].ID]
			b, okB := previousOrder[provider.Models[j].ID]
			if !okA {
				return false
			}
			return !okB || a < b
		})
		if grokParentID.MatchString(oldDefault) {
			for _, m := range provider.Models {
				if m.ID == oldDefaultModel {
					provider.Active = oldDefaultModel
				}
			}
		}
	}
	generated := grokProfileConfig(providers, base, key, children)
	desired, err := grokProfileTables(generated)
	if err != nil {
		return "", "", err
	}
	defaultID := providers[0].ID
	if desired[oldDefault] != nil && desired[oldDefault].text("model") == oldDefaultModel {
		defaultID = oldDefault
	} else {
		for _, p := range providers {
			if p.Active == oldDefaultModel {
				defaultID = p.ID
				break
			}
		}
	}
	edits := []grokEdit{}
	newline := "\n"
	if strings.Contains(source, "\r\n") {
		newline = "\r\n"
	}
	add := func(start, end int, text string) { edits = append(edits, grokEdit{start, end, text, len(edits)}) }
	set := func(section *grokSection, key string, value *string) {
		field := section.fields[key]
		if field == nil {
			if value != nil {
				add(section.bodyStart, section.bodyStart, key+" = "+*value+newline)
			}
			return
		}
		original := strings.TrimSpace(strings.SplitN(source[field.start:field.end], "=", 2)[1])
		if value != nil && (original == *value || (strings.HasPrefix(*value, "\"") && string(jsonBytes(section.text(key))) == *value)) {
			return
		}
		text := ""
		if value != nil {
			text = key + " = " + *value + newline
		}
		add(field.start, field.end, text)
	}
	for id := range owned {
		if desired[id] != nil {
			continue
		}
		section := existing[id]
		end := section.bodyStart
		for _, field := range section.fields {
			end = max(end, field.end)
		}
		add(section.table.start, end, "")
	}
	adds := []string{}
	ordered := []string{}
	for id := range desired {
		if id != "" {
			ordered = append(ordered, id)
		}
	}
	sort.Slice(ordered, func(i, j int) bool { return desired[ordered[i]].table.start < desired[ordered[j]].table.start })
	for _, id := range ordered {
		row := desired[id]
		old := existing[id]
		if old == nil {
			adds = append(adds, strings.TrimRight(generated[row.table.start:row.table.end], "\r\n"))
			continue
		}
		if !owned[id] {
			return fail()
		}
		keys := []string{}
		for key := range row.fields {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool { return row.fields[keys[i]].start < row.fields[keys[j]].start })
		for _, key := range keys {
			if key == "name" && old.text(key) != "" {
				continue
			}
			field := row.fields[key]
			value := strings.TrimSpace(strings.SplitN(generated[field.start:field.end], "=", 2)[1])
			set(old, key, &value)
		}
		for _, key := range []string{"context_window", "app_supports_vision", "app_efforts"} {
			if row.fields[key] == nil {
				set(old, key, nil)
			}
		}
	}
	allowed := routes.fields["allowed_models"]
	if allowed == nil {
		return fail()
	}
	list, err := grokAllowedModels(strings.SplitN(source[allowed.start:allowed.end], "=", 2)[1])
	if err != nil {
		return "", "", err
	}
	nextList := []string{}
	for _, id := range list {
		if !owned[id] {
			return fail()
		}
		if desired[id] != nil && !contains(nextList, id) {
			nextList = append(nextList, id)
		}
	}
	for _, id := range ordered {
		if !contains(nextList, id) {
			nextList = append(nextList, id)
		}
	}
	if string(jsonBytes(list)) != string(jsonBytes(nextList)) {
		value := string(jsonBytes(nextList))
		set(routes, "allowed_models", &value)
	}
	for _, slot := range []string{"default", "image_description", "web_search", "session_summary", "prompt_suggestion"} {
		previous := routes.text(slot)
		if previous != "" && !owned[previous] {
			return fail()
		}
		if previous == "" || desired[previous] == nil || (previous == oldDefault && previous != defaultID) {
			value := string(jsonBytes(defaultID))
			set(routes, slot, &value)
		}
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start > edits[j].start
		}
		if edits[i].end != edits[j].end {
			return edits[i].end > edits[j].end
		}
		return edits[i].seq > edits[j].seq
	})
	config := source
	for _, e := range edits {
		config = config[:e.start] + e.text + config[e.end:]
	}
	if len(adds) > 0 {
		if !strings.HasSuffix(config, newline) {
			config += newline
		}
		config += newline + strings.ReplaceAll(strings.Join(adds, "\n\n"), "\n", newline) + newline
	}
	chosen := str(settings["modelId"])
	if !current[chosen] && (chosen == "" || desired[chosen] == nil) {
		chosen = desired[defaultID].text("model")
	}
	return config, chosen, nil
}
func checkGrokFile(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return errors.New("profile_conflict")
	}
	return nil
}
func replaceGrokFile(path string, before, after []byte) error {
	if string(before) == string(after) {
		return nil
	}
	if err := checkGrokFile(path, false); err != nil {
		return err
	}
	live, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(live) != string(before) {
		return errors.New("profile_conflict")
	}
	return writeAtomic(path, after)
}
func ensureGrokProfile(directory string, catalog object, base, key string) (string, string, error) {
	grokProfileMu.Lock()
	defer grokProfileMu.Unlock()
	providers, err := grokDesktopProviders(catalog)
	if err != nil {
		return "", "", err
	}
	root, err := filepath.Abs(directory)
	if err != nil {
		return "", "", err
	}
	agentHome := filepath.Join(root, "agent-home")
	parent := filepath.Dir(root)
	if err = os.MkdirAll(parent, 0700); err != nil {
		return "", "", err
	}
	if err = checkGrokFile(root, true); errors.Is(err, os.ErrNotExist) {
		stage, e := os.MkdirTemp(parent, ".grok-profile-")
		if e != nil {
			return "", "", e
		}
		defer os.RemoveAll(stage)
		profile := filepath.Join(stage, "profile")
		if e = os.Mkdir(profile, 0700); e != nil {
			return "", "", e
		}
		home := filepath.Join(profile, "agent-home")
		if e = os.Mkdir(home, 0700); e != nil {
			return "", "", e
		}
		if e = writeAtomic(filepath.Join(home, "config.toml"), []byte(grokProfileConfig(providers, base, key, nil))); e != nil {
			return "", "", e
		}
		settings := object{"theme": "system", "permissionPolicy": "ask", "mode": "agent", "proxyMode": "system", "onboardingDone": true, "setupSkipped": false, "setupWizardCompleted": true, "sessionDataMode": "independent", "officialAuxInject": false, "modelId": providers[0].Models[0].ID, "officialModelDefaultMigrated": true, "officialModel47Migrated": true}
		if e = writeJSON(filepath.Join(profile, "settings.json"), settings); e != nil {
			return "", "", e
		}
		if _, e = os.Lstat(root); errors.Is(e, os.ErrNotExist) {
			if e = os.Rename(profile, root); e == nil {
				return root, agentHome, nil
			}
		}
		if e = checkGrokFile(root, true); e != nil {
			return "", "", errors.New("profile_conflict")
		}
	} else if err != nil {
		return "", "", err
	}
	configFile, settingsFile := filepath.Join(agentHome, "config.toml"), filepath.Join(root, "settings.json")
	for _, target := range []struct {
		path string
		dir  bool
	}{{root, true}, {agentHome, true}, {configFile, false}, {settingsFile, false}} {
		if err = checkGrokFile(target.path, target.dir); err != nil {
			return "", "", errors.New("profile_conflict")
		}
	}
	oldConfig, err := os.ReadFile(configFile)
	if err != nil {
		return "", "", err
	}
	oldSettings, err := os.ReadFile(settingsFile)
	if err != nil {
		return "", "", err
	}
	settings, err := decodeGrokSettings(oldSettings)
	if err != nil {
		return "", "", err
	}
	config, model, err := refreshGrokConfig(string(oldConfig), settings, providers, base, key)
	if err != nil {
		return "", "", err
	}
	if err = replaceGrokFile(configFile, oldConfig, []byte(config)); err != nil {
		return "", "", err
	}
	if settings["modelId"] != model {
		settings["modelId"] = model
		next, _ := json.MarshalIndent(settings, "", "  ")
		if err = replaceGrokFile(settingsFile, oldSettings, append(next, '\n')); err != nil {
			_ = replaceGrokFile(configFile, []byte(config), oldConfig)
			return "", "", err
		}
	}
	return root, agentHome, nil
}
