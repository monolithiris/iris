// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"openwatch/data"
)

func TestPortableLauncherExtractsAndChecksItsEmbeddedDLL(t *testing.T) {
	if len(data.LauncherDLL) == 0 {
		t.Skip("requires the portable build payload")
	}
	root := t.TempDir()
	path, err := launcherDLL(root, filepath.Join(root, "launcher.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("damaged cache"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := launcherDLL(root, filepath.Join(root, "launcher.exe")); err != nil || got != path {
		t.Fatalf("DLL repair: %q, %v", got, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, data.LauncherDLL) {
		t.Fatalf("DLL differs from embedded payload: %v", err)
	}
}

func TestLauncherRememberedLoginIsEncryptedAndBoundToIdentity(t *testing.T) {
	base := t.TempDir()
	pass := []byte("fixture-password-not-a-real-account")
	server, account := "localhost:13726", "Fixture"
	if _, err := writeRememberedLogin(base, server, account, pass); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(base, "saved-login.json"))
	if err != nil || bytes.Contains(raw, pass) {
		t.Fatalf("saved login contains a plaintext secret or cannot be read: %v", err)
	}
	saved := readRememberedLogins(base)[server]
	if saved.matches("another-server:13726", account) {
		t.Fatal("saved login matched a different server")
	}
	if _, err := dpapi(saved.Encrypted, loginEntropy("another-server:13726", account), false); err == nil {
		t.Fatal("credential decrypted under a different identity")
	}
	decrypted, err := dpapi(saved.Encrypted, loginEntropy(server, account), false)
	if err != nil || !bytes.Equal(decrypted, pass) {
		t.Fatalf("credential failed to round trip: %v", err)
	}
	clear(decrypted)
	if err := forgetRememberedLogin(base, server); err != nil {
		t.Fatal(err)
	}
	if readRememberedLogins(base)[server].matches(server, account) {
		t.Fatal("forgotten credential still exists")
	}
}

func TestLauncherPreservesLegacyLoginWhenAnotherServerRemembersAPlayer(t *testing.T) {
	base := t.TempDir()
	first, second := "127.0.0.1:13726", "127.0.0.1:13727"
	password, account := []byte("first-fixture-password"), "Fixture"
	encrypted, err := dpapi(password, loginEntropy(first, account), true)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := json.Marshal(rememberedLogin{Server: first, Account: account, Encrypted: encrypted})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "saved-login.json"), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeRememberedLogin(base, second, account, []byte("second-fixture-password")); err != nil {
		t.Fatal(err)
	}
	if err := forgetRememberedLogin(base, second); err != nil {
		t.Fatal(err)
	}
	saved := readRememberedLogins(base)
	if len(saved) != 1 || !saved[first].matches(first, account) {
		t.Fatal("forgetting the second server changed the legacy credential")
	}
	decrypted, err := dpapi(saved[first].Encrypted, loginEntropy(first, account), false)
	if err != nil || !bytes.Equal(decrypted, password) {
		t.Fatal("the legacy credential could not be decrypted after migration")
	}
	clear(decrypted)
}
