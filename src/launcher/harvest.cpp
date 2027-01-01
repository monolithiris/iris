// harvest.cpp
#include "harvest.h"

#include <cstdio>
#include <string>

#include "capture.h"
#include "import.h"
#include "json.h"
#include "prp.h"
#include "replaymeta.h"
#include "sha256.h"
#include "util.h"

namespace ct {

namespace {

std::string fmt_match(uint64_t hi, uint64_t lo) {
    char b[48];
    _snprintf_s(b, sizeof(b), _TRUNCATE, "%016llx-%016llx", (unsigned long long)hi, (unsigned long long)lo);
    return std::string(b);
}

bool entry_u64(const JValue& v, uint64_t& out) {
    if (v.type == JValue::Int) {
        if (v.i < 0) return false;
        out = (uint64_t)v.i;
        return true;
    }
    if (v.type == JValue::UInt) {
        out = (uint64_t)v.u;
        return true;
    }
    return false;
}

bool is_zero_match_id(const std::string& s) {
    if (!is_match_id(s)) return false;
    for (char c : s)
        if (c != '0' && c != '-') return false;
    return true;
}

bool safe_replay_filename(const std::string& f) {
    if (f.empty()) return false;
    if (f.find_first_of("\\/:") != std::string::npos) return false;
    if (f.find("..") != std::string::npos) return false;
    std::string l = lower_s(f);
    if (l.size() < 4 || l.compare(l.size() - 4, 4, ".prp") != 0) return false;
    if (l.find(".part") != std::string::npos) return false;
    return true;
}

void note_progress(const std::function<void(const std::wstring&)>& progress, const std::wstring& s) {
    if (progress) progress(s);
}

JValue build_sidecar(const HarvestItem& item, const JValue& entry, const PrpHeader& hdr) {
    std::string now = now_iso();
    JValue sc = JValue::make_object();
    sc.set("schema", JValue::integer(1));
    sc.set("tool", JValue::string(wide_to_utf8(std::wstring(kToolName) + L" " + kToolVersion)));
    sc.set("generated", JValue::string(now));
    sc.set("source", JValue::string("local-store"));
    sc.set("match_id", JValue::string(item.match_id));
    sc.set("exported_utc", JValue::string(now));
    JValue harv = JValue::make_object();
    harv.set("name", JValue::string(wide_to_utf8(kToolName)));
    harv.set("version", JValue::string(wide_to_utf8(kToolVersion)));
    harv.set("mode", JValue::string("local-store"));
    harv.set("tool", JValue::string(wide_to_utf8(std::wstring(kToolName) + L" " + kToolVersion)));
    sc.set("harvester", std::move(harv));
    sc.set("harvester_tool", JValue::string(wide_to_utf8(kToolName)));
    sc.set("harvester_version", JValue::string(wide_to_utf8(kToolVersion)));

    sc.set("original_file", JValue::string(item.source_file));
    sc.set("original_sha256", JValue::string(item.sha256));
    sc.set("original_bytes", JValue::uinteger(item.bytes));

    JValue prp = JValue::make_object();
    prp.set("file", JValue::string(item.dest_file));
    prp.set("sha256", JValue::string(item.sha256));
    prp.set("size", JValue::uinteger(item.bytes));
    prp.set("build", JValue::uinteger(hdr.build));
    prp.set("map", JValue::uinteger(hdr.map));
    prp.set("mode", JValue::uinteger(hdr.mode));
    prp.set("flags", JValue::uinteger(hdr.flags));
    prp.set("header_match_id", JValue::string(match_id_from_header(hdr)));
    sc.set("prp", std::move(prp));

    // Convenience top-level copies of the index metadata (full entry preserved below).
    const char* keys[] = {"map", "mode", "instance", "start", "end", "seconds", "winner", "players"};
    for (const char* k : keys) {
        const JValue* v = entry.get(k);
        if (v) sc.set(k, *v);
    }
    sc.set("index_entry", entry);
    return sc;
}

}  // namespace

HarvestSummary harvest_local_replays(const std::wstring& state_dir, const std::wstring& out_dir, bool force,
                                     std::atomic<bool>* cancel,
                                     const std::function<void(const std::wstring&)>& progress,
                                     const std::string& only_match) {
    HarvestSummary sum;
    (void)force;  // v1.6.0: existing library copies are never overwritten (identical skips, differing conflicts)
    const std::string filter = lower_s(only_match);
    sum.state_dir = state_dir;
    sum.out_dir = out_dir;
    std::wstring replays_dir = join_path(join_path(state_dir, L"local"), L"replays");
    std::wstring index_path = join_path(replays_dir, L"index.json");
    sum.index_path = wide_to_utf8(index_path);

    std::string raw;
    if (!file_exists(index_path) || !read_file(index_path, raw)) {
        sum.error = "cannot read local replay index: " + wide_to_utf8(index_path);
        return sum;
    }
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB &&
        (unsigned char)raw[2] == 0xBF)
        raw.erase(0, 3);
    JValue root;
    std::string perr;
    if (!json_parse(raw, root, perr) || root.type != JValue::Object) {
        sum.error = "local replay index JSON invalid: " + (perr.empty() ? "not an object" : perr);
        return sum;
    }
    const JValue* replays = root.get("replays");
    if (!replays || replays->type != JValue::Array) {
        sum.error = "local replay index has no replays array";
        return sum;
    }
    if (!ensure_dir(out_dir)) {
        sum.error = "cannot create export directory: " + wide_to_utf8(out_dir);
        return sum;
    }
    migrate_replay_library(out_dir, nullptr, nullptr);

    sum.ok = true;
    const size_t n = replays->arr.size();
    for (size_t idx = 0; idx < n; ++idx) {
        if (cancel && cancel->load()) {
            sum.ok = false;
            sum.error = "cancelled";
            break;
        }
        const JValue& entry = replays->arr[idx];
        HarvestItem item;
        if (entry.type != JValue::Object) {
            item.status = "failed";
            item.error = "index entry is not an object";
            sum.items.push_back(std::move(item));
            ++sum.total;
            ++sum.failed;
            continue;
        }
        const JValue* match = entry.get("match");
        uint64_t m0 = 0, m1 = 0;
        if (!match || match->type != JValue::Array || match->arr.size() != 2 ||
            !entry_u64(match->arr[0], m0) || !entry_u64(match->arr[1], m1)) {
            if (!filter.empty()) continue;
            ++sum.total;
            item.status = "failed";
            item.error = "index entry has invalid match id (expected [u64, u64])";
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        item.match_id = fmt_match(m0, m1);
        if (!filter.empty() && item.match_id != filter) continue;
        ++sum.total;
        const JValue* fv = entry.get("file");
        if (!fv || fv->type != JValue::String || !safe_replay_filename(fv->s)) {
            item.status = "failed";
            item.error = "index entry has invalid file name (must be a finished .prp file name)";
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        item.source_file = fv->s;
        const JValue* bv = entry.get("bytes");
        uint64_t expected_bytes = 0;
        bool have_bytes = bv && entry_u64(*bv, expected_bytes);
        if (!have_bytes) {
            item.status = "failed";
            item.error = "index entry missing numeric bytes size";
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        std::wstring src_path = join_path(replays_dir, utf8_to_wide(item.source_file));
        if (!file_exists(src_path)) {
            item.status = "failed";
            item.error = "source replay file missing: " + wide_to_utf8(src_path);
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        WIN32_FILE_ATTRIBUTE_DATA fad{};
        if (!GetFileAttributesExW(src_path.c_str(), GetFileExInfoStandard, &fad)) {
            item.status = "failed";
            item.error = "cannot stat source replay file: " + wide_to_utf8(src_path);
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        ULARGE_INTEGER fsz{};
        fsz.LowPart = fad.nFileSizeLow;
        fsz.HighPart = fad.nFileSizeHigh;
        if (fsz.QuadPart != expected_bytes) {
            item.status = "failed";
            item.error = "source size mismatch: file is " + std::to_string(fsz.QuadPart) + " bytes, index says " +
                         std::to_string(expected_bytes);
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        note_progress(progress, L"Validating " + utf8_to_wide(item.source_file) + L" ...");
        std::string data;
        if (!read_file(src_path, data)) {
            item.status = "failed";
            item.error = "cannot read source replay file: " + wide_to_utf8(src_path);
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        if (data.size() != expected_bytes) {
            item.status = "failed";
            item.error = "source size changed while reading: read " + std::to_string(data.size()) + " bytes, index says " +
                         std::to_string(expected_bytes);
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        PrpHeader hdr{};
        std::string hdr_mid, herr;
        if (!parse_prp_header((const uint8_t*)data.data(), data.size(), hdr, hdr_mid, herr)) {
            item.status = "failed";
            item.error = "invalid .prp header: " + herr;
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        // Never extract a store file under the wrong match id (zero header ids stay allowed).
        if (is_match_id(hdr_mid) && !is_zero_match_id(hdr_mid) && lower_s(hdr_mid) != item.match_id) {
            item.status = "failed";
            item.error = "conflict: index match id " + item.match_id + " does not match .prp header match id " +
                         lower_s(hdr_mid) + "; not extracted";
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        // Local-store replays are native .prp reels (section + frame stream): validate the
        // body with the same read_reel parser used by the built-in importer. Capture-assembled
        // .prp files use the record-stream layout; accept that too if it parses cleanly.
        std::string rerr;
        bool reel_ok = validate_prp_reel_file(src_path, rerr);
        if (!reel_ok) {
            bool rec_ok =
                parse_record_stream((const uint8_t*)data.data() + kPrpHeaderSize, data.size() - kPrpHeaderSize).ok;
            if (!rec_ok) {
                item.status = "failed";
                item.error = "invalid .prp body: " + rerr;
                sum.items.push_back(std::move(item));
                ++sum.failed;
                continue;
            }
        }
        item.sha256 = sha256_hex(data);
        item.bytes = data.size();
        item.dest_file = item.match_id + "\\replay.prp";
        item.sidecar_file = item.match_id + "\\manifest.json";
        std::wstring match_dir = join_path(out_dir, utf8_to_wide(item.match_id));
        std::wstring dst_path = join_path(out_dir, utf8_to_wide(item.dest_file));
        std::wstring sc_path = join_path(out_dir, utf8_to_wide(item.sidecar_file));

        if (file_exists(dst_path)) {
            std::string old;
            bool same = false;
            if (read_file(dst_path, old) && old.size() == data.size() && sha256_hex(old) == item.sha256) same = true;
            if (same) {
                // Identical library copy: skip completely (preserve existing sidecars/meta/raw).
                item.status = "skipped";
                sum.items.push_back(std::move(item));
                ++sum.skipped;
                continue;
            }
            // Different library content for the same match id: never overwrite.
            item.status = "failed";
            item.error = "conflict: library already has a different replay.prp for match id " + item.match_id +
                         "; not overwritten (existing library copy kept)";
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }

        // Newly extracted store-only recording: replay.prp + harvest manifest.json + default meta.json.
        note_progress(progress, L"Exporting " + utf8_to_wide(item.dest_file) + L" ...");
        std::string werr;
        if (!ensure_dir(match_dir)) {
            item.status = "failed";
            item.error = "cannot create library folder: " + wide_to_utf8(match_dir);
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        if (!write_file_atomic(dst_path, data.data(), data.size(), &werr)) {
            item.status = "failed";
            item.error = "export write failed: " + werr;
            sum.items.push_back(std::move(item));
            ++sum.failed;
            continue;
        }
        item.status = "exported";

        {
            JValue sc = build_sidecar(item, entry, hdr);
            std::string sc_str = json_dump(sc, 1) + "\n";
            if (!write_file_atomic(sc_path, sc_str.data(), sc_str.size(), &werr)) {
                item.status = "failed";
                item.error = "sidecar write failed: " + werr;
                sum.items.push_back(std::move(item));
                ++sum.failed;
                continue;
            }
        }

        // Complete export replaces any stale partial representation for this match.
        {
            const wchar_t* stale_names[] = {L"replay.partial.prp", L"meta.partial.json", L"manifest.partial.json"};
            for (const wchar_t* sn : stale_names) {
                std::wstring sp = join_path(match_dir, sn);
                if (file_exists(sp)) DeleteFileW(sp.c_str());
            }
            std::wstring lp = join_path(out_dir, utf8_to_wide(item.match_id) + L".partial.prp");
            if (file_exists(lp)) DeleteFileW(lp.c_str());
            std::wstring lpm = join_path(out_dir, utf8_to_wide(item.match_id) + L".partial.meta.json");
            if (file_exists(lpm)) DeleteFileW(lpm.c_str());
        }
        // Initialize <match>/meta.json for the newly extracted recording (source local-store,
        // happened_at from index start/end via the harvest sidecar).
        ensure_replay_meta(out_dir, utf8_to_wide(item.dest_file));
        ++sum.exported;
        sum.items.push_back(std::move(item));
    }
    return sum;
}

}  // namespace ct
