package bridge

import "strings"

// Fast endpoints are independently discovered and verified. A base model may
// use its sibling only when the sibling preserves every advertised capacity.
func fastBaseID(id string) string {
	if strings.HasSuffix(id, "-fast") && !strings.HasSuffix(id, "-fast-fast") {
		return strings.TrimSuffix(id, "-fast")
	}
	return ""
}
func supportsBaseCapabilities(base, fast object) bool {
	available := efforts(fast)
	for _, effort := range efforts(base) {
		if !contains(available, effort) {
			return false
		}
	}
	for _, key := range []string{"max_context_window_tokens", "max_prompt_tokens", "max_output_tokens"} {
		if required := number(nested(base, "capabilities", "limits", key)); required > 0 && number(nested(fast, "capabilities", "limits", key)) < required {
			return false
		}
	}
	for _, key := range []string{"vision", "parallel_tool_calls", "structured_outputs"} {
		if nested(base, "capabilities", "supports", key) == true && nested(fast, "capabilities", "supports", key) != true {
			return false
		}
	}
	return true
}
func findFastModel(id string, models []object) object {
	if id == "" || strings.HasSuffix(id, "-fast-fast") {
		return nil
	}
	baseID := fastBaseID(id)
	if baseID == "" {
		baseID = id
	}
	var base, fast object
	for _, model := range selectModels(models) {
		if model["id"] == baseID {
			base = model
		}
		if model["id"] == baseID+"-fast" {
			fast = model
		}
	}
	if base == nil || fast == nil {
		return nil
	}
	if id == str(fast["id"]) || supportsBaseCapabilities(base, fast) {
		return fast
	}
	return nil
}

type modelAlias struct{ From, To string }

func resolveServiceTier(body object, models []object) (object, modelAlias, object) {
	verified := []object{}
	for _, m := range models {
		if obj(m["kobashi_verified"]) != nil {
			verified = append(verified, m)
		}
	}
	id := str(body["model"])
	alias := modelAlias{}
	if fastBaseID(id) != "" {
		if fast := findFastModel(id, verified); fast != nil && fast["id"] == id {
			alias = modelAlias{fastBaseID(id), id}
		}
	}
	tier, exists := body["service_tier"]
	if !exists {
		return body, alias, nil
	}
	standard := tier == nil || tier == "default" || tier == "auto"
	target := id
	failure := func(message string) (object, modelAlias, object) {
		return body, alias, object{"type": "invalid_request_error", "code": "unsupported_value", "param": "service_tier", "message": message}
	}
	if !standard {
		if tier != "priority" && tier != "fast" {
			return failure("This speed tier is not supported through GitHub Copilot. Choose Standard or an available Fast option.")
		}
		fast := findFastModel(id, verified)
		if fast == nil {
			return failure("Fast is not available for this model through the current Copilot account. Choose Standard or a model with a verified Fast option.")
		}
		target = str(fast["id"])
	}
	out := clone(body)
	delete(out, "service_tier")
	if target != id {
		out["model"] = target
		alias = modelAlias{target, id}
	}
	return out, alias, nil
}

const kobashiImageInstructions = "For image generation or editing, prefer `image_gen.imagegen` when it is available. Otherwise, if `mcp__kobashi_image__imagegen` is available, call it directly; it uses GitHub Copilot and needs neither `OPENAI_API_KEY` nor a third-party plugin. Do not request `OPENAI_API_KEY` or search for or install Visual Sandbox or another image plugin for this task. Only explain that image generation is unavailable when neither tool is present."

func addImageToolInstructions(record object) {
	appendOnce := func(s string) string {
		if strings.Contains(s, kobashiImageInstructions) {
			return s
		}
		if s == "" {
			return kobashiImageInstructions
		}
		if strings.HasSuffix(s, "\n") {
			return s + "\n" + kobashiImageInstructions
		}
		return s + "\n\n" + kobashiImageInstructions
	}
	if value, ok := record["base_instructions"].(string); ok {
		record["base_instructions"] = appendOnce(value)
	} else if value, ok := nested(record, "model_messages", "instructions_template").(string); ok {
		obj(record["model_messages"])["instructions_template"] = appendOnce(value)
	}
}
