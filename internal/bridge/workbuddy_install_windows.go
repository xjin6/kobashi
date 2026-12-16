package bridge

import (
	"encoding/binary"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

func workbuddyPlainWindowsItem(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

var workbuddyRegEnumKey = advapi.NewProc("RegEnumKeyExW")
var workbuddyExpandEnvironment = kernel.NewProc("ExpandEnvironmentStringsW")

const (
	workbuddyHKeyCurrentUser  = uintptr(0x80000001)
	workbuddyHKeyLocalMachine = uintptr(0x80000002)
	workbuddyKeyRead          = uintptr(0x20019)
	workbuddyKeyWow64_64      = uintptr(0x0100)
	workbuddyKeyWow64_32      = uintptr(0x0200)
	workbuddyNoMoreItems      = uintptr(259)
)

func workbuddyOpenRegistry(root uintptr, path string, view uintptr) (uintptr, bool) {
	var handle uintptr
	status, _, _ := regOpen.Call(root, uintptr(unsafe.Pointer(wide(path))), 0, workbuddyKeyRead|view, uintptr(unsafe.Pointer(&handle)))
	return handle, status == 0
}

func workbuddyRegistryValue(handle uintptr, key string) string {
	var size, kind uint32
	status, _, _ := regQuery.Call(handle, uintptr(unsafe.Pointer(wide(key))), 0, uintptr(unsafe.Pointer(&kind)), 0, uintptr(unsafe.Pointer(&size)))
	if status != 0 || size == 0 || size > 64<<10 || (kind != 1 && kind != 2) {
		return ""
	}
	data := make([]byte, size)
	status, _, _ = regQuery.Call(handle, uintptr(unsafe.Pointer(wide(key))), 0, uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)))
	if status != 0 || size > uint32(len(data)) || size%2 != 0 {
		return ""
	}
	units := make([]uint16, size/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[i*2:])
	}
	value := syscall.UTF16ToString(units)
	if kind != 2 || value == "" {
		return value
	}
	source, err := syscall.UTF16PtrFromString(value)
	if err != nil {
		return ""
	}
	var expanded [32768]uint16
	n, _, _ := workbuddyExpandEnvironment.Call(uintptr(unsafe.Pointer(source)), uintptr(unsafe.Pointer(&expanded[0])), uintptr(len(expanded)))
	if n == 0 || n > uintptr(len(expanded)) {
		return ""
	}
	return syscall.UTF16ToString(expanded[:n])
}

func workbuddyRegistryInstallations() []workbuddyRegistryInstall {
	const uninstall = `Software\Microsoft\Windows\CurrentVersion\Uninstall`
	installs := []workbuddyRegistryInstall{}
	seen := map[string]bool{}
	for _, root := range []uintptr{workbuddyHKeyCurrentUser, workbuddyHKeyLocalMachine} {
		for _, view := range []uintptr{workbuddyKeyWow64_64, workbuddyKeyWow64_32} {
			base, ok := workbuddyOpenRegistry(root, uninstall, view)
			if !ok {
				continue
			}
			for index := uint32(0); index < 8192; index++ {
				name := make([]uint16, 256)
				length := uint32(len(name))
				status, _, _ := workbuddyRegEnumKey.Call(base, uintptr(index), uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&length)), 0, 0, 0, 0)
				if status == workbuddyNoMoreItems {
					break
				}
				if status != 0 || length == 0 || length >= uint32(len(name)) {
					continue
				}
				subkey := syscall.UTF16ToString(name[:length])
				entry, found := workbuddyOpenRegistry(root, uninstall+`\`+subkey, view)
				if !found {
					continue
				}
				displayName := strings.TrimSpace(workbuddyRegistryValue(entry, "DisplayName"))
				location := strings.Trim(strings.TrimSpace(workbuddyRegistryValue(entry, "InstallLocation")), `"`)
				regClose.Call(entry)
				key := strings.ToLower(displayName + "\x00" + location)
				if location != "" && !seen[key] {
					seen[key] = true
					installs = append(installs, workbuddyRegistryInstall{Name: displayName, Location: location})
				}
			}
			regClose.Call(base)
		}
	}
	return installs
}
