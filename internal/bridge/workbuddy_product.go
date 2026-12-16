package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

func (item *workbuddyInstall) checkCapabilities(reason string) {
	if reason != "" {
		item.CanConfigure = false
		item.Reason = reason
	}
}

func macWorkBuddyBundleStatus(app, executable, edition string) string {
	contents := filepath.Join(app, "Contents")
	bin := filepath.Join(contents, "MacOS")
	path := filepath.Join(bin, executable)
	for _, dir := range []string{app, contents, bin} {
		if !workbuddyPlainInstallPath(dir, true) {
			return "not_verified"
		}
	}
	if !workbuddyPlainInstallPath(filepath.Join(contents, "Info.plist"), false) || !workbuddyPlainInstallPath(path, false) {
		return "not_verified"
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0111 == 0 {
		return "not_verified"
	}
	return workbuddyProductStatus(contents, "Resources", edition)
}

// Inspect only public, bundled product metadata. Some distributions omit
// this optional file. An explicit denial or a different profile is decisive.
// There is no inference protocol capability bit in the current manifest.
func workbuddyProductStatus(root, resources, edition string) string {
	path := root
	for _, name := range []string{resources, "app.asar.unpacked", "cli", "product.json"} {
		path = filepath.Join(path, name)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return ""
		}
		if !workbuddyPlainInstallPath(path, name != "product.json") {
			return "not_verified"
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return "not_verified"
	}
	defer file.Close()
	const maxSize = 4 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil || len(data) > maxSize {
		return "not_verified"
	}
	var meta *struct {
		Features struct {
			CustomModels *bool `json:"CustomModelsJSON"`
		} `json:"productFeatures"`
		Folder string `json:"dataFolderName"`
	}
	if json.Unmarshal(bytes.TrimPrefix(data, []byte("\ufeff")), &meta) != nil || meta == nil {
		return "not_verified"
	}
	if meta.Features.CustomModels != nil && !*meta.Features.CustomModels {
		return "custom_models_unavailable"
	}
	folder := map[string]string{workbuddyDomestic: ".workbuddy", workbuddyInternational: ".workbuddy-ai"}[edition]
	if folder != "" && meta.Folder != "" && meta.Folder != folder {
		return "custom_models_unavailable"
	}
	return ""
}
