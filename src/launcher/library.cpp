// library.cpp -- iris v1.2.1 Add Demo, Export Bundle, offline store/sync and live check.
#include "library.h"

#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <ctime>
#include <filesystem>
#include <map>
#include <mutex>

#include "http.h"
#include "import.h"
#include "json.h"
#include "live.h"
#include "memory.h"
#include "prp.h"
#include "sha256.h"
#include "util.h"

namespace ct {

namespace {

std::wstring trim_w_local(const std::wstring& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == L' ' || s[a] == L'\t' || s[a] == L'\r' || s[a] == L'\n')) ++a;
    while (b > a && (s[b - 1] == L' ' || s[b - 1] == L'\t' || s[b - 1] == L'\r' || s[b - 1] == L'\n')) --b;
    return s.substr(a, b - a);
}

bool ends_with_icase_w(const std::wstring& s, const std::wstring& suffix) {
    if (s.size() < suffix.size()) return false;
    return iequals_w(s.substr(s.size() - suffix.size()), suffix);
}

std::wstring strip_trailing_slashes(std::wstring p) {
    while (p.size() > 3 && (p.back() == L'\\' || p.back() == L'/')) p.pop_back();
    return p;
}

std::wstring stem_w(const std::wstring& name) {
    size_t dot = name.find_last_of(L'.');
    if (dot == std::wstring::npos) return name;
    return name.substr(0, dot);
}

bool is_zero_match_id(const std::string& s) {
    if (!is_match_id(s)) return false;
    for (char c : s)
        if (c != '0' && c != '-') return false;
    return true;
}

bool read_json_file(const std::wstring& path, JValue& out) {
    if (!file_exists(path)) return false;
    std::string raw;
    if (!read_file(path, raw)) return false;
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB &&
        (unsigned char)raw[2] == 0xBF)
        raw.erase(0, 3);
    std::string err;
    return json_parse(raw, out, err) && out.type == JValue::Object;
}

bool u64_of(const JValue* v, uint64_t& out) {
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

std::string fmt_match_u64(uint64_t hi, uint64_t lo) {
    char b[48];
    _snprintf_s(b, sizeof(b), _TRUNCATE, "%016llx-%016llx", (unsigned long long)hi, (unsigned long long)lo);
    return std::string(b);
}

bool deterministic_match_id(const std::string& data, std::string& out) {
    Sha256 h;
    h.update(data.data(), data.size());
    uint8_t dig[32];
    h.final(dig);
    uint64_t a = 0, b = 0;
    for (int i = 0; i < 8; ++i) a = (a << 8) | dig[i];
    for (int i = 8; i < 16; ++i) b = (b << 8) | dig[i];
    out = fmt_match_u64(a, b);
    return is_match_id(out);
}

// Extract manifest match id / generated time / duration from a direct manifest or a
// capture/harvest sidecar embedding "manifest".
struct ManifestFacts {
    bool parsed = false;
    std::string match_id;
    std::wstring generated;
    double duration_s = 0.0;
};

ManifestFacts manifest_facts(const JValue& j) {
    ManifestFacts f;
    f.parsed = true;
    auto harvest = [&](const JValue& man) {
        std::string mid;
        if (manifest_match_id(man, mid) && is_match_id(mid) && !is_zero_match_id(mid)) f.match_id = lower_s(mid);
        if (f.generated.empty()) {
            const JValue* g = man.get("generated");
            if (g && g->type == JValue::String) f.generated = utf8_to_wide(g->s);
            if (f.generated.empty()) {
                const JValue* st = man.get("start");
                if (st && st->type == JValue::String) f.generated = utf8_to_wide(st->s);
            }
            if (f.generated.empty()) {
                const JValue* en = man.get("end");
                if (en && en->type == JValue::String) f.generated = utf8_to_wide(en->s);
            }
        }
        if (f.duration_s <= 0.0) {
            std::vector<ChunkMeta> chunks;
            std::string cerr;
            if (get_manifest_chunks(man, chunks, cerr) && !chunks.empty()) f.duration_s = chunks.back().end;
        }
    };
    // Sidecar shape
    if (const JValue* g = j.get("generated"); g && g->type == JValue::String) f.generated = utf8_to_wide(g->s);
    if (const JValue* cap = j.get("capture"); cap && cap->type == JValue::Object) {
        if (const JValue* d = cap->get("duration_total_s")) {
            double v = d->dbl_or(0.0);
            if (v > 0.0) f.duration_s = v;
        }
    }
    if (const JValue* mid = j.get("match_id"); mid && mid->type == JValue::String && is_match_id(lower_s(mid->s)) &&
                                                !is_zero_match_id(lower_s(mid->s)))
        f.match_id = lower_s(mid->s);
    if (const JValue* man = j.get("manifest"); man && man->type == JValue::Object) harvest(*man);
    if (const JValue* h = j.get("header"); h && h->type == JValue::Object) harvest(j);
    return f;
}

std::string read_first(const std::string& s, size_t n) { return s.substr(0, std::min(n, s.size())); }

bool entry_match_id(const JValue& e, std::string& out) {
    if (e.type != JValue::Object) return false;
    const JValue* m = e.get("match");
    if (!m || m->type != JValue::Array || m->arr.size() != 2) return false;
    uint64_t a = 0, b = 0;
    if (!u64_of(&m->arr[0], a) || !u64_of(&m->arr[1], b)) return false;
    out = fmt_match_u64(a, b);
    return true;
}

bool is_random_store_name(const std::string& s) {
    if (s.size() != 36) return false;
    if (s.compare(32, 4, ".prp") != 0) return false;
    for (size_t i = 0; i < 32; ++i) {
        char c = s[i];
        if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'))) return false;
    }
    return true;
}

std::string strip_bom_copy(std::string s) {
    if (s.size() >= 3 && (unsigned char)s[0] == 0xEF && (unsigned char)s[1] == 0xBB && (unsigned char)s[2] == 0xBF)
        s.erase(0, 3);
    return s;
}

bool write_index_atomic_lib(const std::wstring& replays_dir, const std::wstring& index_path, const JValue& ix,
                            const std::string& orig_raw, bool orig_existed, std::string& err) {
    bool exists_now = file_exists(index_path);
    std::string current;
    if (exists_now && !read_file(index_path, current)) {
        err = "cannot read " + wide_to_utf8(index_path);
        return false;
    }
    if (exists_now != orig_existed || (exists_now && current != orig_raw)) {
        err = wide_to_utf8(index_path) +
              " changed on disk (is an OpenWatch server running?); nothing was replaced. Stop the server and retry.";
        return false;
    }
    if (exists_now) {
        char stamp[64];
        _snprintf_s(stamp, sizeof(stamp), _TRUNCATE, "index.json.bak-%lld", (long long)now_unix());
        std::wstring backup = join_path(replays_dir, utf8_to_wide(stamp));
        int n = 1;
        while (file_exists(backup)) {
            _snprintf_s(stamp, sizeof(stamp), _TRUNCATE, "index.json.bak-%lld-%d", (long long)now_unix(), n++);
            backup = join_path(replays_dir, utf8_to_wide(stamp));
        }
        if (!CopyFileW(index_path.c_str(), backup.c_str(), TRUE)) {
            err = "cannot back up index.json (error " + std::to_string(GetLastError()) + ")";
            return false;
        }
    }
    std::string data = json_dump(ix, 1) + "\n";
    std::wstring tmp = join_path(replays_dir, L"index.json.tmp");
    HANDLE h = CreateFileW(tmp.c_str(), GENERIC_WRITE, 0, nullptr, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) {
        err = "cannot create " + wide_to_utf8(tmp);
        return false;
    }
    size_t done = 0;
    bool ok = true;
    while (done < data.size()) {
        DWORD wrote = 0;
        DWORD want = (DWORD)std::min<size_t>(data.size() - done, 1u << 20);
        if (!WriteFile(h, data.data() + done, want, &wrote, nullptr) || wrote == 0) {
            ok = false;
            break;
        }
        done += wrote;
    }
    if (ok) ok = FlushFileBuffers(h) != 0;
    CloseHandle(h);
    if (!ok) {
        DeleteFileW(tmp.c_str());
        err = "write failed for index.json.tmp";
        return false;
    }
    if (!MoveFileExW(tmp.c_str(), index_path.c_str(), MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH)) {
        DWORD e = GetLastError();
        DeleteFileW(tmp.c_str());
        err = "atomic replace of index.json failed (error " + std::to_string(e) + ")";
        return false;
    }
    return true;
}

}  // namespace

// ===========================================================================
// Add Demo
// ===========================================================================
AddDemoResult add_demo_to_library(const std::wstring& out_dir, const std::wstring& input_raw, const AddDemoOptions& opt,
                                  const std::wstring& base, const Config& cfg) {
    AddDemoResult res;
    auto fail = [&](int code, const std::string& msg) {
        res.ok = false;
        res.exit_code = code;
        res.error = msg;
        return res;
    };
    std::wstring input = trim_w_local(input_raw);
    if (input.size() >= 2 && input.front() == L'"' && input.back() == L'"') input = input.substr(1, input.size() - 2);
    res.source_path = input;
    if (input.empty()) return fail(2, "add-demo: no input path");
    bool input_is_dir = dir_exists(input);
    bool input_is_file = !input_is_dir && file_exists(input);
    if (!input_is_dir && !input_is_file) return fail(2, "add-demo: path not found: " + wide_to_utf8(input));
    if (!input_is_dir && !ends_with_icase_w(input, L".prp"))
        return fail(2, "add-demo: expected a .prp file or a demo folder: " + wide_to_utf8(input));

    std::wstring src_prp;
    std::wstring src_meta, src_manifest;
    std::wstring folder_basename;
    std::wstring file_stem;
    if (input_is_dir) {
        std::wstring folder = strip_trailing_slashes(input);
        folder_basename = file_name(folder);
        if (file_exists(join_path(folder, L"replay.partial.prp")))
            return fail(2, "add-demo: partial replay (replay.partial.prp) is not accepted: " + wide_to_utf8(folder));
        std::wstring cand = join_path(folder, L"replay.prp");
        if (file_exists(cand)) {
            src_prp = cand;
            if (file_exists(join_path(folder, L"meta.json"))) src_meta = join_path(folder, L"meta.json");
            if (file_exists(join_path(folder, L"manifest.json"))) src_manifest = join_path(folder, L"manifest.json");
        } else {
            // Scan for .prp files (prefer <folder>.prp, then a single .prp).
            std::vector<std::wstring> prps, partials;
            WIN32_FIND_DATAW fd{};
            HANDLE h = FindFirstFileW(join_path(folder, L"*.prp").c_str(), &fd);
            if (h != INVALID_HANDLE_VALUE) {
                do {
                    if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) continue;
                    std::wstring n = fd.cFileName;
                    if (ends_with_icase_w(n, L".partial.prp")) partials.push_back(n);
                    else prps.push_back(n);
                } while (FindNextFileW(h, &fd));
                FindClose(h);
            }
            if (prps.empty() && !partials.empty())
                return fail(2, "add-demo: partial replay (" + wide_to_utf8(partials[0]) +
                                   ") is not accepted: " + wide_to_utf8(folder));
            if (prps.empty()) return fail(2, "add-demo: no .prp replay found in folder " + wide_to_utf8(folder));
            std::sort(prps.begin(), prps.end());
            std::wstring chosen;
            for (const auto& n : prps)
                if (iequals_w(n, folder_basename + L".prp")) chosen = n;
            if (chosen.empty() && prps.size() == 1) chosen = prps[0];
            if (chosen.empty()) return fail(2, "add-demo: several .prp files in folder; pass the replay file directly");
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
        if (ends_with_icase_w(fn, L".partial.prp") || lower_w(fn).find(L".partial.") != std::wstring::npos)
            return fail(2, "add-demo: partial replay files are not accepted: " + wide_to_utf8(fn));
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

    std::string data;
    if (!read_file(src_prp, data)) return fail(2, "add-demo: cannot read " + wide_to_utf8(src_prp));
    PrpHeader hdr{};
    std::string hdr_mid, herr;
    if (!parse_prp_header((const uint8_t*)data.data(), data.size(), hdr, hdr_mid, herr))
        return fail(2, "add-demo: invalid .prp header (" + herr + "): " + wide_to_utf8(src_prp));

    // Strict body validation: native reel (OpenWatch/read_reel) or terminated record stream.
    std::string rerr;
    bool reel_ok = validate_prp_reel_file(src_prp, rerr);
    StreamInfo rec;
    bool rec_ok = false;
    if (!reel_ok) {
        rec = parse_record_stream((const uint8_t*)data.data() + kPrpHeaderSize, data.size() - kPrpHeaderSize);
        rec_ok = rec.ok && rec.terminated;
        if (!rec_ok) {
            std::string detail = rec.error.empty() ? (rerr.empty() ? std::string("invalid body") : rerr) : rec.error;
            if (rec.ok && !rec.terminated) detail = "record stream is not terminated (truncated/partial)";
            return fail(2, "add-demo: invalid or truncated .prp (" + detail + "): " + wide_to_utf8(src_prp));
        }
    }

    JValue meta_j;
    bool meta_ok = !src_meta.empty() && read_json_file(src_meta, meta_j);
    JValue man_j;
    bool man_ok = !src_manifest.empty() && read_json_file(src_manifest, man_j);
    ManifestFacts mf;
    if (man_ok) mf = manifest_facts(man_j);
    // Also accept an embedded manifest inside meta.json.
    if (meta_ok) {
        ManifestFacts mm = manifest_facts(meta_j);
        if (mf.match_id.empty()) mf.match_id = mm.match_id;
        if (mf.generated.empty()) mf.generated = mm.generated;
        if (mf.duration_s <= 0.0) mf.duration_s = mm.duration_s;
    }

    // ---- match id: meta -> manifest -> PRP header instance_id -> filename -> deterministic
    std::string meta_mid;
    if (meta_ok) {
        if (const JValue* v = meta_j.get("match_id"); v && v->type == JValue::String) {
            std::string s = lower_s(v->s);
            if (is_match_id(s) && !is_zero_match_id(s)) meta_mid = s;
        }
    }
    std::string match_id;
    if (!meta_mid.empty()) match_id = meta_mid;
    else if (!mf.match_id.empty() && is_match_id(mf.match_id) && !is_zero_match_id(mf.match_id)) match_id = mf.match_id;
    else if (is_match_id(hdr_mid) && !is_zero_match_id(hdr_mid)) match_id = hdr_mid;
    else if (is_match_id(lower_s(wide_to_utf8(file_stem)))) match_id = lower_s(wide_to_utf8(file_stem));
    if (match_id.empty()) {
        if (!deterministic_match_id(data, match_id))
            return fail(1, "add-demo: cannot derive a local match id");
    }
    res.match_id = match_id;


    // ---- happened_at: override -> meta -> manifest generated -> file mtime
    std::wstring iso;
    if (!trim_w_local(opt.date).empty()) {
        std::string derr;
        if (!normalize_local_datetime_input(opt.date, iso, derr))
            return fail(2, "add-demo: invalid --date (" + derr + "); use YYYY-MM-DD or \"YYYY-MM-DD HH:MM\"");
    }
    if (iso.empty() && meta_ok) {
        std::wstring raw;
        if (const JValue* v = meta_j.get("happened_at"); v && v->type == JValue::String)
            raw = utf8_to_wide(v->s);
        if (raw.empty()) {
            if (const JValue* v = meta_j.get("date"); v && v->type == JValue::String) raw = utf8_to_wide(v->s);
        }
        if (!raw.empty()) {
            int64_t ep = 0;
            std::string derr;
            if (parse_datetime_to_epoch(raw, true, ep, derr)) iso = iso_utc_from_epoch(ep);
        }
    }
    if (iso.empty() && !mf.generated.empty()) {
        int64_t ep = 0;
        std::string derr;
        if (parse_datetime_to_epoch(mf.generated, true, ep, derr)) iso = iso_utc_from_epoch(ep);
    }
    if (iso.empty()) {
        int64_t mt = (int64_t)file_mtime_unix(src_prp);
        if (mt <= 0) mt = (int64_t)now_unix();
        iso = iso_utc_from_epoch(mt);
    }
    res.happened_at = iso;

    // ---- optional metadata fields
    double duration_s = 0.0;
    bool has_map = false, has_mode = false;
    long long map = 0, mode = 0;
    if (meta_ok) {
        if (const JValue* v = meta_j.get("duration_s")) {
            double d = v->dbl_or(0.0);
            if (d > 0.0) duration_s = d;
        }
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
    if (duration_s <= 0.0) {
        if (mf.duration_s > 0.0) duration_s = mf.duration_s;
        else if (rec_ok && rec.cumulative_time_s > 0.0) duration_s = rec.cumulative_time_s;
    }
    // Consolidated, bounds-safe header decoding (tagged qwords -> low 32-bit ID).
    PrpMapMode hdr_mm = decode_prp_map_mode((const uint8_t*)data.data(), data.size());
    if (!has_map && hdr_mm.has_map) {
        has_map = true;
        map = (long long)hdr_mm.map;
    }
    if (!has_mode && hdr_mm.has_mode) {
        has_mode = true;
        mode = (long long)hdr_mm.mode;
    }

    // ---- name default: override -> meta.name -> map - mode -> folder name -> filename stem -> Replay <id8>
    std::wstring name;
    if (!trim_w_local(opt.name).empty()) name = trim_w_local(opt.name);
    if (name.empty() && meta_ok) {
        if (const JValue* v = meta_j.get("name"); v && v->type == JValue::String) {
            std::wstring mn = trim_w_local(utf8_to_wide(v->s));
            // Ignore old auto-generated names so new imports get the map-mode default.
            if (!mn.empty() && mn != utf8_to_wide(default_replay_name(match_id))) name = mn;
        }
    }
    if (name.empty() && has_map && has_mode) {
        const std::wstring mm = map_mode_default_display_name((uint32_t)map, (uint32_t)mode);
        if (!mm.empty()) name = mm;
    }
    if (name.empty() && input_is_dir && !folder_basename.empty()) name = folder_basename;
    if (name.empty()) {
        std::wstring stem = file_stem;
        if (!stem.empty() && !iequals_w(stem, L"replay")) name = stem;
    }
    if (name.empty()) name = utf8_to_wide(default_replay_name(match_id));
    res.display_name = name;

    // ---- destination folder "<out>\<match-id>\"
    ensure_dir(out_dir);
    migrate_replay_library(out_dir, nullptr, nullptr);
    std::wstring folder = replay_demo_folder(out_dir, match_id);
    std::wstring dst_prp = replay_prp_path(out_dir, match_id, false);
    std::wstring meta_path = replay_meta_path(out_dir, match_id, false);
    res.folder = folder;
    res.prp_path = dst_prp;
    res.meta_path = meta_path;
    res.library_rel = utf8_to_wide(match_id) + L"\\replay.prp";

    std::string new_sha = sha256_hex(data);
    bool existed = file_exists(dst_prp);
    if (existed) {
        std::string old;
        bool same = read_file(dst_prp, old) && old.size() == data.size() && sha256_hex(old) == new_sha;
        if (!same) {
            res.duplicate = true;
            res.duplicate_identical = false;
            return fail(2, "add-demo: a different replay with match id " + match_id +
                               " already exists in the library; nothing was overwritten (delete the library copy first)");
        }
        res.duplicate = true;
        res.duplicate_identical = true;
        // Identical content: keep existing files and metadata (apply explicit overrides only).
        ReplayMeta existing;
        ExportFile ef;
        std::string eerr;
        bool had_meta = file_exists(meta_path);
        if (export_from_rel_path(out_dir, res.library_rel, ef, &eerr) && load_replay_meta(out_dir, ef, existing, true)) {
            bool changed = false;
            if (!trim_w_local(opt.name).empty() && existing.display_name != trim_w_local(opt.name)) {
                existing.display_name = trim_w_local(opt.name);
                changed = true;
            }
            if (!trim_w_local(opt.date).empty() && existing.happened_at != iso) {
                existing.happened_at = iso;
                int64_t ep = 0;
                std::string perr;
                if (parse_datetime_to_epoch(iso, false, ep, perr)) existing.happened_epoch = ep;
                changed = true;
            }
            if (!had_meta) {
                existing.source = "manual";
                changed = true;
            }
            if (changed) {
                existing.updated_utc = now_iso();
                std::string serr;
                if (!save_replay_meta(existing, &serr)) return fail(1, "add-demo: " + serr);
                res.updated_meta = true;
            }
            res.display_name = existing.display_name;
            res.happened_at = existing.happened_at;
        }
        res.ok = true;
        res.exit_code = 0;
    } else {
        // New demo: write replay.prp + optional manifest.json + meta.json atomically.
        if (!ensure_dir(folder)) return fail(1, "add-demo: cannot create library folder " + wide_to_utf8(folder));
        std::string werr;
        if (!write_file_atomic(dst_prp, data.data(), data.size(), &werr))
            return fail(1, "add-demo: cannot copy replay: " + werr);
        if (!src_manifest.empty() && file_exists(src_manifest)) {
            std::string mraw;
            if (read_file(src_manifest, mraw) && !mraw.empty()) {
                std::string merr;
                write_file_atomic(join_path(folder, L"manifest.json"), mraw.data(), mraw.size(), &merr);
            }
        }
        // Complete demo replaces any stale partial representation in this folder.
        for (const wchar_t* sn : {L"replay.partial.prp", L"meta.partial.json", L"manifest.partial.json"}) {
            std::wstring sp = join_path(folder, sn);
            if (file_exists(sp)) DeleteFileW(sp.c_str());
        }
        ReplayMeta m;
        m.match_id = match_id;
        m.prp_path = dst_prp;
        m.manifest_path = join_path(folder, L"manifest.json");
        m.meta_path = meta_path;
        m.display_name = name;
        m.happened_at = iso;
        int64_t ep = 0;
        std::string perr;
        if (parse_datetime_to_epoch(iso, false, ep, perr)) m.happened_epoch = ep;
        m.source = "manual";
        m.duration_s = duration_s;
        m.has_map = has_map;
        m.map = map;
        m.has_mode = has_mode;
        m.mode = mode;
        m.updated_utc = now_iso();
        m.partial = false;
        m.has_meta_file = true;
        m.size = data.size();
        m.mtime = file_mtime_unix(dst_prp);
        std::string serr;
        if (!save_replay_meta(m, &serr)) return fail(1, "add-demo: " + serr);
        res.ok = true;
        res.exit_code = 0;
    }

    if (opt.import_to_offline) {
        res.import_requested = true;
        std::wstring state = opt.state_dir.empty() ? runtime_paths(base).state_dir : opt.state_dir;
        AddOfflineResult ar =
            add_to_offline_store(base, cfg, state, dst_prp, match_id, opt.account, opt.allow_running, false);
        res.imported = ar.ok;
        res.import_skipped = ar.already;
        if (ar.ok) {
            res.import_message = ar.already ? "already in Offline Game" : "added to Offline Game";
        } else {
            res.import_error = ar.error.empty() ? std::string("native import failed") : ar.error;
        }
    }
    return res;
}

LegacyAdoptResult adopt_legacy_demo_imports(const std::wstring& base, const Config& cfg, const std::wstring& lib_dir) {
    LegacyAdoptResult res;
    // Legacy overlay library lived in <Documents>\demos (imported/, root, custom
    // folders). Skip downloaded/ (auto-mirrored ReplayArchive copies) and
    // exported/ (duplicate copies) so consolidation does not resurrect duplicates.
    // Only resolve the sibling Documents\demos for the standard
    // <Documents>\Overwatch\<home> layout; custom home roots never scan elsewhere.
    namespace fs = std::filesystem;
    const fs::path base_path(base);
    const fs::path parent = base_path.parent_path();
    if (lower_w(parent.filename().wstring()) != L"overwatch") return res;
    const fs::path docs_path = parent.parent_path();
    if (docs_path.empty()) return res;
    const fs::path demos_path = docs_path / L"demos";
    if (!dir_exists(demos_path.wstring())) return res;
    res.legacy_dir = demos_path.wstring();
    res.dir_present = true;
    std::vector<std::wstring> files;
    std::error_code ec;
    for (fs::recursive_directory_iterator it(demos_path, fs::directory_options::skip_permission_denied, ec),
         end; !ec && it != end; it.increment(ec)) {
        std::error_code fec;
        if (!it->is_regular_file(fec)) continue;
        const std::wstring p = it->path().wstring();
        const std::wstring fn = it->path().filename().wstring();
        if (!ends_with_icase_w(fn, L".prp")) continue;
        if (lower_w(fn).find(L".partial") != std::wstring::npos) continue;
        std::error_code rec;
        const fs::path rel = fs::relative(it->path(), demos_path, rec);
        if (!rec && !rel.empty()) {
            const std::wstring top = lower_w(rel.begin()->wstring());
            if (top == L"downloaded" || top == L"exported") continue;
        }
        files.push_back(p);
    }
    std::sort(files.begin(), files.end(), [](const std::wstring& a, const std::wstring& b) {
        return lower_w(a) < lower_w(b);
    });
    for (const auto& p : files) {
        ++res.scanned;
        AddDemoOptions opt;  // defaults: name/date derived from file + .prp header
        AddDemoResult r = add_demo_to_library(lib_dir, p, opt, base, cfg);
        if (r.ok && r.duplicate_identical) {
            ++res.existed;
        } else if (r.ok) {
            ++res.imported;
            res.imported_paths.push_back(r.prp_path);
        } else {
            ++res.skipped;
            if (res.error.empty()) res.error = r.error.empty() ? std::string("skipped") : r.error;
        }
    }
    return res;
}

// ===========================================================================
// Export Bundle
// ===========================================================================
std::wstring sanitize_bundle_name(const std::wstring& name, const std::string& match_id) {
    std::wstring s = trim_w_local(name);
    if (s.empty()) s = utf8_to_wide(default_replay_name(match_id));
    std::wstring out;
    for (wchar_t c : s) {
        if (c < 32 || c == L'<' || c == L'>' || c == L':' || c == L'"' || c == L'/' || c == L'\\' || c == L'|' ||
            c == L'?' || c == L'*')
            out.push_back(L'_');
        else
            out.push_back(c);
    }
    // Windows disallows trailing dots/spaces.
    while (!out.empty() && (out.back() == L' ' || out.back() == L'.')) out.pop_back();
    static const wchar_t* kReserved[] = {L"CON", L"PRN", L"AUX", L"NUL", L"COM1", L"COM2", L"COM3", L"COM4",
                                         L"COM5", L"COM6", L"COM7", L"COM8", L"COM9", L"LPT1", L"LPT2", L"LPT3",
                                         L"LPT4", L"LPT5", L"LPT6", L"LPT7", L"LPT8", L"LPT9"};
    for (const wchar_t* r : kReserved)
        if (iequals_w(out, r)) out += L"_";
    if (out.size() > 120) out.resize(120);
    while (!out.empty() && (out.back() == L' ' || out.back() == L'.')) out.pop_back();
    if (out.empty()) out = L"Replay";
    return out;
}

namespace {

// Find a destination entry case-insensitively (also catches Windows case-folded names).
bool find_dest_entry_ci(const std::wstring& dest_root, const std::wstring& name, std::wstring& actual_path, bool& is_dir,
                        bool& case_diff) {
    actual_path.clear();
    is_dir = false;
    case_diff = false;
    if (name.empty() || !dir_exists(dest_root)) return false;
    WIN32_FIND_DATAW fd{};
    HANDLE h = FindFirstFileW(join_path(dest_root, L"*").c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) return false;
    bool found = false;
    do {
        std::wstring fn = fd.cFileName;
        if (fn == L"." || fn == L"..") continue;
        if (iequals_w(fn, name)) {
            actual_path = join_path(dest_root, fn);
            is_dir = (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0;
            case_diff = (fn != name);
            found = true;
            break;
        }
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    return found;
}

std::wstring export_make_unique_name(const std::wstring& dest_root, const std::wstring& base_safe,
                                     const std::map<std::wstring, std::pair<std::wstring, std::wstring>>* reserved) {
    auto taken = [&](const std::wstring& nm) {
        std::wstring low = lower_w(nm);
        if (reserved && reserved->count(low)) return true;
        std::wstring ap;
        bool isd = false, cd = false;
        return find_dest_entry_ci(dest_root, nm, ap, isd, cd);
    };
    if (!taken(base_safe)) return base_safe;
    for (int n = 2; n < 10000; ++n) {
        std::wstring suffix = L" (" + std::to_wstring(n) + L")";
        size_t maxBase = 120 > suffix.size() ? 120 - suffix.size() : 1;
        std::wstring stem = base_safe;
        if (stem.size() > maxBase) stem.resize(maxBase);
        while (!stem.empty() && (stem.back() == L' ' || stem.back() == L'.')) stem.pop_back();
        if (stem.empty()) stem = L"Replay";
        std::wstring cand = stem + suffix;
        if (!taken(cand)) return cand;
    }
    return base_safe + L" (copy)";
}

struct ExportPlan {
    ExportFile ef;
    ReplayMeta meta;
    std::wstring base_safe;
    std::wstring final_safe;
    std::wstring requested_dir;
    bool collision = false;
    std::wstring collided_with;
    std::string collision_reason;
    bool invalid = false;
    std::string error;
};

using ExportReservedMap = std::map<std::wstring, std::pair<std::wstring, std::wstring>>;

ExportPlan export_make_plan(const std::wstring& lib_dir, const ExportFile& e, const std::wstring& dest_root,
                            ExportCollisionPolicy policy, ExportReservedMap* reserved) {
    ExportPlan p;
    p.ef = e;
    if (dest_root.empty()) {
        p.invalid = true;
        p.error = "destination folder is empty";
        return p;
    }
    if (e.partial) {
        p.invalid = true;
        p.error = "cannot export a partial replay as a bundle (complete it first)";
        return p;
    }
    if (!file_exists(e.full_path)) {
        p.invalid = true;
        p.error = "replay file not found: " + wide_to_utf8(e.full_path);
        return p;
    }
    std::string lerr;
    if (!load_replay_meta(lib_dir, e, p.meta, false, &lerr)) {
        p.invalid = true;
        p.error = "cannot load metadata: " + lerr;
        return p;
    }
    if (p.meta.meta_invalid || p.meta.meta_unreadable) {
        p.invalid = true;
        p.error = std::string("cannot export: ") + (p.meta.meta_unreadable ? "meta.json is unreadable" : "meta.json is malformed") +
                  "; original preserved — repair metadata first";
        return p;
    }
    p.base_safe = sanitize_bundle_name(p.meta.display_name, p.meta.match_id);
    p.requested_dir = join_path(dest_root, p.base_safe);
    // Existing destination folder/file (case-insensitive).
    std::wstring ex_path;
    bool ex_dir = false, ex_cd = false;
    if (find_dest_entry_ci(dest_root, p.base_safe, ex_path, ex_dir, ex_cd)) {
        p.collision = true;
        p.collided_with = ex_path;
        p.collision_reason = ex_cd ? "case-insensitive" : (ex_dir ? "existing-folder" : "existing-file");
    }
    // Within-batch / sanitized-identical collision against already-reserved names.
    if (reserved) {
        auto it = reserved->find(lower_w(p.base_safe));
        if (it != reserved->end()) {
            p.collision = true;
            if (p.collided_with.empty()) p.collided_with = it->second.second;
            const std::wstring& other_raw = it->second.first;
            if (p.collision_reason.empty())
                p.collision_reason = (other_raw != p.meta.display_name) ? "sanitized-identical" : "within-batch";
        }
    }
    p.final_safe = p.base_safe;
    if (p.collision && policy == ExportCollisionPolicy::KeepBoth) {
        p.final_safe = export_make_unique_name(dest_root, p.base_safe, reserved);
    }
    if (reserved) {
        std::wstring final_low = lower_w(p.final_safe);
        if (!reserved->count(final_low)) reserved->emplace(final_low, std::make_pair(p.meta.display_name, join_path(dest_root, p.final_safe)));
    }
    return p;
}

ExportBundleResult export_result_from_plan(const ExportPlan& p, const std::wstring& dest_root,
                                           ExportCollisionPolicy policy, bool preflight_only) {
    ExportBundleResult res;
    if (p.invalid) {
        res.ok = false;
        res.exit_code = 1;
        res.error = p.error;
        res.outcome = "error";
        return res;
    }
    res.display_name = p.meta.display_name;
    res.destination_root = dest_root;
    res.requested_bundle_dir = p.requested_dir;
    res.collision = p.collision;
    res.collided_with = p.collided_with;
    res.collision_reason = p.collision_reason;
    if (preflight_only) {
        res.ok = true;
        res.exit_code = p.collision && policy == ExportCollisionPolicy::Cancel ? 4 : 0;
        res.sanitized_name = p.base_safe;
        res.bundle_dir = p.requested_dir;
        res.prp_path = join_path(p.requested_dir, p.base_safe + L".prp");
        res.meta_path = join_path(p.requested_dir, L"meta.json");
        res.outcome = p.collision ? (policy == ExportCollisionPolicy::Cancel ? "cancelled"
                                                                             : (policy == ExportCollisionPolicy::Replace ? "replaced" : "keep-both"))
                                  : "success";
        res.kept_both = p.collision && policy == ExportCollisionPolicy::KeepBoth;
        res.replaced = p.collision && policy == ExportCollisionPolicy::Replace;
        res.cancelled = p.collision && policy == ExportCollisionPolicy::Cancel;
        if (res.cancelled) {
            res.ok = false;
            res.error = "export cancelled: destination already exists: " + wide_to_utf8(p.collided_with.empty() ? p.requested_dir : p.collided_with);
        }
        return res;
    }
    res.sanitized_name = p.final_safe;
    res.bundle_dir = join_path(dest_root, p.final_safe);
    res.prp_path = join_path(res.bundle_dir, p.final_safe + L".prp");
    res.meta_path = join_path(res.bundle_dir, L"meta.json");
    return res;
}

std::wstring export_unique_temp_path(const std::wstring& dest_root, const wchar_t* prefix, bool want_dir) {
    static volatile LONG seq = 0;
    for (int i = 0; i < 10000; ++i) {
        LONG n = InterlockedIncrement(&seq);
        std::wstring name = std::wstring(prefix) + L"-" + std::to_wstring((unsigned long)GetCurrentProcessId()) + L"-" +
                            std::to_wstring((long)n);
        std::wstring path = join_path(dest_root, name);
        bool exists = want_dir ? dir_exists(path) : (file_exists(path) || dir_exists(path));
        if (!exists) return path;
    }
    return join_path(dest_root, std::wstring(prefix) + L"-fallback");
}

bool export_commit_plan(const ExportPlan& plan, const std::wstring& dest_root, const ExportBundleOptions& opt,
                        ExportBundleResult& res) {
    if (plan.invalid) {
        res = export_result_from_plan(plan, dest_root, opt.policy, false);
        return false;
    }
    if (plan.collision && opt.policy == ExportCollisionPolicy::Cancel) {
        res = export_result_from_plan(plan, dest_root, opt.policy, true);
        res.exit_code = 4;
        res.ok = false;
        res.cancelled = true;
        res.outcome = "cancelled";
        res.error = "export cancelled: destination already exists: " +
                    wide_to_utf8(plan.collided_with.empty() ? plan.requested_dir : plan.collided_with) +
                    " (use --on-collision keep-both|replace or --replace to overwrite)";
        return false;
    }
    if (!ensure_dir(dest_root)) {
        res = export_result_from_plan(plan, dest_root, opt.policy, false);
        res.ok = false;
        res.exit_code = 1;
        res.outcome = "error";
        res.error = "cannot create destination folder: " + wide_to_utf8(dest_root);
        return false;
    }
    // KeepBoth race guard / final resolution: if the desired name appeared since planning, pick a new unique name.
    ExportPlan p = plan;
    if (opt.policy == ExportCollisionPolicy::KeepBoth) {
        std::wstring ap;
        bool isd = false, cd = false;
        if (find_dest_entry_ci(dest_root, p.final_safe, ap, isd, cd)) {
            p.collision = true;
            if (p.collided_with.empty()) p.collided_with = ap;
            if (p.collision_reason.empty()) p.collision_reason = cd ? "case-insensitive" : (isd ? "existing-folder" : "existing-file");
            p.final_safe = export_make_unique_name(dest_root, p.base_safe, nullptr);
        }
    }
    res = export_result_from_plan(p, dest_root, opt.policy, false);
    std::wstring final_dir = res.bundle_dir;
    std::wstring final_prp = res.prp_path;
    std::wstring final_meta = res.meta_path;

    std::string data;
    if (!read_file(p.ef.full_path, data)) {
        res.ok = false;
        res.exit_code = 1;
        res.outcome = "error";
        res.error = "cannot read replay: " + wide_to_utf8(p.ef.full_path);
        return false;
    }
    std::string src_hash = sha256_hex(data);

    std::wstring stage_dir = export_unique_temp_path(dest_root, L".iris-export-stage", true);
    if (!CreateDirectoryW(stage_dir.c_str(), nullptr)) {
        DWORD e = GetLastError();
        res.ok = false;
        res.exit_code = 1;
        res.outcome = "error";
        res.error = "cannot create staging folder " + wide_to_utf8(stage_dir) + " (error " + std::to_string(e) + ")";
        return false;
    }
    auto cleanup_stage = [&]() {
        if (dir_exists(stage_dir)) remove_tree(stage_dir);
    };
    auto fail_stage = [&](const std::string& msg) {
        cleanup_stage();
        res.ok = false;
        res.exit_code = 1;
        res.outcome = "error";
        res.error = msg;
        return false;
    };

    std::wstring stage_prp = join_path(stage_dir, p.final_safe + L".prp");
    std::wstring stage_meta = join_path(stage_dir, L"meta.json");
    std::string werr;
    if (!write_file_atomic(stage_prp, data.data(), data.size(), &werr))
        return fail_stage("cannot write staged replay: " + werr);
    ReplayMeta bm = p.meta;
    bm.meta_path = stage_meta;
    bm.prp_path = final_prp;
    bm.manifest_path.clear();
    bm.live_origin = LiveOrigin{};
    bm.partial = false;
    bm.updated_utc = now_iso();
    std::string serr;
    if (!save_replay_meta(bm, &serr)) return fail_stage("cannot write staged meta: " + serr);

    if (opt.simulate_stage_failure) return fail_stage("simulated staging failure (test hook)");

    // Validate staged pair: sizes, hashes, metadata parse/identity.
    std::string staged_prp;
    if (!read_file(stage_prp, staged_prp) || staged_prp.size() != data.size() ||
        sha256_hex(staged_prp) != src_hash)
        return fail_stage("staged bundle validation failed: replay copy size/hash mismatch");
    std::string staged_meta_raw;
    JValue staged_meta;
    std::string perr;
    if (!read_file(stage_meta, staged_meta_raw) || !json_parse(strip_bom_copy(staged_meta_raw), staged_meta, perr) ||
        staged_meta.type != JValue::Object)
        return fail_stage("staged bundle validation failed: meta.json is missing or invalid");
    if (const JValue* mid = staged_meta.get("match_id"); mid && mid->type == JValue::String && !p.meta.match_id.empty() &&
                                                          mid->s != p.meta.match_id)
        return fail_stage("staged bundle validation failed: meta match_id mismatch");
    if (const JValue* nm = staged_meta.get("name"); nm && nm->type == JValue::String &&
                                                     nm->s != wide_to_utf8(p.meta.display_name))
        return fail_stage("staged bundle validation failed: meta name mismatch");

    // Commit the staged directory as a pair.
    std::wstring ex_path;
    bool ex_dir = false, ex_cd = false;
    bool exists_now = find_dest_entry_ci(dest_root, p.final_safe, ex_path, ex_dir, ex_cd);
    if (!exists_now) {
        if (!MoveFileExW(stage_dir.c_str(), final_dir.c_str(), MOVEFILE_WRITE_THROUGH)) {
            DWORD e = GetLastError();
            return fail_stage("cannot commit bundle folder (error " + std::to_string(e) + "); nothing was written");
        }
        res.ok = true;
        res.exit_code = 0;
        res.error.clear();
        res.replaced = false;
        res.kept_both = p.collision;
        if (p.collision) {
            res.outcome = "keep-both";
        } else {
            res.outcome = "success";
        }
        res.bundle_dir = final_dir;
        res.prp_path = final_prp;
        res.meta_path = final_meta;
        return true;
    }
    if (opt.policy != ExportCollisionPolicy::Replace) {
        if (opt.policy == ExportCollisionPolicy::Cancel) {
            cleanup_stage();
            res.ok = false;
            res.exit_code = 4;
            res.cancelled = true;
            res.outcome = "cancelled";
            res.error = "export cancelled: destination appeared during export: " + wide_to_utf8(ex_path);
            return false;
        }
        return fail_stage("destination appeared during export; nothing was overwritten: " + wide_to_utf8(ex_path));
    }
    // Replace: move existing bundle to backup, move staged bundle into place, then delete backup.
    std::wstring backup = export_unique_temp_path(dest_root, L".iris-export-old", !ex_dir);
    if (!MoveFileExW(ex_path.c_str(), backup.c_str(), MOVEFILE_WRITE_THROUGH)) {
        DWORD e = GetLastError();
        return fail_stage("cannot move existing bundle aside (error " + std::to_string(e) + "); prior bundle untouched");
    }
    if (!MoveFileExW(stage_dir.c_str(), final_dir.c_str(), MOVEFILE_WRITE_THROUGH)) {
        DWORD e = GetLastError();
        bool rolled = MoveFileExW(backup.c_str(), ex_path.c_str(), MOVEFILE_WRITE_THROUGH) != 0;
        cleanup_stage();
        res.ok = false;
        res.exit_code = 1;
        res.outcome = "error";
        res.error = "cannot commit replacement bundle (error " + std::to_string(e) + "); prior bundle " +
                    (rolled ? "restored" : ("preserved at " + wide_to_utf8(backup)));
        return false;
    }
    if (ex_dir) remove_tree(backup);
    else DeleteFileW(backup.c_str());
    res.ok = true;
    res.exit_code = 0;
    res.error.clear();
    res.outcome = "replaced";
    res.replaced = true;
    res.kept_both = false;
    res.collision = true;
    res.bundle_dir = final_dir;
    res.prp_path = final_prp;
    res.meta_path = final_meta;
    return true;
}

}  // namespace

ExportBundleResult preflight_export_bundle(const std::wstring& lib_dir, const ExportFile& e,
                                           const std::wstring& dest_root) {
    ExportPlan p = export_make_plan(lib_dir, e, dest_root, ExportCollisionPolicy::KeepBoth, nullptr);
    return export_result_from_plan(p, dest_root, ExportCollisionPolicy::KeepBoth, true);
}

ExportBundleResult export_replay_bundle_ex(const std::wstring& lib_dir, const ExportFile& e,
                                           const std::wstring& dest_root, const ExportBundleOptions& opt) {
    ExportPlan p = export_make_plan(lib_dir, e, dest_root, opt.policy, nullptr);
    ExportBundleResult res;
    export_commit_plan(p, dest_root, opt, res);
    return res;
}

ExportBundleResult export_replay_bundle(const std::wstring& lib_dir, const ExportFile& e,
                                        const std::wstring& dest_root, ExportCollisionPolicy policy) {
    ExportBundleOptions opt;
    opt.policy = policy;
    return export_replay_bundle_ex(lib_dir, e, dest_root, opt);
}

std::vector<ExportBundleResult> export_replay_bundles(const std::wstring& lib_dir,
                                                      const std::vector<ExportFile>& entries,
                                                      const std::wstring& dest_root,
                                                      const ExportBundleOptions& opt) {
    std::vector<ExportPlan> plans;
    plans.reserve(entries.size());
    ExportReservedMap reserved;
    for (const auto& e : entries) plans.push_back(export_make_plan(lib_dir, e, dest_root, opt.policy, &reserved));
    std::vector<ExportBundleResult> out;
    out.reserve(plans.size());
    for (const auto& p : plans) {
        ExportBundleResult r;
        export_commit_plan(p, dest_root, opt, r);
        out.push_back(std::move(r));
    }
    return out;
}

// ===========================================================================
// Offline OpenWatch store
// ===========================================================================
namespace {

// Validates that an index entry points at a usable store copy: random 32hex.prp
// file name, existing non-empty file, size matching entry "bytes" if present.
bool offline_entry_file_healthy(const std::wstring& replays_dir, const JValue& e) {
    if (e.type != JValue::Object) return false;
    const JValue* f = e.get("file");
    if (!f || f->type != JValue::String || !is_random_store_name(f->s)) return false;
    std::wstring path = join_path(replays_dir, utf8_to_wide(f->s));
    WIN32_FILE_ATTRIBUTE_DATA fad{};
    if (!GetFileAttributesExW(path.c_str(), GetFileExInfoStandard, &fad)) return false;
    if (fad.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) return false;
    ULARGE_INTEGER sz{};
    sz.LowPart = fad.nFileSizeLow;
    sz.HighPart = fad.nFileSizeHigh;
    if (sz.QuadPart == 0) return false;
    if (const JValue* b = e.get("bytes")) {
        uint64_t want = 0;
        if (!u64_of(b, want)) return false;
        if (want == 0 || want != sz.QuadPart) return false;
    }
    return true;
}

std::string offline_json_string(const JValue& e, const char* key) {
    const JValue* v = e.get(key);
    if (v && v->type == JValue::String) return v->s;
    return std::string();
}

int offline_json_int(const JValue& e, const char* key, int fallback = 0) {
    const JValue* v = e.get(key);
    if (!v) return fallback;
    if (v->type == JValue::Int) return (int)v->i;
    if (v->type == JValue::UInt) return (int)v->u;
    return fallback;
}

OfflineStoreInventory read_store_inventory(const std::wstring& state_dir) {
    OfflineStoreInventory inv;
    std::wstring replays_dir = join_path(join_path(state_dir, L"local"), L"replays");
    inv.index_path = join_path(replays_dir, L"index.json");
    inv.index_exists = file_exists(inv.index_path);
    if (!inv.index_exists) return inv;
    std::string raw;
    if (!read_file(inv.index_path, raw)) {
        inv.error = "cannot read " + wide_to_utf8(inv.index_path);
        return inv;
    }
    raw = strip_bom_copy(raw);
    JValue j;
    std::string perr;
    if (!json_parse(raw, j, perr) || j.type != JValue::Object) {
        inv.error = "index.json is not valid JSON" + (perr.empty() ? std::string() : ": " + perr);
        return inv;
    }
    const JValue* replays = j.get("replays");
    if (!replays || replays->type != JValue::Array) {
        inv.error = "index.json 'replays' is not a list";
        return inv;
    }
    inv.index_parsed = true;
    inv.total_entries = replays->arr.size();
    for (const auto& e : replays->arr) {
        if (e.type != JValue::Object) continue;
        std::string mid;
        if (!entry_match_id(e, mid)) continue;
        OfflineStoreEntry ent;
        ent.match_id = mid;
        ent.file = offline_json_string(e, "file");
        if (const JValue* b = e.get("bytes")) u64_of(b, ent.bytes);
        ent.healthy = offline_entry_file_healthy(replays_dir, e);
        ent.start = offline_json_string(e, "start");
        ent.end = offline_json_string(e, "end");
        if (!ent.start.empty()) parse_datetime_to_epoch(utf8_to_wide(ent.start), true, ent.start_epoch, perr);
        if (!ent.end.empty()) parse_datetime_to_epoch(utf8_to_wide(ent.end), true, ent.end_epoch, perr);
        if (const JValue* s = e.get("seconds")) ent.seconds = s->dbl_or(0.0);
        if (const JValue* m = e.get("map")) u64_of(m, ent.map);
        if (const JValue* m = e.get("mode")) u64_of(m, ent.mode);
        ent.winner = offline_json_int(e, "winner", 0);
        ent.training = ent.mode == 0x0230000000000018ull || ent.mode == 0x0230000000000019ull;
        if (const JValue* players = e.get("players"); players && players->type == JValue::Array) {
            for (const auto& pv : players->arr) {
                if (pv.type != JValue::Object) continue;
                StorePlayerInfo pi;
                if (const JValue* a = pv.get("account")) u64_of(a, pi.account);
                if (const JValue* b = pv.get("bot"); b && b->type == JValue::Bool) pi.bot = b->b;
                ent.players.push_back(pi);
            }
        }
        if (const JValue* pins = e.get("pinned_by"); pins && pins->type == JValue::Array) {
            for (const auto& pv : pins->arr) {
                uint64_t id = 0;
                if (u64_of(&pv, id)) ent.pinned_by.push_back(id);
            }
        }
        inv.entries.push_back(std::move(ent));
    }
    return inv;
}

bool offline_index_ids(const std::wstring& state_dir, std::set<std::string>& all_ids, std::set<std::string>& healthy_ids,
                       bool* index_ok) {
    all_ids.clear();
    healthy_ids.clear();
    OfflineStoreInventory inv = read_store_inventory(state_dir);
    if (index_ok) *index_ok = !inv.index_exists || inv.index_parsed;
    bool ok = inv.index_exists && inv.index_parsed;
    if (!ok) return false;
    for (const auto& e : inv.entries) {
        all_ids.insert(e.match_id);
        if (e.healthy) healthy_ids.insert(e.match_id);
    }
    return true;
}

}  // namespace

OfflineStoreInventory read_offline_store(const std::wstring& state_dir) {
    return read_store_inventory(state_dir);
}

uint64_t account_id_from_name(const std::wstring& account_name) {
    std::string s = wide_to_utf8(account_name);
    size_t a = 0, b = s.size();
    auto ws = [](char c) { return c == ' ' || c == '\t' || c == '\r' || c == '\n'; };
    while (a < b && ws(s[a])) ++a;
    while (b > a && ws(s[b - 1])) --b;
    if (a == b) return 0;
    return openwatch_account_id(s.substr(a, b - a));
}

CareerVisibility compute_career_visibility(const OfflineStoreEntry& entry,
                                           const std::vector<OfflineStoreEntry>& all_entries,
                                           uint64_t account_id) {
    CareerVisibility cv;
    cv.training = entry.training;
    auto has_account = [&](const OfflineStoreEntry& e) {
        if (account_id == 0) return false;
        for (const auto& p : e.players)
            if (!p.bot && p.account == account_id) return true;
        return false;
    };
    cv.pinned = account_id != 0 &&
                std::find(entry.pinned_by.begin(), entry.pinned_by.end(), account_id) != entry.pinned_by.end();
    cv.linked = has_account(entry);
    if (!entry.healthy) {
        cv.reason = "store copy is missing or damaged";
        return cv;
    }
    if (cv.pinned) {
        cv.visible = true;
        return cv;
    }
    if (entry.training) {
        cv.reason = "training mode is not listed in Career";
        return cv;
    }
    if (account_id == 0) {
        cv.reason = "no account configured";
        return cv;
    }
    if (!cv.linked) {
        cv.reason = "not linked to this account";
        return cv;
    }
    // Newest 10 linked non-training healthy entries by end desc (file asc tiebreak),
    // matching OpenWatch Store.Recent. Pinned entries were returned above.
    int before = 0;
    for (const auto& e : all_entries) {
        if (!e.healthy || e.training) continue;
        if (!has_account(e)) continue;
        if (e.end_epoch > entry.end_epoch || (e.end_epoch == entry.end_epoch && e.file < entry.file)) ++before;
    }
    cv.recent_rank = before + 1;
    if (cv.recent_rank <= 10) {
        cv.visible = true;
        cv.in_top10 = true;
    } else {
        cv.reason = "older than the 10 newest matches for this account";
    }
    return cv;
}

bool offline_store_matches(const std::wstring& state_dir, std::set<std::string>& out, bool* index_ok) {
    out.clear();
    std::set<std::string> all_ids, healthy_ids;
    bool ok = offline_index_ids(state_dir, all_ids, healthy_ids, index_ok);
    if (ok) out = std::move(healthy_ids);
    return !out.empty();
}

bool offline_store_contains(const std::wstring& state_dir, const std::string& match_id) {
    std::set<std::string> set;
    offline_store_matches(state_dir, set, nullptr);
    return set.count(lower_s(match_id)) != 0;
}

bool offline_store_index_contains(const std::wstring& state_dir, const std::string& match_id) {
    std::set<std::string> all_ids, healthy_ids;
    if (!offline_index_ids(state_dir, all_ids, healthy_ids, nullptr)) return false;
    return all_ids.count(lower_s(match_id)) != 0;
}

RemoveOfflineResult remove_from_offline_store(const std::wstring& state_dir, const std::string& match_arg,
                                              bool allow_running) {
    RemoveOfflineResult res;
    std::string match = lower_s(wide_to_utf8(trim_w_local(utf8_to_wide(match_arg))));
    if (!is_match_id(match)) {
        res.exit_code = 2;
        res.error = "invalid match id (expected 16hex-16hex): " + match_arg;
        return res;
    }
    std::wstring replays_dir = join_path(join_path(state_dir, L"local"), L"replays");
    std::wstring index_path = join_path(replays_dir, L"index.json");
    std::wstring admin_file = join_path(join_path(state_dir, L"local"), L"admin.json");
    res.index_path = index_path;
    if (!file_exists(index_path)) {
        res.exit_code = 2;
        res.error = "offline store index not found: " + wide_to_utf8(index_path);
        return res;
    }
    if (file_exists(admin_file) && !allow_running) {
        res.exit_code = 3;
        res.error = "an OpenWatch server appears to be running (local\\admin.json exists); stop it first (pass "
                    "--allow-running only if you know it is stale)";
        return res;
    }
    std::string orig_raw;
    if (!read_file(index_path, orig_raw)) {
        res.exit_code = 1;
        res.error = "cannot read " + wide_to_utf8(index_path);
        return res;
    }
    JValue ix;
    std::string perr;
    if (!json_parse(strip_bom_copy(orig_raw), ix, perr) || ix.type != JValue::Object) {
        res.exit_code = 2;
        res.error = "index.json is not valid JSON: " + perr;
        return res;
    }
    JValue* replays = ix.get("replays");
    if (!replays || replays->type != JValue::Array) {
        res.exit_code = 2;
        res.error = "index.json 'replays' is not a list";
        return res;
    }
    std::vector<std::string> removed_files;
    JValue kept = JValue::make_array();
    int removed = 0;
    for (const auto& e : replays->arr) {
        std::string mid;
        if (entry_match_id(e, mid) && mid == match) {
            ++removed;
            if (e.type == JValue::Object) {
                const JValue* f = e.get("file");
                if (f && f->type == JValue::String && is_random_store_name(f->s)) removed_files.push_back(f->s);
            }
            continue;
        }
        kept.arr.push_back(e);
    }
    if (removed == 0) {
        res.exit_code = 2;
        res.found = false;
        res.error = "match " + match + " is not in the offline game store";
        return res;
    }
    res.found = true;
    ix.set("replays", std::move(kept));
    std::string werr;
    if (!write_index_atomic_lib(replays_dir, index_path, ix, orig_raw, true, werr)) {
        res.exit_code = 1;
        res.error = werr;
        return res;
    }
    // Delete store copies not referenced by remaining entries (never library files).
    std::set<std::string> referenced;
    if (const JValue* nr = ix.get("replays"); nr && nr->type == JValue::Array) {
        for (const auto& e : nr->arr) {
            if (e.type != JValue::Object) continue;
            const JValue* f = e.get("file");
            if (f && f->type == JValue::String) referenced.insert(f->s);
        }
    }
    for (const auto& fn : removed_files) {
        if (referenced.count(fn)) continue;
        std::wstring p = join_path(replays_dir, utf8_to_wide(fn));
        if (file_exists(p) && DeleteFileW(p.c_str())) res.removed_files.push_back(fn);
    }
    res.removed = removed;
    res.ok = true;
    res.exit_code = 0;
    return res;
}

AddOfflineResult add_to_offline_store(const std::wstring& base, const Config& cfg, const std::wstring& state_dir,
                                      const std::wstring& prp_path, const std::string& match_id,
                                      const std::wstring& account, bool allow_running, bool replace) {
    AddOfflineResult res;
    std::string match = lower_s(match_id);
    if (is_match_id(match) && offline_store_contains(state_dir, match)) {
        res.ok = true;
        res.already = true;
        res.exit_code = 0;
        return res;
    }
    ImportOptions opt;
    opt.state_dir = state_dir;
    opt.account = account.empty() ? cfg.account : account;
    // Healthy entries already returned above. If the raw index still has an
    // entry for this match (missing/truncated/wrong-size store file), replace
    // that unhealthy entry through the native importer so the library copy can
    // be re-imported; unrelated entries/files are preserved by the importer.
    bool unhealthy_index_entry = is_match_id(match) && offline_store_index_contains(state_dir, match);
    opt.replace = replace || unhealthy_index_entry;
    opt.allow_running = allow_running;
    // Native importer needs --match only when the header instance_id is zero.
    std::string data;
    if (read_file(prp_path, data) && data.size() >= kPrpHeaderSize) {
        PrpHeader hdr{};
        std::string hmid, herr;
        if (parse_prp_header((const uint8_t*)data.data(), data.size(), hdr, hmid, herr) && is_zero_match_id(hmid) &&
            is_match_id(match)) {
            opt.match = utf8_to_wide(match);
        }
    }
    ImportResult im = run_import_native(base, cfg, prp_path, opt);
    res.output = im.output;
    res.copied_path = im.copied_path;
    res.exit_code = im.exit_code;
    if (!im.error.empty()) {
        res.ok = false;
        res.error = wide_to_utf8(im.error);
        return res;
    }
    res.ok = im.ok;
    if (!im.ok) res.error = "native import failed";
    return res;
}

// ===========================================================================
// Library <-> offline store auto-sync + delete demo (v1.2.1)
// ===========================================================================
namespace {
std::mutex g_openwatch_probe_mu;
std::function<bool()> g_openwatch_probe;
}  // namespace

void set_offline_openwatch_probe_for_tests(std::function<bool()> probe) {
    std::lock_guard<std::mutex> lk(g_openwatch_probe_mu);
    g_openwatch_probe = std::move(probe);
}

bool offline_openwatch_process_running() {
    std::function<bool()> probe;
    {
        std::lock_guard<std::mutex> lk(g_openwatch_probe_mu);
        probe = g_openwatch_probe;
    }
    if (probe) return probe();
    return !find_processes(L"openwatch.exe").empty();
}

bool offline_store_server_running(const std::wstring& state_dir) {
    std::wstring admin_file = join_path(join_path(state_dir, L"local"), L"admin.json");
    if (file_exists(admin_file)) return true;
    return offline_openwatch_process_running();
}

StaleMarkerStatus check_stale_marker(const std::wstring& state_dir, bool child_running) {
    StaleMarkerStatus st;
    st.state_dir = state_dir;
    st.admin_path = join_path(join_path(state_dir, L"local"), L"admin.json");
    st.child_running = child_running;
    st.admin_present = file_exists(st.admin_path);
    st.openwatch_running = offline_openwatch_process_running();
    st.active = st.admin_present && (child_running || st.openwatch_running);
    st.stale = st.admin_present && !child_running && !st.openwatch_running;
    return st;
}

ClearStaleMarkerResult clear_stale_admin_marker(const std::wstring& state_dir, bool child_running) {
    ClearStaleMarkerResult res;
    StaleMarkerStatus st = check_stale_marker(state_dir, child_running);
    res.admin_path = st.admin_path;
    if (!st.admin_present) {
        res.ok = true;
        res.removed = false;
        res.exit_code = 0;
        return res;
    }
    if (!st.stale) {
        res.ok = false;
        res.refused_active = true;
        res.exit_code = 3;
        res.error = "refused: OpenWatch/Play Offline appears active (openwatch.exe running or launcher child alive); "
                    "the admin marker was not modified";
        return res;
    }
    std::wstring backup_base = st.admin_path + L".stale-" + std::to_wstring((unsigned long long)now_unix());
    std::wstring backup = backup_base;
    int n = 1;
    while (file_exists(backup) || dir_exists(backup)) {
        backup = backup_base + L"-" + std::to_wstring(n++);
    }
    if (!MoveFileExW(st.admin_path.c_str(), backup.c_str(), MOVEFILE_WRITE_THROUGH)) {
        DWORD e = GetLastError();
        res.ok = false;
        res.exit_code = 1;
        res.error = "cannot move stale admin.json aside (error " + std::to_string(e) + ")";
        return res;
    }
    res.ok = true;
    res.removed = true;
    res.exit_code = 0;
    res.backup_path = backup;
    return res;
}

namespace {

void append_sync_log(const std::wstring& base, const std::string& line) {
    std::wstring log_dir = runtime_paths(base).logs_dir;
    ensure_dir(log_dir);
    std::wstring path = join_path(log_dir, L"library-offline-sync.log");
    HANDLE h = CreateFileW(path.c_str(), FILE_APPEND_DATA, FILE_SHARE_READ | FILE_SHARE_WRITE, nullptr, OPEN_ALWAYS,
                           FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return;
    std::string out = "[" + now_iso_utc() + "] " + line + "\n";
    DWORD wrote = 0;
    WriteFile(h, out.data(), (DWORD)out.size(), &wrote, nullptr);
    CloseHandle(h);
}

}  // namespace

SyncOfflineResult sync_library_to_offline_store(const std::wstring& base, const Config& cfg,
                                                const std::wstring& state_dir, const std::wstring& lib_dir,
                                                bool check_running, const std::wstring& account) {
    SyncOfflineResult res;
    std::wstring state = state_dir.empty() ? runtime_paths(base).state_dir : state_dir;
    if (check_running && offline_store_server_running(state)) {
        res.skipped_running = true;
        res.ok = true;
        StaleMarkerStatus st = check_stale_marker(state);
        if (st.stale) {
            res.skipped_stale_marker = true;
            res.skipped_reason = "stale Play Offline marker (state\\local\\admin.json exists but OpenWatch is not running); "
                                 "clear it via Settings > Clear Stale Marker or --clear-stale-marker";
        } else {
            res.skipped_reason = "Play Offline/OpenWatch is running — close it first";
        }
        return res;
    }
    // Adopt any legacy overlay-imported recordings before syncing (originals are
    // left untouched; identical existing entries are no-ops).
    adopt_legacy_demo_imports(base, cfg, lib_dir);
    migrate_replay_library(lib_dir, nullptr, nullptr);
    auto entries = list_replay_entries(lib_dir, false);
    std::wstring acct = account.empty() ? cfg.account : account;
    for (const auto& e : entries) {
        if (e.file.partial) {
            ++res.skipped_partial;
            continue;
        }
        if (check_running && offline_store_server_running(state)) {
            res.skipped_running = true;
            StaleMarkerStatus st = check_stale_marker(state);
            res.skipped_stale_marker = st.stale;
            res.skipped_reason = st.stale
                                     ? "stale Play Offline marker (state\\local\\admin.json exists but OpenWatch is not running)"
                                     : "Play Offline/OpenWatch is running — close it first";
            break;
        }
        std::string mid = lower_s(e.meta.match_id.empty() ? e.file.match_id : e.meta.match_id);
        if (!is_match_id(mid)) {
            ++res.failed;
            res.failed_matches.push_back(mid.empty() ? wide_to_utf8(e.file.name) : mid);
            if (res.error.empty()) res.error = wide_to_utf8(e.file.name) + ": not a match id";
            continue;
        }
        if (offline_store_contains(state, mid)) {
            ++res.already;
            continue;
        }
        bool unhealthy_index_entry = offline_store_index_contains(state, mid);
        AddOfflineResult ar = add_to_offline_store(base, cfg, state, e.file.full_path, mid, acct, false, false);
        if (ar.ok) {
            if (ar.already) {
                ++res.already;
            } else {
                ++res.added;
                res.added_matches.push_back(mid);
                if (unhealthy_index_entry) {
                    ++res.repaired;
                    res.repaired_matches.push_back(mid);
                }
            }
        } else if (ar.exit_code == 3 && check_running) {
            // admin.json appeared mid-sync (server started): stop safely.
            res.skipped_running = true;
            StaleMarkerStatus st = check_stale_marker(state);
            res.skipped_stale_marker = st.stale;
            res.skipped_reason = st.stale
                                     ? "stale Play Offline marker (state\\local\\admin.json exists but OpenWatch is not running)"
                                     : "Play Offline/OpenWatch is running — close it first";
            break;
        } else {
            ++res.failed;
            res.failed_matches.push_back(mid);
            if (res.error.empty()) res.error = mid + ": " + (ar.error.empty() ? std::string("native import failed") : ar.error);
        }
    }
    res.ok = (res.failed == 0);
    if (res.added > 0 || res.failed > 0 || res.skipped_running) {
        std::string line = "sync state=" + wide_to_utf8(state) + " lib=" + wide_to_utf8(lib_dir) +
                           " added=" + std::to_string(res.added) + " repaired=" + std::to_string(res.repaired) +
                           " already=" + std::to_string(res.already) +
                           " skipped_partial=" + std::to_string(res.skipped_partial) +
                           " failed=" + std::to_string(res.failed) +
                           (res.skipped_running ? " skipped_running=1" : "");
        if (!res.added_matches.empty()) {
            line += " added_ids=";
            for (size_t i = 0; i < res.added_matches.size(); ++i) line += (i ? "," : "") + res.added_matches[i];
        }
        if (!res.repaired_matches.empty()) {
            line += " repaired_ids=";
            for (size_t i = 0; i < res.repaired_matches.size(); ++i) line += (i ? "," : "") + res.repaired_matches[i];
        }
        if (!res.error.empty()) line += " error=" + res.error;
        append_sync_log(base, line);
    }
    return res;
}

DeleteTargetState resolve_delete_target(const std::vector<ReplayEntry>& entries, const DeleteConfirmTarget& target,
                                        int* index_out) {
    if (index_out) *index_out = -1;
    if (target.key.empty()) return DeleteTargetState::Missing;
    for (size_t i = 0; i < entries.size(); ++i) {
        const ReplayEntry& e = entries[i];
        if (!iequals_w(e.file.name, target.key)) continue;
        if (!target.match_id.empty() && lower_s(e.meta.match_id) != lower_s(target.match_id))
            return DeleteTargetState::IdentityChanged;
        if (e.file.partial != target.partial) return DeleteTargetState::IdentityChanged;
        if (!file_exists(e.file.full_path)) return DeleteTargetState::Missing;
        if (index_out) *index_out = (int)i;
        return DeleteTargetState::Ok;
    }
    return DeleteTargetState::Missing;
}

DeleteDemoResult delete_library_demo(const std::wstring& state_dir, const std::wstring& lib_dir, const ExportFile& ef,
                                     const std::string& match_id, bool allow_running) {
    DeleteDemoResult res;
    if (!ef.partial && !allow_running && offline_store_server_running(state_dir)) {
        res.refused_running = true;
        StaleMarkerStatus st = check_stale_marker(state_dir);
        res.refused_stale_marker = st.stale;
        res.error = st.stale
                        ? "stale Play Offline marker (state\\local\\admin.json exists but OpenWatch is not running); clear it "
                          "(Settings > Clear Stale Marker or --clear-stale-marker) and retry"
                        : "Play Offline/OpenWatch is running; close Play Offline/game first so its Play Offline copy can be removed too";
        return res;
    }
    std::string derr;
    if (!delete_replay_entry(lib_dir, ef, &derr)) {
        res.error = derr.empty() ? std::string("delete failed") : derr;
        return res;
    }
    res.library_removed = true;
    res.ok = true;
    if (!ef.partial) {
        std::string mid = lower_s(!match_id.empty() ? match_id : ef.match_id);
        if (is_match_id(mid) && (offline_store_contains(state_dir, mid) || offline_store_index_contains(state_dir, mid))) {
            RemoveOfflineResult rr = remove_from_offline_store(state_dir, mid, allow_running);
            if (rr.ok) {
                res.store_removed = true;
                res.store_entries_removed = rr.removed;
            } else if (rr.exit_code != 2) {
                res.warning = rr.error.empty() ? std::string("offline store cleanup failed") : rr.error;
            }
        }
    }
    return res;
}

// ===========================================================================
// Live check
// ===========================================================================
CheckLiveResult check_live_url(const std::wstring& root, const std::string& match_arg, int timeout_ms) {
    CheckLiveResult res;
    std::string match = lower_s(match_arg);
    res.match_id = match;
    if (!is_match_id(match)) {
        res.error = "invalid match id (expected 16hex-16hex): " + match_arg;
        return res;
    }
    if (root.empty()) {
        res.error = "no live replay root known for this replay (pass --root URL)";
        return res;
    }
    std::wstring norm = normalize_root(root, kDefaultReplayRoot);
    res.root = wide_to_utf8(norm);
    std::wstring url = norm + L"r/" + utf8_to_wide(match) + L"/manifest.json";
    int to = timeout_ms > 0 ? timeout_ms : 3000;
    HttpGetOptions ho;
    ho.timeout_ms = to;
    ho.hard_deadline_tick = GetTickCount64() + (ULONGLONG)to;
    HttpResult hr = http_get_ex(url, ho);
    res.http_status = (int)hr.status;
    if (hr.ok) {
        ManifestInfo mi = parse_manifest_info(hr.body, match);
        if (!mi.ok) {
            res.error = "manifest invalid: " + mi.error;
            return res;
        }
        res.ok = true;
        res.status = "live";
        res.expired = false;
        res.chunks = mi.chunks;
        res.wire_bytes = mi.wire_bytes;
        res.duration_s = mi.duration_s;
        return res;
    }
    if (hr.status == 404) {
        res.ok = true;
        res.status = "expired";
        res.expired = true;
        return res;
    }
    res.error = hr.error.empty() ? ("HTTP " + std::to_string(hr.status)) : hr.error;
    return res;
}

CheckLiveResult check_live_entry(const std::wstring& lib_dir, const ExportFile& e, const std::wstring& root_override,
                                 int timeout_ms) {
    CheckLiveResult res;
    ReplayMeta m;
    std::string lerr;
    if (!load_replay_meta(lib_dir, e, m, false, &lerr)) {
        res.error = lerr;
        return res;
    }
    std::string match = e.match_id.empty() ? m.match_id : e.match_id;
    res.match_id = match;
    std::wstring root = root_override;
    if (root.empty() && m.live_origin.present) root = utf8_to_wide(m.live_origin.root);
    if (root.empty()) {
        res.error = "no live replay root known for this replay (pass --root URL)";
        return res;
    }
    res = check_live_url(root, match, timeout_ms);
    if (res.ok) {
        std::string serr;
        if (!set_live_origin_for_entry(lib_dir, e, res.root, match, res.status, &serr)) {
            res.ok = false;
            res.error = serr;
        }
    }
    return res;
}

}  // namespace ct
