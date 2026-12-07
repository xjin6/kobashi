package bridge

// CC Switch's AgyAdapter (MIT; see THIRD_PARTY_NOTICES.md) uses Antigravity's
// own OpenAI Chat codec when the upstream speaks Chat. Only a selected
// @effort changes the upstream model ID and reasoning_effort. The two
// Copilot-specific repairs below are limited to tool declarations and names.
import (
	"errors"
	"io"
	"sort"
	"strings"
)

func nativeAgyPayload(raw []byte, body object, route antigravityModel) ([]byte, antigravityToolNames, error) {
	var names antigravityToolNames
	if len(arr(body["messages"])) == 0 {
		return nil, names, errors.New("Chat Completions requires a non-empty messages array")
	}
	if v, exists := body["stream"]; exists {
		if _, ok := v.(bool); !ok {
			return nil, names, errors.New("stream must be a boolean")
		}
	}
	changed := false
	if route.Effort != "" {
		body["model"], body["reasoning_effort"] = route.Model["id"], route.Effort
		changed = true
	} else if effort := str(body["reasoning_effort"]); effort != "" && !contains(stringsOf(advertisedEfforts(route.Model)), effort) {
		return nil, names, errors.New("Unsupported reasoning level for this Copilot model")
	}
	// Most clients already supply Chat-safe names and complete root schemas.
	var fields []object
	function := func(fn any) {
		if v := obj(fn); str(v["name"]) != "" {
			fields = append(fields, v)
		}
	}
	for _, item := range arr(body["tools"]) {
		if obj(item)["type"] != "function" {
			continue
		}
		fn := obj(obj(item)["function"])
		if antigravityRootProperties(fn) {
			changed = true
		}
		function(fn)
	}
	function(nested(body, "tool_choice", "function"))
	for _, item := range arr(body["messages"]) {
		for _, call := range arr(obj(item)["tool_calls"]) {
			function(obj(call)["function"])
		}
	}
	var list []string
	for _, fn := range fields {
		list = append(list, str(fn["name"]))
	}
	names, err := antigravityNameMap(list)
	if err != nil {
		return nil, names, err
	}
	for _, fn := range fields {
		n := str(fn["name"])
		if wire := names.wire(n); wire != n {
			fn["name"] = wire
			changed = true
		}
	}
	if changed {
		raw = jsonBytes(body)
	}
	return raw, names, nil
}

func nativeAgyResponse(data []byte, aliases map[string]string) ([]byte, error) {
	if len(aliases) == 0 {
		return data, nil
	}
	body, err := decodeObject(data)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, choice := range arr(body["choices"]) {
		for _, call := range arr(nested(choice, "message", "tool_calls")) {
			fn := obj(obj(call)["function"])
			if original, ok := aliases[str(fn["name"])]; ok {
				fn["name"] = original
				changed = true
			}
		}
	}
	if !changed {
		return data, nil
	}
	return jsonBytes(body), nil
}

// Native chunks, including usage, finish reasons, unknown extensions, and
// [DONE], pass through unchanged except when restoring an actual function
// alias. A streamed name may be fragmented across tool-call deltas.
func nativeAgyStream(input io.Reader, output io.Writer, aliases map[string]string) error {
	if len(aliases) == 0 {
		_, err := io.Copy(&flushingWriter{Writer: output}, input)
		return err
	}
	type slot struct{ choice, call int }
	pending := map[slot]string{}
	resolved := map[slot]bool{}
	err := readSSE(input, func(event sseEvent) error {
		var data []string
		for _, line := range event.lines {
			if s, ok := strings.CutPrefix(line, "data:"); ok {
				data = append(data, strings.TrimPrefix(s, " "))
			}
		}
		raw := event.raw
		payload := strings.Join(data, "\n")
		if payload == "[DONE]" && len(pending) > 0 {
			return errors.New("Copilot ended before completing a tool-call choice")
		}
		if body, err := decodeObject([]byte(payload)); err == nil {
			changed := false
			if body["error"] != nil {
				clear(pending)
			}
			for _, cv := range arr(body["choices"]) {
				c := obj(cv)
				for _, tv := range arr(nested(c, "delta", "tool_calls")) {
					t := obj(tv)
					fn := obj(t["function"])
					if fn == nil {
						continue
					}
					k := slot{int(number(c["index"])), int(number(t["index"]))}
					if resolved[k] {
						continue
					}
					fragment := str(fn["name"])
					prev := pending[k]
					if prev == "" && fragment == "" {
						continue
					}
					name := prev + fragment
					delete(pending, k)
					if original, ok := aliases[name]; ok {
						fn["name"] = original
						resolved[k] = true
						changed = true
						continue
					}
					prefix := false
					for wire := range aliases {
						if strings.HasPrefix(wire, name) {
							prefix = true
							break
						}
					}
					if prefix && str(fn["arguments"]) == "" && c["finish_reason"] == nil {
						pending[k] = name
						delete(fn, "name")
						changed = true
					} else {
						resolved[k] = true
						if prev != "" {
							fn["name"] = name
							changed = true
						}
					}
				}
				// Flush a short literal name that happened to prefix an alias
				// before its choice finishes, without guessing a tool identity.
				if c["finish_reason"] != nil {
					var indices []int
					choice := int(number(c["index"]))
					for k := range pending {
						if k.choice == choice {
							indices = append(indices, k.call)
						}
					}
					sort.Ints(indices)
					for _, i := range indices {
						k := slot{choice, i}
						d := obj(c["delta"])
						if d == nil {
							d = object{}
							c["delta"] = d
						}
						d["tool_calls"] = append(arr(d["tool_calls"]), object{"index": i, "function": object{"name": pending[k]}})
						delete(pending, k)
						changed = true
					}
				}
			}
			if changed {
				e := event.withData(body)
				raw = strings.Join(e.lines, e.lineEnding) + e.suffix
			}
		}
		_, err := io.WriteString(output, raw)
		if f, ok := output.(interface{ Flush() }); ok && err == nil {
			f.Flush()
		}
		return err
	})
	if err == nil && len(pending) != 0 {
		return io.ErrUnexpectedEOF
	}
	return err
}
