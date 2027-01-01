// staged_import.h -- v1.5 staged import review model: preflight selected
// files/folders (multi-file / multi-folder / recursive) into editable rows
// with proposed Name/Date, match id, duration/map/mode and duplicate/conflict
// status before committing via add_demo_to_library in a background job.
// Never modifies source files; commit remains authoritative strict add-demo.
#pragma once

#include <string>
#include <vector>

namespace ct {

struct StagedImportRow {
    std::wstring source_path;   // original file/folder path passed to add_demo
    std::wstring source_prp;    // resolved replay.prp (for display)
    std::wstring proposed_name;
    std::wstring default_local;  // default local date display derived from source
    std::wstring proposed_date;  // editable local "YYYY-MM-DD HH:MM"
    std::wstring date_iso;       // derived default UTC ISO
    std::string match_id;
    double duration_s = 0.0;
    bool duration_known = false;
    bool has_map = false;
    long long map = 0;
    bool has_mode = false;
    long long mode = 0;
    std::wstring map_name;
    std::wstring mode_name;
    std::string status;  // ready | identical | duplicate-batch | conflict | invalid | partial
    std::wstring detail;
    bool include = true;
    bool blocked = false;   // conflict/invalid/partial cannot be included
    bool identical = false; // already in library with same content (can include to update meta)
    bool date_override() const { return !proposed_date.empty() && proposed_date != default_local; }
};

struct StageImportResult {
    bool ok = true;
    std::wstring message;
    std::vector<StagedImportRow> rows;
};

// Expands paths (supports .prp files, demo folders, multi-folder lists and
// recursive subfolder scan when recursive=true), dedupes, and preflights
// against the library and within the batch.
StageImportResult stage_import_paths(const std::wstring& lib_dir, const std::vector<std::wstring>& paths, bool recursive);
// Re-runs preflight/duplicate status on existing rows after edits/removals.
void restage_import_rows(const std::wstring& lib_dir, std::vector<StagedImportRow>& rows);
// Applies user edits to one row's Name/Date after validation. Returns false with
// err when Name is empty/too long or Date invalid (row unchanged on failure).
bool staged_import_row_edit(StagedImportRow& row, const std::wstring& new_name, const std::wstring& new_date,
                            std::wstring& err);
// Path expansion helper (exposed for tests).
std::vector<std::wstring> expand_staged_import_paths(const std::wstring& path, bool recursive);

}  // namespace ct
