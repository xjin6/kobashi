//go:build !windows

package bridge

import "os"

func workbuddyPlainWindowsItem(os.FileInfo) bool { return true }

func workbuddyRegistryInstallations() []workbuddyRegistryInstall { return nil }
