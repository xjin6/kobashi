package main

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAppleSiliconPackageRetiresHistoricalMacArchivesAtomically(t *testing.T) {
	root, built := t.TempDir(), t.TempDir()
	dist, records := filepath.Join(root, "custom-output"), filepath.Join(root, "records")
	previous := map[string]string{
		"Kobashi.zip":                    "old universal",
		"Kobashi-macOS-arm64.zip":        "old arm",
		"Kobashi.exe":                    "windows",
		"SHA256SUMS.txt":                 "old checksums",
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
	for _, name := range []string{"Kobashi.zip", "Kobashi-macOS-arm64.zip"} {
		if _, err := os.Lstat(filepath.Join(dist, name)); !os.IsNotExist(err) {
			t.Fatal("historical Mac archive remains", name, err)
		}
	}
	for name, want := range map[string]string{
		macZIP:                           "new mac",
		"Kobashi.exe":                    "windows",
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
	checkReleaseSums(t, dist, []string{macZIP, "Kobashi.exe"})
}

func TestSingleTargetPublishPreservesOtherInstaller(t *testing.T) {
	dist, built := t.TempDir(), t.TempDir()
	fixture(t, dist, map[string]string{macZIP: "old mac", "Kobashi.exe": "old windows"})
	fixture(t, built, map[string]string{macZIP: "new mac", "Kobashi.exe": "new windows"})
	if err := publishReleases(dist, map[string]string{macZIP: filepath.Join(built, macZIP)}, "", nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dist, "Kobashi.exe")); string(data) != "old windows" {
		t.Fatal("Mac build replaced Windows")
	}
	if err := publishReleases(dist, map[string]string{"Kobashi.exe": filepath.Join(built, "Kobashi.exe")}, "", nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dist, macZIP)); string(data) != "new mac" {
		t.Fatal("Windows build replaced Mac")
	}
	checkReleaseSums(t, dist, []string{macZIP, "Kobashi.exe"})
	if err := publishReleases(dist, map[string]string{"Kobashi-macOS-x64.zip": filepath.Join(built, macZIP)}, "", nil); err == nil {
		t.Fatal("retired Intel filename accepted")
	}
}

func checkReleaseSums(t *testing.T, dist string, expected []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dist, "SHA256SUMS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(data))
	if len(fields) != len(expected)*2 {
		t.Fatalf("unexpected checksums: %q", data)
	}
	names := []string{}
	for i := 0; i < len(fields); i += 2 {
		if bytes, err := hex.DecodeString(fields[i]); err != nil || len(bytes) != 32 {
			t.Fatalf("bad digest %q", fields[i])
		}
		sum, err := checksum(filepath.Join(dist, fields[i+1]))
		if err != nil || sum != fields[i] {
			t.Fatal("incorrect checksum", fields[i+1], err)
		}
		names = append(names, fields[i+1])
	}
	slices.Sort(names)
	slices.Sort(expected)
	if !reflect.DeepEqual(names, expected) {
		t.Fatal(names, expected)
	}
}
