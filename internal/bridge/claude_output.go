package bridge

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

const responsesReasoningPrefix = "kobashi.responses.v1."
const chatSignaturePrefix = "kobashi.chat.v1."

func chatSignature(model, opaque, id, thought string) string {
	if model == "" {
		return ""
	}
	item := object{"model": model}
	if opaque != "" {
		item["reasoning_opaque"] = opaque
	}
	if id != "" && thought != "" {
		item["call_id"] = id
		item["thought_signature"] = thought
	}
	if len(item) == 1 {
		return ""
	}
	return chatSignaturePrefix + base64.RawURLEncoding.EncodeToString(jsonBytes(item))
}
func decodeChatSignature(signature, model string) object {
	if model == "" || !strings.HasPrefix(signature, chatSignaturePrefix) {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(signature, chatSignaturePrefix))
	if err != nil {
		return nil
	}
	var item object
	if json.Unmarshal(b, &item) != nil || item["model"] != model {
		return nil
	}
	return item
}
func replayableReasoning(item object) object {
	if item["type"] != "reasoning" || str(item["encrypted_content"]) == "" {
		return nil
	}
	summary := []any{}
	for _, p := range arr(item["summary"]) {
		part := obj(p)
		if text, ok := part["text"].(string); ok && part["type"] == "summary_text" {
			summary = append(summary, object{"type": "summary_text", "text": text})
		}
	}
	out := object{"type": "reasoning", "summary": summary, "encrypted_content": item["encrypted_content"]}
	if id, ok := item["id"].(string); ok {
		out["id"] = id
	}
	return out
}
func reasoningSignature(item object, model string, before int) string {
	replay := replayableReasoning(item)
	if replay == nil {
		return ""
	}
	if model != "" {
		replay["kobashi_model"] = model
	}
	if before >= 0 {
		replay["kobashi_before"] = before
	}
	return responsesReasoningPrefix + base64.RawURLEncoding.EncodeToString(jsonBytes(replay))
}
func decodeResponsesReplay(signature, model string) (object, int) {
	if !strings.HasPrefix(signature, responsesReasoningPrefix) {
		return nil, -1
	}
	b, e := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(signature, responsesReasoningPrefix))
	if e != nil {
		return nil, -1
	}
	var item object
	if json.Unmarshal(b, &item) != nil {
		return nil, -1
	}
	if own := str(item["kobashi_model"]); model != "" && own != "" && own != model {
		return nil, -1
	}
	before := -1
	if n, ok := item["kobashi_before"].(float64); ok && n >= 0 && n == float64(int(n)) {
		before = int(n)
	}
	return replayableReasoning(item), before
}
func firstNumber(values ...any) float64 {
	for _, v := range values {
		if v != nil {
			return number(v)
		}
	}
	return 0
}
func messageUsage(usage object, estimate int) object {
	details := obj(usage["input_tokens_details"])
	if details == nil {
		details = obj(usage["prompt_tokens_details"])
	}
	cached := firstNumber(usage["cache_read_input_tokens"], details["cached_tokens"])
	created := firstNumber(usage["cache_creation_input_tokens"], details["cache_write_tokens"])
	return object{"input_tokens": max(0, firstNumber(usage["input_tokens"], usage["prompt_tokens"], estimate)-cached-created), "output_tokens": firstNumber(usage["output_tokens"], usage["completion_tokens"]), "cache_creation_input_tokens": created, "cache_read_input_tokens": cached}
}
func claudeMessage(id, model string, usage object) object {
	if id == "" {
		id = "msg_" + rand.Text()
	}
	return object{"type": "message", "id": id, "role": "assistant", "model": model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": usage}
}
func claudeStopReason(finish string, hasTool bool, incomplete string) string {
	if finish == "length" || (finish == "incomplete" && (incomplete == "" || incomplete == "max_output_tokens")) {
		return "max_tokens"
	}
	if finish == "content_filter" || incomplete == "content_filter" {
		return "refusal"
	}
	if hasTool || finish == "tool_calls" {
		return "tool_use"
	}
	return "end_turn"
}
func claudeToolContent(id, name string, args any) (object, error) {
	if id == "" || name == "" {
		return nil, errors.New("Copilot returned a tool call without an ID or name")
	}
	input := obj(args)
	if text, ok := args.(string); ok {
		if text == "" {
			text = "{}"
		}
		input, _ = decodeObject([]byte(text))
	} else if args == nil {
		input = object{}
	}
	if input == nil {
		return nil, fmt.Errorf("Invalid arguments for Copilot tool call '%s'", name)
	}
	return object{"type": "tool_use", "id": id, "name": name, "input": input}, nil
}
func chatReasoning(part object) string {
	for _, key := range []string{"reasoning_text", "reasoning_content", "reasoning"} {
		if s := str(part[key]); s != "" {
			return s
		}
	}
	return ""
}
func reasoningText(item object) string {
	texts := []string{}
	for _, v := range arr(item["summary"]) {
		p := obj(v)
		if p["type"] == "summary_text" || p["type"] == "reasoning_text" {
			texts = append(texts, str(p["text"]))
		}
	}
	return strings.Join(texts, "\n")
}
func upstreamClaudeError(body object, fallback string) error {
	if s := str(body["error"]); s != "" {
		return errors.New(s)
	}
	if s := str(nested(body, "error", "message")); s != "" {
		return errors.New(s)
	}
	return errors.New(fallback)
}
func translateClaudeResponse(format string, body object, model, upstreamModel string) (object, error) {
	if body["error"] != nil || body["status"] == "failed" || body["status"] == "cancelled" {
		return nil, upstreamClaudeError(body, "Copilot did not complete the response")
	}
	out := claudeMessage(str(body["id"]), model, messageUsage(obj(body["usage"]), 0))
	content := []any{}
	finish := ""
	hasTool := false
	if upstreamModel == "" {
		upstreamModel = str(body["model"])
	}
	if upstreamModel == "" {
		upstreamModel = model
	}
	if format == "responses" {
		if arr(body["output"]) == nil {
			return nil, errors.New("Copilot response is missing its output")
		}
		for _, v := range arr(body["output"]) {
			item := obj(v)
			switch item["type"] {
			case "reasoning":
				thinking, signature := reasoningText(item), reasoningSignature(item, upstreamModel, -1)
				if thinking != "" || signature != "" {
					b := object{"type": "thinking", "thinking": thinking}
					if signature != "" {
						b["signature"] = signature
					}
					content = append(content, b)
				}
			case "message":
				for _, v := range arr(item["content"]) {
					p := obj(v)
					text := ""
					if p["type"] == "refusal" {
						text = str(p["refusal"])
					} else if p["type"] == "output_text" {
						text = str(p["text"])
					}
					if text != "" {
						content = append(content, object{"type": "text", "text": text})
					}
				}
			case "function_call":
				tool, e := claudeToolContent(str(item["call_id"]), str(item["name"]), item["arguments"])
				if e != nil {
					return nil, e
				}
				content = append(content, tool)
				hasTool = true
			}
		}
		finish = str(body["status"])
	} else {
		choices := arr(body["choices"])
		if len(choices) == 0 || obj(obj(choices[0])["message"]) == nil {
			return nil, errors.New("Copilot returned no assistant message")
		}
		choice := obj(choices[0])
		part := obj(choice["message"])
		thinking, signature := chatReasoning(part), chatSignature(upstreamModel, str(part["reasoning_opaque"]), "", "")
		if thinking != "" || signature != "" {
			b := object{"type": "thinking", "thinking": thinking}
			if signature != "" {
				b["signature"] = signature
			}
			content = append(content, b)
		}
		for _, key := range []string{"content", "refusal"} {
			if text := str(part[key]); text != "" {
				content = append(content, object{"type": "text", "text": text})
			}
		}
		for _, v := range arr(part["tool_calls"]) {
			call := obj(v)
			signature := chatSignature(upstreamModel, "", str(call["id"]), str(nested(call, "extra_content", "google", "thought_signature")))
			if signature != "" {
				content = append(content, object{"type": "thinking", "thinking": "", "signature": signature})
			}
			tool, e := claudeToolContent(str(call["id"]), str(nested(call, "function", "name")), nested(call, "function", "arguments"))
			if e != nil {
				return nil, e
			}
			content = append(content, tool)
			hasTool = true
		}
		finish = str(choice["finish_reason"])
	}
	out["content"] = content
	out["stop_reason"] = claudeStopReason(finish, hasTool, str(nested(body, "incomplete_details", "reason")))
	return out, nil
}

// Blocks overlap on the upstream wire but Messages requires contiguous blocks.
// Queue all later items until the first is complete; stream its deltas immediately.
type claudeStreamBlock struct {
	chatToolIdentity
	kind, signature string
	value           strings.Builder
	// Keep deferred tool delta boundaries when the name is not yet known.
	deferredEnds         []int
	transient            bool
	sent, index, before  int
	done, closed, placed bool
}
type claudeBlockWriter struct {
	pending         []*claudeStreamBlock
	next, generated int
	send            func(string, object) error
}

func (b *claudeBlockWriter) add(kind string) *claudeStreamBlock {
	v := &claudeStreamBlock{kind: kind, index: -1}
	b.pending = append(b.pending, v)
	return v
}
func (b *claudeBlockWriter) flush() error {
	for len(b.pending) > 0 {
		v := b.pending[0]
		if !v.placed {
			v.before = b.generated
			v.placed = true
		}
		if v.kind == "tool_use" {
			if v.done {
				if _, e := claudeToolContent(v.id, v.name, v.value.String()); e != nil {
					return e
				}
			}
			if v.id == "" || v.name == "" || (!v.done && (v.value.Len() == 0 || v.pendingName)) {
				return nil
			}
		} else if v.index < 0 && v.value.Len() == 0 && v.signature == "" {
			if !v.done {
				return nil
			}
			v.closed = true
			b.pending = b.pending[1:]
			continue
		}
		if v.index < 0 {
			v.index = b.next
			b.next++
			block := object{"type": v.kind}
			switch v.kind {
			case "tool_use":
				block["id"] = v.id
				block["name"] = v.name
				block["input"] = object{}
			case "thinking":
				block["thinking"] = ""
				block["signature"] = ""
			default:
				block["text"] = ""
			}
			if e := b.send("content_block_start", object{"index": v.index, "content_block": block}); e != nil {
				return e
			}
		}
		for v.value.Len() > v.sent {
			end := v.value.Len()
			if len(v.deferredEnds) > 0 {
				end = v.deferredEnds[0]
				v.deferredEnds = v.deferredEnds[1:]
			}
			fragment := v.value.String()[v.sent:end]
			delta := object{"type": "text_delta", "text": fragment}
			if v.kind == "tool_use" {
				delta = object{"type": "input_json_delta", "partial_json": fragment}
			} else if v.kind == "thinking" {
				delta = object{"type": "thinking_delta", "thinking": fragment}
			}
			if e := b.send("content_block_delta", object{"index": v.index, "delta": delta}); e != nil {
				return e
			}
			v.sent = end
		}
		v.deferredEnds = nil
		// Chat has no snapshots for text or thinking. These bytes are already
		// on the wire, unlike Responses snapshots or tool JSON awaiting validation.
		if v.transient {
			v.value.Reset()
			v.sent = 0
		}
		if !v.done {
			return nil
		}
		if v.signature != "" {
			if e := b.send("content_block_delta", object{"index": v.index, "delta": object{"type": "signature_delta", "signature": v.signature}}); e != nil {
				return e
			}
		}
		if e := b.send("content_block_stop", object{"index": v.index}); e != nil {
			return e
		}
		if v.kind != "thinking" {
			v.value.Reset()
			b.generated++
		}
		v.closed = true
		b.pending = b.pending[1:]
	}
	return nil
}
func streamSnapshot(b *claudeStreamBlock, value string) {
	if value == "" || b.done {
		return
	}
	prior := b.value.String()
	if strings.HasPrefix(value, prior) {
		b.value.WriteString(value[len(prior):])
	} else if !strings.HasPrefix(prior, value) && b.sent == 0 {
		b.value.Reset()
		b.value.WriteString(value)
	}
}

type claudeChatTool struct {
	tool, carrier *claudeStreamBlock
	thought       string
}
type claudeChatReader struct {
	tracker chatToolTracker
	blocks  *claudeBlockWriter
	model   string
	current *claudeStreamBlock
	tools   map[int]*claudeChatTool
	finish  string
}

func (r *claudeChatReader) switchTo(kind string) *claudeStreamBlock {
	if r.current == nil || r.current.kind != kind {
		if r.current != nil {
			r.current.done = true
		}
		r.current = nil
		if kind != "" {
			r.current = r.blocks.add(kind)
			r.current.transient = true
		}
	}
	return r.current
}
func (r *claudeChatReader) receive(e object) error {
	choices := arr(e["choices"])
	if len(choices) == 0 {
		return nil
	}
	choice := obj(choices[0])
	delta := obj(choice["delta"])
	thinking := chatReasoning(delta)
	if thinking != "" || str(delta["reasoning_opaque"]) != "" {
		b := r.switchTo("thinking")
		b.value.WriteString(thinking)
		if s := str(delta["reasoning_opaque"]); s != "" {
			b.signature = chatSignature(r.model, s, "", "")
		}
	}
	if str(delta["content"]) != "" || str(delta["refusal"]) != "" {
		b := r.switchTo("text")
		b.value.WriteString(str(delta["content"]))
		b.value.WriteString(str(delta["refusal"]))
	}
	for _, v := range arr(delta["tool_calls"]) {
		call := obj(v)
		r.switchTo("")
		key := int(number(call["index"]))
		state := r.tools[key]
		if state == nil {
			state = &claudeChatTool{}
			r.tools[key] = state
		}
		if sig := str(nested(call, "extra_content", "google", "thought_signature")); sig != "" {
			state.thought = sig
			if state.carrier == nil {
				state.carrier = r.blocks.add("thinking")
			}
		}
		if state.tool == nil {
			state.tool = r.blocks.add("tool_use")
		}
		b := state.tool
		if err := r.tracker.collect(key, &b.chatToolIdentity, call); err != nil {
			return err
		}
		if state.carrier != nil && b.id != "" {
			state.carrier.signature = chatSignature(r.model, "", b.id, state.thought)
			state.carrier.done = true
		}
		args := str(nested(call, "function", "arguments"))
		if b.index < 0 && b.value.Len()+len(args) > maxChatToolArguments {
			return errors.New("pending tool arguments exceed 8 MiB")
		}
		b.value.WriteString(args)
		if args != "" && (b.id == "" || b.name == "" || b.pendingName) {
			b.deferredEnds = append(b.deferredEnds, b.value.Len())
		}
	}
	if f := str(choice["finish_reason"]); f != "" {
		r.finish = f
	}
	return nil
}
func (r *claudeChatReader) complete(doneMarker bool) (string, error) {
	if r.finish == "" && !doneMarker {
		return "", errors.New("Copilot stream ended before a completion event.")
	}
	r.switchTo("")
	for _, s := range r.tools {
		if s.tool != nil {
			s.tool.done = true
		}
		if s.carrier != nil {
			s.carrier.done = true
		}
	}
	return claudeStopReason(r.finish, len(r.tools) > 0, ""), nil
}

type claudeResponsesState struct {
	parts                    map[int]*claudeStreamBlock
	summaries                map[int]*strings.Builder
	lastSummary, syncedBytes int
	tool, reasoning          *claudeStreamBlock
	id, encrypted            string
	carried                  bool
}
type claudeResponsesReader struct {
	blocks  *claudeBlockWriter
	model   string
	outputs map[string]*claudeResponsesState
	ids     map[string]string
	hasTool bool
}

func (r *claudeResponsesReader) state(e object) (*claudeResponsesState, error) {
	id := str(e["item_id"])
	if id == "" {
		id = str(nested(e, "item", "id"))
	}
	key := ""
	if n, ok := e["output_index"]; ok {
		key = fmt.Sprint(n)
	} else {
		key = r.ids[id]
		if key == "" {
			key = id
		}
	}
	if key == "" {
		return nil, errors.New("Copilot returned an output item without an index or ID")
	}
	if id != "" {
		r.ids[id] = key
	}
	s := r.outputs[key]
	if s == nil {
		s = &claudeResponsesState{parts: map[int]*claudeStreamBlock{}, summaries: map[int]*strings.Builder{}}
		r.outputs[key] = s
	}
	return s, nil
}
func (r *claudeResponsesReader) tool(s *claudeResponsesState) *claudeStreamBlock {
	r.hasTool = true
	if s.tool == nil {
		s.tool = r.blocks.add("tool_use")
	}
	return s.tool
}
func (r *claudeResponsesReader) text(s *claudeResponsesState, i int) *claudeStreamBlock {
	if s.parts[i] == nil {
		s.parts[i] = r.blocks.add("text")
	}
	return s.parts[i]
}
func (r *claudeResponsesReader) thinking(s *claudeResponsesState) *claudeStreamBlock {
	if s.reasoning == nil {
		s.reasoning = r.blocks.add("thinking")
	}
	return s.reasoning
}
func (r *claudeResponsesReader) summary(s *claudeResponsesState, i int, value string, full bool) {
	if value == "" {
		return
	}
	b := r.thinking(s)
	if b.done {
		return
	}
	part := s.summaries[i]
	// The usual delta extends the last summary. Reconcile the complete
	// ordered snapshot only at index changes or explicit snapshots.
	if !full && part != nil && i == s.lastSummary && b.value.Len() == s.syncedBytes {
		part.WriteString(value)
		b.value.WriteString(value)
		s.syncedBytes += len(value)
		return
	}
	if part == nil {
		part = &strings.Builder{}
		s.summaries[i] = part
	}
	if full {
		part.Reset()
	}
	part.WriteString(value)
	indexes := []int{}
	for i := range s.summaries {
		indexes = append(indexes, i)
	}
	sort.Ints(indexes)
	texts := []string{}
	for _, i := range indexes {
		texts = append(texts, s.summaries[i].String())
	}
	snapshot := strings.Join(texts, "\n")
	streamSnapshot(b, snapshot)
	s.lastSummary = indexes[len(indexes)-1]
	s.syncedBytes = -1
	if b.value.String() == snapshot {
		s.syncedBytes = b.value.Len()
	}
}
func (r *claudeResponsesReader) item(s *claudeResponsesState, item object, done bool) {
	switch item["type"] {
	case "function_call":
		b := r.tool(s)
		if b.id == "" {
			b.id = str(item["call_id"])
		}
		if b.name == "" {
			b.name = str(item["name"])
		}
		streamSnapshot(b, str(item["arguments"]))
		if done && b.value.Len() != 0 {
			b.done = true
		}
	case "message":
		for i, v := range arr(item["content"]) {
			p := obj(v)
			if p["type"] != "output_text" && p["type"] != "refusal" {
				continue
			}
			b := r.text(s, i)
			value := str(p["text"])
			if p["type"] == "refusal" {
				value = str(p["refusal"])
			}
			streamSnapshot(b, value)
			if done && b.value.Len() != 0 {
				b.done = true
			}
		}
	case "reasoning":
		b := r.thinking(s)
		if s.id == "" {
			s.id = str(item["id"])
		}
		streamSnapshot(b, reasoningText(item))
		if s.encrypted == "" {
			s.encrypted = str(item["encrypted_content"])
		}
		if done {
			summaries := arr(item["summary"])
			if len(summaries) == 0 {
				summaries = []any{}
				if b.value.Len() != 0 {
					summaries = append(summaries, object{"type": "summary_text", "text": b.value.String()})
				}
			}
			if s.encrypted != "" && !s.carried {
				carrier := b
				before := -1
				if b.closed {
					carrier = r.blocks.add("thinking")
					before = b.before
				}
				carrier.signature = reasoningSignature(object{"type": "reasoning", "id": s.id, "summary": summaries, "encrypted_content": s.encrypted}, r.model, before)
				carrier.done = true
				s.carried = true
			}
			b.done = true
		}
	}
}
func (r *claudeResponsesReader) receive(e object) error {
	typ := str(e["type"])
	// Annotation, progress and other metadata must not open a Messages block
	// or require the output index that only content events need.
	switch typ {
	case "response.output_item.added", "response.output_item.done",
		"response.function_call_arguments.delta", "response.function_call_arguments.done",
		"response.output_text.delta", "response.output_text.done", "response.refusal.delta", "response.refusal.done",
		"response.content_part.added", "response.content_part.done",
		"response.reasoning_summary_text.delta", "response.reasoning_summary_text.done",
		"response.reasoning_text.delta", "response.reasoning_text.done", "response.reasoning.delta", "response.reasoning.done",
		"response.reasoning_summary_part.done":
	default:
		return nil
	}
	s, err := r.state(e)
	if err != nil {
		return err
	}
	done := strings.HasSuffix(typ, ".done")
	switch {
	case strings.HasPrefix(typ, "response.output_item."):
		r.item(s, obj(e["item"]), done)
	case strings.HasPrefix(typ, "response.function_call_arguments."):
		b := r.tool(s)
		if b.id == "" {
			b.id = str(e["call_id"])
		}
		if b.name == "" {
			b.name = str(e["name"])
		}
		if done {
			streamSnapshot(b, str(e["arguments"]))
		} else {
			b.value.WriteString(str(e["delta"]))
		}
	case strings.HasPrefix(typ, "response.output_text.") || strings.HasPrefix(typ, "response.refusal."):
		b := r.text(s, int(number(e["content_index"])))
		if done {
			value := str(e["text"])
			if value == "" {
				value = str(e["refusal"])
			}
			streamSnapshot(b, value)
		} else {
			b.value.WriteString(str(e["delta"]))
		}
	case strings.HasPrefix(typ, "response.content_part."):
		p := obj(e["part"])
		if p["type"] != "output_text" && p["type"] != "refusal" {
			return nil
		}
		b := r.text(s, int(number(e["content_index"])))
		value := str(p["text"])
		if p["type"] == "refusal" {
			value = str(p["refusal"])
		}
		streamSnapshot(b, value)
		if done && b.value.Len() != 0 {
			b.done = true
		}
	case typ == "response.reasoning_summary_part.done":
		r.summary(s, int(number(e["summary_index"])), str(nested(e, "part", "text")), true)
	default:
		index := e["summary_index"]
		if index == nil {
			index = e["content_index"]
		}
		value := str(e["delta"])
		if done {
			value = str(e["text"])
		}
		r.summary(s, int(number(index)), value, done)
	}
	return nil
}
func (r *claudeResponsesReader) complete(body object) (string, error) {
	for i, item := range arr(body["output"]) {
		s, e := r.state(object{"output_index": i, "item": item})
		if e != nil {
			return "", e
		}
		r.item(s, obj(item), true)
	}
	for _, s := range r.outputs {
		for _, b := range s.parts {
			b.done = true
		}
		if s.tool != nil {
			s.tool.done = true
		}
		if s.reasoning != nil && !s.reasoning.done {
			r.item(s, object{"type": "reasoning"}, true)
		}
	}
	return claudeStopReason(str(body["status"]), r.hasTool, str(nested(body, "incomplete_details", "reason"))), nil
}
func translateClaudeStream(format string, reader io.Reader, writer io.Writer, model, upstream string, estimate int, tools ...any) error {
	started, ended := false, false
	id := ""
	usage := messageUsage(nil, estimate)
	send := func(typ string, fields object) error {
		fields["type"] = typ
		_, err := fmt.Fprintf(writer, "event: %s\ndata: %s\n\n", typ, jsonBytes(fields))
		if f, ok := writer.(interface{ Flush() }); ok {
			f.Flush()
		}
		return err
	}
	start := func() error {
		if started {
			return nil
		}
		started = true
		return send("message_start", object{"message": claudeMessage(id, model, usage)})
	}
	blocks := &claudeBlockWriter{send: send}
	chat := &claudeChatReader{tracker: trackChatTools(tools), blocks: blocks, model: upstream, tools: map[int]*claudeChatTool{}}
	responses := &claudeResponsesReader{blocks: blocks, model: upstream, outputs: map[string]*claudeResponsesState{}, ids: map[string]string{}}
	complete := func(body object, marker bool) error {
		var reason string
		var err error
		if format == "chat" {
			reason, err = chat.complete(marker)
		} else {
			reason, err = responses.complete(body)
		}
		if err != nil {
			return err
		}
		if err = start(); err != nil {
			return err
		}
		if err = blocks.flush(); err != nil {
			return err
		}
		if err = send("message_delta", object{"delta": object{"stop_reason": reason, "stop_sequence": nil}, "usage": usage}); err != nil {
			return err
		}
		if err = send("message_stop", object{}); err != nil {
			return err
		}
		ended = true
		return nil
	}
	marker, err := readConvertedSSE(reader, func(event object) error {
		body := obj(event["response"])
		if body == nil {
			body = event
		}
		typ := str(event["type"])
		if typ == "error" || typ == "response.failed" || typ == "response.cancelled" || event["error"] != nil || body["status"] == "failed" {
			return upstreamClaudeError(body, "Copilot stream failed")
		}
		if id == "" {
			id = str(body["id"])
		}
		if obj(body["usage"]) != nil {
			usage = messageUsage(obj(body["usage"]), estimate)
		}
		if upstream == "" {
			upstream = str(body["model"])
			chat.model = upstream
			responses.model = upstream
		}
		if err := start(); err != nil {
			return err
		}
		if format != "chat" && (typ == "response.completed" || typ == "response.incomplete") {
			if body["status"] == nil {
				body["status"] = strings.TrimPrefix(typ, "response.")
			}
			if err := complete(body, false); err != nil {
				return err
			}
			return stopConvertedSSE
		}
		if format == "chat" {
			if err := chat.receive(event); err != nil {
				return err
			}
		} else if e := responses.receive(event); e != nil {
			return e
		}
		return blocks.flush()
	})
	if err == nil && !ended {
		if format == "chat" {
			err = complete(nil, marker)
		} else {
			err = errors.New("Copilot Responses stream ended without a terminal response.")
		}
	}
	if err != nil && !ended {
		_ = send("error", object{"error": object{"type": "api_error", "message": err.Error()}})
	}
	return err
}
