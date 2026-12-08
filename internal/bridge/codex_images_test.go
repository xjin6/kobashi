package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func codexTestImage(label string) object {
	return object{"type": "input_image", "image_url": "data:image/png;base64," + label, "detail": "high"}
}

func codexTestMessageImage(body object, itemIndex, partIndex int) object {
	return obj(arr(obj(arr(body["input"])[itemIndex])["content"])[partIndex])
}

func TestCodexImageCompactionKeepsNewestNativeImagesAndEveryOtherField(t *testing.T) {
	local := object{
		"model":  "gpt-test",
		"stream": true,
		"input": []any{
			object{"type": "image_generation_call", "id": "ig-old", "status": "completed", "result": "b2xkLWdlbmVyYXRlZA==", "revised_prompt": "keep prompt", "encrypted_content": "keep-image-opaque", "future": object{"keep": true}},
			object{"type": "message", "id": "msg-old", "role": "user", "content": []any{
				object{"type": "input_text", "text": "before"},
				codexTestImage("OLD-MESSAGE"),
				object{"type": "input_text", "text": "after"},
			}, "future": "keep-message"},
			object{"type": "reasoning", "id": "rs-1", "encrypted_content": "opaque-reasoning", "summary": []any{object{"type": "summary_text", "text": "keep reasoning"}}},
			object{"type": "function_call", "id": "fc-1", "call_id": "call-1", "name": "inspect", "arguments": `{"example":{"type":"input_image","image_url":"DO-NOT-TOUCH"}}`},
			object{"type": "function_call_output", "id": "fco-1", "call_id": "call-1", "output": []any{
				object{"type": "input_text", "text": "tool before"},
				codexTestImage("KEEP-TOOL"),
				object{"type": "encrypted_content", "encrypted_content": "keep-tool-opaque"},
			}},
			object{"type": "custom_tool_call_output", "id": "ctco-1", "call_id": "custom-1", "name": "custom", "output": []any{codexTestImage("KEEP-CUSTOM")}, "future": json.Number("9007199254740993")},
			object{"role": "user", "content": []any{object{"type": "input_text", "text": "latest"}, codexTestImage("KEEP-LATEST")}},
		},
		"tools": []any{object{"type": "function", "name": "inspect", "parameters": object{
			"type": "object", "examples": []any{object{"type": "input_image", "image_url": "SCHEMA-EXAMPLE"}},
		}}},
		"future_integer": json.Number("900719925474099312345"),
		"future_object":  object{"unchanged": []any{"a", true, nil}},
	}
	outbound := clone(local)
	original := jsonBytes(outbound)
	wire, stats, err := compactCodexResponseImages(outbound, len(original), codexImageLimits{MaxBytes: 1 << 20, MaxImages: 3})
	if err != nil {
		t.Fatal(err)
	}
	if wire == nil || stats.ImagesBefore != 5 || stats.ImagesKept != 3 || stats.ImagesOmitted != 2 || !stats.CountLimited || stats.SizeLimited {
		t.Fatalf("unexpected compaction: %#v", stats)
	}
	if str(obj(arr(local["input"])[0])["result"]) == "" || str(codexTestMessageImage(local, 1, 1)["type"]) != "input_image" {
		t.Fatal("local transcript source was changed")
	}
	if generated := obj(arr(outbound["input"])[0]); generated["result"] != "" || generated["id"] != "ig-old" || generated["revised_prompt"] != "keep prompt" || generated["encrypted_content"] != "keep-image-opaque" || nested(generated, "future", "keep") != true {
		t.Fatal("generated image metadata was not preserved", generated)
	}
	marker := codexTestMessageImage(outbound, 1, 1)
	if marker["type"] != "input_text" || marker["text"] != codexImageOmissionText {
		t.Fatal("old message image was not replaced in place", marker)
	}
	if codexTestMessageImage(outbound, 1, 0)["text"] != "before" || codexTestMessageImage(outbound, 1, 2)["text"] != "after" {
		t.Fatal("surrounding text changed")
	}
	input := arr(outbound["input"])
	if obj(input[2])["encrypted_content"] != "opaque-reasoning" || obj(input[3])["id"] != "fc-1" || obj(input[3])["call_id"] != "call-1" || !strings.Contains(str(obj(input[3])["arguments"]), "DO-NOT-TOUCH") {
		t.Fatal("reasoning or tool identity changed")
	}
	if nested(arr(obj(input[4])["output"])[1], "image_url") != "data:image/png;base64,KEEP-TOOL" || nested(arr(obj(input[4])["output"])[2], "encrypted_content") != "keep-tool-opaque" {
		t.Fatal("newer tool image or opaque result changed")
	}
	if nested(outbound, "tools") == nil || nested(arr(nested(outbound, "tools"))[0], "parameters", "examples") == nil {
		t.Fatal("tool schema changed")
	}
	decoded, err := decodeObject(wire)
	if err != nil {
		t.Fatal(err)
	}
	if str(decoded["future_integer"]) != "" {
		t.Fatal("number unexpectedly became a string")
	}
	if decoded["future_integer"].(json.Number).String() != "900719925474099312345" || obj(arr(decoded["input"])[5])["future"].(json.Number).String() != "9007199254740993" {
		t.Fatal("exact JSON numbers changed", decoded["future_integer"])
	}
}

func TestCodexImageCompactionCombinesCountAndFullBodyBudgetsOldestFirst(t *testing.T) {
	body := object{"model": "gpt-test", "input": []any{object{"type": "message", "role": "user", "content": []any{
		codexTestImage(strings.Repeat("A", 600)),
		codexTestImage(strings.Repeat("B", 600)),
		codexTestImage(strings.Repeat("C", 600)),
		codexTestImage(strings.Repeat("D", 600)),
	}}}}
	original := jsonBytes(body)
	slots, err := collectCodexResponseImages(body)
	if err != nil {
		t.Fatal(err)
	}
	// The count limit removes A and B. The exact full-body budget then requires
	// C to be omitted as well, while the newest D image remains available.
	target := len(original) - slots[0].savedBytes - slots[1].savedBytes - slots[2].savedBytes
	wire, stats, err := compactCodexResponseImages(body, len(original), codexImageLimits{MaxBytes: target, MaxImages: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) > target || stats.ImagesBefore != 4 || stats.ImagesOmitted != 3 || stats.ImagesKept != 1 || !stats.CountLimited || !stats.SizeLimited {
		t.Fatalf("combined limit failed: len=%d target=%d stats=%#v", len(wire), target, stats)
	}
	content := arr(obj(arr(body["input"])[0])["content"])
	for index := 0; index < 3; index++ {
		if obj(content[index])["type"] != "input_text" || obj(content[index])["text"] != codexImageOmissionText {
			t.Fatalf("image %d was not omitted in chronological order", index)
		}
	}
	if obj(content[3])["type"] != "input_image" || !strings.Contains(str(obj(content[3])["image_url"]), strings.Repeat("D", 32)) {
		t.Fatal("newest image was not retained")
	}
}

func TestCodexImageCompactionPreservesOriginalBytesWhenNoLimitApplies(t *testing.T) {
	raw := []byte("{ \n  \"model\" : \"gpt-test\", \"input\" : [{\"role\":\"user\",\"content\":[{\"type\":\"input_image\",\"image_url\":\"data:image/png;base64,SAFE\"}]}], \"future\" : 9007199254740993 }")
	body, err := decodeObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	wire, stats, err := compactCodexResponseImages(body, len(raw), codexImageLimits{MaxBytes: len(raw) + 1, MaxImages: 1})
	if err != nil || wire != nil || stats.ImagesOmitted != 0 || stats.ImagesKept != 1 {
		t.Fatalf("unchanged request was rewritten: wire=%q stats=%#v err=%v", wire, stats, err)
	}
	if body["future"].(json.Number).String() != "9007199254740993" {
		t.Fatal("exact number changed")
	}
}

func TestCodexImageCompactionLeavesTrailingJSONMalformedRequestUntouched(t *testing.T) {
	raw := []byte(`{"model":"gpt-test","input":"unchanged","reasoning":{"context":"all_turns"}} {}`)
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		forwarded, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(forwarded, raw) {
			t.Fatalf("malformed request was rewritten: %q", forwarded)
		}
		return response(400, object{"error": object{
			"type":             "invalid_request_error",
			"param":            "reasoning.context",
			"message":          "Unsupported value: 'all_turns'. Supported values are: 'current_turn'.",
			"supported_values": []any{"current_turn"},
		}}), nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true

	w := httptest.NewRecorder()
	a.codex(w, httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(raw)))
	if calls != 1 || w.Code != http.StatusBadRequest {
		t.Fatalf("malformed request triggered compatibility retry: calls=%d status=%d", calls, w.Code)
	}
}

func TestCodexImageCompactionRejectsUnshrinkableRequestWithStandardResponsesError(t *testing.T) {
	body := object{"model": "gpt-test", "input": strings.Repeat("non-image", 200)}
	original := jsonBytes(body)
	wire, stats, err := compactCodexResponseImages(body, len(original), codexImageLimits{MaxBytes: 128, MaxImages: 64})
	if wire != nil || !errors.Is(err, errCodexResponsesRequestTooLarge) || stats.ImagesBefore != 0 || stats.OutputBytes != len(original) {
		t.Fatalf("unshrinkable request was not rejected: wire=%q stats=%#v err=%v", wire, stats, err)
	}
	errorBody := codexResponsesRequestTooLargeBody()
	if nested(errorBody, "error", "type") != "invalid_request_error" || nested(errorBody, "error", "code") != "request_too_large" || nested(errorBody, "error", "param") != "input" {
		t.Fatal("non-standard Responses error", errorBody)
	}

	body = object{"model": "gpt-test", "input": []any{object{"role": "user", "content": []any{codexTestImage("x")}}, object{"role": "user", "content": strings.Repeat("text", 300)}}}
	original = jsonBytes(body)
	_, stats, err = compactCodexResponseImages(body, len(original), codexImageLimits{MaxBytes: 128, MaxImages: 64})
	if !errors.Is(err, errCodexResponsesRequestTooLarge) || stats.ImagesOmitted != 1 || stats.ImagesKept != 0 || stats.OutputBytes <= 128 {
		t.Fatalf("request stayed oversized after all images: %#v %v", stats, err)
	}
}

func TestCodexImageCompactionContinuousResponsesAndPrivateNumericLog(t *testing.T) {
	var calls int
	forwarded := []object{}
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		var body object
		decoder := json.NewDecoder(r.Body)
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil {
			t.Fatal(err)
		}
		forwarded = append(forwarded, body)
		result := response(200, nil)
		result.Header.Set("Content-Type", "text/event-stream")
		result.Body = io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"status\":\"completed\",\"output\":[]}}\n\n"))
		return result, nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true

	oldWriter := log.Writer()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(oldWriter) })
	for turn, count := range []int{65, 66} {
		content := []any{object{"type": "input_text", "text": "continue the same conversation"}}
		for index := 0; index < count; index++ {
			content = append(content, codexTestImage("PRIVATE-IMAGE-"+strings.Repeat("x", index%5+1)))
		}
		input := []any{
			object{"type": "reasoning", "id": "rs-same-chat", "encrypted_content": "PRIVATE-OPAQUE", "summary": []any{}},
			object{"type": "message", "id": "msg-same-chat", "role": "user", "content": content},
		}
		body := object{"model": "gpt-test", "stream": true, "input": input, "turn": json.Number(string(rune('1' + turn)))}
		w := httptest.NewRecorder()
		a.codex(w, httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(jsonBytes(body))))
		if w.Code != 200 || !strings.Contains(w.Body.String(), "response.completed") {
			t.Fatalf("turn %d did not continue: %d %s", turn+1, w.Code, w.Body.String())
		}
	}
	if calls != 2 || len(forwarded) != 2 {
		t.Fatal("same conversation did not reach upstream twice", calls)
	}
	for turn, body := range forwarded {
		slots, err := collectCodexResponseImages(body)
		if err != nil {
			t.Fatal(err)
		}
		if len(slots) != codexResponsesOutboundMaxImages {
			t.Fatalf("turn %d forwarded %d images", turn+1, len(slots))
		}
		input := arr(body["input"])
		if obj(input[0])["id"] != "rs-same-chat" || obj(input[0])["encrypted_content"] != "PRIVATE-OPAQUE" || obj(input[1])["id"] != "msg-same-chat" {
			t.Fatal("conversation identity or encrypted reasoning changed")
		}
		content := arr(obj(input[1])["content"])
		omitted := turn + 1
		for index := 1; index <= omitted; index++ {
			if obj(content[index])["type"] != "input_text" || obj(content[index])["text"] != codexImageOmissionText {
				t.Fatalf("turn %d oldest image %d was not omitted", turn+1, index)
			}
		}
		if obj(content[len(content)-1])["type"] != "input_image" {
			t.Fatalf("turn %d newest image was lost", turn+1)
		}
	}
	text := logs.String()
	if !strings.Contains(text, "images 65 -> 64") || !strings.Contains(text, "images 66 -> 64") || !strings.Contains(text, "bytes ") {
		t.Fatal("numeric compaction log missing", text)
	}
	for _, secret := range []string{"PRIVATE-IMAGE", "PRIVATE-OPAQUE", codexImageOmissionText} {
		if strings.Contains(text, secret) {
			t.Fatal("compaction log disclosed request data", secret, text)
		}
	}
}

func TestCodexImageCompactionProxyReducesThirtyFiveMiBHistoryBelowTarget(t *testing.T) {
	var forwarded []byte
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		var err error
		forwarded, err = io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		result := response(200, nil)
		result.Header.Set("Content-Type", "text/event-stream")
		result.Body = io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"status\":\"completed\",\"output\":[]}}\n\n"))
		return result, nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true

	payload := strings.Repeat("x", 512<<10)
	content := []any{object{"type": "input_text", "text": "keep the same conversation"}}
	for index := 0; index < 70; index++ {
		content = append(content, codexTestImage(payload))
	}
	body := object{"model": "gpt-test", "stream": true, "input": []any{object{"type": "message", "role": "user", "content": content}}}
	w := httptest.NewRecorder()
	a.codex(w, httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(jsonBytes(body))))
	if w.Code != 200 || len(forwarded) == 0 || len(forwarded) > codexResponsesOutboundMaxBytes {
		t.Fatalf("large image history was not reduced: status=%d forwarded=%d target=%d", w.Code, len(forwarded), codexResponsesOutboundMaxBytes)
	}
	decoded, err := decodeObject(forwarded)
	if err != nil {
		t.Fatal(err)
	}
	slots, err := collectCodexResponseImages(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) >= codexResponsesOutboundMaxImages || len(slots) == 0 {
		t.Fatalf("size budget did not remove enough oldest images: %d", len(slots))
	}
	parts := arr(obj(arr(decoded["input"])[0])["content"])
	if obj(parts[1])["type"] != "input_text" || obj(parts[len(parts)-1])["type"] != "input_image" {
		t.Fatal("large request did not omit oldest images while retaining the newest")
	}
}

func TestCodexImageCompactionProxyRejectsNonImageBodyAbove28MiB(t *testing.T) {
	called := false
	a := testApp(t, func(*http.Request) (*http.Response, error) {
		called = true
		return response(500, nil), nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true
	body := object{"model": "gpt-test", "input": strings.Repeat("x", codexResponsesOutboundMaxBytes)}
	w := httptest.NewRecorder()
	a.codex(w, httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(jsonBytes(body))))
	if called || w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized non-image body reached upstream: called=%v status=%d", called, w.Code)
	}
	var value object
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if nested(value, "error", "type") != "invalid_request_error" || nested(value, "error", "code") != "request_too_large" || nested(value, "error", "param") != "input" {
		t.Fatal("proxy returned a non-standard Responses error", value)
	}
}
