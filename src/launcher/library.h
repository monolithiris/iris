// library.h -- iris v1.2.1 replay library operations: manual Add Demo, export bundle,
// offline OpenWatch store add/remove/sync and live-origin check.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <functional>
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

// v1.6.0 legacy accessibility: adopt recordings left by older overlay versions in
// the legacy Documents\demos\imported folder into the canonical library. Originals
// are never moved/modified; identical existing library copies are no-ops, different
// content for an existing match id is refused, invalid/partial files are skipped.
struct LegacyAdoptResult {
    bool dir_present = false;
    int scanned = 0;
    int imported = 0;
    int existed = 0;
    int skipped = 0;
    std::wstring legacy_dir;
    std::vector<std::wstring> imported_paths;  // canonical library replay.prp paths
    std::string error;
};
LegacyAdoptResult adopt_legacy_demo_imports(const std::wstring& base, const Config& cfg, const std::wstring& lib_dir);

// ---- Export Bundle ---------------------------------------------------------
std::wstring sanitize_bundle_name(const std::wstring& name, const std::string& match_id);

enum class ExportCollisionPolicy {
    KeepBoth = 0,  // never overwrite; unique suffix " (<n>)" (default, non-interactive safe)
    Replace = 1,   // explicit opt-in; replaces existing bundle atomically via backup swap
    Cancel = 2,    // refuse with nonzero exit; existing bundle untouched
};

struct ExportBundleOptions {
    ExportCollisionPolicy policy = ExportCollisionPolicy::KeepBoth;
    bool simulate_stage_failure = false;  // test hook: fail after staging copy, before commit
};

struct ExportBundleResult {
    bool ok = false;
    int exit_code = 0;  // 0 ok, 4 cancelled/refused on collision, 1 error
    std::string error;
    std::wstring display_name;
    std::wstring bundle_dir;
    std::wstring prp_path;
    std::wstring meta_path;
    // v1.4.1 safety/report fields
    std::string outcome;       // success | keep-both | replaced | cancelled | error
    bool collision = false;
    bool kept_both = false;
    bool replaced = false;
    bool cancelled = false;
    std::wstring sanitized_name;
    std::wstring destination_root;
    std::wstring requested_bundle_dir;
    std::wstring collided_with;
    std::string collision_reason;  // existing-folder | existing-file | case-insensitive | within-batch | sanitized-identical
};

// Preflight collision check for one bundle (no writes): fills sanitized_name,
// requested_bundle_dir, collision/collision_reason/collided_with. ok=false on
// input/metadata error; collision=true when a destination conflict exists.
ExportBundleResult preflight_export_bundle(const std::wstring& lib_dir, const ExportFile& e,
                                           const std::wstring& dest_root);

// Writes <dest>\<Sanitized Name>\<Sanitized Name>.prp + meta.json (name preserved).
// Default policy KeepBoth never silently overwrites. Stages .prp + meta.json,
// validates sizes/hashes, then commits the pair atomically (Replace swaps via
// backup so a failure leaves the prior bundle untouched).
ExportBundleResult export_replay_bundle(const std::wstring& lib_dir, const ExportFile& e,
                                        const std::wstring& dest_root,
                                        ExportCollisionPolicy policy = ExportCollisionPolicy::KeepBoth);
ExportBundleResult export_replay_bundle_ex(const std::wstring& lib_dir, const ExportFile& e,
                                           const std::wstring& dest_root, const ExportBundleOptions& opt);
// Batch export: preflights all items (including within-batch/case-insensitive/
// sanitized collisions), applies policy per item, returns per-item outcomes.
std::vector<ExportBundleResult> export_replay_bundles(const std::wstring& lib_dir,
                                                      const std::vector<ExportFile>& entries,
                                                      const std::wstring& dest_root,
                                                      const ExportBundleOptions& opt = ExportBundleOptions{});

// ---- Offline OpenWatch store (<state>\local\replays\index.json) ------------
// v1.6.0: read-only inventory of OpenWatch's Play Offline store (Career > Replays).
struct StorePlayerInfo {
    uint64_t account = 0;
    bool bot = false;
};

struct OfflineStoreEntry {
    std::string match_id;  // 16hex-16hex lower
    std::string file;      // <32hex>.prp file name in the store folder
    uint64_t bytes = 0;
    bool healthy = false;  // file exists, non-empty, size == bytes
    std::string start;
    std::string end;
    int64_t start_epoch = 0;
    int64_t end_epoch = 0;
    double seconds = 0.0;
    uint64_t map = 0;
    uint64_t mode = 0;
    int winner = 0;
    std::vector<StorePlayerInfo> players;
    std::vector<uint64_t> pinned_by;
    bool training = false;  // mode 0x0230000000000018 (Practice Range) / ...19 (Tutorial)
};

struct OfflineStoreInventory {
    bool index_exists = false;
    bool index_parsed = false;
    std::wstring index_path;
    size_t total_entries = 0;  // raw replays[] entry count (including malformed ids)
    std::vector<OfflineStoreEntry> entries;
    std::string error;
    bool usable() const { return !index_exists || index_parsed; }
};

// Reads and validates index.json without modifying anything. Never throws; parse
// failures set index_parsed=false + error.
OfflineStoreInventory read_offline_store(const std::wstring& state_dir);

// Career > Replays visibility matching vendored OpenWatch internal/replays/store.go Recent:
// visible if pinned by the account, else if non-training and a non-bot player has the
// account and it is among the newest 10 such entries sorted by end desc (file tiebreak).
// Hidden entries carry a short human-readable reason.
struct CareerVisibility {
    bool visible = false;
    bool pinned = false;
    bool linked = false;      // non-bot player with the account id
    bool training = false;
    bool in_top10 = false;
    int recent_rank = 0;      // 1-based rank among linked non-training entries (0 if not linked)
    std::string reason;       // empty when visible; human reason when hidden
};
// Derives the OpenWatch account id from config.account (empty/blank -> 0).
uint64_t account_id_from_name(const std::wstring& account_name);
CareerVisibility compute_career_visibility(const OfflineStoreEntry& entry,
                                           const std::vector<OfflineStoreEntry>& all_entries,
                                           uint64_t account_id);

// v1.4.2: only counts entries whose store file exists (random 32hex.prp name),
// is non-empty and whose size matches the entry "bytes" field when present.
// Missing/truncated store copies are treated as absent so sync re-imports.
bool offline_store_matches(const std::wstring& state_dir, std::set<std::string>& out,
                           bool* index_ok = nullptr);
bool offline_store_contains(const std::wstring& state_dir, const std::string& match_id);
// Raw index-entry presence ignoring store file health (used to replace/drop
// unhealthy entries during sync/delete without touching other entries).
bool offline_store_index_contains(const std::wstring& state_dir, const std::string& match_id);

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

// Test seam for the openwatch.exe process probe used by server/stale checks.
// Production passes nullptr (default) -> real find_processes("openwatch.exe").
// Selftest/fixtures inject a deterministic double so results never depend on
// whether an external OpenWatch happens to be running on the host.
void set_offline_openwatch_probe_for_tests(std::function<bool()> probe);
bool offline_openwatch_process_running();

// ---- Stale runtime marker recovery (v1.4.1) --------------------------------
// admin.json exists but neither this launcher's OpenWatch child nor any
// openwatch.exe process is alive -> stale marker. Detection never mutates state.
struct StaleMarkerStatus {
    bool admin_present = false;
    bool openwatch_running = false;
    bool child_running = false;
    bool active = false;  // admin present AND (openwatch process or launcher child)
    bool stale = false;   // admin present AND not active
    std::wstring state_dir;
    std::wstring admin_path;
};
StaleMarkerStatus check_stale_marker(const std::wstring& state_dir, bool child_running = false);

struct ClearStaleMarkerResult {
    bool ok = false;
    bool removed = false;
    bool refused_active = false;
    int exit_code = 0;  // 0 ok/none, 3 active server/marker, 1 I/O
    std::string error;
    std::wstring admin_path;
    std::wstring backup_path;  // stale admin.json renamed here (reversible recovery)
};
// Safe recovery: refuses unless admin.json is stale (no child, no openwatch.exe);
// moves admin.json aside to admin.json.stale-<unix> so sync/delete unblock.
ClearStaleMarkerResult clear_stale_admin_marker(const std::wstring& state_dir, bool child_running = false);

// ---- Library <-> offline store auto-sync (v1.2.1) --------------------------
struct SyncOfflineResult {
    bool ok = true;
    bool skipped_running = false;  // server appears running; nothing written
    bool skipped_stale_marker = false;
    std::string skipped_reason;    // human-readable reason when skipped_running
    int added = 0;
    int already = 0;
    int repaired = 0;  // unhealthy index entry (missing/size-mismatch store file) re-imported from library
    int skipped_partial = 0;
    int failed = 0;
    std::string error;
    std::vector<std::string> added_matches;
    std::vector<std::string> repaired_matches;
    std::vector<std::string> failed_matches;
};

// Best-effort sync of every complete library demo (<lib>\<match>\replay.prp) missing
// from the offline OpenWatch store. Preserves existing store entries, skips partial
// exports, skips all writes while a server appears to be running, and logs a summary
// to <base>\logs\library-offline-sync.log when anything is added or fails.
SyncOfflineResult sync_library_to_offline_store(const std::wstring& base, const Config& cfg,
                                                const std::wstring& state_dir, const std::wstring& lib_dir,
                                                bool check_running = true, const std::wstring& account = L"");

// ---- Delete confirmation identity (v1.4.2) ---------------------------------
// Snapshot captured when the delete dialog opens; resolution is by stable key
// + identity, never by current row index/selection.
struct DeleteConfirmTarget {
    std::wstring key;
    std::string match_id;
    bool partial = false;
    std::wstring display_name;
};
enum class DeleteTargetState {
    Ok = 0,
    Missing = 1,          // key not in current entries (deleted/renamed externally)
    IdentityChanged = 2,  // same key but match id/partial flag changed
};
DeleteTargetState resolve_delete_target(const std::vector<ReplayEntry>& entries, const DeleteConfirmTarget& target,
                                        int* index_out = nullptr);

// ---- Delete Demo (v1.2.1): library + offline store copy --------------------
struct DeleteDemoResult {
    bool ok = false;
    bool refused_running = false;
    bool refused_stale_marker = false;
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
