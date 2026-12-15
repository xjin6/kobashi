package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReleaseArchitecturePlansSupportAppleSiliconAndWindows(t *testing.T) {
	for _, tc := range []struct {
		target, arch, name string
		arches             []string
	}{{"darwin", "", macZIP, []string{"arm64"}}, {"darwin", "arm64", macZIP, []string{"arm64"}}, {"windows", "", "Kobashi.exe", []string{"amd64"}}, {"windows", "amd64", "Kobashi.exe", []string{"amd64"}}} {
		p, err := planRelease(tc.target, tc.arch)
		if err != nil || p.Filename != tc.name || !reflect.DeepEqual(p.Architectures, tc.arches) {
			t.Fatal(tc, p, err)
		}
		if tc.target == "darwin" {
			specs, err := macArchitectures(p.Architectures)
			if err != nil || len(specs) != len(tc.arches) {
				t.Fatal(specs, err)
			}
			for i, s := range specs {
				if s.goArch != tc.arches[i] || !strings.HasPrefix(s.binary, "kobashi-") {
					t.Fatal(s)
				}
			}
		}
	}
	for _, tc := range [][2]string{{"darwin", "amd64"}, {"darwin", "universal"}, {"darwin", "x64"}, {"darwin", "386"}, {"windows", "arm64"}, {"windows", "universal"}, {"linux", "amd64"}} {
		if _, err := planRelease(tc[0], tc[1]); err == nil {
			t.Fatal("unsupported target accepted", tc)
		}
	}
	plans, err := releasePlans("darwin", "")
	if err != nil || len(plans) != 1 || plans[0].Filename != macZIP || plans[0].Architecture != "arm64" {
		t.Fatal(plans, err)
	}
	for _, arches := range [][]string{nil, {}, {"amd64"}, {"arm64", "amd64"}, {"arm64", "arm64"}, {"386"}} {
		if _, err := macArchitectures(arches); err == nil {
			t.Fatal("invalid architecture list", arches)
		}
	}
}

func TestPairedNativeBuildPlan(t *testing.T) {
	p, err := releasePlans("all", "")
	if err != nil || len(p) != 2 || p[0].Filename != macZIP || p[1].Filename != "Kobashi.exe" || p[0].Architecture != "arm64" || p[1].Architecture != "amd64" {
		t.Fatal(p, err)
	}
	if _, err = releasePlans("all", "arm64"); err == nil {
		t.Fatal("ambiguous paired architecture accepted")
	}
}

func TestSingleMacPublishKeepsWindowsAndRefreshesDigests(t *testing.T) {
	dist, scratch := t.TempDir(), t.TempDir()
	for _, name := range releaseFiles {
		fixture(t, dist, map[string]string{name: "old " + name})
	}
	fixture(t, scratch, map[string]string{macZIP: "new " + macZIP})
	if err := publishReleases(dist, map[string]string{macZIP: filepath.Join(scratch, macZIP)}, "", nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Kobashi.exe"} {
		data, _ := os.ReadFile(filepath.Join(dist, name))
		if string(data) != "old "+name {
			t.Fatal("overwrote other release", name)
		}
	}
	data, err := os.ReadFile(filepath.Join(dist, "SHA256SUMS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatal(string(data))
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		sum, err := checksum(filepath.Join(dist, fields[1]))
		if err != nil || sum != fields[0] {
			t.Fatal(line, err)
		}
	}
}

func TestArchitectureProvenanceDescribesHostCoverageAndUnpackedSize(t *testing.T) {
	source, destination := t.TempDir(), t.TempDir()
	created := time.Date(2026, 12, 5, 17, 12, 0, 0, time.UTC)
	plan, err := planRelease("darwin", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	fixture(t, destination, map[string]string{plan.Filename: "synthetic archive"})
	if err = recordBuild(source, destination, plan, "3.1.0", 9000000, map[string]string{"example": "synthetic"}, created, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(source, "output", plan.provenanceName()))
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if json.Unmarshal(data, &value) != nil {
		t.Fatal("invalid provenance")
	}
	if value["architecture"] != "arm64" || value["file"] != plan.Filename || value["unpackedBytes"] != float64(9000000) || value["buildDate"] != "2026-12-06" || value["runtimeSelfTest"] != plan.canSelfTest(runtime.GOOS, runtime.GOARCH) {
		t.Fatal(value)
	}
	coverage, ok := value["archSelfTest"].(map[string]any)
	if !ok || len(coverage) != 1 || coverage["arm64"] != (runtime.GOOS == "darwin" && runtime.GOARCH == "arm64") {
		t.Fatal("missing Apple Silicon self-test coverage", value)
	}
	if !plan.canSelfTest("darwin", "arm64") || plan.canSelfTest("darwin", "amd64") || plan.canSelfTest("windows", "amd64") {
		t.Fatal("cross-architecture self-test advertised")
	}
	flags := nativeLinkerFlags("3.1.0", buildDateStamp(created), true)
	for _, field := range []string{"main.Version=3.1.0", "main.BuildDate=2026-12-06", "-H=windowsgui"} {
		if !strings.Contains(flags, field) {
			t.Fatal(flags)
		}
	}
}

func thinMachHeader(cpu macho.Cpu) []byte {
	header := make([]byte, 32)
	binary.LittleEndian.PutUint32(header, macho.Magic64)
	binary.LittleEndian.PutUint32(header[4:], uint32(cpu))
	binary.LittleEndian.PutUint32(header[12:], 2)
	return header
}
func TestMacArchitectureReaderAcceptsThinAndUniversalLaunchers(t *testing.T) {
	dir := t.TempDir()
	for _, cpu := range []macho.Cpu{macho.CpuArm64, macho.CpuAmd64} {
		file := filepath.Join(dir, cpu.String())
		if err := os.WriteFile(file, thinMachHeader(cpu), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := machoArchitectures(file)
		if err != nil || !reflect.DeepEqual(got, map[macho.Cpu]bool{cpu: true}) {
			t.Fatal(got, err)
		}
	}
	fat := make([]byte, 112)
	binary.BigEndian.PutUint32(fat, macho.MagicFat)
	binary.BigEndian.PutUint32(fat[4:], 2)
	for i, cpu := range []macho.Cpu{macho.CpuArm64, macho.CpuAmd64} {
		entry := fat[8+i*20:]
		offset := 48 + i*32
		binary.BigEndian.PutUint32(entry, uint32(cpu))
		binary.BigEndian.PutUint32(entry[8:], uint32(offset))
		binary.BigEndian.PutUint32(entry[12:], 32)
		copy(fat[offset:], thinMachHeader(cpu))
	}
	file := filepath.Join(dir, "universal")
	if err := os.WriteFile(file, fat, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := machoArchitectures(file)
	if err != nil || !reflect.DeepEqual(got, map[macho.Cpu]bool{macho.CpuArm64: true, macho.CpuAmd64: true}) {
		t.Fatal(got, err)
	}
}

func TestDockIconGeometryRejectsPortraitArtworkStretch(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 804, 1024))
	blue := image.NewUniform(color.NRGBA{114, 148, 255, 255})
	draw.Draw(source, source.Bounds(), blue, image.Point{}, draw.Src)
	master := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	draw.Draw(master, image.Rect(100, 100, 924, 924), image.White, image.Point{}, draw.Src)
	draw.Draw(master, image.Rect(229, 182, 747, 842), blue, image.Point{}, draw.Src)
	if err := verifyIconComposition(source, master); err != nil {
		t.Fatal(err)
	}
	stretched := image.NewNRGBA(master.Bounds())
	draw.Draw(stretched, image.Rect(100, 100, 924, 924), image.White, image.Point{}, draw.Src)
	draw.Draw(stretched, image.Rect(158, 182, 818, 842), blue, image.Point{}, draw.Src)
	if err := verifyIconComposition(source, stretched); err == nil {
		t.Fatal("accepted the previous 660 by 660 distortion")
	}
}

func TestDockIconMustDeclareSRGBInsteadOfDisplayDependentColor(t *testing.T) {
	var out bytes.Buffer
	bitmap := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	bitmap.Set(0, 0, color.NRGBA{114, 148, 255, 255})
	if err := png.Encode(&out, bitmap); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "icon.png")
	if err := os.WriteFile(file, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyIconSRGB(file); err == nil {
		t.Fatal("untagged native PNG accepted")
	}
	chunk := make([]byte, 13)
	binary.BigEndian.PutUint32(chunk, 1)
	copy(chunk[4:], "sRGB")
	chunk[8] = 0
	binary.BigEndian.PutUint32(chunk[9:], crc32.ChecksumIEEE(chunk[4:9]))
	data := append([]byte{}, out.Bytes()[:33]...)
	data = append(data, chunk...)
	data = append(data, out.Bytes()[33:]...)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyIconSRGB(file); err != nil {
		t.Fatal(err)
	}
	if _, err := readIconPNG(file); err != nil {
		t.Fatal(err)
	}
}
