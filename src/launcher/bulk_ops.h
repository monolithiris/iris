// bulk_ops.h -- pure planning/normalization helpers for batch creator actions
// (rename, date set/shift, user tags/notes/rating/collection) with preview data.
#pragma once

#include <cstdint>
#include <string>
#include <vector>

#include "replaymeta.h"

namespace ct {

// ---- Tags/notes/rating/collection helpers ---------------------------------
std::vector<std::string> split_tags_csv(const std::wstring& csv);
std::wstring join_tags_csv(const std::vector<std::string>& tags);
void normalize_user_tags(std::vector<std::string>& tags);  // trim, drop empty, dedupe case-insensitive, cap 64

struct MetaPatch {
    bool tags_set = false;
    std::vector<std::string> tags;
    bool notes_set = false;
    std::string notes;
    bool rating_set = false;
    int rating = 0;
    bool collection_set = false;
    std::string collection;
    bool any() const { return tags_set || notes_set || rating_set || collection_set; }
};
void apply_meta_patch(ReplayMeta& meta, const MetaPatch& patch);

// ---- Batch rename ----------------------------------------------------------
struct BulkRenameSpec {
    std::wstring prefix;
    std::wstring suffix;
    bool use_find_replace = true;
    bool case_sensitive = false;
    std::wstring find_text;
    std::wstring replace_text;
};
std::wstring apply_bulk_rename_name(const std::wstring& old_name, const BulkRenameSpec& spec);
struct BulkRenamePreviewRow {
    std::wstring key;
    std::string match_id;
    std::wstring old_name;
    std::wstring new_name;
    bool ok = true;
    bool warning = false;  // duplicate display-name collision (allowed but flagged)
    std::wstring collision_with;
    std::wstring message;
};
// entries: all library entries; selected_keys: stable keys to rename.
// Duplicate names among selected/other library entries flag warning/collision_with.
std::vector<BulkRenamePreviewRow> preview_bulk_rename(const std::vector<ReplayEntry>& entries,
                                                      const std::vector<std::wstring>& selected_keys,
                                                      const BulkRenameSpec& spec);

// ---- Batch date set / shift ------------------------------------------------
struct BulkDateSpec {
    enum Mode { SetLocal = 0, ShiftSeconds = 1 };
    int mode = ShiftSeconds;
    std::wstring set_local;       // "YYYY-MM-DD" or "YYYY-MM-DD HH:MM" for SetLocal
    int64_t shift_seconds = 0;    // signed seconds for ShiftSeconds (preserves seconds/timezone instant)
};
struct BulkDatePreviewRow {
    std::wstring key;
    std::string match_id;
    std::wstring display_name;
    std::wstring old_iso;
    std::wstring new_iso;
    std::wstring old_local;
    std::wstring new_local;
    bool ok = true;
    bool warning = false;
    std::wstring message;
};
// Applies spec to old_iso. Shift adds exact seconds to original instant (seconds
// preserved); SetLocal normalizes local date/time (seconds 00).
bool bulk_date_apply(const std::wstring& old_iso, const BulkDateSpec& spec, std::wstring& new_iso, std::string& err);
// Parses a signed shift expression like "+30m", "-2h", "+1d", "1d 2h", "-90s".
bool parse_bulk_shift_spec(const std::wstring& text, int64_t& shift_seconds, std::wstring& err);
std::vector<BulkDatePreviewRow> preview_bulk_date(const std::vector<ReplayEntry>& entries,
                                                  const std::vector<std::wstring>& selected_keys,
                                                  const BulkDateSpec& spec);

}  // namespace ct
