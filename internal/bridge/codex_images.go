package bridge

import (
	"encoding/json"
	"errors"
)

const (
	codexResponsesOutboundMaxBytes  = 28 << 20
	codexResponsesOutboundMaxImages = 64
	codexImageOmissionText          = "[Earlier image omitted by Kobashi to keep this Codex conversation within the Copilot request limit. Newer images and surrounding text remain available.]"
)

var errCodexResponsesRequestTooLarge = errors.New("Codex Responses request exceeds the Copilot payload limit")

type codexImageLimits struct {
	MaxBytes  int
	MaxImages int
}

type codexImageCompaction struct {
	InputBytes    int
	OutputBytes   int
	ImagesBefore  int
	ImagesKept    int
	ImagesOmitted int
	CountLimited  bool
	SizeLimited   bool
}

type codexImageSlot struct {
	parts      []any
	index      int
	generated  object
	savedBytes int
}

func codexImageOmissionPart() object {
	return object{"type": "input_text", "text": codexImageOmissionText}
}

func (s codexImageSlot) omit() {
	if s.parts != nil {
		s.parts[s.index] = codexImageOmissionPart()
		return
	}
	s.generated["result"] = ""
}

func codexStructuredParts(parent object, field string) []any {
	value, ok := parent[field]
	if !ok {
		return nil
	}
	parts := arr(value)
	if parts == nil {
		return nil
	}
	// JSON decoding always produces []any. Keeping this normalization makes the
	// helper safe for synthetic callers without changing the wire shape.
	if _, ok := value.([]any); !ok {
		parent[field] = parts
	}
	return parts
}

func codexInputImage(part object) bool {
	if str(part["type"]) != "input_image" {
		return false
	}
	if _, ok := part["image_url"].(string); ok {
		return true
	}
	_, ok := part["file_id"].(string)
	return ok
}

func appendCodexContentImages(slots []codexImageSlot, parts []any, markerBytes int) ([]codexImageSlot, error) {
	for index, raw := range parts {
		part := obj(raw)
		if !codexInputImage(part) {
			continue
		}
		encoded, err := json.Marshal(part)
		if err != nil {
			return nil, err
		}
		slots = append(slots, codexImageSlot{parts: parts, index: index, savedBytes: len(encoded) - markerBytes})
	}
	return slots, nil
}

func collectCodexResponseImages(body object) ([]codexImageSlot, error) {
	marker, err := json.Marshal(codexImageOmissionPart())
	if err != nil {
		return nil, err
	}
	slots := []codexImageSlot{}
	for _, raw := range arr(body["input"]) {
		item := obj(raw)
		typ := str(item["type"])
		isMessage := typ == "message"
		if typ == "" {
			role := str(item["role"])
			isMessage = contains([]string{"system", "developer", "user", "assistant"}, role)
		}
		if isMessage {
			slots, err = appendCodexContentImages(slots, codexStructuredParts(item, "content"), len(marker))
			if err != nil {
				return nil, err
			}
			continue
		}
		if typ == "function_call_output" || typ == "custom_tool_call_output" {
			slots, err = appendCodexContentImages(slots, codexStructuredParts(item, "output"), len(marker))
			if err != nil {
				return nil, err
			}
			continue
		}
		if typ == "image_generation_call" {
			result := str(item["result"])
			if result == "" {
				continue
			}
			encoded, marshalErr := json.Marshal(result)
			if marshalErr != nil {
				return nil, marshalErr
			}
			slots = append(slots, codexImageSlot{generated: item, savedBytes: len(encoded) - 2})
		}
	}
	return slots, nil
}

// compactCodexResponseImages mutates only the decoded request object supplied
// by the current HTTP call. A nil wire means the original request bytes remain
// valid and must be forwarded byte-for-byte.
func compactCodexResponseImages(body object, originalBytes int, limits codexImageLimits) ([]byte, codexImageCompaction, error) {
	stats := codexImageCompaction{InputBytes: originalBytes, OutputBytes: originalBytes}
	if limits.MaxBytes <= 0 || limits.MaxImages < 0 {
		return nil, stats, errors.New("invalid Codex image compaction limits")
	}
	slots, err := collectCodexResponseImages(body)
	if err != nil {
		return nil, stats, err
	}
	stats.ImagesBefore = len(slots)
	stats.ImagesKept = len(slots)
	stats.CountLimited = len(slots) > limits.MaxImages
	stats.SizeLimited = originalBytes > limits.MaxBytes
	if !stats.CountLimited && !stats.SizeLimited {
		return nil, stats, nil
	}
	if len(slots) == 0 {
		return nil, stats, errCodexResponsesRequestTooLarge
	}

	omitted := len(slots) - limits.MaxImages
	if omitted < 0 {
		omitted = 0
	}
	for index := 0; index < omitted; index++ {
		slots[index].omit()
	}
	wire, err := json.Marshal(body)
	if err != nil {
		return nil, stats, err
	}
	if len(wire) > limits.MaxBytes {
		stats.SizeLimited = true
		projectedBytes := len(wire)
		for omitted < len(slots) && projectedBytes > limits.MaxBytes {
			projectedBytes -= slots[omitted].savedBytes
			slots[omitted].omit()
			omitted++
		}
		wire, err = json.Marshal(body)
		if err != nil {
			return nil, stats, err
		}
	}
	stats.OutputBytes = len(wire)
	stats.ImagesOmitted = omitted
	stats.ImagesKept = len(slots) - omitted
	if len(wire) > limits.MaxBytes {
		return nil, stats, errCodexResponsesRequestTooLarge
	}
	return wire, stats, nil
}

func compactCodexResponsesRequest(body object, originalBytes int) ([]byte, codexImageCompaction, error) {
	return compactCodexResponseImages(body, originalBytes, codexImageLimits{
		MaxBytes:  codexResponsesOutboundMaxBytes,
		MaxImages: codexResponsesOutboundMaxImages,
	})
}

func codexResponsesRequestTooLargeBody() object {
	return object{"error": object{
		"type":    "invalid_request_error",
		"code":    "request_too_large",
		"param":   "input",
		"message": "The Codex Responses request remains larger than 28 MiB after older images were omitted. Reduce non-image attachments or tool output and retry this conversation.",
	}}
}
