// library.cpp -- iris v1.2.1 Add Demo, Export Bundle, offline store/sync and live check.
#include "library.h"

#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <ctime>
#include <map>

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

uint64_t rd64le(const uint8_t* p) {
    uint64_t v = 0;
    for (int i = 7; i >= 0; --i) v = (v << 8) | p[i];
    return v;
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

    // ---- name default: override -> meta.name -> folder name -> filename stem -> Replay <id8>
    std::wstring name;
    if (!trim_w_local(opt.name).empty()) name = trim_w_local(opt.name);
    if (name.empty() && meta_ok) {
        if (const JValue* v = meta_j.get("name"); v && v->type == JValue::String)
            name = trim_w_local(utf8_to_wide(v->s));
    }
    if (name.empty() && input_is_dir && !folder_basename.empty()) name = folder_basename;
    if (name.empty()) {
        std::wstring stem = file_stem;
        if (!stem.empty() && !iequals_w(stem, L"replay")) name = stem;
    }
    if (name.empty()) name = utf8_to_wide(default_replay_name(match_id));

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
    res.display_name = name;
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
            has_map = true;
            map = (long long)v->i64_or(0);
        }
        if (const JValue* v = meta_j.get("mode"); v && (v->type == JValue::Int || v->type == JValue::UInt)) {
            has_mode = true;
            mode = (long long)v->i64_or(0);
        }
    }
    if (duration_s <= 0.0) {
        if (mf.duration_s > 0.0) duration_s = mf.duration_s;
        else if (rec_ok && rec.cumulative_time_s > 0.0) duration_s = rec.cumulative_time_s;
    }
    if (!has_map && data.size() >= 0x18) {
        has_map = true;
        map = (long long)rd64le((const uint8_t*)data.data() + 0x08);
    }
    if (!has_mode && data.size() >= 0x20) {
        has_mode = true;
        mode = (long long)rd64le((const uint8_t*)data.data() + 0x10);
    }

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
        std::wstring state = opt.state_dir.empty() ? join_path(base, L"state") : opt.state_dir;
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

ExportBundleResult export_replay_bundle(const std::wstring& lib_dir, const ExportFile& e,
                                        const std::wstring& dest_root) {
    ExportBundleResult res;
    if (dest_root.empty()) {
        res.error = "destination folder is empty";
        return res;
    }
    if (e.partial) {
        res.error = "cannot export a partial replay as a bundle (complete it first)";
        return res;
    }
    if (!file_exists(e.full_path)) {
        res.error = "replay file not found: " + wide_to_utf8(e.full_path);
        return res;
    }
    ReplayMeta m;
    std::string lerr;
    if (!load_replay_meta(lib_dir, e, m, false, &lerr)) {
        res.error = "cannot load metadata: " + lerr;
        return res;
    }
    std::wstring safe = sanitize_bundle_name(m.display_name, m.match_id);
    std::wstring bdir = join_path(dest_root, safe);
    std::wstring prp_dst = join_path(bdir, safe + L".prp");
    std::wstring meta_dst = join_path(bdir, L"meta.json");
    if (!ensure_dir(bdir)) {
        res.error = "cannot create bundle folder: " + wide_to_utf8(bdir);
        return res;
    }
    std::string data;
    if (!read_file(e.full_path, data)) {
        res.error = "cannot read replay: " + wide_to_utf8(e.full_path);
        return res;
    }
    std::string werr;
    if (!write_file_atomic(prp_dst, data.data(), data.size(), &werr)) {
        res.error = "cannot write bundle replay: " + werr;
        return res;
    }
    ReplayMeta bm = m;
    bm.meta_path = meta_dst;
    bm.prp_path = prp_dst;
    bm.manifest_path.clear();
    bm.live_origin = LiveOrigin{};
    bm.partial = false;
    bm.updated_utc = now_iso();
    std::string serr;
    if (!save_replay_meta(bm, &serr)) {
        res.error = serr;
        return res;
    }
    res.ok = true;
    res.display_name = m.display_name;
    res.bundle_dir = bdir;
    res.prp_path = prp_dst;
    res.meta_path = meta_dst;
    return res;
}

// ===========================================================================
// Offline OpenWatch store
// ===========================================================================
bool offline_store_matches(const std::wstring& state_dir, std::set<std::string>& out, bool* index_ok) {
    out.clear();
    std::wstring index_path = join_path(join_path(join_path(state_dir, L"local"), L"replays"), L"index.json");
    if (index_ok) *index_ok = false;
    if (!file_exists(index_path)) {
        if (index_ok) *index_ok = true;
        return false;
    }
    std::string raw;
    if (!read_file(index_path, raw)) return false;
    raw = strip_bom_copy(raw);
    JValue j;
    std::string perr;
    if (!json_parse(raw, j, perr) || j.type != JValue::Object) return false;
    const JValue* replays = j.get("replays");
    if (!replays || replays->type != JValue::Array) return false;
    if (index_ok) *index_ok = true;
    for (const auto& e : replays->arr) {
        std::string mid;
        if (entry_match_id(e, mid)) out.insert(mid);
    }
    return !out.empty();
}

bool offline_store_contains(const std::wstring& state_dir, const std::string& match_id) {
    std::set<std::string> set;
    offline_store_matches(state_dir, set, nullptr);
    return set.count(lower_s(match_id)) != 0;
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
    opt.replace = replace;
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
bool offline_store_server_running(const std::wstring& state_dir) {
    std::wstring admin_file = join_path(join_path(state_dir, L"local"), L"admin.json");
    if (file_exists(admin_file)) return true;
    return !find_processes(L"openwatch.exe").empty();
}

namespace {

void append_sync_log(const std::wstring& base, const std::string& line) {
    std::wstring log_dir = join_path(base, L"logs");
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
    std::wstring state = state_dir.empty() ? join_path(base, L"state") : state_dir;
    if (check_running && offline_store_server_running(state)) {
        res.skipped_running = true;
        res.ok = true;
        return res;
    }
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
        AddOfflineResult ar = add_to_offline_store(base, cfg, state, e.file.full_path, mid, acct, false, false);
        if (ar.ok) {
            if (ar.already) {
                ++res.already;
            } else {
                ++res.added;
                res.added_matches.push_back(mid);
            }
        } else if (ar.exit_code == 3 && check_running) {
            // admin.json appeared mid-sync (server started): stop safely.
            res.skipped_running = true;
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
                           " added=" + std::to_string(res.added) + " already=" + std::to_string(res.already) +
                           " skipped_partial=" + std::to_string(res.skipped_partial) +
                           " failed=" + std::to_string(res.failed) +
                           (res.skipped_running ? " skipped_running=1" : "");
        if (!res.added_matches.empty()) {
            line += " added_ids=";
            for (size_t i = 0; i < res.added_matches.size(); ++i) line += (i ? "," : "") + res.added_matches[i];
        }
        if (!res.error.empty()) line += " error=" + res.error;
        append_sync_log(base, line);
    }
    return res;
}

DeleteDemoResult delete_library_demo(const std::wstring& state_dir, const std::wstring& lib_dir, const ExportFile& ef,
                                     const std::string& match_id, bool allow_running) {
    DeleteDemoResult res;
    if (!ef.partial && !allow_running && offline_store_server_running(state_dir)) {
        res.refused_running = true;
        res.error = "Play Offline/OpenWatch is running; close Play Offline/game first so its Play Offline copy can be removed too";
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
        if (is_match_id(mid) && offline_store_contains(state_dir, mid)) {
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
