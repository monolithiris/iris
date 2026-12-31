// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command updatesign keeps the launcher's updates signed (internal/selfupdate, docs/CI.md):
//
//	updatesign keygen a new private key, for the secret UPDATE_SIGNING_KEY
//	updatesign public the public key of UPDATE_SIGNING_KEY, which a release build takes
//	updatesign manifest VERSION ZIP PATH [FEED_URL] latest.json for the zip at ZIP, held at PATH (relative or full URL)
//	updatesign redirect VERSION FEED_URL a signed latest.json that migrates launchers to a new downloads folder URL
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"openwatch/internal/selfupdate"
)

func main() {
	if err := run(os.Args[1:], os.Getenv("UPDATE_SIGNING_KEY"), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "updatesign:", err)
		os.Exit(1)
	}
}

func run(args []string, secret string, out io.Writer) error {
	if len(args) == 1 && args[0] == "keygen" {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, base64.StdEncoding.EncodeToString(key.Seed()))
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(secret))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("UPDATE_SIGNING_KEY holds no key of updatesign keygen")
	}
	key := ed25519.NewKeyFromSeed(seed)
	switch {
	case len(args) == 1 && args[0] == "public":
		_, err := fmt.Fprintln(out, base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
		return err
	case (len(args) == 4 || len(args) == 5) && args[0] == "manifest":
		f, err := os.Open(args[2])
		if err != nil {
			return err
		}
		defer f.Close()
		sum := sha256.New()
		size, err := io.Copy(sum, f)
		if err != nil {
			return err
		}
		var feedURL string
		if len(args) == 5 {
			feedURL = strings.TrimSpace(args[4])
		}
		raw, err := selfupdate.Sign(key, selfupdate.Release{
			Version: args[1],
			Zip:     args[3],
			Size:    size,
			SHA256:  hex.EncodeToString(sum.Sum(nil)),
			FeedURL: feedURL,
		})
		if err != nil {
			return err
		}
		_, err = out.Write(append(raw, '\n'))
		return err
	case len(args) == 3 && args[0] == "redirect":
		raw, err := selfupdate.Sign(key, selfupdate.Release{
			Version: args[1],
			FeedURL: strings.TrimSpace(args[2]),
		})
		if err != nil {
			return err
		}
		_, err = out.Write(append(raw, '\n'))
		return err
	}
	return errors.New("usage: updatesign keygen | public | manifest VERSION ZIP PATH [FEED_URL] | redirect VERSION FEED_URL")
}
