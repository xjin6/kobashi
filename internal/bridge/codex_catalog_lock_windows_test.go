//go:build windows

package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestWindowsCodexCatalogReaderWithoutDeleteShareDoesNotDisableBridge(t *testing.T) {
	a := reliabilityApp(t, nil)
	a.state.Codex = false
	a.options.Executable = `C:\Program Files\Kobashi\Kobashi.exe`
	configPath := filepath.Join(a.options.CodexHome, "config.toml")
	baseline := "model_provider = 'openai'\r\n[plugins.mine]\r\nenabled = true\r\n"
	legacy := injectConfigOptions(baseline, a.options.Ports.Codex, a.path("codex-model-catalog.json"), true,
		a.options.Executable, []string{"--image-mcp", "--bridge-pid", "313"})
	if err := writeAtomic(configPath, []byte(legacy)); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(configPath+".bak", []byte(baseline)); err != nil {
		t.Fatal(err)
	}
	setVerifiedModels(a, []object{compatibleModel("gpt-test")})
	path := a.path("codex-model-catalog.json")
	createFile := syscall.NewLazyDLL("kernel32.dll").NewProc("CreateFileW")
	handle, _, openErr := createFile.Call(
		uintptr(unsafe.Pointer(wide(path))),
		0x80000000, // GENERIC_READ
		0x1|0x2,    // FILE_SHARE_READ | FILE_SHARE_WRITE, deliberately no DELETE
		0,
		3, // OPEN_EXISTING
		0x80,
		0,
	)
	if handle == ^uintptr(0) {
		t.Fatal(openErr)
	}
	result := controlCall(a, "/api/toggle-codex", object{})
	status := decodedServiceResponse(t, result)
	if result.Code != 200 || !a.snapshot().Codex || !a.models.deferredCatalog() ||
		nested(status, "providers", "codex", "phase") != "needs_restart" {
		t.Fatalf("occupied picker disabled Codex: HTTP %d %s", result.Code, result.Body)
	}
	syscall.NewLazyDLL("kernel32.dll").NewProc("CloseHandle").Call(handle)
	deferred, err := a.models.retryDeferredCatalog()
	if err != nil || deferred {
		t.Fatal("picker did not publish after the Windows reader closed", deferred, err)
	}
	if err = a.restoreCodex(); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(configPath)
	if err != nil || !strings.Contains(string(restored), "model_provider = 'openai'") ||
		!strings.Contains(string(restored), "[plugins.mine]") || strings.Contains(string(restored), "model_providers.kobashi") {
		t.Fatal("3.1.3 upgrade state did not restore surgically", err, string(restored))
	}
}
