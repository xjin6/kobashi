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

func planRelease(target, architecture string) (releasePlan, error) {
	p := releasePlan{Target: target}
	switch target {
	case "windows":
		if architecture != "" && architecture != "amd64" {
			return p, errors.New("Windows currently supports -arch amd64 only")
		}
		p.Architecture, p.Architectures, p.Filename = "amd64", []string{"amd64"}, "Kobashi.exe"
	case "darwin":
		if architecture == "" {
			architecture = "universal"
		}
		p.Architecture = architecture
		switch architecture {
		case "universal":
			p.Architectures, p.Filename = []string{"arm64", "amd64"}, "Kobashi.zip"
		case "arm64":
			p.Architectures, p.Filename = []string{"arm64"}, "Kobashi-macOS-arm64.zip"
		case "amd64":
			p.Architectures, p.Filename = []string{"amd64"}, "Kobashi-macOS-x64.zip"
		default:
			return p, errors.New("macOS architecture must be universal, arm64 or amd64")
		}
	default:
		return p, errors.New("target must be windows or darwin")
	}
	return p, nil
}

func (p releasePlan) provenanceName() string {
	suffix := p.Target
	if p.Target == "darwin" && p.Architecture != "universal" {
		suffix += "-" + p.Architecture
	}
	return "last-native-" + suffix + "-build.json"
}

func (p releasePlan) canSelfTest(hostOS, hostArch string) bool {
	return p.Target == hostOS && slices.Contains(p.Architectures, hostArch)
}

type macArchitecture struct{ goArch, swiftArch, binary string }

func macArchitectures(architectures []string) ([]macArchitecture, error) {
	if len(architectures) == 0 || len(architectures) > 2 {
		return nil, errors.New("one or both macOS architectures must be selected")
	}
	result := []macArchitecture{}
	seen := map[string]bool{}
	for _, architecture := range architectures {
		if seen[architecture] {
			return nil, fmt.Errorf("duplicate macOS architecture: %s", architecture)
		}
		seen[architecture] = true
		switch architecture {
		case "arm64":
			result = append(result, macArchitecture{"arm64", "arm64", "kobashi-arm64"})
		case "amd64":
			result = append(result, macArchitecture{"amd64", "x86_64", "kobashi-x64"})
		default:
			return nil, fmt.Errorf("unsupported macOS architecture: %s", architecture)
		}
	}
	return result, nil
}

var releaseFiles = []string{"Kobashi.exe", "Kobashi.zip", "Kobashi-macOS-arm64.zip", "Kobashi-macOS-x64.zip"}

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
