// staged_import.cpp
#include "staged_import.h"

#include <algorithm>
#include <map>
#include <set>

#include "import.h"
#include "json.h"
#include "map_names.h"
#include "prp.h"
#include "replaymeta.h"
#include "sha256.h"
#include "util.h"

namespace ct {

namespace {

std::wstring trim_w(const std::wstring& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == L' ' || s[a] == L'\t' || s[a] == L'\r' || s[a] == L'\n')) ++a;
    while (b > a && (s[b - 1] == L' ' || s[b - 1] == L'\t' || s[b - 1] == L'\r' || s[b - 1] == L'\n')) --b;
    return s.substr(a, b - a);
}

std::wstring strip_trailing_slashes_w(std::wstring p) {
    while (p.size() > 3 && (p.back() == L'\\' || p.back() == L'/')) p.pop_back();
    return p;
}

std::wstring stem_w(const std::wstring& name) {
    size_t dot = name.find_last_of(L'.');
    if (dot == std::wstring::npos) return name;
    return name.substr(0, dot);
}

bool ends_with_icase(const std::wstring& s, const std::wstring& suffix) {
    if (s.size() < suffix.size()) return false;
    return iequals_w(s.substr(s.size() - suffix.size()), suffix);
}

bool has_prp_in_dir(const std::wstring& dir) {
    if (file_exists(join_path(dir, L"replay.prp"))) return true;
    WIN32_FIND_DATAW fd{};
    HANDLE h = FindFirstFileW(join_path(dir, L"*.prp").c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) return false;
    bool found = false;
    do {
        if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) continue;
        found = true;
        break;
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    return found;
}

void collect_recursive(const std::wstring& dir, std::vector<std::wstring>& out, int depth) {
    if (depth > 8 || !dir_exists(dir)) return;
    if (has_prp_in_dir(dir)) {
        out.push_back(strip_trailing_slashes_w(dir));
        return;  // a demo folder stops recursion into raw/sidecar subfolders
    }
    WIN32_FIND_DATAW fd{};
    HANDLE h = FindFirstFileW(join_path(dir, L"*").c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) return;
    std::vector<std::wstring> subdirs;
    do {
        if (!(fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY)) continue;
        std::wstring n = fd.cFileName;
        if (n == L"." || n == L".." || n.empty()) continue;
        if (n[0] == L'.') continue;
        if (iequals_w(n, L"raw") || iequals_w(n, L"temp")) continue;
        subdirs.push_back(join_path(dir, n));
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    std::sort(subdirs.begin(), subdirs.end());
    for (const auto& sd : subdirs) collect_recursive(sd, out, depth + 1);
}

bool read_json_obj(const std::wstring& path, JValue& out) {
    if (path.empty() || !file_exists(path)) return false;
    std::string raw;
    if (!read_file(path, raw)) return false;
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB && (unsigned char)raw[2] == 0xBF)
        raw.erase(0, 3);
    std::string err;
    return json_parse(raw, out, err) && out.type == JValue::Object;
}

bool deterministic_id(const std::string& data, std::string& out) {
    Sha256 h;
    h.update(data.data(), data.size());
    uint8_t dig[32];
    h.final(dig);
    uint64_t a = 0, b = 0;
    for (int i = 0; i < 8; ++i) a = (a << 8) | dig[i];
    for (int i = 8; i < 16; ++i) b = (b << 8) | dig[i];
    char buf[48];
    _snprintf_s(buf, sizeof(buf), _TRUNCATE, "%016llx-%016llx", (unsigned long long)a, (unsigned long long)b);
    out = buf;
    return is_match_id(out);
}

bool is_zero_mid(const std::string& s) {
    if (!is_match_id(s)) return false;
    for (char c : s)
        if (c != '0' && c != '-') return false;
    return true;
}

std::string manifest_like_mid(const JValue& j) {
    std::string mid;
    if (manifest_match_id(j, mid) && is_match_id(lower_s(mid)) && !is_zero_mid(lower_s(mid))) return lower_s(mid);
    if (const JValue* man = j.get("manifest"); man && man->type == JValue::Object) {
        if (manifest_match_id(*man, mid) && is_match_id(lower_s(mid)) && !is_zero_mid(lower_s(mid))) return lower_s(mid);
    }
    if (const JValue* mi = j.get("match_id"); mi && mi->type == JValue::String) {
        std::string s = lower_s(mi->s);
        if (is_match_id(s) && !is_zero_mid(s)) return s;
    }
    return std::string();
}

std::wstring manifest_generated(const JValue& j) {
    auto pick = [](const JValue& o) -> std::wstring {
        for (const char* k : {"generated", "start", "end"}) {
            if (const JValue* v = o.get(k); v && v->type == JValue::String && !v->s.empty()) return utf8_to_wide(v->s);
        }
        return std::wstring();
    };
    std::wstring g = pick(j);
    if (g.empty()) {
        if (const JValue* man = j.get("manifest"); man && man->type == JValue::Object) g = pick(*man);
    }
    return g;
}

double manifest_duration(const JValue& j) {
    double dur = 0.0;
    if (const JValue* cap = j.get("capture"); cap && cap->type == JValue::Object) {
        if (const JValue* d = cap->get("duration_total_s")) {
            double v = d->dbl_or(0.0);
            if (v > 0.0) dur = v;
        }
    }
    if (dur <= 0.0) {
        if (const JValue* d = j.get("duration_s")) {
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
    auto from_obj = [&](const JValue& o) {
        if (dur > 0.0) return;
        std::vector<ChunkMeta> chunks;
        std::string cerr;
        if (get_manifest_chunks(o, chunks, cerr) && !chunks.empty()) dur = chunks.back().end;
        if (dur <= 0.0) {
            if (const JValue* d = o.get("duration"); d) {
                double v = d->dbl_or(0.0);
                if (v > 0.0) dur = v;
            }
        }
    };
    from_obj(j);
    if (dur <= 0.0) {
        if (const JValue* man = j.get("manifest"); man && man->type == JValue::Object) from_obj(*man);
    }
    return dur;
}

void preflight_one(const std::wstring& lib_dir, StagedImportRow& r) {
    r.status = "invalid";
    r.detail.clear();
    r.include = false;
    r.blocked = true;
    r.identical = false;
    r.match_id.clear();
    r.source_prp.clear();
    r.duration_s = 0.0;
    r.has_map = r.has_mode = false;
    r.map = r.mode = 0;
    r.map_name.clear();
    r.mode_name.clear();

    std::wstring input = trim_w(r.source_path);
    if (input.size() >= 2 && input.front() == L'"' && input.back() == L'"') input = input.substr(1, input.size() - 2);
    bool is_dir = dir_exists(input);
    bool is_file = !is_dir && file_exists(input);
    if (!is_dir && !is_file) {
        r.detail = L"Path not found";
        return;
    }
    std::wstring src_prp, src_meta, src_manifest, folder_basename, file_stem;
    if (is_dir) {
        std::wstring folder = strip_trailing_slashes_w(input);
        folder_basename = file_name(folder);
        if (file_exists(join_path(folder, L"replay.partial.prp"))) {
            r.status = "partial";
            r.detail = L"Partial replay (replay.partial.prp) is not accepted";
            return;
        }
        std::wstring cand = join_path(folder, L"replay.prp");
        if (file_exists(cand)) {
            src_prp = cand;
            if (file_exists(join_path(folder, L"meta.json"))) src_meta = join_path(folder, L"meta.json");
            if (file_exists(join_path(folder, L"manifest.json"))) src_manifest = join_path(folder, L"manifest.json");
        } else {
            std::vector<std::wstring> prps, partials;
            WIN32_FIND_DATAW fd{};
            HANDLE h = FindFirstFileW(join_path(folder, L"*.prp").c_str(), &fd);
            if (h != INVALID_HANDLE_VALUE) {
                do {
                    if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) continue;
                    std::wstring n = fd.cFileName;
                    if (ends_with_icase(n, L".partial.prp")) partials.push_back(n);
                    else prps.push_back(n);
                } while (FindNextFileW(h, &fd));
                FindClose(h);
            }
            if (prps.empty() && !partials.empty()) {
                r.status = "partial";
                r.detail = L"Partial replay file is not accepted";
                return;
            }
            if (prps.empty()) {
                r.detail = L"No .prp replay found in folder";
                return;
            }
            std::sort(prps.begin(), prps.end());
            std::wstring chosen;
            for (const auto& n : prps)
                if (iequals_w(n, folder_basename + L".prp")) chosen = n;
            if (chosen.empty() && prps.size() == 1) chosen = prps[0];
            if (chosen.empty()) {
                r.detail = L"Several .prp files in folder — stage the replay file directly";
                return;
            }
            src_prp = join_path(folder, chosen);
            if (file_exists(join_path(folder, L"meta.json"))) src_meta = join_path(folder, L"meta.json");
            else if (file_exists(join_path(folder, stem_w(chosen) + L".meta.json")))
                src_meta = join_path(folder, stem_w(chosen) + L".meta.json");
            if (file_exists(join_path(folder, L"manifest.json"))) src_manifest = join_path(folder, L"manifest.json");
            else if (file_exists(join_path(folder, stem_w(chosen) + L".manifest.json")))
                src_manifest = join_path(folder, stem_w(chosen) + L".manifest.json");
        }
        file_stem = stem_w(file_name(src_prp));
    } else {
        std::wstring fn = file_name(input);
        std::wstring lfn = lower_w(fn);
        if (ends_with_icase(fn, L".partial.prp") || lfn.find(L".partial.") != std::wstring::npos) {
            r.status = "partial";
            r.detail = L"Partial replay file is not accepted";
            return;
        }
        if (!ends_with_icase(fn, L".prp")) {
            r.detail = L"Expected a .prp file or demo folder";
            return;
        }
        src_prp = input;
        file_stem = stem_w(fn);
        std::wstring dir = parent_dir(input);
        if (iequals_w(fn, L"replay.prp")) {
            if (file_exists(join_path(dir, L"meta.json"))) src_meta = join_path(dir, L"meta.json");
            if (file_exists(join_path(dir, L"manifest.json"))) src_manifest = join_path(dir, L"manifest.json");
        } else {
            if (file_exists(join_path(dir, file_stem + L".meta.json")))
                src_meta = join_path(dir, file_stem + L".meta.json");
            if (file_exists(join_path(dir, file_stem + L".manifest.json")))
                src_manifest = join_path(dir, file_stem + L".manifest.json");
        }
    }
    r.source_prp = src_prp;
    std::string data;
    if (!read_file(src_prp, data)) {
        r.detail = L"Cannot read replay file";
        return;
    }
    PrpHeader hdr{};
    std::string hdr_mid, herr;
    if (!parse_prp_header((const uint8_t*)data.data(), data.size(), hdr, hdr_mid, herr)) {
        r.detail = L"Invalid .prp header: " + utf8_to_wide(herr);
        return;
    }
    std::string rerr;
    bool reel_ok = validate_prp_reel_file(src_prp, rerr);
    if (!reel_ok) {
        StreamInfo rec = parse_record_stream((const uint8_t*)data.data() + kPrpHeaderSize, data.size() - kPrpHeaderSize);
        if (!rec.ok || !rec.terminated) {
            r.detail = L"Invalid or truncated replay: " +
                       utf8_to_wide(rec.error.empty() ? (rerr.empty() ? std::string("invalid body") : rerr) : rec.error);
            return;
        }
    }
    JValue meta_j, man_j;
    bool meta_ok = read_json_obj(src_meta, meta_j);
    bool man_ok = read_json_obj(src_manifest, man_j);
    std::string match_id;
    match_id = meta_ok ? manifest_like_mid(meta_j) : std::string();
    if (match_id.empty() && man_ok) match_id = manifest_like_mid(man_j);
    if (match_id.empty() && is_match_id(lower_s(hdr_mid)) && !is_zero_mid(lower_s(hdr_mid)))
        match_id = lower_s(hdr_mid);
    if (match_id.empty() && is_match_id(lower_s(wide_to_utf8(file_stem))))
        match_id = lower_s(wide_to_utf8(file_stem));
    if (match_id.empty() && !deterministic_id(data, match_id)) {
        r.detail = L"Cannot derive match id";
        return;
    }
    r.match_id = match_id;

    // Name/date defaults (matches add_demo default rules).
    std::wstring name;
    if (meta_ok) {
        if (const JValue* v = meta_j.get("name"); v && v->type == JValue::String) name = trim_w(utf8_to_wide(v->s));
    }
    if (name.empty() && is_dir && !folder_basename.empty()) name = folder_basename;
    if (name.empty()) {
        std::wstring stem = file_stem;
        if (!stem.empty() && !iequals_w(stem, L"replay")) name = stem;
    }
    if (name.empty()) name = utf8_to_wide(default_replay_name(match_id));
    r.proposed_name = name;

    std::wstring iso;
    if (meta_ok) {
        std::wstring raw;
        if (const JValue* v = meta_j.get("happened_at"); v && v->type == JValue::String) raw = utf8_to_wide(v->s);
        if (raw.empty()) {
            if (const JValue* v = meta_j.get("date"); v && v->type == JValue::String) raw = utf8_to_wide(v->s);
        }
        if (!raw.empty()) {
            int64_t ep = 0;
            std::string derr;
            if (parse_datetime_to_epoch(raw, true, ep, derr)) iso = iso_utc_from_epoch(ep);
        }
    }
    if (iso.empty()) {
        std::wstring gen;
        if (man_ok) gen = manifest_generated(man_j);
        if (gen.empty() && meta_ok) gen = manifest_generated(meta_j);
        if (!gen.empty()) {
            int64_t ep = 0;
            std::string derr;
            if (parse_datetime_to_epoch(gen, true, ep, derr)) iso = iso_utc_from_epoch(ep);
        }
    }
    if (iso.empty()) {
        int64_t mt = (int64_t)file_mtime_unix(src_prp);
        if (mt <= 0) mt = (int64_t)now_unix();
        iso = iso_utc_from_epoch(mt);
    }
    r.date_iso = iso;
    r.default_local = local_display_from_iso(iso);
    r.proposed_date = r.default_local;

    double dur = meta_ok ? manifest_duration(meta_j) : 0.0;
    if (dur <= 0.0 && man_ok) dur = manifest_duration(man_j);
    r.duration_s = dur;
    r.duration_known = dur > 0.0;

    bool has_map = false, has_mode = false;
    long long map = 0, mode = 0;
    if (meta_ok) {
        if (const JValue* v = meta_j.get("map"); v && (v->type == JValue::Int || v->type == JValue::UInt)) {
            unsigned long long raw = 0;
            if (v->as_u64(raw)) {
                has_map = true;
                map = (long long)decode_map_mode_id((uint64_t)raw);
            }
        }
        if (const JValue* v = meta_j.get("mode"); v && (v->type == JValue::Int || v->type == JValue::UInt)) {
            unsigned long long raw = 0;
            if (v->as_u64(raw)) {
                has_mode = true;
                mode = (long long)decode_map_mode_id((uint64_t)raw);
            }
        }
    }
    if (!has_map || !has_mode) {
        PrpMapMode mm = decode_prp_map_mode((const uint8_t*)data.data(), data.size());
        if (!has_map && mm.has_map) {
            has_map = true;
            map = mm.map;
        }
        if (!has_mode && mm.has_mode) {
            has_mode = true;
            mode = mm.mode;
        }
    }
    r.has_map = has_map;
    r.map = map;
    r.has_mode = has_mode;
    r.mode = mode;
    const MapModeCatalog& cat = map_mode_catalog();
    r.map_name = has_map ? cat.map_name((uint32_t)map) : std::wstring();
    r.mode_name = has_mode ? cat.mode_name((uint32_t)mode) : std::wstring();

    // Duplicate status is filled by restage_import_rows (needs batch/library context).
    r.status = "ready";
    r.detail.clear();
    r.include = true;
    r.blocked = false;
    r.identical = false;
}

void evaluate_duplicates(const std::wstring& lib_dir, std::vector<StagedImportRow>& rows) {
    struct Seen {
        size_t row_index = 0;
        std::string sha;
    };
    std::map<std::string, Seen> batch_seen;
    for (size_t i = 0; i < rows.size(); ++i) {
        StagedImportRow& r = rows[i];
        if (r.status == "invalid" || r.status == "partial" || r.status == "conflict") continue;
        if (r.match_id.empty() || r.source_prp.empty()) continue;
        // Within-batch duplicate check first.
        auto it = batch_seen.find(r.match_id);
        std::string sha;
        std::string raw;
        bool have_sha = read_file(r.source_prp, raw) && !(sha = sha256_hex(raw)).empty();
        if (it != batch_seen.end()) {
            bool same = have_sha && it->second.sha == sha;
            if (same) {
                r.status = "duplicate-batch";
                r.detail = L"Duplicate of another staged row (same match id/content)";
                r.include = false;
                r.blocked = false;
                r.identical = true;
            } else {
                r.status = "conflict";
                r.detail = L"Different replay in this batch with the same match id";
                r.include = false;
                r.blocked = true;
                r.identical = false;
            }
            continue;
        }
        if (have_sha) batch_seen.emplace(r.match_id, Seen{i, sha});
        // Existing library duplicate check (canonical complete replay.prp).
        std::wstring existing = replay_prp_path(lib_dir, r.match_id, false);
        if (file_exists(existing)) {
            std::string oldraw;
            std::string oldsha = read_file(existing, oldraw) ? sha256_hex(oldraw) : std::string();
            bool same = have_sha && oldsha == sha;
            if (same) {
                r.status = "identical";
                r.detail = L"Already in library (identical content) — skipped unless selected for metadata update";
                r.include = false;
                r.blocked = false;
                r.identical = true;
            } else {
                r.status = "conflict";
                r.detail = L"Library already has a different replay with this match id — refused";
                r.include = false;
                r.blocked = true;
                r.identical = false;
            }
        } else {
            r.status = "ready";
            r.include = true;
            r.blocked = false;
            r.identical = false;
            if (!r.detail.empty() && r.detail.find(L"Already") == std::wstring::npos) r.detail.clear();
        }
    }
}

}  // namespace

std::vector<std::wstring> expand_staged_import_paths(const std::wstring& path, bool recursive) {
    std::vector<std::wstring> out;
    std::wstring input = trim_w(path);
    if (input.size() >= 2 && input.front() == L'"' && input.back() == L'"') input = input.substr(1, input.size() - 2);
    if (input.empty()) return out;
    if (dir_exists(input)) {
        if (recursive) {
            collect_recursive(input, out, 0);
            if (out.empty()) out.push_back(strip_trailing_slashes_w(input));
        } else {
            out.push_back(strip_trailing_slashes_w(input));
        }
    } else {
        out.push_back(input);
    }
    return out;
}

StageImportResult stage_import_paths(const std::wstring& lib_dir, const std::vector<std::wstring>& paths, bool recursive) {
    StageImportResult res;
    std::vector<std::wstring> expanded;
    std::set<std::wstring> seen_paths;
    for (const auto& p : paths) {
        for (const auto& q : expand_staged_import_paths(p, recursive)) {
            std::wstring key = lower_w(q);
            if (seen_paths.count(key)) continue;
            seen_paths.insert(key);
            expanded.push_back(q);
        }
    }
    for (const auto& p : expanded) {
        StagedImportRow r;
        r.source_path = p;
        preflight_one(lib_dir, r);
        res.rows.push_back(std::move(r));
    }
    restage_import_rows(lib_dir, res.rows);
    int ready = 0, blocked = 0;
    for (const auto& r : res.rows) {
        if (r.status == "ready") ++ready;
        if (r.blocked) ++blocked;
    }
    res.ok = !res.rows.empty();
    res.message = L"Staged " + std::to_wstring(res.rows.size()) + L" item(s): " + std::to_wstring(ready) +
                  L" ready" + (blocked ? (L", " + std::to_wstring(blocked) + L" blocked") : L"");
    return res;
}

void restage_import_rows(const std::wstring& lib_dir, std::vector<StagedImportRow>& rows) {
    // Re-evaluate duplicates/conflicts for currently healthy/ready-like rows.
    for (auto& r : rows) {
        if (r.status == "conflict") {
            // A conflict may become ready after another duplicate row was removed.
            r.status = "ready";
            r.blocked = false;
            r.detail.clear();
        }
        if (r.status == "duplicate-batch") {
            r.status = "ready";
            r.blocked = false;
            r.detail.clear();
        }
    }
    evaluate_duplicates(lib_dir, rows);
}

bool staged_import_row_edit(StagedImportRow& row, const std::wstring& new_name, const std::wstring& new_date,
                            std::wstring& err) {
    err.clear();
    std::wstring nm = trim_w(new_name);
    if (nm.empty()) {
        err = L"Name cannot be empty";
        return false;
    }
    if (nm.size() > 120) {
        err = L"Name is longer than 120 characters";
        return false;
    }
    std::wstring nd = trim_w(new_date);
    if (!nd.empty()) {
        std::wstring iso;
        std::string derr;
        if (!normalize_local_datetime_input(nd, iso, derr)) {
            err = L"Invalid date. Use YYYY-MM-DD [HH:MM]";
            return false;
        }
        row.date_iso = iso;
    }
    row.proposed_name = nm;
    row.proposed_date = nd.empty() ? row.default_local : nd;
    return true;
}

}  // namespace ct
