// live.cpp -- read-only live replay discovery + strict headless harvest.
#include "live.h"

#include <algorithm>
#include <cctype>
#include <cerrno>
#include <cmath>
#include <cstdarg>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <map>
#include <set>

#include "capture.h"
#include "http.h"
#include "json.h"
#include "memory.h"
#include "prp.h"
#include "replaymeta.h"
#include "sha256.h"
#include "util.h"
#include "zstdraw.h"

namespace ct {

namespace {

std::wstring wfmt(const wchar_t* f, ...) {
    wchar_t b[512];
    va_list ap;
    va_start(ap, f);
    _vsnwprintf_s(b, _countof(b), _TRUNCATE, f, ap);
    va_end(ap);
    return std::wstring(b);
}

std::string fmt(const char* f, ...) {
    char b[512];
    va_list ap;
    va_start(ap, f);
    _vsnprintf_s(b, sizeof(b), _TRUNCATE, f, ap);
    va_end(ap);
    return std::string(b);
}

bool is_hex_char(char c) {
    return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F');
}

bool hex16(const char* p) {
    for (int i = 0; i < 16; ++i)
        if (!is_hex_char(p[i])) return false;
    return true;
}

bool is_url_token_char(char c) {
    unsigned char u = (unsigned char)c;
    if (u <= 0x20 || u >= 0x7f) return false;
    if ((u >= '0' && u <= '9') || (u >= 'A' && u <= 'Z') || (u >= 'a' && u <= 'z')) return true;
    switch (c) {
        case '-': case '.': case '_': case '~': case ':': case '/': case '?': case '#':
        case '[': case ']': case '@': case '!': case '$': case '&': case '(': case ')':
        case '*': case '+': case ',': case ';': case '=': case '%':
            return true;
        default:
            return false;
    }
}

void add_count(std::vector<std::pair<std::string, int>>& v, const std::string& key) {
    for (auto& kv : v) {
        if (kv.first == key) {
            ++kv.second;
            return;
        }
    }
    v.emplace_back(key, 1);
}

// Parse "scheme://host:port/..." prefix into "scheme://host:port/" (with trailing slash).
bool url_root_prefix(const char* q, size_t len, std::string& out, int* port_out) {
    size_t scheme = 0;
    if (len >= 7 && memcmp(q, "http://", 7) == 0) scheme = 7;
    else if (len >= 8 && memcmp(q, "https://", 8) == 0) scheme = 8;
    else return false;
    size_t slash = scheme;
    while (slash < len && q[slash] != '/') ++slash;
    if (slash >= len) return false;
    // authority = q[scheme..slash)
    size_t colon = slash;
    for (size_t k = slash; k > scheme; --k) {
        if (q[k - 1] == ':') {
            colon = k - 1;
            break;
        }
    }
    if (colon <= scheme || colon >= slash) return false;
    size_t hostlen = colon - scheme;
    size_t portlen = slash - colon - 1;
    if (hostlen == 0 || portlen < 1 || portlen > 5) return false;
    for (size_t k = scheme; k < colon; ++k) {
        char c = q[k];
        unsigned char u = (unsigned char)c;
        bool ok = (u >= '0' && u <= '9') || (u >= 'A' && u <= 'Z') || (u >= 'a' && u <= 'z') || c == '.' || c == '-' ||
                  c == '_' || c == ':' || c == '[' || c == ']';
        if (!ok) return false;
    }
    long port = 0;
    for (size_t k = colon + 1; k < slash; ++k) {
        if (q[k] < '0' || q[k] > '9') return false;
        port = port * 10 + (q[k] - '0');
    }
    if (port < 1 || port > 65535) return false;
    out.assign(q, slash + 1);
    if (port_out) *port_out = (int)port;
    return true;
}

int root_port(const std::wstring& url) {
    size_t p = url.find(L"://");
    if (p == std::wstring::npos) return 0;
    p += 3;
    size_t slash = url.find(L'/', p);
    if (slash == std::wstring::npos) slash = url.size();
    size_t colon = url.rfind(L':', slash);
    if (colon == std::wstring::npos || colon < p || colon >= slash) return 0;
    int port = 0;
    for (size_t k = colon + 1; k < slash; ++k) {
        if (url[k] < L'0' || url[k] > L'9') return 0;
        port = port * 10 + (int)(url[k] - L'0');
        if (port > 65535) return 0;
    }
    return port;
}

std::wstring root_host(const std::wstring& url) {
    size_t p = url.find(L"://");
    if (p == std::wstring::npos) return std::wstring();
    p += 3;
    size_t slash = url.find(L'/', p);
    std::wstring auth = url.substr(p, slash == std::wstring::npos ? std::wstring::npos : slash - p);
    size_t colon = auth.rfind(L':');
    if (colon != std::wstring::npos) auth.resize(colon);
    return lower_w(auth);
}

bool is_replay_port(int port) { return port == 13728 || port == 23728; }

std::wstring human_mb(uint64_t bytes) {
    double mb = (double)bytes / 1048576.0;
    if (mb >= 100.0) return wfmt(L"%.0f MB", mb);
    if (mb >= 1.0) return wfmt(L"%.2f MB", mb);
    return wfmt(L"%.0f KB", (double)bytes / 1024.0);
}

std::string human_mb_utf8(uint64_t bytes) { return wide_to_utf8(human_mb(bytes)); }

bool read_first_bytes(const std::wstring& path, void* buf, size_t n) {
    HANDLE h = CreateFileW(path.c_str(), GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, nullptr,
                           OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return false;
    DWORD got = 0;
    BOOL ok = ReadFile(h, buf, (DWORD)n, &got, nullptr);
    CloseHandle(h);
    return ok && got == n;
}

// A previously exported file is only treated as a valid complete export when its sidecar
// says complete=true/state=complete and the .prp header matches the requested match.
bool export_is_complete(const std::wstring& prp, const std::wstring& sidecar, const std::string& match) {
    if (!file_exists(prp) || !file_exists(sidecar)) return false;
    std::string raw;
    if (!read_file(sidecar, raw)) return false;
    JValue j;
    std::string perr;
    if (!json_parse(raw, j, perr) || j.type != JValue::Object) return false;
    const JValue* c = j.get("complete");
    const JValue* st = j.get("state");
    if (!c || c->type != JValue::Bool || !c->b) return false;
    if (!st || st->type != JValue::String || st->s != "complete") return false;
    uint8_t hdr[kPrpHeaderSize];
    if (!read_first_bytes(prp, hdr, sizeof(hdr))) return false;
    PrpHeader ph{};
    std::string mid, herr;
    if (!parse_prp_header(hdr, sizeof(hdr), ph, mid, herr)) return false;
    return mid == match;
}

void sleep_cancelable(int ms, const std::atomic<bool>* cancel) {
    int left = ms;
    while (left > 0) {
        if (cancel && cancel->load()) return;
        int step = left > 50 ? 50 : left;
        Sleep((DWORD)step);
        left -= step;
    }
}

}  // namespace

// ---------------------------------------------------------------------------
// Memory hint extraction (pure)
// ---------------------------------------------------------------------------

void extract_live_hints(const char* data, size_t len, MemoryHints& out) {
    if (!data || len == 0) return;
    const char* end = data + len;

    // r/<16hex>-<16hex>/[manifest.json]
    const char* p = data;
    while (p < end) {
        const char* q = (const char*)memchr(p, 'r', (size_t)(end - p));
        if (!q) break;
        size_t rem = (size_t)(end - q);
        if (rem >= 36 && q[1] == '/' && q[18] == '-' && q[35] == '/' && hex16(q + 2) && hex16(q + 19)) {
            std::string id = lower_s(std::string(q + 2, 33));
            add_count(out.matches, id);
            if (rem >= 36 + 13 && memcmp(q + 36, "manifest.json", 13) == 0) add_count(out.manifest_refs, id);
            p = q + 35;
            continue;
        }
        p = q + 1;
    }

    // http(s)://host:port/ roots
    p = data;
    while (p < end) {
        const char* q = (const char*)memchr(p, 'h', (size_t)(end - p));
        if (!q) break;
        size_t rem = (size_t)(end - q);
        bool is_http = rem >= 7 && memcmp(q, "http://", 7) == 0;
        bool is_https = rem >= 8 && memcmp(q, "https://", 8) == 0;
        if (is_http || is_https) {
            size_t maxlen = rem < 260 ? rem : 260;
            size_t j = 0;
            while (j < maxlen && is_url_token_char(q[j])) ++j;
            std::string prefix;
            int port = 0;
            if (url_root_prefix(q, j, prefix, &port)) {
                add_count(out.roots, prefix);
                p = q + (j > 0 ? j : 1);
                continue;
            }
            p = q + (is_http ? 7 : 8);
            continue;
        }
        p = q + 1;
    }
}

void merge_hints(MemoryHints& dst, const MemoryHints& src) {
    for (const auto& kv : src.matches) {
        bool found = false;
        for (auto& d : dst.matches) {
            if (d.first == kv.first) {
                d.second += kv.second;
                found = true;
                break;
            }
        }
        if (!found) dst.matches.push_back(kv);
    }
    for (const auto& kv : src.roots) {
        bool found = false;
        for (auto& d : dst.roots) {
            if (d.first == kv.first) {
                d.second += kv.second;
                found = true;
                break;
            }
        }
        if (!found) dst.roots.push_back(kv);
    }
    for (const auto& kv : src.manifest_refs) {
        bool found = false;
        for (auto& d : dst.manifest_refs) {
            if (d.first == kv.first) {
                d.second += kv.second;
                found = true;
                break;
            }
        }
        if (!found) dst.manifest_refs.push_back(kv);
    }
}

// ---------------------------------------------------------------------------
// Manifest summary
// ---------------------------------------------------------------------------

ManifestInfo parse_manifest_info(const std::string& raw, const std::string& expect_match) {
    ManifestInfo mi;
    JValue m;
    std::string perr;
    if (!json_parse(raw, m, perr) || m.type != JValue::Object) {
        mi.error = "manifest JSON invalid" + (perr.empty() ? std::string() : ": " + perr);
        return mi;
    }
    std::string mid;
    if (!manifest_match_id(m, mid)) {
        mi.error = "manifest has no usable header.instance_id";
        return mi;
    }
    if (!expect_match.empty() && mid != expect_match) {
        mi.error = "manifest instance id " + mid + " != requested " + expect_match;
        return mi;
    }
    std::vector<ChunkMeta> chunks;
    std::string cerr;
    if (!get_manifest_chunks(m, chunks, cerr)) {
        mi.error = "manifest chunks invalid: " + cerr;
        return mi;
    }
    if (chunks.empty()) {
        mi.error = "manifest has no chunks";
        return mi;
    }
    mi.ok = true;
    mi.match_id = mid;
    mi.chunks = chunks.size();
    uint64_t wire = 0;
    for (const auto& c : chunks) wire += c.size;
    mi.wire_bytes = wire;
    mi.duration_s = chunks.back().end;
    const JValue* hh = m.get("header");
    if (hh && hh->type == JValue::Object) {
        if (const JValue* v = hh->get("build")) mi.build = (uint32_t)v->u64_or(0);
        if (const JValue* v = hh->get("map")) mi.map = (uint32_t)v->u64_or(0);
        if (const JValue* v = hh->get("mode")) mi.mode = (uint32_t)v->u64_or(0);
    }
    return mi;
}

std::wstring MapModeCatalog::map_label(uint32_t id) const {
    for (const auto& kv : maps)
        if (kv.first == id) return kv.second;
    return id ? (L"Map " + std::to_wstring(id)) : std::wstring(L"Unknown map");
}

std::wstring MapModeCatalog::mode_label(uint32_t id) const {
    for (const auto& kv : modes)
        if (kv.first == id) return kv.second;
    return id ? (L"Mode " + std::to_wstring(id)) : std::wstring(L"Unknown mode");
}

bool load_map_mode_catalog(const std::wstring& json_path, MapModeCatalog& out) {
    out = MapModeCatalog{};
    std::string raw;
    if (!read_file(json_path, raw) || raw.empty()) return false;
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB &&
        (unsigned char)raw[2] == 0xBF)
        raw.erase(0, 3);
    JValue j;
    std::string perr;
    if (!json_parse(raw, j, perr) || j.type != JValue::Object) return false;
    auto parse_low32 = [](const std::string& s, uint32_t& id) -> bool {
        if (s.empty()) return false;
        errno = 0;
        char* end = nullptr;
        const unsigned long long v = std::strtoull(s.c_str(), &end, 16);
        if (end == s.c_str() || errno != 0) return false;
        while (*end && std::isspace((unsigned char)*end)) ++end;
        if (*end) return false;
        id = (uint32_t)(v & 0xFFFFFFFFULL);
        return true;
    };
    auto add_unique = [](std::vector<std::pair<uint32_t, std::wstring>>& v, uint32_t id, const std::wstring& name) {
        if (name.empty()) return;
        for (const auto& kv : v)
            if (kv.first == id) return;
        v.emplace_back(id, name);
    };
    for (const auto& kv : j.obj) {
        if (kv.second.type != JValue::Object) continue;
        uint32_t map_id = 0;
        if (!parse_low32(kv.first, map_id)) continue;
        if (const JValue* nm = kv.second.get("name"); nm && nm->type == JValue::String)
            add_unique(out.maps, map_id, utf8_to_wide(nm->s));
        if (const JValue* modes = kv.second.get("modes"); modes && modes->type == JValue::Array) {
            for (const auto& me : modes->arr) {
                if (me.type != JValue::Array || me.arr.size() < 2) continue;
                if (me.arr[0].type != JValue::String || me.arr[1].type != JValue::String) continue;
                uint32_t mode_id = 0;
                if (!parse_low32(me.arr[0].s, mode_id)) continue;
                add_unique(out.modes, mode_id, utf8_to_wide(me.arr[1].s));
            }
        }
    }
    out.loaded = !out.maps.empty() || !out.modes.empty();
    return out.loaded;
}

double auto_harvest_deadline_s(uint64_t wire_bytes) {
    double pace = 1.5 * 1048576.0;
    double secs = std::ceil((double)wire_bytes / pace) + 10.0;
    return secs < 10.0 ? 10.0 : secs;
}

// ---------------------------------------------------------------------------
// Live scan
// ---------------------------------------------------------------------------

LiveScanResult scan_live_replays(const LiveScanOptions& opt) {
    LiveScanResult res;
    auto progress = [&](const std::wstring& s) {
        if (opt.progress) opt.progress(s);
    };
    auto cancelled = [&]() { return opt.cancel && opt.cancel->load(); };

    res.pid = opt.pid;
    if (res.pid == 0) {
        res.error = "no game PID specified";
        return res;
    }
    std::wstring mod = opt.module_name;
    if (mod.empty()) {
        const wchar_t* cands[] = {L"mygame.exe", L"Overwatch.exe", L"overwatch.exe"};
        for (const wchar_t* c : cands) {
            uint64_t b = 0, sz = 0;
            if (find_module(res.pid, c, b, sz)) {
                mod = c;
                break;
            }
        }
    }
    Target t;
    std::wstring err;
    if (mod.empty()) {
        res.error = "cannot determine game module for PID " + std::to_string(res.pid) +
                    " (pass --game PATH or configure game_path)";
        return res;
    }
    if (!t.open(res.pid, mod, &err)) {
        res.error = wide_to_utf8(err);
        return res;
    }
    res.module_name = mod;
    res.base = t.base;

    LARGE_INTEGER freq{}, t0{};
    QueryPerformanceFrequency(&freq);
    QueryPerformanceCounter(&t0);

    // Committed readable private/mapped regions (same filter as scan_controllers).
    std::vector<std::pair<uint64_t, uint64_t>> wanted;
    {
        uint64_t addr = 0x10000;
        MEMORY_BASIC_INFORMATION mbi{};
        while (addr < 0x7FFFFFFFFFFFull) {
            if (cancelled()) break;
            SIZE_T q = VirtualQueryEx(t.h, (LPCVOID)(uintptr_t)addr, &mbi, sizeof(mbi));
            if (q == 0) break;
            uint64_t rbase = (uint64_t)(uintptr_t)mbi.BaseAddress;
            uint64_t rsize = (uint64_t)mbi.RegionSize;
            if (rsize == 0) break;
            DWORD prot = mbi.Protect & 0xFF;
            bool readable =
                prot == 0x02 || prot == 0x04 || prot == 0x08 || prot == 0x20 || prot == 0x40 || prot == 0x80;
            bool want = mbi.State == MEM_COMMIT && (mbi.Type == MEM_PRIVATE || mbi.Type == MEM_MAPPED) && readable &&
                        !(mbi.Protect & 0x100) && !(mbi.Protect & 0x200);
            if (want) wanted.emplace_back(rbase, rsize);
            uint64_t next = rbase + rsize;
            if (next <= addr) break;
            addr = next;
        }
    }
    res.regions = wanted.size();
    uint64_t planned = 0;
    for (const auto& rg : wanted) planned += rg.second;

    MemoryHints hints;
    uint64_t total_bytes = 0;
    ULONGLONG last_post = GetTickCount64();
    const size_t kBlock = 4u * 1024 * 1024;
    const size_t kCarry = 300;
    progress(wfmt(L"Scanning game memory (read-only)… 0.0 / %.1f GB", (double)planned / 1073741824.0));

    for (const auto& rg : wanted) {
        if (cancelled()) break;
        uint64_t rbase = rg.first, rsize = rg.second;
        std::string carry;
        for (uint64_t off = 0; off < rsize;) {
            if (cancelled()) break;
            size_t n = (size_t)std::min<uint64_t>(kBlock, rsize - off);
            std::string d = t.read_bytes(rbase + off, n);
            off += n;
            if (d.empty()) {
                carry.clear();
                continue;
            }
            total_bytes += d.size();
            if (!carry.empty()) {
                std::string blob;
                blob.reserve(carry.size() + d.size());
                blob += carry;
                blob += d;
                extract_live_hints(blob.data(), blob.size(), hints);
                carry.assign(blob.data() + blob.size() - std::min<size_t>(kCarry, blob.size()),
                             std::min<size_t>(kCarry, blob.size()));
            } else {
                extract_live_hints(d.data(), d.size(), hints);
                carry.assign(d.data() + d.size() - std::min<size_t>(kCarry, d.size()),
                             std::min<size_t>(kCarry, d.size()));
            }
            ULONGLONG now = GetTickCount64();
            if (now - last_post >= 200) {
                last_post = now;
                progress(wfmt(L"Scanning game memory (read-only)… %.1f / %.1f GB",
                              (double)total_bytes / 1073741824.0, (double)planned / 1073741824.0));
            }
        }
    }
    LARGE_INTEGER t1{};
    QueryPerformanceCounter(&t1);
    res.scan_sec = freq.QuadPart ? (double)(t1.QuadPart - t0.QuadPart) / (double)freq.QuadPart : 0.0;
    res.mb_scanned = (double)total_bytes / 1048576.0;
    if (cancelled()) {
        res.cancelled = true;
        res.error = "cancelled";
        return res;
    }

    for (const auto& kv : hints.manifest_refs) {
        std::string s = "r/" + kv.first + "/manifest.json";
        for (int i = 0; i < kv.second; ++i) res.controller_sources.push_back(s);
    }

    // ---- candidate roots in probe order
    std::vector<std::pair<std::string, int>> observed = hints.roots;
    std::sort(observed.begin(), observed.end(), [](const auto& a, const auto& b) {
        if (a.second != b.second) return a.second > b.second;
        return a.first < b.first;
    });
    for (const auto& kv : observed) res.roots_observed.push_back(kv.first);

    std::set<std::wstring> seen;
    auto add_root = [&](const std::wstring& raw, int hits, const char* source) {
        if (raw.empty()) return;
        std::wstring n = normalize_root(raw, kDefaultReplayRoot);
        std::wstring key = lower_w(n);
        while (key.size() > 1 && key.back() == L'/') key.pop_back();
        if (seen.count(key)) return;
        seen.insert(key);
        LiveRoot lr;
        lr.url = n;
        lr.memory_hits = hits;
        lr.source = source;
        res.roots.push_back(std::move(lr));
    };
    for (const auto& kv : observed) {
        std::wstring w = utf8_to_wide(kv.first);
        if (is_replay_port(root_port(w))) add_root(w, kv.second, "memory");
    }
    for (const auto& r : opt.extra_roots) add_root(r, 0, "config");
    add_root(L"http://127.0.0.1:13728/", 0, "fallback");
    add_root(L"http://127.0.0.1:23728/", 0, "fallback");
    for (const auto& kv : observed) {
        if (res.roots.size() >= 12) break;
        std::wstring w = utf8_to_wide(kv.first);
        int port = root_port(w);
        if (is_replay_port(port) || port == 80 || port == 443) continue;
        if (root_host(w).find(L"blizzard") != std::wstring::npos) continue;
        add_root(w, kv.second, "memory");
    }

    // ---- unique matches (prefer controller/open replay refs, then hit count)
    struct MC {
        std::string id;
        int hits = 0;
        bool mref = false;
    };
    std::map<std::string, MC> mm;
    for (const auto& kv : hints.matches) {
        MC mc;
        mc.id = kv.first;
        mc.hits = kv.second;
        mm[kv.first] = mc;
    }
    for (const auto& kv : hints.manifest_refs) {
        auto it = mm.find(kv.first);
        if (it == mm.end()) {
            MC mc;
            mc.id = kv.first;
            mm[kv.first] = mc;
            it = mm.find(kv.first);
        }
        it->second.mref = true;
        it->second.hits += kv.second;
    }
    std::vector<MC> order;
    for (const auto& kv : mm) order.push_back(kv.second);
    for (const auto& mc : order) res.match_hits += (size_t)std::max(0, mc.hits);
    std::sort(order.begin(), order.end(), [](const MC& a, const MC& b) {
        if (a.mref != b.mref) return a.mref > b.mref;
        if (a.hits != b.hits) return a.hits > b.hits;
        return a.id < b.id;
    });

    size_t idx = 0;
    for (const auto& mc : order) {
        ++idx;
        if (cancelled()) {
            res.cancelled = true;
            res.error = "cancelled";
            return res;
        }
        progress(L"Verifying replay " + std::to_wstring(idx) + L"/" + std::to_wstring(order.size()) +
                 L" via manifest.json…");
        LiveMatch m;
        m.match_id = mc.id;
        m.memory_hits = mc.hits;
        m.manifest_ref = mc.mref;
        bool saw_404 = false;
        std::string last_err;
        bool verified_via_local = false;
        std::wstring wmid = utf8_to_wide(mc.id);
        // Probe non-local roots first; local Play Offline roots are only probed to detect
        // (and then exclude) store content, never reported as live matches.
        for (int pass = 0; pass < 2 && !m.verified; ++pass) {
            const bool local_pass = pass == 1;
            for (const auto& r : res.roots) {
                if (cancelled()) break;
                const std::string root_utf8 = wide_to_utf8(r.url);
                const bool is_local = is_local_offline_root(root_utf8);
                if (is_local != local_pass) continue;
                std::wstring url = r.url + L"r/" + wmid + L"/manifest.json";
                int probe_ms = opt.probe_timeout_ms > 0 ? opt.probe_timeout_ms : 3000;
                HttpGetOptions ho;
                ho.timeout_ms = probe_ms;
                ho.hard_deadline_tick = GetTickCount64() + (ULONGLONG)probe_ms;
                ho.cancel = opt.cancel;
                HttpResult hr = http_get_ex(url, ho);
                if (hr.ok) {
                    ManifestInfo mi = parse_manifest_info(hr.body, mc.id);
                    if (mi.ok) {
                        m.verified = true;
                        m.status = "verified";
                        m.root = root_utf8;
                        m.chunks = mi.chunks;
                        m.wire_bytes = mi.wire_bytes;
                        m.duration_s = mi.duration_s;
                        m.build = mi.build;
                        m.map = mi.map;
                        m.mode = mi.mode;
                        m.error.clear();
                        verified_via_local = is_local;
                        break;
                    }
                    last_err = "invalid manifest: " + mi.error;
                } else {
                    if (hr.status == 404) saw_404 = true;
                    last_err = hr.error.empty() ? ("HTTP " + std::to_string(hr.status)) : hr.error;
                }
            }
        }
        if (cancelled()) {
            res.cancelled = true;
            res.error = "cancelled";
            return res;
        }
        if (verified_via_local) {
            // Local Play Offline store recording (Career content), not a live server match.
            continue;
        }
        if (!m.verified) {
            m.status = saw_404 ? "expired" : "unreachable";
            m.error = saw_404 ? "manifest not found (HTTP 404)" : (last_err.empty() ? "manifest unreachable" : last_err);
        }
        res.matches.push_back(std::move(m));
    }
    std::stable_partition(res.matches.begin(), res.matches.end(), [](const LiveMatch& m) { return m.verified; });
    res.ok = true;
    return res;
}

// ---------------------------------------------------------------------------
// Strict harvest: all-or-nothing, atomic replace, no artifacts on failure
// ---------------------------------------------------------------------------

StrictHarvestResult harvest_replay_strict(const StrictHarvestInput& in) {
    StrictHarvestResult res;
    const ULONGLONG t0 = GetTickCount64();
    auto elapsed = [&]() { return (double)(GetTickCount64() - t0) / 1000.0; };
    auto progress = [&](const std::wstring& s) {
        if (in.progress) in.progress(s);
    };
    auto cancelled = [&]() { return in.cancel && in.cancel->load(); };

    std::string match = lower_s(in.match_id);
    res.match_id = match;
    res.out_dir = wide_to_utf8(in.out_dir);
    std::wstring root;
    if (in.root.empty()) root = normalize_root(L"", kDefaultReplayRoot);
    else root = normalize_root(in.root, kDefaultReplayRoot);
    res.root = wide_to_utf8(root);

    if (!is_match_id(match)) {
        res.error = "invalid match id (expected 16hex-16hex)";
        res.elapsed_s = elapsed();
        return res;
    }
    if (in.out_dir.empty()) {
        res.error = "output directory is empty";
        res.elapsed_s = elapsed();
        return res;
    }
    if (!ensure_dir(in.out_dir)) {
        res.error = "cannot create export directory: " + wide_to_utf8(in.out_dir);
        res.elapsed_s = elapsed();
        return res;
    }
    migrate_replay_library(in.out_dir, nullptr, nullptr);
    const std::wstring wmatch = utf8_to_wide(match);
    const std::wstring match_dir = join_path(in.out_dir, wmatch);
    const std::wstring final_prp = join_path(match_dir, L"replay.prp");
    const std::wstring final_sc = join_path(match_dir, L"manifest.json");
    const std::wstring final_meta = join_path(match_dir, L"meta.json");
    const std::wstring partial = join_path(match_dir, L"replay.partial.prp");
    const std::wstring partial_meta = join_path(match_dir, L"meta.partial.json");
    const std::wstring partial_sc = join_path(match_dir, L"manifest.partial.json");
    const std::wstring legacy_partial = join_path(in.out_dir, wmatch + L".partial.prp");
    const std::wstring legacy_partial_meta = join_path(in.out_dir, wmatch + L".partial.meta.json");
    const bool prior_complete = export_is_complete(final_prp, final_sc, match);

    // Unique temp work directory next to the final files (same volume => atomic moves).
    std::wstring work_dir;
    for (int attempt = 0; attempt < 32; ++attempt) {
        wchar_t nm[160];
        _snwprintf_s(nm, _countof(nm), _TRUNCATE, L".iris-harvest-%s-%lu-%lld-%d.tmp", wmatch.c_str(),
                     (unsigned long)GetCurrentProcessId(), (long long)GetTickCount64(), attempt);
        std::wstring cand = join_path(in.out_dir, nm);
        if (CreateDirectoryW(cand.c_str(), nullptr)) {
            work_dir = cand;
            break;
        }
    }
    if (work_dir.empty()) {
        res.error = "cannot create temp harvest directory in " + wide_to_utf8(in.out_dir);
        res.elapsed_s = elapsed();
        return res;
    }

    auto cleanup_files = [&]() {
        if (!work_dir.empty() && dir_exists(work_dir)) {
            if (!remove_tree(work_dir)) {
                res.cleanup_ok = false;
                res.cleanup_note += "temp dir remains: " + wide_to_utf8(work_dir) + "; ";
            }
        }
        auto del = [&](const std::wstring& p) {
            if (!file_exists(p)) return;
            if (!DeleteFileW(p.c_str()) && file_exists(p)) {
                res.cleanup_ok = false;
                res.cleanup_note += "could not remove " + wide_to_utf8(p) + "; ";
            }
        };
        del(partial);
        del(partial_meta);
        del(partial_sc);
        del(legacy_partial);
        del(legacy_partial_meta);
        if (!prior_complete) {
            del(final_prp);
            del(final_sc);
            del(final_meta);
        }
        // Drop the demo folder only when it is empty (never touch raw/ or a complete export).
        if (dir_exists(match_dir)) {
            WIN32_FIND_DATAW fd{};
            HANDLE h = FindFirstFileW(join_path(match_dir, L"*").c_str(), &fd);
            bool empty = true;
            if (h != INVALID_HANDLE_VALUE) {
                do {
                    std::wstring n = fd.cFileName;
                    if (n != L"." && n != L"..") {
                        empty = false;
                        break;
                    }
                } while (FindNextFileW(h, &fd));
                FindClose(h);
            }
            if (empty) RemoveDirectoryW(match_dir.c_str());
        }
    };

    auto fail = [&](const std::string& msg, bool is_cancel) -> StrictHarvestResult {
        res.ok = false;
        res.cancelled = is_cancel;
        res.complete = false;
        cleanup_files();
        res.error = msg;
        res.error += res.cleanup_ok ? "; partial output removed" : "; cleanup incomplete (" + res.cleanup_note + ")";
        res.elapsed_s = elapsed();
        return res;
    };

    auto incomplete_msg = [&](const std::string& detail) {
        return "incomplete replay (" + std::to_string(res.decoded_chunks) + "/" + std::to_string(res.total_chunks) +
               " chunks): " + detail;
    };

    // A stale partial representation from an older capture must never survive a strict harvest.
    {
        const std::wstring stale_list[] = {partial, partial_meta, partial_sc, legacy_partial, legacy_partial_meta};
        for (const auto& sp : stale_list) {
            if (file_exists(sp)) {
                if (!DeleteFileW(sp.c_str()) && file_exists(sp)) {
                    res.cleanup_ok = false;
                    res.error = "cannot remove existing partial file: " + wide_to_utf8(sp);
                    if (dir_exists(work_dir)) remove_tree(work_dir);
                    res.elapsed_s = elapsed();
                    return res;
                }
            }
        }
    }

    const long long explicit_deadline_ms =
        in.overall_timeout_s > 0.0 ? (long long)(in.overall_timeout_s * 1000.0 + 0.5) : 0;
    const long long chunk_timeout_ms = (long long)(in.chunk_timeout_s > 0 ? in.chunk_timeout_s : 10) * 1000;
    const int attempts_max = in.retries < 1 ? 1 : in.retries;
    const double retry_delay = in.retry_delay_s < 0.0 ? 0.0 : in.retry_delay_s;

    // ---- manifest
    JValue manifest;
    std::string manifest_raw;
    std::string source;
    if (in.local_manifest_raw) {
        std::string perr;
        if (!json_parse(*in.local_manifest_raw, manifest, perr) || manifest.type != JValue::Object) {
            return fail("manifest JSON invalid" + (perr.empty() ? std::string() : ": " + perr), false);
        }
        std::string mid;
        if (!manifest_match_id(manifest, mid) || mid != match) {
            return fail("manifest instance id does not match requested match " + match, false);
        }
        manifest_raw = *in.local_manifest_raw;
        source = "manifest-file";
    } else {
        progress(L"Fetching manifest…");
        std::wstring url = root + L"r/" + wmatch + L"/manifest.json";
        long long prov_deadline_ms = explicit_deadline_ms > 0 ? explicit_deadline_ms : (chunk_timeout_ms * 2);
        HttpResult hr;
        bool ok = false;
        std::string err;
        for (int a = 1; a <= attempts_max; ++a) {
            if (cancelled()) return fail("cancelled", true);
            long long rem = prov_deadline_ms - (long long)(GetTickCount64() - t0);
            if (rem <= 0) {
                err = "manifest fetch timed out";
                break;
            }
            HttpGetOptions ho;
            ho.timeout_ms = (int)std::min<long long>(chunk_timeout_ms, rem);
            ho.hard_deadline_tick = t0 + (ULONGLONG)prov_deadline_ms;
            ho.cancel = in.cancel;
            hr = http_get_ex(url, ho);
            if (hr.ok) {
                ok = true;
                break;
            }
            if (cancelled()) return fail("cancelled", true);
            err = hr.error.empty() ? ("HTTP " + std::to_string(hr.status)) : hr.error;
            if (hr.status >= 400 && hr.status < 500 && hr.status != 408 && hr.status != 429) break;
            if (a == attempts_max) break;
            long long wait_ms = (long long)(retry_delay * 1000.0);
            if (prov_deadline_ms - (long long)(GetTickCount64() - t0) <= wait_ms + 200) break;
            sleep_cancelable((int)wait_ms, in.cancel);
        }
        if (cancelled()) return fail("cancelled", true);
        if (!ok) return fail("manifest fetch failed: " + err + " (" + wide_to_utf8(url) + ")", false);
        std::string perr;
        if (!json_parse(hr.body, manifest, perr) || manifest.type != JValue::Object) {
            return fail("manifest JSON invalid" + (perr.empty() ? std::string() : ": " + perr), false);
        }
        std::string mid;
        if (!manifest_match_id(manifest, mid)) return fail("manifest has no usable header.instance_id", false);
        if (mid != match) return fail("manifest instance id " + mid + " != requested " + match, false);
        manifest_raw = hr.body;
        source = "http";
    }

    std::vector<ChunkMeta> chunks;
    std::string cerr;
    if (!get_manifest_chunks(manifest, chunks, cerr)) return fail("manifest invalid: " + cerr, false);
    if (chunks.empty()) return fail("manifest has no chunks", false);
    const size_t total = chunks.size();
    uint64_t wire_bytes = 0;
    for (const auto& c : chunks) wire_bytes += c.size;
    res.total_chunks = total;
    res.wire_bytes = wire_bytes;
    res.duration_s = chunks.back().end;
    res.manifest_source = source;
    res.deadline_s = explicit_deadline_ms > 0 ? (double)explicit_deadline_ms / 1000.0
                                               : auto_harvest_deadline_s(wire_bytes);
    const long long deadline_ms = explicit_deadline_ms > 0 ? explicit_deadline_ms
                                                            : (long long)(res.deadline_s * 1000.0 + 0.5);
    auto remaining_ms = [&]() { return deadline_ms - (long long)(GetTickCount64() - t0); };
    if (remaining_ms() <= 0) {
        return fail(incomplete_msg(fmt("overall deadline exceeded (%.1f s)", res.deadline_s)), false);
    }
    progress(wfmt(L"Manifest OK — %zu chunks, %s, %.1f s replay (deadline %.1f s)",
                  total, human_mb(wire_bytes).c_str(), res.duration_s, res.deadline_s));

    // ---- fetch + verify + decode all chunks (strict: abort on first failure)
    std::map<size_t, std::string> decoded;
    uint64_t bytes_done = 0;
    for (size_t i = 0; i < total; ++i) {
        if (cancelled()) return fail(incomplete_msg("cancelled"), true);
        if (remaining_ms() <= 0) {
            return fail(incomplete_msg(fmt("overall deadline exceeded (%.1f s)", res.deadline_s)), false);
        }
        const ChunkMeta& ch = chunks[i];
        const std::string hash = lower_s(ch.hash);
        if (!is_hex64(hash)) return fail(incomplete_msg("chunk " + std::to_string(i) + ": invalid manifest hash"), false);
        std::wstring url = root + L"r/" + wmatch + L"/" + utf8_to_wide(hash);
        HttpResult hr;
        bool ok = false;
        std::string err;
        for (int a = 1; a <= attempts_max; ++a) {
            if (cancelled()) return fail(incomplete_msg("cancelled"), true);
            long long rem = remaining_ms();
            if (rem <= 0) break;
            int to = (int)std::min<long long>(chunk_timeout_ms, rem);
            progress(wfmt(L"Fetching chunk %zu/%zu — %s / %s (%.1f s)", i + 1, total,
                          human_mb(bytes_done).c_str(), human_mb(wire_bytes).c_str(), elapsed()));
            HttpGetOptions ho;
            ho.timeout_ms = to;
            ho.hard_deadline_tick = t0 + (ULONGLONG)deadline_ms;
            ho.cancel = in.cancel;
            hr = http_get_ex(url, ho);
            if (hr.ok) {
                ok = true;
                break;
            }
            if (cancelled()) return fail(incomplete_msg("cancelled"), true);
            err = hr.error.empty() ? ("HTTP " + std::to_string(hr.status)) : hr.error;
            if (hr.status >= 400 && hr.status < 500 && hr.status != 408 && hr.status != 429) break;
            if (a == attempts_max) break;
            long long wait_ms = (long long)(retry_delay * 1000.0);
            if (remaining_ms() <= wait_ms + 200) break;
            sleep_cancelable((int)wait_ms, in.cancel);
        }
        if (cancelled()) return fail(incomplete_msg("cancelled"), true);
        if (!ok) {
            if (remaining_ms() <= 0) err = fmt("overall deadline exceeded (%.1f s)", res.deadline_s);
            if (err.empty()) err = "request failed";
            return fail(incomplete_msg("chunk " + std::to_string(i) + "/" + std::to_string(total) + ": " + err), false);
        }
        if (ch.size != 0 && hr.body.size() != ch.size) {
            return fail(incomplete_msg("chunk " + std::to_string(i) + "/" + std::to_string(total) + ": size mismatch: got " +
                                       std::to_string(hr.body.size()) + " expected " + std::to_string(ch.size)),
                        false);
        }
        std::string actual = sha256_hex(hr.body);
        if (actual != hash) {
            return fail(incomplete_msg("chunk " + std::to_string(i) + "/" + std::to_string(total) +
                                       ": sha256 mismatch: got " + actual.substr(0, 16) + " expected " +
                                       hash.substr(0, 16)),
                        false);
        }
        bytes_done += ch.size ? ch.size : hr.body.size();
        progress(wfmt(L"Decoding chunk %zu/%zu — %s / %s (%.1f s)", i + 1, total, human_mb(bytes_done).c_str(),
                      human_mb(wire_bytes).c_str(), elapsed()));
        std::string dec, zerr;
        if (!zstd_raw_decode(hr.body, dec, zerr)) {
            return fail(incomplete_msg("chunk " + std::to_string(i) + "/" + std::to_string(total) +
                                       ": zstd decode failed: " + zerr),
                        false);
        }
        StreamInfo ps = parse_record_stream(dec);
        if (!ps.ok) {
            return fail(incomplete_msg("chunk " + std::to_string(i) + "/" + std::to_string(total) +
                                       ": decoded stream invalid: " + ps.error),
                        false);
        }
        decoded[i] = std::move(dec);
        res.decoded_chunks = decoded.size();
    }
    if (cancelled()) return fail(incomplete_msg("cancelled"), true);
    if (decoded.size() != total) return fail(incomplete_msg("missing chunks"), false);

    // ---- assemble in memory
    progress(wfmt(L"Assembling replay — %s (%.1f s)", human_mb(wire_bytes).c_str(), elapsed()));
    std::string prp;
    AssembleReport arep;
    if (!assemble_prp(manifest, decoded, prp, arep)) return fail("assembly failed: " + arep.error, false);
    if (!arep.complete || arep.total_chunks != total) {
        return fail(incomplete_msg("assembled prefix is not the full replay"), false);
    }
    std::string prp_sha = sha256_hex(prp);

    // ---- sidecar JSON (same shape as capture sidecar, marked strict/complete)
    JValue sc = JValue::make_object();
    sc.set("schema", JValue::integer(1));
    sc.set("tool", JValue::string(wide_to_utf8(std::wstring(kToolName) + L" " + kToolVersion)));
    sc.set("generated", JValue::string(now_iso()));
    sc.set("match_id", JValue::string(match));
    sc.set("manifest_source", JValue::string(source));
    sc.set("complete", JValue::boolean(true));
    sc.set("state", JValue::string("complete"));
    sc.set("manifest", manifest);
    JValue cap = JValue::make_object();
    cap.set("match_id", JValue::string(match));
    cap.set("complete", JValue::boolean(true));
    cap.set("state", JValue::string("complete"));
    cap.set("total_chunks", JValue::uinteger(total));
    cap.set("decoded_chunks", JValue::uinteger(total));
    cap.set("wire_chunks", JValue::uinteger(total));
    cap.set("contiguous_prefix", JValue::uinteger(total));
    cap.set("captured_until_s", JValue::real(res.duration_s));
    cap.set("duration_total_s", JValue::real(res.duration_s));
    cap.set("prp_file", JValue::string("replay.prp"));
    cap.set("prp_sha256", JValue::string(prp_sha));
    cap.set("prp_size", JValue::uinteger(prp.size()));
    cap.set("records", JValue::uinteger(arep.records));
    cap.set("keyframes", JValue::uinteger(arep.keyframes));
    cap.set("last_seq", JValue::uinteger(arep.last_seq));
    cap.set("cumulative_time_s", JValue::real(arep.cumulative_time_s));
    cap.set("appended_terminator", JValue::boolean(arep.appended_terminator));
    cap.set("manifest_source", JValue::string(source));
    cap.set("root", JValue::string(res.root));
    cap.set("out_dir", JValue::string(res.out_dir));
    cap.set("strict", JValue::boolean(true));
    cap.set("elapsed_s", JValue::real(elapsed()));
    cap.set("deadline_s", JValue::real(res.deadline_s));
    cap.set("wire_bytes", JValue::uinteger(wire_bytes));
    JValue dl = JValue::make_array();
    for (size_t i = 0; i < total; ++i) dl.arr.push_back(JValue::uinteger(i));
    cap.set("downloaded", std::move(dl));
    cap.set("skipped_wire", JValue::make_array());
    cap.set("decoded_from_wire", JValue::make_array());
    cap.set("live_decoded", JValue::make_array());
    cap.set("failed", JValue::make_object());
    cap.set("notes", JValue::make_array());
    sc.set("capture", std::move(cap));
    std::string sc_str = json_dump(sc, 1) + "\n";

    if (cancelled()) return fail(incomplete_msg("cancelled"), true);

    // ---- write temps, then atomically replace final files
    progress(L"Writing replay file…");
    const std::wstring tmp_prp = join_path(work_dir, L"replay.prp.tmp");
    const std::wstring tmp_sc = join_path(work_dir, L"sidecar.json.tmp");
    std::string werr;
    if (!write_file_atomic(tmp_prp, prp.data(), prp.size(), &werr)) {
        return fail("replay write failed: " + werr, false);
    }
    if (!write_file_atomic(tmp_sc, sc_str.data(), sc_str.size(), &werr)) {
        return fail("sidecar write failed: " + werr, false);
    }
    if (cancelled()) return fail(incomplete_msg("cancelled"), true);
    if (!ensure_dir(match_dir)) {
        return fail("cannot create replay folder " + wide_to_utf8(match_dir), false);
    }
    if (!MoveFileExW(tmp_prp.c_str(), final_prp.c_str(), MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH)) {
        DWORD e = GetLastError();
        return fail("finalize .prp failed (error " + std::to_string(e) + ")", false);
    }
    if (!MoveFileExW(tmp_sc.c_str(), final_sc.c_str(), MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH)) {
        DWORD e = GetLastError();
        return fail("finalize sidecar failed (error " + std::to_string(e) + ")", false);
    }
    if (dir_exists(work_dir)) remove_tree(work_dir);
    // Remove any stale partial representation after the complete export is safely in place.
    {
        const std::wstring stale_list[] = {partial, partial_meta, partial_sc, legacy_partial, legacy_partial_meta};
        for (const auto& sp : stale_list)
            if (file_exists(sp)) DeleteFileW(sp.c_str());
    }
    // Metadata sidecar for the Replay Manager (created only when absent; never clobbers edits).
    const std::wstring rel_prp = wmatch + L"\\replay.prp";
    {
        std::string merr;
        if (!ensure_replay_meta(in.out_dir, rel_prp, &merr) && !merr.empty()) res.notes.push_back(merr);
        if (source == "http") {
            ExportFile ef;
            std::string eerr, lerr;
            if (export_from_rel_path(in.out_dir, rel_prp, ef, &eerr)) {
                if (!set_live_origin_for_entry(in.out_dir, ef, res.root, match, "live", &lerr) && !lerr.empty())
                    res.notes.push_back(lerr);
            }
        }
    }

    res.ok = true;
    res.complete = true;
    res.replaced_existing = prior_complete;
    res.total_chunks = total;
    res.decoded_chunks = total;
    res.wire_bytes = wire_bytes;
    res.duration_s = chunks.back().end;
    res.manifest_source = source;
    res.prp_file = wide_to_utf8(rel_prp);
    res.prp_path = wide_to_utf8(final_prp);
    res.prp_sha256 = prp_sha;
    res.prp_size = prp.size();
    res.records = arep.records;
    res.keyframes = arep.keyframes;
    res.last_seq = arep.last_seq;
    res.sidecar_path = wide_to_utf8(final_sc);
    res.elapsed_s = elapsed();
    progress(wfmt(L"Harvest complete — %zu/%zu chunks, %s in %.2f s", total, total, human_mb(wire_bytes).c_str(),
                  res.elapsed_s));
    return res;
}

}  // namespace ct
