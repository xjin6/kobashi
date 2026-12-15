package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsArchiveContainsOnlyExecutable(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, windowsExecutable)
	payload := []byte("synthetic PE fixture")
	if err := os.WriteFile(binary, payload, 0700); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(root, windowsZIP)
	if err := createWindowsArchive(binary, archivePath); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if len(archive.File) != 1 || archive.File[0].Name != windowsExecutable || archive.File[0].Method != zip.Deflate {
		t.Fatal("unexpected Windows ZIP contents", archive.File)
	}
	reader, err := archive.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	actual, err := io.ReadAll(reader)
	closeErr := reader.Close()
	if err != nil || closeErr != nil || string(actual) != string(payload) {
		t.Fatal("Windows executable changed in ZIP", err, closeErr)
	}
}
