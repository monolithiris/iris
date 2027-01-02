// replaymeta.h -- iris v1.2.1 replay library layout, metadata, migration and tags.
//
// Canonical library layout (one folder per demo):
//   <library>\<match-id>\replay.prp
//   <library>\<match-id>\manifest.json          (optional capture/harvest sidecar)
//   <library>\<match-id>\meta.json              (display name/date/source/live_origin)
//   <library>\<match-id>\raw\...                (optional raw wire/decoded chunks)
// Partial exports live beside the complete demo without clobbering it:
//   <library>\<match-id>\replay.partial.prp
//   <library>\<match-id>\meta.partial.json
//   <library>\<match-id>\manifest.partial.json  (optional partial capture sidecar)
//
// Legacy flat files (<match>.prp, <match>.manifest.json, <match>.meta.json,
// <match>.partial.prp, <match>.partial.meta.json and raw <match>\{wire,decoded,...})
// are migrated atomically (idempotent, no data loss) on library scan/init.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <cstdint>
#include <string>
#include <vector>

#include "capture.h"
#include "json.h"

namespace ct {

struct LiveOrigin {
    bool present = false;
    std::string root;           // normalized replay root (trailing '/')
    std::string match_id;       // 16hex-16hex
    std::string last_seen_utc;  // UTC ISO-8601 "YYYY-MM-DDTHH:MM:SSZ"
    std::string status;         // live | expired | unreachable
};

struct ReplayMeta {
    std::string match_id;  // 16hex-16hex (or sanitized stem for non-standard file names)
    std::wstring prp_path;
    std::wstring manifest_path;
    std::wstring meta_path;
    std::wstring display_name;
    std::wstring happened_at;        // ISO-8601 UTC, "YYYY-MM-DDTHH:MM:SSZ"
    std::string source = "unknown";  // local-store | http | capture | imported | manual | unknown
    double duration_s = 0.0;
    bool has_map = false;
    long long map = 0;
    bool has_mode = false;
    long long mode = 0;
    std::string updated_utc;
    LiveOrigin live_origin;

    uint64_t size = 0;
    double mtime = 0.0;
    bool partial = false;
    bool has_meta_file = false;
    // v1.4.2: preserve unreadable/malformed existing meta.json byte-for-byte.
    // meta_invalid = existing file is not valid JSON/object; meta_unreadable =
    // existing file could not be read. Defaults remain in memory for display
    // but save_replay_meta refuses to overwrite unless repair_replay_meta backs
    // up the original explicitly.
    bool meta_invalid = false;
    bool meta_unreadable = false;
    std::string meta_error;
    int64_t happened_epoch = 0;  // UTC seconds derived from happened_at (0 if unparsable)

    // Original meta.json object (preserves unknown fields on save).
    JValue raw_json;
};

struct ReplayEntry {
    ExportFile file;
    ReplayMeta meta;
};

// Availability tags (v1.4.0, v1.6.0 adds RECORDED): primary tags are LIVE (live server only),
// IMPORTED (saved locally in the iris library), LIVE + IMPORTED (both), or RECORDED
// (recorded by OpenWatch in Play Offline / Career only, not extracted to the library);
// warnings are PARTIAL and EXPIRED. Offline-store presence is kept only as a
// separate boolean (offline_ready), never as a tag/badge.
struct AvailabilityTags {
    bool live = false;     // live origin present and last known live/reachable
    bool offline = false;  // library file present (IMPORTED)
    bool partial = false;
    bool expired = false;  // live origin status expired/404
    bool offline_ready = false;  // healthy match copy in offline OpenWatch store (not a tag)
    bool recorded = false;  // store-only recording (RECORDED primary tag)
    std::string primary;   // "LIVE", "IMPORTED", "LIVE + IMPORTED", "RECORDED" (may be empty)
    std::vector<std::string> tags;  // primary (if any), PARTIAL, EXPIRED

    std::string joined(const char* sep = " · ") const;
};

// Tags for a library entry (offline=true) or live-only entry (offline=false).
// recorded=true marks a store-only recording (Play Offline store, not in the library).
AvailabilityTags compute_availability(bool offline, bool partial, const LiveOrigin& live_origin, bool offline_ready,
                                      bool recorded = false);
// Replays filter semantics: 0 All, 1 Live, 2 Imported (all library entries), 3 Live + Imported.
bool availability_matches_filter(const AvailabilityTags& t, int filter);
// Local Play Offline replay roots (loopback 127.0.0.1/localhost/::1 on port 23728 or
// 13728) are store content, not a live game server; they are never LIVE or EXPIRED.
bool is_local_offline_root(const std::string& root);
bool is_live_origin_local(const LiveOrigin& lo);
bool is_live_origin_live(const LiveOrigin& lo);
bool is_live_origin_expired(const LiveOrigin& lo);

// ---- File-name / layout helpers -------------------------------------------
std::string replay_match_id_from_name(const std::wstring& file_name);
std::wstring replay_meta_path_for(const std::wstring& dir, const std::wstring& file_name);      // legacy flat
std::wstring replay_manifest_path_for(const std::wstring& dir, const std::wstring& file_name);  // legacy flat
std::string default_replay_name(const std::string& match_id);
// Default display name "Map - Mode" (e.g. "Oasis - Control") from the bundled
// OpenWatch map list; empty when map/mode ids are 0 or the map list is absent.
std::wstring map_mode_default_display_name(uint32_t map_id, uint32_t mode_id);

std::wstring replay_demo_folder(const std::wstring& dir, const std::string& match_id);
std::wstring replay_prp_path(const std::wstring& dir, const std::string& match_id, bool partial = false);
std::wstring replay_meta_path(const std::wstring& dir, const std::string& match_id, bool partial = false);
std::wstring replay_manifest_path(const std::wstring& dir, const std::string& match_id, bool partial = false);
std::wstring replay_meta_path_for_entry(const std::wstring& dir, const ExportFile& e);
std::wstring replay_manifest_path_for_entry(const std::wstring& dir, const ExportFile& e);

// Build an ExportFile descriptor for a library-relative path (canonical
// "<match>\\replay.prp" / "<match>\\replay.partial.prp" or legacy flat name).
bool export_from_rel_path(const std::wstring& dir, const std::wstring& rel, ExportFile& out, std::string* err = nullptr);

// ---- Auto-migration --------------------------------------------------------
// Atomically migrates legacy flat library files/raw folders into the canonical
// folder layout. Idempotent; conflicting destinations are never overwritten
// (left in place and reported). Log lines are appended to <dir>\migration.log.
// Also runs the reversible map/mode tagged-qword migration on meta files.
// Returns the number of moved entries (>=0); errors are appended to log/err.
int migrate_replay_library(const std::wstring& dir, std::vector<std::string>* log = nullptr,
                           std::string* err = nullptr);

// Reversible, idempotent correction of meta.json/meta.partial.json records that
// stored tagged map/mode qwords (e.g. map 576460752303423579 -> 91). Only values
// whose high 32 bits match the known map/mode type tag are corrected; untagged
// 32-bit IDs are left untouched. Original raw values are preserved in
// legacy_map/legacy_mode (plus map_mode_migrated_utc) so revert can restore them.
// All user-authored/unknown fields are preserved. Invalid JSON is skipped and
// counted as an error, never overwritten.
struct MetaMigrationReport {
    int scanned = 0;
    int corrected = 0;
    int reverted = 0;
    int errors = 0;
    std::vector<std::string> changed_files;
    std::vector<std::string> error_messages;
};
MetaMigrationReport migrate_replay_meta_map_mode(const std::wstring& dir);
MetaMigrationReport revert_replay_meta_map_mode(const std::wstring& dir);

// ---- Date/time helpers. Input without a timezone is interpreted as local time and
// converted to UTC; stored values are always UTC "YYYY-MM-DDTHH:MM:SSZ".
bool parse_datetime_to_epoch(const std::wstring& input, bool local_if_no_tz, int64_t& epoch_out, std::string& err);
std::wstring iso_utc_from_epoch(int64_t epoch);
std::wstring local_display_from_iso(const std::wstring& iso);  // "YYYY-MM-DD HH:MM" local (fallback: raw)
bool normalize_local_datetime_input(const std::wstring& input, std::wstring& iso_utc_out, std::string& err);
std::string now_iso_utc();  // "YYYY-MM-DDTHH:MM:SSZ"

// ---- Metadata --------------------------------------------------------------
// Load metadata for one export. Missing meta gets defaults derived from sidecar /
// manifest / file mtime; create_if_missing writes the default meta atomically.
bool load_replay_meta(const std::wstring& dir, const ExportFile& e, ReplayMeta& out, bool create_if_missing,
                      std::string* err = nullptr);
bool save_replay_meta(const ReplayMeta& m, std::string* err = nullptr);
// Creates the export's meta file from sidecar/manifest defaults if missing; never
// overwrites an existing meta (preserves user-edited name/date/live_origin).
bool ensure_replay_meta(const std::wstring& dir, const std::wstring& prp_file_name, std::string* err = nullptr);
// Explicit user-requested metadata repair: when an existing meta.json is
// malformed/unreadable, copies original bytes to <meta>.corrupt-<unix>[-n],
// writes fresh defaults derived from sidecar/manifest/file mtime, and returns
// the repaired meta. Never called implicitly by refresh/migration/save.
bool repair_replay_meta(const std::wstring& dir, const ExportFile& e, ReplayMeta& out,
                        std::wstring* backup_path = nullptr, std::string* err = nullptr);

// Updates (or creates) live_origin on an export's meta and saves atomically,
// preserving display name/date and unknown fields. status: "live" | "expired".
bool set_live_origin_for_entry(const std::wstring& dir, const ExportFile& e, const std::string& root,
                               const std::string& match_id, const std::string& status, std::string* err = nullptr);

// Lists library exports (canonical folders + any unmigrated legacy flat files),
// migrating legacy files first, lazily creating missing meta files, sorted by
// happened_at desc (fallback mtime desc), then name.
std::vector<ReplayEntry> list_replay_entries(const std::wstring& dir, bool create_missing = true);

// Deletes a library export. Complete: removes the demo folder (replay.prp,
// manifest.json, meta.json, raw/, etc). Partial: removes replay.partial.prp +
// meta.partial.json + manifest.partial.json, keeping a complete sibling intact
// (removes the folder only when no complete export remains).
bool delete_replay_entry(const std::wstring& dir, const ExportFile& e, std::string* err = nullptr);

}  // namespace ct
