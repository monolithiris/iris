// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"openwatch/internal/fileutil"
)

type rememberedLogin struct {
	Server    string `json:"server"`
	Account   string `json:"account"`
	Encrypted []byte `json:"encrypted"`
}

func (r rememberedLogin) matches(server, account string) bool {
	return r.Server == server && r.Account == account && len(r.Encrypted) > 0
}

// loginEntropy keeps "OpenWatch Player" so saved logins from existing installs still decrypt.
func loginEntropy(server, account string) []byte {
	return []byte("OpenWatch Player\x00" + server + "\x00" + account)
}

func dpapi(raw, entropy []byte, encrypt bool) ([]byte, error) {
	if len(raw) == 0 || len(entropy) == 0 {
		return nil, errors.New("empty credential")
	}
	in := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	key := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, &key, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &key, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	view := unsafe.Slice(out.Data, out.Size)
	copy := append([]byte(nil), view...)
	clear(view)
	return copy, nil
}

func readRememberedLogins(base string) map[string]rememberedLogin {
	saved := make(map[string]rememberedLogin)
	raw, err := os.ReadFile(filepath.Join(base, "saved-login.json"))
	if err != nil {
		return saved
	}
	var records []rememberedLogin
	if err := json.Unmarshal(raw, &records); err != nil {
		var legacy rememberedLogin
		if json.Unmarshal(raw, &legacy) == nil {
			records = []rememberedLogin{legacy}
		}
	}
	for _, record := range records {
		if record.Server != "" && record.Account != "" && len(record.Encrypted) > 0 {
			saved[record.Server] = record
		}
	}
	return saved
}

func writeRememberedLogin(base, server, account string, secret []byte) (rememberedLogin, error) {
	r := rememberedLogin{Server: server, Account: account}
	var err error
	r.Encrypted, err = dpapi(secret, loginEntropy(server, account), true)
	if err != nil {
		return r, err
	}
	saved := readRememberedLogins(base)
	saved[server] = r
	return r, saveRememberedLogins(base, saved)
}

func forgetRememberedLogin(base, server string) error {
	saved := readRememberedLogins(base)
	delete(saved, server)
	return saveRememberedLogins(base, saved)
}

func saveRememberedLogins(base string, saved map[string]rememberedLogin) error {
	path := filepath.Join(base, "saved-login.json")
	if len(saved) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	records := make([]rememberedLogin, 0, len(saved))
	for _, record := range saved {
		records = append(records, record)
	}
	slices.SortFunc(records, func(a, b rememberedLogin) int { return strings.Compare(a.Server, b.Server) })
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(path, raw, 0600)
}
