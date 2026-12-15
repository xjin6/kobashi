package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppleSiliconPackageRetiresHistoricalMacArchivesAtomically(t *testing.T) {
	root, built := t.TempDir(), t.TempDir()
	dist, records := filepath.Join(root, "custom-output"), filepath.Join(root, "records")
	previous := map[string]string{
		"Kobashi.zip":                    "old universal",
		"Kobashi-macOS.zip":              "old mac naming",
		"Kobashi-macOS-arm64.zip":        "old arm",
		"Kobashi.exe":                    "windows",
		"SHA256SUMS.txt":                 "old checksums",
		windowsZIP:                       "current windows",
		"Kobashi.app/Contents/user.txt":  "leave this alone",
		"Kobashi-macOS-x64.zip/user.txt": "unrelated directory",
	}
	fixture(t, dist, previous)
	record := "last-native-darwin-build.json"
	fixture(t, records, map[string]string{record: "old provenance"})
	fixture(t, built, map[string]string{macZIP: "new mac"})
	packages := map[string]string{macZIP: filepath.Join(built, macZIP)}
	provenance := map[string]string{record: filepath.Join(built, record)}
	if err := publishReleases(dist, packages, records, provenance); err == nil {
		t.Fatal("missing provenance accepted")
	}
	for name, expected := range previous {
		data, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil || string(data) != expected {
			t.Fatalf("previous %s changed: %q, %v", name, data, err)
		}
	}
	fixture(t, built, map[string]string{record: "new provenance"})
	if err := publishReleases(dist, packages, records, provenance); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Kobashi.zip", "Kobashi-macOS.zip", "Kobashi-macOS-arm64.zip", "SHA256SUMS.txt"} {
		if _, err := os.Lstat(filepath.Join(dist, name)); !os.IsNotExist(err) {
			t.Fatal("historical Mac archive remains", name, err)
		}
	}
	for name, want := range map[string]string{
		macZIP:                           "new mac",
		windowsZIP:                       "current windows",
		"Kobashi.app/Contents/user.txt":  "leave this alone",
		"Kobashi-macOS-x64.zip/user.txt": "unrelated directory",
	} {
		data, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s changed incorrectly: %v", name, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(records, record))
	if err != nil || string(data) != "new provenance" {
		t.Fatal("provenance not replaced", err)
	}
	checkReleaseFiles(t, dist, []string{macZIP, windowsZIP})
}

func TestSingleTargetPublishPreservesOtherInstaller(t *testing.T) {
	dist, built := t.TempDir(), t.TempDir()
	fixture(t, dist, map[string]string{macZIP: "old mac", windowsZIP: "old windows"})
	fixture(t, built, map[string]string{macZIP: "new mac", windowsZIP: "new windows"})
	if err := publishReleases(dist, map[string]string{macZIP: filepath.Join(built, macZIP)}, "", nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dist, windowsZIP)); string(data) != "old windows" {
		t.Fatal("Mac build replaced Windows")
	}
	if err := publishReleases(dist, map[string]string{windowsZIP: filepath.Join(built, windowsZIP)}, "", nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dist, macZIP)); string(data) != "new mac" {
		t.Fatal("Windows build replaced Mac")
	}
	checkReleaseFiles(t, dist, []string{macZIP, windowsZIP})
	if err := publishReleases(dist, map[string]string{"Kobashi-macOS-x64.zip": filepath.Join(built, macZIP)}, "", nil); err == nil {
		t.Fatal("retired Intel filename accepted")
	}
}

func checkReleaseFiles(t *testing.T, dist string, expected []string) {
	t.Helper()
	entries, err := os.ReadDir(dist)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, name := range expected {
		want[name] = true
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && want[entry.Name()] {
			delete(want, entry.Name())
		}
	}
	if len(want) != 0 {
		t.Fatal("missing canonical release files", want)
	}
}
