// preferences.h -- versioned launcher configuration + UI preferences.
//
// config.json (schema_version 2) is the single launcher config document. It is
// backward compatible with unversioned v1.4.1 config files (treat as schema 1):
// load_preferences validates/clamps known fields, applies safe defaults,
// migrates unversioned documents (backing up the original first), preserves
// unknown keys, backs up corrupt files to config.json.corrupt-<timestamp>
// (never deleting the original bytes), and writes atomically.
//
// Config struct lives in capture.h (shared with the capture/CLI code).
// load_or_create_config/save_config remain the stable capture.h API used by
// CLI code; they delegate here and preserve unknown keys + the "ui" block.
#pragma once

#include <string>

#include "capture.h"
#include "json.h"

namespace ct {

constexpr int kConfigSchemaVersion = 2;

// Launcher/UI preferences persisted in config.json under "ui". Only durable
// navigation/layout preferences live here; transient busy/progress/error state
// is never persisted.
struct UiPrefs {
    bool have_window = false;
    int window_x = 0;
    int window_y = 0;
    int window_w = 900;
    int window_h = 600;
    bool maximized = false;
    int last_tab = 0;        // 0 Play, 1 Live Game, 2 Replays
    int replays_subtab = 0;  // 0 Library, 1 Settings
    std::string library_sort = "default";
    std::string library_filter = "all";
    std::wstring library_search;              // remembered live search text
    double library_split_ratio = 0.46;        // list/details splitter ratio (clamped 0.20..0.75)
    bool library_metadata_line = true;        // optional date/duration metadata line in list rows
    std::wstring last_export_dir;             // remembered bundle destination root
    std::wstring last_import_dir;             // remembered Add Demo source folder
};

struct PreferencesInfo {
    bool created = false;
    bool loaded = false;
    bool migrated = false;          // schema upgrade written to disk
    bool upgraded_in_place = false; // any rewrite happened during load
    bool corrupt_recovered = false;
    std::wstring corrupt_backup;    // config.json.corrupt-<unix> copy of original bytes
    std::wstring migration_backup;  // config.json.v<N>.bak-<unix> copy before migration
    int schema_version_in = 0;      // 0 = absent/unversioned (treated as schema 1)
    int schema_version_out = kConfigSchemaVersion;
    std::string warning;            // human-readable recovery/migration warning
};

UiPrefs default_ui_prefs();
UiPrefs ui_prefs_from_json(const JValue* ui_obj);
void merge_ui_prefs_json(JValue& ui_obj, const UiPrefs& ui);

// Parses known config keys from a JSON object with validation/clamping and
// safe defaults; unknown keys are ignored here (preserved by save helpers).
bool config_from_json_object(const JValue& j, const std::wstring& base, Config& cfg, bool* normalized_changed = nullptr);

// Full load: creates defaults if missing, validates/migrates if present,
// recovers corrupt files with a backup. Returns true when usable config values
// are available (even after corrupt recovery); false only on unreadable file
// or corrupt file whose backup could not be made (original left untouched).
bool load_preferences(const std::wstring& base, Config& cfg, UiPrefs& ui, PreferencesInfo& info, std::string& err,
                      bool* created = nullptr);

// Atomic save merging cfg + ui into the existing document (preserving unknown
// top-level/ports/ui keys). Backs up an existing corrupt document before
// replacing it. Returns false with err on write failure (original untouched).
bool save_preferences(const std::wstring& base, const Config& cfg, const UiPrefs& ui, std::string& err);

}  // namespace ct
