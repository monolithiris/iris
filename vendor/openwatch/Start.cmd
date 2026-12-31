@echo off
rem SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
rem SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0
setlocal
echo OpenWatch - Copyright (C) 2026 OpenWatch Team ^| OpenWatch Snapshot License v1.0 (LicenseRef-OpenWatch-Snapshot-1.0; NO WARRANTY)
echo Independent community project ^| Not affiliated with Blizzard Entertainment, Inc.
powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%~dp0Launch.ps1"
if errorlevel 1 pause
