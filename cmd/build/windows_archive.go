package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func createWindowsArchive(binary, destination string) error {
	input, err := os.Open(binary)
	if err != nil {
		return err
	}
	defer input.Close()

	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("Windows executable must be a nonempty regular file")
	}
	output, err := os.Create(destination)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(output)
	header := &zip.FileHeader{Name: windowsExecutable, Method: zip.Deflate}
	header.SetMode(0755)
	header.Modified = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	entry, err := archive.CreateHeader(header)
	if err == nil {
		_, err = io.Copy(entry, input)
	}
	closeArchive := archive.Close()
	closeOutput := output.Close()
	if err = errors.Join(err, closeArchive, closeOutput); err != nil {
		_ = os.Remove(destination)
	}
	return err
}

func verifyWindowsArchive(path, original, version string) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("Windows ZIP: %w", err)
	}
	defer archive.Close()
	if len(archive.File) != 1 || archive.File[0].Name != windowsExecutable || archive.File[0].FileInfo().IsDir() {
		return errors.New("Windows ZIP must contain only Kobashi.exe")
	}
	reader, err := archive.File[0].Open()
	if err != nil {
		return err
	}
	temporary, err := os.MkdirTemp("", "kobashi-windows-verify-")
	if err != nil {
		reader.Close()
		return err
	}
	defer os.RemoveAll(temporary)
	binary := filepath.Join(temporary, windowsExecutable)
	output, err := os.OpenFile(binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	var closeOutput error
	if err == nil {
		_, err = io.Copy(output, reader)
		closeOutput = output.Close()
	}
	err = errors.Join(err, closeOutput, reader.Close())
	if err != nil {
		return err
	}
	originalHash, err := checksum(original)
	if err != nil {
		return err
	}
	extractedHash, err := checksum(binary)
	if err != nil {
		return err
	}
	if extractedHash != originalHash {
		return errors.New("Windows executable changed while creating the ZIP")
	}
	return verifyWindows(binary, version)
}
