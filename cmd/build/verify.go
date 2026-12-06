package main

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
)

func sourceSnapshot(root string) (map[string]string, error) {
	snapshot := map[string]string{}
	entries := []string{"go.mod", "package.json", "cmd", "internal", "macos", "assets"}
	if _, err := os.Stat(filepath.Join(root, "go.sum")); err == nil {
		entries = append(entries, "go.sum")
	}
	for _, entry := range entries {
		err := filepath.WalkDir(filepath.Join(root, entry), func(path string, info os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			if !info.Type().IsRegular() {
				return fmt.Errorf("non-regular build source: %s", path)
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			sum, err := checksum(path)
			if err != nil {
				return err
			}
			snapshot[filepath.ToSlash(rel)] = sum
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return snapshot, nil
}

func unchangedSources(before map[string]string, root string) error {
	after, err := sourceSnapshot(root)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return errors.New("source changed during native packaging; rebuild before publishing")
	}
	return nil
}

func verifyRuntime(workspace string, env []string, binaryPath, version string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binaryPath, "--self-test")
	cmd.Dir = workspace
	cmd.Env = env
	data, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("native self-test: %w: %s", err, data)
	}
	var result struct {
		Version string `json:"version"`
		Runtime string `json:"runtime"`
		Native  bool   `json:"native"`
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return fmt.Errorf("native self-test JSON: %w", err)
	}
	if result.Version != version || result.Runtime != "go" || !result.Native {
		return fmt.Errorf("unexpected native self-test: %s", data)
	}
	return nil
}

func verifyMac(workspace string, env []string, app, version string, selfTest bool) error {
	executables := []struct {
		path string
		cpu  macho.Cpu
	}{
		{filepath.Join(app, "Contents", "Resources", "bin", "kobashi-arm64"), macho.CpuArm64},
		{filepath.Join(app, "Contents", "Resources", "bin", "kobashi-x64"), macho.CpuAmd64},
	}
	launcher := filepath.Join(app, "Contents", "MacOS", "kobashi")
	fat, err := macho.OpenFat(launcher)
	if err != nil {
		return err
	}
	architectures := map[macho.Cpu]bool{}
	for _, arch := range fat.Arches {
		architectures[arch.Cpu] = true
	}
	fat.Close()
	if len(architectures) != 2 || !architectures[macho.CpuArm64] || !architectures[macho.CpuAmd64] {
		return errors.New("Cocoa launcher must include arm64 and x86_64")
	}
	for _, entry := range executables {
		file, err := macho.Open(entry.path)
		if err != nil {
			return err
		}
		cpu := file.Cpu
		file.Close()
		if cpu != entry.cpu {
			return fmt.Errorf("wrong architecture: %s", entry.path)
		}
		info, err := buildinfo.ReadFile(entry.path)
		if err != nil || info.Path != "github.com/xjin6/kobashi/cmd/kobashi" {
			return fmt.Errorf("missing Go native core identity: %s (%v)", entry.path, err)
		}
	}
	for _, path := range []string{launcher, executables[0].path, executables[1].path} {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.Mode().Perm() != 0755 {
			return fmt.Errorf("executable permissions are not 755: %s", path)
		}
	}
	if err = run(workspace, env, "codesign", "--verify", "--deep", "--strict", app); err != nil {
		return err
	}
	if selfTest {
		index := 0
		if runtime.GOARCH == "amd64" {
			index = 1
		}
		if err = verifyRuntime(workspace, env, executables[index].path, version); err != nil {
			return err
		}
	}
	return nil
}

func verifyWindows(path, version string) error {
	f, err := pe.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	header, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || !ok || header.Subsystem != 2 {
		return errors.New("Windows release must be an x64 GUI PE executable")
	}
	section := f.Section(".rsrc")
	if section == nil {
		return errors.New("Windows release is missing native resources")
	}
	data, err := section.Data()
	if err != nil {
		return err
	}
	if len(data) < 16 {
		return errors.New("invalid Windows resources")
	}
	named, ids := int(binary.LittleEndian.Uint16(data[12:])), int(binary.LittleEndian.Uint16(data[14:]))
	if named != 0 || ids < 4 || 16+ids*8 > len(data) {
		return errors.New("invalid Windows resource directory")
	}
	kinds := map[uint32]bool{}
	for i := 0; i < ids; i++ {
		kinds[binary.LittleEndian.Uint32(data[16+i*8:])] = true
	}
	for _, kind := range []uint32{3, 14, 16, 24} {
		if !kinds[kind] {
			return fmt.Errorf("missing Windows resource type %d", kind)
		}
	}
	units := utf16.Encode([]rune(version + "\x00"))
	encoded := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(encoded[i*2:], u)
	}
	if !bytes.Contains(data, encoded) || !bytes.Contains(data, []byte(`version="`+numericVersion(version)+`"`)) {
		return errors.New("Windows version or manifest mismatch")
	}
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return err
	}
	if info.Path != "github.com/xjin6/kobashi/cmd/kobashi" || !strings.HasPrefix(info.GoVersion, "go1.") {
		return errors.New("Windows release is not the native Go core")
	}
	return nil
}

func recordBuild(source, destination, name, target, version string, sources map[string]string, created time.Time) error {
	file := filepath.Join(destination, name)
	sum, err := checksum(file)
	if err != nil {
		return err
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	value := map[string]any{"product": "Kobashi", "version": version, "target": target, "createdUTC": created.Format(time.RFC3339), "file": name, "bytes": info.Size(), "sha256": sum, "sources": sources, "sourceUnchangedDuringBuild": true, "native": true, "runtime": "go", "host": runtime.GOOS + "/" + runtime.GOARCH, "runtimeSelfTest": target == runtime.GOOS, "released": false}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	output := filepath.Join(source, "output")
	if err = os.MkdirAll(output, 0700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(output, ".native-build-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(append(data, '\n'))
	closeErr := temporary.Close()
	if err = errors.Join(err, closeErr); err != nil {
		return err
	}
	return replaceRelease(temporary.Name(), filepath.Join(output, "last-native-"+target+"-build.json"))
}
