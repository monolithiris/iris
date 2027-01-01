// bulk_ops.cpp
#include "bulk_ops.h"

#include <algorithm>
#include <cstdlib>
#include <set>

#include "util.h"

namespace ct {

namespace {

std::string trim_ascii(const std::string& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == ' ' || s[a] == '\t' || s[a] == '\r' || s[a] == '\n')) ++a;
    while (b > a && (s[b - 1] == ' ' || s[b - 1] == '\t' || s[b - 1] == '\r' || s[b - 1] == '\n')) --b;
    return s.substr(a, b - a);
}

std::wstring trim_wcopy(const std::wstring& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == L' ' || s[a] == L'\t' || s[a] == L'\r' || s[a] == L'\n')) ++a;
    while (b > a && (s[b - 1] == L' ' || s[b - 1] == L'\t' || s[b - 1] == L'\r' || s[b - 1] == L'\n')) --b;
    return s.substr(a, b - a);
}

std::wstring replace_all_w(std::wstring s, const std::wstring& find, const std::wstring& repl, bool case_sensitive) {
    if (find.empty()) return s;
    std::wstring hay = case_sensitive ? s : lower_w(s);
    std::wstring needle = case_sensitive ? find : lower_w(find);
    std::wstring out;
    size_t pos = 0;
    for (;;) {
        size_t hit = hay.find(needle, pos);
        if (hit == std::wstring::npos) {
            out += s.substr(pos);
            break;
        }
        out += s.substr(pos, hit - pos);
        out += repl;
        pos = hit + needle.size();
    }
    return out;
}

}  // namespace

std::vector<std::string> split_tags_csv(const std::wstring& csv) {
    std::vector<std::string> tags;
    std::wstring cur;
    auto flush = [&]() {
        std::string s = trim_ascii(wide_to_utf8(cur));
        if (!s.empty()) tags.push_back(s);
        cur.clear();
    };
    for (wchar_t c : csv) {
        if (c == L',' || c == L';' || c == L'\n') {
            flush();
        } else {
            cur.push_back(c);
        }
    }
    flush();
    normalize_user_tags(tags);
    return tags;
}

std::wstring join_tags_csv(const std::vector<std::string>& tags) {
    std::wstring out;
    for (size_t i = 0; i < tags.size(); ++i) {
        if (i) out += L", ";
        out += utf8_to_wide(tags[i]);
    }
    return out;
}

void normalize_user_tags(std::vector<std::string>& tags) {
    std::vector<std::string> out;
    std::set<std::string> seen;
    for (auto& t : tags) {
        std::string s = trim_ascii(t);
        if (s.empty()) continue;
        std::string key = lower_s(s);
        if (seen.count(key)) continue;
        seen.insert(key);
        out.push_back(std::move(s));
        if (out.size() >= 64) break;
    }
    tags.swap(out);
}

void apply_meta_patch(ReplayMeta& meta, const MetaPatch& patch) {
    if (patch.tags_set) {
        meta.user_tags = patch.tags;
        normalize_user_tags(meta.user_tags);
    }
    if (patch.notes_set) meta.notes = patch.notes;
    if (patch.rating_set) {
        int r = patch.rating;
        if (r < 0) r = 0;
        if (r > 5) r = 5;
        meta.rating = r;
    }
    if (patch.collection_set) meta.collection = trim_ascii(patch.collection);
}

std::wstring apply_bulk_rename_name(const std::wstring& old_name, const BulkRenameSpec& spec) {
    std::wstring name = old_name;
    if (spec.use_find_replace && !spec.find_text.empty())
        name = replace_all_w(name, spec.find_text, spec.replace_text, spec.case_sensitive);
    name = spec.prefix + name + spec.suffix;
    return trim_wcopy(name);
}

std::vector<BulkRenamePreviewRow> preview_bulk_rename(const std::vector<ReplayEntry>& entries,
                                                      const std::vector<std::wstring>& selected_keys,
                                                      const BulkRenameSpec& spec) {
    std::vector<BulkRenamePreviewRow> rows;
    std::set<std::wstring> sel;
    for (const auto& k : selected_keys) sel.insert(lower_w(k));
    std::vector<std::pair<std::wstring, std::wstring>> others;  // (lower name, display name)
    for (const auto& e : entries) {
        std::wstring k = lower_w(e.file.name);
        std::wstring nm = lower_w(trim_wcopy(e.meta.display_name));
        if (!sel.count(k)) others.emplace_back(nm, e.meta.display_name);
    }
    std::vector<std::pair<std::wstring, std::wstring>> selected_new;  // lower new, key
    // First pass: compute names for selected entries in entries order.
    for (const auto& e : entries) {
        if (!sel.count(lower_w(e.file.name))) continue;
        BulkRenamePreviewRow r;
        r.key = e.file.name;
        r.match_id = e.meta.match_id;
        r.old_name = e.meta.display_name;
        r.new_name = apply_bulk_rename_name(e.meta.display_name, spec);
        if (r.new_name.empty()) {
            r.ok = false;
            r.message = L"Name would be empty";
        } else if (r.new_name.size() > 120) {
            r.ok = false;
            r.message = L"Name is longer than 120 characters";
        }
        selected_new.emplace_back(lower_w(r.new_name), r.key);
        rows.push_back(std::move(r));
    }
    // Collision warnings: same resulting name as another selected row or an unselected library entry.
    for (auto& r : rows) {
        if (!r.ok) continue;
        std::wstring nl = lower_w(r.new_name);
        for (const auto& o : others) {
            if (o.first == nl) {
                r.warning = true;
                r.collision_with = o.second;
                break;
            }
        }
        if (!r.warning) {
            int count = 0;
            for (const auto& sn : selected_new)
                if (sn.first == nl) ++count;
            if (count > 1) r.warning = true;
        }
        if (r.warning && r.collision_with.empty()) r.message = L"Duplicate display name (allowed; export will keep both)";
        else if (r.warning) r.message = L"Same name as \"" + r.collision_with + L"\" (export will keep both)";
    }
    return rows;
}

bool bulk_date_apply(const std::wstring& old_iso, const BulkDateSpec& spec, std::wstring& new_iso, std::string& err) {
    new_iso.clear();
    err.clear();
    if (spec.mode == BulkDateSpec::SetLocal) {
        std::wstring iso;
        std::string derr;
        if (!normalize_local_datetime_input(spec.set_local, iso, derr)) {
            err = "invalid date/time: " + derr + " (use YYYY-MM-DD or \"YYYY-MM-DD HH:MM\")";
            return false;
        }
        new_iso = iso;
        return true;
    }
    int64_t ep = 0;
    std::string perr;
    if (!parse_datetime_to_epoch(old_iso, true, ep, perr)) {
        err = perr.empty() ? "cannot parse original happened_at" : perr;
        return false;
    }
    int64_t shifted = ep + spec.shift_seconds;
    if (shifted < 0) shifted = 0;
    new_iso = iso_utc_from_epoch(shifted);
    return true;
}

bool parse_bulk_shift_spec(const std::wstring& text, int64_t& shift_seconds, std::wstring& err) {
    shift_seconds = 0;
    err.clear();
    std::wstring s = trim_wcopy(text);
    if (s.empty()) {
        err = L"Shift is empty (use e.g. +30m, -2h, +1d)";
        return false;
    }
    int sign = 1;
    size_t pos = 0;
    if (s[pos] == L'+' || s[pos] == L'-') {
        if (s[pos] == L'-') sign = -1;
        ++pos;
    }
    double total = 0.0;
    bool any = false;
    while (pos < s.size()) {
        while (pos < s.size() && (s[pos] == L' ' || s[pos] == L'\t')) ++pos;
        if (pos >= s.size()) break;
        size_t num_start = pos;
        bool dot = false;
        while (pos < s.size() && ((s[pos] >= L'0' && s[pos] <= L'9') || (s[pos] == L'.' && !dot))) {
            if (s[pos] == L'.') dot = true;
            ++pos;
        }
        if (pos == num_start) {
            err = L"Invalid shift: expected a number (use e.g. +30m, -2h, +1d)";
            return false;
        }
        double val = _wtof(s.substr(num_start, pos - num_start).c_str());
        while (pos < s.size() && (s[pos] == L' ' || s[pos] == L'\t')) ++pos;
        if (pos >= s.size()) {
            err = L"Invalid shift: missing unit s/m/h/d (use e.g. +30m, -2h, +1d)";
            return false;
        }
        wchar_t unit = s[pos++];
        if (unit == L's' || unit == L'S') total += val;
        else if (unit == L'm' || unit == L'M') total += val * 60.0;
        else if (unit == L'h' || unit == L'H') total += val * 3600.0;
        else if (unit == L'd' || unit == L'D') total += val * 86400.0;
        else {
            err = L"Invalid shift unit (use s, m, h or d)";
            return false;
        }
        any = true;
        while (pos < s.size() && (s[pos] == L' ' || s[pos] == L'\t')) ++pos;
        if (pos < s.size() && (s[pos] == L'+' || s[pos] == L'-')) {
            // reject embedded sign after first for clarity
            err = L"Use a single leading sign (e.g. +1d, -2h)";
            return false;
        }
    }
    if (!any) {
        err = L"Invalid shift (use e.g. +30m, -2h, +1d)";
        return false;
    }
    shift_seconds = (int64_t)(total * (double)sign);
    return true;
}

std::vector<BulkDatePreviewRow> preview_bulk_date(const std::vector<ReplayEntry>& entries,
                                                  const std::vector<std::wstring>& selected_keys,
                                                  const BulkDateSpec& spec) {
    std::vector<BulkDatePreviewRow> rows;
    std::set<std::wstring> sel;
    for (const auto& k : selected_keys) sel.insert(lower_w(k));
    for (const auto& e : entries) {
        if (!sel.count(lower_w(e.file.name))) continue;
        BulkDatePreviewRow r;
        r.key = e.file.name;
        r.match_id = e.meta.match_id;
        r.display_name = e.meta.display_name;
        r.old_iso = e.meta.happened_at;
        r.old_local = local_display_from_iso(e.meta.happened_at);
        std::string derr;
        if (bulk_date_apply(e.meta.happened_at, spec, r.new_iso, derr)) {
            r.new_local = local_display_from_iso(r.new_iso);
        } else {
            r.ok = false;
            r.message = utf8_to_wide(derr);
        }
        rows.push_back(std::move(r));
    }
    return rows;
}

}  // namespace ct
