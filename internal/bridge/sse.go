package bridge

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

type sseEvent struct {
	lines      []string
	separator  string
	raw        string
	lineEnding string
	suffix     string
}

func (e sseEvent) payload() (string, string) {
	data := []string{}
	name := ""
	for _, line := range e.lines {
		field, value, found := strings.Cut(line, ":")
		if !found {
			value = ""
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "data":
			data = append(data, value)
		case "event":
			name = value
		}
	}
	return strings.Join(data, "\n"), name
}

func (e sseEvent) data() (object, string) {
	payload, name := e.payload()
	var v object
	if json.Unmarshal([]byte(payload), &v) != nil {
		return nil, name
	}
	return v, name
}

// Preserve extension numbers, including integers >2^53, on rewritten frames.
func (e sseEvent) exactData() (object, string) {
	payload, name := e.payload()
	v, _ := decodeObject([]byte(payload))
	return v, name
}
func (e sseEvent) withData(v object) sseEvent {
	lines := []string{}
	added := false
	for _, line := range e.lines {
		field, _, _ := strings.Cut(line, ":")
		if field == "data" {
			if !added {
				lines = append(lines, "data: "+string(jsonBytes(v)))
				added = true
			}
		} else {
			lines = append(lines, line)
		}
	}
	e.lines = lines
	e.raw = ""
	return e
}
func readSSE(r io.Reader, consume func(sseEvent) error) error {
	reader := bufio.NewReader(r)
	lines := []string{}
	var raw strings.Builder
	lastEnding := ""
	size := 0
	for {
		line, err := reader.ReadString('\n')
		raw.WriteString(line)
		size += len(line)
		if size > 16<<20 {
			return errors.New("SSE event exceeds 16 MiB")
		}
		nl := "\n"
		if strings.HasSuffix(line, "\r\n") {
			nl = "\r\n"
		}
		text := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if text == "" && len(line) > 0 {
			ending := "\n"
			if strings.Contains(raw.String(), "\r\n") {
				ending = "\r\n"
			}
			if e := consume(sseEvent{lines: lines, separator: nl, raw: raw.String(), lineEnding: ending, suffix: lastEnding + nl}); e != nil {
				return e
			}
			lines = nil
			size = 0
			raw.Reset()
			lastEnding = ""
		} else if len(line) > 0 {
			lines = append(lines, text)
			lastEnding = ""
			if strings.HasSuffix(line, "\n") {
				lastEnding = nl
			}
		}
		if err != nil {
			if len(lines) > 0 {
				ending := "\n"
				if strings.Contains(raw.String(), "\r\n") {
					ending = "\r\n"
				}
				if e := consume(sseEvent{lines: lines, raw: raw.String(), lineEnding: ending, suffix: lastEnding}); e != nil {
					return e
				}
			}
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// A converter can stop at a protocol terminal without waiting for HTTP EOF.
// Native relays keep using readSSE, including its verbatim partial-frame path.
var stopConvertedSSE = errors.New("end of translated SSE stream")

func readConvertedSSE(r io.Reader, consume func(object) error) (bool, error) {
	marker := false
	err := readSSE(r, func(frame sseEvent) error {
		payload, name := frame.payload()
		payload = strings.TrimSpace(payload)
		if payload == "" && name != "error" {
			return nil
		}
		if frame.separator == "" {
			return io.ErrUnexpectedEOF
		}
		if payload == "[DONE]" && name != "error" {
			marker = true
			return stopConvertedSSE
		}
		// Converters consume only text, stringified tool JSON, indices and
		// usage counts. Native relays rewriting arbitrary fields use exactData.
		var event object
		if json.Unmarshal([]byte(payload), &event) != nil || event == nil {
			return errors.New("Copilot stream returned invalid JSON")
		}
		if name == "error" || (name != "" && str(event["type"]) == "") {
			event["type"] = name
		}
		if event["type"] == "error" && parseError(event) == nil {
			return errors.New("Copilot emitted an error event")
		}
		return consume(event)
	})
	if err == stopConvertedSSE {
		err = nil
	}
	return marker, err
}

type sseIDs struct {
	response string
	items    map[int][2]string
	alias    modelAlias
}

func (n *sseIDs) normalize(event object) bool {
	if n.items == nil {
		n.items = map[int][2]string{}
	}
	changed := false
	fix := func(owner object, key string, state *string) {
		if value := str(owner[key]); value != "" {
			if *state == "" {
				*state = value
			} else if value != *state {
				owner[key] = *state
				changed = true
			}
		}
	}
	item := func(v object, index int) {
		state := n.items[index]
		fix(v, "id", &state[0])
		fix(v, "call_id", &state[1])
		n.items[index] = state
	}
	if response := obj(event["response"]); response != nil {
		if n.alias.From != "" && n.alias.From != n.alias.To {
			if response["model"] == n.alias.From {
				response["model"] = n.alias.To
				changed = true
			}
			for key, value := range obj(response["headers"]) {
				if strings.EqualFold(key, "openai-model") && value == n.alias.From {
					obj(response["headers"])[key] = n.alias.To
					changed = true
				}
			}
		}
		fix(response, "id", &n.response)
		for i, v := range arr(response["output"]) {
			item(obj(v), i)
		}
	}
	fix(event, "response_id", &n.response)
	value, ok := event["output_index"].(float64)
	if exact, isNumber := event["output_index"].(json.Number); isNumber {
		var err error
		value, err = exact.Float64()
		ok = err == nil
	}
	if ok && value == float64(int(value)) {
		i := int(value)
		item(obj(event["item"]), i)
		state := n.items[i]
		fix(event, "item_id", &state[0])
		fix(event, "call_id", &state[1])
		n.items[i] = state
	}
	return changed
}
func normalizeSSE(r io.Reader, w io.Writer, onEvent func(object)) error {
	return normalizeSSEAlias(r, w, onEvent, modelAlias{})
}
func normalizeSSEAlias(r io.Reader, w io.Writer, onEvent func(object), alias modelAlias) error {
	ids := sseIDs{alias: alias}
	write := func(e sseEvent) error {
		event, name := e.exactData()
		if event != nil {
			if onEvent != nil && event["type"] == nil && name != "" {
				observed := clone(event)
				observed["type"] = name
				onEvent(observed)
			} else if onEvent != nil {
				onEvent(event)
			}
			if ids.normalize(event) {
				e = e.withData(event)
			}
		}
		text := e.raw
		if text == "" {
			text = strings.Join(e.lines, e.lineEnding) + e.suffix
		}
		_, err := io.WriteString(w, text)
		if err == nil {
			if f, ok := w.(interface{ Flush() }); ok {
				f.Flush()
			}
		}
		return err
	}
	return readSSE(r, write)
}
