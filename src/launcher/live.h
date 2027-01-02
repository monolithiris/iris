// live.h -- Live Game support: read-only discovery of replay ids / replay roots in a
// running game process, manifest verification over HTTP, and strict headless harvest
// (no partial outputs may survive any failure).
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <atomic>
#include <cstdint>
#include <functional>
#include <string>
#include <utility>
#include <vector>

namespace ct {

// One discovered live replay (verified over HTTP or marked expired/unreachable).
struct LiveMatch {
    std::string match_id;      // 16hex-16hex lowercase
    bool verified = false;     // manifest fetched, parsed and matched over HTTP
    std::string status;        // verified | expired | unreachable
    std::string root;          // root used for the verified manifest (trailing '/')
    std::string error;         // failure summary when not verified
    size_t chunks = 0;
    uint64_t wire_bytes = 0;
    double duration_s = 0.0;
    uint32_t build = 0, map = 0, mode = 0;
    int memory_hits = 0;
    bool manifest_ref = false;  // seen as r/<id>/manifest.json in game memory
};

struct LiveRoot {
    std::wstring url;          // normalized, trailing '/'
    int memory_hits = 0;
    std::string source;        // memory | config | fallback
};

struct LiveScanOptions {
    DWORD pid = 0;
    std::wstring module_name;               // game exe file name (mygame.exe / Overwatch.exe); empty = probe common names
    std::vector<std::wstring> extra_roots;  // e.g. config replay_root (tried before loopback fallbacks)
    int probe_timeout_ms = 3000;            // per manifest verification request
    std::atomic<bool>* cancel = nullptr;
    std::function<void(const std::wstring&)> progress;
};

struct LiveScanResult {
    bool ok = false;          // scan itself succeeded (target opened and scanned)
    bool cancelled = false;
    std::string error;
    DWORD pid = 0;
    std::wstring module_name;
    uint64_t base = 0;
    size_t regions = 0;
    double mb_scanned = 0.0;
    double scan_sec = 0.0;
    size_t match_hits = 0;
    std::vector<LiveRoot> roots;                // probe order (verified candidates)
    std::vector<std::string> roots_observed;    // all observed URL-like roots with :port
    std::vector<std::string> controller_sources;
    std::vector<LiveMatch> matches;             // verified first, then expired/unreachable
};

// Raw hints extracted from one memory byte range (pure; used by the scanner and selftest).
struct MemoryHints {
    std::vector<std::pair<std::string, int>> matches;        // id -> occurrences
    std::vector<std::pair<std::string, int>> roots;          // url (trailing '/') -> occurrences
    std::vector<std::pair<std::string, int>> manifest_refs;  // id -> r/<id>/manifest.json occurrences
};

void extract_live_hints(const char* data, size_t len, MemoryHints& out);
void merge_hints(MemoryHints& dst, const MemoryHints& src);

LiveScanResult scan_live_replays(const LiveScanOptions& opt);

// Parsed manifest summary for one replay (no chunks kept in memory).
struct ManifestInfo {
    bool ok = false;
    std::string error;
    std::string match_id;
    size_t chunks = 0;
    uint64_t wire_bytes = 0;
    double duration_s = 0.0;
    uint32_t build = 0, map = 0, mode = 0;
};

ManifestInfo parse_manifest_info(const std::string& raw, const std::string& expect_match);

// Lightweight map/mode display-name lookup from OpenWatch's bundled
// data\game_maplist_174.json (hex tagged keys -> low 32-bit ids). Falls back
// to "Map <id>" / "Mode <id>" when a name is unavailable; no replay decode.
struct MapModeCatalog {
    bool loaded = false;
    std::vector<std::pair<uint32_t, std::wstring>> maps;
    std::vector<std::pair<uint32_t, std::wstring>> modes;
    std::wstring map_label(uint32_t id) const;
    std::wstring mode_label(uint32_t id) const;
};
bool load_map_mode_catalog(const std::wstring& json_path, MapModeCatalog& out);

// Automatic strict-harvest overall deadline: max(10, ceil(wire / 1.5 MiB/s) + 10).
double auto_harvest_deadline_s(uint64_t wire_bytes);

struct StrictHarvestInput {
    std::wstring root;                 // replay root (normalized); unused with local_manifest_raw
    std::wstring out_dir;              // export directory (final .prp + sidecar live here)
    std::string match_id;
    int chunk_timeout_s = 10;          // per request/chunk timeout (connect/idle/stall)
    int retries = 2;                   // attempts per request (404 never retried)
    double retry_delay_s = 0.5;
    double overall_timeout_s = 0.0;    // 0 = auto from total wire bytes
    const std::string* local_manifest_raw = nullptr;  // optional offline manifest bytes
    std::atomic<bool>* cancel = nullptr;
    std::function<void(const std::wstring&)> progress;
};

struct StrictHarvestResult {
    bool ok = false;
    bool cancelled = false;
    std::string error;                 // "incomplete replay (x/y chunks): ...; partial output removed"
    std::string match_id;
    std::string root;
    std::string out_dir;
    bool complete = false;
    size_t total_chunks = 0;
    size_t decoded_chunks = 0;
    uint64_t wire_bytes = 0;
    double duration_s = 0.0;
    std::string manifest_source;       // http | manifest-file
    std::string prp_file, prp_path, prp_sha256, sidecar_path;
    size_t prp_size = 0;
    uint64_t records = 0, keyframes = 0, last_seq = 0;
    double elapsed_s = 0.0;
    double deadline_s = 0.0;           // effective overall deadline
    bool replaced_existing = false;    // a previously complete export existed and was atomically replaced
    bool cleanup_ok = true;
    std::string cleanup_note;
    std::vector<std::string> notes;
};

StrictHarvestResult harvest_replay_strict(const StrictHarvestInput& in);

}  // namespace ct
