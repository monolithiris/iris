// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows

package fileutil

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const (
	seFileObject                     = 1
	ownerSecurityInformation         = 0x00000001
	daclSecurityInformation          = 0x00000004
	protectedDACLSecurityInformation = 0x80000000
	sddlRevision1                    = 1

	sidSystem         = "S-1-5-18"
	sidAdministrators = "S-1-5-32-544"
)

var (
	advapi32                 = syscall.NewLazyDLL("advapi32.dll")
	procGetNamedSecurityInfo = advapi32.NewProc("GetNamedSecurityInfoW")
	procSetNamedSecurityInfo = advapi32.NewProc("SetNamedSecurityInfoW")
	procStringToDescriptor   = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	procDescriptorToString   = advapi32.NewProc("ConvertSecurityDescriptorToStringSecurityDescriptorW")
	procGetDescriptorDACL    = advapi32.NewProc("GetSecurityDescriptorDacl")
)

// The tests replace these: the account the process runs as, who owns a path, and the write of a folder's access list.
var (
	runningUser = currentUser
	ownerOf     = ownerSID
	writeList   = applyList
)

// MakePrivate gives the folder dir an access list of its own, protected from inheritance, that lets in only the
// current user and the system, and that every file and folder in it inherits, replacing what they had inherited. It
// writes nothing when dir already has that list. Elsewhere than Windows it sets dir's mode to 0700.
func MakePrivate(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("fileutil: %s is not a folder", dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if filepath.Dir(abs) == abs {
		return fmt.Errorf("fileutil: %s is a volume root, and everything on the volume would inherit its list", dir)
	}
	user, err := runningUser()
	if err != nil {
		return err
	}
	list := privateList(user)
	if private, err := hasList(dir, list); err != nil || private {
		return err
	}
	return writeList(dir, list)
}

// IsPrivate reports whether the folder dir has the access list MakePrivate gives it.
func IsPrivate(dir string) (bool, error) {
	user, err := runningUser()
	if err != nil {
		return false, err
	}
	return hasList(dir, privateList(user))
}

// hasList reports whether path's access list is the one written in sddl, as Windows reads it back.
func hasList(path, sddl string) (bool, error) {
	want, err := canonical(sddl)
	if err != nil {
		return false, err
	}
	have, err := listOf(path)
	if err != nil {
		return false, err
	}
	return have == want, nil
}

// CheckOwner returns an error when path belongs to an account other than the current user, the system or the
// Administrators group (Windows), or other than the current user or root (elsewhere). The error names path and says
// that it belongs to another account, and holds no account name or SID.
func CheckOwner(path string) error {
	owner, err := ownerOf(path)
	if err != nil {
		return err
	}
	user, err := runningUser()
	if err != nil {
		return err
	}
	if owner != user && owner != sidSystem && owner != sidAdministrators {
		return fmt.Errorf("fileutil: %s belongs to another account", path)
	}
	return nil
}

// privateList is the access list MakePrivate sets, in SDDL text: full access, inherited by files and folders, for the
// system and for user.
func privateList(user string) string {
	list := "D:PAI(A;OICI;FA;;;SY)"
	if user != sidSystem {
		list += "(A;OICI;FA;;;" + user + ")"
	}
	return list
}

// canonical returns sddl as Windows reads it back from a folder. Windows names some accounts by a short form (the
// built-in Administrator is LA), so a list is compared only after the same conversion.
func canonical(sddl string) (string, error) {
	descriptor, err := parseDescriptor(sddl)
	if err != nil {
		return "", err
	}
	defer localFree(descriptor)
	return descriptorText(descriptor)
}

// currentUser returns the SID of the account this process runs as, as text.
func currentUser() (string, error) {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "", fmt.Errorf("fileutil: the process token: %w", err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", fmt.Errorf("fileutil: the process user: %w", err)
	}
	sid, err := user.User.Sid.String()
	if err != nil {
		return "", fmt.Errorf("fileutil: the process user: %w", err)
	}
	return sid, nil
}

// ownerSID returns the SID of the account that owns path, as text.
func ownerSID(path string) (string, error) {
	owner, descriptor, err := getSecurity(path, ownerSecurityInformation)
	if err != nil {
		return "", err
	}
	defer localFree(descriptor)
	if owner == nil {
		return "", fmt.Errorf("fileutil: %s has no owner", path)
	}
	sid, err := (*syscall.SID)(owner).String()
	if err != nil {
		return "", &os.PathError{Op: "ConvertSidToStringSid", Path: path, Err: err}
	}
	return sid, nil
}

// listOf returns the access list of path, as SDDL text.
func listOf(path string) (string, error) {
	_, descriptor, err := getSecurity(path, daclSecurityInformation)
	if err != nil {
		return "", err
	}
	defer localFree(descriptor)
	return descriptorText(descriptor)
}

// applyList sets the access list written in sddl on dir, protected from inheritance. The system passes the entries
// children inherit down to the files and folders already in dir.
func applyList(dir, sddl string) error {
	descriptor, err := parseDescriptor(sddl)
	if err != nil {
		return err
	}
	defer localFree(descriptor)
	var present, defaulted int32
	var dacl unsafe.Pointer
	r, _, callErr := procGetDescriptorDACL.Call(uintptr(descriptor), uintptr(unsafe.Pointer(&present)),
		uintptr(unsafe.Pointer(&dacl)), uintptr(unsafe.Pointer(&defaulted)))
	if r == 0 {
		return fmt.Errorf("fileutil: GetSecurityDescriptorDacl: %w", callErr)
	}
	if present == 0 || dacl == nil {
		return fmt.Errorf("fileutil: the access list for %s came out empty", dir)
	}
	name, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	r, _, _ = procSetNamedSecurityInfo.Call(uintptr(unsafe.Pointer(name)), seFileObject,
		daclSecurityInformation|protectedDACLSecurityInformation, 0, 0, uintptr(dacl), 0)
	if code := uint32(r); code != 0 {
		return &os.PathError{Op: "SetNamedSecurityInfo", Path: dir, Err: syscall.Errno(code)}
	}
	return nil
}

// getSecurity reads the parts of path's security that info names. The owner points into the descriptor, which the
// caller frees with localFree.
func getSecurity(path string, info uint32) (owner, descriptor unsafe.Pointer, err error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, nil, err
	}
	r, _, _ := procGetNamedSecurityInfo.Call(uintptr(unsafe.Pointer(name)), seFileObject, uintptr(info),
		uintptr(unsafe.Pointer(&owner)), 0, 0, 0, uintptr(unsafe.Pointer(&descriptor)))
	if code := uint32(r); code != 0 {
		return nil, nil, &os.PathError{Op: "GetNamedSecurityInfo", Path: path, Err: syscall.Errno(code)}
	}
	return owner, descriptor, nil
}

// parseDescriptor builds a security descriptor from SDDL text. The caller frees it with localFree.
func parseDescriptor(sddl string) (unsafe.Pointer, error) {
	text, err := syscall.UTF16PtrFromString(sddl)
	if err != nil {
		return nil, err
	}
	var descriptor unsafe.Pointer
	r, _, callErr := procStringToDescriptor.Call(uintptr(unsafe.Pointer(text)), sddlRevision1,
		uintptr(unsafe.Pointer(&descriptor)), 0)
	if r == 0 {
		return nil, fmt.Errorf("fileutil: ConvertStringSecurityDescriptorToSecurityDescriptor: %w", callErr)
	}
	return descriptor, nil
}

// descriptorText returns the access list of a security descriptor, as SDDL text.
func descriptorText(descriptor unsafe.Pointer) (string, error) {
	var text unsafe.Pointer
	var length uint32
	r, _, callErr := procDescriptorToString.Call(uintptr(descriptor), sddlRevision1, daclSecurityInformation,
		uintptr(unsafe.Pointer(&text)), uintptr(unsafe.Pointer(&length)))
	if r == 0 {
		return "", fmt.Errorf("fileutil: ConvertSecurityDescriptorToStringSecurityDescriptor: %w", callErr)
	}
	defer localFree(text)
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(text), length)), nil
}

func localFree(p unsafe.Pointer) {
	if p != nil {
		_, _ = syscall.LocalFree(syscall.Handle(uintptr(p)))
	}
}
