// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package launcher

import "strings"

// LocaleFromTag turns a Windows language tag such as "en-US" or "zh-Hans-CN" into the game's code, "enUS" or "zhCN": the
// language in lower case, then the region in upper case. A tag with no region gives "".
func LocaleFromTag(tag string) string {
	parts := strings.Split(tag, "-")
	if len(parts) < 2 {
		return ""
	}
	language, region := parts[0], parts[len(parts)-1]
	if !twoLetters(language) || !twoLetters(region) {
		return ""
	}
	return strings.ToLower(language) + strings.ToUpper(region)
}

func twoLetters(s string) bool { return len(s) == 2 && isLetter(s[0]) && isLetter(s[1]) }
