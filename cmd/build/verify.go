package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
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

	"github.com/xjin6/kobashi/internal/pdfinput"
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

func verifyMac(workspace string, env []string, app, version string, selected []string, selfTest bool) error {
	specs, err := macArchitectures(selected)
	if err != nil {
		return err
	}
	executables := []struct {
		path   string
		cpu    macho.Cpu
		goArch string
	}{}
	expected := map[macho.Cpu]bool{}
	for _, spec := range specs {
		executables = append(executables, struct {
			path   string
			cpu    macho.Cpu
			goArch string
		}{filepath.Join(app, "Contents", "Resources", "bin", spec.binary), macho.CpuArm64, spec.goArch})
		expected[macho.CpuArm64] = true
	}
	launcher := filepath.Join(app, "Contents", "MacOS", "kobashi")
	architectures, err := machoArchitectures(launcher)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(architectures, expected) {
		return fmt.Errorf("Cocoa launcher architectures %v do not match requested %v", architectures, expected)
	}
	files, err := os.ReadDir(filepath.Join(app, "Contents", "Resources", "bin"))
	if err != nil {
		return err
	}
	if len(files) != len(executables) {
		return errors.New("native core directory contains an unexpected architecture or extra file")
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
	pdfRenderer := filepath.Join(app, "Contents", "Helpers", "kobashi-pdf")
	pdfArchitectures, err := machoArchitectures(pdfRenderer)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(pdfArchitectures, expected) {
		return errors.New("PDF renderer does not match the requested architecture")
	}
	paths := []string{launcher, pdfRenderer}
	for _, entry := range executables {
		paths = append(paths, entry.path)
	}
	for _, path := range paths {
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
		for _, entry := range executables {
			if entry.goArch == runtime.GOARCH {
				if err := verifyRuntime(workspace, env, entry.path, version); err != nil {
					return err
				}
				return verifyPDFPages(workspace, pdfinput.Renderer{MacHelper: pdfRenderer})
			}
		}
		fmt.Printf("Runtime self-test skipped: this %s host cannot natively execute the selected %s core.\n", runtime.GOARCH, strings.Join(selected, ","))
	}
	return nil
}

// Exercise the decoder from the extracted archive or the Windows OS decoder
// on a Windows build host. A valid Go executable alone does not verify the
// helper's signature, deployment path and working directory.
func verifyPDFPages(workspace string, renderer pdfinput.Renderer) error {
	data, err := os.ReadFile(filepath.Join(workspace, "internal", "bridge", "testdata", "document-two-pages.pdf"))
	if err != nil {
		return err
	}
	pages, err := renderer.Render(context.Background(), data, pdfinput.Limits{MaxPages: 2, MaxPageBytes: pdfinput.MaxPageBytes, MaxTotalBytes: pdfinput.MaxTotalBytes, MIME: "image/jpeg"})
	if err != nil {
		return fmt.Errorf("native PDF self-test: %w", err)
	}
	if len(pages) != 2 || bytes.Equal(pages[0].Data, pages[1].Data) {
		return errors.New("native PDF self-test did not produce both distinct fixture pages")
	}
	return nil
}

func machoArchitectures(path string) (map[macho.Cpu]bool, error) {
	fat, err := macho.OpenFat(path)
	if err == nil {
		defer fat.Close()
		result := map[macho.Cpu]bool{}
		for _, arch := range fat.Arches {
			result[arch.Cpu] = true
		}
		return result, nil
	}
	if !errors.Is(err, macho.ErrNotFat) {
		return nil, err
	}
	thin, err := macho.Open(path)
	if err != nil {
		return nil, err
	}
	defer thin.Close()
	return map[macho.Cpu]bool{thin.Cpu: true}, nil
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

func recordBuild(source, destination string, plan releasePlan, version string, installedBytes int64, sources map[string]string, created time.Time, paired bool) error {
	file := filepath.Join(destination, plan.Filename)
	sum, err := checksum(file)
	if err != nil {
		return err
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	value := map[string]any{"product": "Kobashi", "version": version, "target": plan.Target, "architecture": plan.Architecture, "architectures": plan.Architectures, "createdUTC": created.Format(time.RFC3339), "file": plan.Filename, "bytes": info.Size(), "sha256": sum, "sources": sources, "sourceUnchangedDuringBuild": true, "native": true, "runtime": "go", "host": runtime.GOOS + "/" + runtime.GOARCH, "runtimeSelfTest": plan.canSelfTest(runtime.GOOS, runtime.GOARCH), "released": false}
	value["buildDate"] = buildDateStamp(created)
	value["pairedLocalBuild"] = paired
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		value["commit"] = os.Getenv("GITHUB_SHA")
		value["workflowRun"] = os.Getenv("GITHUB_RUN_ID")
	}
	manifest, _ := json.Marshal(sources)
	sumSources := sha256.Sum256(manifest)
	value["sourceDigest"] = hex.EncodeToString(sumSources[:])
	if installedBytes <= 0 {
		installedBytes = info.Size()
	}
	value["unpackedBytes"] = installedBytes
	coverage := map[string]bool{}
	for _, architecture := range plan.Architectures {
		coverage[architecture] = plan.Target == runtime.GOOS && architecture == runtime.GOARCH
	}
	value["archSelfTest"] = coverage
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
	return replaceRelease(temporary.Name(), filepath.Join(output, plan.provenanceName()))
}
