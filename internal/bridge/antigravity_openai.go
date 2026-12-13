package bridge

// CC Switch's AgyAdapter (MIT; see THIRD_PARTY_NOTICES.md) uses Antigravity's
// own OpenAI Chat codec when the upstream speaks Chat. The adapter handles
// model effort, inline PDFs and the upstream's function schema/name limits.
import (
	"context"
	"errors"
	"io"
	"sort"
	"strings"
)

func nativeAgyPayload(ctx context.Context, raw []byte, body object, route antigravityModel) ([]byte, antigravityToolNames, error) {
	var names antigravityToolNames
	if len(arr(body["messages"])) == 0 {
		return nil, names, errors.New("Chat Completions requires a non-empty messages array")
	}
	if v, exists := body["stream"]; exists {
		if _, ok := v.(bool); !ok {
			return nil, names, errors.New("stream must be a boolean")
		}
	}
	changed, err := antigravityChatPDFs(ctx, body, route.Model)
	if err != nil {
		return nil, names, err
	}
	if route.Effort != "" {
		body["model"], body["reasoning_effort"] = route.Model["id"], route.Effort
		changed = true
	} else if effort := str(body["reasoning_effort"]); effort != "" && !contains(stringsOf(advertisedEfforts(route.Model)), effort) {
		return nil, names, errors.New("Unsupported reasoning level for this Copilot model")
	}
	names, toolsChanged, err := normalizeChatTools(body)
	if err != nil {
		return nil, names, err
	}
	if changed || toolsChanged {
		raw = jsonBytes(body)
	}
	return raw, names, nil
}

// Only rewrite Chat function declarations, choices and history fields.
// Schema examples and arbitrary user/tool JSON never name callable tools.
func normalizeChatTools(body object) (antigravityToolNames, bool, error) {
	changed := false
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
	names, err := normalizeToolFields(fields)
	return names, changed || len(names.aliases()) > 0, err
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
	type fragments struct {
		name string
		args strings.Builder
	}
	pending := map[slot]*fragments{}
	resolved := map[slot]bool{}
	err := readSSE(input, func(event sseEvent) error {
		raw := event.raw
		payload, _ := event.payload()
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
					args := str(fn["arguments"])
					prev := pending[k]
					if prev == nil && fragment == "" && args == "" {
						continue
					}
					name := fragment
					if prev != nil {
						name = prev.name + fragment
					}
					original, exact := aliases[name]
					if name == "" && c["finish_reason"] != nil {
						return errors.New("Copilot ended before naming a tool call")
					}
					prefix := false
					for wire := range aliases {
						if strings.HasPrefix(wire, name) {
							prefix = true
							break
						}
					}
					if !exact && prefix && c["finish_reason"] == nil {
						if prev == nil {
							prev = &fragments{}
							pending[k] = prev
						}
						prev.name = name
						if prev.args.Len()+len(args) > 8<<20 {
							return errors.New("pending tool arguments exceed 8 MiB")
						}
						prev.args.WriteString(args)
						delete(fn, "name")
						delete(fn, "arguments")
						changed = true
					} else {
						delete(pending, k)
						resolved[k] = true
						if exact {
							name = original
						}
						if exact || prev != nil {
							fn["name"] = name
							changed = true
						}
						if prev != nil && prev.args.Len() > 0 {
							fn["arguments"] = prev.args.String() + str(fn["arguments"])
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
						if pending[k].name == "" {
							return errors.New("Copilot ended before naming a tool call")
						}
						d := obj(c["delta"])
						if d == nil {
							d = object{}
							c["delta"] = d
						}
						fn := object{"name": pending[k].name}
						if pending[k].args.Len() > 0 {
							fn["arguments"] = pending[k].args.String()
						}
						d["tool_calls"] = append(arr(d["tool_calls"]), object{"index": i, "function": fn})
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
