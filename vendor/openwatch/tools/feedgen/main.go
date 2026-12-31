// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command feedgen manages Ed25519 keys and signed latest.json feed manifests for OpenWatchLauncher.
// Operators can serve the resulting latest.json (and optional release zip) as plain static files on any VPS
// or CDN, advertise a live server list, and migrate feed hosts later with a single signed --feed-url push.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"openwatch/internal/selfupdate"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "keygen":
		return runKeygen(args[1:], stdout, stderr)
	case "sign":
		return runSign(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "feedgen: unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `usage: go run ./tools/feedgen <command> [options]

Commands:
  keygen   Generate an Ed25519 signing keypair and print OW_UPDATE_KEY.
  sign     Create and sign latest.json with optional release zip, server list, and/or feed_url redirect.
  verify   Verify a signed latest.json manifest against a base64 OW_UPDATE_KEY public key.
`)
}

func runKeygen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("out", "feed.key", "path to write the base64-encoded Ed25519 private key (0600)")
	force := fs.Bool("force", false, "overwrite an existing private key file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !*force {
		if _, err := os.Stat(*outPath); err == nil {
			fmt.Fprintf(stderr, "feedgen keygen: %s already exists (pass --force to overwrite)\n", *outPath)
			return 1
		}
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintf(stderr, "feedgen keygen: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o700); err != nil && filepath.Dir(*outPath) != "." {
		fmt.Fprintf(stderr, "feedgen keygen: %v\n", err)
		return 1
	}
	encodedPriv := base64.StdEncoding.EncodeToString(priv) + "\n"
	if err := os.WriteFile(*outPath, []byte(encodedPriv), 0o600); err != nil {
		fmt.Fprintf(stderr, "feedgen keygen: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Private key written to %s (keep this offline/secret; never commit it).\n", *outPath)
	fmt.Fprintf(stdout, "OW_UPDATE_KEY=%s\n", base64.StdEncoding.EncodeToString(pub))
	return 0
}

type serverFlagList []selfupdate.ServerEntry

func (s *serverFlagList) String() string { return "" }

func (s *serverFlagList) Set(val string) error {
	addr, label, _ := strings.Cut(val, "=")
	addr = strings.TrimSpace(addr)
	label = strings.TrimSpace(label)
	if addr == "" {
		return errors.New("server must be address or address=Label")
	}
	*s = append(*s, selfupdate.ServerEntry{Address: addr, Label: label})
	return nil
}

func loadPrivateKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("decode private key: %w", err)
	}
	switch len(decoded) {
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(decoded), nil
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(decoded), nil
	default:
		return nil, fmt.Errorf("unexpected private key length %d (want %d or %d bytes)", len(decoded), ed25519.PrivateKeySize, ed25519.SeedSize)
	}
}

func loadServersFile(path string) ([]selfupdate.ServerEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Accept either {"version":1,"servers":[...]} (servers.json format) or a bare JSON array [...].
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var list []selfupdate.ServerEntry
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("parse servers JSON array: %w", err)
		}
		return list, nil
	}
	var doc struct {
		Servers []selfupdate.ServerEntry `json:"servers"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse servers JSON object: %w", err)
	}
	return doc.Servers, nil
}

func runSign(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyPath := fs.String("key", "feed.key", "path to base64 Ed25519 private key")
	version := fs.String("version", "", "launcher release version (vMAJOR.MINOR.PATCH; required when --zip is set)")
	zipFile := fs.String("zip", "", "local release zip file (used to compute size and SHA-256)")
	zipURL := fs.String("zip-url", "", "relative path or absolute URL for the zip inside latest.json (default: basename of --zip)")
	feedURL := fs.String("feed-url", "", "signed redirect URL for future feed polls (use when migrating hosts)")
	minServerVersion := fs.String("min-server-version", "", "optional minimum recommended server version (vMAJOR.MINOR.PATCH)")
	serversPath := fs.String("servers", "", "JSON file listing community servers (servers.json format or JSON array)")
	clearServers := fs.Bool("clear-servers", false, "clear previously synced community servers on clients")
	outPath := fs.String("out", selfupdate.ManifestName, "output manifest path")
	var inlineServers serverFlagList
	fs.Var(&inlineServers, "server", "inline server entry address[=Label] (repeatable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	priv, err := loadPrivateKey(*keyPath)
	if err != nil {
		fmt.Fprintf(stderr, "feedgen sign: %v\n", err)
		return 1
	}

	rel := selfupdate.Release{
		Version:          strings.TrimSpace(*version),
		FeedURL:          strings.TrimSpace(*feedURL),
		MinServerVersion: strings.TrimSpace(*minServerVersion),
		ClearServers:     *clearServers,
	}

	if *zipFile != "" {
		f, err := os.Open(*zipFile)
		if err != nil {
			fmt.Fprintf(stderr, "feedgen sign: open zip: %v\n", err)
			return 1
		}
		sum := sha256.New()
		n, copyErr := io.Copy(sum, f)
		f.Close()
		if copyErr != nil {
			fmt.Fprintf(stderr, "feedgen sign: hash zip: %v\n", copyErr)
			return 1
		}
		target := strings.TrimSpace(*zipURL)
		if target == "" {
			target = filepath.Base(*zipFile)
		}
		rel.Zip = target
		rel.Size = n
		rel.SHA256 = hex.EncodeToString(sum.Sum(nil))
	} else if strings.TrimSpace(*zipURL) != "" {
		fmt.Fprintln(stderr, "feedgen sign: --zip-url requires --zip so size and SHA-256 are computed")
		return 2
	}

	if *serversPath != "" {
		loaded, err := loadServersFile(*serversPath)
		if err != nil {
			fmt.Fprintf(stderr, "feedgen sign: %v\n", err)
			return 1
		}
		rel.Servers = append(rel.Servers, loaded...)
	}
	if len(inlineServers) > 0 {
		rel.Servers = append(rel.Servers, inlineServers...)
	}

	signed, err := selfupdate.Sign(priv, rel)
	if err != nil {
		fmt.Fprintf(stderr, "feedgen sign: %v\n", err)
		return 1
	}
	if dir := filepath.Dir(*outPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(stderr, "feedgen sign: %v\n", err)
			return 1
		}
	}
	if err := os.WriteFile(*outPath, append(signed, '\n'), 0o644); err != nil {
		fmt.Fprintf(stderr, "feedgen sign: write %s: %v\n", *outPath, err)
		return 1
	}
	pub := priv.Public().(ed25519.PublicKey)
	fmt.Fprintf(stdout, "Signed %s (version=%q zip=%q servers=%d feed_url=%q)\n", *outPath, rel.Version, rel.Zip, len(rel.Servers), rel.FeedURL)
	fmt.Fprintf(stdout, "OW_UPDATE_KEY=%s\n", base64.StdEncoding.EncodeToString(pub))
	return 0
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyB64 := fs.String("pub", "", "base64 Ed25519 public key (OW_UPDATE_KEY)")
	inPath := fs.String("in", selfupdate.ManifestName, "path to signed latest.json")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	pubRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(*keyB64))
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		fmt.Fprintln(stderr, "feedgen verify: --pub must be a valid base64 Ed25519 public key")
		return 2
	}
	raw, err := os.ReadFile(*inPath)
	if err != nil {
		fmt.Fprintf(stderr, "feedgen verify: %v\n", err)
		return 1
	}
	var env struct {
		Release   []byte `json:"release"`
		Signature []byte `json:"signature"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		fmt.Fprintf(stderr, "feedgen verify: invalid JSON: %v\n", err)
		return 1
	}
	if !ed25519.Verify(ed25519.PublicKey(pubRaw), env.Release, env.Signature) {
		fmt.Fprintln(stderr, "feedgen verify: INVALID signature")
		return 1
	}
	var rel selfupdate.Release
	if err := json.Unmarshal(env.Release, &rel); err != nil {
		fmt.Fprintf(stderr, "feedgen verify: invalid payload: %v\n", err)
		return 1
	}
	pretty, _ := json.MarshalIndent(rel, "", "  ")
	fmt.Fprintf(stdout, "VALID signature:\n%s\n", pretty)
	return 0
}
