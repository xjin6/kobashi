package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

type claudeSearchPlan struct {
	Tool, SearchTool object
	Query            string
	Routes           []claudeRoute
	ResultsOnly      bool
}

func asResponsesRoute(route claudeRoute) *claudeRoute {
	if route.Format == "responses" {
		return &route
	}
	for _, p := range stringsOf(route.Model["supported_endpoints"]) {
		p = strings.TrimSuffix(p, "/")
		if p == "/responses" || p == "/v1/responses" {
			route.Format = "responses"
			route.Path = p
			return &route
		}
	}
	return nil
}
func claudeSearchRoutes(selected claudeRoute, catalog []claudeRoute) []claudeRoute {
	routes := []claudeRoute{}
	primary := asResponsesRoute(selected)
	if primary != nil {
		routes = append(routes, *primary)
	}
	alternatives := []claudeRoute{}
	for _, r := range catalog {
		if primary != nil && r.Model["id"] == primary.Model["id"] {
			continue
		}
		if r := asResponsesRoute(r); r != nil {
			alternatives = append(alternatives, *r)
		}
	}
	if len(alternatives) > 0 {
		helper := alternatives[0]
		for _, r := range alternatives {
			if strings.EqualFold(str(r.Model["vendor"]), "openai") {
				helper = r
				break
			}
		}
		for _, r := range alternatives {
			if r.Model["id"] == "gpt-5.6-sol" {
				helper = r
				break
			}
		}
		routes = append(routes, helper)
	}
	return routes
}
func searchDomainHosts(value any, allow bool) ([]string, error) {
	if value == nil {
		return []string{}, nil
	}
	items := arr(value)
	if items == nil {
		return nil, errors.New("WebSearch domain filters must be arrays")
	}
	hosts := []string{}
	for _, v := range items {
		pattern, ok := v.(string)
		if !ok || pattern == "" || regexp.MustCompile(`[\s?#@\\]`).MatchString(pattern) || strings.Contains(pattern, "://") {
			return nil, errors.New("Invalid WebSearch domain filter")
		}
		parts := strings.Split(pattern, "/")
		host := parts[0]
		if host == "" || strings.Contains(host, "*") {
			return nil, errors.New("Expected a domain name in the WebSearch filter")
		}
		u, e := url.Parse("https://" + host)
		if e != nil || u.Hostname() == "" {
			return nil, errors.New("Invalid WebSearch domain name")
		}
		if allow || strings.Trim(strings.Join(parts[1:], ""), " ") == "" {
			if !contains(hosts, u.Hostname()) {
				hosts = append(hosts, u.Hostname())
			}
		}
	}
	return hosts, nil
}
func planClaudeSearch(body object, selected claudeRoute, catalog []claudeRoute, headers http.Header) (*claudeSearchPlan, error) {
	tools := arr(body["tools"])
	if len(tools) != 1 {
		return nil, nil
	}
	tool := obj(tools[0])
	typ := str(tool["type"])
	choice := obj(body["tool_choice"])
	if !(typ == "web_search" || strings.HasPrefix(typ, "web_search_")) || choice["type"] == "none" {
		return nil, nil
	}
	if choice["type"] == "tool" && choice["name"] != tool["name"] {
		return nil, nil
	}
	messages := arr(body["messages"])
	if str(tool["name"]) == "" || len(messages) != 1 || obj(messages[0])["role"] != "user" {
		return nil, nil
	}
	content := obj(messages[0])["content"]
	query := str(content)
	if blocks := arr(content); blocks != nil {
		texts := []string{}
		for _, v := range blocks {
			b := obj(v)
			if b["type"] != "text" {
				return nil, errors.New("Expected a text query for the hosted WebSearch tool")
			}
			texts = append(texts, str(b["text"]))
		}
		query = strings.Join(texts, "\n")
	}
	query = strings.TrimSpace(regexp.MustCompile(`(?i)^Perform a web search for the query:\s*`).ReplaceAllString(query, ""))
	if query == "" {
		return nil, errors.New("Expected a text query for the hosted WebSearch tool")
	}
	// The newer tools default to code execution for dynamic filtering. Only
	// their explicit direct mode has the same contract as basic web search.
	dynamicDefault := typ == "web_search_20260209" || typ == "web_search_20260318"
	if typ != "web_search" && typ != "web_search_20250305" && !dynamicDefault {
		return nil, fmt.Errorf("Unsupported hosted WebSearch tool version: %s", typ)
	}
	if value := tool["allowed_callers"]; dynamicDefault || value != nil {
		if v := arr(value); len(v) != 1 || v[0] != "direct" {
			return nil, errors.New("Direct WebSearch requires allowed_callers set to [\"direct\"]")
		}
	}
	// response_inclusion affects results nested in code execution only.
	// For direct calls both documented modes return the full result.
	if v := tool["response_inclusion"]; v != nil && (typ != "web_search_20260318" || (v != "full" && v != "excluded")) {
		return nil, errors.New("Unsupported WebSearch response_inclusion on this Copilot route")
	}
	if v := tool["search_profile"]; v != nil && v != "fast" {
		return nil, errors.New("Unsupported WebSearch search_profile on this Copilot route")
	}
	if v := tool["max_uses"]; v != nil {
		n := number(v)
		if n <= 0 || n != float64(int64(n)) {
			return nil, errors.New("WebSearch max_uses must be a positive integer")
		}
	}
	allowed, e := searchDomainHosts(tool["allowed_domains"], true)
	if e != nil {
		return nil, e
	}
	blocked, e := searchDomainHosts(tool["blocked_domains"], false)
	if e != nil {
		return nil, e
	}
	if len(arr(tool["allowed_domains"])) > 0 && len(arr(tool["blocked_domains"])) > 0 {
		return nil, errors.New("Use either allowed_domains or blocked_domains for WebSearch")
	}
	search := object{"type": "web_search"}
	if tool["search_profile"] == "fast" {
		search["search_context_size"] = "low"
	}
	if len(allowed) > 0 {
		search["filters"] = object{"allowed_domains": allowed}
	}
	if len(blocked) > 0 {
		search["filters"] = object{"blocked_domains": blocked}
	}
	if tool["user_location"] != nil {
		search["user_location"] = tool["user_location"]
	}
	routes := claudeSearchRoutes(selected, catalog)
	if len(routes) == 0 {
		return nil, errors.New("This Copilot account has no eligible Responses model for hosted WebSearch")
	}
	resultsOnly := false
	for _, v := range strings.Split(strings.Join(headers.Values("anthropic-beta"), ","), ",") {
		resultsOnly = resultsOnly || strings.HasPrefix(strings.TrimSpace(v), "web-search-results-only-")
	}
	return &claudeSearchPlan{Tool: tool, SearchTool: search, Query: query, Routes: routes, ResultsOnly: resultsOnly}, nil
}
func claudeSearchPayload(plan *claudeSearchPlan, model object, maxTokens any) object {
	n := number(maxTokens)
	if n <= 0 || n != float64(int64(n)) {
		n = 1024
	}
	n = max(16, n)
	if limit := number(nested(model, "capabilities", "limits", "max_output_tokens")); limit > 0 {
		n = min(n, limit)
	}
	out := object{"model": model["id"], "stream": false, "store": false, "instructions": "Use web search once for the user's query, then give a brief summary with cited sources.", "input": []any{object{"role": "user", "content": plan.Query}}, "tools": []any{plan.SearchTool}, "tool_choice": object{"type": "web_search"}, "include": []any{"web_search_call.action.sources"}, "max_output_tokens": n}
	if number(plan.Tool["max_uses"]) > 0 {
		out["max_tool_calls"] = plan.Tool["max_uses"]
	}
	return out
}
func modelLacksClaudeSearch(err error) bool {
	var g *gatewayError
	if !errors.As(err, &g) {
		return false
	}
	if g.Code == "NO_WEB_SEARCH_CALL" {
		return true
	}
	if g.Status != 400 && g.Status != 422 {
		return false
	}
	message := g.Message
	if !regexp.MustCompile(`(?i)\bweb[_ -]?search\b`).MatchString(message) || regexp.MustCompile(`(?i)allowed_domains|blocked_domains|filters?|user_location|context_size|max_tool_calls|max_uses|policy|organi[sz]ation|permission|quota|billing`).MatchString(message) {
		return false
	}
	if g.Parameter != "" && !regexp.MustCompile(`^(?:tools(?:\[\d+\]|\.\d+)?(?:\.type)?|tool_choice(?:\.type)?)$`).MatchString(g.Parameter) {
		return false
	}
	return regexp.MustCompile(`(?i)not supported|does not support|unsupported|not available (?:for|on|with) this model|not a supported tool`).MatchString(message) || (g.Parameter != "" && regexp.MustCompile(`(?i)supported values (?:are|include)`).MatchString(message))
}
func runClaudeSearch(plan *claudeSearchPlan, body object, fetch func(claudeRoute, object) (object, error)) (object, error) {
	for i, route := range plan.Routes {
		reply, err := fetch(route, claudeSearchPayload(plan, route.Model, body["max_tokens"]))
		var blocks []any
		if err == nil {
			blocks, err = claudeSearchBlocks(reply, plan)
		}
		if err == nil {
			usage := messageUsage(obj(reply["usage"]), 0)
			count := 0
			for _, b := range blocks {
				if obj(b)["type"] == "server_tool_use" {
					count++
				}
			}
			usage["server_tool_use"] = object{"web_search_requests": count}
			out := claudeMessage(str(reply["id"]), str(body["model"]), usage)
			out["content"] = blocks
			out["stop_reason"] = "end_turn"
			if reply["status"] == "incomplete" {
				out["stop_reason"] = "max_tokens"
			}
			return out, nil
		}
		if i+1 == len(plan.Routes) || !modelLacksClaudeSearch(err) {
			return nil, err
		}
	}
	return nil, errors.New("No search route")
}
func writeClaudeSearchEvents(w io.Writer, message object) error {
	send := func(typ string, fields object) error {
		fields["type"] = typ
		_, e := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, jsonBytes(fields))
		return e
	}
	initial := clone(message)
	initial["content"] = []any{}
	initial["stop_reason"] = nil
	obj(initial["usage"])["output_tokens"] = 0
	if e := send("message_start", object{"message": initial}); e != nil {
		return e
	}
	for i, v := range arr(message["content"]) {
		b := obj(v)
		start := clone(b)
		var delta object
		switch b["type"] {
		case "server_tool_use":
			start["input"] = object{}
			delta = object{"type": "input_json_delta", "partial_json": string(jsonBytes(b["input"]))}
		case "text":
			start = object{"type": "text", "text": ""}
			delta = object{"type": "text_delta", "text": b["text"]}
		}
		if e := send("content_block_start", object{"index": i, "content_block": start}); e != nil {
			return e
		}
		if delta != nil {
			if e := send("content_block_delta", object{"index": i, "delta": delta}); e != nil {
				return e
			}
		}
		if e := send("content_block_stop", object{"index": i}); e != nil {
			return e
		}
	}
	if e := send("message_delta", object{"delta": object{"stop_reason": message["stop_reason"], "stop_sequence": nil}, "usage": message["usage"]}); e != nil {
		return e
	}
	return send("message_stop", object{})
}

func searchWebURL(raw string) *url.URL {
	if len(raw) > 8192 || !regexp.MustCompile(`(?i)^https?://`).MatchString(raw) || regexp.MustCompile(`[\s<>\\]`).MatchString(raw) {
		return nil
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil {
		return nil
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 {
			return nil
		}
		port = strconv.Itoa(n)
	}
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	u.Host = host
	// WHATWG URL, used by the established gateway, resolves literal and
	// percent-encoded dot segments before applying a requested path filter.
	// Do not decode escaped slashes: %2F is data within one path component.
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	segments := strings.Split(path, "/")
	clean := []string{}
	for i, segment := range segments {
		dots := strings.ReplaceAll(strings.ToLower(segment), "%2e", ".")
		switch dots {
		case ".":
			if i == len(segments)-1 {
				clean = append(clean, "")
			}
		case "..":
			if len(clean) > 1 {
				clean = clean[:len(clean)-1]
			}
			if i == len(segments)-1 {
				clean = append(clean, "")
			}
		default:
			clean = append(clean, segment)
		}
	}
	normalized := strings.Join(clean, "/")
	if normalized == "" {
		normalized = "/"
	}
	decoded, err := url.PathUnescape(normalized)
	if err != nil {
		return nil
	}
	u.Path = decoded
	u.RawPath = normalized
	return u
}
func matchesSearchDomain(u *url.URL, pattern string) bool {
	if u == nil {
		return false
	}
	parts := strings.Split(pattern, "/")
	host := parts[0]
	if host == "" || regexp.MustCompile(`[*?#@\\\s]`).MatchString(host) || strings.Contains(pattern, "://") {
		return false
	}
	rule := searchWebURL("https://" + host)
	if rule == nil {
		return false
	}
	hostname := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	domain := strings.TrimSuffix(strings.ToLower(rule.Hostname()), ".")
	if hostname != domain && !strings.HasSuffix(hostname, "."+domain) {
		return false
	}
	if rule.Port() != "" && rule.Port() != u.Port() {
		return false
	}
	pieces := strings.Split("/"+strings.Join(parts[1:], "/"), "*")
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, pieces[0]) {
		return false
	}
	pos := len(pieces[0])
	for _, p := range pieces[1:] {
		found := strings.Index(path[pos:], p)
		if found < 0 {
			return false
		}
		pos += found + len(p)
	}
	return true
}
func searchSourceKey(u *url.URL) string {
	copy := *u
	parts := []string{}
	for _, p := range strings.Split(u.RawQuery, "&") {
		key := strings.SplitN(p, "=", 2)[0]
		decoded, _ := url.QueryUnescape(key)
		if p != "" && !strings.HasPrefix(strings.ToLower(decoded), "utm_") {
			parts = append(parts, p)
		}
	}
	copy.RawQuery = strings.Join(parts, "&")
	copy.Host = strings.ToLower(copy.Host)
	if copy.Path == "" {
		copy.Path = "/"
	}
	return copy.String()
}
func boundedSearchText(value any, limit int) string {
	s := strings.TrimSpace(str(value))
	u := utf16.Encode([]rune(s))
	if len(u) > limit {
		u = u[:limit]
		if len(u) > 0 && u[len(u)-1] >= 0xd800 && u[len(u)-1] <= 0xdbff {
			u = u[:len(u)-1]
		}
	}
	return strings.TrimSpace(string(utf16.Decode(u)))
}

type searchHit struct {
	Key, URL, Title, Snippet string
	Age                      any
	Cited                    bool
}
type searchHits struct {
	ordered []*searchHit
	byKey   map[string]*searchHit
}

func newSearchHits() *searchHits { return &searchHits{byKey: map[string]*searchHit{}} }
func (s *searchHits) merge(hit *searchHit) {
	if old := s.byKey[hit.Key]; old != nil {
		if hit.Title != "" && (old.Title == "" || hit.Cited) {
			old.Title = hit.Title
		}
		if old.Snippet == "" {
			old.Snippet = hit.Snippet
		}
		if old.Age == nil {
			old.Age = hit.Age
		}
		old.Cited = old.Cited || hit.Cited
		return
	}
	copy := *hit
	s.byKey[hit.Key] = &copy
	s.ordered = append(s.ordered, &copy)
}

type searchCall struct {
	Index int
	ID    string
	Input object
	Hits  *searchHits
	Error string
}
type searchText struct {
	Index     int
	Part      object
	Citations *searchHits
}

func searchCallID(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("Copilot web search call is missing its ID")
	}
	if regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`).MatchString(raw) {
		return raw, nil
	}
	h := sha256.Sum256([]byte(raw))
	return "srvtoolu_" + hex.EncodeToString(h[:16]), nil
}
func searchErrorCode(item object) string {
	failure := strings.ToLower(str(nested(item, "error", "code")) + " " + str(nested(item, "error", "type")) + " " + str(nested(item, "error", "message")) + " " + str(item["error"]))
	for _, r := range [][2]string{{`max.uses|max.tool.calls`, "max_uses_exceeded"}, {`rate.limit|too.many.requests`, "too_many_requests"}, {`query.too.long`, "query_too_long"}, {`request.too.large`, "request_too_large"}, {`invalid`, "invalid_tool_input"}} {
		if regexp.MustCompile(r[0]).MatchString(failure) {
			return r[1]
		}
	}
	return "unavailable"
}

var linksInSearchText = regexp.MustCompile("(?i)\\b(?:[a-z][a-z0-9+.-]*://|www\\.)[^\\s<>\"'`]+")

func verifiedSearchLink(raw string, evidence map[string]bool) string {
	if strings.HasPrefix(strings.ToLower(raw), "www.") {
		raw = "https://" + raw
	}
	if strings.Count(raw, "://") > 1 {
		return ""
	}
	clean := strings.TrimRight(raw, ")]},:;.?!*_")
	for _, value := range []string{raw, clean} {
		u := searchWebURL(value)
		if u != nil {
			key := searchSourceKey(u)
			if evidence[key] {
				return key
			}
		}
	}
	return ""
}
func citedSearchText(part object, citations *searchHits, evidence map[string]bool) string {
	text := str(part["text"])
	if strings.TrimSpace(text) == "" {
		return ""
	}
	for _, match := range regexp.MustCompile(`\]\(\s*<?([^\s)>]+)`).FindAllStringSubmatch(text, -1) {
		if !regexp.MustCompile(`(?i)^https?://`).MatchString(match[1]) {
			return ""
		}
	}
	linked := map[string]bool{}
	for _, raw := range linksInSearchText.FindAllString(text, -1) {
		key := verifiedSearchLink(raw, evidence)
		if key == "" {
			return ""
		}
		linked[key] = true
	}
	missing := []string{}
	for _, hit := range citations.ordered {
		if linked[hit.Key] {
			continue
		}
		label := hit.Title
		if label == "" {
			label = hit.URL
		}
		label = strings.Join(strings.Fields(label), " ")
		label = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(label)
		missing = append(missing, "["+label+"](<"+hit.URL+">)")
	}
	if len(missing) > 0 {
		text += "\n\nSources: " + strings.Join(missing, ", ")
	}
	return text
}
func claudeSearchBlocks(body object, plan *claudeSearchPlan) ([]any, error) {
	truncated := body["status"] == "incomplete" && nested(body, "incomplete_details", "reason") == "max_output_tokens"
	if (body["status"] != "completed" && !truncated) || body["error"] != nil {
		return nil, upstreamClaudeError(body, "Copilot web search did not complete")
	}
	output := arr(body["output"])
	if output == nil {
		return nil, errors.New("Copilot web search response is missing its output")
	}
	calls := []*searchCall{}
	texts := []searchText{}
	ids := map[string]bool{}
	allowed, blocked := stringsOf(plan.Tool["allowed_domains"]), stringsOf(plan.Tool["blocked_domains"])
	restricted := len(allowed) > 0 || len(blocked) > 0
	filtered := false
	permitted := func(u *url.URL) bool {
		if u == nil {
			return false
		}
		ok := len(allowed) == 0
		for _, rule := range allowed {
			ok = ok || matchesSearchDomain(u, rule)
		}
		for _, rule := range blocked {
			if matchesSearchDomain(u, rule) {
				return false
			}
		}
		return ok
	}
	addSource := func(hits *searchHits, source object, cited bool) {
		u := searchWebURL(str(source["url"]))
		if !permitted(u) {
			filtered = true
			return
		}
		var age any
		if s, ok := source["page_age"].(string); ok {
			age = s
		}
		hits.merge(&searchHit{Key: searchSourceKey(u), URL: str(source["url"]), Cited: cited, Title: boundedSearchText(source["title"], 2000), Snippet: boundedSearchText(source["snippet"], 2000), Age: age})
	}
	for index, v := range output {
		item := obj(v)
		typ := str(item["type"])
		if typ == "" {
			return nil, errors.New("Copilot web search returned a malformed output item")
		}
		if typ == "web_search_call" {
			if truncated && (item["status"] != "completed" || item["error"] != nil) {
				continue
			}
			id, e := searchCallID(str(item["id"]))
			if e != nil {
				return nil, e
			}
			if ids[id] {
				return nil, errors.New("Copilot returned duplicate web search call IDs")
			}
			ids[id] = true
			action := obj(item["action"])
			input := object{}
			if action["type"] == "open_page" || action["type"] == "find_in_page" {
				if permitted(searchWebURL(str(action["url"]))) {
					input["url"] = action["url"]
					if pattern, ok := action["pattern"].(string); ok {
						all := true
						for _, link := range linksInSearchText.FindAllString(pattern, -1) {
							all = all && permitted(searchWebURL(link))
						}
						if all {
							input["pattern"] = pattern
						}
					}
				}
			} else {
				q := str(action["query"])
				if strings.TrimSpace(q) == "" {
					for _, query := range stringsOf(action["queries"]) {
						if strings.TrimSpace(query) != "" {
							q = query
							break
						}
					}
				}
				if strings.TrimSpace(q) == "" {
					q = plan.Query
				}
				if strings.TrimSpace(q) != "" {
					input["query"] = q
				}
			}
			call := &searchCall{Index: index, ID: id, Input: input, Hits: newSearchHits()}
			calls = append(calls, call)
			if restricted && str(action["url"]) != "" && !permitted(searchWebURL(str(action["url"]))) {
				filtered = true
			}
			if n := number(plan.Tool["max_uses"]); n > 0 && float64(len(calls)) > n {
				call.Error = "max_uses_exceeded"
				break
			}
			if item["status"] != "completed" || item["error"] != nil {
				call.Error = searchErrorCode(item)
				continue
			}
			if !contains([]string{"search", "open_page", "find_in_page"}, str(action["type"])) {
				return nil, errors.New("Copilot returned a completed web search without a recognized action")
			}
			if action["sources"] != nil && arr(action["sources"]) == nil {
				return nil, errors.New("Copilot web search returned a malformed source list")
			}
			for _, source := range arr(action["sources"]) {
				addSource(call.Hits, obj(source), false)
			}
		} else if typ == "message" {
			if truncated {
				continue
			}
			if arr(item["content"]) == nil {
				return nil, errors.New("Copilot web search returned malformed message content")
			}
			for _, p := range arr(item["content"]) {
				part := obj(p)
				if str(part["type"]) == "" {
					return nil, errors.New("Copilot web search returned a malformed message part")
				}
				if part["type"] == "refusal" {
					return nil, errors.New("Copilot declined the web search: " + str(part["refusal"]))
				}
				if part["type"] != "output_text" {
					continue
				}
				if _, ok := part["text"].(string); !ok {
					return nil, errors.New("Copilot web search returned malformed answer text")
				}
				if part["annotations"] != nil && arr(part["annotations"]) == nil {
					return nil, errors.New("Copilot web search returned malformed annotations")
				}
				citations := newSearchHits()
				for _, v := range arr(part["annotations"]) {
					a := obj(v)
					if a["type"] == "url_citation" {
						addSource(citations, a, true)
					}
				}
				texts = append(texts, searchText{Index: index, Part: part, Citations: citations})
			}
		}
	}
	completed := []*searchCall{}
	withHits := false
	anyError := false
	for _, c := range calls {
		if c.Error == "" {
			completed = append(completed, c)
			withHits = withHits || len(c.Hits.ordered) > 0
		} else {
			anyError = true
		}
	}
	if truncated && !withHits {
		return nil, errors.New("Copilot web search reached max_output_tokens before returning any confirmed results")
	}
	if len(calls) == 0 {
		return nil, &gatewayError{Status: 502, Code: "NO_WEB_SEARCH_CALL", Message: "Copilot did not return a hosted web_search_call"}
	}
	for _, text := range texts {
		for _, hit := range text.Citations.ordered {
			matching := []*searchCall{}
			for _, c := range completed {
				if c.Hits.byKey[hit.Key] != nil {
					matching = append(matching, c)
				}
			}
			if len(matching) == 0 && len(completed) == 1 {
				matching = completed
			}
			for _, c := range matching {
				c.Hits.merge(hit)
			}
		}
	}
	type orderedBlocks struct {
		index  int
		blocks []any
	}
	ordered := []orderedBlocks{}
	for _, c := range calls {
		if truncated && (c.Error != "" || len(c.Hits.ordered) == 0) {
			continue
		}
		hits := append([]*searchHit{}, c.Hits.ordered...)
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].Cited && !hits[j].Cited })
		if len(hits) > 10 {
			hits = hits[:10]
		}
		result := []any{}
		for _, hit := range hits {
			title := hit.Title
			if title == "" {
				title = boundedSearchText(hit.URL, 2000)
			}
			encrypted := ""
			if plan.ResultsOnly {
				encrypted = hit.Snippet
			}
			result = append(result, object{"type": "web_search_result", "url": hit.URL, "title": title, "encrypted_content": encrypted, "page_age": hit.Age})
		}
		var content any = result
		if c.Error != "" {
			content = object{"type": "web_search_tool_result_error", "error_code": c.Error}
		}
		name := str(plan.Tool["name"])
		if name == "" {
			name = "web_search"
		}
		ordered = append(ordered, orderedBlocks{c.Index, []any{object{"type": "server_tool_use", "id": c.ID, "name": name, "input": c.Input}, object{"type": "web_search_tool_result", "tool_use_id": c.ID, "content": content}}})
	}
	if !truncated && !plan.ResultsOnly && len(completed) > 0 && !anyError && !(restricted && filtered) {
		evidence := map[string]bool{}
		for _, c := range completed {
			for key := range c.Hits.byKey {
				evidence[key] = true
			}
		}
		for _, text := range texts {
			for key := range text.Citations.byKey {
				evidence[key] = true
			}
		}
		if len(evidence) > 0 {
			for _, text := range texts {
				if content := citedSearchText(text.Part, text.Citations, evidence); content != "" {
					ordered = append(ordered, orderedBlocks{text.Index, []any{object{"type": "text", "text": content}}})
				}
			}
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].index < ordered[j].index })
	blocks := []any{}
	for _, item := range ordered {
		blocks = append(blocks, item.blocks...)
	}
	return blocks, nil
}
