// replaymeta.cpp -- per-export metadata (<match>.meta.json) and Replay Manager helpers.
#include "replaymeta.h"

#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <ctime>

#include "json.h"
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

std::string err_text(const std::string& s) { return s; }

}  // namespace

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

std::wstring iso_utc_from_epoch(int64_t epoch) {
    time_t t = (time_t)epoch;
    struct tm g{};
    gmtime_s(&g, &t);
    wchar_t b[64];
    _snwprintf_s(b, _countof(b), _TRUNCATE, L"%04d-%02d-%02dT%02d:%02d:%02dZ", g.tm_year + 1900, g.tm_mon + 1, g.tm_mday,
                 g.tm_hour, g.tm_min, g.tm_sec);
    return std::wstring(b);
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
    // "YYYY-MM-DD" alone is accepted as local midnight.
    int64_t epoch = 0;
    if (!parse_datetime_to_epoch(s, true, epoch, err)) return false;
    iso_utc_out = iso_utc_from_epoch(epoch);
    return true;
}

namespace {

ReplayMeta derive_defaults(const std::wstring& dir, const ExportFile& e) {
    ReplayMeta m;
    m.match_id = replay_match_id_from_name(e.name);
    m.prp_path = e.full_path;
    m.manifest_path = replay_manifest_path_for(dir, e.name);
    m.meta_path = replay_meta_path_for(dir, e.name);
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
            } else if (m.source == "unknown") {
                m.source = "capture";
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
                        m.has_map = true;
                        m.map = (long long)x;
                    }
                }
                if (const JValue* v = hh->get("mode")) {
                    unsigned long long x = 0;
                    if (v->as_u64(x)) {
                        m.has_mode = true;
                        m.mode = (long long)x;
                    }
                }
            }
        }
        m.duration_s = dur > 0.0 ? dur : 0.0;
    }
    return m;
}

}  // namespace

bool save_replay_meta(const ReplayMeta& m, std::string* err) {
    if (m.meta_path.empty()) {
        if (err) *err = "meta path is empty";
        return false;
    }
    JValue j = JValue::make_object();
    j.set("version", JValue::integer(1));
    j.set("match_id", JValue::string(m.match_id));
    j.set("name", JValue::string(wide_to_utf8(m.display_name)));
    j.set("happened_at", JValue::string(wide_to_utf8(m.happened_at)));
    j.set("source", JValue::string(m.source.empty() ? std::string("unknown") : m.source));
    j.set("duration_s", JValue::real(m.duration_s > 0.0 ? m.duration_s : 0.0));
    if (m.has_map) j.set("map", JValue::integer(m.map));
    if (m.has_mode) j.set("mode", JValue::integer(m.mode));
    j.set("updated_utc", JValue::string(m.updated_utc.empty() ? now_iso() : m.updated_utc));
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
    if (file_exists(out.meta_path) && read_file(out.meta_path, raw)) {
        if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB && (unsigned char)raw[2] == 0xBF)
            raw.erase(0, 3);
        if (json_parse(raw, j, perr) && j.type == JValue::Object) parsed = true;
    }
    if (parsed) {
        out.has_meta_file = true;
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
                out.has_map = true;
                out.map = (long long)v->i64_or(0);
            }
        }
        if (const JValue* v = j.get("mode"); v && v->type != JValue::Null) {
            if (v->type == JValue::Int || v->type == JValue::UInt) {
                out.has_mode = true;
                out.mode = (long long)v->i64_or(0);
            }
        }
        if (const JValue* v = j.get("updated_utc"); v && v->type == JValue::String) out.updated_utc = v->s;
    }
    if (out.display_name.empty()) out.display_name = utf8_to_wide(default_replay_name(out.match_id));
    int64_t ep = 0;
    std::string derr;
    if (parse_datetime_to_epoch(out.happened_at, true, ep, derr)) out.happened_epoch = ep;
    else out.happened_epoch = 0;

    if (!parsed) {
        out.has_meta_file = false;
        if (create_if_missing) {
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

bool ensure_replay_meta(const std::wstring& dir, const std::wstring& prp_file_name, std::string* err) {
    std::wstring full = join_path(dir, prp_file_name);
    WIN32_FILE_ATTRIBUTE_DATA fad{};
    if (!GetFileAttributesExW(full.c_str(), GetFileExInfoStandard, &fad)) {
        if (err) *err = "replay file not found: " + wide_to_utf8(full);
        return false;
    }
    ExportFile e;
    e.name = prp_file_name;
    e.full_path = full;
    ULARGE_INTEGER sz{}, mt{};
    sz.LowPart = fad.nFileSizeLow;
    sz.HighPart = fad.nFileSizeHigh;
    e.size = sz.QuadPart;
    mt.LowPart = fad.ftLastWriteTime.dwLowDateTime;
    mt.HighPart = fad.ftLastWriteTime.dwHighDateTime;
    e.mtime = (double)((long double)mt.QuadPart / 10000000.0L - 11644473600.0L);
    std::wstring lname = lower_w(prp_file_name);
    std::wstring suffix = L".partial.prp";
    e.partial = lname.size() >= suffix.size() && lname.compare(lname.size() - suffix.size(), suffix.size(), suffix) == 0;
    ReplayMeta m;
    std::string lerr;
    if (!load_replay_meta(dir, e, m, true, &lerr)) {
        if (err) *err = lerr;
        return false;
    }
    return true;
}

std::vector<ReplayEntry> list_replay_entries(const std::wstring& dir, bool create_missing) {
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
    rm_file(e.full_path);
    rm_file(replay_meta_path_for(dir, e.name));
    if (e.partial) {
        // Partial capture: keep any complete export files that may share the match id.
        std::wstring n = lower_w(e.name);
        if (n.size() >= 12) {
            std::wstring partial_sidecar = join_path(dir, e.name.substr(0, e.name.size() - 4) + L".manifest.json");
            if (file_exists(partial_sidecar)) rm_file(partial_sidecar);
        }
    } else {
        rm_file(replay_manifest_path_for(dir, e.name));
        std::string mid = replay_match_id_from_name(e.name);
        if (is_match_id(mid)) {
            std::wstring raw_dir = join_path(dir, utf8_to_wide(mid));
            if (dir_exists(raw_dir) && !remove_tree(raw_dir)) {
                ok = false;
                errs += "cannot remove raw folder " + wide_to_utf8(raw_dir) + "; ";
            }
        }
    }
    if (!ok && err) *err = errs;
    return ok;
}

}  // namespace ct
