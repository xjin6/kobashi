package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRejectsCheckoutAndCloudScratch(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.MkdirAll(source, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(source, "scratch"), filepath.Join(root, "OneDrive - Test", "scratch"), filepath.Join(root, "Library", "CloudStorage", "provider", "scratch")} {
		if _, err := localPath(path, source); err == nil {
			t.Fatal("unsafe scratch accepted", path)
		}
	}
	if _, err := localPath(filepath.Join(root, "local", "scratch"), source); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OneDriveCommercial", filepath.Join(root, "custom-cloud"))
	if _, err := localPath(filepath.Join(root, "custom-cloud", "scratch"), source); err == nil {
		t.Fatal("cloud override accepted")
	}
}

func fixture(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPublishPreservesOtherPlatformAndUpdatesDigests(t *testing.T) {
	dist, scratch := t.TempDir(), t.TempDir()
	fixture(t, dist, map[string]string{macZIP: "old mac", "Kobashi.exe": "old windows"})
	for _, name := range []string{macZIP, "Kobashi.exe"} {
		fixture(t, scratch, map[string]string{name: "native " + name})
		if err := publishReleases(dist, map[string]string{name: filepath.Join(scratch, name)}, "", nil); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil || string(data) != "native "+name {
			t.Fatal("release copy mismatch", err)
		}
		sums, err := os.ReadFile(filepath.Join(dist, "SHA256SUMS.txt"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(sums)), "\n")
		if len(lines) != 2 {
			t.Fatal("missing platform digest", string(sums))
		}
		for _, line := range lines {
			pieces := strings.Fields(line)
			if len(pieces) != 2 {
				t.Fatal("invalid digest", line)
			}
			digest, err := checksum(filepath.Join(dist, pieces[1]))
			if err != nil || digest != pieces[0] {
				t.Fatal("digest mismatch", err)
			}
		}
		entries, err := os.ReadDir(dist)
		if err != nil || len(entries) != 3 {
			t.Fatal("intermediates published", err)
		}
	}
}

func TestFailedPublishPreservesPreviousPackage(t *testing.T) {
	dist, scratch := t.TempDir(), t.TempDir()
	fixture(t, dist, map[string]string{macZIP: "previous"})
	if err := publishReleases(dist, map[string]string{macZIP: filepath.Join(scratch, "missing.zip")}, "", nil); err == nil {
		t.Fatal("missing release accepted")
	}
	fixture(t, scratch, map[string]string{macZIP: ""})
	if err := publishReleases(dist, map[string]string{macZIP: filepath.Join(scratch, macZIP)}, "", nil); err == nil {
		t.Fatal("empty release accepted")
	}
	fixture(t, scratch, map[string]string{"Kobashi.app/Contents/Info.plist": "test"})
	if err := publishReleases(dist, map[string]string{"Kobashi.app": filepath.Join(scratch, "Kobashi.app")}, "", nil); err == nil {
		t.Fatal("intermediate bundle accepted")
	}
	data, err := os.ReadFile(filepath.Join(dist, macZIP))
	if err != nil || string(data) != "previous" {
		t.Fatal("previous release was damaged", err)
	}
}

func TestSnapshotRejectsChangesBeforePublishing(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, map[string]string{"go.mod": "module example", "package.json": "{}", "cmd/main.go": "package main", "internal/example.go": "package example", "macos/main.swift": "import Cocoa", "assets/brand.svg": "<svg/>"})
	before, err := sourceSnapshot(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = unchangedSources(before, root); err != nil {
		t.Fatal(err)
	}
	fixture(t, root, map[string]string{"internal/example.go": "package changed"})
	if err = unchangedSources(before, root); err == nil {
		t.Fatal("changed source accepted")
	}
}

func TestBuildVersionRequiresStableSemanticRelease(t *testing.T) {
	if !stableVersion.MatchString("3.1.3") {
		t.Fatal("stable release version was rejected")
	}
	for _, value := range []string{"3.1.3-beta.3", "3.1.3-rc.1", "3.1", "v3.1.3", "3.1.3+build"} {
		if stableVersion.MatchString(value) {
			t.Fatalf("prerelease or malformed version was accepted: %s", value)
		}
	}
	if got := numericVersion("3.1.3"); got != "3.1.3.0" {
		t.Fatal(got)
	}
}
