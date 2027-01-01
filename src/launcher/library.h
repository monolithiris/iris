// library.h -- iris v1.2.1 replay library operations: manual Add Demo, export bundle,
// offline OpenWatch store add/remove/sync and live-origin check.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <set>
#include <string>
#include <vector>

#include "capture.h"
#include "replaymeta.h"

namespace ct {

// ---- Manual Add Demo -------------------------------------------------------
struct AddDemoOptions {
    std::wstring name;   // optional display name override
    std::wstring date;   // optional local/ISO date override
    bool import_to_offline = false;
    std::wstring state_dir;  // empty -> <base>\state
    std::wstring account;    // optional OpenWatch account for native import
    bool allow_running = false;
};

struct AddDemoResult {
    bool ok = false;
    int exit_code = 0;  // 0 ok, 2 invalid input / duplicate conflict, 1 I/O
    bool duplicate = false;
    bool duplicate_identical = false;
    bool updated_meta = false;
    std::string error;
    std::string match_id;
    std::wstring display_name;
    std::wstring happened_at;
    std::wstring source_path;
    std::wstring library_rel;  // "<match-id>\\replay.prp"
    std::wstring prp_path;
    std::wstring folder;
    std::wstring meta_path;
    bool import_requested = false;
    bool imported = false;
    bool import_skipped = false;
    std::string import_message;
    std::string import_error;
};

// Accepts a loose .prp file or a demo folder (replay.prp + meta.json/manifest.json,
// bundle folder <Name>\<Name>.prp + meta.json, or <Name>.prp + <Name>.meta.json).
// Validates strictly (rejects partial/invalid/truncated), copies atomically into the
// library folder layout, never modifies the source. Duplicate match id: identical
// content is not copied (optional name/date override is applied to existing meta,
// preserving live_origin); different content is refused without overwriting.
AddDemoResult add_demo_to_library(const std::wstring& out_dir, const std::wstring& input, const AddDemoOptions& opt,
                                  const std::wstring& base, const Config& cfg);

// ---- Export Bundle ---------------------------------------------------------
std::wstring sanitize_bundle_name(const std::wstring& name, const std::string& match_id);

struct ExportBundleResult {
    bool ok = false;
    std::string error;
    std::wstring display_name;
    std::wstring bundle_dir;
    std::wstring prp_path;
    std::wstring meta_path;
};

// Writes <dest>\<Sanitized Name>\<Sanitized Name>.prp + meta.json (name preserved).
ExportBundleResult export_replay_bundle(const std::wstring& lib_dir, const ExportFile& e,
                                        const std::wstring& dest_root);

// ---- Offline OpenWatch store (<state>\local\replays\index.json) ------------
bool offline_store_matches(const std::wstring& state_dir, std::set<std::string>& out,
                           bool* index_ok = nullptr);
bool offline_store_contains(const std::wstring& state_dir, const std::string& match_id);

struct RemoveOfflineResult {
    bool ok = false;
    bool found = false;
    int exit_code = 0;  // 0 ok, 2 not found / validation, 3 server appears running, 1 I/O
    int removed = 0;
    std::string error;
    std::vector<std::string> removed_files;
    std::wstring index_path;
};

// Removes all index entries for match_id and their store .prp copies (never the
// library file). Refuses if local\admin.json exists and !allow_running.
RemoveOfflineResult remove_from_offline_store(const std::wstring& state_dir, const std::string& match_id,
                                              bool allow_running);

struct AddOfflineResult {
    bool ok = false;
    bool already = false;
    int exit_code = 0;
    std::string error;
    std::string output;
    std::wstring copied_path;
};

// Adds a .prp to the offline OpenWatch store through the native importer. If the
// match already exists in the store it is reported as already=true (no change).
AddOfflineResult add_to_offline_store(const std::wstring& base, const Config& cfg, const std::wstring& state_dir,
                                      const std::wstring& prp_path, const std::string& match_id,
                                      const std::wstring& account, bool allow_running, bool replace = false);

// True when state\local\admin.json exists or openwatch.exe is running.
bool offline_store_server_running(const std::wstring& state_dir);

// ---- Library <-> offline store auto-sync (v1.2.1) --------------------------
struct SyncOfflineResult {
    bool ok = true;
    bool skipped_running = false;  // server appears running; nothing written
    int added = 0;
    int already = 0;
    int skipped_partial = 0;
    int failed = 0;
    std::string error;
    std::vector<std::string> added_matches;
    std::vector<std::string> failed_matches;
};

// Best-effort sync of every complete library demo (<lib>\<match>\replay.prp) missing
// from the offline OpenWatch store. Preserves existing store entries, skips partial
// exports, skips all writes while a server appears to be running, and logs a summary
// to <base>\logs\library-offline-sync.log when anything is added or fails.
SyncOfflineResult sync_library_to_offline_store(const std::wstring& base, const Config& cfg,
                                                const std::wstring& state_dir, const std::wstring& lib_dir,
                                                bool check_running = true, const std::wstring& account = L"");

// ---- Delete Demo (v1.2.1): library + offline store copy --------------------
struct DeleteDemoResult {
    bool ok = false;
    bool refused_running = false;
    bool library_removed = false;
    bool store_removed = false;
    int store_entries_removed = 0;
    std::string error;
    std::string warning;  // library deleted but offline store cleanup failed
};

// Complete demo: refuses while a server appears running (unless allow_running);
// otherwise removes the library folder AND its offline-store entry/.prp copy when
// present (unrelated store entries are preserved). Partial: removes only the partial
// files, keeping any complete sibling and the offline store untouched.
DeleteDemoResult delete_library_demo(const std::wstring& state_dir, const std::wstring& lib_dir,
                                     const ExportFile& ef, const std::string& match_id, bool allow_running = false);

// ---- Live origin check -----------------------------------------------------
struct CheckLiveResult {
    bool ok = false;
    std::string error;
    std::string match_id;
    std::string root;
    std::string status;  // live | expired (empty on failure)
    bool expired = false;
    int http_status = 0;
    size_t chunks = 0;
    uint64_t wire_bytes = 0;
    double duration_s = 0.0;
};

CheckLiveResult check_live_url(const std::wstring& root, const std::string& match_id, int timeout_ms = 3000);
// Updates meta.json live_origin/status (LIVE or EXPIRED) and last_seen_utc.
CheckLiveResult check_live_entry(const std::wstring& lib_dir, const ExportFile& e,
                                 const std::wstring& root_override = L"", int timeout_ms = 3000);

}  // namespace ct
