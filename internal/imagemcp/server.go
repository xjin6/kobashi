// Package imagemcp implements the bundled, local-only image tool. It deliberately
// has no access to the GitHub session, Codex account, or desktop lifecycle.
package imagemcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const MaxReference = 20 << 20
const MaxTotalReferences = 80 << 20
const MaxOutput = 32 << 20
const MaxResponse = (MaxOutput*4+2)/3 + 2<<20

type value = map[string]any
type Options struct {
	Home, Gateway, Version string
	Client                 *http.Client
	Timeout                time.Duration
}
type Tool struct {
	options Options
	output  string
	client  *http.Client
}

var Description = "Generate or edit an image through Kobashi's GitHub Copilot image model. Use this directly when the user asks to create, draw, render, restyle, or edit an image. It needs neither OPENAI_API_KEY nor a third-party plugin. The result includes a preview and a saved local file."
var Schema = value{"type": "object", "properties": value{
	"prompt":                 value{"type": "string", "description": "A precise description of the image to generate or the edit to apply."},
	"referenced_image_paths": value{"type": "array", "maxItems": 5, "items": value{"type": "string"}, "description": "Optional PNG, JPEG, or WebP paths under ~/.kobashi/generated_images only (maximum 5). Copy any project image there with normal permission-controlled file tools first."},
	"transparent_background": value{"type": "boolean", "default": false},
	"quality":                value{"type": "string", "enum": []string{"low", "medium", "high", "auto"}, "default": "auto"},
	"size":                   value{"type": "string", "default": "auto", "description": "Image size: auto or WIDTHxHEIGHT within supported limits."},
}, "required": []string{"prompt"}, "additionalProperties": false}

func New(options Options) (*Tool, error) {
	if options.Home == "" {
		h, e := os.UserHomeDir()
		if e != nil {
			return nil, e
		}
		options.Home = h
	}
	if options.Gateway == "" {
		options.Gateway = "http://127.0.0.1:18921/v1"
	}
	absolute, err := filepath.Abs(options.Home)
	if err != nil {
		return nil, err
	}
	options.Home = absolute
	u, e := url.Parse(options.Gateway)
	if e != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("image MCP gateway must be a loopback HTTP URL")
	}
	if options.Timeout <= 0 {
		options.Timeout = 10 * time.Minute
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	if options.Client != nil {
		copy := *options.Client
		client = &copy
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("image redirects are disabled") }
	return &Tool{options, filepath.Join(options.Home, ".kobashi", "generated_images"), client}, nil
}

type arguments struct {
	prompt, quality, size string
	transparent           bool
	paths                 []string
}

var sizePattern = regexp.MustCompile(`^(\d{2,4})x(\d{2,4})$`)

func validate(raw value) (arguments, error) {
	a := arguments{quality: "auto", size: "auto"}
	p, _ := raw["prompt"].(string)
	a.prompt = strings.TrimSpace(p)
	if a.prompt == "" {
		return a, errors.New("prompt is required")
	}
	if len(utf16.Encode([]rune(a.prompt))) > 32000 {
		return a, errors.New("prompt exceeds 32000 characters")
	}
	if q, ok := raw["quality"]; ok {
		a.quality, _ = q.(string)
	}
	if a.quality != "low" && a.quality != "medium" && a.quality != "high" && a.quality != "auto" {
		return a, errors.New("quality must be low, medium, high, or auto")
	}
	if b, ok := raw["transparent_background"]; ok {
		var valid bool
		a.transparent, valid = b.(bool)
		if !valid {
			return a, errors.New("transparent_background must be a boolean")
		}
	}
	if s, ok := raw["size"]; ok && s != nil && s != "" {
		var valid bool
		a.size, valid = s.(string)
		if !valid {
			return a, errors.New("size must be auto or WIDTHxHEIGHT")
		}
	}
	if a.size != "auto" {
		m := sizePattern.FindStringSubmatch(a.size)
		if m == nil {
			return a, errors.New("size must be auto or WIDTHxHEIGHT")
		}
		w, _ := strconv.Atoi(m[1])
		h, _ := strconv.Atoi(m[2])
		pixels := w * h
		if w == 0 || h == 0 || w%16 != 0 || h%16 != 0 || w > 3840 || h > 3840 || w > 3*h || h > 3*w || pixels < 655360 || pixels > 8294400 {
			return a, errors.New("size is outside the supported image dimensions")
		}
		a.size = fmt.Sprintf("%dx%d", w, h)
	}
	if v, ok := raw["referenced_image_paths"]; ok {
		paths, ok := v.([]any)
		if !ok {
			return a, errors.New("referenced_image_paths must contain local path strings")
		}
		if len(paths) > 5 {
			return a, errors.New("referenced_image_paths supports at most 5 images")
		}
		for _, v := range paths {
			p, ok := v.(string)
			if !ok || strings.TrimSpace(p) == "" {
				return a, errors.New("referenced_image_paths must contain local path strings")
			}
			absolute, e := filepath.Abs(p)
			if e != nil {
				return a, e
			}
			a.paths = append(a.paths, absolute)
		}
	}
	return a, nil
}

func format(b []byte) (mime, ext string) {
	switch {
	case len(b) >= 8 && bytes.Equal(b[:8], []byte{137, 80, 78, 71, 13, 10, 26, 10}):
		return "image/png", "png"
	case len(b) >= 3 && bytes.Equal(b[:3], []byte{255, 216, 255}):
		return "image/jpeg", "jpg"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp", "webp"
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "image/gif", "gif"
	}
	return "", ""
}

func limited(r io.Reader, limit int64) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, limit+1))
	if e == nil && int64(len(b)) > limit {
		e = errors.New("image data exceeds the local size limit")
	}
	return b, e
}
func (t *Tool) references(ctx context.Context, paths []string) ([]value, error) {
	images := []value{}
	if len(paths) == 0 {
		return images, nil
	}
	rootPath, e := filepath.EvalSymlinks(t.output)
	if e != nil {
		return nil, errors.New("Kobashi generated-image directory is unavailable for editing")
	}
	root, e := os.OpenRoot(rootPath)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	var total int64
	for _, p := range paths {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		real, e := filepath.EvalSymlinks(p)
		if e != nil {
			return nil, fmt.Errorf("reference image is unavailable: %s", p)
		}
		rel, e := filepath.Rel(rootPath, real)
		if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return nil, errors.New("reference images must come from the Kobashi generated-image directory")
		}
		// OpenRoot also prevents symlink escapes between checking and opening.
		f, e := root.Open(rel)
		if e != nil {
			return nil, e
		}
		info, e := f.Stat()
		if e != nil {
			f.Close()
			return nil, e
		}
		if !info.Mode().IsRegular() || info.Size() > MaxReference {
			f.Close()
			return nil, errors.New("reference image must be a regular file of at most 20 MiB")
		}
		b, e := limited(f, MaxReference)
		f.Close()
		if e != nil {
			return nil, e
		}
		total += int64(len(b))
		if total > MaxTotalReferences {
			return nil, errors.New("reference images exceed the combined 80 MiB limit")
		}
		mime, _ := format(b)
		if mime == "" || mime == "image/gif" {
			return nil, errors.New("reference image must be PNG, JPEG, or WebP")
		}
		images = append(images, value{"image_url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)})
	}
	return images, nil
}

func toolError(err error) value {
	return value{"isError": true, "content": []value{{"type": "text", "text": "Kobashi image generation failed: " + err.Error()}}}
}
func (t *Tool) Call(ctx context.Context, raw value) value {
	result, err := t.generate(ctx, raw)
	if err != nil {
		return toolError(err)
	}
	return result
}
func (t *Tool) generate(parent context.Context, raw value) (value, error) {
	ctx, cancel := context.WithTimeout(parent, t.options.Timeout)
	defer cancel()
	a, e := validate(raw)
	if e != nil {
		return nil, e
	}
	images, e := t.references(ctx, a.paths)
	if e != nil {
		return nil, e
	}
	background := "opaque"
	if a.transparent {
		background = "transparent"
	}
	body := value{"model": "gpt-image-2", "prompt": a.prompt, "n": 1, "quality": a.quality, "size": a.size, "background": background}
	endpoint := "images/generations"
	if len(images) > 0 {
		endpoint = "images/edits"
		body["images"] = images
	}
	b, e := json.Marshal(body)
	if e != nil {
		return nil, e
	}
	r, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(t.options.Gateway, "/")+"/"+endpoint, bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "application/json")
	response, e := t.client.Do(r)
	if e != nil {
		return nil, e
	}
	defer response.Body.Close()
	if response.ContentLength > MaxResponse {
		return nil, errors.New("image response exceeds the local size limit")
	}
	data, e := limited(response.Body, MaxResponse)
	if e != nil {
		return nil, e
	}
	var payload struct {
		Data []struct {
			B64        string `json:"b64_json"`
			Generation any    `json:"generation_id"`
		} `json:"data"`
		Error                                     struct{ Message string } `json:"error"`
		Message, Model, Quality, Size, Background string
	}
	if json.Unmarshal(data, &payload) != nil {
		return nil, fmt.Errorf("Kobashi image gateway returned invalid JSON (HTTP %d)", response.StatusCode)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message := payload.Error.Message
		if message == "" {
			message = payload.Message
		}
		if message == "" {
			message = fmt.Sprintf("Kobashi image gateway returned HTTP %d", response.StatusCode)
		}
		if len(message) > 1000 {
			message = message[:1000]
		}
		return nil, errors.New(message)
	}
	if len(payload.Data) == 0 || payload.Data[0].B64 == "" {
		return nil, errors.New("image response did not contain image data")
	}
	encoded := payload.Data[0].B64
	if len(encoded)*3/4 > MaxOutput+2 {
		return nil, errors.New("generated image exceeds 32 MiB")
	}
	image, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil {
		return nil, errors.New("invalid image base64")
	}
	if len(image) == 0 || len(image) > MaxOutput {
		return nil, errors.New("generated image exceeds 32 MiB")
	}
	mime, ext := format(image)
	if mime == "" {
		return nil, errors.New("generated image has an unsupported file format")
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = os.MkdirAll(t.output, 0700); e != nil {
		return nil, e
	}
	info, e := os.Lstat(t.output)
	if e != nil {
		return nil, e
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("Kobashi generated-image directory must be a real directory")
	}
	root, e := os.OpenRoot(t.output)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	name := "kobashi-image-" + time.Now().UTC().Format("2006-01-02T15-04-05.000Z") + "-" + rand.Text() + "." + ext
	f, e := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return nil, e
	}
	_, writeErr := f.Write(image)
	closeErr := f.Close()
	if e = errors.Join(writeErr, closeErr); e != nil {
		_ = root.Remove(name)
		return nil, e
	}
	destination := filepath.Join(t.output, name)
	if payload.Quality == "" {
		payload.Quality = a.quality
	}
	if payload.Size == "" {
		payload.Size = a.size
	}
	if payload.Background == "" {
		payload.Background = background
	}
	if payload.Model == "" {
		payload.Model = response.Header.Get("X-Kobashi-Image-Model")
		if payload.Model == "" {
			payload.Model = "unknown"
		}
	}
	return value{"isError": false, "content": []value{{"type": "text", "text": "Generated image saved to " + destination}, {"type": "image", "data": encoded, "mimeType": mime}}, "structuredContent": value{"saved_path": destination, "model": payload.Model, "quality": payload.Quality, "size": payload.Size, "background": payload.Background, "generation_id": payload.Data[0].Generation}}, nil
}

func rpcError(id any, code int, message string) value {
	return value{"jsonrpc": "2.0", "id": id, "error": value{"code": code, "message": message}}
}
func rpcResult(id, result any) value { return value{"jsonrpc": "2.0", "id": id, "result": result} }
func idKey(id any) string            { b, _ := json.Marshal(id); return string(b) }

// Run processes newline-delimited JSON-RPC concurrently so cancellation remains
// responsive throughout an image response body. EOF cancels all pending calls.
func Run(parent context.Context, input io.Reader, output io.Writer, options Options) error {
	tool, e := New(options)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var outputMu, pendingMu sync.Mutex
	var wg sync.WaitGroup
	inflight := map[string]context.CancelFunc{}
	write := func(v value) { outputMu.Lock(); defer outputMu.Unlock(); _ = json.NewEncoder(output).Encode(v) }
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	lines := make(chan []byte)
	scanErr := make(chan error, 1)
	go func() {
		defer close(lines)
		for scanner.Scan() {
			line := append([]byte(nil), scanner.Bytes()...)
			select {
			case lines <- line:
			case <-ctx.Done():
				return
			}
		}
		scanErr <- scanner.Err()
	}()
	for {
		var line []byte
		select {
		case <-ctx.Done():
			cancel()
			wg.Wait()
			return nil
		case value, ok := <-lines:
			if !ok {
				cancel()
				wg.Wait()
				return <-scanErr
			}
			line = value
		}
		if strings.TrimSpace(string(line)) == "" {
			continue
		}
		var message value
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.UseNumber()
		if decoder.Decode(&message) != nil || decoder.Decode(new(any)) != io.EOF {
			write(rpcError(nil, -32700, "Parse error"))
			continue
		}
		id, hasID := message["id"]
		if message == nil || message["jsonrpc"] != "2.0" {
			write(rpcError(id, -32600, "Invalid Request"))
			continue
		}
		params, _ := message["params"].(map[string]any)
		if message["method"] == "notifications/cancelled" {
			pendingMu.Lock()
			if c := inflight[idKey(params["requestId"])]; c != nil {
				c()
			}
			pendingMu.Unlock()
			continue
		}
		if !hasID {
			continue
		}
		switch message["method"] {
		case "initialize":
			protocol, _ := params["protocolVersion"].(string)
			if protocol == "" {
				protocol = "2025-03-26"
			}
			write(rpcResult(id, value{"protocolVersion": protocol, "capabilities": value{"tools": value{"listChanged": false}}, "serverInfo": value{"name": "kobashi_image", "version": options.Version}}))
		case "ping":
			write(rpcResult(id, value{}))
		case "tools/list":
			write(rpcResult(id, value{"tools": []value{{"name": "imagegen", "title": "Kobashi Image Generation", "description": Description, "inputSchema": Schema}}}))
		case "tools/call":
			if params["name"] != "imagegen" {
				write(rpcError(id, -32602, "Unknown tool"))
				continue
			}
			args, _ := params["arguments"].(map[string]any)
			callCtx, callCancel := context.WithCancel(ctx)
			key := idKey(id)
			pendingMu.Lock()
			_, duplicate := inflight[key]
			if !duplicate {
				inflight[key] = callCancel
			}
			pendingMu.Unlock()
			if duplicate {
				callCancel()
				write(rpcError(id, -32600, "Duplicate in-flight request id"))
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer callCancel()
				result := tool.Call(callCtx, args)
				pendingMu.Lock()
				delete(inflight, key)
				pendingMu.Unlock()
				write(rpcResult(id, result))
			}()
		default:
			write(rpcError(id, -32601, "Method not found"))
		}
	}
}
