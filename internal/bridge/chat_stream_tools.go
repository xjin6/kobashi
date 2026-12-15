package bridge

import (
	"errors"
	"strings"
)

const maxChatToolArguments = 8 << 20

// Chat allows interleaved fragments. Names in a Messages block or a Responses
// output item are immutable once published. Only the exact, unambiguous wire
// spelling can be published before the call ends, even when arguments arrived.
type chatToolIdentity struct {
	id, name    string
	pendingName bool
}

type chatToolTracker struct {
	declared []string
	ids      map[string]int
}

func trackChatTools(tools []any) chatToolTracker {
	var tracker chatToolTracker
	for _, tool := range tools {
		if name := str(nested(tool, "function", "name")); name != "" {
			tracker.declared = append(tracker.declared, name)
		}
	}
	return tracker
}

func (tracker *chatToolTracker) unambiguous(name string) bool {
	exact := false
	for _, candidate := range tracker.declared {
		if name == candidate {
			exact = true
		} else if strings.HasPrefix(candidate, name) {
			return false
		}
	}
	return exact
}

func (tracker *chatToolTracker) collect(index int, call *chatToolIdentity, raw object) error {
	if index < 0 || index >= 512 {
		return errors.New("invalid streamed tool index")
	}
	if id := str(raw["id"]); id != "" {
		if call.id != "" && call.id != id {
			return errors.New("Copilot Chat tool ID changed mid-stream")
		}
		if tracker.ids == nil {
			tracker.ids = map[string]int{}
		}
		if prev, ok := tracker.ids[id]; ok && prev != index {
			return errors.New("Copilot Chat reused a tool ID across calls")
		}
		tracker.ids[id] = index
		call.id = id
	}
	if fragment := str(nested(raw, "function", "name")); fragment != "" {
		if call.name != "" && !call.pendingName {
			return errors.New("Copilot Chat changed a confirmed tool name")
		}
		if len(call.name)+len(fragment) > 64 {
			return errors.New("Copilot Chat tool name exceeds 64 bytes")
		}
		call.name += fragment
		call.pendingName = !tracker.unambiguous(call.name)
	}
	return nil
}
