// library_view.cpp -- pure library list filtering/sorting/selection helpers.
#include "library_view.h"

#include <algorithm>

#include "util.h"

namespace ct {

const char* library_filter_name(LibraryFilter f) {
    switch (f) {
        case LibraryFilter::Live: return "Live";
        case LibraryFilter::Imported: return "Imported";
        case LibraryFilter::Partial: return "Partial";
        case LibraryFilter::Expired: return "Expired";
        case LibraryFilter::LiveImported: return "Live + Imported";
        case LibraryFilter::All:
        default: return "All";
    }
}

const char* library_sort_name(LibrarySort s) {
    switch (s) {
        case LibrarySort::DateDesc: return "Date (newest)";
        case LibrarySort::DateAsc: return "Date (oldest)";
        case LibrarySort::NameAsc: return "Name (A-Z)";
        case LibrarySort::NameDesc: return "Name (Z-A)";
        case LibrarySort::DurationDesc: return "Duration";
        case LibrarySort::SizeDesc: return "Size";
        case LibrarySort::RecentlyModified: return "Recently modified";
        case LibrarySort::Default:
        default: return "Default";
    }
}

std::string library_filter_key(LibraryFilter f) {
    switch (f) {
        case LibraryFilter::Live: return "live";
        case LibraryFilter::Imported: return "imported";
        case LibraryFilter::Partial: return "partial";
        case LibraryFilter::Expired: return "expired";
        case LibraryFilter::LiveImported: return "live_imported";
        case LibraryFilter::All:
        default: return "all";
    }
}

std::string library_sort_key(LibrarySort s) {
    switch (s) {
        case LibrarySort::DateDesc: return "date_desc";
        case LibrarySort::DateAsc: return "date_asc";
        case LibrarySort::NameAsc: return "name_asc";
        case LibrarySort::NameDesc: return "name_desc";
        case LibrarySort::DurationDesc: return "duration_desc";
        case LibrarySort::SizeDesc: return "size_desc";
        case LibrarySort::RecentlyModified: return "recently_modified";
        case LibrarySort::Default:
        default: return "default";
    }
}

LibraryFilter library_filter_from_string(const std::string& s) {
    std::string l = lower_s(s);
    if (l == "live") return LibraryFilter::Live;
    if (l == "imported") return LibraryFilter::Imported;
    if (l == "partial") return LibraryFilter::Partial;
    if (l == "expired") return LibraryFilter::Expired;
    if (l == "live_imported" || l == "live+imported" || l == "live+imported") return LibraryFilter::LiveImported;
    return LibraryFilter::All;
}

LibrarySort library_sort_from_string(const std::string& s) {
    std::string l = lower_s(s);
    if (l == "date_desc" || l == "date") return LibrarySort::DateDesc;
    if (l == "date_asc") return LibrarySort::DateAsc;
    if (l == "name_asc" || l == "name") return LibrarySort::NameAsc;
    if (l == "name_desc") return LibrarySort::NameDesc;
    if (l == "duration_desc" || l == "duration") return LibrarySort::DurationDesc;
    if (l == "size_desc" || l == "size") return LibrarySort::SizeDesc;
    if (l == "recently_modified" || l == "modified") return LibrarySort::RecentlyModified;
    return LibrarySort::Default;
}

wchar_t lower_wchar(wchar_t c) {
    if (c >= L'A' && c <= L'Z') return (wchar_t)(c - L'A' + L'a');
    return c;
}

std::wstring library_key_norm(const std::wstring& key) {
    std::wstring out;
    out.reserve(key.size());
    for (wchar_t c : key) out.push_back(lower_wchar(c));
    return out;
}

namespace {

int64_t item_epoch_key(const LibraryViewItem& it) {
    if (it.happened_epoch > 0) return it.happened_epoch;
    return (int64_t)it.mtime;
}

std::wstring item_name_lower(const LibraryViewItem& it) {
    std::wstring n = it.display_name.empty() ? it.key : it.display_name;
    return library_key_norm(n);
}

std::wstring item_haystack(const LibraryViewItem& it) {
    std::wstring h;
    h += library_key_norm(it.display_name);
    h += L" ";
    std::wstring mid = library_key_norm(utf8_to_wide(it.match_id));
    h += mid;
    std::wstring compact;
    for (wchar_t c : mid)
        if (c != L'-') compact.push_back(c);
    if (compact != mid) {
        h += L" ";
        h += compact;
    }
    if (it.has_map) {
        h += L" map:" + std::to_wstring(it.map) + L" " + std::to_wstring(it.map);
        if (!it.map_name.empty()) h += L" " + library_key_norm(it.map_name);
    }
    if (it.has_mode) {
        h += L" mode:" + std::to_wstring(it.mode) + L" " + std::to_wstring(it.mode);
        if (!it.mode_name.empty()) h += L" " + library_key_norm(it.mode_name);
    }
    if (!it.source.empty()) h += L" " + library_key_norm(utf8_to_wide(it.source));
    if (!it.collection.empty()) h += L" " + library_key_norm(utf8_to_wide(it.collection));
    for (const auto& tag : it.user_tags) h += L" " + library_key_norm(utf8_to_wide(tag));
    if (!it.notes.empty()) h += L" " + library_key_norm(utf8_to_wide(it.notes));
    if (it.rating > 0) h += L" rating:" + std::to_wstring(it.rating) + L" " + std::to_wstring(it.rating) + L"star";
    h += L" ";
    h += library_key_norm(it.key);
    h += L" ";
    h += library_key_norm(it.happened_at);
    return h;
}

std::vector<std::wstring> split_terms(const std::wstring& query) {
    std::vector<std::wstring> terms;
    std::wstring cur;
    for (wchar_t c : query) {
        if (c == L' ' || c == L'\t' || c == L'\r' || c == L'\n') {
            if (!cur.empty()) {
                terms.push_back(library_key_norm(cur));
                cur.clear();
            }
        } else {
            cur.push_back(c);
        }
    }
    if (!cur.empty()) terms.push_back(library_key_norm(cur));
    return terms;
}

}  // namespace

bool library_item_matches_search(const LibraryViewItem& item, const std::wstring& query) {
    std::vector<std::wstring> terms = split_terms(query);
    if (terms.empty()) return true;
    std::wstring hay = item_haystack(item);
    for (const auto& t : terms) {
        if (hay.find(t) == std::wstring::npos) return false;
    }
    return true;
}

bool library_item_matches_filter(const LibraryViewItem& item, LibraryFilter filter) {
    switch (filter) {
        case LibraryFilter::All: return true;
        case LibraryFilter::Live: return item.live;
        case LibraryFilter::Imported: return item.imported;
        case LibraryFilter::Partial: return item.partial;
        case LibraryFilter::Expired: return item.expired;
        case LibraryFilter::LiveImported: return item.live && item.imported;
        default: return true;
    }
}

std::vector<int> library_filter_counts(const std::vector<LibraryViewItem>& items, const std::wstring& search) {
    std::vector<int> counts(6, 0);
    for (const auto& it : items) {
        if (!library_item_matches_search(it, search)) continue;
        for (int f = 0; f <= 5; ++f) {
            if (library_item_matches_filter(it, (LibraryFilter)f)) counts[(size_t)f]++;
        }
    }
    return counts;
}

std::vector<size_t> library_view_filter(const std::vector<LibraryViewItem>& items, const std::wstring& search,
                                        LibraryFilter filter) {
    std::vector<size_t> out;
    out.reserve(items.size());
    for (size_t i = 0; i < items.size(); ++i) {
        const LibraryViewItem& it = items[i];
        if (!library_item_matches_filter(it, filter)) continue;
        if (!library_item_matches_search(it, search)) continue;
        out.push_back(i);
    }
    return out;
}

std::vector<size_t> library_view_sort(const std::vector<LibraryViewItem>& items, std::vector<size_t> indices,
                                      LibrarySort sort) {
    if (sort == LibrarySort::Default) return indices;
    auto tie_key = [&](size_t idx) { return library_key_norm(items[idx].key); };
    std::stable_sort(indices.begin(), indices.end(), [&](size_t ia, size_t ib) {
        const LibraryViewItem& a = items[ia];
        const LibraryViewItem& b = items[ib];
        switch (sort) {
            case LibrarySort::DateDesc: {
                int64_t ka = item_epoch_key(a), kb = item_epoch_key(b);
                if (ka != kb) return ka > kb;
                if (a.mtime != b.mtime) return a.mtime > b.mtime;
                return tie_key(ia) < tie_key(ib);
            }
            case LibrarySort::DateAsc: {
                int64_t ka = item_epoch_key(a), kb = item_epoch_key(b);
                if (ka != kb) return ka < kb;
                if (a.mtime != b.mtime) return a.mtime < b.mtime;
                return tie_key(ia) < tie_key(ib);
            }
            case LibrarySort::NameAsc: {
                std::wstring na = item_name_lower(a), nb = item_name_lower(b);
                if (na != nb) return na < nb;
                int64_t ka = item_epoch_key(a), kb = item_epoch_key(b);
                if (ka != kb) return ka > kb;
                return tie_key(ia) < tie_key(ib);
            }
            case LibrarySort::NameDesc: {
                std::wstring na = item_name_lower(a), nb = item_name_lower(b);
                if (na != nb) return na > nb;
                int64_t ka = item_epoch_key(a), kb = item_epoch_key(b);
                if (ka != kb) return ka > kb;
                return tie_key(ia) < tie_key(ib);
            }
            case LibrarySort::DurationDesc: {
                if (a.duration_s != b.duration_s) return a.duration_s > b.duration_s;
                int64_t ka = item_epoch_key(a), kb = item_epoch_key(b);
                if (ka != kb) return ka > kb;
                return tie_key(ia) < tie_key(ib);
            }
            case LibrarySort::SizeDesc: {
                if (a.size != b.size) return a.size > b.size;
                int64_t ka = item_epoch_key(a), kb = item_epoch_key(b);
                if (ka != kb) return ka > kb;
                return tie_key(ia) < tie_key(ib);
            }
            case LibrarySort::RecentlyModified: {
                if (a.mtime != b.mtime) return a.mtime > b.mtime;
                int64_t ka = item_epoch_key(a), kb = item_epoch_key(b);
                if (ka != kb) return ka > kb;
                return tie_key(ia) < tie_key(ib);
            }
            case LibrarySort::Default:
            default: return ia < ib;
        }
    });
    return indices;
}

std::vector<size_t> library_view_apply(const std::vector<LibraryViewItem>& items, const LibraryViewState& state) {
    std::vector<size_t> idx = library_view_filter(items, state.search, state.filter);
    return library_view_sort(items, std::move(idx), state.sort);
}

void LibrarySelectionState::select_single(const std::wstring& key) {
    selected_key = key;
    selected_keys.clear();
    if (!key.empty()) selected_keys.insert(library_key_norm(key));
}

void LibrarySelectionState::toggle(const std::wstring& key) {
    if (key.empty()) return;
    std::wstring norm = library_key_norm(key);
    if (selected_keys.count(norm)) {
        selected_keys.erase(norm);
        if (library_key_norm(selected_key) == norm) selected_key.clear();
    } else {
        selected_keys.insert(norm);
        selected_key = key;
    }
}

void LibrarySelectionState::add(const std::wstring& key) {
    if (key.empty()) return;
    selected_keys.insert(library_key_norm(key));
    if (selected_key.empty() || !selected_keys.count(library_key_norm(selected_key))) selected_key = key;
}

void LibrarySelectionState::clear() {
    selected_key.clear();
    selected_keys.clear();
}

bool LibrarySelectionState::is_selected(const std::wstring& key) const {
    return selected_keys.count(library_key_norm(key)) != 0;
}

void library_selection_click(LibrarySelectionState& sel, const std::wstring& key,
                             const std::vector<std::wstring>& visible_keys, bool ctrl, bool shift,
                             std::wstring& anchor_key) {
    if (key.empty()) return;
    if (shift && !visible_keys.empty()) {
        int anchor_idx = -1, click_idx = -1;
        std::wstring want_anchor = library_key_norm(!anchor_key.empty() ? anchor_key : sel.selected_key);
        std::wstring want_click = library_key_norm(key);
        for (size_t i = 0; i < visible_keys.size(); ++i) {
            std::wstring k = library_key_norm(visible_keys[i]);
            if (!want_anchor.empty() && k == want_anchor) anchor_idx = (int)i;
            if (k == want_click) click_idx = (int)i;
        }
        if (click_idx < 0) return;
        if (anchor_idx < 0) anchor_idx = click_idx;
        int lo = std::min(anchor_idx, click_idx), hi = std::max(anchor_idx, click_idx);
        if (!ctrl) sel.selected_keys.clear();
        for (int i = lo; i <= hi; ++i) sel.selected_keys.insert(library_key_norm(visible_keys[(size_t)i]));
        sel.selected_key = key;
        if (anchor_key.empty()) anchor_key = visible_keys[(size_t)anchor_idx];
        return;
    }
    if (ctrl) {
        bool was_selected = sel.is_selected(key);
        sel.toggle(key);
        if (!was_selected) {
            sel.selected_key = key;
            anchor_key = key;
        } else if (sel.selected_key.empty() && !sel.selected_keys.empty()) {
            sel.selected_key = key;
        }
        return;
    }
    sel.select_single(key);
    anchor_key = key;
}

void library_selection_select_all_visible(LibrarySelectionState& sel, const std::vector<std::wstring>& visible_keys) {
    for (const auto& k : visible_keys)
        if (!k.empty()) sel.selected_keys.insert(library_key_norm(k));
    if (sel.selected_key.empty() || !sel.selected_keys.count(library_key_norm(sel.selected_key))) {
        for (const auto& k : visible_keys)
            if (sel.selected_keys.count(library_key_norm(k))) {
                sel.selected_key = k;
                break;
            }
    }
}

double clamp_library_split_ratio(double ratio, double content_width) {
    double w = content_width > 1.0 ? content_width : 1.0;
    double base = w - 10.0;  // gap between list and details
    if (!(ratio > 0.0)) ratio = 0.46;
    double left = ratio * base;
    double max_left = base - 240.0;  // min details width
    double min_left = 220.0;         // min list width
    if (max_left < min_left) {
        // Very narrow content: split evenly if min sizes cannot both be honored.
        double clamped = 0.5;
        return clamped;
    }
    if (left < min_left) left = min_left;
    if (left > max_left) left = max_left;
    double r = left / base;
    if (r < 0.20) r = 0.20;
    if (r > 0.75) r = 0.75;
    return r;
}

double library_split_left_width(double content_width, double ratio) {
    double w = content_width > 1.0 ? content_width : 1.0;
    double base = w - 10.0;
    if (base <= 0.0) return std::max(1.0, w * 0.46);
    double r = clamp_library_split_ratio(ratio, content_width);
    double left = r * base;
    double max_left = base - 240.0;
    double min_left = 220.0;
    if (max_left >= min_left) {
        if (left < min_left) left = min_left;
        if (left > max_left) left = max_left;
    } else {
        left = base * 0.5;
    }
    return left;
}

void LibrarySelectionState::prune(const std::vector<std::wstring>& visible_keys) {
    std::set<std::wstring> visible;
    for (const auto& k : visible_keys) visible.insert(library_key_norm(k));
    std::set<std::wstring> kept;
    for (const auto& k : selected_keys)
        if (visible.count(k)) kept.insert(k);
    selected_keys.swap(kept);
    if (!selected_key.empty() && !visible.count(library_key_norm(selected_key))) selected_key.clear();
}

int LibrarySelectionState::primary_index(const std::vector<std::wstring>& visible_keys) const {
    if (selected_key.empty()) return -1;
    std::wstring want = library_key_norm(selected_key);
    for (size_t i = 0; i < visible_keys.size(); ++i)
        if (library_key_norm(visible_keys[i]) == want) return (int)i;
    return -1;
}

int library_view_reconcile_selection(const std::vector<std::wstring>& visible_keys, const std::wstring& preferred_key,
                                     int previous_index) {
    if (visible_keys.empty()) return -1;
    if (!preferred_key.empty()) {
        std::wstring want = library_key_norm(preferred_key);
        for (size_t i = 0; i < visible_keys.size(); ++i)
            if (library_key_norm(visible_keys[i]) == want) return (int)i;
    }
    if (previous_index < 0) return 0;
    if ((size_t)previous_index >= visible_keys.size()) return (int)visible_keys.size() - 1;
    return previous_index;
}

}  // namespace ct
