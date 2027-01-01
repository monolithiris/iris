// replaymeta.h -- per-export replay metadata (<match>.meta.json) for the Replay Manager:
// default creation from harvest sidecars / manifest / file mtime, editable name + happened_at
// (stored as UTC ISO-8601), listing sorted by happened_at, and strict file deletion.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <cstdint>
#include <string>
#include <vector>

#include "capture.h"

namespace ct {

struct ReplayMeta {
    std::string match_id;  // 16hex-16hex (or sanitized stem for non-standard file names)
    std::wstring prp_path;
    std::wstring manifest_path;
    std::wstring meta_path;
    std::wstring display_name;
    std::wstring happened_at;        // ISO-8601 UTC, "YYYY-MM-DDTHH:MM:SSZ"
    std::string source = "unknown";  // local-store | http | capture | imported | unknown
    double duration_s = 0.0;
    bool has_map = false;
    long long map = 0;
    bool has_mode = false;
    long long mode = 0;
    std::string updated_utc;

    uint64_t size = 0;
    double mtime = 0.0;
    bool partial = false;
    bool has_meta_file = false;
    int64_t happened_epoch = 0;  // UTC seconds derived from happened_at (0 if unparsable)
};

struct ReplayEntry {
    ExportFile file;
    ReplayMeta meta;
};

// File-name helpers
std::string replay_match_id_from_name(const std::wstring& file_name);
std::wstring replay_meta_path_for(const std::wstring& dir, const std::wstring& file_name);
std::wstring replay_manifest_path_for(const std::wstring& dir, const std::wstring& file_name);
std::string default_replay_name(const std::string& match_id);

// Date/time helpers. Input without a timezone is interpreted as local time and converted
// to UTC; stored values are always UTC "YYYY-MM-DDTHH:MM:SSZ".
bool parse_datetime_to_epoch(const std::wstring& input, bool local_if_no_tz, int64_t& epoch_out, std::string& err);
std::wstring iso_utc_from_epoch(int64_t epoch);
std::wstring local_display_from_iso(const std::wstring& iso);  // "YYYY-MM-DD HH:MM" local (fallback: raw)
bool normalize_local_datetime_input(const std::wstring& input, std::wstring& iso_utc_out, std::string& err);

// Load metadata for one export. When <stem>.meta.json is missing, defaults are derived
// (name "Replay <first8>", happened_at from sidecar start/end/generated or file mtime,
// source from sidecar, duration/map/mode from sidecar/manifest). create_if_missing writes
// the default meta file atomically. Returns false only when creation was requested and failed.
bool load_replay_meta(const std::wstring& dir, const ExportFile& e, ReplayMeta& out, bool create_if_missing,
                      std::string* err = nullptr);
bool save_replay_meta(const ReplayMeta& m, std::string* err = nullptr);
// Creates <stem>.meta.json from sidecar/manifest defaults if it does not exist yet; never
// overwrites an existing meta (preserves user-edited name/date).
bool ensure_replay_meta(const std::wstring& dir, const std::wstring& prp_file_name, std::string* err = nullptr);

// Lists *.prp exports (including *.partial.prp, tagged partial), lazily creating missing
// meta files, sorted by happened_at desc (fallback mtime desc), then name.
std::vector<ReplayEntry> list_replay_entries(const std::wstring& dir, bool create_missing = true);

// Deletes a replay export: .prp + .manifest.json + .meta.json (+ <match>/ raw folder).
// For *.partial.prp only the partial .prp and its partial meta file are removed.
bool delete_replay_entry(const std::wstring& dir, const ExportFile& e, std::string* err = nullptr);

}  // namespace ct
