package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// A batch is prepared in full before any installer, manifest, or build record
// is replaced. Stage each file on its destination volume for atomic renames.
type releaseFileChange struct {
	target, staged, backup string
	existed                bool
}

func publishReleases(destination string, packages map[string]string, recordDir string, records map[string]string) error {
	if len(packages) == 0 {
		return errors.New("no release packages to publish")
	}
	for name := range packages {
		if !slices.Contains(releaseFiles, name) {
			return fmt.Errorf("unexpected release filename: %s", name)
		}
	}
	for name := range records {
		if filepath.Base(name) != name || !strings.HasSuffix(name, "-build.json") {
			return fmt.Errorf("unexpected provenance filename: %s", name)
		}
	}
	stages := map[string]string{}
	preserveBackups := false
	defer func() {
		if !preserveBackups {
			for _, dir := range stages {
				os.RemoveAll(dir)
			}
		}
	}()
	stageDir := func(dir string) (string, error) {
		if stage, ok := stages[dir]; ok {
			return stage, nil
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
		stage, err := os.MkdirTemp(dir, ".kobashi-release-")
		if err == nil {
			stages[dir] = stage
		}
		return stage, err
	}
	output, err := stageDir(destination)
	if err != nil {
		return err
	}
	changes := []releaseFileChange{}
	stageCopy := func(dir, stage, name, path string) (string, error) {
		info, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return "", fmt.Errorf("%s must be a nonempty regular file", name)
		}
		staged := filepath.Join(stage, name)
		if err = copyFile(path, staged); err != nil {
			return "", err
		}
		expected, err := checksum(path)
		if err != nil {
			return "", err
		}
		copied, err := checksum(staged)
		if err != nil {
			return "", err
		}
		if copied != expected {
			return "", fmt.Errorf("release copy checksum mismatch: %s", name)
		}
		changes = append(changes, releaseFileChange{target: filepath.Join(dir, name), staged: staged, backup: staged + ".old"})
		return copied, nil
	}
	var sums strings.Builder
	for _, name := range releaseFiles {
		var sum string
		if file, ok := packages[name]; ok {
			sum, err = stageCopy(destination, output, name, file)
		} else {
			info, e := os.Lstat(filepath.Join(destination, name))
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("expected a regular installer: %s", name)
			}
			sum, err = checksum(filepath.Join(destination, name))
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%s  %s\n", sum, name)
	}
	if len(records) != 0 {
		stage, err := stageDir(recordDir)
		if err != nil {
			return err
		}
		names := make([]string, 0, len(records))
		for name := range records {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if _, err = stageCopy(recordDir, stage, name, records[name]); err != nil {
				return err
			}
		}
	}
	// The Apple Silicon package supersedes all historical Mac naming schemes.
	// Ignore directories and symlinks at those names, as well as extracted apps.
	if packages[macZIP] != "" {
		for _, name := range []string{"Kobashi.zip", "Kobashi-macOS-arm64.zip", "Kobashi-macOS-x64.zip"} {
			path := filepath.Join(destination, name)
			info, err := os.Lstat(path)
			if err == nil && info.Mode().IsRegular() {
				changes = append(changes, releaseFileChange{target: path, backup: filepath.Join(output, name+".old")})
			} else if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	sumFile := filepath.Join(output, "SHA256SUMS.txt")
	if err = os.WriteFile(sumFile, []byte(sums.String()), 0600); err != nil {
		return err
	}
	changes = append(changes, releaseFileChange{target: filepath.Join(destination, "SHA256SUMS.txt"), staged: sumFile, backup: sumFile + ".old"})
	// Keep byte-for-byte backups of each existing target in the same directory
	// as its staged replacement. Preflight all of them before committing.
	for i := range changes {
		c := &changes[i]
		info, err := os.Lstat(c.target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to replace non-regular file: %s", c.target)
		}
		c.existed = true
		if err := copyFile(c.target, c.backup); err != nil {
			return err
		}
	}
	for i, c := range changes {
		if c.staged == "" {
			err = os.Remove(c.target)
		} else {
			err = replaceRelease(c.staged, c.target)
		}
		if err == nil {
			continue
		}
		failure := fmt.Errorf("publish %s: %w", c.target, err)
		for j := i - 1; j >= 0; j-- {
			prior := changes[j]
			if prior.existed {
				err = replaceRelease(prior.backup, prior.target)
			} else {
				err = os.Remove(prior.target)
			}
			if err != nil {
				preserveBackups = true
				failure = errors.Join(failure, fmt.Errorf("restore %s: %w (backup %s)", prior.target, err, prior.backup))
			}
		}
		return failure
	}
	return nil
}
