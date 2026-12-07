package imagemcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var png = append([]byte{137, 80, 78, 71, 13, 10, 26, 10}, []byte("original provenance bytes")...)

func TestImageGenerationEditAndOriginalBytes(t *testing.T) {
	var payload value
	var endpoint string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		endpoint = r.URL.Path
		if r.Header.Get("Authorization") != "" {
			t.Error("MCP must not send credentials")
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		_ = json.NewEncoder(w).Encode(value{"data": []value{{"b64_json": base64.StdEncoding.EncodeToString(png)}}})
	}))
	defer up.Close()
	tool, e := New(Options{Home: t.TempDir(), Gateway: up.URL + "/v1"})
	if e != nil {
		t.Fatal(e)
	}
	r := tool.Call(context.Background(), value{"prompt": "test", "quality": "high", "size": "1024x1024", "transparent_background": true})
	if r["isError"] != false {
		t.Fatal(r)
	}
	meta := r["structuredContent"].(value)
	path := meta["saved_path"].(string)
	actual, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(actual, png) {
		t.Fatal("image bytes changed", e)
	}
	info, _ := os.Stat(path)
	// Go reports synthesized 0666 mode bits on Windows; that is not an ACL
	// check. Keep the Unix permission assertion and the byte checks everywhere.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
	if endpoint != "/v1/images/generations" || payload["model"] != "gpt-image-2" || payload["background"] != "transparent" {
		t.Fatal(endpoint, payload)
	}
	r = tool.Call(context.Background(), value{"prompt": "edit", "referenced_image_paths": []any{path}})
	if r["isError"] != false || endpoint != "/v1/images/edits" {
		t.Fatal(r, endpoint)
	}
	image := payload["images"].([]any)[0].(map[string]any)
	if image["image_url"] != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png) {
		t.Fatal(image)
	}
}
func TestReferenceBoundariesAndSymlinks(t *testing.T) {
	home := t.TempDir()
	tool, _ := New(Options{Home: home})
	if e := os.MkdirAll(tool.output, 0700); e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(home, "outside.png")
	if e := os.WriteFile(outside, png, 0600); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(tool.output, "escape.png")
	if e := os.Symlink(outside, link); e != nil {
		t.Skip(e)
	}
	for _, p := range []string{outside, link, tool.output} {
		if _, e := tool.references(context.Background(), []string{p}); e == nil {
			t.Fatal("unsafe reference accepted", p)
		}
	}
	large := filepath.Join(tool.output, "large.png")
	f, e := os.Create(large)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(MaxReference + 1); e != nil {
		t.Fatal(e)
	}
	f.Close()
	if _, e = tool.references(context.Background(), []string{large}); e == nil {
		t.Fatal("oversized reference accepted")
	}
}
func TestValidationAndRedirects(t *testing.T) {
	for _, args := range []value{{}, {"prompt": "x", "size": "1x1"}, {"prompt": "x", "size": "3840x3840"}, {"prompt": "x", "size": 25}, {"prompt": "x", "quality": "ultra"}, {"prompt": "x", "transparent_background": "yes"}, {"prompt": "x", "referenced_image_paths": []any{"a", "b", "c", "d", "e", "f"}}} {
		if _, e := validate(args); e == nil {
			t.Fatal(args)
		}
	}
	for _, url := range []string{"https://remote.example/v1", "http://remote.example/v1", "http://user@localhost/v1"} {
		if _, e := New(Options{Gateway: url}); e == nil {
			t.Fatal("nonlocal gateway accepted", url)
		}
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; http.Redirect(w, r, "/target", 302) }))
	defer server.Close()
	tool, _ := New(Options{Home: t.TempDir(), Gateway: server.URL})
	r := tool.Call(context.Background(), value{"prompt": "x"})
	if r["isError"] != true || calls != 1 {
		t.Fatal(r, calls)
	}
}
func TestResponseBodyTimeoutAndBounds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	tool, _ := New(Options{Home: t.TempDir(), Gateway: server.URL, Timeout: 50 * time.Millisecond})
	start := time.Now()
	if r := tool.Call(context.Background(), value{"prompt": "x"}); r["isError"] != true || time.Since(start) > time.Second {
		t.Fatal("body timeout failed", r)
	}
	if _, e := limited(strings.NewReader("12345"), 4); e == nil {
		t.Fatal("unknown length was not bounded")
	}
}
func TestStdioCancellationAndRecovery(t *testing.T) {
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(entered)
		<-r.Context().Done()
		close(cancelled)
	}))
	defer server.Close()
	in, writer := io.Pipe()
	out, reader := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Run(context.Background(), in, reader, Options{Home: t.TempDir(), Gateway: server.URL, Version: "test"})
		reader.Close()
	}()
	replies := make(chan value, 10)
	go func() {
		scanner := bufio.NewScanner(out)
		for scanner.Scan() {
			var r value
			_ = json.Unmarshal(scanner.Bytes(), &r)
			replies <- r
		}
	}()
	send := func(s string) {
		t.Helper()
		if _, e := io.WriteString(writer, s+"\n"); e != nil {
			t.Fatal(e)
		}
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	if r := <-replies; r["result"].(map[string]any)["serverInfo"].(map[string]any)["name"] != "kobashi_image" {
		t.Fatal(r)
	}
	send(`{"jsonrpc":"2.0","id":"image","method":"tools/call","params":{"name":"imagegen","arguments":{"prompt":"x"}}}`)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("request never entered")
	}
	send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"image"}}`)
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("request was not cancelled")
	}
	if r := <-replies; r["result"].(map[string]any)["isError"] != true {
		t.Fatal(r)
	}
	send(`{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if r := <-replies; r["error"] != nil {
		t.Fatal(r)
	}
	send(`bad-json`)
	if r := <-replies; r["error"].(map[string]any)["code"] != float64(-32700) {
		t.Fatal(r)
	}
	writer.Close()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
}

func TestStdioReturnsWhenBridgeContextEndsWithInputStillOpen(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, reader, io.Discard, Options{Home: t.TempDir(), Gateway: "http://127.0.0.1:1/v1", Version: "test"})
	}()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stdio helper remained blocked on Codex stdin after its bridge ended")
	}
}
