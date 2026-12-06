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

func TestTwoVerifiedMacPackagesReplaceUniversalTogether(t *testing.T) {
	root, built := t.TempDir(), t.TempDir()
	dist, records := filepath.Join(root, "custom-output"), filepath.Join(root, "records")
	previous := map[string]string{macArmZIP: "old arm", macIntelZIP: "old intel", legacyUniversalZIP: "old universal", "Kobashi.exe": "windows", "SHA256SUMS.txt": "old checksums", "Kobashi.app/Contents/user.txt": "leave this alone"}
	fixture(t, dist, previous)
	armRecord := "last-native-darwin-arm64-build.json"
	intelRecord := "last-native-darwin-amd64-build.json"
	fixture(t, records, map[string]string{armRecord: "old provenance"})
	fixture(t, built, map[string]string{macArmZIP: "new arm", armRecord: "new arm provenance"})
	packages := map[string]string{macArmZIP: filepath.Join(built, macArmZIP), macIntelZIP: filepath.Join(built, macIntelZIP)}
	provenance := map[string]string{armRecord: filepath.Join(built, armRecord), intelRecord: filepath.Join(built, intelRecord)}
	verifyPrevious := func() {
		t.Helper()
		for name, expected := range previous {
			data, err := os.ReadFile(filepath.Join(dist, name))
			if err != nil || string(data) != expected {
				t.Fatalf("previous %s changed: %q, %v", name, data, err)
			}
		}
		data, err := os.ReadFile(filepath.Join(records, armRecord))
		if err != nil || string(data) != "old provenance" {
			t.Fatal("old provenance was changed", err)
		}
	}
	if err := publishReleases(dist, packages, records, provenance); err == nil {
		t.Fatal("missing second package accepted")
	}
	verifyPrevious()
	fixture(t, built, map[string]string{macIntelZIP: "new intel"})
	if err := publishReleases(dist, packages, records, provenance); err == nil {
		t.Fatal("missing second record accepted")
	}
	verifyPrevious()
	fixture(t, built, map[string]string{intelRecord: "new intel provenance"})
	if err := publishReleases(dist, packages, records, provenance); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dist, legacyUniversalZIP)); !os.IsNotExist(err) {
		t.Fatal("legacy Universal ZIP remains", err)
	}
	for name, want := range map[string]string{macArmZIP: "new arm", macIntelZIP: "new intel", "Kobashi.exe": "windows", "Kobashi.app/Contents/user.txt": "leave this alone"} {
		data, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s changed incorrectly", name)
		}
	}
	for name, want := range map[string]string{armRecord: "new arm provenance", intelRecord: "new intel provenance"} {
		data, err := os.ReadFile(filepath.Join(records, name))
		if err != nil || string(data) != want {
			t.Fatal(name, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dist, "SHA256SUMS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(data))
	if len(fields) != 6 {
		t.Fatalf("expected three checksums: %q", data)
	}
	names := []string{}
	for i := 0; i < len(fields); i += 2 {
		if bytes, err := hex.DecodeString(fields[i]); err != nil || len(bytes) != 32 {
			t.Fatalf("bad digest %q", fields[i])
		}
		sum, err := checksum(filepath.Join(dist, fields[i+1]))
		if err != nil || sum != fields[i] {
			t.Fatal("incorrect checksum", fields[i+1])
		}
		names = append(names, fields[i+1])
	}
	slices.Sort(names)
	if !reflect.DeepEqual(names, []string{macArmZIP, macIntelZIP, "Kobashi.exe"}) {
		t.Fatal(names)
	}
}

func TestOnlyFullMacPairRetiresARegularLegacyZIP(t *testing.T) {
	dist, built := t.TempDir(), t.TempDir()
	fixture(t, dist, map[string]string{legacyUniversalZIP: "original"})
	fixture(t, built, map[string]string{macArmZIP: "arm", macIntelZIP: "intel", "Kobashi.exe": "windows"})
	for _, name := range releaseFiles {
		if err := publishReleases(dist, map[string]string{name: filepath.Join(built, name)}, "", nil); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(dist, legacyUniversalZIP)); err != nil || string(b) != "original" {
			t.Fatal("single-target build removed universal", name, err)
		}
	}
	if err := publishReleases(dist, map[string]string{legacyUniversalZIP: filepath.Join(built, macArmZIP)}, "", nil); err == nil {
		t.Fatal("universal publication accepted")
	}
	if err := os.Remove(filepath.Join(dist, legacyUniversalZIP)); err != nil {
		t.Fatal(err)
	}
	fixture(t, dist, map[string]string{legacyUniversalZIP + "/user-data": "unrelated"})
	mac := map[string]string{macArmZIP: filepath.Join(built, macArmZIP), macIntelZIP: filepath.Join(built, macIntelZIP)}
	if err := publishReleases(dist, mac, "", nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dist, legacyUniversalZIP, "user-data")); err != nil || string(b) != "unrelated" {
		t.Fatal("retired a non-regular file", err)
	}
}
