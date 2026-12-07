package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type failedOptionalWriter struct{}

func (failedOptionalWriter) Write([]byte) (int, error) { return 0, errors.New("no console") }

func TestLogFileSurvivesUnavailableGUIStderr(t *testing.T) {
	var file bytes.Buffer
	data := []byte("safe diagnostic\n")
	n, err := logWriter(&file, failedOptionalWriter{}).Write(data)
	if err != nil || n != len(data) || !bytes.Equal(file.Bytes(), data) {
		t.Fatal(n, err, file.String())
	}
}

func isolatedPortOffset(t *testing.T) int {
	t.Helper()
	for offset := 20000; offset < 35000; offset += 7 {
		listeners := []net.Listener{}
		ok := true
		for port := 18921 + offset; port <= 18925+offset; port++ {
			listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				ok = false
				break
			}
			listeners = append(listeners, listener)
		}
		for _, listener := range listeners {
			_ = listener.Close()
		}
		if ok {
			return offset
		}
	}
	t.Fatal("could not reserve five isolated ports")
	return 0
}

func TestPackagedHeadlessQuitReleasesPortsAndWritesShutdownLog(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows packaged lifecycle check")
	}
	binary := os.Getenv("KOBASHI_PACKAGED_BINARY")
	if binary == "" {
		t.Skip("set KOBASHI_PACKAGED_BINARY to the candidate EXE")
	}
	offset, home, token := isolatedPortOffset(t), t.TempDir(), "isolated-control-token"
	controlPort := 18922 + offset
	command := exec.Command(binary, "--no-open", "--home", home, "--port-offset", fmt.Sprint(offset), "--no-startup-registration")
	command.Env = append(os.Environ(), "KOBASHI_CONTROL_TOKEN="+token)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: time.Second}
	ready := false
	for i := 0; i < 80; i++ {
		request, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/status", controlPort), nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := client.Do(request)
		if err == nil {
			_, _ = io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if response.StatusCode == 200 {
				ready = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatal("candidate did not open its isolated control listener", stderr.String())
	}
	request, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/quit", controlPort), strings.NewReader("{}"))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.StatusCode)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("candidate did not exit after its authenticated Quit request")
	}
	for port := 18921 + offset; port <= 18925+offset; port++ {
		connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
		if err == nil {
			connection.Close()
			t.Fatal("listener remains after Quit", port)
		}
	}
	logData, err := os.ReadFile(filepath.Join(home, ".kobashi", "kobashi.log"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(logData)
	for _, phase := range []string{"shutdown: cancelling", "shutdown: closing", "shutdown: workers stopped", "shutdown: complete"} {
		if !strings.Contains(text, phase) {
			t.Fatal("shutdown log is missing phase", phase, text)
		}
	}
}

func TestBridgeLifetimeCancelsWhenOwnerExits(t *testing.T) {
	var alive atomic.Bool
	alive.Store(true)
	ctx, cancel := bridgeLifetime(t.Context(), 42, time.Millisecond, func(pid int) bool { return pid == 42 && alive.Load() })
	defer cancel()
	select {
	case <-ctx.Done():
		t.Fatal("live bridge was cancelled")
	case <-time.After(5 * time.Millisecond):
	}
	alive.Store(false)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("dead bridge did not cancel its helper")
	}
}
