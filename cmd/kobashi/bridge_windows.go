//go:build windows

package main

import "syscall"

func bridgeProcessAlive(pid int) bool {
	kernel := syscall.NewLazyDLL("kernel32.dll")
	handle, _, _ := kernel.NewProc("OpenProcess").Call(0x00100000, 0, uintptr(pid)) // SYNCHRONIZE
	if handle == 0 {
		return false
	}
	defer kernel.NewProc("CloseHandle").Call(handle)
	status, _, _ := kernel.NewProc("WaitForSingleObject").Call(handle, 0)
	return status == 0x102 // WAIT_TIMEOUT: process is still running.
}
