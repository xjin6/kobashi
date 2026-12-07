package bridge

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

const antigravityToolNamesField = "__kobashi_antigravity_tool_names"

var copilotToolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type antigravityToolNames struct {
	originalToWire map[string]string
	wireToOriginal map[string]string
}

func newAntigravityToolNames(body object) (antigravityToolNames, error) {
	names := []string{}
	for _, tool := range arr(body["tools"]) {
		for _, declaration := range arr(obj(tool)["functionDeclarations"]) {
			if name := str(obj(declaration)["name"]); name != "" {
				names = append(names, name)
			}
		}
	}
	for _, content := range arr(body["contents"]) {
		for _, part := range arr(obj(content)["parts"]) {
			for _, key := range []string{"functionCall", "functionResponse"} {
				if name := str(nested(part, key, "name")); name != "" {
					names = append(names, name)
				}
			}
		}
	}
	names = append(names, stringsOf(nested(body, "toolConfig", "functionCallingConfig", "allowedFunctionNames"))...)
	return antigravityNameMap(names)
}

func antigravityNameMap(names []string) (antigravityToolNames, error) {
	sort.Strings(names)
	mapping := antigravityToolNames{originalToWire: map[string]string{}, wireToOriginal: map[string]string{}}
	for _, name := range names {
		if !copilotToolName.MatchString(name) {
			continue
		}
		if previous := mapping.wireToOriginal[name]; previous != "" && previous != name {
			return mapping, errors.New("Antigravity tool names collide after Copilot normalization")
		}
		mapping.originalToWire[name], mapping.wireToOriginal[name] = name, name
	}
	for _, name := range names {
		if name == "" || mapping.originalToWire[name] != "" {
			continue
		}
		for attempt := 0; ; attempt++ {
			hash := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", attempt, name)))
			wire := "kobashi_agy_" + hex.EncodeToString(hash[:])[:52]
			if previous := mapping.wireToOriginal[wire]; previous == "" || previous == name {
				mapping.originalToWire[name], mapping.wireToOriginal[wire] = wire, name
				break
			}
		}
	}
	return mapping, nil
}

func (n antigravityToolNames) wire(name string) string {
	if value := n.originalToWire[name]; value != "" {
		return value
	}
	return name
}

func (n antigravityToolNames) original(name string) string {
	if value := n.wireToOriginal[name]; value != "" {
		return value
	}
	return name
}

func (n antigravityToolNames) changed() object {
	out := object{}
	for wire, original := range n.wireToOriginal {
		if wire != original {
			out[wire] = original
		}
	}
	return out
}

func takeAntigravityToolNames(payload object) antigravityToolNames {
	mapping := antigravityToolNames{originalToWire: map[string]string{}, wireToOriginal: map[string]string{}}
	for wire, original := range obj(payload[antigravityToolNamesField]) {
		name := str(original)
		if name != "" {
			mapping.wireToOriginal[wire], mapping.originalToWire[name] = name, wire
		}
	}
	delete(payload, antigravityToolNamesField)
	return mapping
}

// GenAI signatures are bytes on the native wire, so our opaque replay envelope
// is standard base64 as well. Raw tool thought signatures are never rewritten.
func antigravityOpaqueSignature(model, opaque string) string {
	return base64.StdEncoding.EncodeToString(jsonBytes(object{"kobashi": "agy1", "model": model, "opaque": opaque}))
}
func antigravityOpaque(signature, model string) string {
	b, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return ""
	}
	var v object
	if json.Unmarshal(b, &v) != nil || v["kobashi"] != "agy1" || v["model"] != model {
		return ""
	}
	return str(v["opaque"])
}

func antigravitySchema(value any) any { return antigravitySchemaValue(value, false) }

// Copilot's Gemini Chat endpoint rejects a root object without a properties
// map (including Desktop's zero-argument list_plugin_accounts). An empty map
// has the same JSON Schema semantics as an omitted one. Nested open maps,
// additionalProperties, required fields and existing declarations stay intact.
func antigravityRootProperties(function object) bool {
	root := obj(function["parameters"])
	if root["type"] != "object" {
		return false
	}
	if _, present := root["properties"]; present {
		return false
	}
	root["properties"] = object{}
	return true
}

func antigravitySchemaValue(value any, propertyNames bool) any {
	switch v := value.(type) {
	case object:
		out := object{}
		for k, x := range v {
			if !propertyNames && contains([]string{"propertyOrdering", "$schema", "$id", "$anchor", "$comment"}, k) {
				continue
			}
			if !propertyNames && k == "type" {
				if s, ok := x.(string); ok {
					x = strings.ToLower(s)
				}
			}
			childProperties := !propertyNames && contains([]string{"properties", "patternProperties", "$defs", "definitions"}, k)
			out[k] = antigravitySchemaValue(x, childProperties)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = antigravitySchemaValue(x, false)
		}
		return out
	default:
		return value
	}
}

func antigravityImage(part, model object) (object, error) {
	if nested(model, "capabilities", "supports", "vision") != true {
		return nil, errors.New("This Copilot model does not support image input")
	}
	inline := obj(part["inlineData"])
	file := obj(part["fileData"])
	mime := str(inline["mimeType"])
	if mime == "" {
		mime = str(file["mimeType"])
	}
	if !strings.HasPrefix(mime, "image/") {
		return nil, fmt.Errorf("Copilot Antigravity input does not support binary %q; supply extracted text instead", mime)
	}
	if allowed := stringsOf(nested(model, "capabilities", "limits", "vision", "supported_media_types")); len(allowed) > 0 && !contains(allowed, mime) {
		return nil, errors.New("This image format is not supported by the Copilot model")
	}
	address := str(file["fileUri"])
	if inline != nil {
		data := str(inline["data"])
		limit := int(number(nested(model, "capabilities", "limits", "vision", "max_prompt_image_size")))
		if limit <= 0 {
			limit = 20 << 20
		}
		if base64.StdEncoding.DecodedLen(len(data)) > limit+2 {
			return nil, errors.New("Image exceeds the model's input size limit")
		}
		decoded, err := base64.StdEncoding.DecodeString(data)
		if err != nil || len(decoded) == 0 {
			return nil, errors.New("Invalid inline image data")
		}
		if len(decoded) > limit {
			return nil, errors.New("Image exceeds the model's input size limit")
		}
		address = "data:" + mime + ";base64," + data
	} else if !strings.HasPrefix(address, "https://") {
		return nil, errors.New("Google file references cannot be read by Copilot; use inline image bytes")
	}
	return object{"type": "image_url", "image_url": object{"url": address}}, nil
}

func antigravityChatRequest(body object, route antigravityModel, stream bool) (object, error) {
	contents := arr(body["contents"])
	if contents == nil {
		return nil, errors.New("Expected a contents array")
	}
	if str(body["cachedContent"]) != "" {
		return nil, errors.New("Google cached-content references are unavailable through Copilot")
	}
	if instruction, ok := body["systemInstruction"]; ok && (obj(instruction) == nil || arr(obj(instruction)["parts"]) == nil) {
		return nil, errors.New("System instructions must contain a parts array")
	}
	if config, ok := body["generationConfig"]; ok && obj(config) == nil {
		return nil, errors.New("generationConfig must be an object")
	}
	if tools, ok := body["tools"]; ok && arr(tools) == nil {
		return nil, errors.New("tools must be an array")
	}
	toolNames, err := newAntigravityToolNames(body)
	if err != nil {
		return nil, err
	}
	model := route.Model
	messages := []any{}
	system := []string{}
	for _, v := range arr(nested(body, "systemInstruction", "parts")) {
		p := obj(v)
		if _, ok := p["text"].(string); !ok {
			return nil, errors.New("System instructions must contain text")
		}
		system = append(system, str(p["text"]))
	}
	if len(system) > 0 {
		messages = append(messages, object{"role": "system", "content": strings.Join(system, "\n\n")})
	}
	type pendingCall struct {
		id, name string
		done     bool
	}
	pending := []*pendingCall{}
	images := 0
	for ci, cv := range contents {
		c := obj(cv)
		role := str(c["role"])
		if role == "" {
			role = "user"
		}
		if role != "user" && role != "model" {
			return nil, errors.New("Unknown GenAI content role")
		}
		parts := arr(c["parts"])
		if parts == nil {
			return nil, errors.New("Content parts must be an array")
		}
		textParts, calls := []any{}, []any{}
		thoughts := []string{}
		opaque := ""
		for pi, pv := range parts {
			p := obj(pv)
			if value, ok := p["text"].(string); ok {
				if p["thought"] == true {
					thoughts = append(thoughts, value)
					if replay := antigravityOpaque(str(p["thoughtSignature"]), str(model["id"])); replay != "" {
						opaque = replay
					}
				} else {
					textParts = append(textParts, object{"type": "text", "text": value})
				}
				continue
			}
			if p["inlineData"] != nil || p["fileData"] != nil {
				image, err := antigravityImage(p, model)
				if err != nil {
					return nil, err
				}
				textParts = append(textParts, image)
				images++
				continue
			}
			if call := obj(p["functionCall"]); call != nil {
				if role != "model" || str(call["name"]) == "" {
					return nil, errors.New("Invalid function call")
				}
				args := call["args"]
				if args == nil {
					args = object{}
				}
				if obj(args) == nil {
					return nil, errors.New("Function arguments must be an object")
				}
				id := str(call["id"])
				if id == "" {
					id = fmt.Sprintf("call_agy_%d_%d", ci, pi)
				}
				pending = append(pending, &pendingCall{id: id, name: str(call["name"])})
				wire := object{"id": id, "type": "function", "function": object{"name": toolNames.wire(str(call["name"])), "arguments": string(jsonBytes(args))}}
				if sig := str(p["thoughtSignature"]); sig != "" {
					wire["extra_content"] = object{"google": object{"thought_signature": sig}}
				}
				calls = append(calls, wire)
				continue
			}
			if response := obj(p["functionResponse"]); response != nil {
				if role != "user" {
					return nil, errors.New("Function results must use the user role")
				}
				var match *pendingCall
				for _, call := range pending {
					if !call.done && call.name == str(response["name"]) && (str(response["id"]) == "" || call.id == str(response["id"])) {
						match = call
						break
					}
				}
				if match == nil {
					return nil, errors.New("Function result has no matching call")
				}
				match.done = true
				content := str(response["response"])
				if _, ok := response["response"].(string); !ok {
					content = string(jsonBytes(response["response"]))
				}
				messages = append(messages, object{"role": "tool", "tool_call_id": match.id, "content": content})
				for _, rv := range arr(response["parts"]) {
					rp := obj(rv)
					if text, ok := rp["text"].(string); ok {
						textParts = append(textParts, object{"type": "text", "text": text})
						continue
					}
					image, err := antigravityImage(rp, model)
					if err != nil {
						return nil, err
					}
					textParts = append(textParts, image)
					images++
				}
				continue
			}
			return nil, errors.New("Unsupported GenAI content part; it was not discarded")
		}
		if len(textParts) == 0 && len(calls) == 0 && len(thoughts) == 0 && opaque == "" {
			continue
		}
		chatRole := role
		if role == "model" {
			chatRole = "assistant"
		}
		message := object{"role": chatRole, "content": nil}
		if len(textParts) > 0 {
			texts := []string{}
			allText := true
			for _, part := range textParts {
				allText = allText && obj(part)["type"] == "text"
				texts = append(texts, str(obj(part)["text"]))
			}
			if allText {
				message["content"] = strings.Join(texts, "\n")
			} else {
				message["content"] = textParts
			}
		}
		if len(calls) > 0 {
			message["tool_calls"] = calls
		}
		if len(thoughts) > 0 {
			message["reasoning_content"] = strings.Join(thoughts, "\n")
		}
		if opaque != "" {
			message["reasoning_opaque"] = opaque
		}
		messages = append(messages, message)
	}
	if limit := int(number(nested(model, "capabilities", "limits", "vision", "max_prompt_images"))); limit > 0 && images > limit {
		return nil, errors.New("Too many input images for this model")
	}
	out := object{"model": model["id"], "messages": messages, "stream": stream}
	if stream {
		out["stream_options"] = object{"include_usage": true}
	}
	config := obj(body["generationConfig"])
	if n, ok := config["candidateCount"]; ok && number(n) != 1 {
		return nil, errors.New("Copilot Antigravity supports one response candidate")
	}
	for from, to := range map[string]string{"temperature": "temperature", "topP": "top_p", "stopSequences": "stop", "seed": "seed"} {
		if v, ok := config[from]; ok {
			out[to] = v
		}
	}
	budget := number(config["maxOutputTokens"])
	if budget <= 0 {
		budget = float64(route.Output)
	}
	if budget != float64(int64(budget)) || budget > float64(route.Output) {
		return nil, errors.New("Output budget exceeds the Copilot model limit")
	}
	out["max_tokens"] = int64(budget)
	effort := route.Effort
	if effort == "" {
		effort = strings.ToLower(str(nested(config, "thinkingConfig", "thinkingLevel")))
	}
	if effort != "" {
		if !contains(stringsOf(advertisedEfforts(model)), effort) {
			return nil, errors.New("Unsupported reasoning level for this model")
		}
		out["reasoning_effort"] = effort
	}
	if config["responseMimeType"] == "application/json" {
		schema := config["responseJsonSchema"]
		if schema == nil {
			schema = config["responseSchema"]
		}
		if schema == nil {
			out["response_format"] = object{"type": "json_object"}
		} else {
			out["response_format"] = object{"type": "json_schema", "json_schema": object{"name": "antigravity_response", "schema": antigravitySchema(schema)}}
		}
	}
	tools := []any{}
	allowed := stringsOf(nested(body, "toolConfig", "functionCallingConfig", "allowedFunctionNames"))
	for _, tv := range arr(body["tools"]) {
		t := obj(tv)
		for k := range t {
			if k != "functionDeclarations" {
				return nil, fmt.Errorf("Hosted Gemini tool %q is unavailable through Copilot Chat; use Antigravity's client tools", k)
			}
		}
		for _, fv := range arr(t["functionDeclarations"]) {
			fn := obj(fv)
			name := str(fn["name"])
			if name == "" {
				return nil, errors.New("Function declaration needs a name")
			}
			if len(allowed) > 0 && !contains(allowed, name) {
				continue
			}
			schema := fn["parametersJsonSchema"]
			if schema == nil {
				schema = fn["parameters"]
			}
			if schema == nil {
				schema = object{"type": "object", "properties": object{}}
			}
			declaration := object{"name": toolNames.wire(name), "description": str(fn["description"]), "parameters": antigravitySchema(schema)}
			antigravityRootProperties(declaration)
			tools = append(tools, object{"type": "function", "function": declaration})
		}
	}
	mode := strings.ToUpper(str(nested(body, "toolConfig", "functionCallingConfig", "mode")))
	if mode != "" && !contains([]string{"AUTO", "ANY", "NONE"}, mode) {
		return nil, errors.New("Unsupported function-calling mode")
	}
	if len(allowed) > 0 && len(tools) == 0 {
		return nil, errors.New("No declared tools match allowedFunctionNames")
	}
	if mode == "ANY" && len(tools) == 0 {
		return nil, errors.New("ANY function-calling mode requires declared tools")
	}
	if len(tools) > 0 {
		out["tools"] = tools
		out["parallel_tool_calls"] = nested(model, "capabilities", "supports", "parallel_tool_calls") == true
		out["tool_choice"] = map[string]string{"": "auto", "AUTO": "auto", "ANY": "required", "NONE": "none"}[mode]
		if mode == "ANY" && len(tools) == 1 {
			out["tool_choice"] = object{"type": "function", "function": object{"name": nested(tools[0], "function", "name")}}
		}
	}
	if changed := toolNames.changed(); len(changed) > 0 {
		out[antigravityToolNamesField] = changed
	}
	return out, nil
}
