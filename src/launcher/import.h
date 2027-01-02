// import.h -- built-in native .prp importer, OpenWatch path resolution / first-run bootstrap
// and OpenWatch command builders. No Python dependency.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <atomic>
#include <functional>
#include <map>
#include <string>
#include <vector>

#include "capture.h"

namespace ct {

// OpenWatch account id derived from a login/account name (lowercase trimmed CRC32
// IEEE with high nibble 0x1; shared by native import and Play Offline store visibility).
uint64_t openwatch_account_id(const std::string& name);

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

// Play Offline 21:9 mode. The OW1 client ignores --tank_windowResX/Y for the
// saved window, so 21:9 is applied by patching Settings\ow1Settings.ini
// [Render.13] before launch (backed up/reverted reversibly). The only launch
// flag retained is --tank_NoFullScreen=1 via OpenWatch --game-arg passthrough.
struct Play219Resolution {
    int width = 1920;
    int height = 822;
};
Play219Resolution pick_play_21_9_resolution(int screen_w, int screen_h);
std::vector<std::wstring> build_play_21_9_args(bool enabled);

// Pure INI [Render.13] helpers (CRLF/LF preserved; unrelated lines/sections untouched).
struct IniFieldState {
    bool present = false;
    std::string value;  // raw trimmed value, including any quotes
};
struct IniRenderBackup {
    bool section_present = false;
    std::map<std::string, IniFieldState> fields;  // canonical keys (see below)
};
IniRenderBackup parse_ini_render(const std::string& content);
bool patch_ini_render(const std::string& content, const std::map<std::string, std::string>& values,
                      std::string& out, std::string* err);
bool restore_ini_render(const std::string& content, const IniRenderBackup& backup,
                        std::string& out, std::string* err);

struct Play219SettingsResult {
    bool ok = false;
    bool changed = false;
    bool restored = false;
    bool backup_created = false;
    std::wstring error;
    std::wstring backup_path;
    std::vector<std::wstring> patched_files;
};
// Resolve Documents via known folder (CSIDL_PERSONAL) and target both settings copies.
std::wstring overwatch_settings_ini_path();         // <Documents>\Overwatch\Settings\ow1Settings.ini
std::wstring overwatch_replay_settings_ini_path();  // <Documents>\Overwatch\ReplaySettings\ow1Settings.ini
// Explicit-path entry point (pure filesystem; used by selftest with temp fixtures).
// ON: backs up original 6 fields in <base>\state\settings-21-9-backup.json (never
// overwritten by repeated ON launches), patches main Settings (required) and
// ReplaySettings (optional, only if it exists with [Render.13]); atomic write+readback.
// OFF: restores only the 6 backed-up fields (preserving other edits), clears backup.
Play219SettingsResult configure_play_21_9_settings_at(const std::wstring& base,
                                                      const std::wstring& settings_ini,
                                                      const std::wstring& replay_settings_ini,
                                                      bool enable_21_9, int screen_w, int screen_h);
Play219SettingsResult configure_play_21_9_settings(const std::wstring& base, bool enable_21_9, int screen_w,
                                                   int screen_h);

// Launch safety check: depth capture requires Overwatch Video Settings Render
// Scale at 100% ([GPU.6] GPUScaler = 1.000000 in Settings/ReplaySettings
// ow1Settings.ini). Missing files/keys are treated as the game default 100%;
// any present value other than 1.0 blocks Play Offline with a clear error.
struct RenderScaleCheck {
    bool ok = true;
    bool checked = false;   // true when a GPUScaler value was found and parsed
    double value = 1.0;     // last parsed GPUScaler (1.0 = 100%)
    std::wstring source;    // file containing the checked/bad value
    std::wstring error;
};
RenderScaleCheck check_render_scale_100_at(const std::wstring& settings_ini,
                                           const std::wstring& replay_settings_ini);
RenderScaleCheck check_render_scale_100();

// Render-scale 200% during play, restored after the game exits.
// Snapshot records the original [GPU.6] GPUScaler state (present/value) for
// each existing INI; only GPUScaler is restored, preserving any other edits
// made in-game. The backup JSON in <base>\state\render-scale-200-backup.json
// allows crash recovery on the next launcher start.
struct RenderScaleFileState {
    std::wstring path;
    bool file_exists = false;
    bool section_present = false;
    bool key_present = false;
    std::string value;  // raw trimmed value including quotes when key_present
};
struct RenderScaleBackup {
    std::vector<RenderScaleFileState> files;
};
struct RenderScaleSettingsResult {
    bool ok = false;
    bool changed = false;
    bool restored = false;
    bool backup_created = false;
    std::wstring error;
    std::wstring backup_path;
};
std::wstring render_scale_backup_path(const std::wstring& base);
// Snapshot current GPUScaler state, persist backup JSON, force 2.000000 in
// every existing file with a [GPU.6] section, and verify readback. Rolls back
// and removes the backup on failure.
bool force_render_scale_200_at(const std::wstring& settings_ini,
                               const std::wstring& replay_settings_ini,
                               const std::wstring& backup_path,
                               RenderScaleBackup& backup_out,
                               RenderScaleSettingsResult& r);
bool restore_render_scale_at(const RenderScaleBackup& backup, RenderScaleSettingsResult& r);
bool write_render_scale_backup_file(const std::wstring& path, const RenderScaleBackup& backup,
                                    std::wstring& err);
bool read_render_scale_backup_file(const std::wstring& path, RenderScaleBackup& backup,
                                   std::wstring& err);
// Convenience: restore from an on-disk backup file and delete it on success.
bool restore_render_scale_from_file(const std::wstring& backup_path,
                                    RenderScaleSettingsResult& r);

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
