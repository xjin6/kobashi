package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

type textRange struct{ start, end int }
type tomlTable struct {
	textRange
	path string
}
type tomlAssignment struct {
	textRange
	key   string
	table *tomlTable
}
type tomlScan struct {
	tables      []*tomlTable
	assignments []*tomlAssignment
}
type tomlState struct {
	quote         string
	square, curly int
}

var assignmentPattern = regexp.MustCompile(`^\s*([A-Za-z0-9_-]+)\s*=`)

func (s *tomlState) neutral() bool { return s.quote == "" && s.square == 0 && s.curly == 0 }
func (s *tomlState) scan(line string) {
	for i := 0; i < len(line); {
		c := line[i]
		if s.quote != "" {
			if s.quote[0] == '"' && c == '\\' {
				i += 2
			} else if strings.HasPrefix(line[i:], s.quote) {
				q := s.quote[0]
				i += len(s.quote)
				if len(s.quote) == 3 {
					for i < len(line) && line[i] == q {
						i++
					}
				}
				s.quote = ""
			} else {
				i++
			}
			continue
		}
		if c == '#' {
			break
		}
		if strings.HasPrefix(line[i:], `"""`) || strings.HasPrefix(line[i:], `'''`) {
			s.quote = line[i : i+3]
			i += 3
			continue
		}
		switch c {
		case '"', '\'':
			s.quote = string(c)
		case '[':
			s.square++
		case ']':
			if s.square > 0 {
				s.square--
			}
		case '{':
			s.curly++
		case '}':
			if s.curly > 0 {
				s.curly--
			}
		}
		i++
	}
	if len(s.quote) == 1 {
		s.quote = ""
	}
}
func tableHeader(line string) (string, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "[") {
		return "", false
	}
	open, close := 1, "]"
	if strings.HasPrefix(line, "[[") {
		open, close = 2, "]]"
	}
	var quote byte
	for i := open; i < len(line); i++ {
		if quote != 0 {
			if quote == '"' && line[i] == '\\' {
				i++
				continue
			}
			if line[i] == quote {
				quote = 0
			}
			continue
		}
		if line[i] == '"' || line[i] == '\'' {
			quote = line[i]
			continue
		}
		if strings.HasPrefix(line[i:], close) {
			rest := strings.TrimSpace(line[i+len(close):])
			if rest == "" || strings.HasPrefix(rest, "#") {
				return line[open:i], true
			}
			return "", false
		}
	}
	return "", false
}
func scanToml(source string) tomlScan {
	out := tomlScan{}
	state := tomlState{}
	var current *tomlTable
	var active *tomlAssignment
	for start := 0; start < len(source); {
		end := len(source)
		if n := strings.IndexByte(source[start:], '\n'); n >= 0 {
			end = start + n + 1
		}
		line := strings.TrimRight(source[start:end], "\r\n")
		if state.neutral() {
			if path, ok := tableHeader(line); ok {
				if current != nil {
					current.end = start
				}
				current = &tomlTable{textRange{start, len(source)}, path}
				out.tables = append(out.tables, current)
				active = nil
				start = end
				continue
			}
			if m := assignmentPattern.FindStringSubmatch(line); m != nil {
				active = &tomlAssignment{textRange{start, end}, strings.ToLower(m[1]), current}
				out.assignments = append(out.assignments, active)
			}
		}
		state.scan(line)
		if active != nil {
			active.end = end
			if state.neutral() {
				active = nil
			}
		}
		start = end
	}
	return out
}
func assignmentValue(source string, a *tomlAssignment) string {
	value := strings.TrimSpace(strings.SplitN(source[a.start:a.end], "=", 2)[1])
	if len(value) == 0 || (value[0] != '"' && value[0] != '\'') {
		return ""
	}
	for i := 1; i < len(value); i++ {
		if value[0] == '"' && value[i] == '\\' {
			i++
			continue
		}
		if value[i] != value[0] {
			continue
		}
		rest := strings.TrimSpace(value[i+1:])
		if rest != "" && !strings.HasPrefix(rest, "#") {
			return ""
		}
		if value[0] == '\'' {
			return value[1:i]
		}
		var s string
		if json.Unmarshal([]byte(value[:i+1]), &s) == nil {
			return s
		}
		return ""
	}
	return ""
}
func replaceRanges(source string, ranges []textRange, replacements map[int]string) string {
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].start < ranges[j].start })
	var out strings.Builder
	cursor := 0
	for _, r := range ranges {
		if r.start > cursor {
			out.WriteString(source[cursor:r.start])
		}
		out.WriteString(replacements[r.start])
		if r.end > cursor {
			cursor = r.end
		}
	}
	out.WriteString(source[cursor:])
	return out.String()
}
func sourceParts(s string) (bom, body, newline string) {
	body, newline = s, "\n"
	if strings.HasPrefix(s, "\ufeff") {
		bom, body = "\ufeff", s[len("\ufeff"):]
	}
	if strings.Contains(body, "\r\n") {
		newline = "\r\n"
	}
	return
}

// Codex config edits operate on decoded, case-sensitive TOML paths. The
// section scanner above remains for the separate Grok profile grammar.
const (
	imageMCPMarker = "# Kobashi managed image tool"
	codexSelection = "model_provider"
	codexCatalog   = "model_catalog_json"
	codexProvider  = "model_providers.kobashi"
	legacyProvider = "model_providers.copilot-bridge"
	codexImage     = "mcp_servers.kobashi_image"
)

type codexTOML struct {
	bom, body, nl string
	root          object
	firstTable    int
	spans         map[string][]textRange
}

// A key containing a quoted dot is a single key, never a path separator.
func codexSection(path []string) string {
	if len(path) == 1 {
		switch path[0] {
		case codexSelection, codexCatalog, "model_context_window", "model_auto_compact_token_limit":
			return path[0]
		}
	}
	if len(path) >= 2 {
		switch {
		case path[0] == "model_providers" && path[1] == "kobashi":
			return codexProvider
		case path[0] == "model_providers" && path[1] == "copilot-bridge":
			return legacyProvider
		case path[0] == "mcp_servers" && path[1] == "kobashi_image":
			return codexImage
		}
	}
	return ""
}

func parseCodexTOML(source string) (*codexTOML, error) {
	bom, body, nl := sourceParts(source)
	d := &codexTOML{bom: bom, body: body, nl: nl, firstTable: len(body), spans: map[string][]textRange{}}
	data := []byte(body)
	if err := toml.Unmarshal(data, &d.root); err != nil {
		var decode *toml.DecodeError
		if errors.As(err, &decode) {
			line, col := decode.Position()
			return nil, fmt.Errorf("invalid Codex config.toml at line %d, column %d", line, col)
		}
		return nil, errors.New("invalid Codex config.toml")
	}
	// Unmarshal checks duplicate keys and table conflicts. Only the location
	// adapter needs the pinned library's low-level, expression-at-a-time AST.
	var parser unstable.Parser
	parser.Reset(data)
	var table []string
	for parser.NextExpression() {
		expr := parser.Expression()
		header := expr.Kind == unstable.Table || expr.Kind == unstable.ArrayTable
		if header {
			table = nil
		}
		path := table
		first, last := -1, 0
		keys := expr.Key()
		for keys.Next() {
			key := keys.Node()
			if first < 0 {
				first = int(key.Raw.Offset)
			}
			last = int(key.Raw.Offset) + int(key.Raw.Length)
			path = append(path, string(key.Data))
		}
		start := strings.LastIndexByte(body[:first], '\n') + 1
		if header {
			table = path
			d.firstTable = min(d.firstTable, start)
		} else {
			last = int(expr.Raw.Offset) + int(expr.Raw.Length)
		}
		section := codexSection(path)
		if section == "" {
			continue
		}
		end := len(body)
		if n := strings.IndexByte(body[last:], '\n'); n >= 0 {
			end = last + n + 1
		}
		if header && section == codexImage && strings.HasPrefix(body[end:], imageMCPMarker+nl) {
			end += len(imageMCPMarker) + len(nl)
		}
		d.spans[section] = append(d.spans[section], textRange{start, end})
	}
	if parser.Error() != nil {
		return nil, errors.New("cannot locate Codex config.toml fields")
	}
	return d, nil
}

func (d *codexTOML) value(section string) any {
	return nested(d.root, strings.Split(section, ".")...)
}
func (d *codexTOML) raw(section string) string {
	var out strings.Builder
	for _, span := range d.spans[section] {
		out.WriteString(d.body[span.start:span.end])
	}
	return out.String()
}

func (d *codexTOML) edit(sections []string, selection, padding string) (string, error) {
	replacements := map[int]string{}
	var ranges []textRange
	for _, section := range sections {
		spans := slices.Clone(d.spans[section])
		if len(spans) == 0 {
			return "", fmt.Errorf("cannot safely edit Codex %s in this TOML layout", section)
		}
		if section == codexSelection && selection != "" {
			replacements[spans[0].start] = selection
		}
		if section == codexProvider && padding != "" && strings.HasSuffix(d.body[:spans[0].start], padding) {
			spans[0].start -= len(padding)
		}
		if strings.Contains(section, ".") {
			last := &spans[len(spans)-1]
			if strings.HasPrefix(d.body[last.end:], d.nl) {
				last.end += len(d.nl)
			}
		}
		ranges = append(ranges, spans...)
	}
	cleaned := replaceRanges(d.body, ranges, replacements)
	parsed, err := parseCodexTOML(cleaned)
	if err != nil {
		return "", err
	}
	for _, section := range sections {
		if parsed.value(section) != nil && !(section == codexSelection && selection != "") {
			return "", fmt.Errorf("cannot safely remove Codex %s", section)
		}
	}
	return cleaned, nil
}

func imageToolOwned(v any) bool {
	m := obj(v)
	if nested(m, "env", "KOBASHI_IMAGE_OWNER") == "v1" {
		return true
	}
	// Markerless v2.4.3 entries have exactly four fields. Path separators
	// are interpreted independently of the OS doing the migration.
	cmd := str(m["command"])
	base := cmd[strings.LastIndexAny(cmd, "/\\")+1:]
	switch strings.ToLower(base) {
	case "kobashi", "kobashi.exe", "kobashi-arm64", "kobashi-x64":
	default:
		return false
	}
	args := arr(m["args"])
	timeout := func(v any, n int64) bool { return v == n || v == float64(n) }
	return len(m) == 4 && len(args) == 1 && args[0] == "--image-mcp" && timeout(m["startup_timeout_sec"], 15) && timeout(m["tool_timeout_sec"], 660)
}

func (d *codexTOML) ownedProvider(section string, port int) bool {
	m := obj(d.value(section))
	url := str(m["base_url"])
	if section == legacyProvider {
		return url == "http://127.0.0.1:4141/v1" && (len(m) == 1 || len(m) == 2 && str(m["name"]) != "")
	}
	if len(m) != 4 || m["name"] != "Kobashi" || m["wire_api"] != "responses" || !(m["requires_openai_auth"] == true || m["env_key"] == "OPENAI_API_KEY") {
		return false
	}
	return url == "http://127.0.0.1:18921/v1" || url == fmt.Sprintf("http://127.0.0.1:%d/v1", port)
}

// Some pre-journal releases left client-added provider fields in place. They
// are not ours to delete, but the table can still be reused when every field
// which defines the Kobashi route is exact. Authentication is intentionally
// exclusive: a table declaring both modes is ambiguous and remains foreign.
func (d *codexTOML) reusableExtendedProvider(port int, nativeAuth *bool) bool {
	m := obj(d.value(codexProvider))
	if len(m) <= 4 || m["name"] != "Kobashi" || m["wire_api"] != "responses" {
		return false
	}
	url := str(m["base_url"])
	if url != "http://127.0.0.1:18921/v1" && url != fmt.Sprintf("http://127.0.0.1:%d/v1", port) {
		return false
	}
	native := m["requires_openai_auth"] == true && m["env_key"] == nil
	legacy := m["env_key"] == "OPENAI_API_KEY" && m["requires_openai_auth"] == nil
	if nativeAuth == nil {
		return native != legacy
	}
	return *nativeAuth && native || !*nativeAuth && legacy
}

func (d *codexTOML) reusableExtendedSelection(port int) bool {
	return d.root[codexSelection] == "kobashi" && d.reusableExtendedProvider(port, nil)
}

func sameWithoutExtendedProvider(current, saved *codexTOML) bool {
	if current == nil || saved == nil || saved.value(codexProvider) != nil {
		return false
	}
	without := func(root object) object {
		out := clone(root)
		providers := obj(out["model_providers"])
		delete(providers, "kobashi")
		if len(providers) == 0 {
			delete(out, "model_providers")
		}
		return out
	}
	return reflect.DeepEqual(without(current.root), without(saved.root))
}

func (d *codexTOML) ownedSelection(port int) bool {
	name := str(d.root[codexSelection])
	return (name == "kobashi" || name == "copilot-bridge") && d.ownedProvider("model_providers."+name, port)
}
func managedConfig(source string) bool { return managedConfigAt(source, 18921) }
func managedConfigAt(source string, port int) bool {
	d, err := parseCodexTOML(source)
	return err == nil && (imageToolOwned(d.value(codexImage)) || d.ownedSelection(port) || d.reusableExtendedSelection(port))
}
func markedDefault(key, value string) string { return key + " = " + value + " # Kobashi default" }

// Reconstruct the pre-journal baseline using only evidence in legacy
// formats. An image tool alone says nothing about the user's selection.
func legacyCodexBaseline(source, backup, catalog string, port int) (string, error) {
	d, err := parseCodexTOML(source)
	if err != nil {
		return "", err
	}
	var remove []string
	if imageToolOwned(d.value(codexImage)) {
		remove = append(remove, codexImage)
	}
	for _, section := range []string{codexProvider, legacyProvider} {
		if d.ownedProvider(section, port) {
			remove = append(remove, section)
		}
	}
	var prior, previousTable string
	retainedProvider := d.reusableExtendedSelection(port)
	if d.ownedSelection(port) || retainedProvider {
		remove = append(remove, codexSelection)
		// With no trustworthy pre-injection backup, an extended table is not
		// removable ownership evidence. Restore its original selection too.
		if retainedProvider {
			prior = d.raw(codexSelection)
		}
		if backup != "" {
			saved, err := parseCodexTOML(backup)
			if err != nil {
				if !retainedProvider {
					return "", errors.New("invalid legacy Codex config.toml.bak")
				}
				saved = nil
			}
			if saved != nil && !saved.ownedSelection(port) && !saved.reusableExtendedSelection(port) {
				prior = saved.raw(codexSelection)
				// Old versions displaced a same-named custom provider into .bak.
				// Recover only a standalone table whose complete meaning can be proved.
				if d.ownedProvider(codexProvider, port) && saved.value(codexProvider) != nil && !saved.ownedProvider(codexProvider, port) {
					previousTable = saved.raw(codexProvider)
					standalone, e := parseCodexTOML(previousTable)
					if e != nil || !reflect.DeepEqual(standalone.value(codexProvider), saved.value(codexProvider)) || !strings.HasPrefix(strings.TrimSpace(previousTable), "[") {
						return "", errors.New("cannot safely restore previous Codex provider")
					}
				}
				if prior != "" && !strings.HasSuffix(prior, "\n") {
					prior += d.nl
				}
			}
		}
	}
	defaults := map[string]string{"model_context_window": "1000000", "model_auto_compact_token_limit": "900000"}
	if catalog != "" {
		defaults[codexCatalog] = string(jsonBytes(catalog))
	}
	for key, value := range defaults {
		if strings.TrimSpace(d.raw(key)) == markedDefault(key, value) {
			remove = append(remove, key)
		}
	}
	if len(remove) == 0 {
		return source, nil
	}
	body, err := d.edit(remove, prior, "")
	if err != nil {
		return "", err
	}
	if previousTable != "" {
		if !strings.HasSuffix(body, "\n") {
			body += d.nl
		}
		body += previousTable
		if _, err = parseCodexTOML(body); err != nil {
			return "", err
		}
	}
	return d.bom + body, nil
}

func injectConfig(source string, port int, catalog string) string {
	return injectConfigOptions(source, port, catalog, true, "", nil)
}
func injectConfigOptions(source string, port int, catalog string, nativeAuth bool, imageCommand string, imageArgs []string) string {
	candidate, _, err := prepareCodexTOML(source, "", port, catalog, nativeAuth, imageCommand, imageArgs)
	if err != nil {
		return source
	}
	return candidate
}

func prepareCodexTOML(source, backup string, port int, catalog string, nativeAuth bool, imageCommand string, imageArgs []string) (string, codexConfigJournal, error) {
	var record codexConfigJournal
	original, err := parseCodexTOML(source)
	if err != nil {
		return "", record, err
	}
	retainProvider := original.reusableExtendedProvider(port, &nativeAuth) && original.root[codexSelection] == "kobashi"
	if !retainProvider && original.reusableExtendedProvider(port, &nativeAuth) && backup != "" {
		// After the first clean restore, the old selection may no longer be
		// kobashi. The untouched backup proves this is the exact baseline from
		// which the already-retained table was separated, allowing later toggles
		// without treating an arbitrary inactive same-named table as ours.
		saved, savedErr := parseCodexTOML(backup)
		retainProvider = savedErr == nil && sameWithoutExtendedProvider(original, saved)
	}
	baseline, err := legacyCodexBaseline(source, backup, catalog, port)
	if err != nil {
		return "", record, err
	}
	d, err := parseCodexTOML(baseline)
	if err != nil {
		return "", record, err
	}
	if d.value(codexProvider) != nil && !retainProvider {
		return "", record, errors.New("Codex provider kobashi already belongs to another configuration")
	}
	if retainProvider && !d.reusableExtendedProvider(port, &nativeAuth) {
		return "", record, errors.New("Codex provider kobashi already belongs to another configuration")
	}
	nl := d.nl
	top := `model_provider = "kobashi"` + nl
	if catalog != "" && d.root[codexCatalog] == nil {
		top += markedDefault(codexCatalog, string(jsonBytes(catalog))) + nl
	}
	prefix := top + d.body[:d.firstTable]
	if d.root[codexSelection] != nil {
		if _, ok := d.root[codexSelection].(string); !ok || len(d.spans[codexSelection]) != 1 {
			return "", record, errors.New("Codex model_provider must be a string")
		}
		record.Previous = d.raw(codexSelection)
		span := d.spans[codexSelection][0]
		prefix = d.body[:span.start] + top + d.body[span.end:d.firstTable]
	}
	originalLen := len(prefix)
	if !strings.HasSuffix(prefix, nl) {
		prefix += nl
	}
	if !strings.HasSuffix(prefix, nl+nl) {
		prefix += nl
	}
	record.Padding = prefix[originalLen:]
	auth := `requires_openai_auth = true`
	if !nativeAuth {
		auth = `env_key = "OPENAI_API_KEY"`
	}
	providerBlock := fmt.Sprintf("[model_providers.kobashi]%sname = \"Kobashi\"%sbase_url = \"http://127.0.0.1:%d/v1\"%s%s%swire_api = \"responses\"", nl, nl, port, nl, auth, nl)
	imageBlock := ""
	if imageCommand != "" && d.value(codexImage) == nil {
		args := []string{}
		for _, arg := range imageArgs {
			args = append(args, string(jsonBytes(arg)))
		}
		imageBlock = "[mcp_servers.kobashi_image]" + nl + imageMCPMarker + nl + "command = " + string(jsonBytes(imageCommand)) + nl + "args = [" + strings.Join(args, ", ") + "]" + nl + `env = { KOBASHI_IMAGE_OWNER = "v1" }` + nl + "startup_timeout_sec = 15" + nl + "tool_timeout_sec = 660"
	}
	var candidate string
	if retainProvider {
		record.PreserveProvider = true
		record.Padding = ""
		record.Applied = top
		candidate = d.bom + prefix + d.body[d.firstTable:]
		if imageBlock != "" {
			record.Applied += imageBlock + nl
			candidate = strings.TrimRight(candidate, "\r\n") + nl + nl + imageBlock + nl
		}
	} else {
		block := providerBlock
		if imageBlock != "" {
			block += nl + nl + imageBlock
		}
		record.Applied = top + block + nl
		candidate = d.bom + prefix + block + nl
		if d.firstTable < len(d.body) {
			candidate += nl + d.body[d.firstTable:]
		}
	}
	parsed, err := parseCodexTOML(candidate)
	validProvider := err == nil && parsed.ownedSelection(port)
	if err == nil && retainProvider {
		validProvider = parsed.root[codexSelection] == "kobashi" && parsed.reusableExtendedProvider(port, &nativeAuth)
	}
	if err != nil || !validProvider {
		return "", record, errors.New("Codex config.toml conflicts with the managed provider or image tool")
	}
	return candidate, record, nil
}

func restoreConfig(live, backup, catalog string) string {
	restored, err := legacyCodexBaseline(live, backup, catalog, 18921)
	if err != nil {
		return live
	}
	return restored
}

// Compare each independently owned root key or table against both versions.
// A changed provider or MCP is kept as a complete unit so its remaining
// fields never form a broken configuration.
func restoreCodexTOML(live string, record codexConfigJournal) (string, error) {
	d, err := parseCodexTOML(live)
	if err != nil {
		return live, err
	}
	applied, err := parseCodexTOML(record.Applied)
	validProvider := err == nil && applied.value(codexProvider) != nil
	if record.PreserveProvider {
		validProvider = err == nil && applied.value(codexProvider) == nil
	}
	if err != nil || applied.root[codexSelection] != "kobashi" || !validProvider {
		return live, errors.New("invalid Codex configuration journal")
	}
	previous, err := parseCodexTOML(record.Previous)
	if err != nil || previous.raw(codexSelection) != record.Previous {
		return live, errors.New("invalid Codex previous selection")
	}
	var remove []string
	var prior string
	var conflicts error
	for _, key := range []string{codexSelection, codexCatalog, codexProvider, codexImage} {
		if key == codexProvider && record.PreserveProvider {
			continue
		}
		expected, current := applied.value(key), d.value(key)
		if expected == nil || current == nil || reflect.DeepEqual(current, previous.value(key)) {
			continue
		}
		if !reflect.DeepEqual(current, expected) {
			conflicts = errors.Join(conflicts, fmt.Errorf("Codex %s was changed outside Kobashi and has been preserved", key))
			continue
		}
		if key == codexSelection {
			prior = record.Previous
		}
		remove = append(remove, key)
	}
	if len(remove) == 0 {
		return live, conflicts
	}
	if prior != "" && !strings.HasSuffix(prior, "\n") {
		prior += d.nl
	}
	padding := record.Padding
	if digest(live) != record.AppliedHash {
		// Never join a later user assignment or table to a preceding comment.
		spans := d.spans[codexProvider]
		if len(spans) == 0 || !strings.HasSuffix(d.body[:spans[0].start], d.nl+padding) {
			padding = ""
		}
	}
	cleaned, err := d.edit(remove, prior, padding)
	if err != nil {
		return live, err
	}
	if !strings.HasSuffix(record.Previous, "\n") && prior != "" && strings.HasSuffix(cleaned, prior) {
		cleaned = strings.TrimSuffix(cleaned, d.nl)
	}
	restored := d.bom + cleaned
	return restored, conflicts
}
