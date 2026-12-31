// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

type launcherOpenDialog struct {
	size                           uint32
	owner, instance                uintptr
	filter, custom                 *uint16
	customSize, filterIndex        uint32
	file                           *uint16
	fileSize                       uint32
	fileTitle                      *uint16
	fileTitleSize                  uint32
	initialDir, title              *uint16
	flags                          uint32
	fileOffset, extension          uint16
	defaultExt                     *uint16
	data, hook, template, reserved uintptr
	reserved2, flagsEx             uint32
}

func launcherPickFile(owner uintptr, title, label, pattern string) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	filter := utf16.Encode([]rune(label + "\x00" + pattern + "\x00\x00"))
	title16, _ := syscall.UTF16PtrFromString(title)
	var path [32768]uint16
	args := launcherOpenDialog{owner: owner, filter: &filter[0], title: title16, file: &path[0],
		fileSize: uint32(len(path)), flags: 0x00080000 | 0x00001000 | 0x00000800 | 0x8 | 0x02000000}
	args.size = uint32(unsafe.Sizeof(args))
	proc := syscall.NewLazyDLL("comdlg32.dll").NewProc("GetOpenFileNameW")
	result, _, _ := proc.Call(uintptr(unsafe.Pointer(&args)))
	if result == 0 {
		return ""
	}
	return syscall.UTF16ToString(path[:])
}
