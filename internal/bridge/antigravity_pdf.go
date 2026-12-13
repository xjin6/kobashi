package bridge

import (
	"context"
	"errors"
	"strings"
)

func antigravityToolTurn(body object, nativeChat bool) bool {
	if nativeChat {
		messages := arr(body["messages"])
		return len(messages) > 0 && obj(messages[len(messages)-1])["role"] == "tool"
	}
	contents := arr(body["contents"])
	if len(contents) == 0 {
		return false
	}
	parts := geminiToolResultParts(arr(obj(contents[len(contents)-1])["parts"]))
	for _, part := range parts {
		if obj(part)["functionResponse"] == nil {
			return false
		}
	}
	return len(parts) != 0
}

// In OpenAI mode agy 1.5.30 emits exactly this read_file status and drops
// the associated binary. Restrict the diagnostic to the current tool batch.
func antigravityMissingPDF(messages []any) bool {
	missing := map[string]bool{}
	i := len(messages) - 1
	for ; i >= 0; i-- {
		message := obj(messages[i])
		if message["role"] != "tool" {
			break
		}
		if status := str(message["content"]); len(status) < 256 && strings.Contains(status, "application/pdf") {
			v, _ := decodeObject([]byte(status))
			if len(v) == 1 && v["output"] == "Showing binary file of type application/pdf" {
				missing[str(message["tool_call_id"])] = true
			}
		}
	}
	if len(missing) > 0 && i >= 0 {
		for _, call := range arr(obj(messages[i])["tool_calls"]) {
			if missing[str(obj(call)["id"])] && nested(call, "function", "name") == "read_file" {
				return true
			}
		}
	}
	return false
}

func antigravityChatPDFs(ctx context.Context, body, model object) (bool, error) {
	if antigravityMissingPDF(arr(body["messages"])) {
		return false, errors.New("Antigravity's OpenAI compatibility mode omitted the PDF bytes from read_file. Set wireProtocol to genai and reopen the managed Antigravity window to read PDFs")
	}
	return convertInlineChatPDFs(ctx, body, model)
}
