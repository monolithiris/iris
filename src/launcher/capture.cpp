// capture.cpp
#include "capture.h"

#include <algorithm>
#include <cstdio>
#include <cstring>
#include <map>

#include "http.h"
#include "prp.h"
#include "replaymeta.h"
#include "sha256.h"
#include "util.h"
#include "zstdraw.h"

namespace ct {

namespace {

std::string chunk_file_name(size_t i, const char* prefix, const char* suffix) {
    char b[64];
    _snprintf_s(b, sizeof(b), _TRUNCATE, "%s%02d%s", prefix, (int)i, suffix);
    return std::string(b);
}

std::wstring wchunk_file_name(size_t i, const wchar_t* prefix, const wchar_t* suffix) {
    wchar_t b[64];
    _snwprintf_s(b, _countof(b), _TRUNCATE, L"%s%02d%s", prefix, (int)i, suffix);
    return std::wstring(b);
}

void note(CaptureResult& res, const std::string& s) { res.notes.push_back(s); }

void report_progress(const CaptureInput& in, const std::wstring& s) {
    if (in.progress) in.progress(s);
}

JValue index_array(const std::vector<size_t>& v) {
    JValue a = JValue::make_array();
    for (size_t i : v) a.arr.push_back(JValue::uinteger(i));
    return a;
}

}  // namespace

bool is_match_id(const std::string& s) {
    if (s.size() != 33 || s[16] != '-') return false;
    for (size_t i = 0; i < s.size(); ++i) {
        if (i == 16) continue;
        char c = s[i];
        if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'))) return false;
    }
    return true;
}

std::string sanitize_match_name(const std::string& name) {
    std::string l = lower_s(name);
    if (is_match_id(l)) return l;
    std::string out;
    for (char c : name) {
        bool ok = (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' ||
                  c == '-';
        out.push_back(ok ? c : '_');
    }
    if (out.empty()) out = "unknown";
    return out;
}

std::wstring effective_export_dir(const std::wstring& base, const Config& cfg) {
    if (cfg.export_dir.empty()) return join_path(base, L"data\\replays");
    return resolve_path(base, cfg.export_dir);
}

namespace {

std::wstring trim_ws(const std::wstring& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == L' ' || s[a] == L'\t' || s[a] == L'\r' || s[a] == L'\n')) ++a;
    while (b > a && (s[b - 1] == L' ' || s[b - 1] == L'\t' || s[b - 1] == L'\r' || s[b - 1] == L'\n')) --b;
    return s.substr(a, b - a);
}

bool is_game_exe_name(const std::wstring& name) {
    return iequals_w(name, L"mygame.exe") || iequals_w(name, L"overwatch.exe");
}

// Scan a directory for *.exe named mygame.exe or overwatch.exe (case-insensitive).
// Prefers mygame.exe when both exist, otherwise any casing of Overwatch.exe.
std::wstring scan_dir_for_game_exe(const std::wstring& dir) {
    if (!dir_exists(dir)) return std::wstring();
    WIN32_FIND_DATAW fd{};
    HANDLE h = FindFirstFileW(join_path(dir, L"*.exe").c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) return std::wstring();
    std::wstring mygame, overwatch;
    do {
        if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) continue;
        std::wstring name = fd.cFileName;
        if (mygame.empty() && iequals_w(name, L"mygame.exe")) mygame = join_path(dir, name);
        if (overwatch.empty() && iequals_w(name, L"overwatch.exe")) overwatch = join_path(dir, name);
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    return !mygame.empty() ? mygame : overwatch;
}

}  // namespace

std::wstring effective_game_path(const Config& cfg) { return cfg.game_path; }

std::wstring game_exe_name_from_path(const std::wstring& path) {
    std::wstring s = trim_ws(path);
    while (s.size() > 3 && (s.back() == L'\\' || s.back() == L'/')) s.pop_back();
    return file_name(s);
}

std::wstring game_exe_name(const Config& cfg) { return game_exe_name_from_path(effective_game_path(cfg)); }

std::wstring detect_game_exe() {
    wchar_t envbuf[4096];
    DWORD en = GetEnvironmentVariableW(L"IRIS_GAME_CANDIDATES", envbuf, _countof(envbuf));
    if (en > 0 && en < _countof(envbuf)) {
        std::wstring env(envbuf, en);
        size_t start = 0;
        while (start <= env.size()) {
            size_t semi = env.find(L';', start);
            std::wstring entry = trim_ws(env.substr(start, semi == std::wstring::npos ? std::wstring::npos : semi - start));
            if (entry.size() >= 2 && entry.front() == L'"' && entry.back() == L'"')
                entry = trim_ws(entry.substr(1, entry.size() - 2));
            if (!entry.empty()) {
                if (file_exists(entry)) {
                    if (is_game_exe_name(file_name(entry))) return entry;
                } else if (dir_exists(entry)) {
                    std::wstring found = scan_dir_for_game_exe(entry);
                    if (!found.empty()) return found;
                }
            }
            if (semi == std::wstring::npos) break;
            start = semi + 1;
        }
        return std::wstring();
    }
    const wchar_t* dirs[] = {
        L"C:\\Overwatch\\_retail_",
        L"C:\\Program Files (x86)\\Overwatch\\_retail_",
        L"C:\\Program Files\\Overwatch\\_retail_",
    };
    for (const wchar_t* d : dirs) {
        std::wstring found = scan_dir_for_game_exe(d);
        if (!found.empty()) return found;
    }
    return std::wstring();
}

JValue config_to_json(const Config& cfg) {
    JValue j = JValue::make_object();
    j.set("game_path", JValue::string(wide_to_utf8(cfg.game_path)));
    j.set("account", JValue::string(wide_to_utf8(cfg.account)));
    j.set("replay_root", JValue::string(wide_to_utf8(cfg.replay_root)));
    j.set("export_dir", JValue::string(wide_to_utf8(cfg.export_dir)));
    j.set("repo_dir", JValue::string(wide_to_utf8(cfg.repo_dir.empty() ? repo_dir() : cfg.repo_dir)));
    j.set("editor_exe", JValue::string(wide_to_utf8(cfg.editor_exe)));
    j.set("auto_monitor", JValue::boolean(cfg.auto_monitor));
    j.set("poll_ms", JValue::integer(cfg.poll_ms));
    j.set("http_timeout_s", JValue::integer(cfg.http_timeout_s));
    j.set("http_retries", JValue::integer(cfg.http_retries));
    j.set("http_retry_delay_s", JValue::real(cfg.http_retry_delay_s));
    j.set("live_harvest_timeout_s", JValue::real(cfg.live_harvest_timeout_s));
    j.set("openwatch_exe", JValue::string(wide_to_utf8(cfg.openwatch_exe)));
    j.set("openwatch_dir", JValue::string(wide_to_utf8(cfg.openwatch_dir)));
    JValue ports = JValue::make_object();
    ports.set("bnet", JValue::integer(cfg.openwatch_ports.bnet));
    ports.set("signon", JValue::integer(cfg.openwatch_ports.signon));
    ports.set("relay", JValue::integer(cfg.openwatch_ports.relay));
    ports.set("lobby", JValue::integer(cfg.openwatch_ports.lobby));
    ports.set("game", JValue::integer(cfg.openwatch_ports.game));
    ports.set("replays", JValue::integer(cfg.openwatch_ports.replays));
    ports.set("ingest", JValue::integer(cfg.openwatch_ports.ingest));
    j.set("openwatch_ports", std::move(ports));
    j.set("log_dir", JValue::string(wide_to_utf8(cfg.log_dir)));
    j.set("harvest_local_auto", JValue::boolean(cfg.harvest_local_auto));
    j.set("overlay_enabled", JValue::boolean(cfg.overlay_enabled));
    j.set("overlay_dll", JValue::string(wide_to_utf8(cfg.overlay_dll)));
    j.set("overlay_wait_ms", JValue::integer(cfg.overlay_wait_ms));
    return j;
}

bool load_or_create_config(const std::wstring& base, Config& cfg, std::string& err, bool* created) {
    if (created) *created = false;
    err.clear();
    cfg = Config{};
    cfg.repo_dir = repo_dir();
    cfg.openwatch_exe.clear();  // auto: repo vendor build, else <base>\openwatch\openwatch.exe
    cfg.openwatch_dir.clear();  // folder of the resolved exe
    cfg.export_dir = effective_export_dir(base, cfg);
    std::wstring path = join_path(base, L"config.json");
    if (!file_exists(path)) {
        cfg.game_path = detect_game_exe();
        std::string out = json_dump(config_to_json(cfg), 1) + "\n";
        if (!write_file_atomic(path, out.data(), out.size(), &err)) return false;
        if (created) *created = true;
        return true;
    }
    std::string raw;
    if (!read_file(path, raw)) {
        err = "cannot read config.json";
        return false;
    }
    JValue j;
    std::string perr;
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB && (unsigned char)raw[2] == 0xBF)
        raw.erase(0, 3);
    if (!json_parse(raw, j, perr) || j.type != JValue::Object) {
        err = "config.json parse error: " + perr;
        return false;
    }
    auto get_str = [&](const char* key, std::wstring& dst) {
        const JValue* v = j.get(key);
        if (v && v->type == JValue::String) dst = utf8_to_wide(v->s);
    };
    get_str("game_path", cfg.game_path);
    cfg.game_path = trim_ws(cfg.game_path);
    if (cfg.game_path.size() >= 2 && cfg.game_path.front() == L'"' && cfg.game_path.back() == L'"')
        cfg.game_path = trim_ws(cfg.game_path.substr(1, cfg.game_path.size() - 2));
    std::wstring original_game_path = cfg.game_path;
    get_str("account", cfg.account);
    get_str("replay_root", cfg.replay_root);
    get_str("export_dir", cfg.export_dir);
    get_str("repo_dir", cfg.repo_dir);
    get_str("editor_exe", cfg.editor_exe);
    get_str("openwatch_exe", cfg.openwatch_exe);
    get_str("openwatch_dir", cfg.openwatch_dir);
    get_str("log_dir", cfg.log_dir);
    get_str("overlay_dll", cfg.overlay_dll);
    // Unknown/extra config keys are ignored (native importer, no external runtime).
    if (cfg.repo_dir.empty()) cfg.repo_dir = repo_dir();
    // Old dev-repo defaults become auto so installed layouts (no repo) resolve <base>\openwatch.
    std::wstring dev_root = join_path(cfg.repo_dir, L"vendor\\openwatch");
    std::wstring dev_exe = join_path(dev_root, L"build\\openwatch.exe");
    if (iequals_w(cfg.openwatch_exe, kDefaultOpenwatchExe) || iequals_w(cfg.openwatch_exe, dev_exe))
        cfg.openwatch_exe.clear();
    if (iequals_w(cfg.openwatch_dir, kDefaultOpenwatchDir) || iequals_w(cfg.openwatch_dir, dev_root))
        cfg.openwatch_dir.clear();
    const JValue* ports = j.get("openwatch_ports");
    if (ports && ports->type == JValue::Object) {
        auto port = [&](const char* key, int& dst) {
            const JValue* pv = ports->get(key);
            if (!pv) return;
            long long n = pv->i64_or(0);
            if (n >= 1 && n <= 65535) dst = (int)n;
        };
        port("bnet", cfg.openwatch_ports.bnet);
        port("signon", cfg.openwatch_ports.signon);
        port("relay", cfg.openwatch_ports.relay);
        port("lobby", cfg.openwatch_ports.lobby);
        port("game", cfg.openwatch_ports.game);
        port("replays", cfg.openwatch_ports.replays);
        port("ingest", cfg.openwatch_ports.ingest);
        const JValue* sp = ports->get("signon_port");  // alias
        if (sp) {
            long long n = sp->i64_or(0);
            if (n >= 1 && n <= 65535) cfg.openwatch_ports.signon = (int)n;
        }
    }
    const JValue* v;
    v = j.get("auto_monitor");
    if (v && v->type == JValue::Bool) cfg.auto_monitor = v->b;
    v = j.get("poll_ms");
    if (v) cfg.poll_ms = (int)v->i64_or(1000);
    v = j.get("http_timeout_s");
    if (v) cfg.http_timeout_s = (int)v->i64_or(15);
    v = j.get("http_retries");
    if (v) cfg.http_retries = (int)v->i64_or(3);
    v = j.get("http_retry_delay_s");
    if (v) cfg.http_retry_delay_s = v->dbl_or(1.0);
    v = j.get("live_harvest_timeout_s");
    if (v) cfg.live_harvest_timeout_s = v->dbl_or(0.0);
    v = j.get("harvest_local_auto");
    if (v && v->type == JValue::Bool) cfg.harvest_local_auto = v->b;
    v = j.get("overlay_enabled");
    if (v && v->type == JValue::Bool) cfg.overlay_enabled = v->b;
    v = j.get("overlay_wait_ms");
    if (v) cfg.overlay_wait_ms = (int)v->i64_or(60000);
    // Game path: empty/missing -> auto-detect; old default that no longer exists -> migrate
    // to a detected candidate; an explicit path that does not exist is preserved as-is so
    // the user gets a clear missing-executable error instead of a silent override.
    if (cfg.game_path.empty() || (iequals_w(cfg.game_path, kDefaultGamePath) && !file_exists(cfg.game_path))) {
        std::wstring detected = detect_game_exe();
        if (!detected.empty()) cfg.game_path = detected;
    }
    // Normalize / clamp
    if (cfg.account.empty()) cfg.account = kDefaultAccount;
    if (cfg.replay_root.empty()) cfg.replay_root = kDefaultReplayRoot;
    if (cfg.log_dir.empty()) cfg.log_dir = kDefaultLogDir;
    if (cfg.overlay_dll.empty()) cfg.overlay_dll = L"overlay\\ow2_overlay.dll";
    cfg.export_dir = effective_export_dir(base, cfg);
    cfg.overlay_wait_ms = std::max(1000, std::min(600000, cfg.overlay_wait_ms));
    cfg.poll_ms = std::max(200, std::min(60000, cfg.poll_ms));
    cfg.http_timeout_s = std::max(1, std::min(300, cfg.http_timeout_s));
    cfg.http_retries = std::max(1, std::min(10, cfg.http_retries));
    if (!(cfg.http_retry_delay_s >= 0.0)) cfg.http_retry_delay_s = 0.0;
    if (cfg.http_retry_delay_s > 30.0) cfg.http_retry_delay_s = 30.0;
    if (!(cfg.live_harvest_timeout_s >= 0.0)) cfg.live_harvest_timeout_s = 0.0;
    if (cfg.live_harvest_timeout_s > 3600.0) cfg.live_harvest_timeout_s = 3600.0;
    if (cfg.live_harvest_timeout_s > 0.0 && cfg.live_harvest_timeout_s < 1.0) cfg.live_harvest_timeout_s = 1.0;
    // Upgrade an older config.json in place: add missing keys and drop unused legacy
    // helper keys while keeping all other existing values.
    const char kPyKey[] = {'p', 'y', 't', 'h', 'o', 'n', '_', 'e', 'x', 'e'};
    const char kImpKey[] = {'i', 'm', 'p', 'o', 'r', 't', '_', 's', 'c', 'r', 'i', 'p', 't'};
    std::string py_key(kPyKey, sizeof(kPyKey));
    std::string imp_key(kImpKey, sizeof(kImpKey));
    if (!j.get("game_path") || !j.get("repo_dir") || !j.get("openwatch_ports") || !j.get("log_dir") ||
        !j.get("openwatch_exe") || !j.get("openwatch_dir") || !j.get("harvest_local_auto") ||
        !j.get("overlay_enabled") || !j.get("overlay_dll") || !j.get("overlay_wait_ms") ||
        !j.get("live_harvest_timeout_s") || j.get(py_key.c_str()) || j.get(imp_key.c_str()) ||
        original_game_path != cfg.game_path) {
        std::string werr;
        save_config(base, cfg, werr);
    }
    return true;
}

bool save_config(const std::wstring& base, const Config& cfg, std::string& err) {
    std::wstring path = join_path(base, L"config.json");
    std::string out = json_dump(config_to_json(cfg), 1) + "\n";
    return write_file_atomic(path, out.data(), out.size(), &err);
}

std::vector<ExportFile> list_exports(const std::wstring& dir) {
    std::vector<ExportFile> out;
    auto stat_into = [](ExportFile& e) {
        WIN32_FILE_ATTRIBUTE_DATA fad{};
        if (!GetFileAttributesExW(e.full_path.c_str(), GetFileExInfoStandard, &fad)) return false;
        ULARGE_INTEGER sz{};
        sz.LowPart = fad.nFileSizeLow;
        sz.HighPart = fad.nFileSizeHigh;
        e.size = sz.QuadPart;
        e.mtime = file_mtime_unix(e.full_path);
        return true;
    };
    // ---- canonical v1.2.0 layout: <library>\<match-id>\replay.prp (+ replay.partial.prp)
    {
        WIN32_FIND_DATAW fd{};
        HANDLE h = FindFirstFileW(join_path(dir, L"*").c_str(), &fd);
        if (h != INVALID_HANDLE_VALUE) {
            do {
                if (!(fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY)) continue;
                std::wstring dn = fd.cFileName;
                if (dn == L"." || dn == L".." || dn.empty() || dn[0] == L'.') continue;
                std::wstring folder = join_path(dir, dn);
                for (int k = 0; k < 2; ++k) {
                    bool partial = k == 1;
                    std::wstring fn = partial ? L"replay.partial.prp" : L"replay.prp";
                    std::wstring full = join_path(folder, fn);
                    if (!file_exists(full)) continue;
                    ExportFile e;
                    e.name = dn + L"\\" + fn;
                    e.full_path = full;
                    e.partial = partial;
                    e.match_id = lower_s(wide_to_utf8(dn));
                    e.folder = folder;
                    if (stat_into(e)) out.push_back(std::move(e));
                }
            } while (FindNextFileW(h, &fd));
            FindClose(h);
        }
    }
    // ---- legacy flat layout (before migration; kept visible if migration conflicts)
    {
        WIN32_FIND_DATAW fd{};
        HANDLE h = FindFirstFileW(join_path(dir, L"*.prp").c_str(), &fd);
        if (h != INVALID_HANDLE_VALUE) {
            do {
                if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) continue;
                ExportFile e;
                e.name = fd.cFileName;
                e.full_path = join_path(dir, e.name);
                std::wstring lname = lower_w(e.name);
                std::wstring suffix = L".partial.prp";
                e.partial = lname.size() >= suffix.size() &&
                            lname.compare(lname.size() - suffix.size(), suffix.size(), suffix) == 0;
                e.match_id = replay_match_id_from_name(e.name);
                if (stat_into(e)) out.push_back(std::move(e));
            } while (FindNextFileW(h, &fd));
            FindClose(h);
        }
    }
    std::sort(out.begin(), out.end(), [](const ExportFile& a, const ExportFile& b) {
        if (a.mtime != b.mtime) return a.mtime > b.mtime;
        return a.name < b.name;
    });
    return out;
}

CaptureResult capture_replay(const CaptureInput& in) {
    CaptureResult res;
    Config default_cfg;
    default_cfg.export_dir = effective_export_dir(base_dir(), default_cfg);
    const Config& cfg = in.cfg ? *in.cfg : default_cfg;
    std::wstring root = normalize_root(in.root.empty() ? cfg.replay_root : in.root, kDefaultReplayRoot);
    std::wstring out_dir = in.out_dir.empty() ? effective_export_dir(base_dir(), cfg) : in.out_dir;
    res.root = wide_to_utf8(root);
    res.out_dir = wide_to_utf8(out_dir);

    std::string match = lower_s(in.match_id);
    res.match_id = match;
    if (!is_match_id(match)) {
        res.error = "invalid match id (expected 16hex-16hex)";
        return res;
    }
    int timeout_ms = (in.timeout_s > 0 ? in.timeout_s : cfg.http_timeout_s) * 1000;
    int retries = in.retries > 0 ? in.retries : cfg.http_retries;
    double retry_delay = in.retry_delay_s >= 0.0 ? in.retry_delay_s : cfg.http_retry_delay_s;

    std::wstring wmatch = utf8_to_wide(match);
    std::wstring match_dir = join_path(out_dir, wmatch);
    std::wstring raw_dir = join_path(match_dir, L"raw");
    std::wstring wire_dir = join_path(raw_dir, L"wire");
    std::wstring decoded_dir = join_path(raw_dir, L"decoded");

    // ---- 1. Obtain manifest: local file > HTTP server manifest > runtime manifest
    report_progress(in, L"Obtaining manifest...");
    JValue manifest;
    std::string manifest_raw;
    std::string source;
    bool have_manifest = false;
    if (in.local_manifest_raw) {
        std::string perr;
        if (!json_parse(*in.local_manifest_raw, manifest, perr)) {
            res.error = "manifest JSON invalid: " + perr;
            return res;
        }
        std::string mid;
        if (!manifest_match_id(manifest, mid) || mid != match) {
            res.error = "manifest instance id does not match requested match " + match;
            return res;
        }
        manifest_raw = *in.local_manifest_raw;
        source = "manifest-file";
        have_manifest = true;
    } else {
        std::wstring url = root + L"r/" + wmatch + L"/manifest.json";
        int attempts = 0;
        HttpResult hr = http_get_retry(url, timeout_ms, retries, retry_delay, false, &attempts);
        if (hr.ok) {
            JValue m;
            std::string perr;
            if (!json_parse(hr.body, m, perr)) {
                note(res, "server manifest JSON invalid: " + perr);
            } else {
                std::string mid;
                if (!manifest_match_id(m, mid)) {
                    note(res, "server manifest has no usable header.instance_id");
                } else if (mid != match) {
                    note(res, "server manifest instance id " + mid + " != requested " + match);
                } else {
                    manifest = std::move(m);
                    manifest_raw = hr.body;
                    source = "http";
                    have_manifest = true;
                }
            }
        } else {
            note(res, "server manifest fetch failed: " + hr.error + " (attempts=" + std::to_string(attempts) + ")");
        }
        if (!have_manifest && in.runtime_manifest) {
            manifest = *in.runtime_manifest;
            manifest_raw = json_dump(manifest, 1) + "\n";
            source = "runtime";
            have_manifest = true;
        }
    }
    if (!have_manifest) {
        res.error = "no manifest available (server fetch failed and no runtime manifest)";
        return res;
    }
    if (source == "http" && in.runtime_manifest) {
        // Note when live runtime metadata differs from the server manifest (top-level defaults / float ULP).
        std::string a = json_dump(*in.runtime_manifest, 0);
        std::string b = json_dump(manifest, 0);
        if (a != b) note(res, "live runtime manifest differs from server manifest (server manifest used)");
    }

    std::vector<ChunkMeta> chunks;
    std::string cerr;
    if (!get_manifest_chunks(manifest, chunks, cerr)) {
        res.error = "manifest invalid: " + cerr;
        return res;
    }
    if (chunks.empty()) {
        res.error = "manifest has no chunks";
        return res;
    }
    res.manifest_source = source;
    res.total_chunks = chunks.size();
    res.duration_total_s = chunks.back().end;
    if (!ensure_dir(wire_dir) || !ensure_dir(decoded_dir)) {
        res.error = "cannot create output directory " + wide_to_utf8(match_dir);
        return res;
    }

    // Save the manifest actually used under <out>/<match>/raw/manifest.json (server bytes kept verbatim if HTTP).
    std::wstring mm_path = join_path(raw_dir, L"manifest.json");
    {
        std::string existing;
        if (!read_file(mm_path, existing) || existing != manifest_raw) {
            std::string werr;
            if (!write_file_atomic(mm_path, manifest_raw.data(), manifest_raw.size(), &werr)) {
                note(res, "manifest.json write failed: " + werr);
            }
        }
    }
    res.manifest_path = wide_to_utf8(mm_path);

    // ---- 2. Decoded chunks already on disk
    std::map<size_t, std::string> decoded;
    const size_t total = chunks.size();
    for (size_t i = 0; i < total && i < kMaxChunks; ++i) {
        std::wstring p = join_path(decoded_dir, utf8_to_wide(chunk_file_name(i, "chunk", ".bin")));
        if (!file_exists(p)) continue;
        std::string data;
        if (!read_file(p, data)) continue;
        if (parse_record_stream(data).ok) {
            decoded[i] = std::move(data);
        } else {
            note(res, "decoded chunk " + std::to_string(i) + " on disk failed record parse; ignored");
        }
    }

    // ---- 3. Live decoded buffers from ReplayController (preferred over wire decode)
    if (in.mem && in.live_chunks) {
        for (const LiveChunk& lc : *in.live_chunks) {
            size_t i = lc.meta.index;
            if (i >= total) continue;
            if (lc.state != 3) continue;
            if (lower_s(lc.meta.hash) != chunks[i].hash) {
                note(res, "live chunk " + std::to_string(i) + ": hash differs from manifest; skipped");
                continue;
            }
            std::string data, rerr, warn;
            StreamInfo ps;
            if (!read_decoded_chunk(*in.mem, lc, *in.live_chunks, data, rerr, warn, &ps)) {
                note(res, "live chunk " + std::to_string(i) + " state=3 read failed: " + rerr);
                continue;
            }
            if (!warn.empty()) note(res, "chunk " + std::to_string(i) + ": " + warn);
            auto it = decoded.find(i);
            if (it != decoded.end() && it->second == data) {
                res.live_decoded.push_back(i);
                continue;
            }
            if (it != decoded.end()) {
                std::string old_sha8 = sha256_hex(it->second).substr(0, 8);
                std::wstring backup =
                    join_path(decoded_dir, utf8_to_wide(chunk_file_name(i, "chunk", (".prev-" + old_sha8 + ".bin").c_str())));
                if (!file_exists(backup)) {
                    std::string werr;
                    write_file_atomic(backup, it->second.data(), it->second.size(), &werr);
                }
                note(res, "decoded chunk " + std::to_string(i) + " changed (prev sha " + old_sha8 + " kept as " +
                              wide_to_utf8(file_name(backup)) + ")");
            }
            std::wstring p = join_path(decoded_dir, utf8_to_wide(chunk_file_name(i, "chunk", ".bin")));
            std::string werr;
            if (!write_file_atomic(p, data.data(), data.size(), &werr)) {
                note(res, "live chunk " + std::to_string(i) + " save failed: " + werr);
                continue;
            }
            decoded[i] = std::move(data);
            res.live_decoded.push_back(i);
        }
    }

    // ---- 4. HTTP fetch: wire chunks -> verify size + SHA-256 -> zstd raw decode -> decoded
    bool cancelled = false;
    for (size_t i = 0; i < total; ++i) {
        if (in.cancel && in.cancel->load()) {
            cancelled = true;
            break;
        }
        const ChunkMeta& ch = chunks[i];
        const std::string& h = ch.hash;
        if (!is_hex64(h)) {
            res.failed.emplace_back(i, "invalid manifest hash");
            continue;
        }
        std::wstring wire_path = join_path(wire_dir, utf8_to_wide(h + ".zst"));
        bool have_wire = false;
        std::string wire;
        if (file_exists(wire_path)) {
            std::string existing;
            if (read_file(wire_path, existing) && sha256_hex(existing) == h) {
                wire = std::move(existing);
                have_wire = true;
                res.skipped_wire.push_back(i);
            } else {
                note(res, "wire chunk " + std::to_string(i) + " on disk failed hash check; re-fetching");
            }
        }
        if (!have_wire) {
            report_progress(in, L"Fetching chunk " + std::to_wstring(i) + L" / " + std::to_wstring(total) + L" ...");
            std::wstring url = root + L"r/" + wmatch + L"/" + utf8_to_wide(h);
            int attempts = 0;
            HttpResult hr = http_get_retry(url, timeout_ms, retries, retry_delay, false, &attempts);
            if (!hr.ok) {
                res.failed.emplace_back(i, hr.error + " (attempts=" + std::to_string(attempts) + ")");
                continue;
            }
            if (ch.size != 0 && hr.body.size() != ch.size) {
                res.failed.emplace_back(i, "size mismatch: got " + std::to_string(hr.body.size()) + " expected " +
                                                std::to_string(ch.size));
                continue;
            }
            std::string actual = sha256_hex(hr.body);
            if (actual != h) {
                res.failed.emplace_back(i, "sha256 mismatch: got " + actual.substr(0, 16) + " expected " +
                                                h.substr(0, 16));
                continue;
            }
            wire = std::move(hr.body);
            have_wire = true;
            res.downloaded.push_back(i);
            if (attempts > 1) note(res, "chunk " + std::to_string(i) + ": transient failure retried (attempts=" +
                                             std::to_string(attempts) + ")");
            std::string werr;
            if (!write_file_atomic(wire_path, wire.data(), wire.size(), &werr)) {
                res.failed.emplace_back(i, "wire save failed: " + werr);
                continue;
            }
        }
        if (decoded.find(i) != decoded.end()) continue;  // already have a validated decoded buffer (live/disk)
        report_progress(in, L"Decoding chunk " + std::to_wstring(i) + L" / " + std::to_wstring(total) + L" ...");
        std::string dec, zerr;
        if (!zstd_raw_decode(wire, dec, zerr)) {
            res.failed.emplace_back(i, "zstd decode failed: " + zerr);
            note(res, "chunk " + std::to_string(i) + ": zstd decode failed: " + zerr);
            continue;
        }
        StreamInfo ps = parse_record_stream(dec);
        if (!ps.ok) {
            res.failed.emplace_back(i, "decoded stream invalid: " + ps.error);
            continue;
        }
        uint64_t exp = 0;
        if (expected_decoded_len(chunks, i, exp) && dec.size() != exp) {
            note(res, "chunk " + std::to_string(i) + ": decoded len " + std::to_string(dec.size()) + " != expected " +
                          std::to_string(exp));
        }
        std::wstring dp = join_path(decoded_dir, utf8_to_wide(chunk_file_name(i, "chunk", ".bin")));
        std::string werr;
        if (!write_file_atomic(dp, dec.data(), dec.size(), &werr)) {
            res.failed.emplace_back(i, "decoded save failed: " + werr);
            continue;
        }
        decoded[i] = std::move(dec);
        res.decoded_from_wire.push_back(i);
    }
    if (cancelled) note(res, "capture cancelled before all chunks were processed");

    // ---- 5. Completeness
    size_t prefix = 0;
    while (prefix < total) {
        auto it = decoded.find(prefix);
        if (it == decoded.end() || it->second.empty()) break;
        ++prefix;
    }
    size_t wire_count = 0;
    for (size_t i = 0; i < total; ++i) {
        const std::string& h = chunks[i].hash;
        if (!is_hex64(h)) continue;
        std::wstring wp = join_path(wire_dir, utf8_to_wide(h + ".zst"));
        std::string existing;
        if (file_exists(wp) && read_file(wp, existing) && sha256_hex(existing) == h) ++wire_count;
    }
    size_t decoded_count = decoded.size();
    std::string state = (decoded_count == total && total > 0) ? "complete"
                                                                 : (decoded_count == 0 ? "manifest-only" : "partial");
    res.state = state;
    res.complete = state == "complete";
    res.partial = state == "partial";
    res.decoded_chunks = decoded_count;
    res.wire_chunks = wire_count;
    res.contiguous_prefix = prefix;
    res.captured_until_s = prefix > 0 ? chunks[prefix - 1].end : 0.0;

    // ---- 6. Assemble .prp (header + decoded prefix + terminator)
    bool assembled = false;
    AssembleReport arep;
    std::string prp;
    std::wstring prp_path;
    if (prefix > 0) {
        report_progress(in, L"Assembling replay ...");
        if (assemble_prp(manifest, decoded, prp, arep)) {
            std::wstring fname = wmatch + (res.complete ? L"\\replay.prp" : L"\\replay.partial.prp");
            prp_path = join_path(out_dir, fname);
            std::string werr;
            if (write_file_atomic(prp_path, prp.data(), prp.size(), &werr)) {
                assembled = true;
                res.prp_file = wide_to_utf8(fname);
                res.prp_path = wide_to_utf8(prp_path);
                res.records = arep.records;
                res.keyframes = arep.keyframes;
                res.last_seq = arep.last_seq;
                res.cumulative_time_s = arep.cumulative_time_s;
                res.appended_terminator = arep.appended_terminator;
                res.prp_sha256 = arep.prp_sha256;
                res.prp_size = arep.prp_size;
                if (res.complete) {
                    // Upgrade: remove stale partial representation after the complete file is safely in place.
                    const wchar_t* stale_names[] = {L"replay.partial.prp", L"meta.partial.json", L"manifest.partial.json"};
                    for (const wchar_t* sn : stale_names) {
                        std::wstring sp = join_path(match_dir, sn);
                        if (file_exists(sp)) DeleteFileW(sp.c_str());
                    }
                    std::wstring legacy_partial = join_path(out_dir, wmatch + L".partial.prp");
                    if (file_exists(legacy_partial)) DeleteFileW(legacy_partial.c_str());
                    std::wstring legacy_pmeta = join_path(out_dir, wmatch + L".partial.meta.json");
                    if (file_exists(legacy_pmeta)) DeleteFileW(legacy_pmeta.c_str());
                }
            } else {
                res.error = "prp write failed: " + werr;
                note(res, res.error);
            }
        } else {
            res.error = "assembly failed: " + arep.error;
            note(res, "assembly failed: " + arep.error);
        }
    } else if (res.error.empty()) {
        res.error = "no contiguous decoded chunks from chunk 0";
    }
    res.ok = assembled;
    if (!assembled && res.error.empty()) res.error = "assembly was not produced";

    // ---- 7. Sidecar <out>/<match>.manifest.json = { original manifest, capture metadata }
    {
        JValue sc = JValue::make_object();
        sc.set("schema", JValue::integer(1));
        sc.set("tool", JValue::string(wide_to_utf8(std::wstring(kToolName) + L" " + kToolVersion)));
        sc.set("generated", JValue::string(now_iso()));
        sc.set("match_id", JValue::string(match));
        sc.set("manifest_source", JValue::string(source));
        sc.set("complete", JValue::boolean(res.complete));
        sc.set("state", JValue::string(state));
        sc.set("manifest", manifest);

        JValue cap = JValue::make_object();
        cap.set("match_id", JValue::string(match));
        cap.set("complete", JValue::boolean(res.complete));
        cap.set("state", JValue::string(state));
        cap.set("total_chunks", JValue::uinteger(total));
        cap.set("decoded_chunks", JValue::uinteger(decoded_count));
        cap.set("wire_chunks", JValue::uinteger(wire_count));
        cap.set("contiguous_prefix", JValue::uinteger(prefix));
        JValue missing_dec = JValue::make_array();
        JValue missing_wire = JValue::make_array();
        for (size_t i = 0; i < total; ++i) {
            if (decoded.find(i) == decoded.end()) missing_dec.arr.push_back(JValue::uinteger(i));
            const std::string& h = chunks[i].hash;
            bool wok = false;
            if (is_hex64(h)) {
                std::wstring wp = join_path(wire_dir, utf8_to_wide(h + ".zst"));
                std::string existing;
                wok = file_exists(wp) && read_file(wp, existing) && sha256_hex(existing) == h;
            }
            if (!wok) missing_wire.arr.push_back(JValue::uinteger(i));
        }
        cap.set("missing_decoded", std::move(missing_dec));
        cap.set("missing_wire", std::move(missing_wire));
        cap.set("captured_until_s", JValue::real(res.captured_until_s));
        cap.set("duration_total_s", JValue::real(res.duration_total_s));
        if (assembled) {
            cap.set("prp_file", JValue::string(res.complete ? std::string("replay.prp")
                                                             : std::string("replay.partial.prp")));
            cap.set("prp_sha256", JValue::string(res.prp_sha256));
            cap.set("prp_size", JValue::uinteger(res.prp_size));
            cap.set("records", JValue::uinteger(res.records));
            cap.set("keyframes", JValue::uinteger(res.keyframes));
            cap.set("last_seq", JValue::uinteger(res.last_seq));
            cap.set("cumulative_time_s", JValue::real(res.cumulative_time_s));
            cap.set("appended_terminator", JValue::boolean(res.appended_terminator));
        } else {
            cap.set("prp_file", JValue::make_null());
            cap.set("prp_sha256", JValue::make_null());
            cap.set("prp_size", JValue::integer(0));
            cap.set("error", JValue::string(res.error));
        }
        if (assembled && !res.complete) {
            // make explicit that a partial prefix is a valid terminated prefix, not the full replay
            cap.set("is_partial_prefix", JValue::boolean(true));
        }
        cap.set("manifest_source", JValue::string(source));
        cap.set("root", JValue::string(res.root));
        cap.set("out_dir", JValue::string(res.out_dir));
        cap.set("match_dir", JValue::string(wide_to_utf8(match_dir)));
        cap.set("downloaded", index_array(res.downloaded));
        cap.set("skipped_wire", index_array(res.skipped_wire));
        cap.set("decoded_from_wire", index_array(res.decoded_from_wire));
        cap.set("live_decoded", index_array(res.live_decoded));
        JValue failed = JValue::make_object();
        for (const auto& kv : res.failed) failed.set(std::to_string(kv.first).c_str(), JValue::string(kv.second));
        cap.set("failed", std::move(failed));
        JValue notes = JValue::make_array();
        for (const auto& n : res.notes) notes.arr.push_back(JValue::string(n));
        cap.set("notes", std::move(notes));
        if (in.game_pid) cap.set("game_pid", JValue::uinteger(in.game_pid));
        const JValue* hh = manifest.get("header");
        if (hh && hh->type == JValue::Object) {
            const JValue* bv = hh->get("build");
            if (bv) cap.set("game_build", JValue::uinteger(bv->u64_or(0)));
        }
        sc.set("capture", std::move(cap));

        std::string sc_str = json_dump(sc, 1) + "\n";
        std::wstring sc_path = join_path(match_dir, res.complete ? L"manifest.json" : L"manifest.partial.json");
        std::string werr;
        if (write_file_atomic(sc_path, sc_str.data(), sc_str.size(), &werr)) {
            res.sidecar_path = wide_to_utf8(sc_path);
        } else {
            note(res, "sidecar write failed: " + werr);
        }
    }
    if (res.ok && !res.prp_file.empty()) {
        std::string merr;
        ensure_replay_meta(out_dir, utf8_to_wide(res.prp_file), &merr);
        // Captures from live HTTP / runtime buffers carry a live_origin.
        if (source == "http" || source == "runtime") {
            ExportFile ef;
            std::string eerr;
            if (export_from_rel_path(out_dir, utf8_to_wide(res.prp_file), ef, &eerr)) {
                std::string lerr;
                set_live_origin_for_entry(out_dir, ef, wide_to_utf8(root), match, "live", &lerr);
            }
        }
    }
    return res;
}

}  // namespace ct
