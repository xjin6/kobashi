package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type releasePlan struct {
	Target, Architecture, Filename string
	Architectures                  []string
}

const (
	macZIP            = "Kobashi_Mac.zip"
	windowsZIP        = "Kobashi_Windows.zip"
	windowsExecutable = "Kobashi.exe"
)

func releasePlans(target, architecture string) ([]releasePlan, error) {
	if target == "all" {
		if architecture != "" {
			return nil, errors.New("-target all selects darwin/arm64 and windows/amd64 automatically")
		}
		var plans []releasePlan
		for _, platform := range []string{"darwin", "windows"} {
			p, err := planRelease(platform, "")
			if err != nil {
				return nil, err
			}
			plans = append(plans, p)
		}
		return plans, nil
	}
	p, err := planRelease(target, architecture)
	if err != nil {
		return nil, err
	}
	return []releasePlan{p}, nil
}

func planRelease(target, architecture string) (releasePlan, error) {
	p := releasePlan{Target: target}
	switch target {
	case "windows":
		if architecture != "" && architecture != "amd64" {
			return p, errors.New("Windows currently supports -arch amd64 only")
		}
		p.Architecture, p.Architectures, p.Filename = "amd64", []string{"amd64"}, windowsZIP
	case "darwin":
		if architecture != "" && architecture != "arm64" {
			return p, errors.New("macOS supports Apple Silicon arm64 only")
		}
		p.Architecture, p.Architectures, p.Filename = "arm64", []string{"arm64"}, macZIP
	default:
		return p, errors.New("target must be windows or darwin")
	}
	return p, nil
}

func (p releasePlan) provenanceName() string {
	return "last-native-" + p.Target + "-build.json"
}

func (p releasePlan) canSelfTest(hostOS, hostArch string) bool {
	return p.Target == hostOS && slices.Contains(p.Architectures, hostArch)
}

type macArchitecture struct{ goArch, swiftArch, binary string }

func macArchitectures(architectures []string) ([]macArchitecture, error) {
	if len(architectures) != 1 {
		return nil, errors.New("a macOS package must contain exactly one architecture")
	}
	result := []macArchitecture{}
	for _, architecture := range architectures {
		if architecture != "arm64" {
			return nil, fmt.Errorf("unsupported macOS architecture: %s", architecture)
		}
		result = append(result, macArchitecture{"arm64", "arm64", "kobashi-arm64"})
	}
	return result, nil
}

var releaseFiles = []string{macZIP, windowsZIP}

func buildDateStamp(created time.Time) string {
	return created.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02")
}

func nativeLinkerFlags(version, date string, windows bool) string {
	flags := []string{"-s", "-w", "-X", "main.Version=" + version, "-X", "main.BuildDate=" + date}
	if windows {
		flags = append(flags, "-H=windowsgui")
	}
	return strings.Join(flags, " ")
}

func unpackedSize(root string) (int64, error) {
	var size int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("non-regular file in finished app: %s", path)
		}
		info, err := entry.Info()
		if err == nil {
			size += info.Size()
		}
		return err
	})
	return size, err
}
