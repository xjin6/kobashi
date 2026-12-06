package bridge

import (
	"bytes"
	"testing"
)

func TestServiceTierCannotBeNegotiatedToStandard(t *testing.T) {
	body := object{"model": "gpt-test", "service_tier": "priority", "input": "unchanged"}
	for _, message := range []string{"Unknown parameter: 'service_tier'.", "service_tier is not supported.", "Unsupported value: 'priority'. Supported values are: 'default'."} {
		next, rules, changed := repairRequest(body, object{"error": object{"message": message, "param": "service_tier"}})
		if changed || len(rules) != 0 || !bytes.Equal(jsonBytes(next), jsonBytes(body)) {
			t.Fatal("compatibility must not silently downgrade Fast", next, rules)
		}
	}
}
func TestCompatibilityRequiresExplicitUnambiguousError(t *testing.T) {
	body := object{"model": "unseen", "input": []any{object{"role": "user", "content": "Remember 42"}}, "tools": []any{object{"name": "read"}}, "reasoning": object{"context": "all_turns", "effort": "max"}, "text": object{"verbosity": "high"}, "max_output_tokens": 4096}
	before := jsonBytes(body)
	for _, field := range []string{"model", "input", "tools", "max_output_tokens", "__proto__"} {
		if _, _, changed := repairRequest(body, object{"error": object{"message": "Unknown parameter: '" + field + "'."}}); changed {
			t.Fatal("rewrote protected field", field)
		}
	}
	next, rules, changed := repairRequest(body, object{"error": object{"message": "Unsupported value: 'all_turns'. Supported values are: 'auto' and 'current_turn'."}})
	if !changed || nested(next, "reasoning", "context") != "current_turn" || len(rules) != 1 {
		t.Fatal(next, rules)
	}
	want := clone(body)
	obj(want["reasoning"])["context"] = "current_turn"
	if !bytes.Equal(jsonBytes(next), jsonBytes(want)) || !bytes.Equal(jsonBytes(body), before) {
		t.Fatal("input or original changed")
	}
	if _, _, changed := repairRequest(next, object{"error": object{"message": "Unsupported value: 'all_turns'. Supported values are: 'auto' and 'current_turn'."}}); changed {
		t.Fatal("repeated retry")
	}
	ambiguous := object{"reasoning": object{"effort": "high"}, "text": object{"verbosity": "high"}}
	if _, _, changed := repairRequest(ambiguous, object{"error": object{"message": "Unsupported value: 'high'. Supported values are: 'low' and 'medium'."}}); changed {
		t.Fatal("ambiguous error changed input")
	}
	for _, values := range []any{[]any{}, []any{"low", false}, []any{"made_up"}} {
		if _, _, changed := repairRequest(body, object{"error": object{"message": "Unsupported value: 'max'. Supported values are: 'low'.", "param": "reasoning.effort", "supported_values": values}}); changed {
			t.Fatal("malformed supported values accepted", values)
		}
	}
}
func TestHistoricalAgentCiphertextFallbackIsSurgical(t *testing.T) {
	body := object{"model": "future", "input": []any{
		object{"type": "agent_message", "author": "/root/child", "recipient": "/root", "content": []any{object{"type": "input_text", "text": "Sender: child"}, object{"type": "encrypted_content", "encrypted_content": "opaque-agent"}}},
		object{"type": "reasoning", "encrypted_content": "opaque-reasoning"},
		object{"role": "user", "content": "Keep files"},
	}}
	original := jsonBytes(body)
	detail := object{"code": "invalid_request_body", "message": "Encrypted function output content could not be decrypted or decoded."}
	next, rules, changed := repairRequest(body, object{"error": detail})
	if !changed {
		t.Fatal("explicit evidence did not repair agent ciphertext")
	}
	first := obj(arr(next["input"])[0])
	if first["author"] != "/root/child" || first["recipient"] != "/root" || obj(arr(first["content"])[0])["text"] != "Sender: child" || obj(arr(first["content"])[1])["type"] != "input_text" {
		t.Fatal(next)
	}
	if obj(arr(next["input"])[1])["encrypted_content"] != "opaque-reasoning" || !bytes.Equal(jsonBytes(body), original) {
		t.Fatal("original transcript changed")
	}
	replay, _ := applyConstraints(body, rules)
	if !bytes.Equal(jsonBytes(replay), jsonBytes(next)) {
		t.Fatal("learned fallback differs")
	}
	detail["code"] = "other"
	if _, _, changed := repairRequest(body, object{"error": detail}); changed {
		t.Fatal("fallback without exact error")
	}
}
