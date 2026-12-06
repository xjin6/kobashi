package bridge

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const claudeAliasPrefix = "claude-sonnet-kb-"
const claudeLegacyAliasPrefix = "claude-sonnet-4-6-kb-"

type claudeRoute struct {
	ID, Name, Format, Path, BehavesAs, MaxEffort string
	Model                                        object
	Supports1M                                   bool
}

func copilotTransport(model object) (string, string) {
	v, exists := model["supported_endpoints"]
	if !exists || v == nil {
		return "chat", "/chat/completions"
	}
	paths := stringsOf(v)
	order := []string{"chat", "responses", "messages"}
	id, vendor := strings.ToLower(str(model["id"])), strings.ToLower(str(model["vendor"]))
	if vendor == "anthropic" || strings.HasPrefix(id, "claude-") {
		order = []string{"messages", "chat", "responses"}
	} else if vendor == "openai" || knownOpenAIReasoning(id) || strings.HasPrefix(id, "gpt-") {
		order = []string{"responses", "chat", "messages"}
	}
	for _, format := range order {
		for _, candidate := range map[string][]string{"messages": {"/v1/messages"}, "responses": {"/responses", "/v1/responses"}, "chat": {"/chat/completions", "/v1/chat/completions"}}[format] {
			for _, path := range paths {
				if strings.TrimRight(strings.SplitN(path, "?", 2)[0], "/") == candidate {
					return format, candidate
				}
			}
		}
	}
	return "", ""
}

var claudeRoleID = regexp.MustCompile(`(?i)^claude-(?:sonnet|opus|haiku|fable)-[a-z0-9.-]+$`)
var internalModel = regexp.MustCompile(`(?i)\binternal(?:\s+only)?\b`)
var openAIReasoningID = regexp.MustCompile(`(?i)^(?:gpt-(\d+)|o\d+(?:-|$))`)
var builtInClaudeRole = regexp.MustCompile(`^(?:claude-(?:\d+(?:-\d+)?-)?)?(sonnet|haiku|opus|fable)(?:plan)?(?:-\d+(?:[.\-]\d+)*(?:-1m)?)?$`)

func knownOpenAIReasoning(id string) bool {
	m := openAIReasoningID.FindStringSubmatch(id)
	if m == nil {
		return false
	}
	if m[1] == "" {
		return true
	}
	n, _ := strconv.Atoi(m[1])
	return n >= 5
}
func claudePickerID(model object) string {
	id := str(model["id"])
	if claudeRoleID.MatchString(id) {
		return decimalVersion.ReplaceAllString(id, "$1-$2")
	}
	h := sha256.Sum256([]byte(id))
	return fmt.Sprintf("%s%06d-%06d", claudeAliasPrefix, binary.BigEndian.Uint32(h[:4])%1000000, binary.BigEndian.Uint32(h[4:8])%1000000)
}
func advertisedEfforts(model object) any {
	if v := nested(model, "capabilities", "supports", "reasoning_effort"); v != nil {
		return v
	}
	return nested(model, "capabilities", "reasoning_effort")
}

// Copilot can advertise the total context window and the maximum prompt
// separately. Callers choose which limit they need; missing, fractional or
// malformed values don't mask a valid fallback.
func copilotTokenLimit(model object, allowNumericString bool, fields ...string) int {
	limits := obj(nested(model, "capabilities", "limits"))
	for _, field := range fields {
		if _, quoted := limits[field].(string); quoted && !allowNumericString {
			continue
		}
		n := number(limits[field])
		if n > 0 && n <= (1<<53)-1 && n == math.Trunc(n) {
			return int(n)
		}
	}
	return 0
}
func canonicalClaudeEffort(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "extra_high", "extra-high", "extra high":
		return "xhigh"
	}
	return v
}

var desktopEffortLevels = []string{"low", "medium", "high", "xhigh", "max"}
var wireEffortLevels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

func claudeEffortValues(value any) map[string]string {
	out := map[string]string{}
	for _, v := range stringsOf(value) {
		wire := strings.TrimSpace(v)
		level := canonicalClaudeEffort(wire)
		standard := strings.ToLower(wire) == level
		if level != "" && (out[level] == "" || standard) {
			if standard {
				wire = level
			}
			out[level] = wire
		}
	}
	return out
}
func desktopEffortProfile(model object) (string, string) {
	value := advertisedEfforts(model)
	if arr(value) == nil || strings.EqualFold(str(model["vendor"]), "anthropic") || strings.HasPrefix(strings.TrimPrefix(strings.ToLower(str(model["id"])), "anthropic/"), "claude-") {
		return "", ""
	}
	v := claudeEffortValues(value)
	if v["xhigh"] == "" && v["low"] != "" && v["medium"] != "" && v["high"] != "" && v["max"] != "" {
		return "claude-sonnet-4-6", "max"
	}
	n := 0
	for _, level := range desktopEffortLevels {
		if v[level] == "" {
			break
		}
		n++
	}
	if n == 0 {
		return "", ""
	}
	if n == 1 {
		for _, level := range desktopEffortLevels[1:] {
			if v[level] != "" {
				return "", ""
			}
		}
	}
	// This template matches a 200k window exactly. Its CLI clamps xhigh to
	// high, so it is only suitable when the model doesn't offer xhigh.
	if copilotTokenLimit(model, true, "max_context_window_tokens") == 200000 &&
		v["xhigh"] == "" && !strings.HasSuffix(strings.ToLower(str(model["id"])), "-1m") {
		return "claude-sonnet-4-6", desktopEffortLevels[n-1]
	}
	return "claude-sonnet-5", desktopEffortLevels[n-1]
}
func chooseClaudeEffort(req, model object) string {
	advertised := advertisedEfforts(model)
	if advertised == false || (advertised == nil && !knownOpenAIReasoning(str(model["id"]))) {
		return ""
	}
	if arr(advertised) == nil {
		advertised = []any{"low", "medium", "high"}
	}
	values := claudeEffortValues(advertised)
	wanted := str(nested(req, "output_config", "effort"))
	thinking := obj(req["thinking"])
	if thinking["type"] == "disabled" {
		wanted = "none"
	} else if wanted == "" && thinking["type"] == "adaptive" {
		wanted = "xhigh"
	} else if wanted == "" && thinking["type"] == "enabled" {
		wanted = "high"
		if value, provided := thinking["budget_tokens"]; provided {
			if budget := number(value); budget < 4000 {
				wanted = "low"
			} else if budget < 16000 {
				wanted = "medium"
			}
		}
	}
	wanted = canonicalClaudeEffort(wanted)
	if values[wanted] != "" {
		return values[wanted]
	}
	if wanted == "ultracode" {
		wanted = "xhigh"
	}
	target := -1
	for i, l := range wireEffortLevels {
		if l == wanted {
			target = i
		}
	}
	if target < 0 {
		return ""
	}
	selected := ""
	for i, l := range wireEffortLevels {
		if values[l] != "" {
			if selected == "" || i <= target {
				selected = values[l]
			}
		}
	}
	return selected
}
func buildClaudeRoutes(raw []object) []claudeRoute {
	routes := []claudeRoute{}
	seen := map[string]bool{}
	for _, model := range raw {
		id := str(model["id"])
		if strings.TrimSpace(id) == "" || seen[id] {
			continue
		}
		if nested(model, "capabilities", "type") != "chat" || nested(model, "capabilities", "supports", "tool_calls") != true || nested(model, "capabilities", "supports", "streaming") != true {
			continue
		}
		if model["model_picker_enabled"] == false {
			continue
		}
		if p := str(nested(model, "policy", "state")); p != "" && p != "enabled" {
			continue
		}
		if internalModel.MatchString(id + " " + str(model["name"]) + " " + str(model["description"])) {
			continue
		}
		format, path := copilotTransport(model)
		if path == "" {
			continue
		}
		seen[id] = true
		name := str(model["name"])
		if name == "" {
			name = id
		}
		behaves, maxEffort := desktopEffortProfile(model)
		limit := copilotTokenLimit(model, true, "max_context_window_tokens", "max_prompt_tokens")
		routes = append(routes, claudeRoute{ID: claudePickerID(model), Name: name, Format: format, Path: path, Model: model, BehavesAs: behaves, MaxEffort: maxEffort, Supports1M: limit >= 1000000 || strings.HasSuffix(strings.ToLower(id), "-1m")})
	}
	rank := func(r claudeRoute) int {
		if r.Model["is_chat_default"] == true {
			return 0
		}
		if strings.HasPrefix(str(r.Model["id"]), "claude-sonnet-") {
			return 1
		}
		if len(arr(advertisedEfforts(r.Model))) > 0 {
			return 2
		}
		return 3
	}
	sort.SliceStable(routes, func(i, j int) bool {
		if rank(routes[i]) != rank(routes[j]) {
			return rank(routes[i]) < rank(routes[j])
		}
		return claudeNaturalDescending(str(routes[i].Model["id"]), str(routes[j].Model["id"]))
	})
	return routes
}

// The Desktop list uses descending ID order inside its preference groups.
// Compare number runs numerically without importing Codex's family ranking.
func claudeNaturalDescending(left, right string) bool {
	a, b := strings.ToLower(left), strings.ToLower(right)
	for len(a) > 0 && len(b) > 0 {
		if a[0] >= '0' && a[0] <= '9' && b[0] >= '0' && b[0] <= '9' {
			i, j := 0, 0
			for i < len(a) && a[i] >= '0' && a[i] <= '9' {
				i++
			}
			for j < len(b) && b[j] >= '0' && b[j] <= '9' {
				j++
			}
			x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(x) != len(y) {
				return len(x) > len(y)
			}
			if x != y {
				return x > y
			}
			a, b = a[i:], b[j:]
			continue
		}
		if a[0] != b[0] {
			return a[0] > b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) > len(b)
}
func resolveClaudeRoute(routes []claudeRoute, requested string) *claudeRoute {
	id := strings.ToLower(strings.TrimSpace(requested))
	id = strings.TrimPrefix(id, "anthropic/")
	if strings.HasPrefix(id, claudeLegacyAliasPrefix) {
		id = claudeAliasPrefix + strings.TrimPrefix(id, claudeLegacyAliasPrefix)
	}
	base := strings.TrimSpace(strings.TrimSuffix(id, "[1m]"))
	matches := func(r claudeRoute, s string) bool {
		return strings.ToLower(r.ID) == s || strings.ToLower(str(r.Model["id"])) == s
	}
	if id != base {
		for i, r := range routes {
			if matches(r, base+"-1m") {
				return &routes[i]
			}
		}
	}
	for i, r := range routes {
		if matches(r, base) {
			return &routes[i]
		}
	}
	if strings.HasPrefix(base, claudeAliasPrefix) {
		return nil
	}
	if base == "default" && len(routes) > 0 {
		return &routes[0]
	}
	role := builtInClaudeRole.FindStringSubmatch(base)
	if role == nil {
		return nil
	}
	pattern := regexp.MustCompile(`^claude-(?:[\d.-]+-)?` + role[1] + `(?:-|$)`)
	for i, r := range routes {
		if pattern.MatchString(str(r.Model["id"])) {
			return &routes[i]
		}
	}
	if len(routes) > 0 {
		return &routes[0]
	}
	return nil
}
func listClaudeRouteModels(routes []claudeRoute, desktop bool) object {
	data := []any{}
	var first, last any
	for i, r := range routes {
		if desktop && i >= 200 {
			break
		}
		id := r.ID
		if !desktop {
			if strings.HasPrefix(id, claudeAliasPrefix) {
				id = claudeLegacyAliasPrefix + strings.TrimPrefix(id, claudeAliasPrefix)
			}
			if strings.HasSuffix(strings.ToLower(id), "-1m") {
				id = id[:len(id)-3] + "[1m]"
			}
		}
		m := object{"type": "model", "id": id, "display_name": r.Name, "description": "GitHub Copilot · " + str(r.Model["id"]), "created_at": "2024-01-01T00:00:00Z"}
		if r.Supports1M {
			m["supports1m"] = true
		}
		if desktop {
			m["supports_1m"] = r.Supports1M
			if limit := copilotTokenLimit(r.Model, true, "max_prompt_tokens"); limit > 0 {
				m["max_input_tokens"] = limit
			}
		}
		if first == nil {
			first = id
		}
		last = id
		data = append(data, m)
	}
	return object{"data": data, "has_more": false, "first_id": first, "last_id": last}
}
