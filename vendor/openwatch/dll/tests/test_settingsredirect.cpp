// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Unit tests for pure Win32 API settings redirection path matching.
#include <windows.h>

#include <cwchar>

#include "../settings_redirect.h"
#include "harness.h"

using ow::settingsredirect::RedirectSettingsPath;

TEST(RedirectSettingsPathRewritesStandardSettingsIni) {
    wchar_t out[260] = {};
    CHECK(RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\Settings_v0.ini", out, 260));
    CHECK(wcscmp(out, L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\ow1Settings.ini") == 0);

    CHECK(RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\GUI_Settings2.ini", out, 260));
    CHECK(wcscmp(out, L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\ow1UISettings.ini") == 0);
}

TEST(RedirectSettingsPathIsCaseInsensitiveAndHandlesForwardAndExtendedPaths) {
    wchar_t out[260] = {};
    CHECK(RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\SETTINGS\\SETTINGS_V0.INI", out, 260));
    CHECK(wcscmp(out, L"D:\\Profiles\\Player\\Documents\\Game\\SETTINGS\\ow1Settings.ini") == 0);

    CHECK(RedirectSettingsPath(L"D:/Profiles/Player/Documents/Game/settings/gui_settings2.ini", out, 260));
    CHECK(wcscmp(out, L"D:/Profiles/Player/Documents/Game/settings/ow1UISettings.ini") == 0);

    CHECK(RedirectSettingsPath(L"\\\\?\\D:\\Profiles\\Player\\Documents\\Game\\Settings\\Settings_v0.ini", out, 260));
    CHECK(wcscmp(out, L"\\\\?\\D:\\Profiles\\Player\\Documents\\Game\\Settings\\ow1Settings.ini") == 0);

    CHECK(RedirectSettingsPath(L"\\Settings\\Settings_v0.ini", out, 260));
    CHECK(wcscmp(out, L"\\Settings\\ow1Settings.ini") == 0);

    CHECK(RedirectSettingsPath(L"/Settings/GUI_Settings2.ini", out, 260));
    CHECK(wcscmp(out, L"/Settings/ow1UISettings.ini") == 0);
}

TEST(RedirectSettingsPathSupportsInPlaceRewriteAndRejectsTinyBuffers) {
    wchar_t buf[260] = L"D:\\Profile\\Settings\\Settings_v0.ini";
    CHECK(RedirectSettingsPath(buf, buf, 260));
    CHECK(wcscmp(buf, L"D:\\Profile\\Settings\\ow1Settings.ini") == 0);

    wchar_t exact[26] = {};  // len("\Settings\ow1Settings.ini") == 25, +1 for NUL
    CHECK(RedirectSettingsPath(L"\\Settings\\Settings_v0.ini", exact, 26));
    CHECK(wcscmp(exact, L"\\Settings\\ow1Settings.ini") == 0);

    wchar_t too_small[25] = {};
    CHECK(!RedirectSettingsPath(L"\\Settings\\Settings_v0.ini", too_small, 25));
    CHECK(!RedirectSettingsPath(L"\\Settings\\Settings_v0.ini", too_small, 0));
    CHECK(!RedirectSettingsPath(L"\\Settings\\Settings_v0.ini", nullptr, 260));
    CHECK(!RedirectSettingsPath(nullptr, exact, 26));
}

TEST(RedirectSettingsPathLeavesNonMatchingPathsUntouched) {
    wchar_t out[260] = {};
    // Wrong parent folder or partial parent name match
    CHECK(!RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\Other\\Settings_v0.ini", out, 260));
    CHECK(!RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\MySettings\\Settings_v0.ini", out, 260));
    CHECK(!RedirectSettingsPath(L"Settings_v0.ini", out, 260));
    CHECK(!RedirectSettingsPath(L"Settings\\Settings_v0.ini", out, 260));
    // Other settings files or suffixes
    CHECK(!RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\ShowMode_Settings_v0.ini", out, 260));
    CHECK(!RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\Settings_v0.ini.tmp", out, 260));
    CHECK(!RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\GUI_Settings2.ini.bak", out, 260));
    // Already-redirected names must not re-match
    CHECK(!RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\ow1Settings.ini", out, 260));
    CHECK(!RedirectSettingsPath(L"D:\\Profiles\\Player\\Documents\\Game\\Settings\\ow1UISettings.ini", out, 260));
    // Empty and unrelated
    CHECK(!RedirectSettingsPath(L"", out, 260));
    CHECK(!RedirectSettingsPath(L"C:\\logs\\game.log", out, 260));
}
