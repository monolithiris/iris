// import.h -- built-in native .prp importer, OpenWatch path resolution / first-run bootstrap
// and OpenWatch command builders. No Python dependency.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <atomic>
#include <functional>
#include <string>
#include <vector>

#include "capture.h"

namespace ct {

// Resolved OpenWatch locations. Auto mode (config openwatch_exe empty/default): use
// <repo>\vendor\openwatch\build\openwatch.exe when present (dev / exe in repo bin), else
// <base>\openwatch\openwatch.exe (installed layout). openwatch_dir is the exe's folder.
struct OpenwatchPaths {
    std::wstring exe;
    std::wstring dir;
};
OpenwatchPaths resolve_openwatch(const std::wstring& base, const Config& cfg);

// Command line used by "Play Offline" (also printed by --print-play-command).
std::wstring build_play_command(const std::wstring& base, const Config& cfg);

// First-run preparation helpers. These never launch the game; client prepare only reads
// the game install, data build writes the pack into <state>\local.
bool openwatch_profile_ready(const std::wstring& state_dir);
// True when <state_dir>\local\client_profile.json records the same game executable path.
bool profile_matches_game(const std::wstring& state_dir, const std::wstring& game_path);
bool openwatch_data_ready(const std::wstring& state_dir);
std::wstring build_client_prepare_command(const std::wstring& exe, const std::wstring& game_path);
std::wstring build_data_build_command(const std::wstring& exe, const std::wstring& game_path);

struct FirstRunResult {
    bool ok = false;
    bool cancelled = false;
    bool ran_client_prepare = false;
    bool ran_data_build = false;
    int exit_code = 0;
    std::string step;      // "client prepare" | "data build" (failed or last step)
    std::string error;     // user-facing failure text (empty on success)
    std::string output;    // combined stdout+stderr of the last command run
    std::vector<std::string> log_lines;
    std::wstring last_cmdline;
};

// Ensures <state>\local\client_profile.json exists (runs `openwatch client prepare` when
// missing) and the data pack exists (<state>\local\cache\pack.json + non-empty
// <state>\local\collision; runs `openwatch data build` when missing). Blocking; call from
// a worker thread. <progress> receives user-facing status text.
FirstRunResult ensure_openwatch_first_run(const std::wstring& base, const Config& cfg, const std::wstring& state_dir,
                                          const std::wstring& game_path, const std::function<void(const std::wstring&)>& progress,
                                          std::atomic<bool>* cancel);

struct ImportOptions {
    std::wstring state_dir;   // default: <base>\state
    std::wstring account;     // local OpenWatch login; empty -> default_account.txt / profiles / Player
    std::wstring account_id;  // optional numeric override (decimal or 0x...)
    std::wstring name;        // optional display name (default: profile player_name or login)
    std::wstring match;       // optional <16hex>-<16hex> (only for zero header instance id, or must match)
    int instance = 2;         // 1, 2, 7, 9, 11
    int team = 1;             // 1 or 2
    int winner = -1;          // -1, 0, 1, 2
    std::wstring when;        // optional ISO-8601 end time (default now UTC)
    bool replace = false;
    bool dry_run = false;
    bool allow_running = false;
    bool allow_training = false;
};

struct ImportResult {
    bool ok = false;        // exit_code 0
    int exit_code = -1;     // 0 ok, 2 validation/index error, 3 server appears running, 1 I/O
    std::string output;     // human-readable summary / entry (UTF-8)
    std::wstring error;     // user-facing error (UTF-8 widened); empty on exit_code 0
    std::wstring cmdline;   // description of the built-in import (no external process)
    bool used_allow_running = false;
    bool stale_admin = false;
    std::wstring copied_path;   // destination .prp (written or planned)
    std::wstring backup_path;   // index backup path when created
};

// Native in-process importer.
ImportResult run_import_native(const std::wstring& base, const Config& cfg, const std::wstring& prp_path,
                               const ImportOptions& opt);

// Validate a native/OpenWatch .prp reel file (0xa9 header + optional section + frame stream)
// using the same read_reel parser as the importer. Read-only; does not modify the file.
bool validate_prp_reel_file(const std::wstring& path, std::string& err);

}  // namespace ct
