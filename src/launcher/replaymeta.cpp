// replaymeta.cpp -- iris v1.2.1 replay library layout, metadata, migration and tags.
#include "replaymeta.h"

#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <ctime>
#include <map>
#include <set>

#include "json.h"
#include "live.h"
#include "prp.h"
#include "util.h"

namespace ct {

namespace {

std::wstring trim_ws_w(const std::wstring& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == L' ' || s[a] == L'\t' || s[a] == L'\r' || s[a] == L'\n')) ++a;
    while (b > a && (s[b - 1] == L' ' || s[b - 1] == L'\t' || s[b - 1] == L'\r' || s[b - 1] == L'\n')) --b;
    return s.substr(a, b - a);
}

bool is_digit_w(wchar_t c) { return c >= L'0' && c <= L'9'; }

bool read_uint_w(const std::wstring& s, size_t& pos, int digits, int& out) {
    if (pos + (size_t)digits > s.size()) return false;
    int v = 0;
    for (int i = 0; i < digits; ++i) {
        wchar_t c = s[pos + i];
        if (!is_digit_w(c)) return false;
        v = v * 10 + (int)(c - L'0');
    }
    pos += digits;
    out = v;
    return true;
}

bool is_leap(int y) { return (y % 4 == 0 && y % 100 != 0) || (y % 400 == 0); }

int days_in_month(int y, int m) {
    static const int d[] = {31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31};
    if (m < 1 || m > 12) return 0;
    if (m == 2 && is_leap(y)) return 29;
    return d[m - 1];
}

bool ends_with_w(const std::wstring& s, const std::wstring& suffix) {
    return s.size() >= suffix.size() && s.compare(s.size() - suffix.size(), suffix.size(), suffix) == 0;
}

bool has_slash(const std::wstring& s) { return s.find(L'\\') != std::wstring::npos || s.find(L'/') != std::wstring::npos; }

std::vector<std::wstring> dir_entry_names(const std::wstring& dir, bool want_dirs, bool want_files) {
    std::vector<std::wstring> out;
    WIN32_FIND_DATAW fd{};
    HANDLE h = FindFirstFileW(join_path(dir, L"*").c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) return out;
    do {
        std::wstring n = fd.cFileName;
        if (n == L"." || n == L"..") continue;
        bool isdir = (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0;
        if ((isdir && want_dirs) || (!isdir && want_files)) out.push_back(n);
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    std::sort(out.begin(), out.end());
    return out;
}

bool files_identical(const std::wstring& a, const std::wstring& b) {
    WIN32_FILE_ATTRIBUTE_DATA da{}, db{};
    if (!GetFileAttributesExW(a.c_str(), GetFileExInfoStandard, &da) ||
        !GetFileAttributesExW(b.c_str(), GetFileExInfoStandard, &db))
        return false;
    ULARGE_INTEGER sa{}, sb{};
    sa.LowPart = da.nFileSizeLow;
    sa.HighPart = da.nFileSizeHigh;
    sb.LowPart = db.nFileSizeLow;
    sb.HighPart = db.nFileSizeHigh;
    if (sa.QuadPart != sb.QuadPart) return false;
    std::string ca, cb;
    if (!read_file(a, ca) || !read_file(b, cb)) return false;
    return ca == cb;
}

void append_log_file(const std::wstring& path, const std::vector<std::string>& lines) {
    if (lines.empty()) return;
    HANDLE h = CreateFileW(path.c_str(), FILE_APPEND_DATA, FILE_SHARE_READ | FILE_SHARE_WRITE, nullptr, OPEN_ALWAYS,
                           FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return;
    std::string out;
    std::string ts = now_iso_utc();
    for (const auto& l : lines) out += "[" + ts + "] " + l + "\n";
    DWORD wrote = 0;
    WriteFile(h, out.data(), (DWORD)out.size(), &wrote, nullptr);
    CloseHandle(h);
}

bool is_canonical_demo_file(const std::wstring& name) {
    std::wstring l = lower_w(name);
    return l == L"replay.prp" || l == L"replay.partial.prp" || l == L"meta.json" || l == L"meta.partial.json" ||
           l == L"manifest.partial.json";
}

}  // namespace

// ===========================================================================
// Availability tags
// ===========================================================================
bool is_local_offline_root(const std::string& root) {
    std::string s = lower_s(root);
    size_t p = 0;
    if (s.compare(0, 7, "http://") == 0) p = 7;
    else if (s.compare(0, 8, "https://") == 0) p = 8;
    size_t slash = s.find('/', p);
    std::string authority = s.substr(p, slash == std::string::npos ? std::string::npos : slash - p);
    if (authority.empty()) return false;
    std::string host;
    std::string port;
    if (authority[0] == '[') {
        size_t close = authority.find(']');
        if (close == std::string::npos) return false;
        host = authority.substr(1, close - 1);
        if (close + 1 >= authority.size() || authority[close + 1] != ':') return false;
        port = authority.substr(close + 2);
    } else {
        size_t colon = authority.rfind(':');
        if (colon == std::string::npos) return false;
        host = authority.substr(0, colon);
        port = authority.substr(colon + 1);
    }
    if (host != "127.0.0.1" && host != "localhost" && host != "::1") return false;
    return port == "23728" || port == "13728";
}

bool is_live_origin_local(const LiveOrigin& lo) {
    return lo.present && is_local_offline_root(lo.root);
}

bool is_live_origin_live(const LiveOrigin& lo) {
    if (!lo.present) return false;
    if (is_local_offline_root(lo.root)) return false;
    std::string s = lower_s(lo.status);
    return s == "live" || s == "reachable" || s == "verified" || s == "ok";
}

bool is_live_origin_expired(const LiveOrigin& lo) {
    if (!lo.present) return false;
    if (is_local_offline_root(lo.root)) return false;
    std::string s = lower_s(lo.status);
    return s == "expired" || s == "404" || s == "not_found" || s == "gone";
}

std::string AvailabilityTags::joined(const char* sep) const {
    std::string s;
    for (size_t i = 0; i < tags.size(); ++i) {
        if (i) s += sep;
        s += tags[i];
    }
    return s;
}

AvailabilityTags compute_availability(bool offline, bool partial, const LiveOrigin& live_origin, bool offline_ready,
                                      bool recorded) {
    AvailabilityTags t;
    t.offline = offline;
    t.partial = partial;
    t.live = is_live_origin_live(live_origin);
    t.expired = is_live_origin_expired(live_origin);
    t.offline_ready = offline_ready;
    t.recorded = recorded;
    if (t.recorded) t.primary = "RECORDED";
    else if (t.live && t.offline) t.primary = "LIVE + IMPORTED";
    else if (t.live) t.primary = "LIVE";
    else if (t.offline) t.primary = "IMPORTED";
    if (!t.primary.empty()) t.tags.push_back(t.primary);
    if (t.partial) t.tags.push_back("PARTIAL");
    if (t.expired) t.tags.push_back("EXPIRED");
    return t;
}

bool availability_matches_filter(const AvailabilityTags& t, int filter) {
    switch (filter) {
        case 1: return t.live;
        case 2: return t.offline;
        case 3: return t.live && t.offline;
        case 4:
        case 6: return t.recorded;
        default: return true;
    }
}

// ===========================================================================
// File-name / layout helpers
// ===========================================================================
std::string replay_match_id_from_name(const std::wstring& file_name) {
    std::wstring n = lower_w(file_name);
    if (n.size() >= 4 && n.compare(n.size() - 4, 4, L".prp") == 0) n.resize(n.size() - 4);
    if (n.size() >= 8 && n.compare(n.size() - 8, 8, L".partial") == 0) n.resize(n.size() - 8);
    std::string s = wide_to_utf8(n);
    if (is_match_id(s)) return s;
    return sanitize_match_name(s);
}

std::wstring replay_meta_path_for(const std::wstring& dir, const std::wstring& file_name) {
    std::wstring n = file_name;
    if (n.size() >= 4 && lower_w(n).compare(n.size() - 4, 4, L".prp") == 0) n.resize(n.size() - 4);
    return join_path(dir, n + L".meta.json");
}

std::wstring replay_manifest_path_for(const std::wstring& dir, const std::wstring& file_name) {
    return join_path(dir, utf8_to_wide(replay_match_id_from_name(file_name)) + L".manifest.json");
}

std::string default_replay_name(const std::string& match_id) {
    if (match_id.size() >= 8 && is_match_id(match_id)) return "Replay " + match_id.substr(0, 8);
    if (!match_id.empty()) return "Replay " + match_id.substr(0, 8);
    return "Replay";
}


namespace {
const MapModeCatalog& default_name_map_catalog();
}

std::wstring map_mode_default_display_name(uint32_t map_id, uint32_t mode_id) {
    if (map_id == 0 || mode_id == 0) return std::wstring();
    const MapModeCatalog& cat = default_name_map_catalog();
    if (!cat.loaded) return std::wstring();
    return cat.map_label(map_id) + L" - " + cat.mode_label(mode_id);
}

std::wstring replay_demo_folder(const std::wstring& dir, const std::string& match_id) {
    return join_path(dir, utf8_to_wide(match_id));
}

std::wstring replay_prp_path(const std::wstring& dir, const std::string& match_id, bool partial) {
    return join_path(replay_demo_folder(dir, match_id), partial ? L"replay.partial.prp" : L"replay.prp");
}

std::wstring replay_meta_path(const std::wstring& dir, const std::string& match_id, bool partial) {
    return join_path(replay_demo_folder(dir, match_id), partial ? L"meta.partial.json" : L"meta.json");
}

std::wstring replay_manifest_path(const std::wstring& dir, const std::string& match_id, bool partial) {
    return join_path(replay_demo_folder(dir, match_id), partial ? L"manifest.partial.json" : L"manifest.json");
}

std::wstring replay_meta_path_for_entry(const std::wstring& dir, const ExportFile& e) {
    if (!e.folder.empty()) return join_path(e.folder, e.partial ? L"meta.partial.json" : L"meta.json");
    return replay_meta_path_for(dir, e.name);
}

std::wstring replay_manifest_path_for_entry(const std::wstring& dir, const ExportFile& e) {
    if (!e.folder.empty()) return join_path(e.folder, e.partial ? L"manifest.partial.json" : L"manifest.json");
    return replay_manifest_path_for(dir, e.name);
}

bool export_from_rel_path(const std::wstring& dir, const std::wstring& rel, ExportFile& out, std::string* err) {
    std::wstring norm = rel;
    for (auto& c : norm)
        if (c == L'/') c = L'\\';
    while (!norm.empty() && (norm.front() == L'\\' || norm.front() == L'/')) norm.erase(norm.begin());
    std::wstring full = join_path(dir, norm);
    if (!file_exists(full)) {
        if (err) *err = "replay file not found: " + wide_to_utf8(full);
        return false;
    }
    WIN32_FILE_ATTRIBUTE_DATA fad{};
    if (!GetFileAttributesExW(full.c_str(), GetFileExInfoStandard, &fad)) {
        if (err) *err = "cannot stat replay file: " + wide_to_utf8(full);
        return false;
    }
    out = ExportFile{};
    out.name = norm;
    out.full_path = full;
    ULARGE_INTEGER sz{};
    sz.LowPart = fad.nFileSizeLow;
    sz.HighPart = fad.nFileSizeHigh;
    out.size = sz.QuadPart;
    out.mtime = file_mtime_unix(full);
    size_t slash = norm.find_last_of(L'\\');
    if (slash != std::wstring::npos) {
        std::wstring folder_name = norm.substr(0, slash);
        std::wstring file_part = lower_w(norm.substr(slash + 1));
        if (folder_name.find(L'\\') == std::wstring::npos &&
            (file_part == L"replay.prp" || file_part == L"replay.partial.prp")) {
            out.folder = join_path(dir, folder_name);
            out.match_id = lower_s(wide_to_utf8(folder_name));
            out.partial = file_part == L"replay.partial.prp";
            return true;
        }
        // Unexpected nesting: treat as a flat-style path relative to dir.
        out.folder.clear();
        out.match_id = replay_match_id_from_name(file_name(norm));
        out.partial = file_part == L"replay.partial.prp";
        return true;
    }
    out.folder.clear();
    out.match_id = replay_match_id_from_name(norm);
    out.partial = ends_with_w(lower_w(norm), L".partial.prp");
    return true;
}

// ===========================================================================
// Date/time
// ===========================================================================
std::wstring iso_utc_from_epoch(int64_t epoch) {
    time_t t = (time_t)epoch;
    struct tm g{};
    gmtime_s(&g, &t);
    wchar_t b[64];
    _snwprintf_s(b, _countof(b), _TRUNCATE, L"%04d-%02d-%02dT%02d:%02d:%02dZ", g.tm_year + 1900, g.tm_mon + 1, g.tm_mday,
                 g.tm_hour, g.tm_min, g.tm_sec);
    return std::wstring(b);
}

std::string now_iso_utc() {
    return wide_to_utf8(iso_utc_from_epoch((int64_t)now_unix()));
}

bool parse_datetime_to_epoch(const std::wstring& raw, bool local_if_no_tz, int64_t& epoch_out, std::string& err) {
    epoch_out = 0;
    err.clear();
    std::wstring s = trim_ws_w(raw);
    if (s.empty()) {
        err = "empty date/time";
        return false;
    }
    size_t pos = 0;
    int Y = 0, Mo = 0, D = 0, H = 0, Mi = 0, S = 0;
    if (!read_uint_w(s, pos, 4, Y) || pos >= s.size() || s[pos] != L'-') {
        err = "expected YYYY-MM-DD";
        return false;
    }
    ++pos;
    if (!read_uint_w(s, pos, 2, Mo) || pos >= s.size() || s[pos] != L'-') {
        err = "expected YYYY-MM-DD";
        return false;
    }
    ++pos;
    if (!read_uint_w(s, pos, 2, D)) {
        err = "expected YYYY-MM-DD";
        return false;
    }
    bool has_time = false, has_tz = false;
    int tz_min = 0;  // signed offset minutes east of UTC
    if (pos < s.size() && (s[pos] == L'T' || s[pos] == L't' || s[pos] == L' ')) {
        ++pos;
        if (!read_uint_w(s, pos, 2, H) || pos >= s.size() || s[pos] != L':') {
            err = "expected HH:MM after date";
            return false;
        }
        ++pos;
        if (!read_uint_w(s, pos, 2, Mi)) {
            err = "expected HH:MM after date";
            return false;
        }
        has_time = true;
        if (pos < s.size() && s[pos] == L':') {
            ++pos;
            if (!read_uint_w(s, pos, 2, S)) {
                err = "invalid seconds";
                return false;
            }
        }
        if (pos < s.size() && (s[pos] == L'.' || s[pos] == L',')) {
            ++pos;
            size_t frac_start = pos;
            while (pos < s.size() && is_digit_w(s[pos])) ++pos;
            if (pos == frac_start) {
                err = "invalid fractional seconds";
                return false;
            }
        }
    }
    while (pos < s.size() && (s[pos] == L' ' || s[pos] == L'\t')) ++pos;
    if (pos < s.size()) {
        wchar_t c = s[pos];
        if (c == L'Z' || c == L'z') {
            has_tz = true;
            ++pos;
        } else if (c == L'+' || c == L'-') {
            int sign = c == L'+' ? 1 : -1;
            ++pos;
            int th = 0, tm = 0;
            if (!read_uint_w(s, pos, 2, th)) {
                err = "invalid timezone offset";
                return false;
            }
            if (pos < s.size() && s[pos] == L':') ++pos;
            if (!read_uint_w(s, pos, 2, tm)) {
                err = "invalid timezone offset";
                return false;
            }
            if (th > 14 || tm > 59) {
                err = "timezone offset out of range";
                return false;
            }
            has_tz = true;
            tz_min = sign * (th * 60 + tm);
        }
        while (pos < s.size() && (s[pos] == L' ' || s[pos] == L'\t')) ++pos;
        if (pos < s.size()) {
            err = "unexpected trailing characters";
            return false;
        }
    }
    if (Y < 1970 || Y > 2100 || Mo < 1 || Mo > 12 || D < 1 || D > days_in_month(Y, Mo) || H > 23 || Mi > 59 ||
        S > 59) {
        err = "date/time out of range";
        return false;
    }
    struct tm t{};
    t.tm_year = Y - 1900;
    t.tm_mon = Mo - 1;
    t.tm_mday = D;
    t.tm_hour = H;
    t.tm_min = Mi;
    t.tm_sec = S;
    int64_t e = 0;
    if (has_tz) {
        t.tm_isdst = 0;
        e = (int64_t)_mkgmtime64(&t) - (int64_t)tz_min * 60;
    } else if (local_if_no_tz || !has_time) {
        t.tm_isdst = -1;
        e = (int64_t)_mktime64(&t);
    } else {
        t.tm_isdst = 0;
        e = (int64_t)_mkgmtime64(&t);
    }
    if (e == -1 && !has_tz) {
        err = "cannot convert local time";
        return false;
    }
    epoch_out = e;
    return true;
}

std::wstring local_display_from_iso(const std::wstring& iso) {
    int64_t epoch = 0;
    std::string err;
    if (!parse_datetime_to_epoch(iso, true, epoch, err)) return iso;
    time_t t = (time_t)epoch;
    struct tm l{};
    localtime_s(&l, &t);
    wchar_t b[64];
    _snwprintf_s(b, _countof(b), _TRUNCATE, L"%04d-%02d-%02d %02d:%02d", l.tm_year + 1900, l.tm_mon + 1, l.tm_mday,
                 l.tm_hour, l.tm_min);
    return std::wstring(b);
}

bool normalize_local_datetime_input(const std::wstring& input, std::wstring& iso_utc_out, std::string& err) {
    std::wstring s = trim_ws_w(input);
    if (s.empty()) {
        err = "date/time is empty";
        return false;
    }
    int64_t epoch = 0;
    if (!parse_datetime_to_epoch(s, true, epoch, err)) return false;
    iso_utc_out = iso_utc_from_epoch(epoch);
    return true;
}

// ===========================================================================
// Map/mode tagged-qword meta migration (reversible, idempotent)
// ===========================================================================
namespace {

bool meta_read_object(const std::wstring& path, JValue& out) {
    std::string raw;
    if (!file_exists(path) || !read_file(path, raw)) return false;
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB &&
        (unsigned char)raw[2] == 0xBF)
        raw.erase(0, 3);
    std::string perr;
    return json_parse(raw, out, perr) && out.type == JValue::Object;
}

void meta_erase(JValue& j, const char* key) {
    if (j.type != JValue::Object) return;
    for (size_t i = 0; i < j.obj.size(); ++i) {
        if (j.obj[i].first == key) {
            j.obj.erase(j.obj.begin() + (ptrdiff_t)i);
            return;
        }
    }
}

bool meta_u64_field(const JValue& j, const char* key, uint64_t& out) {
    const JValue* v = j.get(key);
    if (!v) return false;
    if (v->type == JValue::Int) {
        if (v->i < 0) return false;
        out = (uint64_t)v->i;
        return true;
    }
    if (v->type == JValue::UInt) {
        out = (uint64_t)v->u;
        return true;
    }
    return false;
}

void meta_migrate_one(const std::wstring& path, bool revert, MetaMigrationReport& rep) {
    JValue j;
    if (!meta_read_object(path, j)) {
        ++rep.errors;
        rep.error_messages.push_back("invalid meta JSON: " + wide_to_utf8(path));
        return;
    }
    bool changed = false;
    if (!revert) {
        bool map_fixed = false, mode_fixed = false;
        uint64_t map_raw = 0, mode_raw = 0;
        if (meta_u64_field(j, "map", map_raw) && is_tagged_map_mode_id(map_raw, true)) map_fixed = true;
        if (meta_u64_field(j, "mode", mode_raw) && is_tagged_map_mode_id(mode_raw, false)) mode_fixed = true;
        if (!map_fixed && !mode_fixed) return;
        if (map_fixed) {
            if (!j.get("legacy_map")) j.set("legacy_map", JValue::uinteger(map_raw));
            j.set("map", JValue::integer((long long)decode_map_mode_id(map_raw)));
            changed = true;
        }
        if (mode_fixed) {
            if (!j.get("legacy_mode")) j.set("legacy_mode", JValue::uinteger(mode_raw));
            j.set("mode", JValue::integer((long long)decode_map_mode_id(mode_raw)));
            changed = true;
        }
        if (changed) j.set("map_mode_migrated_utc", JValue::string(now_iso_utc()));
        if (changed) ++rep.corrected;
    } else {
        bool map_legacy = false, mode_legacy = false;
        uint64_t legacy_map = 0, legacy_mode = 0;
        map_legacy = meta_u64_field(j, "legacy_map", legacy_map);
        mode_legacy = meta_u64_field(j, "legacy_mode", legacy_mode);
        if (!map_legacy && !mode_legacy) return;
        // Only revert when the corrected value still matches the legacy low 32 bits;
        // never clobber a later user-edited map/mode.
        if (map_legacy) {
            uint64_t cur = 0;
            if (meta_u64_field(j, "map", cur) && cur != (uint64_t)decode_map_mode_id(legacy_map)) {
                ++rep.errors;
                rep.error_messages.push_back("map changed since migration; not reverted: " + wide_to_utf8(path));
                return;
            }
        }
        if (mode_legacy) {
            uint64_t cur = 0;
            if (meta_u64_field(j, "mode", cur) && cur != (uint64_t)decode_map_mode_id(legacy_mode)) {
                ++rep.errors;
                rep.error_messages.push_back("mode changed since migration; not reverted: " + wide_to_utf8(path));
                return;
            }
        }
        if (map_legacy) {
            j.set("map", JValue::uinteger(legacy_map));
            meta_erase(j, "legacy_map");
            changed = true;
        }
        if (mode_legacy) {
            j.set("mode", JValue::uinteger(legacy_mode));
            meta_erase(j, "legacy_mode");
            changed = true;
        }
        if (changed) {
            meta_erase(j, "map_mode_migrated_utc");
            ++rep.reverted;
        }
    }
    if (!changed) return;
    std::string out = json_dump(j, 1) + "\n";
    std::string werr;
    if (!write_file_atomic(path, out.data(), out.size(), &werr)) {
        ++rep.errors;
        rep.error_messages.push_back("cannot write " + wide_to_utf8(path) + ": " + werr);
        return;
    }
    rep.changed_files.push_back(wide_to_utf8(path));
}

MetaMigrationReport meta_migrate_library_impl(const std::wstring& dir, bool revert) {
    MetaMigrationReport rep;
    if (!dir_exists(dir)) return rep;
    std::vector<std::wstring> metas;
    // Canonical demo folders: <dir>\<match>\meta.json + meta.partial.json
    for (const auto& dn : dir_entry_names(dir, true, false)) {
        if (dn.empty() || dn[0] == L'.') continue;
        std::wstring folder = join_path(dir, dn);
        std::wstring m1 = join_path(folder, L"meta.json");
        std::wstring m2 = join_path(folder, L"meta.partial.json");
        if (file_exists(m1)) metas.push_back(m1);
        if (file_exists(m2)) metas.push_back(m2);
    }
    // Any unmigrated flat metas at the library root.
    for (const auto& fn : dir_entry_names(dir, false, true)) {
        std::wstring l = lower_w(fn);
        if (ends_with_w(l, L".meta.json")) metas.push_back(join_path(dir, fn));
    }
    for (const auto& path : metas) {
        ++rep.scanned;
        meta_migrate_one(path, revert, rep);
    }
    return rep;
}

}  // namespace

MetaMigrationReport migrate_replay_meta_map_mode(const std::wstring& dir) {
    return meta_migrate_library_impl(dir, false);
}

MetaMigrationReport revert_replay_meta_map_mode(const std::wstring& dir) {
    return meta_migrate_library_impl(dir, true);
}

// ===========================================================================
// Migration
// ===========================================================================
int migrate_replay_library(const std::wstring& dir, std::vector<std::string>* log_out, std::string* err) {
    std::vector<std::string> logs;
    int moved = 0;
    bool had_err = false;
    auto log = [&](const std::string& s) { logs.push_back(s); };
    auto fail = [&](const std::string& s) {
        had_err = true;
        log("ERROR: " + s);
    };
    if (!dir_exists(dir)) {
        if (log_out) *log_out = logs;
        return 0;
    }

    // Move one file/dir to dst without clobbering different existing content.
    // Returns 1 on move (or identical-dup removal), 0 if missing, -1 on conflict/error.
    auto move_entry = [&](const std::wstring& src, const std::wstring& dst) -> int {
        bool src_is_dir = dir_exists(src);
        bool dst_exists = src_is_dir ? dir_exists(dst) : file_exists(dst);
        if (!src_is_dir && !file_exists(src)) return 0;
        if (!src_is_dir && !dir_exists(parent_dir(dst))) ensure_dir(parent_dir(dst));
        if (dst_exists) {
            if (!src_is_dir && files_identical(src, dst)) {
                if (DeleteFileW(src.c_str())) {
                    log("removed legacy duplicate " + wide_to_utf8(src) + " (identical to " + wide_to_utf8(dst) + ")");
                    ++moved;
                    return 1;
                }
                fail("cannot remove duplicate " + wide_to_utf8(src));
                return -1;
            }
            log("conflict: kept legacy " + wide_to_utf8(src) + " (destination exists: " + wide_to_utf8(dst) + ")");
            had_err = true;
            return -1;
        }
        if (!MoveFileExW(src.c_str(), dst.c_str(), MOVEFILE_WRITE_THROUGH)) {
            DWORD e = GetLastError();
            fail("move failed (" + std::to_string(e) + "): " + wide_to_utf8(src) + " -> " + wide_to_utf8(dst));
            return -1;
        }
        log("moved " + wide_to_utf8(src) + " -> " + wide_to_utf8(dst));
        ++moved;
        return 1;
    };

    // ---- Step A: relocate legacy raw contents of every root folder into <match>\raw\.
    // This must run before moving flat <match>.manifest.json into <match>\manifest.json
    // because legacy raw folders contain their own raw manifest.json.
    {
        std::vector<std::wstring> root_dirs = dir_entry_names(dir, true, false);
        for (const auto& dn : root_dirs) {
            if (dn.empty() || dn[0] == L'.') continue;
            std::wstring folder = join_path(dir, dn);
            bool canonical_present = file_exists(join_path(folder, L"replay.prp")) ||
                                     file_exists(join_path(folder, L"replay.partial.prp")) ||
                                     file_exists(join_path(folder, L"meta.json")) ||
                                     file_exists(join_path(folder, L"meta.partial.json")) ||
                                     file_exists(join_path(folder, L"manifest.partial.json"));
            std::vector<std::wstring> entries = dir_entry_names(folder, true, true);
            std::vector<std::wstring> to_move;
            for (const auto& n : entries) {
                std::wstring l = lower_w(n);
                if (l == L"raw") continue;
                if (l == L"migration.log") continue;
                // Metadata repair/corrupt backups stay beside meta.json (never moved into raw\).
                if (l.rfind(L"meta.json.corrupt-", 0) == 0 || l.rfind(L"meta.partial.json.corrupt-", 0) == 0) continue;
                if (l == L"replay.prp" || l == L"replay.partial.prp" || l == L"meta.json" || l == L"meta.partial.json" ||
                    l == L"manifest.partial.json")
                    continue;
                if (l == L"manifest.json" && canonical_present) continue;  // canonical sidecar
                to_move.push_back(n);
            }
            if (to_move.empty()) continue;
            std::wstring raw_dir = join_path(folder, L"raw");
            if (!ensure_dir(raw_dir)) {
                fail("cannot create raw folder " + wide_to_utf8(raw_dir));
                continue;
            }
            for (const auto& n : to_move) {
                std::wstring src = join_path(folder, n);
                std::wstring dst = join_path(raw_dir, n);
                int r = move_entry(src, dst);
                if (r == -1) {
                    // keep raw data even on conflict: move to a unique name
                    for (int k = 1; k < 100; ++k) {
                        std::wstring alt = join_path(raw_dir, n + L".legacy" + std::to_wstring(k));
                        bool exists = dir_exists(src) ? dir_exists(alt) : file_exists(alt);
                        if (exists) continue;
                        if (MoveFileExW(src.c_str(), alt.c_str(), MOVEFILE_WRITE_THROUGH)) {
                            log("moved (conflict-renamed) " + wide_to_utf8(src) + " -> " + wide_to_utf8(alt));
                            ++moved;
                        }
                        break;
                    }
                }
            }
        }
    }

    // ---- Step B: migrate legacy flat files into canonical folders.
    struct LegacySet {
        std::wstring stem;
        std::wstring complete_prp, partial_prp, manifest, meta, partial_manifest, partial_meta;
        bool has_complete = false, has_partial = false;
    };
    std::map<std::wstring, LegacySet> sets;
    {
        std::vector<std::wstring> files = dir_entry_names(dir, false, true);
        for (const auto& n : files) {
            std::wstring l = lower_w(n);
            if (l == L"migration.log" || l == L"index.json") continue;
            auto set_for = [&](const std::wstring& stem) -> LegacySet& {
                auto& s = sets[stem];
                s.stem = stem;
                return s;
            };
            if (ends_with_w(l, L".partial.meta.json")) {
                std::wstring stem = n.substr(0, n.size() - 18);
                set_for(stem).partial_meta = n;
            } else if (ends_with_w(l, L".partial.manifest.json")) {
                std::wstring stem = n.substr(0, n.size() - 22);
                set_for(stem).partial_manifest = n;
            } else if (ends_with_w(l, L".partial.prp")) {
                std::wstring stem = n.substr(0, n.size() - 12);
                LegacySet& s = set_for(stem);
                s.partial_prp = n;
                s.has_partial = true;
            } else if (ends_with_w(l, L".meta.json")) {
                std::wstring stem = n.substr(0, n.size() - 10);
                set_for(stem).meta = n;
            } else if (ends_with_w(l, L".manifest.json")) {
                std::wstring stem = n.substr(0, n.size() - 14);
                set_for(stem).manifest = n;
            } else if (ends_with_w(l, L".prp")) {
                std::wstring stem = n.substr(0, n.size() - 4);
                LegacySet& s = set_for(stem);
                s.complete_prp = n;
                s.has_complete = true;
            }
        }
    }
    for (auto& kv : sets) {
        LegacySet& s = kv.second;
        if (s.has_complete && s.has_partial) {
            // Both complete and partial variants exist; complete wins the unsuffixed sidecars.
        }
        std::string stem8 = wide_to_utf8(lower_w(s.stem));
        std::string mid = is_match_id(stem8) ? stem8 : replay_match_id_from_name(s.stem + L".prp");
        std::wstring folder = join_path(dir, utf8_to_wide(mid));
        if (!dir_exists(folder)) {
            if (!ensure_dir(folder)) {
                fail("cannot create demo folder " + wide_to_utf8(folder));
                continue;
            }
        }
        bool folder_complete =
            s.has_complete || file_exists(join_path(folder, L"replay.prp")) || file_exists(join_path(folder, L"meta.json"));
        if (s.has_complete) move_entry(join_path(dir, s.complete_prp), join_path(folder, L"replay.prp"));
        if (!s.manifest.empty()) {
            if (folder_complete)
                move_entry(join_path(dir, s.manifest), join_path(folder, L"manifest.json"));
            else
                move_entry(join_path(dir, s.manifest), join_path(folder, L"manifest.partial.json"));
        }
        if (!s.meta.empty()) move_entry(join_path(dir, s.meta), join_path(folder, L"meta.json"));
        if (s.has_partial) move_entry(join_path(dir, s.partial_prp), join_path(folder, L"replay.partial.prp"));
        if (!s.partial_meta.empty()) move_entry(join_path(dir, s.partial_meta), join_path(folder, L"meta.partial.json"));
        if (!s.partial_manifest.empty())
            move_entry(join_path(dir, s.partial_manifest), join_path(folder, L"manifest.partial.json"));
    }

    // ---- Step C: reversible meta map/mode tagged-qword correction.
    MetaMigrationReport mrep = migrate_replay_meta_map_mode(dir);
    for (const auto& f : mrep.changed_files) log("meta map/mode untag corrected " + f);
    for (const auto& e : mrep.error_messages) log("meta migration: " + e);
    if (mrep.errors > 0) had_err = true;

    if (moved > 0 || !mrep.changed_files.empty()) {
        std::vector<std::string> prefixed;
        for (const auto& l : logs) prefixed.push_back(l);
        append_log_file(join_path(dir, L"migration.log"), prefixed);
    }
    if (log_out) *log_out = logs;
    if (err) {
        if (had_err) *err = "some legacy library files could not be migrated (left in place); see migration.log";
        else err->clear();
    }
    return moved;
}

// ===========================================================================
// Metadata
// ===========================================================================
namespace {

const MapModeCatalog& default_name_map_catalog() {
    static MapModeCatalog cat;
    static bool tried = false;
    static std::wstring tried_base;
    const std::wstring base = base_dir();
    if (!tried || base != tried_base) {
        tried = true;
        tried_base = base;
        cat = MapModeCatalog{};
        const std::wstring candidates[] = {
            join_path(join_path(join_path(base, L"openwatch"), L"data"), L"game_maplist_174.json"),
            join_path(join_path(join_path(base, L"vendor\\openwatch"), L"data"), L"game_maplist_174.json"),
        };
        for (const auto& path : candidates) {
            if (load_map_mode_catalog(path, cat)) break;
        }
    }
    return cat;
}

ReplayMeta derive_defaults(const std::wstring& dir, const ExportFile& e) {
    ReplayMeta m;
    m.match_id = e.match_id.empty() ? replay_match_id_from_name(e.name) : e.match_id;
    m.prp_path = e.full_path;
    m.manifest_path = replay_manifest_path_for_entry(dir, e);
    m.meta_path = replay_meta_path_for_entry(dir, e);
    m.size = e.size;
    m.mtime = e.mtime;
    m.partial = e.partial;
    m.display_name = utf8_to_wide(default_replay_name(m.match_id));
    int64_t mt = (int64_t)e.mtime;
    if (mt <= 0) mt = (int64_t)now_unix();
    m.happened_epoch = mt;
    m.happened_at = iso_utc_from_epoch(mt);
    m.source = "unknown";
    m.duration_s = 0.0;

    std::string raw;
    JValue j;
    std::string perr;
    if (file_exists(m.manifest_path) && read_file(m.manifest_path, raw)) {
        if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB &&
            (unsigned char)raw[2] == 0xBF)
            raw.erase(0, 3);
    }
    if (!raw.empty() && json_parse(raw, j, perr) && j.type == JValue::Object) {
        int64_t generated_epoch = 0;
        if (const JValue* g = j.get("generated"); g && g->type == JValue::String) {
            std::string gerr;
            parse_datetime_to_epoch(utf8_to_wide(g->s), true, generated_epoch, gerr);
        }
        // Wall-clock: prefer local-store start, fallback end, fallback sidecar generated time.
        bool have_wall = false;
        int64_t wall_epoch = 0;
        const char* keys[] = {"start", "end"};
        for (const char* k : keys) {
            const JValue* v = j.get(k);
            if (v && v->type == JValue::String) {
                int64_t ep = 0;
                std::string derr;
                if (parse_datetime_to_epoch(utf8_to_wide(v->s), true, ep, derr)) {
                    wall_epoch = ep;
                    have_wall = true;
                    break;
                }
            }
        }
        if (!have_wall && generated_epoch != 0) {
            wall_epoch = generated_epoch;
            have_wall = true;
        }
        if (have_wall) {
            m.happened_epoch = wall_epoch;
            m.happened_at = iso_utc_from_epoch(wall_epoch);
        }
        // Source
        if (const JValue* sv = j.get("source"); sv && sv->type == JValue::String && !sv->s.empty()) {
            m.source = sv->s;
        }
        const JValue* cap = j.get("capture");
        if (cap && cap->type == JValue::Object) {
            const JValue* strict = cap->get("strict");
            if (strict && strict->type == JValue::Bool && strict->b) {
                m.source = "http";
            } else if (cap->type == JValue::Object && m.source == "unknown") {
                const JValue* ms = cap->get("manifest_source");
                if (ms && ms->type == JValue::String && (ms->s == "http" || ms->s == "runtime")) m.source = "http";
                else m.source = "capture";
            }
        }
        // Duration
        double dur = 0.0;
        if (cap && cap->type == JValue::Object) {
            if (const JValue* d = cap->get("duration_total_s")) {
                double v = d->dbl_or(0.0);
                if (v > 0.0) dur = v;
            }
        }
        if (dur <= 0.0) {
            if (const JValue* d = j.get("seconds")) {
                double v = d->dbl_or(0.0);
                if (v > 0.0) dur = v;
            }
        }
        // Embedded manifest (strict harvest + capture sidecars)
        if (const JValue* man = j.get("manifest"); man && man->type == JValue::Object) {
            std::vector<ChunkMeta> chunks;
            std::string cerr;
            if (get_manifest_chunks(*man, chunks, cerr) && !chunks.empty() && dur <= 0.0) dur = chunks.back().end;
            if (const JValue* hh = man->get("header"); hh && hh->type == JValue::Object) {
                if (const JValue* v = hh->get("map")) {
                    unsigned long long x = 0;
                    if (v->as_u64(x)) {
                        uint32_t id = decode_map_mode_id((uint64_t)x);
                        if (id != 0) {
                            m.has_map = true;
                            m.map = (long long)id;
                        }
                    }
                }
                if (const JValue* v = hh->get("mode")) {
                    unsigned long long x = 0;
                    if (v->as_u64(x)) {
                        uint32_t id = decode_map_mode_id((uint64_t)x);
                        if (id != 0) {
                            m.has_mode = true;
                            m.mode = (long long)id;
                        }
                    }
                }
            }
        }
        m.duration_s = dur > 0.0 ? dur : 0.0;
        // Local-store harvest sidecars carry map/mode at top level or under prp.
        auto decode_field = [&](const JValue& obj, const char* key, bool& has, long long& dst) {
            if (has) return;
            const JValue* v = obj.get(key);
            if (!v) return;
            unsigned long long raw = 0;
            if (!v->as_u64(raw)) return;
            const uint32_t id = decode_map_mode_id((uint64_t)raw);
            if (id != 0) {
                has = true;
                dst = (long long)id;
            }
        };
        decode_field(j, "map", m.has_map, m.map);
        decode_field(j, "mode", m.has_mode, m.mode);
        if (const JValue* prp = j.get("prp"); prp && prp->type == JValue::Object) {
            decode_field(*prp, "map", m.has_map, m.map);
            decode_field(*prp, "mode", m.has_mode, m.mode);
        }
    }
    if (m.has_map && m.has_mode) {
        const std::wstring mm = map_mode_default_display_name((uint32_t)m.map, (uint32_t)m.mode);
        if (!mm.empty()) m.display_name = mm;
    }
    return m;
}

void erase_key(JValue& j, const char* key) {
    if (j.type != JValue::Object) return;
    for (size_t i = 0; i < j.obj.size(); ++i) {
        if (j.obj[i].first == key) {
            j.obj.erase(j.obj.begin() + (ptrdiff_t)i);
            return;
        }
    }
}

}  // namespace

bool save_replay_meta(const ReplayMeta& m, std::string* err) {
    if (m.meta_path.empty()) {
        if (err) *err = "meta path is empty";
        return false;
    }
    if (m.meta_invalid || m.meta_unreadable) {
        if (err) {
            *err = std::string(m.meta_unreadable ? "unreadable" : "malformed") +
                   " meta.json is preserved; refusing to overwrite it (use Repair Metadata to back it up and rebuild)";
        }
        return false;
    }
    const JValue* raw = &m.raw_json;
    JValue j = (raw && raw->type == JValue::Object) ? *raw : JValue::make_object();
    j.set("version", JValue::integer(1));
    j.set("match_id", JValue::string(m.match_id));
    j.set("name", JValue::string(wide_to_utf8(m.display_name)));
    j.set("happened_at", JValue::string(wide_to_utf8(m.happened_at)));
    j.set("source", JValue::string(m.source.empty() ? std::string("unknown") : m.source));
    j.set("duration_s", JValue::real(m.duration_s > 0.0 ? m.duration_s : 0.0));
    {
        // Keep migration reversible when re-saving a meta loaded before migration.
        const JValue* om = j.get("map");
        unsigned long long rawm = 0;
        if (m.has_map && om && om->as_u64(rawm) && is_tagged_map_mode_id((uint64_t)rawm, true) &&
            (uint64_t)m.map == (uint64_t)decode_map_mode_id((uint64_t)rawm)) {
            if (!j.get("legacy_map")) j.set("legacy_map", JValue::uinteger(rawm));
            j.set("map_mode_migrated_utc", JValue::string(now_iso_utc()));
        }
        const JValue* omo = j.get("mode");
        unsigned long long rawmo = 0;
        if (m.has_mode && omo && omo->as_u64(rawmo) && is_tagged_map_mode_id((uint64_t)rawmo, false) &&
            (uint64_t)m.mode == (uint64_t)decode_map_mode_id((uint64_t)rawmo)) {
            if (!j.get("legacy_mode")) j.set("legacy_mode", JValue::uinteger(rawmo));
            j.set("map_mode_migrated_utc", JValue::string(now_iso_utc()));
        }
    }
    if (m.has_map) j.set("map", JValue::integer(m.map));
    if (m.has_mode) j.set("mode", JValue::integer(m.mode));
    j.set("updated_utc", JValue::string(m.updated_utc.empty() ? now_iso() : m.updated_utc));
    if (m.partial) j.set("partial", JValue::boolean(true));
    else erase_key(j, "partial");
    if (m.live_origin.present) {
        JValue lo = JValue::make_object();
        lo.set("root", JValue::string(m.live_origin.root));
        lo.set("match_id", JValue::string(m.live_origin.match_id.empty() ? m.match_id : m.live_origin.match_id));
        lo.set("last_seen_utc", JValue::string(m.live_origin.last_seen_utc));
        lo.set("status", JValue::string(m.live_origin.status));
        j.set("live_origin", std::move(lo));
    } else {
        erase_key(j, "live_origin");
    }
    std::string out = json_dump(j, 1) + "\n";
    std::string werr;
    if (!write_file_atomic(m.meta_path, out.data(), out.size(), &werr)) {
        if (err) *err = "cannot write " + wide_to_utf8(m.meta_path) + ": " + werr;
        return false;
    }
    return true;
}

bool load_replay_meta(const std::wstring& dir, const ExportFile& e, ReplayMeta& out, bool create_if_missing,
                      std::string* err) {
    out = derive_defaults(dir, e);
    std::string raw;
    JValue j;
    std::string perr;
    bool parsed = false;
    bool meta_exists = file_exists(out.meta_path);
    if (meta_exists) {
        if (!read_file(out.meta_path, raw)) {
            // Existing file but read failed: never treat as missing (do not write defaults).
            out.meta_unreadable = true;
            out.meta_error = "cannot read " + wide_to_utf8(out.meta_path);
        } else {
            std::string parse_raw = raw;
            if (parse_raw.size() >= 3 && (unsigned char)parse_raw[0] == 0xEF && (unsigned char)parse_raw[1] == 0xBB &&
                (unsigned char)parse_raw[2] == 0xBF)
                parse_raw.erase(0, 3);
            if (json_parse(parse_raw, j, perr) && j.type == JValue::Object) {
                parsed = true;
            } else {
                out.meta_invalid = true;
                out.meta_error = perr.empty() ? std::string("meta.json is not a JSON object")
                                              : ("invalid meta.json: " + perr);
            }
        }
    }
    if (parsed) {
        out.has_meta_file = true;
        out.raw_json = j;
        if (const JValue* v = j.get("match_id"); v && v->type == JValue::String && !v->s.empty()) out.match_id = v->s;
        if (const JValue* v = j.get("name"); v && v->type == JValue::String && !v->s.empty())
            out.display_name = utf8_to_wide(v->s);
        if (const JValue* v = j.get("happened_at"); v && v->type == JValue::String && !v->s.empty())
            out.happened_at = utf8_to_wide(v->s);
        if (const JValue* v = j.get("source"); v && v->type == JValue::String && !v->s.empty()) out.source = v->s;
        if (const JValue* v = j.get("duration_s")) {
            double d = v->dbl_or(0.0);
            if (d > 0.0) out.duration_s = d;
        }
        if (const JValue* v = j.get("map"); v && v->type != JValue::Null) {
            if (v->type == JValue::Int || v->type == JValue::UInt) {
                unsigned long long raw = 0;
                if (v->as_u64(raw)) {
                    out.has_map = true;
                    out.map = (long long)decode_map_mode_id((uint64_t)raw);
                }
            }
        }
        if (const JValue* v = j.get("mode"); v && v->type != JValue::Null) {
            if (v->type == JValue::Int || v->type == JValue::UInt) {
                unsigned long long raw = 0;
                if (v->as_u64(raw)) {
                    out.has_mode = true;
                    out.mode = (long long)decode_map_mode_id((uint64_t)raw);
                }
            }
        }
        if (const JValue* v = j.get("updated_utc"); v && v->type == JValue::String) out.updated_utc = v->s;
        if (const JValue* lo = j.get("live_origin"); lo && lo->type == JValue::Object) {
            LiveOrigin l;
            l.present = true;
            if (const JValue* v = lo->get("root"); v && v->type == JValue::String) l.root = v->s;
            if (const JValue* v = lo->get("match_id"); v && v->type == JValue::String) l.match_id = v->s;
            if (const JValue* v = lo->get("last_seen_utc"); v && v->type == JValue::String) l.last_seen_utc = v->s;
            if (const JValue* v = lo->get("status"); v && v->type == JValue::String) l.status = v->s;
            if (l.match_id.empty()) l.match_id = out.match_id;
            out.live_origin = l;
        }
    }
    // Old auto-generated default names ("Replay <id8>") upgrade to the
    // map/mode default in memory when the catalog is available; custom names
    // and the meta.json file on disk are left untouched.
    if (out.has_map && out.has_mode) {
        const std::wstring legacy_default = utf8_to_wide(default_replay_name(out.match_id));
        if (out.display_name.empty() || out.display_name == legacy_default) {
            const std::wstring mm = map_mode_default_display_name((uint32_t)out.map, (uint32_t)out.mode);
            if (!mm.empty()) out.display_name = mm;
        }
    }
    if (out.display_name.empty()) out.display_name = utf8_to_wide(default_replay_name(out.match_id));
    int64_t ep = 0;
    std::string derr;
    if (parse_datetime_to_epoch(out.happened_at, true, ep, derr)) out.happened_epoch = ep;
    else out.happened_epoch = 0;

    if (!parsed) {
        out.has_meta_file = false;
        // Create defaults ONLY for confirmed missing meta files. Existing
        // malformed/unreadable files are preserved byte-for-byte and surfaced
        // via meta_invalid/meta_unreadable/meta_error.
        if (!meta_exists && create_if_missing) {
            ReplayMeta to_write = out;
            to_write.updated_utc = now_iso();
            std::string werr;
            if (!save_replay_meta(to_write, &werr)) {
                if (err) *err = werr;
                return false;
            }
            out.has_meta_file = true;
            out.updated_utc = to_write.updated_utc;
        }
    }
    return true;
}

bool repair_replay_meta(const std::wstring& dir, const ExportFile& e, ReplayMeta& out, std::wstring* backup_path,
                        std::string* err) {
    if (backup_path) backup_path->clear();
    ReplayMeta existing;
    std::string lerr;
    if (!load_replay_meta(dir, e, existing, false, &lerr)) {
        if (err) *err = lerr.empty() ? std::string("cannot load metadata") : lerr;
        return false;
    }
    if (!existing.meta_invalid && !existing.meta_unreadable) {
        out = existing;
        return true;  // healthy/missing (missing loaded defaults in memory)
    }
    // Preserve original malformed bytes before explicit repair.
    std::wstring meta_path = existing.meta_path;
    std::wstring backup;
    unsigned long long ts = (unsigned long long)now_unix();
    for (int n = 0; n < 100; ++n) {
        std::wstring cand = meta_path + L".corrupt-" + std::to_wstring(ts);
        if (n > 0) cand += L"-" + std::to_wstring(n);
        if (file_exists(cand) || dir_exists(cand)) continue;
        if (CopyFileW(meta_path.c_str(), cand.c_str(), TRUE)) {
            backup = cand;
            break;
        }
        DWORD code = GetLastError();
        if (code == ERROR_FILE_EXISTS || code == ERROR_ALREADY_EXISTS) continue;
        if (err) *err = "cannot back up malformed meta.json (error " + std::to_string(code) + "); original left untouched";
        return false;
    }
    if (backup.empty()) {
        if (err) *err = "cannot allocate backup name for malformed meta.json; original left untouched";
        return false;
    }
    ReplayMeta fresh = derive_defaults(dir, e);
    fresh.meta_invalid = false;
    fresh.meta_unreadable = false;
    fresh.meta_error.clear();
    fresh.updated_utc = now_iso();
    std::string werr;
    if (!save_replay_meta(fresh, &werr)) {
        if (err) *err = werr;
        return false;
    }
    fresh.has_meta_file = true;
    out = fresh;
    if (backup_path) *backup_path = backup;
    return true;
}

bool set_live_origin_for_entry(const std::wstring& dir, const ExportFile& e, const std::string& root,
                               const std::string& match_id, const std::string& status, std::string* err) {
    ReplayMeta m;
    std::string lerr;
    if (!load_replay_meta(dir, e, m, true, &lerr)) {
        if (err) *err = lerr;
        return false;
    }
    std::string r = root;
    if (!r.empty() && r.back() != '/') r += '/';
    m.live_origin.present = true;
    m.live_origin.root = r;
    m.live_origin.match_id = match_id.empty() ? m.match_id : lower_s(match_id);
    m.live_origin.status = lower_s(status.empty() ? std::string("live") : status);
    m.live_origin.last_seen_utc = now_iso_utc();
    m.updated_utc = now_iso();
    std::string serr;
    if (!save_replay_meta(m, &serr)) {
        if (err) *err = serr;
        return false;
    }
    return true;
}

bool ensure_replay_meta(const std::wstring& dir, const std::wstring& prp_file_name, std::string* err) {
    ExportFile e;
    std::string eerr;
    if (has_slash(prp_file_name)) {
        if (!export_from_rel_path(dir, prp_file_name, e, &eerr)) {
            if (err) *err = eerr;
            return false;
        }
    } else {
        std::wstring full = join_path(dir, prp_file_name);
        if (!file_exists(full)) {
            if (err) *err = "replay file not found: " + wide_to_utf8(full);
            return false;
        }
        WIN32_FILE_ATTRIBUTE_DATA fad{};
        if (!GetFileAttributesExW(full.c_str(), GetFileExInfoStandard, &fad)) {
            if (err) *err = "cannot stat replay file: " + wide_to_utf8(full);
            return false;
        }
        e.name = prp_file_name;
        e.full_path = full;
        ULARGE_INTEGER sz{};
        sz.LowPart = fad.nFileSizeLow;
        sz.HighPart = fad.nFileSizeHigh;
        e.size = sz.QuadPart;
        e.mtime = file_mtime_unix(full);
        e.match_id = replay_match_id_from_name(prp_file_name);
        std::wstring lname = lower_w(prp_file_name);
        std::wstring suffix = L".partial.prp";
        e.partial = lname.size() >= suffix.size() && lname.compare(lname.size() - suffix.size(), suffix.size(), suffix) == 0;
    }
    ReplayMeta m;
    std::string lerr;
    if (!load_replay_meta(dir, e, m, true, &lerr)) {
        if (err) *err = lerr;
        return false;
    }
    if (m.meta_invalid || m.meta_unreadable) {
        if (err) *err = m.meta_error + " (original preserved)";
        return false;
    }
    return true;
}

std::vector<ReplayEntry> list_replay_entries(const std::wstring& dir, bool create_missing) {
    migrate_replay_library(dir, nullptr, nullptr);
    std::vector<ExportFile> files = list_exports(dir);
    std::vector<ReplayEntry> out;
    out.reserve(files.size());
    for (const auto& f : files) {
        ReplayEntry e;
        e.file = f;
        std::string lerr;
        load_replay_meta(dir, f, e.meta, create_missing, &lerr);
        out.push_back(std::move(e));
    }
    auto key = [](const ReplayEntry& e) -> int64_t {
        return e.meta.happened_epoch > 0 ? e.meta.happened_epoch : (int64_t)e.meta.mtime;
    };
    std::sort(out.begin(), out.end(), [&](const ReplayEntry& a, const ReplayEntry& b) {
        int64_t ka = key(a), kb = key(b);
        if (ka != kb) return ka > kb;
        if (a.meta.mtime != b.meta.mtime) return a.meta.mtime > b.meta.mtime;
        return a.file.name < b.file.name;
    });
    return out;
}

bool delete_replay_entry(const std::wstring& dir, const ExportFile& e, std::string* err) {
    bool ok = true;
    std::string errs;
    auto rm_file = [&](const std::wstring& p) {
        if (!file_exists(p)) return;
        if (!DeleteFileW(p.c_str()) && file_exists(p)) {
            ok = false;
            errs += "cannot delete " + wide_to_utf8(p) + "; ";
        }
    };
    bool canonical = !e.folder.empty() || has_slash(e.name);
    if (canonical) {
        std::wstring folder = !e.folder.empty() ? e.folder : parent_dir(e.full_path);
        if (folder.empty() || iequals_w(folder, dir)) {
            if (err) *err = "refusing to delete library root";
            return false;
        }
        if (!e.partial) {
            // Complete library copy: remove the whole demo folder (prp, sidecars, meta, raw).
            if (dir_exists(folder)) {
                if (!remove_tree(folder)) {
                    ok = false;
                    errs += "cannot remove demo folder " + wide_to_utf8(folder) + "; ";
                }
            } else {
                rm_file(e.full_path);
            }
        } else {
            // Partial copy: remove only partial files, keep complete sibling.
            rm_file(e.full_path);
            rm_file(join_path(folder, L"meta.partial.json"));
            rm_file(join_path(folder, L"manifest.partial.json"));
            if (!file_exists(join_path(folder, L"replay.prp"))) {
                // No complete sibling remains: remove the folder (including raw).
                if (dir_exists(folder) && !remove_tree(folder)) {
                    ok = false;
                    errs += "cannot remove partial folder " + wide_to_utf8(folder) + "; ";
                }
            }
        }
    } else {
        // Legacy flat export.
        rm_file(e.full_path);
        rm_file(replay_meta_path_for(dir, e.name));
        if (e.partial) {
            std::wstring n = lower_w(e.name);
            if (n.size() >= 12) {
                std::wstring partial_sidecar =
                    join_path(dir, e.name.substr(0, e.name.size() - 4) + L".manifest.json");
                if (file_exists(partial_sidecar)) rm_file(partial_sidecar);
            }
        } else {
            rm_file(replay_manifest_path_for(dir, e.name));
            std::string mid = e.match_id.empty() ? replay_match_id_from_name(e.name) : e.match_id;
            if (is_match_id(mid)) {
                std::wstring raw_dir = join_path(dir, utf8_to_wide(mid));
                if (dir_exists(raw_dir) && !remove_tree(raw_dir)) {
                    ok = false;
                    errs += "cannot remove demo folder " + wide_to_utf8(raw_dir) + "; ";
                }
            }
        }
    }
    if (!ok && err) *err = errs;
    return ok;
}

}  // namespace ct
