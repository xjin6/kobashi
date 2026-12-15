package bridge

import (
	"regexp"
	"unicode/utf16"
)

func estimateTokens(body object) int {
	chars, fileTokens := 0, 0
	length := func(v any) int { return len(utf16.Encode([]rune(str(v)))) }
	if text, ok := body["system"].(string); ok {
		chars += length(text)
	} else {
		for _, b := range arr(body["system"]) {
			chars += length(obj(b)["text"])
		}
	}
	for _, t := range arr(body["tools"]) {
		tool := obj(t)
		chars += length(tool["name"]) + length(tool["description"])
		if tool["input_schema"] != nil {
			chars += length(string(jsonBytes(tool["input_schema"])))
		}
	}
	var countBlock func(object)
	countBlock = func(b object) {
		switch b["type"] {
		case "text":
			chars += length(b["text"])
		case "image":
			chars += 4000
		case "document":
			chars += length(b["title"]) + length(b["context"])
			src := obj(b["source"])
			switch src["type"] {
			case "base64":
				// Copilot's PDF tokenizer estimates one token per eight decoded
				// bytes. No file read or renderer is needed for count_tokens.
				encoded := len(str(src["data"]))
				fileTokens += (encoded*3/4 + 7) / 8
			case "text":
				chars += length(src["data"])
			case "content":
				chars += length(src["content"])
				for _, item := range arr(src["content"]) {
					part := obj(item)
					if part["type"] == "text" || part["type"] == "image" {
						countBlock(part)
					}
				}
			}
		case "tool_use":
			input := b["input"]
			if input == nil {
				input = object{}
			}
			chars += length(string(jsonBytes(input))) + length(b["name"])
		}
	}
	for _, v := range arr(body["messages"]) {
		m := obj(v)
		if text, ok := m["content"].(string); ok {
			chars += length(text)
			continue
		}
		for _, raw := range arr(m["content"]) {
			b := obj(raw)
			if b["type"] == "tool_result" {
				chars += length(b["content"])
				for _, item := range arr(b["content"]) {
					countBlock(obj(item))
				}
			} else {
				countBlock(b)
			}
		}
	}
	return max(1, (chars*2+4)/5+fileTokens)
}

var decimalVersion = regexp.MustCompile(`(\d+)\.(\d+)`)
