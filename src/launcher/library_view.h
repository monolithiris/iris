// library_view.h -- pure (Win32-free) presentation state for the replay library
// list: row model, search/filter, sorting and selection helpers.
//
// The launcher's current single-selection / fixed-order list uses the default
// state (empty search, Filter::All, Sort::Default) which preserves exactly the
// legacy row order (library entries sorted by list_replay_entries, then
// live-only rows). Search/filter/sort and multi-select selection sets are
// provided here so the v1.5 toolbar/batch work can build on tested helpers
// without touching Win32 painting code.
#pragma once

#include <cstdint>
#include <set>
#include <string>
#include <vector>

namespace ct {

enum class LibraryFilter : int {
    All = 0,
    Live = 1,
    Imported = 2,
    Partial = 3,
    Expired = 4,
    LiveImported = 5,
    Recorded = 6,
};

enum class LibrarySort : int {
    Default = 0,           // preserve input order (legacy behavior)
    DateDesc = 1,
    DateAsc = 2,
    NameAsc = 3,
    NameDesc = 4,
    DurationDesc = 5,
    SizeDesc = 6,
    RecentlyModified = 7,
};

struct LibraryViewItem {
    std::wstring key;          // unique selection key (library rel path, "live:<match>" or "store:<match>")
    std::string match_id;
    std::wstring display_name;
    std::wstring happened_at;
    int64_t happened_epoch = 0;  // <=0 -> fallback to mtime
    double mtime = 0.0;
    double duration_s = 0.0;
    uint64_t size = 0;
    bool live_only = false;
    bool partial = false;
    bool live = false;            // LIVE tag (live origin live/reachable)
    bool imported = false;        // IMPORTED tag (library entry present)
    bool expired = false;         // EXPIRED tag
    bool recorded = false;        // RECORDED tag (Play Offline store recording, not in library)
    bool offline_present = false; // healthy copy in offline store (not a tag)
    // v1.6.0 unified inventory/store information
    bool store_only = false;
    bool in_library = false;
    bool store_index_present = false;
    bool store_healthy = false;
    bool career_visible = false;
    std::wstring career_reason;
    std::string store_file;
    uint64_t store_bytes = 0;
    std::string store_start;
    std::string store_end;
    double store_seconds = 0.0;
    bool has_map = false;
    long long map = 0;
    bool has_mode = false;
    long long mode = 0;
    std::string source;
};

struct LibraryViewState {
    std::wstring search;
    LibraryFilter filter = LibraryFilter::All;
    LibrarySort sort = LibrarySort::Default;

    bool is_default() const {
        return search.find_first_not_of(L" \t\r\n") == std::wstring::npos && filter == LibraryFilter::All &&
               sort == LibrarySort::Default;
    }
};

// String keys used for persistence (config.json "ui") and diagnostics.
const char* library_filter_name(LibraryFilter f);
const char* library_sort_name(LibrarySort s);
std::string library_filter_key(LibraryFilter f);
std::string library_sort_key(LibrarySort s);
LibraryFilter library_filter_from_string(const std::string& s);  // unknown -> All
LibrarySort library_sort_from_string(const std::string& s);      // unknown -> Default

// Matching helpers (case-insensitive; search tokens are whitespace-separated
// AND terms over display name, match id with/without hyphen, map, mode, source).
bool library_item_matches_search(const LibraryViewItem& item, const std::wstring& query);
bool library_item_matches_filter(const LibraryViewItem& item, LibraryFilter filter);

// Returns indices into `items` after filtering and sorting. Default state
// returns 0..n-1 in input order.
std::vector<size_t> library_view_apply(const std::vector<LibraryViewItem>& items, const LibraryViewState& state);
std::vector<size_t> library_view_filter(const std::vector<LibraryViewItem>& items, const std::wstring& search,
                                        LibraryFilter filter);
std::vector<size_t> library_view_sort(const std::vector<LibraryViewItem>& items, std::vector<size_t> indices,
                                      LibrarySort sort);

// Selection state hooks. Current UI keeps single selection (selected_key),
// selected_keys is the reserved case-insensitive set for v1.5 multi-select.
struct LibrarySelectionState {
    std::wstring selected_key;
    std::set<std::wstring> selected_keys;

    void select_single(const std::wstring& key);
    void clear();
    bool is_selected(const std::wstring& key) const;
    size_t count() const { return selected_keys.size(); }
    void prune(const std::vector<std::wstring>& visible_keys);
    int primary_index(const std::vector<std::wstring>& visible_keys) const;
};

std::wstring library_key_norm(const std::wstring& key);  // lowercase key for comparisons

// Selection reconciliation after a row rebuild: prefer `preferred_key` when it
// is still visible; otherwise keep `previous_index` clamped to the new list
// (-1 when the list is empty). Case-insensitive key comparison.
int library_view_reconcile_selection(const std::vector<std::wstring>& visible_keys,
                                     const std::wstring& preferred_key, int previous_index);

}  // namespace ct
