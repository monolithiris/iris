// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The game's .build.info is a text file of '|' separated columns: a header line, then one line per build. A header
// column reads "Name!TYPE:size"; the Tags column lists what the build has installed, among others one tag per language,
// such as "deDE" or "enUS" (two lower case and two upper case letters).
//
// A build started without a language it has installed shows a black screen, so the launcher passes one with
// --tank_Locale: the Windows user's language when the build has it, else a language with the same first letters, else
// enUS.

const (
	buildInfoFile  = ".build.info"
	tagsColumn     = "Tags"
	fallbackLocale = "enUS"
	// LocaleAuto picks the language from the build and the Windows user's; LocaleNone passes none.
	LocaleAuto = "auto"
	LocaleNone = "none"
)

var localeTag = regexp.MustCompile(`\b[a-z]{2}[A-Z]{2}\b`)

// GameLocale is the language to pass with --tank_Locale, "" for none: LocaleAuto picks one, LocaleNone passes nothing
// and anything else is passed as given. system is the Windows user's language as a game code, "" when unknown.
func GameLocale(game, requested, system string) (string, error) {
	switch requested {
	case LocaleNone:
		return "", nil
	case LocaleAuto, "":
		installed, err := installedLocales(game)
		if err != nil {
			return "", err
		}
		return chooseLocale(installed, system), nil
	}
	return requested, nil
}

// chooseLocale picks the language to pass; "" when the build lists none to pass.
func chooseLocale(installed []string, system string) string {
	if len(installed) == 0 {
		return ""
	}
	if slices.Contains(installed, system) {
		return system
	}
	if system != "" {
		if code, ok := firstWithPrefix(installed, system); ok {
			return code
		}
	}
	if slices.Contains(installed, fallbackLocale) {
		return fallbackLocale
	}
	return ""
}

func firstWithPrefix(installed []string, system string) (string, bool) {
	for _, code := range slices.Sorted(slices.Values(installed)) {
		if firstTwo(code) == firstTwo(system) {
			return code, true
		}
	}
	return "", false
}

func firstTwo(s string) string {
	if len(s) < 2 {
		return s
	}
	return s[:2]
}

// installedLocales are the language codes in the tags of the game's .build.info, sorted. The file is next to the
// _retail_ folder, or in the game's own folder.
func installedLocales(game string) ([]string, error) {
	for _, folder := range []string{filepath.Dir(filepath.Dir(game)), filepath.Dir(game)} {
		path := filepath.Join(folder, buildInfoFile)
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if tags, ok := buildInfoTags(string(data)); ok {
			return slices.Compact(slices.Sorted(slices.Values(localeTag.FindAllString(tags, -1)))), nil
		}
	}
	return nil, nil
}

// buildInfoTags is the Tags value of the first build line; ok is false when the file has no build line or no Tags
// column. A line with fewer columns than the header has an empty value.
func buildInfoTags(text string) (tags string, ok bool) {
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 2 {
		return "", false
	}
	header := strings.Split(lines[0], "|")
	for i, column := range header {
		name, _, _ := strings.Cut(column, "!")
		if name != tagsColumn {
			continue
		}
		row := strings.Split(lines[1], "|")
		if i < len(row) {
			return row[i], true
		}
		return "", true
	}
	return "", false
}
