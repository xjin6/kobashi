package bridge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const antigravitySearchInstruction = "You are a search engine bot. You will be given a query from a user. Your task is to search the web for relevant information that will help the user. You MUST perform a web search. Do not respond or interact with the user, please respond as if they typed the query into a search bar."

type antigravitySearchPlan struct {
	Query  string
	Native bool
	Search *claudeSearchPlan
}

func antigravityTextContent(value any) (string, error) {
	if text, ok := value.(string); ok {
		return text, nil
	}
	blocks := arr(value)
	if blocks == nil {
		return "", errors.New("Antigravity search expects text content")
	}
	texts := []string{}
	for _, value := range blocks {
		block := obj(value)
		if block["type"] != nil && block["type"] != "text" {
			return "", errors.New("Antigravity search expects text-only content")
		}
		text, ok := block["text"].(string)
		if !ok {
			return "", errors.New("Antigravity search contains malformed text")
		}
		texts = append(texts, text)
	}
	return strings.Join(texts, "\n"), nil
}

func antigravityGenAIQuery(body object) (string, bool, error) {
	tools := arr(body["tools"])
	hosted := false
	for _, value := range tools {
		if _, ok := obj(value)["googleSearch"]; ok {
			hosted = true
			break
		}
	}
	if !hosted {
		return "", false, nil
	}
	if len(tools) != 1 {
		return "", true, errors.New("Antigravity hosted search must be the only server tool")
	}
	tool := obj(tools[0])
	if len(tool) != 1 {
		return "", true, errors.New("Antigravity hosted search contains unsupported tool fields")
	}
	search, ok := tool["googleSearch"]
	if !ok || obj(search) == nil {
		return "", true, errors.New("Antigravity googleSearch configuration must be an object")
	}
	if config, exists := body["generationConfig"]; exists {
		if obj(config) == nil {
			return "", true, errors.New("Antigravity hosted search generationConfig must be an object")
		}
		if count, provided := obj(config)["candidateCount"]; provided && number(count) != 1 {
			return "", true, errors.New("Antigravity hosted search supports one response candidate")
		}
	}
	instruction := obj(body["systemInstruction"])
	system, err := antigravityTextContent(instruction["parts"])
	if err != nil || strings.TrimSpace(system) != antigravitySearchInstruction {
		return "", true, errors.New("Unrecognized Antigravity hosted search instruction")
	}
	contents := arr(body["contents"])
	if len(contents) != 1 || obj(contents[0])["role"] != "user" {
		return "", true, errors.New("Antigravity hosted search expects one user query")
	}
	query, err := antigravityTextContent(obj(contents[0])["parts"])
	if err != nil {
		return "", true, err
	}
	return strings.TrimSpace(query), true, nil
}

func antigravityChatSearchQuery(body object) (string, bool, error) {
	messages := arr(body["messages"])
	if len(messages) == 0 || obj(messages[0])["role"] != "system" {
		return "", false, nil
	}
	system, err := antigravityTextContent(obj(messages[0])["content"])
	if err != nil || strings.TrimSpace(system) != antigravitySearchInstruction {
		return "", false, nil
	}
	if stream, exists := body["stream"]; exists {
		value, ok := stream.(bool)
		if !ok || value {
			return "", true, errors.New("Antigravity search utility stream must be false")
		}
	}
	if tools, exists := body["tools"]; exists {
		if arr(tools) == nil || len(arr(tools)) != 0 {
			return "", true, errors.New("Antigravity search utility tools must be an empty array")
		}
	}
	if len(messages) != 2 || obj(messages[1])["role"] != "user" {
		return "", true, errors.New("Antigravity search utility expects one user query")
	}
	query, err := antigravityTextContent(obj(messages[1])["content"])
	if err != nil {
		return "", true, err
	}
	return strings.TrimSpace(query), true, nil
}

func planAntigravitySearch(body object, route antigravityModel, raw []object, native bool, method string) (*antigravitySearchPlan, error) {
	var query string
	var recognized bool
	var err error
	if native {
		query, recognized, err = antigravityChatSearchQuery(body)
	} else {
		query, recognized, err = antigravityGenAIQuery(body)
		if recognized && method != "generateContent" {
			return nil, errors.New("Antigravity hosted search requires generateContent")
		}
	}
	if err != nil || !recognized {
		return nil, err
	}
	return planAntigravitySearchQuery(query, route, raw, native)
}

func planAntigravitySearchQuery(query string, route antigravityModel, raw []object, native bool) (*antigravitySearchPlan, error) {
	if query == "" {
		return nil, errors.New("Antigravity hosted search query is empty")
	}
	if len(query) > 32768 {
		return nil, errors.New("Antigravity hosted search query is too long")
	}
	catalog := buildClaudeRoutes(raw)
	format, path := copilotTransport(route.Model)
	selected := claudeRoute{ID: route.ID, Name: route.Name, Format: format, Path: path, Model: route.Model}
	for _, candidate := range catalog {
		if candidate.Model["id"] == route.Model["id"] {
			selected = candidate
			break
		}
	}
	routes := claudeSearchRoutes(selected, catalog)
	if len(routes) == 0 {
		return nil, errors.New("This Copilot account has no eligible Responses model for Antigravity Web Search")
	}
	tool := object{"type": "web_search", "name": "web_search", "max_uses": 4}
	search := &claudeSearchPlan{
		Tool:       tool,
		SearchTool: object{"type": "web_search"},
		Query:      query,
		Routes:     routes,
	}
	return &antigravitySearchPlan{Query: query, Native: native, Search: search}, nil
}

func (a *App) fetchAntigravitySearch(ctx context.Context, route claudeRoute, payload object, valid func() bool, retried *bool) (object, error) {
	wire := jsonBytes(payload)
	for {
		bearer, err := a.ensureToken(ctx)
		if err != nil {
			return nil, err
		}
		if !valid() {
			return nil, gatewayFailure(401, "Antigravity bridge session changed")
		}
		response, err := a.request(ctx, "POST", "https://api.githubcopilot.com"+route.Path, wire, grokRequestHeaders(bearer, payload, route.Path))
		if err != nil {
			return nil, err
		}
		data, readErr := readResponse(response, 64<<20)
		if readErr != nil {
			return nil, readErr
		}
		if !valid() {
			return nil, gatewayFailure(401, "Antigravity bridge session changed")
		}
		if response.StatusCode == http.StatusOK {
			result, err := decodeObject(data)
			if err != nil {
				return nil, errors.New("Invalid Copilot Web Search response")
			}
			return result, nil
		}
		if authFailure(response.StatusCode, data) {
			a.invalidateToken(bearer)
			if !*retried {
				*retried = true
				continue
			}
		}
		detail, message := agyErrorDetail(data)
		if message == "" {
			message = fmt.Sprintf("Copilot Web Search returned HTTP %d", response.StatusCode)
		}
		return nil, &gatewayError{
			Status:    response.StatusCode,
			Message:   message,
			Parameter: str(detail["param"]),
			Code:      str(detail["code"]),
		}
	}
}

func antigravitySearchResult(answer object, plan *antigravitySearchPlan, route antigravityModel) (object, error) {
	texts := []string{}
	type source struct{ URL, Title string }
	sources := []source{}
	seen := map[string]bool{}
	for _, value := range arr(answer["content"]) {
		block := obj(value)
		switch block["type"] {
		case "text":
			if text := strings.TrimSpace(str(block["text"])); text != "" {
				texts = append(texts, text)
			}
		case "web_search_tool_result":
			for _, result := range arr(block["content"]) {
				item := obj(result)
				if item["type"] != "web_search_result" {
					continue
				}
				u := searchWebURL(str(item["url"]))
				if u == nil {
					continue
				}
				key := searchSourceKey(u)
				if seen[key] {
					continue
				}
				seen[key] = true
				sources = append(sources, source{URL: key, Title: boundedSearchText(item["title"], 2000)})
			}
		}
	}
	summary := strings.TrimSpace(strings.Join(texts, "\n\n"))
	if len(sources) == 0 {
		return nil, errors.New("Copilot Web Search returned no verified sources")
	}
	// Native Chat has no groundingChunks. Preserve a verified source list
	// independently of the prose when the search action supplied no inline links.
	linked := false
	if plan.Native {
		for _, raw := range linksInSearchText.FindAllString(summary, -1) {
			if verifiedSearchLink(raw, seen) != "" {
				linked = true
				break
			}
		}
	}
	if summary == "" || (plan.Native && !linked) {
		heading := "Search results for: " + plan.Query
		if summary != "" {
			heading = summary + "\n\nSearch results:"
		}
		lines := []string{heading}
		for i, source := range sources {
			title := antigravitySearchTitle(source.Title)
			if title == "" {
				title = "Search result"
			}
			entry := fmt.Sprintf("%d. %s", i+1, title)
			entry += "\nSource: " + source.URL
			lines = append(lines, entry)
		}
		summary = strings.Join(lines, "\n\n")
	}
	usage := obj(answer["usage"])
	input := int64(number(usage["input_tokens"]))
	output := int64(number(usage["output_tokens"]))
	if plan.Native {
		return object{
			"id":      answer["id"],
			"object":  "chat.completion",
			"created": time.Now().Unix(),
			"model":   route.ID,
			"choices": []any{object{
				"index":         0,
				"message":       object{"role": "assistant", "content": summary},
				"finish_reason": "stop",
			}},
			"usage": object{"prompt_tokens": input, "completion_tokens": output, "total_tokens": input + output},
		}, nil
	}
	candidate := object{
		"index":        0,
		"content":      object{"role": "model", "parts": []any{object{"text": summary}}},
		"finishReason": "STOP",
	}
	grounding := object{"webSearchQueries": []any{plan.Query}}
	chunks := []any{}
	for _, source := range sources {
		title := antigravitySearchTitle(source.Title)
		if title == "" {
			title = source.URL
		}
		chunks = append(chunks, object{"web": object{"uri": source.URL, "title": title}})
	}
	if len(chunks) > 0 {
		grounding["groundingChunks"] = chunks
	}
	candidate["groundingMetadata"] = grounding
	result := object{
		"candidates":   []any{candidate},
		"modelVersion": route.ID,
		"usageMetadata": object{
			"promptTokenCount":     input,
			"candidatesTokenCount": output,
			"totalTokenCount":      input + output,
		},
	}
	if id := str(answer["id"]); id != "" {
		result["responseId"] = id
	}
	return result, nil
}

func antigravitySearchTitle(value string) string {
	value = linksInSearchText.ReplaceAllString(value, "")
	value = strings.NewReplacer(
		"\\", " ",
		"[", " ",
		"]", " ",
		"(", " ",
		")", " ",
		"<", " ",
		">", " ",
	).Replace(value)
	return strings.Join(strings.Fields(value), " ")
}

func (a *App) runAntigravitySearch(ctx context.Context, plan *antigravitySearchPlan, route antigravityModel, valid func() bool) (object, error) {
	retried := false
	answer, err := runClaudeSearch(plan.Search, object{"max_tokens": 4096}, func(target claudeRoute, payload object) (object, error) {
		return a.fetchAntigravitySearch(ctx, target, payload, valid, &retried)
	})
	if err != nil {
		return nil, err
	}
	return antigravitySearchResult(answer, plan, route)
}
