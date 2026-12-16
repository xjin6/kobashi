package bridge

import (
	"encoding/json"
	"errors"
)

var errWorkBuddySchema = errors.New("unrecognized WorkBuddy models.json format")

// Decode a syntax-checked value without losing information when the client
// repeats a field. Decoding straight into a map silently keeps the final value,
// even for duplicate "models" keys or fields inside personal model metadata.
func workbuddyJSONValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, errWorkBuddySchema
	}
	switch token {
	case json.Delim('{'):
		fields := object{}
		for dec.More() {
			name, err := dec.Token()
			key, ok := name.(string)
			if err != nil || !ok {
				return nil, errWorkBuddySchema
			}
			if _, duplicate := fields[key]; duplicate {
				return nil, errWorkBuddySchema
			}
			fields[key], err = workbuddyJSONValue(dec)
			if err != nil {
				return nil, err
			}
		}
		token = fields
	case json.Delim('['):
		items := []any{}
		for dec.More() {
			item, err := workbuddyJSONValue(dec)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		token = items
	default:
		return token, nil
	}
	if _, err := dec.Token(); err != nil {
		return nil, errWorkBuddySchema
	}
	return token, nil
}

// Only inspect the identifiers needed for collision detection in personal
// rows. The client may extend its own providers and key storage independently.
func validateWorkBuddyDocument(doc workbuddyDocument) error {
	for _, row := range doc.models {
		if workbuddyModelID(row) == "" {
			return errWorkBuddySchema
		}
		if workbuddyOwned(row) {
			// An older overlay may omit the API field. A different
			// explicit protocol cannot safely be refreshed as Responses.
			if api, present := obj(row)["api"]; present && api != "openai-responses" {
				return errWorkBuddySchema
			}
			key := obj(row)["apiKey"]
			if str(key) == "" && !workbuddyEncryptedKey(key) {
				return errWorkBuddySchema
			}
		}
	}
	if raw := doc.root["availableModels"]; raw != nil {
		ids, ok := raw.([]any)
		if !ok {
			return errWorkBuddySchema
		}
		for _, id := range ids {
			if _, ok := id.(string); !ok {
				return errWorkBuddySchema
			}
		}
	}
	return nil
}
