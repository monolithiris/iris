// capture.h -- config.json, export listing and the replay capture pipeline:
// manifest (HTTP or runtime) -> live decoded chunks / HTTP wire chunks (zstd raw
// decode + SHA-256 verify) -> 0xa9 header + record stream + terminator -> .prp
// (+ *.partial.prp) and <match>.manifest.json sidecar. All writes are atomic.
#pragma once

#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <atomic>
#include <cstdint>
#include <functional>
#include <string>
#include <vector>

#include "json.h"
#include "memory.h"

namespace ct {

constexpr const wchar_t* kToolName = L"iris";
constexpr const wchar_t* kToolVersion = L"1.6.1";
// Default candidate kept only to migrate older config.json files; detection is generic.
constexpr const wchar_t* kDefaultGamePath = L"C:\\Overwatch\\_retail_\\mygame.exe";
constexpr const wchar_t* kDefaultAccount = L"Player";
constexpr const wchar_t* kDefaultReplayRoot = L"http://127.0.0.1:13728/";
// Dev-repo default; empty openwatch_exe means auto (dev vendor build if present,
// else <base>\openwatch\openwatch.exe installed layout).
constexpr const wchar_t* kDefaultOpenwatchExe = L"vendor\\openwatch\\build\\openwatch.exe";
constexpr const wchar_t* kDefaultOpenwatchDir = L"vendor\\openwatch";
constexpr const wchar_t* kDefaultLogDir = L"logs\\openwatch-dll";

// Isolated port set for "Play Offline" so it can run beside an existing
// OpenWatchLauncher/SSH tunnel (which occupies 13724/13726/13728/13729/13731 and 1120).
struct OpenwatchPorts {
    int bnet = 1119;
    int signon = 23726;
    int relay = 21119;
    int lobby = 23724;
    int game = 23730;
    int replays = 23728;
    int ingest = 23727;
};

struct Config {
    std::wstring game_path;  // empty = not configured / auto-detected on load
    std::wstring account = kDefaultAccount;
    std::wstring replay_root = kDefaultReplayRoot;
    std::wstring export_dir;  // absolute; defaults to <base>\data\replays
    std::wstring editor_exe;
    bool auto_monitor = false;
    int poll_ms = 1000;
    int http_timeout_s = 15;
    int http_retries = 3;
    double http_retry_delay_s = 1.0;
    // Strict harvest overall deadline override in seconds; 0 = auto
    // (max(10 s, ceil(total_wire_bytes / 1.5 MiB/s) + 10 s)).
    double live_harvest_timeout_s = 0.0;
    std::wstring repo_dir;           // source/build repo (absolute)
    std::wstring openwatch_exe;      // empty = auto: repo vendor build, else <base>\openwatch\openwatch.exe
    std::wstring openwatch_dir;      // empty = folder of the resolved openwatch_exe
    OpenwatchPorts openwatch_ports;
    std::wstring log_dir = kDefaultLogDir;  // relative to base unless absolute
    // Headless local-store harvesting (default on; reads <state>\local\replays only).
    bool harvest_local_auto = true;
    // Editor overlay injection (Play Offline -> wait for game -> LoadLibraryW).
    bool overlay_enabled = true;
    std::wstring overlay_dll = L"overlay\\ow2_overlay.dll";  // relative to base/exe_dir/repo unless absolute
    int overlay_wait_ms = 60000;
    // Play Offline only: launch the game in a windowed 21:9 window
    // (--tank_NoFullScreen=1 + reversible Settings\ow1Settings.ini [Render.13] patch).
    bool play_21_9 = false;
};

JValue config_to_json(const Config& cfg);
bool load_or_create_config(const std::wstring& base, Config& cfg, std::string& err, bool* created = nullptr);
bool save_config(const std::wstring& base, const Config& cfg, std::string& err);

// Generic game executable helpers: the configured game_path may name mygame.exe
// (1.74 client) or Overwatch.exe (any case). Process/module matching uses the
// configured executable's actual file name.
std::wstring effective_game_path(const Config& cfg);
std::wstring game_exe_name_from_path(const std::wstring& path);
std::wstring game_exe_name(const Config& cfg);
// Searches known Overwatch install locations (case-insensitive for mygame.exe /
// Overwatch.exe). IRIS_GAME_CANDIDATES (semicolon-separated exe paths or
// directories) overrides the candidate list for tests.
std::wstring detect_game_exe();
std::wstring effective_export_dir(const std::wstring& base, const Config& cfg);

bool is_match_id(const std::string& s);
std::string sanitize_match_name(const std::string& name);

struct ExportFile {
    // Relative path inside the library root: canonical "<match-id>\\replay.prp" (or
    // "<match-id>\\replay.partial.prp"); legacy flat files use "<match>.prp".
    std::wstring name;
    std::wstring full_path;
    uint64_t size = 0;
    double mtime = 0.0;
    bool partial = false;
    // Canonical library layout (v1.2.0): one folder per demo.
    std::string match_id;
    std::wstring folder;  // demo folder (empty for legacy flat files)
};
std::vector<ExportFile> list_exports(const std::wstring& dir);

struct CaptureResult {
    bool ok = false;  // assembled .prp (complete or partial) was written/kept
    std::string error;
    std::string match_id;
    bool complete = false;
    bool partial = false;
    std::string state;  // complete | partial | manifest-only
    size_t total_chunks = 0;
    size_t decoded_chunks = 0;
    size_t wire_chunks = 0;
    size_t contiguous_prefix = 0;
    double captured_until_s = 0.0;
    double duration_total_s = 0.0;
    std::string prp_file;
    std::string prp_path;
    std::string prp_sha256;
    size_t prp_size = 0;
    std::string sidecar_path;
    std::string manifest_path;
    std::string manifest_source;  // http | runtime | manifest-file
    std::string out_dir;
    std::string root;
    uint64_t records = 0;
    uint64_t keyframes = 0;
    uint64_t last_seq = 0;
    double cumulative_time_s = 0.0;
    bool appended_terminator = false;
    std::vector<size_t> downloaded;
    std::vector<size_t> skipped_wire;
    std::vector<size_t> decoded_from_wire;
    std::vector<size_t> live_decoded;
    std::vector<std::pair<size_t, std::string>> failed;
    std::vector<std::string> notes;
};

struct CaptureInput {
    const Config* cfg = nullptr;
    std::wstring out_dir;  // empty -> cfg->export_dir
    std::wstring root;     // empty -> cfg->replay_root
    std::string match_id;
    const JValue* runtime_manifest = nullptr;            // optional (from live controller)
    const std::vector<LiveChunk>* live_chunks = nullptr;  // optional
    const Target* mem = nullptr;                         // optional
    const std::string* local_manifest_raw = nullptr;     // optional (manifest file bytes)
    int timeout_s = 15;
    int retries = 3;
    double retry_delay_s = 1.0;
    DWORD game_pid = 0;
    std::function<void(const std::wstring&)> progress;
    std::atomic<bool>* cancel = nullptr;
};

CaptureResult capture_replay(const CaptureInput& in);

}  // namespace ct
