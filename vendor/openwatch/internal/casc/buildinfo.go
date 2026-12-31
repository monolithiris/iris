// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The install's .build.info and its build configs.
//
//	.build.info   a header of column names ("Build Key!HEX:16|Active!DEC:1|..."), then one row per region; the
//	              active row (Active 1; the game's own, product "pro", when the test realm's "prot" is active
//	              too) names the build the game starts
//	build config  data\casc\config\ab\cd\abcd...: text lines "name = value value ...", stored under the MD5 of
//	              its bytes

package casc

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type buildInfo struct {
	lines  []string
	keyCol int
	active int // the line of the active row
}

const configKeyLen = 32

// readBuildInfo reads the .build.info of an install folder.
func readBuildInfo(root string) (*buildInfo, error) {
	raw, err := os.ReadFile(filepath.Join(root, ".build.info"))
	if err != nil {
		return nil, err
	}
	return parseBuildInfo(raw)
}

func parseBuildInfo(raw []byte) (*buildInfo, error) {
	lines := strings.Split(string(raw), "\n")
	b := &buildInfo{lines: lines, keyCol: -1, active: -1}
	activeCol, productCol := -1, -1
	for i, c := range b.fields(0) {
		switch strings.SplitN(c, "!", 2)[0] {
		case "Build Key":
			b.keyCol = i
		case "Active":
			activeCol = i
		case "Product":
			productCol = i
		}
	}
	if b.keyCol < 0 || activeCol < 0 {
		return nil, failf(".build.info has no Build Key or Active column")
	}
	for n := 1; n < len(lines); n++ {
		f := b.fields(n)
		if len(f) <= max(b.keyCol, activeCol, productCol) || f[activeCol] != "1" {
			continue
		}
		if b.active < 0 || productCol >= 0 && f[productCol] == "pro" {
			b.active = n
		}
	}
	if b.active < 0 {
		return nil, failf(".build.info has no active build")
	}
	return b, nil
}

func (b *buildInfo) fields(line int) []string {
	return strings.Split(strings.TrimRight(b.lines[line], "\r"), "|")
}

// build is the build number of the active row's version ("1.74.0.0.104319" is 104319).
func (b *buildInfo) build() (uint32, error) {
	row := b.fields(b.active)
	for i, c := range b.fields(0) {
		if strings.SplitN(c, "!", 2)[0] != "Version" || i >= len(row) {
			continue
		}
		parts := strings.Split(row[i], ".")
		n, err := strconv.ParseUint(parts[len(parts)-1], 10, 32)
		if err != nil {
			return 0, failf("version %q", row[i])
		}
		return uint32(n), nil
	}
	return 0, failf(".build.info names no version")
}

func (b *buildInfo) activeBuildKey() string { return b.fields(b.active)[b.keyCol] }

// column is the active row's value in the column of this name (a title's text before its first "!"); "" when the file has no
// such column or the row ends before it.
func (b *buildInfo) column(name string) string {
	row := b.fields(b.active)
	for i, c := range b.fields(0) {
		if strings.SplitN(c, "!", 2)[0] == name && i < len(row) {
			return row[i]
		}
	}
	return ""
}

// ActiveBuildKey reads the active build's configuration key without opening CASC storage.
func ActiveBuildKey(root string) (string, error) {
	info, err := readBuildInfo(root)
	if err != nil {
		return "", err
	}
	return info.activeBuildKey(), nil
}

// BuildNumber is the build number of an install's active build (104319 for 1.74.0.0.104319), read from its .build.info alone:
// no storage is opened.
func BuildNumber(root string) (uint32, error) {
	info, err := readBuildInfo(root)
	if err != nil {
		return 0, err
	}
	return info.build()
}

// BuildVersion is the whole version of an install's active build ("1.74.0.0.104319"), read from its .build.info alone.
func BuildVersion(root string) (string, error) {
	info, err := readBuildInfo(root)
	if err != nil {
		return "", err
	}
	if v := info.column("Version"); v != "" {
		return v, nil
	}
	return "", failf(".build.info names no version")
}

// withBuildKey is the file with the active row's build key replaced, everything else as it was.
func (b *buildInfo) withBuildKey(key string) []byte {
	lines := append([]string(nil), b.lines...)
	f := b.fields(b.active)
	f[b.keyCol] = key
	line := strings.Join(f, "|")
	if strings.HasSuffix(lines[b.active], "\r") {
		line += "\r"
	}
	lines[b.active] = line
	return []byte(strings.Join(lines, "\n"))
}

// parseConfig is a build config's "name = value value ..." lines.
func parseConfig(raw []byte) map[string][]string {
	out := map[string][]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		name, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		out[strings.TrimSpace(name)] = strings.Fields(value)
	}
	return out
}

// configPath is where the config with this key lives.
func (s *Storage) configPath(key string) (string, error) {
	if _, err := hex.DecodeString(key); err != nil || len(key) != configKeyLen {
		return "", failf("config key %q", key)
	}
	return filepath.Join(s.config, key[:2], key[2:4], key), nil
}

func (s *Storage) readConfig(key string) ([]byte, error) {
	path, err := s.configPath(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// OriginalBuildKey is the key of the build config that the game installer wrote, whatever build is active now. The installer
// keeps it in its own .product.db, a protobuf in which keys are plain text. A storage patch does not write that file, nor
// does one of another launcher that leaves no journal, so it still names the original after either. The file holds other keys
// too: the build's is the one that names a config of this install with one root and an encoding table. An error means that
// no single such key was found; a test then skips.
func OriginalBuildKey(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, ".product.db"))
	if err != nil {
		return "", err
	}
	storage, err := Open(root)
	if err != nil {
		return "", err
	}
	var found []string
	notHex := func(c rune) bool { return (c < '0' || c > '9') && (c < 'a' || c > 'f') }
	for _, key := range strings.FieldsFunc(string(raw), notHex) {
		if len(key) != configKeyLen || slices.Contains(found, key) {
			continue
		}
		config, err := storage.readConfig(key)
		if err != nil {
			continue
		}
		if fields := parseConfig(config); len(fields["root"]) == 1 && len(fields["encoding"]) == 2 {
			found = append(found, key)
		}
	}
	if len(found) != 1 {
		return "", failf(".product.db names %d build configs of this install, want 1", len(found))
	}
	return found[0], nil
}
