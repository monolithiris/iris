// selftest.cpp -- offline selftest. No game, no external network.
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>

#include <atomic>
#include <cmath>
#include <cstdarg>
#include <cstdio>
#include <cstring>
#include <map>
#include <mutex>
#include <set>
#include <stdexcept>
#include <string>
#include <thread>
#include <vector>

#include "activity_log.h"
#include "bulk_ops.h"
#include "capture.h"
#include "editdraft.h"
#include "http.h"
#include "jobs.h"
#include "json.h"
#include "library.h"
#include "library_view.h"
#include "live.h"
#include "map_names.h"
#include "preferences.h"
#include "prp.h"
#include "replaymeta.h"
#include "selftest.h"
#include "sha256.h"
#include "shortcuts.h"
#include "staged_import.h"
#include "text_layout.h"
#include "theme.h"
#include "undo_stack.h"
#include "util.h"
#include "window_layout.h"
#include "zstdraw.h"

namespace ct {

namespace {

const char* kSelftestMatch = "4cdfed7278cb1579-03f5972c82366131";
const char* kSelftestPrpSha = "9e705b7ea93deac7657d77d51e614939fa5b629b408d70757356fd6f3709a833";
const size_t kSelftestPrpSize = 1832830;

std::string fmt(const char* f, ...) {
    char b[512];
    va_list ap;
    va_start(ap, f);
    _vsnprintf_s(b, sizeof(b), _TRUNCATE, f, ap);
    va_end(ap);
    return std::string(b);
}

std::string rec(size_t seq, bool keyframe, const std::string& payload, float td) {
    uint32_t seqf = (uint32_t)(seq & 0x7FFFFFFF) | (keyframe ? 0x80000000u : 0u);
    uint32_t ps = (uint32_t)payload.size();
    float f1 = 0, f3 = 0;
    std::string r;
    r.append((const char*)&seqf, 4);
    r.append((const char*)&f1, 4);
    r.append((const char*)&ps, 4);
    r.append((const char*)&f3, 4);
    r.append((const char*)&td, 4);
    r += payload;
    return r;
}

bool send_all(SOCKET s, const std::string& data) {
    size_t done = 0;
    while (done < data.size()) {
        int n = send(s, data.data() + done, (int)(data.size() - done), 0);
        if (n <= 0) return false;
        done += (size_t)n;
    }
    return true;
}

int count_files(const std::wstring& dir, const wchar_t* pattern) {
    WIN32_FIND_DATAW fd{};
    HANDLE h = FindFirstFileW(join_path(dir, pattern).c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) return 0;
    int n = 0;
    do {
        if (!(fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY)) ++n;
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    return n;
}

int count_dirs(const std::wstring& dir, const wchar_t* pattern) {
    WIN32_FIND_DATAW fd{};
    HANDLE h = FindFirstFileW(join_path(dir, pattern).c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) return 0;
    int n = 0;
    do {
        if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) ++n;
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    return n;
}

void put32(std::string& s, size_t off, uint32_t v) {
    for (int i = 0; i < 4; ++i) s[off + (size_t)i] = (char)((v >> (8 * i)) & 0xFF);
}
void put64le(std::string& s, size_t off, uint64_t v) {
    for (int i = 0; i < 8; ++i) s[off + (size_t)i] = (char)((v >> (8 * i)) & 0xFF);
}

// Minimal valid native reel (0xa9 header + one snapshot frame, no section).
std::string make_test_reel(uint64_t m0, uint64_t m1, uint64_t map = 91, uint64_t mode = 20) {
    std::string h(kPrpHeaderSize, '\0');
    memcpy(&h[0], "prp\x09", 4);
    put32(h, 0x04, 104319);
    put64le(h, 0x08, map);
    put64le(h, 0x10, mode);
    put32(h, 0x20, 16);
    put32(h, 0x24, 0);
    put32(h, 0x38, (uint32_t)(m0 & 0xFFFFFFFFu));
    put32(h, 0x3C, (uint32_t)(m0 >> 32));
    put32(h, 0x40, (uint32_t)(m1 & 0xFFFFFFFFu));
    put32(h, 0x44, (uint32_t)(m1 >> 32));
    h[0x48] = 0;
    std::string f(20, '\0');
    put32(f, 0, 0x80000000u);
    put32(f, 4, 0);
    put32(f, 8, 0);
    put32(f, 12, 1);
    float step = 1.5f;
    memcpy(&f[16], &step, 4);
    return h + f;
}

std::string make_test_manifest(const std::string& first16, const std::string& second16,
                               const std::vector<std::string>& wires) {
    unsigned a_hi = 0, a_lo = 0, b_hi = 0, b_lo = 0;
    sscanf_s(first16.c_str(), "%8x%8x", &a_hi, &a_lo);
    sscanf_s(second16.c_str(), "%8x%8x", &b_hi, &b_lo);
    std::string m =
        "{\"version\":1,\"epoch\":1,\"final\":true,\"paused\":false,\"desc_hi\":0,\"desc_lo\":0,\"header\":{"
        "\"magic\":158364272,\"build\":104319,\"map\":91,\"mode\":20,\"param\":0,\"flags\":0,\"tickMS\":16,"
        "\"stepMS\":1000,\"team0_color\":0,\"team1_color\":0,\"instance_id\":{\"seq_hi\":" +
        std::to_string(a_hi) + ",\"seq_lo\":" + std::to_string(a_lo) + ",\"src_hi\":" + std::to_string(b_hi) +
        ",\"src_lo\":" + std::to_string(b_lo) + "}},\"channels\":[{\"channel\":1,\"chunks\":[";
    uint64_t offset = 0;
    for (size_t i = 0; i < wires.size(); ++i) {
        if (i) m += ",";
        const std::string& w = wires[i];
        m += "{\"offset\":" + std::to_string(offset) + ",\"time\":" + std::to_string(i * 0.5) +
             ",\"end\":" + std::to_string((i + 1) * 0.5) + ",\"size\":" + std::to_string(w.size()) + ",\"hash\":\"" +
             sha256_hex(w) + "\",\"keyframes\":[]}";
        offset += 16384;
    }
    m += "]}]}";
    return m;
}

// Minimal loopback fixture server mirroring replay_archiver.py's selftest server:
//   GET /r/<match>/manifest.json -> 200 manifest
//   GET /r/<match>/<hash>        -> fail_once_hash first request 503, then 200 wire; unknown 404
struct LoopbackServer {
    SOCKET ls = INVALID_SOCKET;
    std::thread th;
    std::atomic<bool> stop{false};
    std::string manifest_bytes;
    std::string match;
    std::map<std::string, std::string> wires;
    std::string fail_once_hash;
    std::string delay_hash;  // optional: sleep delay_ms before answering this chunk name
    int delay_ms = 0;
    std::map<std::string, int> counts;
    std::mutex mu;
    int port = 0;
    bool wsa = false;

    bool start(std::string& err) {
        WSADATA wd{};
        if (WSAStartup(MAKEWORD(2, 2), &wd) != 0) {
            err = "WSAStartup failed";
            return false;
        }
        wsa = true;
        ls = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
        if (ls == INVALID_SOCKET) {
            err = "socket failed";
            return false;
        }
        sockaddr_in addr{};
        addr.sin_family = AF_INET;
        addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        addr.sin_port = 0;
        if (bind(ls, (sockaddr*)&addr, sizeof(addr)) != 0) {
            err = "bind failed";
            return false;
        }
        int alen = sizeof(addr);
        if (getsockname(ls, (sockaddr*)&addr, &alen) != 0) {
            err = "getsockname failed";
            return false;
        }
        port = ntohs(addr.sin_port);
        if (listen(ls, 16) != 0) {
            err = "listen failed";
            return false;
        }
        th = std::thread([this]() { run(); });
        return true;
    }

    void stop_server() {
        stop.store(true);
        if (th.joinable()) th.join();
        if (ls != INVALID_SOCKET) {
            closesocket(ls);
            ls = INVALID_SOCKET;
        }
        if (wsa) {
            WSACleanup();
            wsa = false;
        }
    }

    void run() {
        while (!stop.load()) {
            fd_set rf;
            FD_ZERO(&rf);
            FD_SET(ls, &rf);
            timeval tv{0, 100 * 1000};
            int sel = select(0, &rf, nullptr, nullptr, &tv);
            if (sel <= 0) continue;
            if (!FD_ISSET(ls, &rf)) continue;
            SOCKET c = accept(ls, nullptr, nullptr);
            if (c == INVALID_SOCKET) continue;
            handle(c);
            closesocket(c);
        }
    }

    void handle(SOCKET c) {
        DWORD tv = 5000;
        setsockopt(c, SOL_SOCKET, SO_RCVTIMEO, (const char*)&tv, sizeof(tv));
        std::string req;
        char buf[2048];
        while (req.find("\r\n\r\n") == std::string::npos && req.size() < 16384) {
            int n = recv(c, buf, sizeof(buf), 0);
            if (n <= 0) break;
            req.append(buf, (size_t)n);
        }
        std::string path;
        if (req.compare(0, 4, "GET ") == 0) {
            size_t sp = req.find(' ', 4);
            if (sp != std::string::npos) path = req.substr(4, sp - 4);
        }
        size_t q = path.find('?');
        if (q != std::string::npos) path.resize(q);

        int code = 404;
        std::string ctype = "text/plain";
        std::string body = "404 page not found\n";
        std::string prefix = "/r/" + match + "/";
        if (path.compare(0, prefix.size(), prefix) == 0) {
            std::string name = path.substr(prefix.size());
            if (name == "manifest.json") {
                code = 200;
                ctype = "application/json";
                body = manifest_bytes;
            } else {
                int n = 0;
                {
                    std::lock_guard<std::mutex> lk(mu);
                    n = ++counts[path];
                }
                if (!fail_once_hash.empty() && name == fail_once_hash && n <= 1) {
                    code = 503;
                    body = "temporary\n";
                } else {
                    auto it = wires.find(name);
                    if (it != wires.end()) {
                        code = 200;
                        ctype = "application/octet-stream";
                        body = it->second;
                    }
                }
            }
        }
        if (delay_ms > 0 && !delay_hash.empty() && path == "/r/" + match + "/" + delay_hash) Sleep((DWORD)delay_ms);
        char hdr[256];
        const char* reason = code == 200 ? "OK" : (code == 503 ? "Service Unavailable" : "Not Found");
        _snprintf_s(hdr, sizeof(hdr), _TRUNCATE,
                    "HTTP/1.1 %d %s\r\nContent-Type: %s\r\nContent-Length: %zu\r\nConnection: close\r\n\r\n", code,
                    reason, ctype.c_str(), body.size());
        std::string resp = hdr;
        resp += body;
        send_all(c, resp);
        shutdown(c, SD_SEND);
    }
};

// Test-only doubles -----------------------------------------------------------
struct OpenwatchProbeGuard {
    OpenwatchProbeGuard() { set_offline_openwatch_probe_for_tests([] { return false; }); }
    ~OpenwatchProbeGuard() { set_offline_openwatch_probe_for_tests(nullptr); }
};

struct EnvVarGuard {
    std::wstring name;
    bool had = false;
    std::wstring value;
    explicit EnvVarGuard(const wchar_t* n) : name(n) {
        DWORD need = GetEnvironmentVariableW(n, nullptr, 0);
        if (need > 0) {
            std::wstring buf(need, L'\0');
            DWORD got = GetEnvironmentVariableW(n, &buf[0], need);
            if (got > 0 && got < need) {
                buf.resize(got);
                had = true;
                value = buf;
            }
        }
    }
    ~EnvVarGuard() {
        if (had)
            SetEnvironmentVariableW(name.c_str(), value.c_str());
        else
            SetEnvironmentVariableW(name.c_str(), nullptr);
    }
};

std::wstring fmtw(const wchar_t* f, ...) {
    wchar_t b[1024];
    va_list ap;
    va_start(ap, f);
    _vsnwprintf_s(b, _countof(b), _TRUNCATE, f, ap);
    va_end(ap);
    return std::wstring(b);
}

}  // namespace

int run_selftest(const std::wstring& fixture_dir) {
    OpenwatchProbeGuard openwatch_probe_guard;  // deterministic stopped-server default for all sync/delete/stale checks
    struct Check {
        std::string name;
        bool ok;
        std::string detail;
    };
    std::vector<Check> checks;
    auto check = [&](const std::string& name, bool ok, const std::string& detail = "") {
        checks.push_back({name, ok, detail});
        cli_out_utf8(std::string(ok ? "[PASS] " : "[FAIL] ") + name + (detail.empty() ? "" : " -- " + detail) + "\n");
    };

    cli_out_utf8("=== iris selftest ===\n");
    cli_out_utf8("fixture_dir=" + wide_to_utf8(fixture_dir) + "\n");
    cli_out_utf8("tool=" + wide_to_utf8(std::wstring(kToolName) + L" " + kToolVersion) + "\n");

    // ---- Embedded vectors --------------------------------------------------
    check("sha256('abc') known vector",
          sha256_hex(std::string("abc")) == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
          sha256_hex(std::string("abc")).substr(0, 16) + "...");
    check("sha256('') known vector",
          sha256_hex(std::string("")) == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
    check("sha256(two-block FIPS vector)",
          sha256_hex(std::string("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq")) ==
              "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1");

    {
        SetEnvironmentVariableW(L"CT_ENV_KEEP", L"keep-value");
        SetEnvironmentVariableW(L"CT_ENV_OVERRIDE", L"old-value");
        std::vector<wchar_t> blk = make_env_block(
            {{L"CT_ENV_OVERRIDE", L"new-value"}, {L"IRIS_LIBRARY_DIR", L"C:\\temp\\replays"}});
        bool keep_ok = false, new_ok = false, old_gone = true, iris_ok = false;
        const wchar_t* p = blk.data();
        while (p && *p) {
            std::wstring s(p);
            p += s.size() + 1;
            if (s == L"CT_ENV_KEEP=keep-value") keep_ok = true;
            else if (s == L"CT_ENV_OVERRIDE=new-value") new_ok = true;
            else if (s == L"CT_ENV_OVERRIDE=old-value") old_gone = false;
            else if (s == L"IRIS_LIBRARY_DIR=C:\\temp\\replays") iris_ok = true;
        }
        check("make_env_block: preserves existing env, overrides without duplicates, adds IRIS_LIBRARY_DIR",
              keep_ok && new_ok && old_gone && iris_ok && blk.size() >= 2 && blk[blk.size() - 1] == L'\0' &&
                  blk[blk.size() - 2] == L'\0');
        SetEnvironmentVariableW(L"CT_ENV_KEEP", nullptr);
        SetEnvironmentVariableW(L"CT_ENV_OVERRIDE", nullptr);
    }

    {
        std::string data(300000, '\0');
        for (size_t i = 0; i < data.size(); ++i) data[i] = (char)((i * 37 + 11) & 0xFF);
        std::string enc = zstd_raw_encode((const uint8_t*)data.data(), data.size());
        std::string dec, err;
        bool ok = zstd_raw_decode(enc, dec, err);
        check("zstd raw-block roundtrip 300000 B (multi-block, 128 KiB max)", ok && dec == data, err);
        std::string small = "hello raw zstd";
        std::string senc = zstd_raw_encode((const uint8_t*)small.data(), small.size());
        std::string sdec, serr;
        check("zstd raw-block roundtrip small frame", zstd_raw_decode(senc, sdec, serr) && sdec == small, serr);
        std::string trunc = enc.substr(0, enc.size() - 5), terr, tout;
        check("zstd truncated frame rejected", !zstd_raw_decode(trunc, tout, terr) && !terr.empty(), terr);
        // Frame with a compressed block (type 2): magic, FHD 0xA0, FCS=4, block head=(4<<3)|(2<<1)|1=0x25
        unsigned char comp_frame[] = {0x28, 0xB5, 0x2F, 0xFD, 0xA0, 0x04, 0x00, 0x00, 0x00,
                                      0x25, 0x00, 0x00, 0xAA, 0xBB, 0xCC, 0xDD};
        std::string cerr2, cout2;
        bool cok = zstd_raw_decode(comp_frame, sizeof(comp_frame), cout2, cerr2);
        check("zstd compressed block (type 2) rejected with clear error",
              !cok && cerr2.find("compressed zstd block") != std::string::npos, cerr2);
    }

    {
        // Header build rules: section flag cleared, build filled with ClientBuild when 0.
        const char* mj =
            "{\"header\":{\"magic\":158364272,\"build\":0,\"map\":687,\"mode\":22,\"param\":7,\"flags\":6,"
            "\"tickMS\":16,\"stepMS\":181968,\"team0_color\":1,\"team1_color\":2,"
            "\"instance_id\":{\"seq_hi\":1289743730,\"seq_lo\":2026575225,\"src_hi\":66426668,\"src_lo\":2184601905}}}";
        JValue m;
        std::string err;
        bool pok = json_parse(mj, m, err);
        bool hok = false;
        std::string h = pok ? build_header_from_manifest(m, &hok, &err) : std::string();
        PrpHeader ph{};
        std::string mid, herr;
        bool parsed = hok && parse_prp_header((const uint8_t*)h.data(), h.size(), ph, mid, herr);
        bool ok = parsed && ph.build == kClientBuild && ph.flags == 4 && ph.map == 687 && ph.mode == 22 &&
                  ph.param == 7 && ph.tickMS == 16 && ph.stepMS == 181968 && ph.team0_color == 1 &&
                  ph.team1_color == 2 && mid == kSelftestMatch;
        check("header build: build 0 -> 104319, section flag cleared (0x06 -> 0x04), tagged map/mode, instance id", ok,
              fmt("build=%u flags=%u map=%u mode=%u match=%s", ph.build, (unsigned)ph.flags, ph.map, ph.mode,
                  mid.c_str()));
        check("header bytes 0x08/0x10 tagged qwords, flags byte 0x48 == 0x04",
              h.size() == kPrpHeaderSize && (unsigned char)h[0x08] == 0xaf && (unsigned char)h[0x0f] == 0x08 &&
                  (unsigned char)h[0x10] == 0x16 && (unsigned char)h[0x17] == 0x02 && (unsigned char)h[0x48] == 0x04);
    }

    {
        std::string good = rec(1, true, "AAAA", 0.0f) + rec(2, false, "BB", 0.5f) + rec(3, false, "C", 0.25f);
        StreamInfo a = parse_record_stream(good);
        check("record stream: valid 3 records (1 keyframe, seq 1..3, cum 0.75)",
              a.ok && a.records == 3 && a.keyframes == 1 && a.last_seq == 3 && !a.terminated &&
                  std::fabs(a.cumulative_time_s - 0.75) < 1e-9,
              fmt("records=%llu kf=%llu cum=%g", (unsigned long long)a.records, (unsigned long long)a.keyframes,
                  a.cumulative_time_s));
        StreamInfo b = parse_record_stream(good + rec(3, false, "", 0.0f));
        check("record stream: terminator accepted", b.ok && b.terminated && b.records == 3 && b.last_seq == 3);
        StreamInfo c = parse_record_stream(rec(5, false, "AA", 0.1f) + rec(4, false, "BB", 0.1f));
        check("record stream: sequence regression rejected",
              !c.ok && c.error.find("sequence regression") != std::string::npos, c.error);
        StreamInfo d = parse_record_stream(rec(1, false, "AA", 0.1f).substr(0, 20 + 1));
        check("record stream: short payload rejected", !d.ok && d.error.find("short payload") != std::string::npos,
              d.error);
        StreamInfo e = parse_record_stream(good + rec(3, false, "", 0.0f) + "x");
        check("record stream: data after terminator rejected",
              !e.ok && e.error.find("data after terminator") != std::string::npos, e.error);
        std::string term_only = rec(3, false, "", 0.0f);
        StreamInfo f = parse_record_stream(term_only);
        check("record stream: terminator-only rejected (no records)",
              !f.ok && f.error.find("no records") != std::string::npos, f.error);
    }

    // ---- ReplayArchive fixture --------------------------------------------
    std::wstring md = join_path(fixture_dir, utf8_to_wide(kSelftestMatch));
    std::wstring manifest_path = join_path(md, L"manifest.json");
    if (!file_exists(manifest_path)) manifest_path = join_path(fixture_dir, L"manifest.json");
    std::string raw_manifest;
    bool have_manifest = file_exists(manifest_path) && read_file(manifest_path, raw_manifest);
    check("fixture manifest present", have_manifest, wide_to_utf8(manifest_path));
    JValue manifest;
    std::string perr;
    bool mparsed = have_manifest && json_parse(raw_manifest, manifest, perr);
    std::string match_id;
    bool midok = mparsed && manifest_match_id(manifest, match_id);
    std::vector<ChunkMeta> chunks;
    std::string cerr3;
    bool chunksok = mparsed && get_manifest_chunks(manifest, chunks, cerr3);
    check("fixture manifest match id == " + std::string(kSelftestMatch), midok && match_id == kSelftestMatch,
          match_id);
    check("fixture manifest has 18 chunks", chunksok && chunks.size() == 18,
          fmt("%zu chunks %s", chunks.size(), cerr3.c_str()));

    std::wstring prp_path = join_path(md, L"replay.prp");
    std::string fixture_prp;
    bool have_prp = file_exists(prp_path) && read_file(prp_path, fixture_prp);
    check("fixture replay.prp present", have_prp, fmt("%zu bytes", fixture_prp.size()));

    bool hok2 = false;
    std::string herr2;
    std::string built_hdr = mparsed ? build_header_from_manifest(manifest, &hok2, &herr2) : std::string();
    check("built header == fixture replay.prp[0..0xa9)",
          hok2 && have_prp && built_hdr.size() == kPrpHeaderSize &&
              fixture_prp.compare(0, kPrpHeaderSize, built_hdr) == 0,
          herr2);

    if (chunksok && chunks.size() >= 7) {
        bool wire_ok = true, decoded_ok = true, zstd_ok = true, exp_ok = true;
        std::string wdet, ddet, zdet, edet;
        std::map<size_t, std::string> decoded_by_idx;
        std::map<size_t, std::string> decoded_from_wire;
        for (size_t i = 0; i < 7; ++i) {
            std::wstring wp = join_path(join_path(md, L"wire"), utf8_to_wide(chunks[i].hash + ".zst"));
            std::wstring dp = join_path(join_path(md, L"decoded"), utf8_to_wide(fmt("chunk%02d.bin", (int)i)));
            std::string w, d;
            bool wr = read_file(wp, w), dr = read_file(dp, d);
            if (!wr || w.size() != chunks[i].size || sha256_hex(w) != chunks[i].hash) {
                wire_ok = false;
                wdet += fmt(" [wire %zu bad]", i);
            }
            if (!dr) {
                decoded_ok = false;
                ddet += fmt(" [decoded %zu missing]", i);
                continue;
            }
            StreamInfo ps = parse_record_stream(d);
            if (!ps.ok) {
                decoded_ok = false;
                ddet += fmt(" [decoded %zu invalid: %s]", i, ps.error.c_str());
            }
            uint64_t exp = 0;
            uint64_t want = chunks[i].size - (i <= 2 ? 15 : 18);
            if (!expected_decoded_len(chunks, i, exp) || exp != want || d.size() != want) {
                exp_ok = false;
                edet += fmt(" [chunk %zu len %zu want %llu]", i, d.size(), (unsigned long long)want);
            }
            decoded_by_idx[i] = d;
            std::string zd, zerr;
            if (!zstd_raw_decode(w, zd, zerr) || zd != d) {
                zstd_ok = false;
                zdet += fmt(" [zstd %zu: %s]", i, zerr.c_str());
            } else {
                decoded_from_wire[i] = std::move(zd);
            }
        }
        check("fixture wire 0-6: size and sha256 == manifest hash", wire_ok, wdet);
        check("fixture decoded 0-6: valid record streams", decoded_ok, ddet);
        check("fixture decoded 0-6: lengths == size-15 (0-2) / size-18 (3-6)", exp_ok, edet);
        check("zstd raw-block decode(wire 0-6) == decoded 0-6", zstd_ok, zdet);

        std::string out;
        AssembleReport rep;
        bool aok = assemble_prp(manifest, decoded_by_idx, out, rep);
        check("assemble(decoded 0-6): partial prefix 7/18, terminator appended",
              aok && rep.ok && rep.chunks == 7 && rep.total_chunks == 18 && !rep.complete && rep.appended_terminator,
              rep.error);
        check("assemble(decoded 0-6): sha256 == fixture 9e705b7e... and size == 1832830",
              aok && rep.prp_sha256 == kSelftestPrpSha && rep.prp_size == kSelftestPrpSize, rep.prp_sha256);
        check("assemble(decoded 0-6): 4474 records, 70 keyframes, last_seq 4474",
              aok && rep.records == 4474 && rep.keyframes == 70 && rep.last_seq == 4474,
              fmt("records=%llu kf=%llu last=%llu cum=%.6f", (unsigned long long)rep.records,
                  (unsigned long long)rep.keyframes, (unsigned long long)rep.last_seq, rep.cumulative_time_s));
        check("assembled .prp is byte-identical to fixture replay.prp", aok && have_prp && out == fixture_prp,
              fmt("len=%zu vs %zu", out.size(), fixture_prp.size()));
        std::string out2;
        AssembleReport rep2;
        bool aok2 = assemble_prp(manifest, decoded_from_wire, out2, rep2);
        check("assemble(zstd-decoded wire 0-6): same sha256", aok2 && rep2.prp_sha256 == kSelftestPrpSha,
              rep2.prp_sha256);
    }

    // ---- Full pipeline via loopback HTTP (mirrors replay_archiver selftest) ----
    {
        LoopbackServer srv;
        bool need = mparsed && chunksok && chunks.size() == 18;
        if (need) {
            srv.manifest_bytes = raw_manifest;
            srv.match = kSelftestMatch;
            srv.fail_once_hash = chunks[3].hash;
            for (size_t i = 0; i < 7; ++i) {
                std::wstring wp = join_path(join_path(md, L"wire"), utf8_to_wide(chunks[i].hash + ".zst"));
                std::string w;
                if (read_file(wp, w)) srv.wires[chunks[i].hash] = w;
            }
        }
        std::string serr;
        bool started = need && srv.start(serr);
        check("loopback fixture HTTP server started", started, started ? fmt("127.0.0.1:%d", srv.port) : serr);
        std::wstring tdir =
            join_path(temp_dir(), L"iris_selftest_" + std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(tdir);
        ensure_dir(tdir);
        if (started) {
            std::wstring root = L"http://127.0.0.1:" + std::to_wstring(srv.port) + L"/";
            CaptureInput ci;
            ci.match_id = kSelftestMatch;
            ci.root = root;
            ci.out_dir = tdir;
            ci.timeout_s = 5;
            ci.retries = 3;
            ci.retry_delay_s = 0.05;
            CaptureResult cr = capture_replay(ci);
            bool retry_ok = false;
            for (const auto& n : cr.notes) {
                if (n.find("chunk 3") != std::string::npos && n.find("attempts=2") != std::string::npos) retry_ok = true;
            }
            check("HTTP capture: manifest + 7 chunks downloaded, 11 chunks 404 failed",
                  cr.ok && cr.manifest_source == "http" && cr.downloaded.size() == 7 && cr.failed.size() == 11,
                  fmt("source=%s downloaded=%zu failed=%zu notes=%zu", cr.manifest_source.c_str(),
                      cr.downloaded.size(), cr.failed.size(), cr.notes.size()));
            check("HTTP capture: transient 503 on chunk 3 retried and succeeded", retry_ok,
                  cr.notes.empty() ? std::string("no notes") : cr.notes.back());
            check("HTTP capture: partial 7/18, contiguous_prefix 7, until ~70.56 s of 180.944 s",
                  cr.state == "partial" && !cr.complete && cr.decoded_chunks == 7 && cr.wire_chunks == 7 &&
                      cr.contiguous_prefix == 7 && std::fabs(cr.captured_until_s - 70.56000334955752) < 1e-6 &&
                      std::fabs(cr.duration_total_s - 180.94400859251616) < 1e-6,
                  fmt("state=%s decoded=%zu wire=%zu prefix=%zu until=%.6f total=%.6f", cr.state.c_str(),
                      cr.decoded_chunks, cr.wire_chunks, cr.contiguous_prefix, cr.captured_until_s,
                      cr.duration_total_s));
            check("HTTP capture: assembled .partial.prp sha256 == fixture, size == 1832830",
                  cr.prp_sha256 == kSelftestPrpSha && cr.prp_size == kSelftestPrpSize, cr.prp_sha256);
            std::wstring mdir = join_path(tdir, utf8_to_wide(kSelftestMatch));
            std::wstring partial_path = join_path(mdir, L"replay.partial.prp");
            std::wstring complete_path = join_path(mdir, L"replay.prp");
            std::string pbytes;
            check("HTTP capture: <match>\\replay.partial.prp written, complete replay.prp NOT claimed",
                  file_exists(partial_path) && !file_exists(complete_path) && read_file(partial_path, pbytes) &&
                      sha256_hex(pbytes) == kSelftestPrpSha,
                  cr.prp_path);
            std::wstring rawdir = join_path(mdir, L"raw");
            int wire_files = count_files(join_path(rawdir, L"wire"), L"*.zst");
            int dec_files = count_files(join_path(rawdir, L"decoded"), L"*.bin");
            check("HTTP capture: raw files kept (raw/wire/*.zst, raw/decoded/chunkNN.bin, raw/manifest.json)",
                  wire_files == 7 && dec_files == 7 && file_exists(join_path(rawdir, L"manifest.json")),
                  fmt("wire=%d decoded=%d", wire_files, dec_files));

            std::wstring scp = join_path(mdir, L"manifest.partial.json");
            std::string scraw, scerr;
            JValue sc;
            bool scok = file_exists(scp) && read_file(scp, scraw) && json_parse(scraw, sc, scerr);
            const JValue* cap = scok ? sc.get("capture") : nullptr;
            const JValue* sm = scok ? sc.get("manifest") : nullptr;
            const JValue* scomplete = scok ? sc.get("complete") : nullptr;
            const JValue* sstate = scok ? sc.get("state") : nullptr;
            std::string smid;
            bool smidok = sm && manifest_match_id(*sm, smid) && smid == kSelftestMatch;
            check("sidecar: valid JSON, embeds original manifest, state partial, complete=false",
                  scok && cap && sm && smidok && scomplete && scomplete->type == JValue::Bool && !scomplete->b &&
                      sstate && sstate->type == JValue::String && sstate->s == "partial",
                  scerr.empty() ? smid : scerr);
            const JValue* failed = cap ? cap->get("failed") : nullptr;
            const JValue* pfile = cap ? cap->get("prp_file") : nullptr;
            const JValue* psha = cap ? cap->get("prp_sha256") : nullptr;
            const JValue* ctotal = cap ? cap->get("total_chunks") : nullptr;
            const JValue* cdec = cap ? cap->get("decoded_chunks") : nullptr;
            const JValue* cprefix = cap ? cap->get("contiguous_prefix") : nullptr;
            check("sidecar: capture metadata (decoded 7/18, failed 11, replay.partial.prp, sha256, prefix 7)",
                  scok && cap && failed && failed->type == JValue::Object && failed->obj.size() == 11 && ctotal &&
                      ctotal->u64_or(0) == 18 && cdec && cdec->u64_or(0) == 7 && cprefix && cprefix->u64_or(0) == 7 &&
                      pfile && pfile->type == JValue::String && pfile->s == "replay.partial.prp" &&
                      psha && psha->type == JValue::String && psha->s == kSelftestPrpSha,
                  scok && failed ? fmt("failed=%zu", failed->obj.size()) : std::string("bad sidecar"));
            check("HTTP capture: partial meta.partial.json written with live_origin (LIVE + IMPORTED + PARTIAL)",
                  file_exists(join_path(mdir, L"meta.partial.json")) && file_exists(join_path(mdir, L"replay.partial.prp")));

            CaptureResult cr2 = capture_replay(ci);
            check("HTTP capture re-run: wire chunks reused from disk (downloaded 0, skipped 7), same sha256",
                  cr2.ok && cr2.downloaded.empty() && cr2.skipped_wire.size() == 7 &&
                      cr2.prp_sha256 == kSelftestPrpSha,
                  fmt("downloaded=%zu skipped=%zu", cr2.downloaded.size(), cr2.skipped_wire.size()));
        }
        srv.stop_server();
        remove_tree(tdir);
        check("selftest temp dir cleaned", !dir_exists(tdir), wide_to_utf8(tdir));
    }

    // ---- Synthetic COMPLETE capture (2 chunks, section flag cleared, build filled, partial upgraded)
    {
        std::string d0 = rec(1, true, "AAAA", 0.0f) + rec(2, false, "BB", 0.5f);
        std::string d1 = rec(3, false, "CCC", 0.25f);
        std::string w0 = zstd_raw_encode((const uint8_t*)d0.data(), d0.size());
        std::string w1 = zstd_raw_encode((const uint8_t*)d1.data(), d1.size());
        std::string h0 = sha256_hex(w0), h1 = sha256_hex(w1);
        std::string synmatch = "0000000000000001-0000000000000002";
        std::string sm =
            "{\"version\":1,\"epoch\":1,\"final\":true,\"paused\":false,\"desc_hi\":0,\"desc_lo\":0,\"header\":{"
            "\"magic\":158364272,\"build\":0,\"map\":0,\"mode\":0,\"param\":0,\"flags\":2,\"tickMS\":16,\"stepMS\":0,"
            "\"team0_color\":0,\"team1_color\":0,\"instance_id\":{\"seq_hi\":0,\"seq_lo\":1,\"src_hi\":0,\"src_lo\":2}},"
            "\"channels\":[{\"channel\":1,\"chunks\":[";
        sm += "{\"offset\":0,\"time\":0.0,\"end\":0.5,\"size\":" + std::to_string(w0.size()) + ",\"hash\":\"" + h0 +
              "\",\"keyframes\":[{\"t\":0.0,\"o\":0}]},";
        sm += "{\"offset\":" + std::to_string(d0.size()) + ",\"time\":0.5,\"end\":0.75,\"size\":" +
              std::to_string(w1.size()) + ",\"hash\":\"" + h1 + "\",\"keyframes\":[{\"t\":0.5,\"o\":0}]}";
        sm += "]}]}";
        JValue synman;
        std::string synperr;
        bool synparse = json_parse(sm, synman, synperr);
        LoopbackServer s2;
        s2.manifest_bytes = sm;
        s2.match = synmatch;
        s2.wires[h0] = w0;
        s2.wires[h1] = w1;
        std::string s2err;
        bool s2ok = synparse && s2.start(s2err);
        std::wstring t2 = join_path(temp_dir(), L"iris_selftest_complete_" +
                                                     std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(t2);
        ensure_dir(t2);
        // stale partial from an earlier incomplete capture must be removed after the complete file is written
        {
            std::wstring smdir = join_path(t2, utf8_to_wide(synmatch));
            ensure_dir(smdir);
            std::string werr;
            write_file_atomic(join_path(smdir, L"replay.partial.prp"), "stale", 5, &werr);
            write_file_atomic(join_path(smdir, L"meta.partial.json"), "{}", 2, &werr);
            write_file_atomic(join_path(smdir, L"manifest.partial.json"), "{}", 2, &werr);
        }
        CaptureResult crc;
        if (s2ok) {
            CaptureInput ci;
            ci.match_id = synmatch;
            ci.root = L"http://127.0.0.1:" + std::to_wstring(s2.port) + L"/";
            ci.out_dir = t2;
            ci.timeout_s = 5;
            ci.retries = 2;
            ci.retry_delay_s = 0.05;
            crc = capture_replay(ci);
        }
        std::wstring synmdir = join_path(t2, utf8_to_wide(synmatch));
        std::wstring complete_path = join_path(synmdir, L"replay.prp");
        std::wstring partial_path = join_path(synmdir, L"replay.partial.prp");
        std::string pdata;
        bool have_complete = file_exists(complete_path) && read_file(complete_path, pdata);
        // Expected assembly for comparison
        std::map<size_t, std::string> decmap;
        decmap[0] = d0;
        decmap[1] = d1;
        std::string expout;
        AssembleReport exprep;
        bool expok = synparse && assemble_prp(synman, decmap, expout, exprep);
        PrpHeader sph{};
        std::string smid, spherr;
        bool sphok = have_complete && parse_prp_header((const uint8_t*)pdata.data(), pdata.size(), sph, smid, spherr);
        StreamInfo sps = have_complete ? parse_record_stream((const uint8_t*)pdata.data() + kPrpHeaderSize,
                                                             pdata.size() - kPrpHeaderSize)
                                       : StreamInfo{};
        bool sha_ok = have_complete && expok && sha256_hex(pdata) == exprep.prp_sha256;
        const JValue* scv = nullptr;
        {
            std::wstring scp = join_path(synmdir, L"manifest.json");
            std::string scraw, scerr;
            JValue sc;
            if (file_exists(scp) && read_file(scp, scraw) && json_parse(scraw, sc, scerr)) {
                scv = sc.get("complete");
                check("complete capture sidecar: complete=true, state=complete",
                      scv && scv->type == JValue::Bool && scv->b && sc.get("state") &&
                          sc.get("state")->type == JValue::String && sc.get("state")->s == "complete");
            } else {
                check("complete capture sidecar: complete=true, state=complete", false, "sidecar missing/invalid");
            }
        }
        check("complete capture: 2/2 chunks, state=complete, file <match>\\replay.prp written",
              s2ok && crc.ok && crc.complete && crc.state == "complete" && crc.decoded_chunks == 2 &&
                  crc.wire_chunks == 2 && crc.downloaded.size() == 2 && have_complete &&
                  crc.prp_file == synmatch + "\\replay.prp" && file_exists(join_path(synmdir, L"meta.json")),
              crc.error.empty() ? crc.prp_path : crc.error);
        check("complete capture: stale partial files removed (replay.partial.prp/meta.partial.json/manifest.partial.json)",
              !file_exists(partial_path) && !file_exists(join_path(synmdir, L"meta.partial.json")) &&
                  !file_exists(join_path(synmdir, L"manifest.partial.json")));
        check("complete capture: header build 0 -> 104319, section flag cleared (flags 0)",
              sphok && sph.build == kClientBuild && sph.flags == 0 && smid == synmatch,
              fmt("build=%u flags=%u match=%s", sph.build, (unsigned)sph.flags, smid.c_str()));
        check("complete capture: record stream 3 records, terminated, last_seq 3, 1 terminator, sha matches assembly",
              have_complete && expok && sha_ok && sps.ok && sps.records == 3 && sps.terminated && sps.last_seq == 3,
              sha_ok ? sha256_hex(pdata) : std::string("sha mismatch"));
        if (s2ok) s2.stop_server();
        remove_tree(t2);
    }

    // ---- Strict harvest (live): all-or-nothing, atomic replace, cleanup on every failure
    {
        std::string d0 = rec(1, true, "AAAA", 0.0f) + rec(2, false, "BB", 0.5f);
        std::string d1 = rec(3, false, "CCC", 0.5f);
        std::string d2 = rec(4, false, "DDDD", 0.5f);
        std::string w0 = zstd_raw_encode((const uint8_t*)d0.data(), d0.size());
        std::string w1 = zstd_raw_encode((const uint8_t*)d1.data(), d1.size());
        std::string w2 = zstd_raw_encode((const uint8_t*)d2.data(), d2.size());
        std::string h0 = sha256_hex(w0), h1 = sha256_hex(w1), h2 = sha256_hex(w2);
        const std::string M1 = "0000000000000001-0000000000000002";
        const std::string M2 = "0000000000000011-0000000000000012";
        const std::string M3 = "0000000000000021-0000000000000022";
        const std::string M4 = "0000000000000031-0000000000000032";
        const std::string M5 = "0000000000000041-0000000000000042";
        auto first16 = [](const std::string& m) { return m.substr(0, 16); };
        auto second16 = [](const std::string& m) { return m.substr(17, 16); };
        std::string man1 = make_test_manifest(first16(M1), second16(M1), {w0, w1});
        std::string man2 = make_test_manifest(first16(M2), second16(M2), {w0, w1, w2});
        std::string man3 = make_test_manifest(first16(M3), second16(M3), {w0, w1});
        std::string man4 = make_test_manifest(first16(M4), second16(M4), {w0, w1, w2});
        std::string man5 = make_test_manifest(first16(M5), second16(M5), {w0, w1, w2});

        // Manifest summary helper
        ManifestInfo mi_ok = parse_manifest_info(man2, M2);
        ManifestInfo mi_bad = parse_manifest_info(man2, M1);
        check("strict: manifest summary (chunks/wire bytes/duration) + match id mismatch rejected",
              mi_ok.ok && mi_ok.match_id == M2 && mi_ok.chunks == 3 && mi_ok.wire_bytes == w0.size() + w1.size() + w2.size() &&
                  std::fabs(mi_ok.duration_s - 1.5) < 1e-9 && !mi_bad.ok,
              mi_bad.error);

        // Automatic deadline formula
        check("strict: auto deadline max(10, ceil(wire/1.5MiB)+10)",
              auto_harvest_deadline_s(1351472) == 11.0 && auto_harvest_deadline_s(30ull * 1048576ull) == 30.0 &&
                  auto_harvest_deadline_s(0) == 10.0,
              fmt("1.35MB=%.0f 30MB=%.0f 0=%.0f", auto_harvest_deadline_s(1351472),
                  auto_harvest_deadline_s(30ull * 1048576ull), auto_harvest_deadline_s(0)));

        // Memory hint extraction
        {
            std::string blob = std::string("junk r/07723ea2154c13f8-0603c9885ed21694/ mid "
                                           "r/07723ea2154c13f8-0603c9885ed21694/manifest.json "
                                           "http://132.145.201.135:13728/ x https://proxy.example:8443/base "
                                           "\"http://10.0.0.5:23728/\" r/zzzz r/07723ea2154c13f8-0603c9885ed2169X/ "
                                           "http://nope/ http://host:0/");
            MemoryHints h;
            extract_live_hints(blob.data(), blob.size(), h);
            bool match_ok = h.matches.size() == 1 && h.matches[0].first == "07723ea2154c13f8-0603c9885ed21694" &&
                            h.matches[0].second == 2;
            bool mref_ok = h.manifest_refs.size() == 1 &&
                           h.manifest_refs[0].first == "07723ea2154c13f8-0603c9885ed21694" && h.manifest_refs[0].second == 1;
            bool roots_ok = h.roots.size() == 3 && h.roots[0].first == "http://132.145.201.135:13728/" &&
                            h.roots[1].first == "https://proxy.example:8443/" &&
                            h.roots[2].first == "http://10.0.0.5:23728/";
            check("strict: memory hint extraction finds r/<id>/ + manifest ref + http(s) roots only",
                  match_ok && mref_ok && roots_ok,
                  fmt("matches=%zu refs=%zu roots=%zu", h.matches.size(), h.manifest_refs.size(), h.roots.size()));
        }

        std::wstring base_tmp = join_path(temp_dir(), L"iris_selftest_strict_" +
                                                         std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(base_tmp);
        ensure_dir(base_tmp);

        // A. Success + atomic replace of a prior complete export
        {
            LoopbackServer s;
            s.manifest_bytes = man1;
            s.match = M1;
            s.wires[h0] = w0;
            s.wires[h1] = w1;
            std::string serr;
            bool sok = s.start(serr);
            std::wstring t3 = join_path(base_tmp, L"ok");
            ensure_dir(t3);
            StrictHarvestInput hi;
            hi.match_id = M1;
            hi.root = L"http://127.0.0.1:" + std::to_wstring(s.port) + L"/";
            hi.out_dir = t3;
            hi.chunk_timeout_s = 5;
            hi.retries = 2;
            hi.retry_delay_s = 0.05;
            StrictHarvestResult r1 = sok ? harvest_replay_strict(hi) : StrictHarvestResult{};
            std::wstring m1dir = join_path(t3, utf8_to_wide(M1));
            std::wstring prp = join_path(m1dir, L"replay.prp");
            std::wstring sc = join_path(m1dir, L"manifest.json");
            std::wstring partial = join_path(m1dir, L"replay.partial.prp");
            std::wstring meta1 = join_path(m1dir, L"meta.json");
            std::string prp_bytes, sc_raw, psha1, meta_raw;
            bool have1 = read_file(prp, prp_bytes) && sha256_hex(prp_bytes) == r1.prp_sha256;
            bool sc1 = read_file(sc, sc_raw) && sc_raw.find("\"complete\": true") != std::string::npos &&
                       sc_raw.find("\"strict\": true") != std::string::npos;
            bool meta1_ok = read_file(meta1, meta_raw) && meta_raw.find("\"source\": \"http\"") != std::string::npos &&
                            meta_raw.find("\"name\": \"Replay 00000000\"") != std::string::npos &&
                            meta_raw.find("\"map\": 91") != std::string::npos &&
                            meta_raw.find("\"live_origin\"") != std::string::npos &&
                            meta_raw.find("\"status\": \"live\"") != std::string::npos;
            check("strict: complete harvest 2/2 -> <match>\\replay.prp + manifest.json + meta.json (live_origin) only",
                  sok && r1.ok && r1.complete && r1.decoded_chunks == 2 && r1.total_chunks == 2 && have1 && sc1 && meta1_ok &&
                      !file_exists(partial) && count_files(m1dir, L"*") == 3 && count_files(t3, L"*") == 0 &&
                      count_dirs(t3, L".iris-harvest-*") == 0 &&
                      r1.prp_file == M1 + "\\replay.prp" && std::fabs(r1.deadline_s - 11.0) < 1e-9,
                  r1.ok ? fmt("size=%zu elapsed=%.2f", r1.prp_size, r1.elapsed_s) : r1.error);
            psha1 = r1.prp_sha256;
            // stale partial + user-edited meta + second run replaces complete export atomically (meta preserved)
            {
                std::string werr;
                write_file_atomic(partial, "stale-partial", 13, &werr);
                ExportFile ef;
                ef.name = utf8_to_wide(M1) + L"\\replay.prp";
                ef.full_path = prp;
                ef.folder = m1dir;
                ef.match_id = M1;
                ef.size = prp_bytes.size();
                ef.mtime = file_mtime_unix(prp);
                ReplayMeta mm;
                std::string merr;
                bool mok = load_replay_meta(t3, ef, mm, true, &merr);
                mm.display_name = L"User Named Match";
                mm.updated_utc = now_iso();
                mok = mok && save_replay_meta(mm, &merr);
                (void)mok;
            }
            StrictHarvestResult r2 = sok ? harvest_replay_strict(hi) : StrictHarvestResult{};
            std::string prp_bytes2, meta_after;
            bool have2 = read_file(prp, prp_bytes2) && sha256_hex(prp_bytes2) == psha1;
            bool meta_kept = read_file(meta1, meta_after) && meta_after.find("\"name\": \"User Named Match\"") != std::string::npos &&
                             meta_after.find("\"live_origin\"") != std::string::npos;
            check("strict: re-harvest atomically replaces prior export, removes stale partial, keeps edited meta",
                  r2.ok && r2.complete && r2.replaced_existing && have2 && meta_kept && !file_exists(partial) &&
                      count_files(m1dir, L"*") == 3 && count_dirs(t3, L".iris-harvest-*") == 0,
                  r2.ok ? fmt("replaced=%d meta_kept=%d", (int)r2.replaced_existing, (int)meta_kept) : r2.error);
            // failure with existing complete export + stale partial: complete export is preserved, partial removed
            if (sok) s.stop_server();
            {
                std::string werr;
                write_file_atomic(partial, "stale-partial", 13, &werr);
            }
            StrictHarvestInput hf = hi;
            hf.root = L"http://127.0.0.1:" + std::to_wstring(s.port) + L"/";  // server stopped -> connection refused
            hf.retries = 1;
            hf.chunk_timeout_s = 1;
            StrictHarvestResult rf = harvest_replay_strict(hf);
            std::string after;
            bool prior_intact = read_file(prp, after) && sha256_hex(after) == psha1 && file_exists(sc);
            check("strict: failed harvest preserves prior complete export, removes stale .partial.prp, clean error",
                  !rf.ok && !rf.complete && !rf.error.empty() &&
                      rf.error.find("partial output removed") != std::string::npos && prior_intact &&
                      !file_exists(partial) && count_dirs(t3, L".iris-harvest-*") == 0,
                  rf.error);
        }

        // B. Missing chunk (404): prior incomplete files removed, no outputs left
        {
            LoopbackServer s;
            s.manifest_bytes = man2;
            s.match = M2;
            s.wires[h0] = w0;  // h1 missing -> 404
            s.wires[h2] = w2;
            std::string serr;
            bool sok = s.start(serr);
            std::wstring t4 = join_path(base_tmp, L"missing");
            ensure_dir(t4);
            {
                std::string werr;
                std::wstring m2dir = join_path(t4, utf8_to_wide(M2));
                ensure_dir(m2dir);
                write_file_atomic(join_path(m2dir, L"replay.prp"), "garbage-incomplete", 18, &werr);
                write_file_atomic(join_path(m2dir, L"manifest.json"), "{\"complete\":false}", 17, &werr);
                write_file_atomic(join_path(m2dir, L"replay.partial.prp"), "stale", 5, &werr);
            }
            StrictHarvestInput hi;
            hi.match_id = M2;
            hi.root = L"http://127.0.0.1:" + std::to_wstring(s.port) + L"/";
            hi.out_dir = t4;
            hi.chunk_timeout_s = 5;
            hi.retries = 1;
            StrictHarvestResult r = sok ? harvest_replay_strict(hi) : StrictHarvestResult{};
            check("strict: missing chunk 404 -> incomplete replay (1/3 chunks), error, zero artifacts (prior incomplete removed)",
                  !r.ok && r.decoded_chunks == 1 && r.total_chunks == 3 &&
                      r.error.find("incomplete replay (1/3 chunks)") != std::string::npos &&
                      r.error.find("chunk 1/3: HTTP 404") != std::string::npos &&
                      r.error.find("partial output removed") != std::string::npos &&
                      count_files(t4, L"*") == 0 && !dir_exists(join_path(t4, utf8_to_wide(M2))) &&
                      count_dirs(t4, L".iris-harvest-*") == 0,
                  r.error);
            if (sok) s.stop_server();
        }

        // C. Hash mismatch
        {
            std::string badw0 = w0;
            badw0[badw0.size() / 2] ^= 0x5A;
            LoopbackServer s;
            s.manifest_bytes = man3;
            s.match = M3;
            s.wires[h0] = badw0;  // same size as manifest says, wrong sha
            s.wires[h1] = w1;
            std::string serr;
            bool sok = s.start(serr);
            std::wstring t5 = join_path(base_tmp, L"hash");
            ensure_dir(t5);
            StrictHarvestInput hi;
            hi.match_id = M3;
            hi.root = L"http://127.0.0.1:" + std::to_wstring(s.port) + L"/";
            hi.out_dir = t5;
            hi.chunk_timeout_s = 5;
            hi.retries = 1;
            StrictHarvestResult r = sok ? harvest_replay_strict(hi) : StrictHarvestResult{};
            check("strict: chunk sha256 mismatch -> fails with zero artifacts",
                  !r.ok && r.decoded_chunks == 0 && r.total_chunks == 2 &&
                      r.error.find("sha256 mismatch") != std::string::npos &&
                      r.error.find("partial output removed") != std::string::npos &&
                      count_files(t5, L"*") == 0 && count_dirs(t5, L".iris-harvest-*") == 0,
                  r.error);
            if (sok) s.stop_server();
        }

        // D. Cancellation mid-harvest
        {
            LoopbackServer s;
            s.manifest_bytes = man4;
            s.match = M4;
            s.wires[h0] = w0;
            s.wires[h1] = w1;
            s.wires[h2] = w2;
            s.delay_hash = h1;
            s.delay_ms = 600;
            std::string serr;
            bool sok = s.start(serr);
            std::wstring t6 = join_path(base_tmp, L"cancel");
            ensure_dir(t6);
            std::atomic<bool> cancel{false};
            std::thread killer([&cancel]() {
                Sleep(200);
                cancel.store(true);
            });
            StrictHarvestInput hi;
            hi.match_id = M4;
            hi.root = L"http://127.0.0.1:" + std::to_wstring(s.port) + L"/";
            hi.out_dir = t6;
            hi.chunk_timeout_s = 10;
            hi.retries = 1;
            hi.cancel = &cancel;
            StrictHarvestResult r = sok ? harvest_replay_strict(hi) : StrictHarvestResult{};
            killer.join();
            check("strict: cancel mid-harvest -> cancelled=true, error, zero artifacts",
                  !r.ok && r.cancelled && r.error.find("cancelled") != std::string::npos &&
                      r.error.find("partial output removed") != std::string::npos && count_files(t6, L"*") == 0 &&
                      count_dirs(t6, L".iris-harvest-*") == 0 && r.elapsed_s >= 0.1 && r.decoded_chunks >= 1 && r.decoded_chunks < 3,
                  r.error + fmt(" (decoded=%zu/3 elapsed=%.2f)", r.decoded_chunks, r.elapsed_s));
            if (sok) s.stop_server();
        }

        // E. Overall deadline override
        {
            LoopbackServer s;
            s.manifest_bytes = man5;
            s.match = M5;
            s.wires[h0] = w0;
            s.wires[h1] = w1;
            s.wires[h2] = w2;
            s.delay_hash = h1;
            s.delay_ms = 1600;
            std::string serr;
            bool sok = s.start(serr);
            std::wstring t7 = join_path(base_tmp, L"deadline");
            ensure_dir(t7);
            StrictHarvestInput hi;
            hi.match_id = M5;
            hi.root = L"http://127.0.0.1:" + std::to_wstring(s.port) + L"/";
            hi.out_dir = t7;
            hi.chunk_timeout_s = 10;
            hi.retries = 1;
            hi.overall_timeout_s = 0.8;
            StrictHarvestResult r = sok ? harvest_replay_strict(hi) : StrictHarvestResult{};
            check("strict: overall deadline override bounds stalled chunk -> fails in time, zero artifacts",
                  !r.ok && r.deadline_s == 0.8 && r.error.find("overall deadline exceeded (0.8 s)") != std::string::npos &&
                      r.error.find("partial output removed") != std::string::npos && r.elapsed_s < 1.6 &&
                      count_files(t7, L"*") == 0 && count_dirs(t7, L".iris-harvest-*") == 0,
                  r.error + fmt(" (elapsed=%.2f)", r.elapsed_s));
            if (sok) s.stop_server();
        }

        remove_tree(base_tmp);
        check("strict: temp dirs cleaned", !dir_exists(base_tmp), wide_to_utf8(base_tmp));
    }

    // ---- Replay Manager metadata (<match>.meta.json)
    {
        std::wstring tmeta = join_path(temp_dir(), L"iris_selftest_meta_" +
                                                      std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(tmeta);
        ensure_dir(tmeta);
        const std::string A = "4e6be95aad8b8d32-5babd045b03577aa";
        const std::string B = "1111222233334444-5555666677778888";
        const std::string C = "aaaabbbbccccdddd-eeeeddddccccbbbb";
        std::string werr;
        auto write_str = [&](const std::wstring& p, const std::string& s) { write_file_atomic(p, s.data(), s.size(), &werr); };
        auto find_entry = [](const std::vector<ReplayEntry>& v, const std::string& mid) -> const ReplayEntry* {
            for (const auto& e : v)
                if (e.meta.match_id == mid) return &e;
            return nullptr;
        };

        // A: local-store harvest sidecar (start with fractional seconds, end, seconds)
        write_str(join_path(tmeta, utf8_to_wide(A) + L".prp"), "PRPDATA-A");
        write_str(join_path(tmeta, utf8_to_wide(A) + L".manifest.json"),
                  "{\"schema\":1,\"source\":\"local-store\",\"generated\":\"2026-12-31T20:53:14+05:00\","
                  "\"start\":\"2027-01-01T01:07:40.6910109Z\",\"end\":\"2027-01-01T01:13:39.6350109Z\","
                  "\"seconds\":358.944}");
        auto entries = list_replay_entries(tmeta, true);
        const ReplayEntry* ea = find_entry(entries, A);
        int64_t exp_start = 0;
        {
            std::string derr;
            parse_datetime_to_epoch(L"2027-01-01T01:07:40Z", false, exp_start, derr);
        }
        bool metaA_exists = file_exists(join_path(join_path(tmeta, utf8_to_wide(A)), L"meta.json"));
        check("meta: legacy flat local-store sidecar migrated -> <match>\\meta.json (name Replay <id8>, start UTC, source, seconds)",
              ea && ea->meta.has_meta_file && metaA_exists && ea->meta.display_name == L"Replay 4e6be95a" &&
                  ea->meta.happened_at == L"2027-01-01T01:07:40Z" && ea->meta.happened_epoch == exp_start &&
                  ea->meta.source == "local-store" && std::fabs(ea->meta.duration_s - 358.944) < 1e-6 &&
                  ea->meta.match_id == A,
              ea ? (wide_to_utf8(ea->meta.display_name) + " " + wide_to_utf8(ea->meta.happened_at) + " " + ea->meta.source)
                 : std::string("missing"));

        // Rename + edit happened date (local input -> UTC ISO), reload, and ensure_replay_meta must not clobber it
        bool saved_ok = false;
        if (ea) {
            ExportFile ef = ea->file;
            ReplayMeta mm = ea->meta;
            mm.display_name = L"Ranked — Ω Match";
            std::wstring iso;
            std::string derr;
            bool norm_ok = normalize_local_datetime_input(L"2027-01-02 03:04", iso, derr);
            std::string serr;
            mm.happened_at = iso;
            mm.updated_utc = now_iso();
            saved_ok = norm_ok && save_replay_meta(mm, &serr);
            ensure_replay_meta(tmeta, ef.name);
        }
        auto entries2 = list_replay_entries(tmeta, true);
        const ReplayEntry* ea2 = find_entry(entries2, A);
        std::wstring exp_iso;
        {
            std::string derr;
            normalize_local_datetime_input(L"2027-01-02 03:04", exp_iso, derr);
        }
        check("meta: rename + local date edit saved atomically, reloaded, and preserved by ensure_replay_meta",
              saved_ok && ea2 && ea2->meta.display_name == L"Ranked — Ω Match" && !exp_iso.empty() &&
                  ea2->meta.happened_at == exp_iso &&
                  local_display_from_iso(ea2->meta.happened_at) == L"2027-01-02 03:04",
              ea2 ? (wide_to_utf8(ea2->meta.display_name) + " " + wide_to_utf8(ea2->meta.happened_at) + " local=" +
                     wide_to_utf8(local_display_from_iso(ea2->meta.happened_at)))
                  : std::string("missing"));

        // Date parsing / validation
        {
            std::wstring iso1, iso2, iso3;
            std::string e1, e2, e3, e4, e5;
            bool ok1 = normalize_local_datetime_input(L"2027-01-01T10:00+02:00", iso1, e1) && iso1 == L"2027-01-01T08:00:00Z";
            bool ok2 = normalize_local_datetime_input(L"2027-01-01", iso2, e2) && local_display_from_iso(iso2) == L"2027-01-01 00:00";
            bool ok3 = normalize_local_datetime_input(L"2027-01-03T04:05:06Z", iso3, e3) && iso3 == L"2027-01-03T04:05:06Z";
            bool bad1 = !normalize_local_datetime_input(L"2027-02-30 10:00", iso1, e4) && !e4.empty();
            bool bad2 = !normalize_local_datetime_input(L"garbage", iso1, e5) && !e5.empty();
            check("meta: date input validation (offset->UTC, local midnight, Z passthrough, rejects Feb 30/garbage)",
                  ok1 && ok2 && ok3 && bad1 && bad2, fmt("ok=%d%d%d bad=%d%d", (int)ok1, (int)ok2, (int)ok3, (int)bad1, (int)bad2));
        }

        // B: strict HTTP harvest sidecar (embedded manifest map/mode, capture.strict, duration_total_s)
        write_str(join_path(tmeta, utf8_to_wide(B) + L".prp"), "PRPDATA-B");
        write_str(join_path(tmeta, utf8_to_wide(B) + L".manifest.json"),
                  "{\"schema\":1,\"tool\":\"iris 1.1.0\",\"generated\":\"2026-12-31T21:10:00+05:00\","
                  "\"manifest_source\":\"http\",\"complete\":true,\"state\":\"complete\",\"manifest\":{\"version\":1,"
                  "\"header\":{\"magic\":158364272,\"build\":104319,\"map\":91,\"mode\":20,\"instance_id\":{\"seq_hi\":0,"
                  "\"seq_lo\":0,\"src_hi\":0,\"src_lo\":0}},\"channels\":[{\"channel\":1,\"chunks\":[{\"offset\":0,"
                  "\"time\":0.0,\"end\":77.28,\"size\":100,\"hash\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
                  "aaaaaaaaaaaaaaaa\",\"keyframes\":[]}]}]},\"capture\":{\"strict\":true,\"duration_total_s\":77.28}}");
        // C: bare .prp without sidecar/meta -> defaults from file mtime
        write_str(join_path(tmeta, utf8_to_wide(C) + L".prp"), "PRPDATA-C");
        auto entries3 = list_replay_entries(tmeta, true);
        const ReplayEntry* eb = find_entry(entries3, B);
        const ReplayEntry* ec = find_entry(entries3, C);
        double cmtime = file_mtime_unix(join_path(join_path(tmeta, utf8_to_wide(C)), L"replay.prp"));
        check("meta: strict HTTP sidecar defaults (source http, generated-time happened_at, duration, map/mode)",
              eb && eb->meta.has_meta_file && eb->meta.source == "http" && eb->meta.happened_at == L"2026-12-31T16:10:00Z" &&
                  std::fabs(eb->meta.duration_s - 77.28) < 1e-6 && eb->meta.has_map && eb->meta.map == 91 &&
                  eb->meta.has_mode && eb->meta.mode == 20 && eb->meta.display_name == L"Replay 11112222",
              eb ? (wide_to_utf8(eb->meta.happened_at) + " " + eb->meta.source + " " + fmt("%.2f", eb->meta.duration_s))
                 : std::string("missing"));
        check("meta: bare export defaults (Replay <id8>, unknown source, happened_at from file mtime UTC, meta written)",
              ec && ec->meta.has_meta_file && ec->meta.source == "unknown" && ec->meta.display_name == L"Replay aaaabbbb" &&
                  std::fabs((double)ec->meta.happened_epoch - cmtime) <= 3.0 && !ec->meta.happened_at.empty() &&
                  ec->meta.happened_epoch > 0 && file_exists(join_path(join_path(tmeta, utf8_to_wide(C)), L"meta.json")),
              ec ? (wide_to_utf8(ec->meta.display_name) + " " + wide_to_utf8(ec->meta.happened_at)) : std::string("missing"));
        auto skey = [](const ReplayEntry& e) -> int64_t {
            return e.meta.happened_epoch > 0 ? e.meta.happened_epoch : (int64_t)e.meta.mtime;
        };
        check("meta: listing sorted by happened_at desc (edited A first)",
              entries3.size() == 3 && entries3[0].meta.match_id == A && skey(entries3[0]) >= skey(entries3[1]) &&
                  skey(entries3[1]) >= skey(entries3[2]),
              entries3.size() == 3 ? (entries3[0].meta.match_id.substr(0, 8) + " >= " + entries3[1].meta.match_id.substr(0, 8) +
                                      " >= " + entries3[2].meta.match_id.substr(0, 8))
                                   : std::string("count!=3"));

        // Delete: complete removes .prp + sidecars + meta + raw folder; partial removes only partial + partial meta
        const std::string D = "9999000011112222-3333444455556666";
        std::wstring ddir = join_path(tmeta, utf8_to_wide(D));
        std::wstring dp = join_path(ddir, L"replay.prp");
        std::wstring dm = join_path(ddir, L"manifest.json");
        std::wstring dmeta = join_path(ddir, L"meta.json");
        std::wstring rawdir = join_path(join_path(ddir, L"raw"), L"wire");
        ensure_dir(rawdir);
        write_str(dp, "PRPDATA-D");
        write_str(dm, "{\"schema\":1}");
        write_str(join_path(rawdir, L"x.zst"), "raw");
        ExportFile edf;
        edf.name = utf8_to_wide(D) + L"\\replay.prp";
        edf.full_path = dp;
        edf.folder = ddir;
        edf.match_id = D;
        edf.size = 9;
        edf.mtime = file_mtime_unix(dp);
        ReplayMeta dmta;
        load_replay_meta(tmeta, edf, dmta, true, nullptr);
        std::string del_err;
        bool del_ok = delete_replay_entry(tmeta, edf, &del_err);
        bool complete_gone = !file_exists(dp) && !file_exists(dm) && !file_exists(dmeta) && !dir_exists(ddir);
        // partial of B (canonical folder sibling): delete partial keeps complete export
        std::wstring bdir = join_path(tmeta, utf8_to_wide(B));
        std::wstring bpart_rel = utf8_to_wide(B) + L"\\replay.partial.prp";
        std::wstring bpart_full = join_path(bdir, L"replay.partial.prp");
        write_str(bpart_full, "PRPDATA-B-PARTIAL");
        ensure_replay_meta(tmeta, bpart_rel);
        std::wstring bpartmeta = join_path(bdir, L"meta.partial.json");
        ExportFile epf;
        epf.name = bpart_rel;
        epf.full_path = bpart_full;
        epf.folder = bdir;
        epf.match_id = B;
        epf.partial = true;
        epf.size = 18;
        epf.mtime = file_mtime_unix(epf.full_path);
        bool part_del = delete_replay_entry(tmeta, epf, &del_err);
        bool part_gone = !file_exists(epf.full_path) && !file_exists(bpartmeta);
        bool complete_kept = file_exists(join_path(bdir, L"replay.prp")) && file_exists(join_path(bdir, L"manifest.json")) &&
                             file_exists(join_path(bdir, L"meta.json"));
        check("meta: delete complete removes demo folder+raw; delete partial keeps complete sibling",
              del_ok && complete_gone && part_del && part_gone && complete_kept,
              del_err.empty() ? "ok" : del_err);
        remove_tree(tmeta);
        check("meta: temp dir cleaned", !dir_exists(tmeta), wide_to_utf8(tmeta));
    }

    // ---- v1.2.0 library layout: migration, tags, Add Demo, bundle, offline store, live check
    // ---- Migration: legacy flat files + raw folder -> canonical demo folders
    {
        std::wstring tlib = join_path(temp_dir(), L"iris_selftest_lib_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(tlib);
        ensure_dir(tlib);
        const std::string M = "aaaa000011112222-bbbb333344445555";
        const std::string P = "cccc000011112222-dddd333344445555";
        const std::wstring wM = utf8_to_wide(M), wP = utf8_to_wide(P);
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        bool seed_ok = true;
        seed_ok = seed_ok && write_str(join_path(tlib, wM + L".prp"), "PRPDATA-M");
        seed_ok = seed_ok &&
                  write_str(join_path(tlib, wM + L".manifest.json"),
                            "{\"schema\":1,\"source\":\"local-store\",\"generated\":\"2027-01-02T03:04:05Z\"}");
        seed_ok = seed_ok &&
                  write_str(join_path(tlib, wM + L".meta.json"),
                            "{\"version\":1,\"match_id\":\"" + M +
                                "\",\"name\":\"Legacy Name\",\"happened_at\":\"2027-01-02T03:04:05Z\","
                                "\"source\":\"local-store\",\"unknown_field\":\"keep-me\",\"live_origin\":{\"root\":"
                                "\"http://127.0.0.1:13728/\",\"match_id\":\"" +
                                M + "\",\"last_seen_utc\":\"2027-01-02T03:05:00Z\",\"status\":\"live\"}}");
        // legacy raw folder (contains its own raw manifest.json)
        ensure_dir(join_path(join_path(tlib, wM), L"wire"));
        ensure_dir(join_path(join_path(tlib, wM), L"decoded"));
        seed_ok = seed_ok && write_str(join_path(join_path(join_path(tlib, wM), L"wire"), L"x.zst"), "rawchunk");
        seed_ok = seed_ok && write_str(join_path(join_path(join_path(tlib, wM), L"decoded"), L"c.bin"), "dec");
        seed_ok = seed_ok && write_str(join_path(join_path(tlib, wM), L"manifest.json"), "{\"raw\":true}");
        // legacy flat partial only (partial meta + sidecar)
        seed_ok = seed_ok && write_str(join_path(tlib, wP + L".partial.prp"), "PARTIAL-P");
        seed_ok = seed_ok &&
                  write_str(join_path(tlib, wP + L".partial.meta.json"),
                            "{\"version\":1,\"match_id\":\"" + P +
                                "\",\"name\":\"Partial Legacy\",\"happened_at\":\"2027-01-03T00:00:00Z\",\"source\":\"capture\"}");
        seed_ok = seed_ok &&
                  write_str(join_path(tlib, wP + L".manifest.json"),
                            "{\"schema\":1,\"complete\":false,\"state\":\"partial\",\"generated\":\"2027-01-03T00:00:00Z\"}");

        std::vector<std::string> mlog;
        std::string merr;
        int moved = migrate_replay_library(tlib, &mlog, &merr);
        std::wstring mdir = join_path(tlib, wM);
        std::wstring pdir = join_path(tlib, wP);
        bool layout_ok = file_exists(join_path(mdir, L"replay.prp")) &&
                         file_exists(join_path(mdir, L"manifest.json")) && file_exists(join_path(mdir, L"meta.json")) &&
                         file_exists(join_path(join_path(join_path(mdir, L"raw"), L"wire"), L"x.zst")) &&
                         file_exists(join_path(join_path(join_path(mdir, L"raw"), L"decoded"), L"c.bin")) &&
                         file_exists(join_path(join_path(mdir, L"raw"), L"manifest.json"));
        bool flat_gone = !file_exists(join_path(tlib, wM + L".prp")) &&
                         !file_exists(join_path(tlib, wM + L".manifest.json")) &&
                         !file_exists(join_path(tlib, wM + L".meta.json")) &&
                         !file_exists(join_path(tlib, wP + L".partial.prp")) &&
                         !file_exists(join_path(tlib, wP + L".partial.meta.json")) &&
                         !file_exists(join_path(tlib, wP + L".manifest.json"));
        std::string raw_man, sidecar_man;
        read_file(join_path(join_path(mdir, L"raw"), L"manifest.json"), raw_man);
        read_file(join_path(mdir, L"manifest.json"), sidecar_man);
        bool raw_ok = raw_man.find("raw") != std::string::npos && sidecar_man.find("local-store") != std::string::npos;
        bool part_layout = file_exists(join_path(pdir, L"replay.partial.prp")) &&
                           file_exists(join_path(pdir, L"meta.partial.json")) &&
                           file_exists(join_path(pdir, L"manifest.partial.json")) &&
                           !file_exists(join_path(pdir, L"replay.prp"));
        check("migrate: legacy flat prp/manifest/meta + raw folder -> <match>\\replay.prp, manifest.json, meta.json, raw\\...",
              seed_ok && moved > 0 && layout_ok && flat_gone && raw_ok && file_exists(join_path(tlib, L"migration.log")),
              fmt("moved=%d", moved) + (merr.empty() ? "" : " err=" + merr));
        check("migrate: legacy partial (.partial.prp/.partial.meta.json/.manifest.json) -> replay.partial.prp + meta.partial.json + manifest.partial.json",
              seed_ok && part_layout);

        auto entries = list_replay_entries(tlib, false);
        const ReplayEntry* em = nullptr;
        const ReplayEntry* ep = nullptr;
        for (const auto& e : entries) {
            if (e.meta.match_id == M && !e.file.partial) em = &e;
            if (e.meta.match_id == P && e.file.partial) ep = &e;
        }
        bool meta_preserved = em && em->meta.display_name == L"Legacy Name" &&
                              em->meta.live_origin.present && em->meta.live_origin.status == "live" &&
                              em->meta.live_origin.root == "http://127.0.0.1:13728/" &&
                              em->meta.raw_json.get("unknown_field") != nullptr;
        check("migrate: meta name/date/live_origin/unknown fields preserved; partial listed as PARTIAL",
              meta_preserved && ep && ep->meta.display_name == L"Partial Legacy" && ep->file.partial &&
                  ep->meta.meta_path == join_path(pdir, L"meta.partial.json"),
              em ? (wide_to_utf8(em->meta.display_name) + " live=" + em->meta.live_origin.status) : std::string("missing"));

        // Tag semantics
        AvailabilityTags t_lo_in = compute_availability(true, false, em ? em->meta.live_origin : LiveOrigin{}, true);
        AvailabilityTags t_off = compute_availability(true, false, LiveOrigin{}, false);
        AvailabilityTags t_part = compute_availability(true, true, em ? em->meta.live_origin : LiveOrigin{}, false);
        LiveOrigin lo_exp;
        lo_exp.present = true;
        lo_exp.status = "expired";
        AvailabilityTags t_exp = compute_availability(true, false, lo_exp, false);
        AvailabilityTags t_liveonly = compute_availability(false, false, em ? em->meta.live_origin : LiveOrigin{}, false);
        bool tags_clean = true;
        for (const auto& tt : {t_lo_in, t_off, t_part, t_exp, t_liveonly}) {
            std::string j = tt.joined();
            if (j.find("IN GAME") != std::string::npos || j.find("LIBRARY ONLY") != std::string::npos) tags_clean = false;
        }
        check("tags: LIVE + IMPORTED / IMPORTED / PARTIAL / EXPIRED / live-only LIVE; no IN GAME/LIBRARY ONLY tags",
              tags_clean && t_lo_in.primary == "LIVE + IMPORTED" && t_lo_in.joined() == "LIVE + IMPORTED" &&
                  t_lo_in.live && t_lo_in.offline && t_lo_in.offline_ready &&
                  t_off.primary == "IMPORTED" && t_off.joined() == "IMPORTED" && !t_off.live &&
                  t_part.primary == "LIVE + IMPORTED" && t_part.partial && t_part.joined() == "LIVE + IMPORTED · PARTIAL" &&
                  t_exp.expired && !t_exp.live && t_exp.primary == "IMPORTED" && t_exp.joined() == "IMPORTED · EXPIRED" &&
                  t_liveonly.primary == "LIVE" && !t_liveonly.offline && t_liveonly.joined() == "LIVE",
              fmt("lo=%s off=%s part=%s exp=%s liveonly=%s", t_lo_in.joined().c_str(), t_off.joined().c_str(),
                  t_part.joined().c_str(), t_exp.joined().c_str(), t_liveonly.joined().c_str()));
        check("tags: filter semantics All / Live / Imported / Live + Imported (live-only excluded from Imported; library live in both)",
              availability_matches_filter(t_lo_in, 0) && availability_matches_filter(t_lo_in, 1) &&
                  availability_matches_filter(t_lo_in, 2) && availability_matches_filter(t_lo_in, 3) &&
                  availability_matches_filter(t_off, 0) && !availability_matches_filter(t_off, 1) &&
                  availability_matches_filter(t_off, 2) && !availability_matches_filter(t_off, 3) &&
                  availability_matches_filter(t_liveonly, 0) && availability_matches_filter(t_liveonly, 1) &&
                  !availability_matches_filter(t_liveonly, 2) && !availability_matches_filter(t_liveonly, 3));

        // Unknown fields survive a meta save round-trip.
        if (em) {
            ExportFile ef = em->file;
            ReplayMeta mm = em->meta;
            mm.display_name = L"Legacy Renamed";
            mm.updated_utc = now_iso();
            std::string serr;
            save_replay_meta(mm, &serr);
            std::string after;
            read_file(join_path(mdir, L"meta.json"), after);
            check("meta: save preserves unknown fields and live_origin",
                  after.find("\"unknown_field\": \"keep-me\"") != std::string::npos &&
                      after.find("\"live_origin\"") != std::string::npos &&
                      after.find("\"name\": \"Legacy Renamed\"") != std::string::npos);
        }
        // Idempotency
        std::vector<std::string> mlog2;
        int moved2 = migrate_replay_library(tlib, &mlog2, nullptr);
        uint64_t logsz = 0;
        WIN32_FILE_ATTRIBUTE_DATA fad{};
        if (GetFileAttributesExW(join_path(tlib, L"migration.log").c_str(), GetFileExInfoStandard, &fad)) {
            ULARGE_INTEGER u{};
            u.LowPart = fad.nFileSizeLow;
            u.HighPart = fad.nFileSizeHigh;
            logsz = u.QuadPart;
        }
        int moved3 = migrate_replay_library(tlib, nullptr, nullptr);
        WIN32_FILE_ATTRIBUTE_DATA fad2{};
        uint64_t logsz2 = 0;
        if (GetFileAttributesExW(join_path(tlib, L"migration.log").c_str(), GetFileExInfoStandard, &fad2)) {
            ULARGE_INTEGER u{};
            u.LowPart = fad2.nFileSizeLow;
            u.HighPart = fad2.nFileSizeHigh;
            logsz2 = u.QuadPart;
        }
        check("migrate: idempotent (second/third run moves nothing, log unchanged, layout intact)",
              moved2 == 0 && moved3 == 0 && logsz > 0 && logsz == logsz2 && file_exists(join_path(mdir, L"replay.prp")),
              fmt("moved2=%d moved3=%d log=%llu->%llu", moved2, moved3, (unsigned long long)logsz,
                  (unsigned long long)logsz2));
        remove_tree(tlib);
        check("tlib: temp dir cleaned", !dir_exists(tlib), wide_to_utf8(tlib));
    }

    // ---- Add Demo, Export Bundle, tags
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_add_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        ensure_dir(troot);
        std::wstring tlib = join_path(troot, L"lib");
        std::wstring tsrc = join_path(troot, L"src");
        ensure_dir(tlib);
        ensure_dir(tsrc);
        Config cfg;
        cfg.export_dir = tlib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };

        // 1. Loose native zero-ID .prp -> deterministic local match id.
        std::wstring native_src = join_path(tsrc, L"My Native Reel.prp");
        std::string native_data = make_test_reel(0, 0);
        write_str(native_src, native_data);
        AddDemoOptions ao;
        AddDemoResult r1 = add_demo_to_library(tlib, native_src, ao, troot, cfg);
        std::string stored;
        bool stored_ok = file_exists(join_path(tlib, r1.library_rel)) && read_file(join_path(tlib, r1.library_rel), stored) &&
                         stored == native_data;
        std::wstring native_meta = join_path(tlib, r1.match_id.empty() ? L"x" : utf8_to_wide(r1.match_id) + L"\\meta.json");
        std::string native_meta_raw;
        read_file(native_meta, native_meta_raw);
        double src_mtime = file_mtime_unix(native_src);
        int64_t h_ep = 0;
        std::string h_perr;
        bool h_date_ok = parse_datetime_to_epoch(r1.happened_at, true, h_ep, h_perr) &&
                         std::fabs((double)h_ep - src_mtime) <= 5.0;
        check("add-demo: loose .prp with zero header id -> deterministic match id, source=manual, name from filename, date from mtime",
              r1.ok && is_match_id(r1.match_id) && r1.library_rel == utf8_to_wide(r1.match_id) + L"\\replay.prp" &&
                  stored_ok && r1.display_name == L"My Native Reel" && r1.source_path == native_src &&
                  native_meta_raw.find("\"source\": \"manual\"") != std::string::npos && h_date_ok &&
                  file_exists(join_path(tlib, r1.library_rel)),
              r1.ok ? r1.match_id : r1.error);
        AddDemoResult r1b = add_demo_to_library(tlib, native_src, ao, troot, cfg);
        check("add-demo: duplicate identical content is stable/skipped (same deterministic id, no overwrite)",
              r1b.ok && r1b.duplicate && r1b.duplicate_identical && r1b.match_id == r1.match_id && !r1b.updated_meta &&
                  file_exists(join_path(tlib, r1b.library_rel)),
              r1b.error.empty() ? r1b.match_id : r1b.error);

        // 2. Explicit filename match id: duplicate with different content refused.
        const std::string F = "0102030405060708-1112131415161718";
        std::wstring fsrc = join_path(tsrc, utf8_to_wide(F) + L".prp");
        write_str(fsrc, make_test_reel(0, 0));
        AddDemoResult rf1 = add_demo_to_library(tlib, fsrc, ao, troot, cfg);
        std::string reel2 = make_test_reel(0, 0);
        float step2 = 2.5f;
        memcpy(&reel2[kPrpHeaderSize + 16], &step2, 4);
        write_str(fsrc, reel2);
        AddDemoResult rf2 = add_demo_to_library(tlib, fsrc, ao, troot, cfg);
        std::string kept;
        read_file(join_path(tlib, utf8_to_wide(F) + L"\\replay.prp"), kept);
        check("add-demo: match id from filename <m0>-<m1>.prp; different content duplicate refused without overwrite",
              rf1.ok && rf1.match_id == F && !rf2.ok && rf2.duplicate && !rf2.duplicate_identical && rf2.exit_code == 2 &&
                  kept == make_test_reel(0, 0),
              rf2.error);

        // 3. Invalid / partial inputs rejected.
        std::wstring bad_partial = join_path(tsrc, L"bad.partial.prp");
        write_str(bad_partial, make_test_reel(1, 2));
        std::wstring bad_trunc = join_path(tsrc, L"trunc.prp");
        write_str(bad_trunc, std::string("prp\x09", 4) + "short");
        std::wstring bad_body = join_path(tsrc, L"badbody.prp");
        write_str(bad_body, make_test_reel(3, 4).substr(0, kPrpHeaderSize) + "garbage-body");
        AddDemoResult rp = add_demo_to_library(tlib, bad_partial, ao, troot, cfg);
        AddDemoResult rt = add_demo_to_library(tlib, bad_trunc, ao, troot, cfg);
        AddDemoResult rb = add_demo_to_library(tlib, bad_body, ao, troot, cfg);
        check("add-demo: rejects .partial.prp, truncated header, invalid body with clear errors",
              !rp.ok && !rt.ok && !rb.ok && rp.error.find("partial") != std::string::npos &&
                  rt.error.find("header") != std::string::npos && rb.error.find("invalid") != std::string::npos,
              rp.error + " | " + rt.error + " | " + rb.error);

        // 4. Folder with meta/manifest -> name/date from meta; live_origin preserved on identical re-add override.
        const std::string H = "1234567890abcdef-fedcba0987654321";
        const uint64_t H0 = 0x1234567890abcdefull, H1 = 0xfedcba0987654321ull;
        std::wstring fdir = join_path(tsrc, L"SourceFolder");
        ensure_dir(fdir);
        std::string hdata = make_test_reel(H0, H1);
        write_str(join_path(fdir, L"MyReel.prp"), hdata);
        write_str(join_path(fdir, L"MyReel.meta.json"),
                  "{\"version\":1,\"match_id\":\"" + H +
                      "\",\"name\":\"Fancy: Match / 1?\",\"happened_at\":\"2027-01-02T03:04:05Z\",\"source\":\"http\"}");
        write_str(join_path(fdir, L"MyReel.manifest.json"),
                  "{\"schema\":1,\"generated\":\"2027-01-02T05:00:00Z\",\"source\":\"http\"}");
        AddDemoResult rfolder = add_demo_to_library(tlib, fdir, ao, troot, cfg);
        std::wstring hdir = join_path(tlib, utf8_to_wide(H));
        check("add-demo: folder with meta/manifest -> meta name/date kept, manifest copied, source=manual",
              rfolder.ok && rfolder.match_id == H && rfolder.display_name == L"Fancy: Match / 1?" &&
                  rfolder.happened_at == L"2027-01-02T03:04:05Z" && file_exists(join_path(hdir, L"replay.prp")) &&
                  file_exists(join_path(hdir, L"manifest.json")) && file_exists(join_path(hdir, L"meta.json")),
              rfolder.ok ? wide_to_utf8(rfolder.display_name) : rfolder.error);
        std::string hmeta_raw;
        read_file(join_path(hdir, L"meta.json"), hmeta_raw);
        check("add-demo: new meta source field is manual (not copied from source meta)",
              hmeta_raw.find("\"source\": \"manual\"") != std::string::npos);
        // Mark live_origin then re-add identical with name override
        ExportFile efH;
        std::string eerr;
        bool efh_ok = export_from_rel_path(tlib, utf8_to_wide(H) + L"\\replay.prp", efH, &eerr);
        if (efh_ok) set_live_origin_for_entry(tlib, efH, "http://127.0.0.1:13728/", H, "live", nullptr);
        AddDemoOptions ao2 = ao;
        ao2.name = L"Renamed Match";
        AddDemoResult rdup = add_demo_to_library(tlib, fdir, ao2, troot, cfg);
        ReplayMeta hm;
        if (efh_ok) load_replay_meta(tlib, efH, hm, false, nullptr);
        check("add-demo: identical duplicate with --name updates meta and preserves live_origin",
              rdup.ok && rdup.duplicate && rdup.duplicate_identical && rdup.updated_meta &&
                  hm.display_name == L"Renamed Match" && hm.live_origin.present && hm.live_origin.status == "live",
              rdup.error);

        // 5. Folder default name from folder name.
        const std::string H2 = "2222333344445555-6666777788889999";
        std::wstring fdir2 = join_path(tsrc, L"Named From Folder");
        ensure_dir(fdir2);
        write_str(join_path(fdir2, L"whatever.prp"), make_test_reel(0x2222333344445555ull, 0x6666777788889999ull));
        AddDemoResult rfolder2 = add_demo_to_library(tlib, fdir2, ao, troot, cfg);
        check("add-demo: folder without meta defaults name from folder name; match id from PRP header",
              rfolder2.ok && rfolder2.match_id == H2 && rfolder2.display_name == L"Named From Folder",
              rfolder2.ok ? wide_to_utf8(rfolder2.display_name) : rfolder2.error);

        // 6. Export bundle preserves name, sanitizes folder/file, strips live_origin; re-import keeps name.
        if (efh_ok) {
            ReplayMeta hm2;
            load_replay_meta(tlib, efH, hm2, false, nullptr);
            hm2.display_name = L"Fancy: Match / 1?";
            hm2.updated_utc = now_iso();
            save_replay_meta(hm2, nullptr);
        }
        std::wstring bdest = join_path(troot, L"bundles");
        ExportBundleResult br = export_replay_bundle(tlib, efH, bdest);
        std::wstring exp_bdir = join_path(bdest, L"Fancy_ Match _ 1_");
        std::string bmeta_raw;
        if (br.ok) read_file(br.meta_path, bmeta_raw);
        std::string bprp, lprp;
        if (br.ok) {
            read_file(br.prp_path, bprp);
            read_file(join_path(hdir, L"replay.prp"), lprp);
        }
        check("export-bundle: writes <Sanitized Name>\\<Sanitized Name>.prp + meta.json preserving name",
              br.ok && br.bundle_dir == exp_bdir && br.prp_path == join_path(exp_bdir, L"Fancy_ Match _ 1_.prp") &&
                  br.meta_path == join_path(exp_bdir, L"meta.json") && bprp == lprp && !bprp.empty() &&
                  bmeta_raw.find("\"name\": \"Fancy: Match / 1?\"") != std::string::npos,
              br.ok ? wide_to_utf8(br.bundle_dir) : br.error);
        check("export-bundle: shared meta.json does not carry live_origin",
              br.ok && bmeta_raw.find("\"live_origin\"") == std::string::npos);
        std::wstring tlib2 = join_path(troot, L"lib2");
        AddDemoResult rfromb = br.ok ? add_demo_to_library(tlib2, br.bundle_dir, ao, troot, cfg) : AddDemoResult{};
        std::wstring bmfile = join_path(replay_demo_folder(tlib2, H), L"meta.json");
        std::string bmraw;
        read_file(bmfile, bmraw);
        check("add-demo: bundle folder re-imported with name preserved, match id kept, IMPORTED (not LIVE)",
              rfromb.ok && rfromb.match_id == H && rfromb.display_name == L"Fancy: Match / 1?" &&
                  bmraw.find("\"source\": \"manual\"") != std::string::npos &&
                  bmraw.find("\"live_origin\"") == std::string::npos,
              rfromb.ok ? wide_to_utf8(rfromb.display_name) : rfromb.error);

        // 7. Partial bundle export refused.
        ExportFile epf;
        epf.partial = true;
        ExportBundleResult bpart = export_replay_bundle(tlib, epf, bdest);
        check("export-bundle: partial replay refused", !bpart.ok && bpart.error.find("partial") != std::string::npos,
              bpart.error);

        remove_tree(troot);
        check("add/bundle: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- Offline OpenWatch store add/remove + live check
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_offline_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        ensure_dir(troot);
        std::wstring tlib = join_path(troot, L"lib");
        std::wstring state = join_path(troot, L"state");
        ensure_dir(tlib);
        ensure_dir(join_path(join_path(state, L"local"), L"replays"));
        Config cfg;
        cfg.export_dir = tlib;
        const std::string H3 = "3333444455556666-777788889999aaaa";
        const uint64_t H3_0 = 0x3333444455556666ull;
        const uint64_t H3_1b = 0x777788889999aaaauLL;
        std::wstring src = join_path(troot, utf8_to_wide(H3) + L".prp");
        {
            std::string e;
            std::string d = make_test_reel(H3_0, H3_1b);
            write_file_atomic(src, d.data(), d.size(), &e);
        }
        AddDemoOptions ao;
        AddDemoResult r = add_demo_to_library(tlib, src, ao, troot, cfg);
        ExportFile ef;
        std::string eerr;
        bool ef_ok = r.ok && export_from_rel_path(tlib, r.library_rel, ef, &eerr);
        bool admin_refusal_ok = false, remove_ok = false, readd_already = false;
        if (ef_ok) {
            AddOfflineResult a1 = add_to_offline_store(troot, cfg, state, ef.full_path, H3, L"Player", false, false);
            bool contains1 = offline_store_contains(state, H3);
            std::wstring store_index = join_path(join_path(join_path(state, L"local"), L"replays"), L"index.json");
            std::string idxraw;
            read_file(store_index, idxraw);
            bool idx_ok = !a1.copied_path.empty() &&
                          idxraw.find(wide_to_utf8(file_name(a1.copied_path))) != std::string::npos;
            bool store_prp = a1.ok && file_exists(a1.copied_path) && file_exists(ef.full_path);
            AddOfflineResult a2 = add_to_offline_store(troot, cfg, state, ef.full_path, H3, L"Player", false, false);
            check("offline: add_to_offline_store native import -> index entry + store .prp, library intact",
                  r.ok && a1.ok && !a1.already && contains1 && idx_ok && store_prp && a2.ok && a2.already,
                  a1.ok ? wide_to_utf8(a1.copied_path) : a1.error);
            AvailabilityTags tg = compute_availability(true, false, LiveOrigin{}, contains1);
            check("offline: availability tags stay IMPORTED (offline_ready boolean only, no second badge)",
                  tg.primary == "IMPORTED" && tg.tags.size() == 1 && tg.joined() == "IMPORTED" && tg.offline_ready &&
                      tg.joined().find("IN GAME") == std::string::npos &&
                      tg.joined().find("LIBRARY ONLY") == std::string::npos,
                  tg.joined() + (tg.offline_ready ? " offline_ready=1" : " offline_ready=0"));
            RemoveOfflineResult rr = remove_from_offline_store(state, H3, false);
            bool contains2 = offline_store_contains(state, H3);
            bool store_gone = rr.removed_files.size() == 1 && !file_exists(a1.copied_path);
            bool lib_kept = file_exists(ef.full_path);
            RemoveOfflineResult rr2 = remove_from_offline_store(state, H3, false);
            check("offline: remove_from_offline_store removes index entry + store .prp, keeps library copy; missing -> error",
                  rr.ok && rr.removed == 1 && !contains2 && store_gone && lib_kept && !rr2.ok && !rr2.found &&
                      rr2.exit_code == 2,
                  rr.ok ? "removed" : rr.error);
            // admin.json refusal unless allow_running
            AddOfflineResult a3 = add_to_offline_store(troot, cfg, state, ef.full_path, H3, L"Player", false, false);
            std::wstring admin = join_path(join_path(state, L"local"), L"admin.json");
            std::string ae;
            write_file_atomic(admin, "{}", 2, &ae);
            RemoveOfflineResult rblocked = remove_from_offline_store(state, H3, false);
            RemoveOfflineResult rforce = remove_from_offline_store(state, H3, true);
            admin_refusal_ok = a3.ok && !rblocked.ok && rblocked.exit_code == 3 && rforce.ok && rforce.removed == 1;
            DeleteFileW(admin.c_str());
            remove_ok = rforce.ok;
            readd_already = a3.already;
        }
        check("offline: local\\admin.json refuses remove unless allow_running (exit 3)",
              ef_ok && admin_refusal_ok && !readd_already, eerr);

        // Live check: 404 -> EXPIRED; 200 manifest -> LIVE; updates meta live_origin
        if (ef_ok) {
            LoopbackServer s404;
            s404.manifest_bytes = "{}";
            s404.match = "ffffffffffffffff-ffffffffffffffff";
            std::string serr;
            bool ok404 = s404.start(serr);
            std::wstring root404 = L"http://127.0.0.1:" + std::to_wstring(s404.port) + L"/";
            CheckLiveResult c404 = ok404 ? check_live_entry(tlib, ef, root404, 2000) : CheckLiveResult{};
            if (ok404) s404.stop_server();
            ReplayMeta mm;
            load_replay_meta(tlib, ef, mm, false, nullptr);
            AvailabilityTags texp = compute_availability(true, false, mm.live_origin, false);
            check("check-live: HTTP 404 -> EXPIRED, meta live_origin.status=expired, tags IMPORTED + EXPIRED",
                  ok404 && c404.ok && c404.expired && c404.status == "expired" && c404.http_status == 404 &&
                      mm.live_origin.present && mm.live_origin.status == "expired" && texp.expired && !texp.live &&
                      texp.joined().find("EXPIRED") != std::string::npos && texp.primary == "IMPORTED",
                  c404.error.empty() ? c404.status : c404.error);

            std::string big = "0000000000000003-0000000000000004";
            std::string man = make_test_manifest("0000000000000003", "0000000000000004", {"wire"});
            LoopbackServer s200;
            s200.manifest_bytes = man;
            s200.match = big;
            std::string serr2;
            bool ok200 = s200.start(serr2);
            std::wstring root200 = L"http://127.0.0.1:" + std::to_wstring(s200.port) + L"/";
            // library match is H3; serve its manifest under H3
            s200.match = H3;
            std::string man3 = make_test_manifest(H3.substr(0, 16), H3.substr(17, 16), {"wire"});
            s200.manifest_bytes = man3;
            CheckLiveResult c200 = ok200 ? check_live_entry(tlib, ef, root200, 2000) : CheckLiveResult{};
            if (ok200) s200.stop_server();
            ReplayMeta mm2;
            load_replay_meta(tlib, ef, mm2, false, nullptr);
            AvailabilityTags tlive = compute_availability(true, false, mm2.live_origin, false);
            check("check-live: HTTP 200 manifest -> LIVE, meta live_origin.status=live, tags LIVE + IMPORTED",
                  ok200 && c200.ok && !c200.expired && c200.status == "live" && c200.http_status == 200 &&
                      mm2.live_origin.present && mm2.live_origin.status == "live" &&
                      mm2.live_origin.root == wide_to_utf8(root200) && !mm2.live_origin.last_seen_utc.empty() &&
                      tlive.live && tlive.primary == "LIVE + IMPORTED" && tlive.joined() == "LIVE + IMPORTED" &&
                      !tlive.offline_ready,
                  c200.error.empty() ? c200.status : c200.error);

            // Network failure leaves last known status untouched
            CheckLiveResult cfail = check_live_entry(tlib, ef, L"http://127.0.0.1:1/", 1000);
            ReplayMeta mm3;
            load_replay_meta(tlib, ef, mm3, false, nullptr);
            check("check-live: unreachable server -> error, last known live status preserved",
                  !cfail.ok && !cfail.error.empty() && mm3.live_origin.status == "live",
                  cfail.error);
        }
        remove_tree(troot);
        check("offline/live: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.2.1: auto-sync library <-> offline store + delete demo semantics
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_sync_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring lib = join_path(troot, L"lib");
        std::wstring state = join_path(troot, L"state");
        ensure_dir(lib);
        ensure_dir(join_path(join_path(state, L"local"), L"replays"));
        Config cfg;
        cfg.export_dir = lib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        auto reel = [](uint64_t a, uint64_t b, float step) {
            std::string d = make_test_reel(a, b);
            memcpy(&d[kPrpHeaderSize + 16], &step, 4);
            return d;
        };
        const std::string A = "aaaa111122223333-bbbb444455556666";
        const std::string B = "cccc111122223333-dddd444455556666";
        const std::string E = "eeee111122223333-ffff444455556666";
        const std::string P = "9999111122223333-8888444455556666";
        const std::string C = "1212111122223333-3434444455556666";
        // Seed an existing offline-store replay that is NOT in the library (must be preserved).
        std::wstring srcE = join_path(troot, L"existing.prp");
        write_str(srcE, reel(0xeeee111122223333ull, 0xffff444455556666ull, 1.25f));
        AddOfflineResult e_off = add_to_offline_store(troot, cfg, state, srcE, E, L"Player", false, false);
        bool e_ok = e_off.ok && offline_store_contains(state, E) && file_exists(e_off.copied_path);
        // Complete library demos A and B.
        std::wstring srcA = join_path(troot, L"a.prp");
        write_str(srcA, reel(0xaaaa111122223333ull, 0xbbbb444455556666ull, 1.5f));
        std::wstring srcB = join_path(troot, L"b.prp");
        write_str(srcB, reel(0xcccc111122223333ull, 0xdddd444455556666ull, 1.75f));
        AddDemoResult ra = add_demo_to_library(lib, srcA, AddDemoOptions{}, troot, cfg);
        AddDemoResult rb = add_demo_to_library(lib, srcB, AddDemoOptions{}, troot, cfg);
        // Partial-only library demo P, plus a partial sibling beside complete B.
        std::wstring pdir = join_path(lib, utf8_to_wide(P));
        ensure_dir(pdir);
        write_str(join_path(pdir, L"replay.partial.prp"), reel(0x9999111122223333ull, 0x8888444455556666ull, 2.0f));
        write_str(join_path(pdir, L"meta.partial.json"),
                  "{\"version\":1,\"match_id\":\"" + P +
                      "\",\"name\":\"Partial Only\",\"happened_at\":\"2027-01-04T00:00:00Z\",\"source\":\"capture\"}");
        write_str(join_path(replay_demo_folder(lib, B), L"replay.partial.prp"),
                  reel(0xcccc111122223333ull, 0xdddd444455556666ull, 2.25f));
        write_str(join_path(replay_demo_folder(lib, B), L"meta.partial.json"),
                  "{\"version\":1,\"match_id\":\"" + B +
                      "\",\"name\":\"Partial B\",\"happened_at\":\"2027-01-04T01:00:00Z\",\"source\":\"capture\"}");
        bool setup_ok = e_ok && ra.ok && rb.ok;
        SyncOfflineResult s1 = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        std::set<std::string> set1;
        offline_store_matches(state, set1, nullptr);
        bool s1_ok = s1.ok && !s1.skipped_running && s1.added == 2 && s1.already == 0 && s1.skipped_partial == 2 &&
                     s1.failed == 0 && s1.error.empty() && set1.size() == 3 && set1.count(E) && set1.count(A) &&
                     set1.count(B) && !set1.count(P) && offline_store_contains(state, A) &&
                     offline_store_contains(state, B) && offline_store_contains(state, E) &&
                     file_exists(join_path(lib, utf8_to_wide(A) + L"\\replay.prp")) &&
                     file_exists(join_path(lib, utf8_to_wide(B) + L"\\replay.prp")) && file_exists(e_off.copied_path);
        check("sync: complete library demos auto-import into offline store (index + .prp); existing store entry preserved; partial skipped",
              setup_ok && s1_ok,
              fmt("added=%d already=%d partial=%d failed=%d store=%zu", s1.added, s1.already, s1.skipped_partial,
                  s1.failed, set1.size()) +
                  (s1.error.empty() ? "" : " err=" + s1.error));
        SyncOfflineResult s2 = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        std::set<std::string> set2;
        offline_store_matches(state, set2, nullptr);
        check("sync: second run is a no-op (no duplicate entries, nothing re-imported)",
              s2.ok && s2.added == 0 && s2.already == 2 && s2.skipped_partial == 2 && s2.failed == 0 && set2.size() == 3,
              fmt("added=%d already=%d partial=%d store=%zu", s2.added, s2.already, s2.skipped_partial, set2.size()));
        // Server appears running (admin.json) -> sync skipped safely, then syncs once stopped.
        std::wstring srcC = join_path(troot, L"c.prp");
        write_str(srcC, reel(0x1212111122223333ull, 0x3434444455556666ull, 2.5f));
        AddDemoResult rc = add_demo_to_library(lib, srcC, AddDemoOptions{}, troot, cfg);
        std::wstring admin = join_path(join_path(state, L"local"), L"admin.json");
        std::string ae;
        write_file_atomic(admin, "{}", 2, &ae);
        SyncOfflineResult s_run = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        bool skipped_ok = rc.ok && s_run.skipped_running && s_run.added == 0 && !offline_store_contains(state, C);
        DeleteFileW(admin.c_str());
        SyncOfflineResult s_after = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        bool after_ok = s_after.ok && !s_after.skipped_running && s_after.added == 1 && offline_store_contains(state, C);
        check("sync: skipped safely while server appears running (admin.json), syncs missing demo once stopped",
              skipped_ok && after_ok, fmt("run_skip=%d added_after=%d", (int)s_run.skipped_running, s_after.added));
        check("sync: summary log written to logs\\library-offline-sync.log",
              file_exists(join_path(join_path(troot, L"logs"), L"library-offline-sync.log")));

        // Delete complete A while stopped -> library folder + offline store entry/.prp removed; others kept.
        ExportFile efA;
        std::string eerrA;
        bool gotA = export_from_rel_path(lib, utf8_to_wide(A) + L"\\replay.prp", efA, &eerrA);
        DeleteDemoResult dA = gotA ? delete_library_demo(state, lib, efA, A, false) : DeleteDemoResult{};
        std::set<std::string> set3;
        offline_store_matches(state, set3, nullptr);
        bool dA_ok = dA.ok && dA.library_removed && dA.store_removed && dA.store_entries_removed == 1 &&
                     !dir_exists(replay_demo_folder(lib, A)) && !offline_store_contains(state, A) &&
                     set3.size() == 3 && set3.count(E) && set3.count(B) && set3.count(C) &&
                     file_exists(e_off.copied_path) && file_exists(join_path(lib, utf8_to_wide(B) + L"\\replay.prp"));
        check("delete: complete library demo removes folder + its offline store entry/.prp; unrelated store entries preserved",
              dA_ok, (dA.error.empty() ? std::string("ok") : dA.error) + (dA.warning.empty() ? "" : " warn=" + dA.warning));

        // Delete partial B -> only partial files removed; complete B + offline store entry kept.
        ExportFile efBp;
        std::string eerrBp;
        bool gotBp = export_from_rel_path(lib, utf8_to_wide(B) + L"\\replay.partial.prp", efBp, &eerrBp);
        DeleteDemoResult dBp = gotBp ? delete_library_demo(state, lib, efBp, B, false) : DeleteDemoResult{};
        bool dBp_ok = dBp.ok && dBp.library_removed && !dBp.store_removed && !dBp.refused_running &&
                      !file_exists(join_path(replay_demo_folder(lib, B), L"replay.partial.prp")) &&
                      !file_exists(join_path(replay_demo_folder(lib, B), L"meta.partial.json")) &&
                      file_exists(join_path(replay_demo_folder(lib, B), L"replay.prp")) &&
                      offline_store_contains(state, B);
        check("delete: partial delete removes only partial files, keeps complete library copy and offline store entry",
              dBp_ok, dBp.error.empty() ? std::string("ok") : dBp.error);

        // Refuse complete delete while server appears running (admin.json); partial delete still allowed.
        ExportFile efB;
        std::string eerrB;
        bool gotB = export_from_rel_path(lib, utf8_to_wide(B) + L"\\replay.prp", efB, &eerrB);
        write_file_atomic(admin, "{}", 2, &ae);
        DeleteDemoResult dRef = gotB ? delete_library_demo(state, lib, efB, B, false) : DeleteDemoResult{};
        bool ref_ok = dRef.refused_running && !dRef.ok && !dRef.library_removed && !dRef.error.empty() &&
                      file_exists(join_path(replay_demo_folder(lib, B), L"replay.prp")) && offline_store_contains(state, B);
        ExportFile efP;
        std::string eerrP;
        bool gotP = export_from_rel_path(lib, utf8_to_wide(P) + L"\\replay.partial.prp", efP, &eerrP);
        DeleteDemoResult dP = gotP ? delete_library_demo(state, lib, efP, P, false) : DeleteDemoResult{};
        DeleteFileW(admin.c_str());
        bool p_ok = dP.ok && dP.library_removed && !dir_exists(pdir);
        check("delete: refused while server appears running (admin.json); partial-only delete still allowed",
              ref_ok && p_ok, dRef.error);

        // After server stops, deleting B removes its store entry too; existing E remains.
        DeleteDemoResult dB = gotB ? delete_library_demo(state, lib, efB, B, false) : DeleteDemoResult{};
        std::set<std::string> set4;
        offline_store_matches(state, set4, nullptr);
        check("delete: after server stops, deleting B removes its store entry too; existing E remains",
              dB.ok && dB.store_removed && !offline_store_contains(state, B) && set4.size() == 2 && set4.count(E) &&
                  set4.count(C),
              dB.error.empty() ? std::string("ok") : dB.error);
        remove_tree(troot);
        check("sync/delete: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.1: export collision/staging safety --------------------------------
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v141_export_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        ensure_dir(troot);
        std::wstring lib = join_path(troot, L"lib");
        std::wstring src = join_path(troot, L"src");
        ensure_dir(lib);
        ensure_dir(src);
        Config cfg;
        cfg.export_dir = lib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        auto count_temp_leftovers = [](const std::wstring& dest) {
            int n = 0;
            WIN32_FIND_DATAW fd{};
            HANDLE h = FindFirstFileW(join_path(dest, L"*").c_str(), &fd);
            if (h == INVALID_HANDLE_VALUE) return 0;
            do {
                std::wstring nm = fd.cFileName;
                if (nm.rfind(L".iris-export-", 0) == 0) ++n;
            } while (FindNextFileW(h, &fd));
            FindClose(h);
            return n;
        };
        auto add_named = [&](uint64_t a, uint64_t b, const wchar_t* name, std::wstring& out_key,
                             std::string& out_mid, std::string& out_data) {
            std::wstring p = join_path(src, L"r_" + std::to_wstring(a) + L".prp");
            out_data = make_test_reel(a, b);
            write_str(p, out_data);
            AddDemoOptions ao;
            ao.name = name;
            AddDemoResult r = add_demo_to_library(lib, p, ao, troot, cfg);
            out_key = r.library_rel;
            out_mid = r.match_id;
            return r.ok;
        };
        std::wstring k1, k2, k3, k4, k5;
        std::string m1, m2, m3, m4, m5, d1, d2, d3, d4, d5;
        bool seed_ok = add_named(0x1111111111111111ull, 0x2222222222222222ull, L"Same", k1, m1, d1) &&
                       add_named(0x3333333333333333ull, 0x4444444444444444ull, L"Same", k2, m2, d2) &&
                       add_named(0x5555555555555555ull, 0x6666666666666666ull, L"same", k3, m3, d3) &&
                       add_named(0x7777777777777777ull, 0x8888888888888888ull, L"A/B", k4, m4, d4) &&
                       add_named(0x9999999999999999ull, 0xaaaaaaaaaaaaaaaaull, L"A:B", k5, m5, d5);
        ExportFile e1, e2, e3, e4, e5;
        std::string ee;
        bool ef_ok = seed_ok && export_from_rel_path(lib, k1, e1, &ee) && export_from_rel_path(lib, k2, e2, &ee) &&
                     export_from_rel_path(lib, k3, e3, &ee) && export_from_rel_path(lib, k4, e4, &ee) &&
                     export_from_rel_path(lib, k5, e5, &ee);
        // 1) Keep Both default (single): collision preflight + two distinct intact bundles.
        std::wstring dest1 = join_path(troot, L"dest_keepboth");
        ExportBundleResult r1 = ef_ok ? export_replay_bundle(lib, e1, dest1) : ExportBundleResult{};
        ExportBundleResult pf2 = ef_ok ? preflight_export_bundle(lib, e2, dest1) : ExportBundleResult{};
        ExportBundleResult r2 = ef_ok ? export_replay_bundle(lib, e2, dest1) : ExportBundleResult{};
        std::string b1p, b2p;
        bool read_ok = r1.ok && r2.ok && read_file(r1.prp_path, b1p) && read_file(r2.prp_path, b2p);
        check("export v141: same display name two different replays -> preflight collision (existing-folder) and default Keep Both",
              ef_ok && r1.ok && r1.outcome == "success" && !r1.collision && pf2.ok && pf2.collision &&
                  pf2.collision_reason == "existing-folder" && pf2.sanitized_name == L"Same" &&
                  pf2.bundle_dir == join_path(dest1, L"Same") && r2.ok && r2.outcome == "keep-both" && r2.kept_both &&
                  r2.collision && !r2.replaced && r2.bundle_dir == join_path(dest1, L"Same (2)"),
              r2.ok ? wide_to_utf8(r2.bundle_dir) : r2.error);
        check("export v141: Keep Both creates two distinct bundles with both replay contents intact",
              read_ok && r1.bundle_dir != r2.bundle_dir && b1p == d1 && b2p == d2 && b1p != b2p &&
                  file_exists(r1.meta_path) && file_exists(r2.meta_path) && count_temp_leftovers(dest1) == 0,
              fmt("sizes %zu/%zu", b1p.size(), b2p.size()));
        // Case-insensitive existing name collision.
        ExportBundleResult pf_ci = ef_ok ? preflight_export_bundle(lib, e3, dest1) : ExportBundleResult{};
        check("export v141: case-insensitive destination collision detected ('same' vs existing 'Same')",
              ef_ok && pf_ci.ok && pf_ci.collision && pf_ci.collision_reason == "case-insensitive" &&
                  iequals_w(pf_ci.collided_with, join_path(dest1, L"Same")),
              pf_ci.collision_reason + " " + wide_to_utf8(pf_ci.collided_with));
        // 2) Within-batch same-name and sanitized-identical collisions + per-item outcomes.
        std::wstring dest_batch = join_path(troot, L"dest_batch");
        auto batch_same = ef_ok ? export_replay_bundles(lib, {e1, e2}, dest_batch) : std::vector<ExportBundleResult>{};
        std::string bs1, bs2;
        bool batch_same_ok = batch_same.size() == 2 && batch_same[0].ok && batch_same[0].outcome == "success" &&
                             batch_same[1].ok && batch_same[1].outcome == "keep-both" && batch_same[1].kept_both &&
                             batch_same[1].collided_with.size() > 0 && batch_same[1].bundle_dir != batch_same[0].bundle_dir &&
                             read_file(batch_same[0].prp_path, bs1) && read_file(batch_same[1].prp_path, bs2) &&
                             bs1 == d1 && bs2 == d2 && count_temp_leftovers(dest_batch) == 0;
        std::wstring dest_batch2 = join_path(troot, L"dest_batch_sanitized");
        auto batch_san = ef_ok ? export_replay_bundles(lib, {e4, e5}, dest_batch2) : std::vector<ExportBundleResult>{};
        std::string bsa1, bsa2;
        bool batch_san_ok = batch_san.size() == 2 && batch_san[0].ok && batch_san[0].outcome == "success" &&
                            batch_san[0].bundle_dir == join_path(dest_batch2, L"A_B") && batch_san[1].ok &&
                            batch_san[1].outcome == "keep-both" && batch_san[1].kept_both &&
                            batch_san[1].collision_reason == "sanitized-identical" &&
                            batch_san[1].bundle_dir == join_path(dest_batch2, L"A_B (2)") &&
                            read_file(batch_san[0].prp_path, bsa1) && read_file(batch_san[1].prp_path, bsa2) &&
                            bsa1 == d4 && bsa2 == d5;
        check("export v141: batch within-batch same-name and sanitized-identical collisions -> per-item outcomes, both intact",
              ef_ok && batch_same_ok && batch_san_ok, fmt("same=%zu san=%zu", batch_same.size(), batch_san.size()));
        // 3) Cancel policy / explicit cancel preserves prior bundle.
        std::wstring dest_cancel = join_path(troot, L"dest_cancel");
        ExportBundleResult rc1 = ef_ok ? export_replay_bundle(lib, e1, dest_cancel) : ExportBundleResult{};
        std::string prior_prp, prior_meta;
        bool prior_read = rc1.ok && read_file(rc1.prp_path, prior_prp) && read_file(rc1.meta_path, prior_meta);
        ExportBundleResult rc2 = ef_ok ? export_replay_bundle(lib, e2, dest_cancel, ExportCollisionPolicy::Cancel)
                                       : ExportBundleResult{};
        std::string after_prp, after_meta;
        bool after_read = rc1.ok && read_file(rc1.prp_path, after_prp) && read_file(rc1.meta_path, after_meta);
        check("export v141: Cancel policy refuses non-silently (exit 4) and preserves prior bundle untouched",
              ef_ok && rc1.ok && prior_read && after_read && !rc2.ok && rc2.cancelled && rc2.exit_code == 4 &&
                  rc2.outcome == "cancelled" && !rc2.error.empty() && prior_prp == after_prp && prior_prp == d1 &&
                  prior_meta == after_meta && count_dirs(dest_cancel, L"*") == 3 &&
                  count_temp_leftovers(dest_cancel) == 0,
              fmt("ef=%d rc1=%d prior=%d after=%d ok=%d canc=%d code=%d outcome=%s errempty=%d prp=%d/%d meta=%d dirs=%d tmp=%d",
                  (int)ef_ok, (int)rc1.ok, (int)prior_read, (int)after_read, (int)rc2.ok, (int)rc2.cancelled,
                  rc2.exit_code, rc2.outcome.c_str(), (int)!rc2.error.empty(), (int)(prior_prp == after_prp),
                  (int)(prior_prp == d1), (int)(prior_meta == after_meta), count_dirs(dest_cancel, L"*"),
                  count_temp_leftovers(dest_cancel)));
        // 4) Replace requires explicit policy and succeeds; default KeepBoth doesn't replace.
        std::wstring dest_rep = join_path(troot, L"dest_replace");
        ExportBundleResult rr1 = ef_ok ? export_replay_bundle(lib, e1, dest_rep) : ExportBundleResult{};
        ExportBundleResult rr0 = ef_ok ? export_replay_bundle(lib, e2, dest_rep) : ExportBundleResult{};
        // rr0 above default KeepBoth created Same (2); test explicit Replace on original folder Same.
        ExportBundleResult rr2 = ef_ok ? export_replay_bundle(lib, e2, dest_rep, ExportCollisionPolicy::Replace)
                                       : ExportBundleResult{};
        std::string rep_prp;
        bool rep_read = rr2.ok && read_file(rr2.prp_path, rep_prp);
        check("export v141: Replace requires explicit policy (default never overwrites) and succeeds atomically",
              ef_ok && rr1.ok && rr0.ok && rr0.kept_both && rr2.ok && rr2.outcome == "replaced" && rr2.replaced &&
                  !rr2.kept_both && rr2.collision && rep_read && rep_prp == d2 &&
                  iequals_w(rr2.bundle_dir, join_path(dest_rep, L"Same")) && count_temp_leftovers(dest_rep) == 0,
              rr2.ok ? wide_to_utf8(rr2.bundle_dir) : rr2.error);
        // 5) Simulated staging failure leaves prior bundle untouched and cleans staging.
        std::wstring dest_fail = join_path(troot, L"dest_stagefail");
        ExportBundleResult rf1 = ef_ok ? export_replay_bundle(lib, e1, dest_fail) : ExportBundleResult{};
        std::string fail_before, fail_after;
        bool fail_read = rf1.ok && read_file(rf1.prp_path, fail_before);
        ExportBundleOptions fo;
        fo.policy = ExportCollisionPolicy::Replace;
        fo.simulate_stage_failure = true;
        ExportBundleResult rf2 = ef_ok ? export_replay_bundle_ex(lib, e2, dest_fail, fo) : ExportBundleResult{};
        bool fail_read2 = rf1.ok && read_file(rf1.prp_path, fail_after);
        check("export v141: simulated staging failure preserves prior bundle, reports error, removes staging",
              ef_ok && rf1.ok && fail_read && fail_read2 && !rf2.ok && rf2.outcome == "error" &&
                  rf2.error.find("simulated staging failure") != std::string::npos && fail_before == fail_after &&
                  fail_before == d1 && count_dirs(dest_fail, L"*") == 3 && count_temp_leftovers(dest_fail) == 0,
              fmt("ef=%d rf1=%d read=%d/%d ok=%d outcome=%s err=%s same=%d d1=%d dirs=%d tmp=%d",
                  (int)ef_ok, (int)rf1.ok, (int)fail_read, (int)fail_read2, (int)rf2.ok, rf2.outcome.c_str(),
                  rf2.error.c_str(), (int)(fail_before == fail_after), (int)(fail_before == d1),
                  count_dirs(dest_fail, L"*"), count_temp_leftovers(dest_fail)));
        remove_tree(troot);
        check("export v141: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.1: key-bound Name/Date edit drafts (headless model) ----------------
    {
        EditTarget a;
        a.key = L"aaaa111122223333-bbbb444455556666\\replay.prp";
        a.match_id = "aaaa111122223333-bbbb444455556666";
        a.display_name = L"Alpha";
        a.happened_at = L"2027-01-01T12:00:00Z";
        a.local_date = L"2027-01-01 07:00";
        EditTarget b;
        b.key = L"cccc111122223333-dddd444455556666\\replay.prp";
        b.match_id = "cccc111122223333-dddd444455556666";
        b.display_name = L"Beta";
        b.happened_at = L"2027-01-02T12:00:00Z";
        b.local_date = L"2027-01-02 07:00";
        EditTarget c;
        c.key = L"eeee111122223333-ffff444455556666\\replay.prp";
        c.match_id = "eeee111122223333-ffff444455556666";
        c.display_name = L"Gamma";
        c.happened_at = L"2027-01-03T12:00:00Z";
        c.local_date = L"2027-01-03 07:00";

        EditDraftModel model;
        model.begin(a, 1);
        model.active.name = L"Alpha draft";
        model.active.caret = 5;
        model.active.anchor = 2;
        model.active.date = L"2027-01-01 08:30";
        model.set_error(L"Invalid date. Use YYYY-MM-DD [HH:MM]");
        // Background add/harvest refresh inserts Gamma before Alpha and asks to select Gamma.
        std::wstring chosen = model.reconcile({c, b, a}, c.key, a.key);
        bool stay_ok = chosen == a.key && model.has_active && model.active.name == L"Alpha draft" &&
                       model.active.date == L"2027-01-01 08:30" && model.active.caret == 5 && model.active.anchor == 2 &&
                       model.active.error && model.active.error_text.find(L"Invalid date") != std::wstring::npos &&
                       model.drafts.count(EditDraftModel::normalize_key(a.key)) == 1 &&
                       model.drafts[EditDraftModel::normalize_key(a.key)].name == L"Alpha draft";
        // Sort refresh while editing (same key, rows re-ordered).
        std::wstring chosen2 = model.reconcile({a, b, c}, b.key, a.key);
        bool stay_ok2 = chosen2 == a.key && model.has_active && model.active.name == L"Alpha draft" &&
                        model.active.caret == 5 && model.active.anchor == 2 && model.active.error;
        check("editdraft v141: refresh while editing stays on same key (text/caret/anchor/error preserved)",
              stay_ok && stay_ok2, wide_to_utf8(chosen) + " / " + wide_to_utf8(chosen2));

        // Original disappears on background refresh -> draft retained + conflict message; no rebind.
        std::wstring gone_chosen = model.reconcile({b, c}, b.key, a.key);
        std::wstring conflict_msg = model.take_conflict();
        bool gone_draft = model.drafts.count(EditDraftModel::normalize_key(a.key)) == 1 &&
                          model.drafts[EditDraftModel::normalize_key(a.key)].name == L"Alpha draft" &&
                          model.drafts[EditDraftModel::normalize_key(a.key)].caret == 5;
        bool gone_ok = gone_chosen != a.key && !model.has_active && gone_draft && !conflict_msg.empty() &&
                       conflict_msg.find(L"no longer in the library") != std::wstring::npos;
        check("editdraft v141: original disappears -> draft retained and clear conflict message, not rebound",
              gone_ok, wide_to_utf8(conflict_msg));
        // Reselecting the original restores draft text/caret/selection/validation state.
        bool restored = model.select_target(a);
        bool restore_ok = restored && model.has_active && model.active.name == L"Alpha draft" &&
                          model.active.caret == 5 && model.active.anchor == 2 && model.active.error &&
                          model.active.error_text.find(L"Invalid date") != std::wstring::npos;
        check("editdraft v141: reselecting original restores draft text/caret/selection and validation error state",
              restore_ok, wide_to_utf8(model.active.name));
        // Validation: explicit save still validates date.
        model.active.field = 2;
        model.active.date = L"2027-02-30 10:00";
        model.stash();
        EditSavePlan bad = model.prepare_save({c, b, a});
        bool bad_date_ok = !bad.ok && bad.validation_error && bad.error.find(L"Invalid date") != std::wstring::npos &&
                           model.has_active && model.drafts.count(EditDraftModel::normalize_key(a.key)) == 1;
        check("editdraft v141: save still validates date and keeps draft on validation error", bad_date_ok,
              wide_to_utf8(bad.error));
        // Valid save writes the correct original only (rows shuffled: A is index 2, requested B).
        model.active.field = 1;
        model.active.name = L"  Alpha saved  ";
        model.active.date = L"2027-01-01 09:15";
        model.clear_error();
        model.stash();
        EditSavePlan good = model.prepare_save({c, b, a});
        bool good_ok = good.ok && !good.conflict && good.raw_key == a.key &&
                       EditDraftModel::normalize_key(good.key) == EditDraftModel::normalize_key(a.key) &&
                       good.match_id == a.match_id && good.name == L"Alpha saved" && !good.iso_utc.empty();
        std::wstring written_key = good.ok ? good.raw_key : L"";
        if (good.ok) model.commit_success();
        bool commit_ok = written_key == a.key && !model.has_active &&
                         model.drafts.count(EditDraftModel::normalize_key(a.key)) == 0 &&
                         model.drafts.count(EditDraftModel::normalize_key(b.key)) == 0;
        check("editdraft v141: save writes correct original only (key-bound, not row index or selected row)",
              good_ok && commit_ok, wide_to_utf8(written_key));
        // Identity/meta change conflict at save time: draft kept, nothing written.
        model.begin(a, 1);
        model.active.name = L"Changed Draft";
        model.active.date = L"2027-01-01 07:00";
        model.stash();
        EditTarget a_changed = a;
        a_changed.display_name = L"Alpha Externally Edited";
        EditSavePlan conflict = model.prepare_save({b, a_changed, c});
        bool conflict_ok = !conflict.ok && conflict.conflict && conflict.error.find(L"changed") != std::wstring::npos &&
                           model.has_active && model.active.name == L"Changed Draft" &&
                           model.drafts.count(EditDraftModel::normalize_key(a.key)) == 1;
        check("editdraft v141: meta/match change at save -> conflict message, draft kept, no wrong write", conflict_ok,
              wide_to_utf8(conflict.error));
        // Missing original at save: conflict too.
        EditSavePlan missing = model.prepare_save({b, c});
        bool missing_ok = !missing.ok && missing.conflict &&
                          missing.error.find(L"no longer in the library") != std::wstring::npos && model.has_active;
        check("editdraft v141: original missing at save -> conflict message, draft kept", missing_ok,
              wide_to_utf8(missing.error));
        // Esc revert discards active draft.
        model.revert_active();
        bool revert_ok = !model.has_active && model.drafts.count(EditDraftModel::normalize_key(a.key)) == 0 &&
                         !model.select_target(a);
        check("editdraft v141: Esc revert discards draft and reloads original state", revert_ok);
    }

    // ---- v1.4.1: map/mode decoding + reversible meta migration -------------------
    {
        const uint64_t tagged_map = ((uint64_t)kMapTypeTag << 32) | 91ull;
        const uint64_t tagged_mode = ((uint64_t)kModeTypeTag << 32) | 30ull;
        std::string tagged_reel = make_test_reel(0x1111222233334444ull, 0x5555666677778888ull, tagged_map, tagged_mode);
        PrpMapMode mm = decode_prp_map_mode(tagged_reel);
        PrpHeader ph{};
        std::string hid, herr;
        bool ph_ok = parse_prp_header((const uint8_t*)tagged_reel.data(), tagged_reel.size(), ph, hid, herr);
        PrpMapMode un = decode_prp_map_mode(make_test_reel(1, 2, 91, 20));
        bool short_ok = !decode_prp_map_mode(nullptr, 0).has_map && !decode_prp_map_mode(nullptr, 0).has_mode;
        PrpMapMode m4 = decode_prp_map_mode(std::string("prp\x09", 4));
        PrpMapMode m15 = decode_prp_map_mode(tagged_reel.substr(0, 0x0F));
        PrpMapMode m16 = decode_prp_map_mode(tagged_reel.substr(0, 0x10));
        PrpMapMode m24 = decode_prp_map_mode(tagged_reel.substr(0, 0x18));
        bool bad_magic = !decode_prp_map_mode(std::string("xxxx") + tagged_reel.substr(4)).has_map;
        check("mapmode v141: tagged qword 0x080000000000005B/0x023000000000001E -> 91/30; untagged 91/20; short/partial safe",
              mm.has_map && mm.map == 91 && mm.has_mode && mm.mode == 30 && ph_ok && ph.map == 91 && ph.mode == 30 &&
                  un.has_map && un.map == 91 && un.has_mode && un.mode == 20 && short_ok && !m4.has_map && !m4.has_mode &&
                  !m15.has_map && !m15.has_mode && m16.has_map && m16.map == 91 && !m16.has_mode && m24.has_map &&
                  m24.has_mode && m24.mode == 30 && bad_magic,
              fmt("map=%u mode=%u", (unsigned)mm.map, (unsigned)mm.mode));

        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v141_meta_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        ensure_dir(troot);
        std::wstring tlib = join_path(troot, L"lib");
        std::wstring tsrc = join_path(troot, L"src");
        ensure_dir(tlib);
        ensure_dir(tsrc);
        Config cfg;
        cfg.export_dir = tlib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        // add_demo_to_library with tagged native header -> meta stores decoded IDs.
        std::wstring tag_src = join_path(tsrc, L"tagged.prp");
        write_str(tag_src, tagged_reel);
        AddDemoOptions ao;
        ao.name = L"Tagged Native";
        AddDemoResult tr = add_demo_to_library(tlib, tag_src, ao, troot, cfg);
        ReplayMeta tmeta;
        ExportFile tef;
        std::string tee;
        bool tload_ok = tr.ok && export_from_rel_path(tlib, tr.library_rel, tef, &tee) &&
                        load_replay_meta(tlib, tef, tmeta, false, nullptr);
        check("mapmode v141: add_demo_to_library decodes tagged header map/mode (91/30, no qword leak) and meta reload",
              tload_ok && tmeta.has_map && tmeta.map == 91 && tmeta.has_mode && tmeta.mode == 30 &&
                  tr.display_name == L"Tagged Native",
              fmt("map=%lld mode=%lld", tmeta.map, tmeta.mode));

        // Migration on temp copies: tagged meta + untagged meta + corrupt meta.
        std::wstring mlib = join_path(troot, L"migrate_lib");
        const std::string M1 = "aaaa000011112222-bbbb333344445555";
        const std::string M2 = "cccc000011112222-dddd333344445555";
        const std::string M3 = "eeee000011112222-ffff333344445555";
        const long long RAW_MAP = 576460752303423579LL;   // 0x080000000000005B
        const long long RAW_MODE = 157625986957967390LL;  // 0x023000000000001E
        std::wstring d1 = join_path(mlib, utf8_to_wide(M1));
        std::wstring d2 = join_path(mlib, utf8_to_wide(M2));
        std::wstring d3 = join_path(mlib, utf8_to_wide(M3));
        ensure_dir(d1);
        ensure_dir(d2);
        ensure_dir(d3);
        write_str(join_path(d1, L"replay.prp"), "PRP-M1");
        std::string meta_tagged = "{\"version\":1,\"match_id\":\"" + M1 +
                                  "\",\"name\":\"Tagged Meta\",\"happened_at\":\"2027-01-02T03:04:05Z\",\"source\":\"manual\","
                                  "\"duration_s\":12.5,\"map\":" + std::to_string(RAW_MAP) + ",\"mode\":" +
                                  std::to_string(RAW_MODE) +
                                  ",\"updated_utc\":\"2027-01-02T03:04:05Z\",\"user_note\":\"keep-me\",\"nested\":{\"x\":1}}";
        std::string meta_untagged = "{\"version\":1,\"match_id\":\"" + M2 +
                                    "\",\"name\":\"Untagged Meta\",\"happened_at\":\"2027-01-02T03:04:05Z\",\"source\":\"manual\","
                                    "\"duration_s\":5.0,\"map\":91,\"mode\":20,\"user_note\":\"untouched\"}";
        std::string meta_corrupt = "{this is not valid json";
        write_str(join_path(d1, L"meta.json"), meta_tagged);
        write_str(join_path(d2, L"meta.json"), meta_untagged);
        write_str(join_path(d3, L"meta.json"), meta_corrupt);
        auto count_substr = [](const std::string& hay, const std::string& needle) {
            size_t n = 0, pos = 0;
            while ((pos = hay.find(needle, pos)) != std::string::npos) {
                ++n;
                pos += needle.size();
            }
            return n;
        };
        auto parse_int_field = [](const JValue& j, const char* k, long long& out) {
            const JValue* v = j.get(k);
            if (!v || (v->type != JValue::Int && v->type != JValue::UInt)) return false;
            unsigned long long u = 0;
            if (!v->as_u64(u)) return false;
            out = (long long)u;
            return true;
        };
        MetaMigrationReport mr1 = migrate_replay_meta_map_mode(mlib);
        std::string m1_after1, m2_after, m3_after;
        read_file(join_path(d1, L"meta.json"), m1_after1);
        read_file(join_path(d2, L"meta.json"), m2_after);
        read_file(join_path(d3, L"meta.json"), m3_after);
        JValue j1;
        std::string jperr;
        bool j1_ok = json_parse(m1_after1, j1, jperr) && j1.type == JValue::Object;
        long long map1 = 0, mode1 = 0, legmap = 0, legmode = 0;
        bool fields_ok = j1_ok && parse_int_field(j1, "map", map1) && parse_int_field(j1, "mode", mode1) &&
                         parse_int_field(j1, "legacy_map", legmap) && parse_int_field(j1, "legacy_mode", legmode);
        const JValue* unote = j1.get("user_note");
        const JValue* nest = j1.get("nested");
        const JValue* nm = j1.get("name");
        bool preserve_ok = unote && unote->type == JValue::String && unote->s == "keep-me" && nest && nest->type == JValue::Object &&
                           nest->get("x") && nest->get("x")->i64_or(0) == 1 && nm && nm->s == "Tagged Meta" &&
                           m1_after1.find("\"user_note\": \"keep-me\"") != std::string::npos;
        check("mapmode v141: migration corrects tagged meta (576460752303423579 -> 91, mode -> 30), records legacy raw, preserves user/unknown fields",
              mr1.scanned == 3 && mr1.corrected == 1 && mr1.errors == 1 && mr1.changed_files.size() == 1 && fields_ok &&
                  map1 == 91 && mode1 == 30 && legmap == RAW_MAP && legmode == RAW_MODE && preserve_ok &&
                  j1.get("map_mode_migrated_utc") != nullptr,
              fmt("scanned=%d corrected=%d errors=%d", mr1.scanned, mr1.corrected, mr1.errors));
        check("mapmode v141: untagged meta untouched, corrupt meta skipped with error and bytes preserved",
              m2_after == meta_untagged && m3_after == meta_corrupt && mr1.error_messages.size() == 1);
        MetaMigrationReport mr2 = migrate_replay_meta_map_mode(mlib);
        std::string m1_after2;
        read_file(join_path(d1, L"meta.json"), m1_after2);
        check("mapmode v141: migration twice is idempotent (no changes, no duplicate legacy fields, bytes stable)",
              mr2.corrected == 0 && mr2.errors == 1 && m1_after2 == m1_after1 &&
                  count_substr(m1_after2, "\"legacy_map\"") == 1 && count_substr(m1_after2, "\"legacy_mode\"") == 1,
              fmt("second corrected=%d", mr2.corrected));
        MetaMigrationReport rv1 = revert_replay_meta_map_mode(mlib);
        std::string m1_rev;
        read_file(join_path(d1, L"meta.json"), m1_rev);
        JValue jr;
        bool jr_ok = json_parse(m1_rev, jr, jperr) && jr.type == JValue::Object;
        long long rmap = 0, rmode = 0;
        bool rev_ok = rv1.reverted == 1 && rv1.errors == 1 && jr_ok && parse_int_field(jr, "map", rmap) &&
                      parse_int_field(jr, "mode", rmode) && rmap == RAW_MAP && rmode == RAW_MODE &&
                      jr.get("legacy_map") == nullptr && jr.get("legacy_mode") == nullptr &&
                      jr.get("map_mode_migrated_utc") == nullptr && jr.get("user_note") && jr.get("nested");
        MetaMigrationReport rv2 = revert_replay_meta_map_mode(mlib);
        std::string m1_rev2;
        read_file(join_path(d1, L"meta.json"), m1_rev2);
        check("mapmode v141: reversible migration restores raw tagged values, removes legacy record, preserves unknown fields",
              rev_ok && rv2.reverted == 0 && m1_rev2 == m1_rev, fmt("reverted=%d", rv1.reverted));

        // Library scan/migration auto-corrects meta (migrate_replay_library path).
        std::wstring alib = join_path(troot, L"auto_lib");
        const std::string M4 = "1212000011112222-3434000033334444";
        std::wstring da = join_path(alib, utf8_to_wide(M4));
        ensure_dir(da);
        write_str(join_path(da, L"meta.json"),
                  "{\"version\":1,\"match_id\":\"" + M4 +
                      "\",\"name\":\"Auto Meta\",\"happened_at\":\"2027-01-02T03:04:05Z\",\"source\":\"manual\",\"map\":" +
                      std::to_string(RAW_MAP) + ",\"mode\":" + std::to_string(RAW_MODE) + "}");
        std::vector<std::string> mlog;
        int moved = migrate_replay_library(alib, &mlog, nullptr);
        std::string auto_raw;
        read_file(join_path(da, L"meta.json"), auto_raw);
        JValue ja;
        long long amap = 0, amode = 0;
        bool auto_ok = json_parse(auto_raw, ja, jperr) && parse_int_field(ja, "map", amap) &&
                       parse_int_field(ja, "mode", amode) && amap == 91 && amode == 30 && moved == 0 &&
                       file_exists(join_path(alib, L"migration.log")) &&
                       auto_raw.find("\"legacy_map\"") != std::string::npos;
        check("mapmode v141: library scan/migration auto-corrects tagged meta and logs it", auto_ok,
              fmt("map=%lld mode=%lld", amap, amode));
        remove_tree(troot);
        check("mapmode v141: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.1: runtime paths, child env, stale marker recovery -----------------
    {
        RuntimePaths rp = runtime_paths(L"C:\\Temp\\v141_home");
        bool paths_ok = rp.home == L"C:\\Temp\\v141_home" && rp.config_path == L"C:\\Temp\\v141_home\\config.json" &&
                        rp.logs_dir == L"C:\\Temp\\v141_home\\logs" && rp.data_dir == L"C:\\Temp\\v141_home\\data" &&
                        rp.replays_dir == L"C:\\Temp\\v141_home\\data\\replays" &&
                        rp.state_dir == L"C:\\Temp\\v141_home\\state" &&
                        rp.capture_dir == L"C:\\Temp\\v141_home\\capture" &&
                        rp.screenshots_dir == L"C:\\Temp\\v141_home\\screenshots" &&
                        rp.temp_dir == L"C:\\Temp\\v141_home\\temp" &&
                        rp.status_dir == L"C:\\Temp\\v141_home\\status" &&
                        rp.home.find(L"Users") == std::wstring::npos;
        RuntimePaths rp2 = runtime_paths(L"C:\\Temp\\v141_home", L"custom\\replays");
        RuntimePaths rp3 = runtime_paths(L"C:\\Temp\\v141_home", L"D:\\Elsewhere\\replays");
        check("paths v141: centralized runtime paths cover config/logs/data/replays/state/capture/screenshots/temp/status",
              paths_ok && rp2.replays_dir == L"C:\\Temp\\v141_home\\custom\\replays" &&
                  rp3.replays_dir == L"D:\\Elsewhere\\replays");
        // Custom home env resolution: IRIS_HOME then IRIS_HOME.
        auto get_env = [](const wchar_t* name) -> std::wstring {
            DWORD n = GetEnvironmentVariableW(name, nullptr, 0);
            if (n == 0) return std::wstring();
            std::wstring b((size_t)n, L'\0');
            DWORD g = GetEnvironmentVariableW(name, &b[0], n);
            if (g == 0 || g >= n) return std::wstring();
            b.resize(g);
            return b;
        };
        const bool env_alias = std::wstring(L"IRIS_HOME") == std::wstring(L"IRIS_HOME");
        std::wstring old_ct = get_env(L"IRIS_HOME");
        std::wstring old_iris = get_env(L"IRIS_HOME");
        bool ct_prec = false, iris_fallback = false;
        if (env_alias) {
            // Public export rebrands the legacy env name to IRIS_HOME; both names refer to one variable.
            SetEnvironmentVariableW(L"IRIS_HOME", L"C:\\Temp\\v141_ct_home");
            ct_prec = base_dir() == L"C:\\Temp\\v141_ct_home";
            iris_fallback = true;
            SetEnvironmentVariableW(L"IRIS_HOME", nullptr);
        } else {
            SetEnvironmentVariableW(L"IRIS_HOME", L"C:\\Temp\\v141_ct_home");
            SetEnvironmentVariableW(L"IRIS_HOME", L"C:\\Temp\\v141_iris_home");
            ct_prec = base_dir() == L"C:\\Temp\\v141_ct_home";
            SetEnvironmentVariableW(L"IRIS_HOME", nullptr);
            iris_fallback = base_dir() == L"C:\\Temp\\v141_iris_home";
        }
        if (old_ct.empty()) SetEnvironmentVariableW(L"IRIS_HOME", nullptr);
        else SetEnvironmentVariableW(L"IRIS_HOME", old_ct.c_str());
        if (old_iris.empty()) SetEnvironmentVariableW(L"IRIS_HOME", nullptr);
        else SetEnvironmentVariableW(L"IRIS_HOME", old_iris.c_str());
        check("paths v141: IRIS_HOME respected, IRIS_HOME fallback works, no hardcoded user paths",
              ct_prec && iris_fallback);
        // OpenWatch child env carries home/state/library.
        std::vector<wchar_t> blk = build_openwatch_child_env(
            L"C:\\Temp\\v141_home", L"C:\\Temp\\v141_home\\state", L"C:\\Temp\\v141_home\\data\\replays");
        bool e_ow = false, e_lib = false, e_iris = false, e_ct = false;
        for (const wchar_t* q = blk.data(); *q;) {
            std::wstring s(q);
            q += s.size() + 1;
            if (s == L"OPENWATCH_CONFIG_DIR=C:\\Temp\\v141_home\\state") e_ow = true;
            else if (s == L"IRIS_LIBRARY_DIR=C:\\Temp\\v141_home\\data\\replays") e_lib = true;
            else if (s == L"IRIS_HOME=C:\\Temp\\v141_home") e_iris = true;
            else if (s == L"IRIS_HOME=C:\\Temp\\v141_home") e_ct = true;
        }
        check("paths v141: OpenWatch child env passes OPENWATCH_CONFIG_DIR, IRIS_LIBRARY_DIR, IRIS_HOME, IRIS_HOME",
              e_ow && e_lib && e_iris && (env_alias || e_ct));

        // Stale runtime marker recovery on isolated fixture state.
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v141_stale_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring lib = join_path(troot, L"lib");
        std::wstring state = join_path(troot, L"state");
        ensure_dir(lib);
        ensure_dir(join_path(state, L"local"));
        Config cfg;
        cfg.export_dir = lib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        const std::string A = "abab111122223333-cdcd444455556666";
        std::wstring src = join_path(troot, L"a.prp");
        write_str(src, make_test_reel(0xabab111122223333ull, 0xcdcd444455556666ull));
        AddDemoResult ad = add_demo_to_library(lib, src, AddDemoOptions{}, troot, cfg);
        ExportFile ef;
        std::string ee;
        bool ef_ok = ad.ok && export_from_rel_path(lib, ad.library_rel, ef, &ee);
        std::wstring admin = join_path(join_path(state, L"local"), L"admin.json");
        write_str(admin, "{}");
        StaleMarkerStatus st = check_stale_marker(state, false);
        SyncOfflineResult s_before = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        DeleteDemoResult d_before = ef_ok ? delete_library_demo(state, lib, ef, A, false) : DeleteDemoResult{};
        check("stale v141: admin marker with no live OpenWatch detected stale; sync skipped with reason, delete refused",
              ef_ok && st.admin_present && !st.openwatch_running && st.stale && !st.active &&
                  offline_store_server_running(state) && s_before.skipped_running && s_before.skipped_stale_marker &&
                  !s_before.skipped_reason.empty() && d_before.refused_running && d_before.refused_stale_marker &&
                  !d_before.ok && d_before.error.find("stale") != std::string::npos &&
                  file_exists(replay_prp_path(lib, A)) && !offline_store_contains(state, A),
              s_before.skipped_reason);
        ClearStaleMarkerResult active_ref = clear_stale_admin_marker(state, true);
        StaleMarkerStatus st_active = check_stale_marker(state, true);
        check("stale v141: active session refusal preserved (child running -> refuse, marker untouched)",
              active_ref.refused_active && !active_ref.ok && active_ref.exit_code == 3 && !active_ref.error.empty() &&
                  file_exists(admin) && st_active.active && !st_active.stale);
        ClearStaleMarkerResult clr = clear_stale_admin_marker(state, false);
        bool cleared_ok = clr.ok && clr.removed && !clr.refused_active && clr.exit_code == 0 &&
                          !file_exists(admin) && file_exists(clr.backup_path) &&
                          !clr.backup_path.empty() && !check_stale_marker(state, false).stale;
        SyncOfflineResult s_after = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        bool contains_after_sync = offline_store_contains(state, A);
        DeleteDemoResult d_after = ef_ok ? delete_library_demo(state, lib, ef, A, false) : DeleteDemoResult{};
        ClearStaleMarkerResult none = clear_stale_admin_marker(state, false);
        check("stale v141: Clear stale marker moves admin.json aside; sync and delete then succeed; no-marker is ok",
              cleared_ok && s_after.ok && !s_after.skipped_running && s_after.added == 1 && contains_after_sync &&
                  d_after.ok && d_after.library_removed && d_after.store_removed && none.ok && !none.removed,
              fmt("cleared=%d(ok=%d rem=%d bk=%d stale=%d) sync=%d skip=%d added=%d contains=%d del=%d lm=%d sr=%d none=%d/%d",
                  (int)cleared_ok, (int)clr.ok, (int)clr.removed, (int)file_exists(clr.backup_path),
                  (int)check_stale_marker(state, false).stale, (int)s_after.ok, (int)s_after.skipped_running, s_after.added,
                  (int)offline_store_contains(state, A), (int)d_after.ok, (int)d_after.library_removed,
                  (int)d_after.store_removed, (int)none.ok, (int)none.removed));
        remove_tree(troot);
        check("paths/stale v141: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.2: injectable openwatch process probe (active/stopped doubles) ----
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v142_probe_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring lib = join_path(troot, L"lib");
        std::wstring state = join_path(troot, L"state");
        ensure_dir(lib);
        ensure_dir(join_path(state, L"local"));
        Config cfg;
        cfg.export_dir = lib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        const std::string A = "a1a1111122223333-b2b2444455556666";
        std::wstring src = join_path(troot, L"a.prp");
        write_str(src, make_test_reel(0xa1a1111122223333ull, 0xb2b2444455556666ull));
        AddDemoResult ad = add_demo_to_library(lib, src, AddDemoOptions{}, troot, cfg);
        ExportFile ef;
        std::string ee;
        bool ef_ok = ad.ok && export_from_rel_path(lib, ad.library_rel, ef, &ee);
        std::wstring admin = join_path(join_path(state, L"local"), L"admin.json");

        // Active-server double without admin marker: blocks sync/delete, not stale.
        set_offline_openwatch_probe_for_tests([] { return true; });
        bool running_no_admin = offline_store_server_running(state);
        StaleMarkerStatus st0 = check_stale_marker(state, false);
        SyncOfflineResult s0 = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        DeleteDemoResult d0 = ef_ok ? delete_library_demo(state, lib, ef, A, false) : DeleteDemoResult{};
        check("probe v142: active openwatch probe (no admin.json) blocks sync/delete as running (not stale); files untouched",
              ef_ok && running_no_admin && !st0.admin_present && !st0.stale && !st0.active && s0.skipped_running &&
                  !s0.skipped_stale_marker && !s0.skipped_reason.empty() && d0.refused_running &&
                  !d0.refused_stale_marker && !d0.ok && file_exists(replay_prp_path(lib, A)) &&
                  !offline_store_contains(state, A),
              s0.skipped_reason);

        // Admin marker + active process double: active (not stale), clear refused, sync says running (not stale).
        write_str(admin, "{}");
        StaleMarkerStatus st1 = check_stale_marker(state, false);
        ClearStaleMarkerResult cr1 = clear_stale_admin_marker(state, false);
        SyncOfflineResult s1 = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        DeleteDemoResult d1 = ef_ok ? delete_library_demo(state, lib, ef, A, false) : DeleteDemoResult{};
        check("probe v142: admin marker + active openwatch probe -> active (not stale), clear refused exit 3, sync/delete report running",
              st1.admin_present && st1.openwatch_running && st1.active && !st1.stale && cr1.refused_active && !cr1.ok &&
                  cr1.exit_code == 3 && file_exists(admin) && s1.skipped_running && !s1.skipped_stale_marker &&
                  d1.refused_running && !d1.refused_stale_marker && !d1.ok && file_exists(replay_prp_path(lib, A)),
              cr1.error);

        // Stopped double + admin marker: stale; clear moves aside; sync and delete succeed.
        set_offline_openwatch_probe_for_tests([] { return false; });
        StaleMarkerStatus st2 = check_stale_marker(state, false);
        ClearStaleMarkerResult cr2 = clear_stale_admin_marker(state, false);
        SyncOfflineResult s2 = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        bool contains_after_sync2 = offline_store_contains(state, A);
        DeleteDemoResult d2 = ef_ok ? delete_library_demo(state, lib, ef, A, false) : DeleteDemoResult{};
        check("probe v142: stopped openwatch probe + admin marker -> stale; clear unblocks sync and delete",
              ef_ok && st2.admin_present && !st2.openwatch_running && st2.stale && !st2.active && cr2.ok &&
                  cr2.removed && !cr2.refused_active && !check_stale_marker(state, false).stale && s2.ok &&
                  !s2.skipped_running && s2.added == 1 && contains_after_sync2 && d2.ok &&
                  d2.library_removed && d2.store_removed,
              fmt("stale=%d removed=%d added=%d del=%d", (int)st2.stale, (int)cr2.removed, s2.added, (int)d2.ok));
        remove_tree(troot);
        check("probe v142: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.2: library_view pure model (filter/search/sort/selection) ----------
    {
        auto mk = [](const std::wstring& key, const std::wstring& name, const std::string& mid, int64_t epoch,
                     double mtime, double dur, uint64_t size, bool live, bool imported, bool partial, bool expired,
                     long long map, long long mode) {
            LibraryViewItem it;
            it.key = key;
            it.match_id = mid;
            it.display_name = name;
            it.happened_epoch = epoch;
            it.mtime = mtime;
            it.duration_s = dur;
            it.size = size;
            it.live = live;
            it.imported = imported;
            it.partial = partial;
            it.expired = expired;
            it.has_map = map != 0;
            it.map = map;
            it.has_mode = mode != 0;
            it.mode = mode;
            it.source = "local-store";
            return it;
        };
        std::vector<LibraryViewItem> items;
        items.push_back(mk(L"a\\replay.prp", L"Ranked — King's Row", "aaaa111122223333-bbbb444455556666", 1000, 50.0, 120.0,
                           4000, false, true, false, false, 91, 20));
        items.push_back(mk(L"b\\replay.prp", L"Practice Capture", "bbbb111122223333-cccc444455556666", 1500, 10.0, 60.0,
                           2000, true, true, false, false, 0, 0));
        items.push_back(mk(L"c\\replay.prp", L"Partial Live", "cccc111122223333-dddd444455556666", 1200, 40.0, 0.0,
                           1000, true, true, true, false, 0, 0));
        items.push_back(mk(L"live:dddd111122223333-eeee444455556666", L"Replay dddd1111",
                           "dddd111122223333-eeee444455556666", 0, 0.0, 30.0, 0, true, false, false, false, 0, 0));
        items.push_back(mk(L"e\\replay.prp", L"Old Expired", "eeee111122223333-ffff444455556666", 800, 5.0, 15.0, 3000,
                           false, true, false, true, 0, 0));
        std::vector<size_t> def = library_view_apply(items, LibraryViewState{});
        check("library_view v142: default state keeps legacy input order (all rows) and is_default() true",
              def == std::vector<size_t>({0, 1, 2, 3, 4}) && LibraryViewState{}.is_default() &&
                  !LibraryViewState{L"ranked", LibraryFilter::All, LibrarySort::Default}.is_default(),
              fmt("n=%zu", def.size()));

        auto fcount = [&](LibraryFilter f) {
            return library_view_apply(items, LibraryViewState{L"", f, LibrarySort::Default});
        };
        check("library_view v142: filters All/Live/Imported/Partial/Expired/Live+Imported select expected rows",
              fcount(LibraryFilter::All) == std::vector<size_t>({0, 1, 2, 3, 4}) &&
                  fcount(LibraryFilter::Live) == std::vector<size_t>({1, 2, 3}) &&
                  fcount(LibraryFilter::Imported) == std::vector<size_t>({0, 1, 2, 4}) &&
                  fcount(LibraryFilter::Partial) == std::vector<size_t>({2}) &&
                  fcount(LibraryFilter::Expired) == std::vector<size_t>({4}) &&
                  fcount(LibraryFilter::LiveImported) == std::vector<size_t>({1, 2}));

        auto search = [&](const std::wstring& q) {
            return library_view_apply(items, LibraryViewState{q, LibraryFilter::All, LibrarySort::Default});
        };
        check("library_view v142: search matches name/id/map/mode case-insensitively with AND tokens; empty/no-match",
              search(L"ranked") == std::vector<size_t>({0}) &&
                  search(L"RANKED 91") == std::vector<size_t>({0}) &&
                  search(L"bbbb111122223333cccc444455556666") == std::vector<size_t>({1}) &&
                  search(L"practice") == std::vector<size_t>({1}) &&
                  search(L"zzz-no-match").empty() && search(L"   ").size() == 5);

        auto sorted = [&](LibrarySort s) {
            return library_view_apply(items, LibraryViewState{L"", LibraryFilter::All, s});
        };
        check("library_view v142: sorts DateDesc/DateAsc/NameAsc/NameDesc/DurationDesc/SizeDesc/RecentlyModified",
              sorted(LibrarySort::DateDesc) == std::vector<size_t>({1, 2, 0, 4, 3}) &&
                  sorted(LibrarySort::DateAsc) == std::vector<size_t>({3, 4, 0, 2, 1}) &&
                  sorted(LibrarySort::NameAsc) == std::vector<size_t>({4, 2, 1, 0, 3}) &&
                  sorted(LibrarySort::NameDesc) == std::vector<size_t>({3, 0, 1, 2, 4}) &&
                  sorted(LibrarySort::DurationDesc) == std::vector<size_t>({0, 1, 3, 4, 2}) &&
                  sorted(LibrarySort::SizeDesc) == std::vector<size_t>({0, 4, 1, 2, 3}) &&
                  sorted(LibrarySort::RecentlyModified) == std::vector<size_t>({0, 2, 1, 4, 3}));

        std::vector<size_t> combined =
            library_view_apply(items, LibraryViewState{L"", LibraryFilter::Live, LibrarySort::NameAsc});
        bool keys_ok = library_filter_from_string("partial") == LibraryFilter::Partial &&
                  library_filter_from_string("bogus") == LibraryFilter::All &&
                  library_sort_from_string("name_asc") == LibrarySort::NameAsc &&
                  library_sort_from_string("bogus") == LibrarySort::Default &&
                  library_filter_key(LibraryFilter::LiveImported) == "live_imported" &&
                  library_sort_key(LibrarySort::RecentlyModified) == "recently_modified";
        check("library_view v142: combined filter+sort and key<->enum roundtrip/unknown fallback",
              combined == std::vector<size_t>({2, 1, 3}) && keys_ok);

        LibrarySelectionState sel;
        sel.select_single(L"A\\Replay.prp");
        bool single_ok = sel.selected_key == L"A\\Replay.prp" && sel.count() == 1 && sel.is_selected(L"a\\replay.prp");
        sel.selected_keys.insert(library_key_norm(L"B\\REPLAY.prp"));
        bool multi_ok = sel.count() == 2;
        std::vector<std::wstring> vis = {L"b\\replay.prp"};
        sel.prune(vis);
        bool prune_ok = sel.count() == 1 && sel.is_selected(L"b\\replay.prp") && !sel.is_selected(L"a\\replay.prp") &&
                        sel.selected_key.empty() && sel.primary_index(vis) == -1;
        sel.select_single(L"b\\replay.prp");
        std::vector<std::wstring> vis2 = {L"a\\replay.prp", L"b\\replay.prp"};
        int pidx = sel.primary_index(vis2);
        int r_pref = library_view_reconcile_selection(vis2, L"A\\REPLAY.PRP", 1);
        int r_prev = library_view_reconcile_selection(vis2, L"missing", 1);
        int r_hi = library_view_reconcile_selection(vis2, L"missing", 99);
        int r_lo = library_view_reconcile_selection(vis2, L"", 0);
        int r_empty = library_view_reconcile_selection({}, L"a", 3);
        sel.clear();
        check("library_view v142: selection hooks (single/multi-set/prune) and reconcile selection helper",
              single_ok && multi_ok && prune_ok && pidx == 1 && r_pref == 0 && r_prev == 1 && r_hi == 1 && r_lo == 0 &&
                  r_empty == -1 && sel.count() == 0 && sel.selected_key.empty());
    }

    // ---- v1.4.2: JobRunner (submit/progress/cancel/per-item notifications) ------
    {
        JobRunner r(false);
        std::atomic<int> started{0};
        std::atomic<bool> gate{false};
        bool sub = r.submit(JobKind::AddDemo, [&](JobContext& ctx) {
            ctx.report_progress(L"one");
            ctx.report_progress(L"two");
            started.store(1);
            while (!gate.load()) Sleep(1);
            ctx.add_item("a", L"Alpha", true);
            ctx.add_item("b", L"Beta", false, L"boom");
            ctx.add_item("c", L"Gamma", true, L"", true);
            ctx.set_summary(L"done-summary");
        });
        for (int i = 0; i < 5000 && started.load() == 0; ++i) Sleep(1);
        bool busy_during = r.busy();
        JobKind kind_during = r.kind();
        bool second = r.submit(JobKind::Capture, [](JobContext&) {});
        bool prog_during = r.progress_seq() >= 2 && r.progress_text() == L"two";
        gate.store(true);
        r.wait_idle();
        auto notes = r.drain_notifications();
        bool note_ok = notes.size() == 1 && notes[0].ok && !notes[0].cancelled && notes[0].kind == JobKind::AddDemo &&
                       notes[0].summary == L"done-summary" && notes[0].items.size() == 3 &&
                       notes[0].items[0].ok && !notes[0].items[1].ok && notes[0].items[1].message == L"boom" &&
                       notes[0].items[2].skipped && notes[0].progress_seq >= 2;
        check("jobs v142: single slot busy/kind gating, progress sequence, per-item outcome queue, summary + drain",
              sub && busy_during && kind_during == JobKind::AddDemo && !second && prog_during && !r.busy() &&
                  note_ok && r.drain_notifications().empty() && r.pending_notifications() == 0,
              fmt("notes=%zu items=%zu", notes.size(), notes.empty() ? (size_t)0 : notes[0].items.size()));

        JobRunner rc(false);
        std::atomic<int> cstarted{0};
        std::atomic<bool> saw_cancel{false};
        bool csub = rc.submit(JobKind::LiveScan, [&](JobContext& ctx) {
            cstarted.store(1);
            while (!ctx.cancelled()) Sleep(1);
            saw_cancel.store(rc.cancel_flag()->load() && ctx.cancelled());
            ctx.set_summary(L"cancel-exit");
        });
        for (int i = 0; i < 5000 && cstarted.load() == 0; ++i) Sleep(1);
        bool busy_before_cancel = rc.busy();
        rc.request_cancel();
        rc.wait_idle();
        auto cn = rc.drain_notifications();
        check("jobs v142: cancel flag observed by task, completion notice marked cancelled with summary",
              csub && busy_before_cancel && saw_cancel.load() && cn.size() == 1 && cn[0].cancelled &&
                  cn[0].kind == JobKind::LiveScan && cn[0].summary == L"cancel-exit" && !rc.busy(),
              fmt("n=%zu cancel=%d", cn.size(), cn.empty() ? 0 : (int)cn[0].cancelled));

        JobRunner rh(true);
        bool hsub = rh.submit(JobKind::Prep, [](JobContext& ctx) {
            ctx.report_progress(L"p");
            ctx.add_item("x", L"X", true);
        });
        bool held_busy = false;
        for (int i = 0; i < 5000 && rh.pending_notifications() == 0; ++i) Sleep(1);
        held_busy = rh.busy();
        bool still_busy_after_notice = rh.busy();
        rh.join();
        bool before_ack = rh.busy();
        bool progress_before_ack = !rh.progress_text().empty();
        rh.acknowledge();
        bool after_ack = !rh.busy() && rh.progress_text().empty();
        auto hn = rh.drain_notifications();
        bool resub = rh.submit(JobKind::CheckLive, [](JobContext& ctx) { ctx.set_summary(L"ok2"); });
        rh.join();
        rh.acknowledge();
        auto hn2 = rh.drain_notifications();
        check("jobs v142: hold-busy handshake keeps busy until acknowledge, clears progress, accepts next job",
              hsub && held_busy && still_busy_after_notice && before_ack && progress_before_ack && after_ack &&
                  hn.size() == 1 && hn[0].items.size() == 1 && resub && hn2.size() == 1 &&
                  hn2[0].summary == L"ok2",
              fmt("busy=%d/%d after=%d", (int)held_busy, (int)before_ack, (int)after_ack));

        JobRunner re(false);
        bool esub = re.submit(JobKind::StrictHarvest, [](JobContext&) { throw std::runtime_error("task boom"); });
        re.wait_idle();
        auto en = re.drain_notifications();
        bool names_ok = std::string(job_kind_name(JobKind::AddDemo)) == "add-demo" &&
                        std::string(job_kind_name(JobKind::StrictHarvest)) == "strict-harvest" &&
                        std::string(job_kind_name(JobKind::CheckLive)) == "check-live";
        check("jobs v142: task exception captured as failed notice; job kind names stable",
              esub && en.size() == 1 && !en[0].ok && en[0].error == "task boom" && !re.busy() && names_ok,
              en.empty() ? std::string("no notice") : en[0].error);
    }

    // ---- v1.4.2: ActivityLog ring buffer ---------------------------------------
    {
        ActivityLog log(3);
        uint64_t s1 = log.add(ActivitySeverity::Info, "config", L"loaded", L"home");
        uint64_t s2 = log.add(ActivitySeverity::Success, "sync", L"synced", L"added=2");
        uint64_t s3 = log.add(ActivitySeverity::Error, "export", L"failed", L"disk full");
        auto es = log.entries();
        ActivityEntry lastErr;
        bool haveErr = log.last_of_severity(ActivitySeverity::Error, lastErr);
        ActivitySeverity parsedSev = ActivitySeverity::Info;
        bool sev_ok = activity_severity_from_name("warning", parsedSev) && parsedSev == ActivitySeverity::Warning &&
                      !activity_severity_from_name("bogus", parsedSev) &&
                      std::string(activity_severity_name(ActivitySeverity::Success)) == "success";
        check("activity v142: entries store seq/time/severity/operation/message/detail; severity names parse",
              es.size() == 3 && s1 < s2 && s2 < s3 && es[0].seq == s1 && es[2].seq == s3 && es[2].severity == ActivitySeverity::Error &&
                  es[2].operation == "export" && es[2].message == L"failed" && es[2].detail == L"disk full" &&
                  !es[2].time_utc.empty() && es[2].unix_time > 0 && haveErr && lastErr.seq == s3 && sev_ok);
        for (int i = 0; i < 3; ++i)
            log.add(ActivitySeverity::Info, i == 0 ? "b" : (i == 1 ? "d" : "e"), L"m" + std::to_wstring(i));
        auto es2 = log.entries();
        auto lat = log.latest(2);
        auto byOp = log.find_by_operation("b");
        ActivityEntry lastE;
        bool haveE = log.last_of_operation("e", lastE);
        ActivityEntry lastInfo;
        bool haveInfo = log.last_of_severity(ActivitySeverity::Info, lastInfo);
        check("activity v142: ring buffer evicts oldest at capacity; latest/find/query helpers work",
              es2.size() == 3 && es2[0].seq == s3 + 1 && es2[2].seq == s3 + 3 && lat.size() == 2 && lat[0].seq == s3 + 2 &&
                  lat[1].seq == s3 + 3 && byOp.size() == 1 && byOp[0].operation == "b" && haveE && lastE.seq == s3 + 3 &&
                  haveInfo && lastInfo.seq == s3 + 3 && ActivityLog(0).capacity() == 1);
        uint64_t seqBeforeClear = log.next_seq();
        log.clear();
        bool cleared = log.empty() && log.size() == 0 && log.latest(2).empty() && log.find_by_operation("e").empty();
        uint64_t newSeq = log.add(ActivitySeverity::Warning, "config", L"after-clear");
        check("activity v142: clear empties buffer while sequence stays monotonic",
              cleared && newSeq >= seqBeforeClear && log.size() == 1 && log.entries()[0].seq == newSeq);
    }

    // ---- v1.4.2: preferences/config schema, migration, recovery, atomic save --
    {
        EnvVarGuard g_cand(L"IRIS_GAME_CANDIDATES");
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v142_pref_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        ensure_dir(troot);
        std::wstring no_game = join_path(troot, L"no_game_candidates_dir");
        SetEnvironmentVariableW(L"IRIS_GAME_CANDIDATES", no_game.c_str());
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        auto parse_file = [](const std::wstring& p, JValue& j) {
            std::string raw, perr;
            if (!read_file(p, raw)) return false;
            if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB &&
                (unsigned char)raw[2] == 0xBF)
                raw.erase(0, 3);
            return json_parse(raw, j, perr) && j.type == JValue::Object;
        };

        // 1. Fresh custom home -> created config schema 2 with defaults + ui block.
        std::wstring home = join_path(troot, L"home");
        ensure_dir(home);
        std::wstring cfgp = runtime_paths(home).config_path;
        Config cfg;
        UiPrefs ui;
        PreferencesInfo info;
        std::string err;
        bool created = false;
        bool ok1 = load_preferences(home, cfg, ui, info, err, &created);
        JValue doc1;
        bool p1 = parse_file(cfgp, doc1);
        check("prefs v142: fresh custom home creates schema_version 2 config with defaults + ui block (no legacy keys)",
              ok1 && created && info.created && info.loaded && !info.corrupt_recovered && !info.migrated &&
                  err.empty() && p1 && doc1.get("schema_version") && doc1.get("schema_version")->i64_or(0) == 2 &&
                  doc1.get("ui") && doc1.get("openwatch_ports") && doc1.get("account") && !doc1.get("python_exe") &&
                  cfg.export_dir == runtime_paths(home).replays_dir && ui.last_tab == 0 &&
                  ui.library_sort == "default" && ui.library_filter == "all",
              wide_to_utf8(cfgp));

        // 2. Save/reload config + UI prefs (values, window placement, tab/subtab, list prefs).
        Config c2;
        c2.game_path = join_path(troot, L"fake_game.exe");
        write_str(c2.game_path, "MZ");
        c2.account = L"Tester";
        c2.replay_root = L"http://127.0.0.1:9999/";
        c2.editor_exe = L"C:\\Tools\\editor.exe";
        c2.auto_monitor = true;
        c2.poll_ms = 1500;
        c2.http_timeout_s = 22;
        c2.http_retries = 4;
        c2.http_retry_delay_s = 2.5;
        c2.live_harvest_timeout_s = 45.0;
        c2.openwatch_exe = L"custom\\ow.exe";
        c2.openwatch_dir = L"custom";
        c2.openwatch_ports.bnet = 1120;
        c2.openwatch_ports.signon = 23727;
        c2.openwatch_ports.relay = 21120;
        c2.openwatch_ports.lobby = 23725;
        c2.openwatch_ports.game = 23731;
        c2.openwatch_ports.replays = 23729;
        c2.openwatch_ports.ingest = 23730;
        c2.log_dir = L"mylogs";
        c2.harvest_local_auto = false;
        c2.overlay_enabled = false;
        c2.overlay_dll = L"custom\\ov.dll";
        c2.overlay_wait_ms = 12345;
        c2.export_dir = effective_export_dir(home, c2);
        UiPrefs u2;
        u2.have_window = true;
        u2.window_x = 123;
        u2.window_y = 45;
        u2.window_w = 1024;
        u2.window_h = 700;
        u2.maximized = true;
        u2.last_tab = 2;
        u2.replays_subtab = 1;
        u2.library_sort = "name_asc";
        u2.library_filter = "partial";
        bool saved2 = save_preferences(home, c2, u2, err);
        Config c3;
        UiPrefs u3;
        PreferencesInfo info3;
        bool ok3 = load_preferences(home, c3, u3, info3, err, nullptr);
        bool eq = ok3 && c3.game_path == c2.game_path && c3.account == c2.account &&
                  c3.replay_root == c2.replay_root && c3.editor_exe == c2.editor_exe &&
                  c3.auto_monitor == c2.auto_monitor && c3.poll_ms == c2.poll_ms &&
                  c3.http_timeout_s == c2.http_timeout_s && c3.http_retries == c2.http_retries &&
                  c3.http_retry_delay_s == c2.http_retry_delay_s &&
                  c3.live_harvest_timeout_s == c2.live_harvest_timeout_s && c3.openwatch_exe == c2.openwatch_exe &&
                  c3.openwatch_dir == c2.openwatch_dir && c3.openwatch_ports.bnet == 1120 &&
                  c3.openwatch_ports.signon == 23727 && c3.openwatch_ports.relay == 21120 &&
                  c3.openwatch_ports.lobby == 23725 && c3.openwatch_ports.game == 23731 &&
                  c3.openwatch_ports.replays == 23729 && c3.openwatch_ports.ingest == 23730 &&
                  c3.log_dir == c2.log_dir && c3.harvest_local_auto == false && c3.overlay_enabled == false &&
                  c3.overlay_dll == c2.overlay_dll && c3.overlay_wait_ms == 12345 &&
                  c3.export_dir == c2.export_dir && u3.have_window && u3.window_x == 123 && u3.window_y == 45 &&
                  u3.window_w == 1024 && u3.window_h == 700 && u3.maximized && u3.last_tab == 2 &&
                  u3.replays_subtab == 1 && u3.library_sort == "name_asc" && u3.library_filter == "partial";
        JValue doc3;
        bool p3 = parse_file(cfgp, doc3);
        bool no_transient = p3 && doc3.get("busy") == nullptr && doc3.get("progress") == nullptr &&
                            doc3.get("error") == nullptr && doc3.get("ui") &&
                            doc3.get("ui")->get("busy") == nullptr && doc3.get("ui")->get("progress") == nullptr &&
                            doc3.get("ui")->get("error") == nullptr;
        check("prefs v142: save/restart preserves all config keys + window/tab/subtab/list prefs; no transient state",
              saved2 && eq && p3 && !info3.migrated && !info3.upgraded_in_place && !info3.corrupt_recovered &&
                  info3.schema_version_in == 2 && info3.schema_version_out == 2 && no_transient,
              fmt("ok=%d eq=%d saved=%d upgraded=%d", (int)ok3, (int)eq, (int)saved2, (int)info3.upgraded_in_place));

        // 3. Unknown-field preservation across save_preferences and save_config wrapper.
        JValue docu;
        bool pu = parse_file(cfgp, docu);
        if (pu) {
            docu.set("custom_top", JValue::string("keep-top"));
            if (JValue* ports = docu.get("openwatch_ports")) ports->set("custom_port", JValue::integer(7777));
            if (JValue* uio = docu.get("ui")) uio->set("custom_ui", JValue::string("keep-ui"));
            write_str(cfgp, json_dump(docu, 1) + "\n");
        }
        Config c4;
        UiPrefs u4;
        PreferencesInfo info4;
        std::string err4;
        bool ok4 = load_preferences(home, c4, u4, info4, err4, nullptr);
        c4.poll_ms = 2345;
        u4.last_tab = 1;
        bool saved4 = save_preferences(home, c4, u4, err4);
        JValue doc4;
        bool p4 = parse_file(cfgp, doc4);
        const JValue* ctop = p4 ? doc4.get("custom_top") : nullptr;
        const JValue* cport = p4 && doc4.get("openwatch_ports") ? doc4.get("openwatch_ports")->get("custom_port") : nullptr;
        const JValue* cui = p4 && doc4.get("ui") ? doc4.get("ui")->get("custom_ui") : nullptr;
        bool keep1 = p4 && doc4.get("poll_ms") && doc4.get("poll_ms")->i64_or(0) == 2345 && doc4.get("ui") &&
                     doc4.get("ui")->get("last_tab") && doc4.get("ui")->get("last_tab")->i64_or(-1) == 1 &&
                     ctop && ctop->type == JValue::String && ctop->s == "keep-top" && cport &&
                     cport->i64_or(0) == 7777 && cui && cui->type == JValue::String && cui->s == "keep-ui";
        Config c5 = c4;
        c5.account = L"ViaSaveConfig";
        std::string err5;
        bool saved5 = save_config(home, c5, err5);
        JValue doc5;
        bool p5 = parse_file(cfgp, doc5);
        const JValue* ctop5 = p5 ? doc5.get("custom_top") : nullptr;
        bool keep2 = p5 && doc5.get("account") && doc5.get("account")->s == "ViaSaveConfig" && ctop5 &&
                     ctop5->s == "keep-top" && doc5.get("ui") && doc5.get("ui")->get("last_tab") &&
                     doc5.get("ui")->get("last_tab")->i64_or(-1) == 1 && doc5.get("ui")->get("custom_ui") &&
                     doc5.get("ui")->get("custom_ui")->s == "keep-ui";
        check("prefs v142: unknown top-level/ports/ui keys preserved by save_preferences and save_config (ui kept)",
              pu && ok4 && !info4.upgraded_in_place && saved4 && keep1 && saved5 && keep2);

        // 4. Validation / clamping / wrong types + invalid UI prefs.
        std::wstring home_val = join_path(troot, L"home_val");
        ensure_dir(home_val);
        std::wstring valp = runtime_paths(home_val).config_path;
        JValue bad = JValue::make_object();
        bad.set("poll_ms", JValue::integer(5));
        bad.set("http_timeout_s", JValue::integer(9999));
        bad.set("http_retries", JValue::integer(0));
        bad.set("overlay_wait_ms", JValue::integer(1));
        bad.set("http_retry_delay_s", JValue::real(-5.0));
        bad.set("live_harvest_timeout_s", JValue::real(0.2));
        bad.set("auto_monitor", JValue::string("yes"));
        bad.set("account", JValue::integer(42));
        bad.set("replay_root", JValue::string(""));
        JValue ports = JValue::make_object();
        ports.set("bnet", JValue::integer(70000));
        ports.set("signon", JValue::integer(0));
        ports.set("signon_port", JValue::integer(5678));
        ports.set("relay", JValue::integer(1234));
        bad.set("openwatch_ports", std::move(ports));
        JValue bui = JValue::make_object();
        JValue bwin = JValue::make_object();
        bwin.set("positioned", JValue::boolean(true));
        bwin.set("x", JValue::string("bad"));
        bwin.set("y", JValue::integer(20));
        bwin.set("w", JValue::integer(100));
        bwin.set("h", JValue::integer(50));
        bwin.set("maximized", JValue::string("bad"));
        bui.set("window", std::move(bwin));
        bui.set("last_tab", JValue::integer(9));
        bui.set("replays_subtab", JValue::integer(-3));
        bui.set("library_sort", JValue::string("bogus"));
        bui.set("library_filter", JValue::string("partial"));
        bad.set("ui", std::move(bui));
        write_str(valp, json_dump(bad, 1) + "\n");
        Config cv;
        UiPrefs uv;
        PreferencesInfo infov;
        std::string errv;
        bool okv = load_preferences(home_val, cv, uv, infov, errv, nullptr);
        JValue docv;
        bool pv = parse_file(valp, docv);
        bool clamp_ok = okv && cv.poll_ms == 200 && cv.http_timeout_s == 300 && cv.http_retries == 1 &&
                        cv.overlay_wait_ms == 1000 && cv.http_retry_delay_s == 0.0 &&
                        cv.live_harvest_timeout_s == 1.0 && cv.auto_monitor == false &&
                        cv.account == kDefaultAccount && cv.replay_root == kDefaultReplayRoot &&
                        cv.openwatch_ports.bnet == 1119 && cv.openwatch_ports.relay == 1234 &&
                        cv.openwatch_ports.signon == 5678 && uv.window_w == 860 && uv.window_h == 560 &&
                        uv.window_x == 0 && uv.window_y == 20 && uv.maximized == false && uv.last_tab == 2 &&
                        uv.replays_subtab == 0 && uv.library_sort == "default" && uv.library_filter == "partial";
        bool written_norm = pv && docv.get("schema_version") && docv.get("schema_version")->i64_or(0) == 2 &&
                            docv.get("poll_ms") && docv.get("poll_ms")->i64_or(0) == 200 &&
                            docv.get("ui") && docv.get("ui")->get("last_tab") &&
                            docv.get("ui")->get("last_tab")->i64_or(-1) == 2;
        check("prefs v142: validation/clamping/wrong-type fallback for config + UI prefs; clamped doc rewritten",
              clamp_ok && written_norm, fmt("poll=%d timeout=%d signon=%d ui=%dx%d tab=%d", cv.poll_ms, cv.http_timeout_s,
                                             cv.openwatch_ports.signon, uv.window_w, uv.window_h, uv.last_tab));

        // 5. Migration of unversioned v1.4.1 config (backup original, preserve unknown, drop legacy; idempotent).
        std::wstring home_mig = join_path(troot, L"home_mig");
        ensure_dir(home_mig);
        std::wstring migp = runtime_paths(home_mig).config_path;
        std::string v1raw = std::string("{\n") +
                            "  \"game_path\": " + json_escape(wide_to_utf8(join_path(troot, L"fake_game.exe"))) +
                            ",\n" + "  \"account\": \"Legacy\",\n" + "  \"poll_ms\": 1500,\n" +
                            "  \"custom_keep\": \"v1-keep\",\n" + "  \"python_exe\": \"C:\\\\py.exe\",\n" +
                            "  \"import_script\": \"x.py\"\n" + "}\n";
        write_str(migp, v1raw);
        std::string orig_mig;
        read_file(migp, orig_mig);
        Config cm;
        UiPrefs um;
        PreferencesInfo infom;
        std::string errm;
        bool okm = load_preferences(home_mig, cm, um, infom, errm, nullptr);
        std::string bak_mig;
        bool have_bak = !infom.migration_backup.empty() && read_file(infom.migration_backup, bak_mig);
        JValue docm;
        bool pm = parse_file(migp, docm);
        const JValue* keep = pm ? docm.get("custom_keep") : nullptr;
        bool mig_ok = okm && infom.migrated && infom.schema_version_in == 0 && infom.schema_version_out == 2 &&
                      have_bak && bak_mig == orig_mig && infom.warning.empty() && cm.account == L"Legacy" &&
                      cm.poll_ms == 1500 && pm && docm.get("schema_version") &&
                      docm.get("schema_version")->i64_or(0) == 2 && keep && keep->s == "v1-keep" &&
                      !docm.get("python_exe") && !docm.get("import_script") && docm.get("ui") &&
                      cm.export_dir == runtime_paths(home_mig).replays_dir;
        std::string after_first;
        read_file(migp, after_first);
        int bak_count1 = count_files(home_mig, L"config.json.v1.bak-*");
        Config cm2;
        UiPrefs um2;
        PreferencesInfo infom2;
        bool okm2 = load_preferences(home_mig, cm2, um2, infom2, errm, nullptr);
        std::string after_second;
        read_file(migp, after_second);
        int bak_count2 = count_files(home_mig, L"config.json.v1.bak-*");
        check("prefs v142: unversioned config migrates to v2, original backed up intact, unknown kept, legacy dropped",
              mig_ok, infom.warning.empty() ? std::string("ok") : infom.warning);
        check("prefs v142: second load after migration is a byte-stable no-op (no rewrite, no extra backup)",
              okm2 && !infom2.migrated && !infom2.upgraded_in_place && after_first == after_second &&
                  bak_count1 == 1 && bak_count2 == 1 && file_exists(infom.migration_backup),
              fmt("bak=%d/%d bytes=%zu", bak_count1, bak_count2, after_first.size()));

        // 6. Corrupt/truncated config recovery (backup original bytes, defaults written, log, restart).
        std::wstring home_cor = join_path(troot, L"home_corrupt");
        ensure_dir(home_cor);
        std::wstring corp = runtime_paths(home_cor).config_path;
        std::string corrupt_raw = "{\"game_path\": \"C:\\\\Games\\\\Over";
        write_str(corp, corrupt_raw);
        Config cc;
        UiPrefs uc;
        PreferencesInfo infoc;
        std::string errc;
        bool okc = load_preferences(home_cor, cc, uc, infoc, errc, nullptr);
        std::string bak_cor;
        bool have_cbak = !infoc.corrupt_backup.empty() && read_file(infoc.corrupt_backup, bak_cor);
        JValue doccor;
        bool pcor = parse_file(corp, doccor);
        std::string cfglog;
        bool have_log = read_file(join_path(runtime_paths(home_cor).logs_dir, L"config.log"), cfglog) &&
                        cfglog.find("corrupt") != std::string::npos &&
                        cfglog.find(wide_to_utf8(file_name(infoc.corrupt_backup))) != std::string::npos;
        bool cor_ok = okc && infoc.corrupt_recovered && infoc.loaded && have_cbak && bak_cor == corrupt_raw &&
                      !infoc.warning.empty() && infoc.warning.find("corrupt") != std::string::npos &&
                      infoc.schema_version_in == 0 && pcor && doccor.get("schema_version") &&
                      doccor.get("schema_version")->i64_or(0) == 2 && doccor.get("ui") &&
                      cc.account == kDefaultAccount && cc.poll_ms == 1000 && have_log && file_exists(infoc.corrupt_backup);
        check("prefs v142: corrupt config backed up byte-identically (original preserved), defaults restored, logged",
              cor_ok, infoc.warning);
        Config cc2;
        UiPrefs uc2;
        PreferencesInfo infoc2;
        std::string errc2;
        bool okc2 = load_preferences(home_cor, cc2, uc2, infoc2, errc2, nullptr);
        int cor_bak_count = count_files(home_cor, L"config.json.corrupt-*");
        std::string bak_cor2;
        bool have_cbak2 = read_file(infoc.corrupt_backup, bak_cor2);
        check("prefs v142: restart after corrupt recovery loads cleanly; backup remains intact and no extra backup",
              okc2 && !infoc2.corrupt_recovered && infoc2.warning.empty() && errc2.empty() && cor_bak_count == 1 &&
                  have_cbak2 && bak_cor2 == corrupt_raw && file_exists(infoc.corrupt_backup),
              fmt("ok=%d bak=%d", (int)okc2, cor_bak_count));

        // 7. Atomic write failure leaves original intact + no temp leftovers; later save succeeds.
        std::wstring home_at = join_path(troot, L"home_atomic");
        ensure_dir(home_at);
        std::wstring atp = runtime_paths(home_at).config_path;
        Config ca;
        UiPrefs ua;
        PreferencesInfo infoa;
        std::string erra;
        bool oka = load_preferences(home_at, ca, ua, infoa, erra, nullptr);
        ca.account = L"Atomic1";
        ua.last_tab = 1;
        bool sa1 = save_preferences(home_at, ca, ua, erra);
        std::string before_lock;
        read_file(atp, before_lock);
        HANDLE lock = CreateFileW(atp.c_str(), GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE, nullptr,
                                   OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
        bool lock_ok = lock != INVALID_HANDLE_VALUE;
        Config cb = ca;
        cb.account = L"Atomic2";
        UiPrefs ub = ua;
        ub.last_tab = 2;
        std::string err_fail;
        bool save_fail_ok = save_preferences(home_at, cb, ub, err_fail);
        std::string during_lock;
        read_file(atp, during_lock);
        int tmp_left = count_files(home_at, L"config.json.*.tmp");
        if (lock_ok) CloseHandle(lock);
        bool fail_kept = lock_ok && !save_fail_ok && !err_fail.empty() && during_lock == before_lock && tmp_left == 0;
        std::string err_retry;
        bool sa2 = save_preferences(home_at, cb, ub, err_retry);
        Config ca2;
        UiPrefs ua2;
        PreferencesInfo infoa2;
        std::string erra2;
        bool ok_a2 = load_preferences(home_at, ca2, ua2, infoa2, erra2, nullptr);
        check("prefs v142: failed atomic save preserves original config + removes temp; retry succeeds and reloads",
              oka && sa1 && fail_kept && sa2 && ok_a2 && ca2.account == L"Atomic2" && ua2.last_tab == 2 &&
                  count_files(home_at, L"config.json.*.tmp") == 0,
              fail_kept ? std::string("ok") : ("fail=" + err_fail + " tmp=" + std::to_string(tmp_left)));

        // 8. Environment home resolution (IRIS_HOME/IRIS_HOME) + simulated clean profile.
        {
            const bool env_alias = std::wstring(L"IRIS_HOME") == std::wstring(L"IRIS_HOME");
            EnvVarGuard g_ct(L"IRIS_HOME");
            EnvVarGuard g_iris(L"IRIS_HOME");
            EnvVarGuard g_prof(L"USERPROFILE");
            std::wstring env_ct = join_path(troot, L"env_ct_home");
            std::wstring env_iris = join_path(troot, L"env_iris_home");
            bool ct_wins = false, rp_under = false, created_ct = false, iris_fallback = false;
            if (env_alias) {
                SetEnvironmentVariableW(L"IRIS_HOME", env_ct.c_str());
                ct_wins = iequals_w(base_dir(), env_ct);
                RuntimePaths rp = runtime_paths(base_dir());
                rp_under = iequals_w(rp.config_path, join_path(env_ct, L"config.json")) &&
                           iequals_w(rp.replays_dir, join_path(join_path(env_ct, L"data"), L"replays"));
                Config ec;
                UiPrefs eu;
                PreferencesInfo ei;
                std::string ee;
                bool ecreated = false;
                bool eok = load_preferences(base_dir(), ec, eu, ei, ee, &ecreated);
                created_ct = eok && ecreated && file_exists(join_path(env_ct, L"config.json"));
                SetEnvironmentVariableW(L"IRIS_HOME", nullptr);
                iris_fallback = true;
            } else {
                SetEnvironmentVariableW(L"IRIS_HOME", env_ct.c_str());
                SetEnvironmentVariableW(L"IRIS_HOME", env_iris.c_str());
                ct_wins = iequals_w(base_dir(), env_ct);
                RuntimePaths rp = runtime_paths(base_dir());
                rp_under = iequals_w(rp.config_path, join_path(env_ct, L"config.json")) &&
                           iequals_w(rp.replays_dir, join_path(join_path(env_ct, L"data"), L"replays"));
                Config ec;
                UiPrefs eu;
                PreferencesInfo ei;
                std::string ee;
                bool ecreated = false;
                bool eok = load_preferences(base_dir(), ec, eu, ei, ee, &ecreated);
                created_ct = eok && ecreated && file_exists(join_path(env_ct, L"config.json")) &&
                             !file_exists(join_path(env_iris, L"config.json"));
                SetEnvironmentVariableW(L"IRIS_HOME", nullptr);
                iris_fallback = iequals_w(base_dir(), env_iris);
            }
            check("prefs v142 env: IRIS_HOME wins over IRIS_HOME; IRIS_HOME fallback; config created under custom home",
                  ct_wins && rp_under && created_ct && iris_fallback,
                  fmt("ct=%d rp=%d created=%d iris=%d", (int)ct_wins, (int)rp_under, (int)created_ct, (int)iris_fallback));

            std::wstring profile = join_path(troot, L"clean_profile");
            std::wstring profile_home = join_path(profile, L"Documents\\Overwatch\\iris");
            SetEnvironmentVariableW(L"USERPROFILE", profile.c_str());
            SetEnvironmentVariableW(L"IRIS_HOME", profile_home.c_str());
            bool prof_base = iequals_w(base_dir(), profile_home);
            RuntimePaths prp = runtime_paths(base_dir());
            Config pc;
            UiPrefs pu2;
            PreferencesInfo pi;
            std::string pe;
            bool pcreated = false;
            bool pok = load_preferences(base_dir(), pc, pu2, pi, pe, &pcreated);
            bool prof_ok = pok && pcreated && file_exists(join_path(profile_home, L"config.json")) &&
                           iequals_w(prp.config_path, join_path(profile_home, L"config.json")) &&
                           !file_exists(join_path(env_iris, L"config.json"));
            check("prefs v142 env: simulated alternate USERPROFILE/clean profile uses isolated custom home paths",
                  prof_base && prof_ok, fmt("base=%d created=%d", (int)prof_base, (int)prof_ok));
        }

        remove_tree(troot);
        check("prefs v142: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.2 QC round 2: delete confirmation identity (#01) -------------------
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_qc2_delete_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring lib = join_path(troot, L"lib");
        std::wstring state = join_path(troot, L"state");
        ensure_dir(lib);
        ensure_dir(join_path(state, L"local"));
        Config cfg;
        cfg.export_dir = lib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        const std::string A = "a1a2111222333444-b2b2555566667777";
        const std::string B = "b1b2111222333444-c2c2555566667777";
        std::wstring srcA = join_path(troot, L"a.prp"), srcB = join_path(troot, L"b.prp");
        write_str(srcA, make_test_reel(0xa1a2111222333444ull, 0xb2b2555566667777ull));
        write_str(srcB, make_test_reel(0xb1b2111222333444ull, 0xc2c2555566667777ull));
        AddDemoResult ra = add_demo_to_library(lib, srcA, AddDemoOptions{}, troot, cfg);
        AddDemoResult rb = add_demo_to_library(lib, srcB, AddDemoOptions{}, troot, cfg);
        std::vector<ReplayEntry> entries = list_replay_entries(lib, true);
        DeleteConfirmTarget ta;
        ta.match_id = A;
        ta.partial = false;
        for (const auto& e : entries) {
            if (lower_s(e.meta.match_id) == A) {
                ta.key = e.file.name;
                ta.display_name = e.meta.display_name;
            }
        }
        std::vector<ReplayEntry> rev(entries.rbegin(), entries.rend());
        int ridx = -1;
        DeleteTargetState s_ok = resolve_delete_target(rev, ta, &ridx);
        bool ok_sel2 = s_ok == DeleteTargetState::Ok && ridx >= 0 && lower_s(rev[(size_t)ridx].meta.match_id) == A;
        DeleteConfirmTarget t_missing = ta;
        t_missing.key = L"ffffffffffffffff-ffffffffffffffff\\replay.prp";
        int midx = 99;
        DeleteTargetState s_missing = resolve_delete_target(entries, t_missing, &midx);
        DeleteConfirmTarget t_changed = ta;
        t_changed.match_id = B;
        DeleteTargetState s_changed = resolve_delete_target(entries, t_changed, nullptr);
        DeleteConfirmTarget t_partial = ta;
        t_partial.partial = true;
        DeleteTargetState s_partial = resolve_delete_target(entries, t_partial, nullptr);
        check("qc2 delete identity: captured key resolves to A even when rows reorder; missing/match/partial changes rejected",
              ra.ok && rb.ok && ok_sel2 && s_missing == DeleteTargetState::Missing && midx == -1 &&
                  s_changed == DeleteTargetState::IdentityChanged && s_partial == DeleteTargetState::IdentityChanged,
              fmt("ok=%d ridx=%d sel_ok2=%d", (int)s_ok, ridx, (int)ok_sel2));
        DeleteDemoResult dr;
        if (s_ok == DeleteTargetState::Ok && ridx >= 0) {
            ExportFile efA = rev[(size_t)ridx].file;
            dr = delete_library_demo(state, lib, efA, A, false);
        }
        check("qc2 delete identity: confirming captured target deletes only A; B folder/entry survives",
              dr.ok && dr.library_removed && !dir_exists(replay_demo_folder(lib, A)) &&
                  dir_exists(replay_demo_folder(lib, B)) && file_exists(replay_prp_path(lib, B)),
              dr.error);
        remove_tree(troot);
        check("qc2 delete identity: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.2 QC round 2: unreadable/malformed meta preservation (#02) ---------
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_qc2_meta_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring lib = join_path(troot, L"lib");
        ensure_dir(lib);
        Config cfg;
        cfg.export_dir = lib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        const std::string A = "c1c2111222333444-d2d2555566667777";
        const std::string B = "d1d2111222333444-e2e2555566667777";
        std::wstring srcA = join_path(troot, L"a.prp"), srcB = join_path(troot, L"b.prp");
        write_str(srcA, make_test_reel(0xc1c2111222333444ull, 0xd2d2555566667777ull));
        write_str(srcB, make_test_reel(0xd1d2111222333444ull, 0xe2e2555566667777ull));
        AddDemoResult ra = add_demo_to_library(lib, srcA, AddDemoOptions{}, troot, cfg);
        AddDemoResult rb = add_demo_to_library(lib, srcB, AddDemoOptions{}, troot, cfg);
        ExportFile efA;
        std::string eerr;
        bool gotA = ra.ok && export_from_rel_path(lib, ra.library_rel, efA, &eerr);
        std::wstring meta_path = replay_meta_path_for_entry(lib, efA);
        std::string bad = "{\"name\": \"Keep Me\", \"name\": ";
        write_str(meta_path, bad);
        std::vector<ReplayEntry> entries = list_replay_entries(lib, true);  // refresh (create_missing=true)
        std::string after_list;
        read_file(meta_path, after_list);
        bool flags_ok = entries.size() == 2;
        const ReplayMeta* ma = nullptr;
        for (const auto& e : entries)
            if (lower_s(e.meta.match_id) == A) ma = &e.meta;
        flags_ok = flags_ok && ma && ma->meta_invalid && !ma->meta_unreadable && !ma->has_meta_file &&
                   ma->meta_error.find("invalid") != std::string::npos;
        std::string werr;
        bool ensure_ok = ensure_replay_meta(lib, efA.name, &werr);
        ReplayMeta lm;
        load_replay_meta(lib, efA, lm, true, &werr);
        bool save_refused = !save_replay_meta(lm, &werr);
        bool live_refused = !set_live_origin_for_entry(lib, efA, "http://127.0.0.1:13728/", A, "live", &werr);
        MetaMigrationReport mrep = migrate_replay_meta_map_mode(lib);
        std::string after_ops;
        read_file(meta_path, after_ops);
        check("qc2 meta: malformed meta.json preserved byte-for-byte across refresh/load/create/save/migrate; flagged invalid",
              gotA && entries.size() == 2 && after_list == bad && flags_ok && !ensure_ok && save_refused &&
                  live_refused && mrep.errors >= 1 && after_ops == bad,
              ma ? ma->meta_error : std::string("no entry"));

        // Explicit repair backs up original malformed bytes and writes valid defaults.
        ReplayMeta rm;
        std::wstring backup;
        std::string rerr;
        bool rep = repair_replay_meta(lib, efA, rm, &backup, &rerr);
        std::string bak_bytes, repaired_raw;
        bool bak_ok = !backup.empty() && read_file(backup, bak_bytes) && bak_bytes == bad;
        bool new_ok = read_file(meta_path, repaired_raw) && repaired_raw != bad;
        JValue rj;
        std::string rperr;
        bool rparsed = json_parse(repaired_raw, rj, rperr) && rj.type == JValue::Object && rj.get("name");
        ReplayMeta lm2;
        load_replay_meta(lib, efA, lm2, false, &rerr);
        // Refresh/migration after repair must keep the .corrupt backup beside meta.json (not move it into raw\).
        list_replay_entries(lib, true);
        bool backup_stayed = file_exists(backup) && iequals_w(parent_dir(backup), parent_dir(meta_path)) &&
                             !file_exists(join_path(parent_dir(meta_path), L"raw\\" + file_name(backup)));
        check("qc2 meta: explicit repair backs up original bytes (.corrupt-*), rebuilds valid defaults, clears flags; refresh keeps backup beside meta",
              rep && bak_ok && new_ok && rparsed && rm.has_meta_file && !rm.meta_invalid && !rm.meta_unreadable &&
                  !lm2.meta_invalid && !lm2.meta_unreadable && lm2.has_meta_file && backup_stayed,
              rerr);

        // Confirmed missing meta still auto-creates defaults (existing behavior preserved).
        std::wstring meta_b = replay_meta_path(lib, B);
        DeleteFileW(meta_b.c_str());
        bool missing_deleted = !file_exists(meta_b);
        std::vector<ReplayEntry> entries2 = list_replay_entries(lib, true);
        const ReplayMeta* mb = nullptr;
        for (const auto& e : entries2)
            if (lower_s(e.meta.match_id) == B) mb = &e.meta;
        check("qc2 meta: confirmed missing meta.json still creates defaults (auto-create preserved)",
              rb.ok && missing_deleted && file_exists(meta_b) && mb && mb->has_meta_file && !mb->meta_invalid &&
                  !mb->meta_unreadable);
        remove_tree(troot);
        check("qc2 meta: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.2 QC round 2: offline store index validation (#04) -----------------
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_qc2_offline_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring lib = join_path(troot, L"lib");
        std::wstring state = join_path(troot, L"state");
        ensure_dir(lib);
        ensure_dir(join_path(join_path(state, L"local"), L"replays"));
        Config cfg;
        cfg.export_dir = lib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        const std::string A = "e1e2111222333444-f2f2555566667777";
        const std::string B = "f1f2111222333444-a2a2555566667777";
        std::wstring srcA = join_path(troot, L"a.prp"), srcB = join_path(troot, L"b.prp");
        write_str(srcA, make_test_reel(0xe1e2111222333444ull, 0xf2f2555566667777ull));
        write_str(srcB, make_test_reel(0xf1f2111222333444ull, 0xa2a2555566667777ull));
        AddDemoResult ra = add_demo_to_library(lib, srcA, AddDemoOptions{}, troot, cfg);
        AddDemoResult rb = add_demo_to_library(lib, srcB, AddDemoOptions{}, troot, cfg);
        AddOfflineResult oa = add_to_offline_store(troot, cfg, state, srcA, A, L"Player", false, false);
        AddOfflineResult ob = add_to_offline_store(troot, cfg, state, srcB, B, L"Player", false, false);
        bool both_ok = ra.ok && rb.ok && oa.ok && ob.ok && offline_store_contains(state, A) &&
                       offline_store_contains(state, B) && file_exists(oa.copied_path) && file_exists(ob.copied_path);

        // Truncate store copy A -> absent/unhealthy, raw index still present.
        write_str(oa.copied_path, "x");
        bool healthy_after_trunc = offline_store_contains(state, A);
        bool raw_index_has = offline_store_index_contains(state, A);
        std::set<std::string> set_before;
        bool idx_ok = false;
        offline_store_matches(state, set_before, &idx_ok);
        bool healthy_set_ok = idx_ok && !set_before.count(A) && set_before.count(B) && !healthy_after_trunc && raw_index_has;
        SyncOfflineResult s1 = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        bool sync1_ok = s1.ok && s1.failed == 0 && s1.added == 1 && s1.repaired == 1 && s1.already == 1 &&
                        offline_store_contains(state, A) && offline_store_contains(state, B) && file_exists(ob.copied_path) &&
                        offline_store_index_contains(state, A);
        SyncOfflineResult s2 = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        bool sync2_ok = s2.ok && s2.added == 0 && s2.repaired == 0 && s2.already == 2 && s2.failed == 0;
        check("qc2 offline: truncated store copy is not counted present; sync re-imports from healthy library and reports repaired",
              both_ok && healthy_set_ok && sync1_ok && sync2_ok,
              fmt("trunc_contains=%d raw=%d s1 add=%d rep=%d already=%d fail=%d s2 add=%d rep=%d already=%d",
                  (int)healthy_after_trunc, (int)raw_index_has, s1.added, s1.repaired, s1.already, s1.failed,
                  s2.added, s2.repaired, s2.already));

        // Remove store copy B -> absent; sync re-adds while A/other entries stay preserved.
        DeleteFileW(ob.copied_path.c_str());
        bool b_after_delete = offline_store_contains(state, B);
        SyncOfflineResult s3 = sync_library_to_offline_store(troot, cfg, state, lib, true, L"Player");
        check("qc2 offline: missing store copy treated absent; sync re-adds B and preserves other entries/files",
              !b_after_delete && s3.ok && s3.added == 1 && s3.repaired == 1 && s3.failed == 0 &&
                  offline_store_contains(state, A) && offline_store_contains(state, B) &&
                  file_exists(replay_prp_path(lib, A)) && file_exists(replay_prp_path(lib, B)),
              fmt("added=%d rep=%d fail=%d", s3.added, s3.repaired, s3.failed));

        // Deleting a library demo still cleans up an unhealthy entry/files for that match only.
        ExportFile efA;
        std::string eerr;
        bool got_efA = export_from_rel_path(lib, utf8_to_wide(A) + L"\\replay.prp", efA, &eerr);
        // Locate current store copy for A from index and truncate it.
        std::wstring replays_dir = join_path(join_path(state, L"local"), L"replays");
        JValue ix;
        std::string ix_raw;
        std::wstring storeA_now;
        auto entry_mid = [](const JValue& e, std::string& out) -> bool {
            if (e.type != JValue::Object) return false;
            const JValue* m = e.get("match");
            if (!m || m->type != JValue::Array || m->arr.size() != 2) return false;
            uint64_t a = 0, b = 0;
            if (!m->arr[0].as_u64(a) || !m->arr[1].as_u64(b)) return false;
            char buf[48];
            _snprintf_s(buf, sizeof(buf), _TRUNCATE, "%016llx-%016llx", (unsigned long long)a, (unsigned long long)b);
            out = buf;
            return true;
        };
        if (file_exists(join_path(replays_dir, L"index.json")) &&
            read_file(join_path(replays_dir, L"index.json"), ix_raw)) {
            std::string perr;
            if (json_parse(ix_raw, ix, perr) && ix.type == JValue::Object) {
                if (const JValue* rarr = ix.get("replays"); rarr && rarr->type == JValue::Array) {
                    for (const auto& e : rarr->arr) {
                        std::string mid;
                        if (entry_mid(e, mid) && mid == A) {
                            if (const JValue* f = e.get("file"); f && f->type == JValue::String)
                                storeA_now = join_path(replays_dir, utf8_to_wide(f->s));
                        }
                    }
                }
            }
        }
        bool truncated_again = !storeA_now.empty() && write_str(storeA_now, "bad") && !offline_store_contains(state, A);
        DeleteDemoResult dA = got_efA ? delete_library_demo(state, lib, efA, A, false) : DeleteDemoResult{};
        check("qc2 offline: delete of complete demo removes index entry/file even when store copy is unhealthy; B kept",
              truncated_again && dA.ok && dA.library_removed && dA.store_removed && !offline_store_index_contains(state, A) &&
                  !offline_store_contains(state, A) && offline_store_contains(state, B) &&
                  file_exists(replay_prp_path(lib, B)) && !dir_exists(replay_demo_folder(lib, A)),
              dA.error);
        remove_tree(troot);
        check("qc2 offline: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.4.2 QC round 2: date preservation / cut / text layout / contrast / DPI / home ----
    {
        // #12 Name-only save preserves original happened_at seconds.
        EditTarget t;
        t.key = L"aaaa111122223333-bbbb444455556666\\replay.prp";
        t.match_id = "aaaa111122223333-bbbb444455556666";
        t.display_name = L"Old Name";
        t.happened_at = L"2027-01-04T12:34:37Z";
        t.local_date = L"2027-01-04 12:34";
        t.editable = true;
        EditDraftModel dm;
        dm.begin(t, 1);
        dm.active.name = L"Renamed Only";
        EditSavePlan p1 = dm.prepare_save({t});
        EditDraftModel dm2;
        dm2.begin(t, 2);
        dm2.active.name = L"Renamed Only";
        dm2.active.date = L"2027-01-04 13:05";
        EditSavePlan p2 = dm2.prepare_save({t});
        std::wstring exp_iso;
        std::string derr;
        bool norm_ok = normalize_local_datetime_input(L"2027-01-04 13:05", exp_iso, derr);
        check("qc2 date: name-only save preserves exact happened_at seconds (:37); edited date still normalized",
              p1.ok && p1.name == L"Renamed Only" && p1.iso_utc == L"2027-01-04T12:34:37Z" && p2.ok && norm_ok &&
                  p2.iso_utc == exp_iso && p2.iso_utc != t.happened_at,
              wide_to_utf8(p1.iso_utc) + " / " + wide_to_utf8(p2.iso_utc));

        // #13 Cut keeps text/selection on clipboard failure; erases only after success.
        bool fail_clip = clipboard_set_text_unicode_with(nullptr, L"abc", [](HWND, const std::wstring&) { return false; });
        bool ok_clip = clipboard_set_text_unicode_with(nullptr, L"abc", [](HWND, const std::wstring& s) { return s == L"abc"; });
        std::wstring txt = L"Hello World";
        int caret = 5, anchor = 0;
        bool cut_fail = apply_cut_selection(txt, 0, 5, caret, anchor, false);
        bool keep_ok = !cut_fail && txt == L"Hello World" && caret == 5 && anchor == 0 && !fail_clip && ok_clip;
        std::wstring txt2 = L"Hello World";
        int c2 = 5, a2 = 0;
        bool cut_ok = apply_cut_selection(txt2, 0, 5, c2, a2, true);
        bool erase_ok = cut_ok && txt2 == L" World" && c2 == 0 && a2 == -1;
        check("qc2 clipboard: failed clipboard transfer keeps text/selection; successful cut erases selection",
              keep_ok && erase_ok);

        // #14 Shared painting/pointer edit-field geometry handles long/end-scrolled text.
        EditFieldGeometry g = compute_edit_field_geometry(0, 300, 96, 1000);
        auto measure = [](int i) { return i * 10; };
        int cl = edit_caret_from_click(8, 0, 300, 96, 1000, 100, measure);
        int cm = edit_caret_from_click(108, 0, 300, 96, 1000, 100, measure);
        int cr = edit_caret_from_click(297, 0, 300, 96, 1000, 100, measure);
        int cn = edit_caret_from_click(58, 0, 300, 96, 0, 10, measure);
        check("qc2 text layout: shared inset/scrollX maps clicks in long end-scrolled name to drawn characters",
              g.inset == 8 && g.avail_w == 282 && g.scroll_x == 724 && g.text_left == -716 && cl == 72 && cm == 82 &&
                  cr == 100 && cn == 5,
              fmt("g=%d,%d,%d,%d click=%d,%d,%d,%d", g.inset, g.avail_w, g.scroll_x, g.text_left, cl, cm, cr, cn));

        // #15 Contrast of dim/muted informational text >=4.5:1 on all dark backgrounds.
        double dim_min = theme::min_contrast_on_dark_backgrounds(theme::kDimRgb);
        double dim_sidebar = theme::contrast_ratio_rgb(theme::kDimRgb, 0x1a1b1e);
        double dim_field = theme::contrast_ratio_rgb(theme::kDimRgb, 0x15161a);
        double dim_pill = theme::contrast_ratio_rgb(theme::kDimRgb, 0x292a2f);
        double muted_min = theme::min_contrast_on_dark_backgrounds(theme::kMutedRgb);
        double old_sidebar = theme::contrast_ratio_rgb(0x77787c, 0x1a1b1e);
        check("qc2 contrast: dim text >=4.5:1 on all dark backgrounds (sidebar/field/pill); muted too; old dim was <4.5",
              dim_min >= 4.5 && dim_sidebar >= 4.5 && dim_field >= 4.5 && dim_pill >= 4.5 && muted_min >= 4.5 &&
                  old_sidebar < 4.5,
              fmt("dim min %.2f side %.2f field %.2f pill %.2f muted min %.2f old %.2f", dim_min, dim_sidebar, dim_field,
                  dim_pill, muted_min, old_sidebar));

        // #06 DPI/work-area clamp helpers (125/150/200% on small monitors, off-screen restore).
        int m100w = 0, m100h = 0, m125w = 0, m125h = 0, m150w = 0, m150h = 0, m200w = 0, m200h = 0;
        clamp_min_track_size(96, 0, 0, 1366, 728, 860, 560, m100w, m100h);
        clamp_min_track_size(120, 0, 0, 1366, 728, 860, 560, m125w, m125h);
        clamp_min_track_size(144, 0, 0, 1366, 728, 860, 560, m150w, m150h);
        clamp_min_track_size(192, 0, 0, 1366, 728, 860, 560, m200w, m200h);
        WindowRectPx c150 = clamp_window_to_work_area(8, -86, 1350, 900, 0, 0, 1366, 728, 144, 860, 560);
        WindowRectPx c200 = clamp_window_to_work_area(0, 0, 1800, 1200, 0, 0, 1366, 728, 192, 860, 560);
        WindowRectPx coff = clamp_window_to_work_area(5000, -400, 1200, 800, 0, 0, 1366, 728, 96, 860, 560);
        auto inside = [](const WindowRectPx& r, int l, int t, int rr, int b) {
            return r.x >= l && r.y >= t && r.w > 0 && r.h > 0 && r.x + r.w <= rr && r.y + r.h <= b;
        };
        check("qc2 dpi/window clamp: min track + startup rects fit 1366x728 work area at 125/150/200%; off-screen restore clamped",
              m100w == 860 && m100h == 560 && m125w == 1075 && m125h == 700 && m150w == 1290 && m150h == 728 &&
                  m200w == 1366 && m200h == 728 && inside(c150, 0, 0, 1366, 728) && inside(c200, 0, 0, 1366, 728) &&
                  inside(coff, 0, 0, 1366, 728) && c150.w == 1350 && c150.h == 728 && c150.x == 8 && c150.y == 0,
              fmt("min 100=%dx%d 125=%dx%d 150=%dx%d 200=%dx%d c150=%d,%d,%d,%d", m100w, m100h, m125w, m125h, m150w,
                  m150h, m200w, m200h, c150.x, c150.y, c150.w, c150.h));

        // #10 Runtime home resolution precedence (env > exe_dir config > default Documents).
        std::wstring hroot = join_path(temp_dir(), L"iris_selftest_qc2_home_" +
                                                        std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(hroot);
        std::wstring inst_cfg = join_path(hroot, L"install_with_config");
        std::wstring inst_plain = join_path(hroot, L"install_plain");
        ensure_dir(inst_cfg);
        ensure_dir(inst_plain);
        {
            std::string e;
            write_file_atomic(join_path(inst_cfg, L"config.json"), "{}", 2, &e);
        }
        std::wstring r_env = resolve_runtime_home(inst_cfg, L"C:\\env_ct", L"C:\\env_iris", L"C:\\default_home");
        std::wstring r_iris = resolve_runtime_home(inst_cfg, L"", L"C:\\env_iris", L"C:\\default_home");
        std::wstring r_exe = resolve_runtime_home(inst_cfg, L"", L"", L"C:\\default_home");
        std::wstring r_plain = resolve_runtime_home(inst_plain, L"", L"", L"C:\\default_home");
        check("qc2 home resolution: IRIS_HOME > IRIS_HOME > exe_dir config.json > default Documents home",
              r_env == L"C:\\env_ct" && r_iris == L"C:\\env_iris" && iequals_w(r_exe, inst_cfg) &&
                  iequals_w(r_plain, L"C:\\default_home"),
              wide_to_utf8(r_exe) + " / " + wide_to_utf8(r_plain));
        remove_tree(hroot);
    }

    // ---- v1.5: map/mode names + bulk operations + creator metadata ---------------
    {
        MapModeCatalog emb = MapModeCatalog::embedded();
        bool emb_ok = emb.map_name(91) == L"Temple of Anubis" && emb.map_name(0x688) == L"Practice Range" &&
                      emb.mode_name(20) == L"Assault" && emb.mode_name(24) == L"Practice Range" &&
                      emb.map_display(true, 91) == L"Temple of Anubis (91)" && emb.map_display(true, 9999) == L"Map 9999" &&
                      emb.map_display(false, 0) == L"—" &&
                      emb.map_mode_display(true, 91, true, 20).find(L"Temple of Anubis (91)") != std::wstring::npos;
        std::string sample =
            "{\"0x080000000000005B\":{\"name\":\"Sample Anubis\",\"modes\":[[\"0x0230000000000014\",\"Sample Assault\"]]},"
            "\"0x0800000000000688\":{\"name\":\"Practice Range\",\"modes\":[]}}";
        MapModeCatalog parsed = MapModeCatalog::from_json_text(sample, L"test");
        bool parsed_ok = parsed.loaded_from_file && parsed.map_name(91) == L"Sample Anubis" &&
                         parsed.mode_name(20) == L"Sample Assault" && parsed.map_name(0x688) == L"Practice Range";
        check("v150 map/mode: embedded + parsed catalog resolves Anubis/Practice Range/Assault, keeps IDs, unknown fallback",
              emb_ok && parsed_ok);
    }
    {
        std::vector<std::string> tags = split_tags_csv(L" ranked, clutCH ; , ranked,  scrim ");
        bool tags_ok = tags.size() == 3 && tags[0] == "ranked" && tags[1] == "clutCH" && tags[2] == "scrim" &&
                       join_tags_csv(tags) == L"ranked, clutCH, scrim";
        ReplayMeta m;
        MetaPatch p;
        p.tags_set = true;
        p.tags = {"  ranked ", "ranked", "clutch"};
        p.notes_set = true;
        p.notes = "line1\nline2";
        p.rating_set = true;
        p.rating = 9;
        p.collection_set = true;
        p.collection = "  Season 2  ";
        apply_meta_patch(m, p);
        bool meta_ok = m.user_tags.size() == 2 && m.user_tags[0] == "ranked" && m.user_tags[1] == "clutch" &&
                       m.notes == "line1\nline2" && m.rating == 5 && m.collection == "Season 2";
        MetaPatch p2;
        p2.rating_set = true;
        p2.rating = -4;
        apply_meta_patch(m, p2);
        check("v150 metadata ops: tag CSV split/normalize/dedupe/join + MetaPatch tags/notes/rating clamp/collection trim",
              tags_ok && meta_ok && m.rating == 0 && p.any() && !p2.any() == false);
    }
    {
        auto mk_e = [](const wchar_t* key, const char* mid, const wchar_t* name) {
            ReplayEntry e;
            e.file.name = key;
            e.meta.match_id = mid;
            e.meta.display_name = name;
            return e;
        };
        std::vector<ReplayEntry> es = {mk_e(L"a\\replay.prp", "aaa", L"Alpha"), mk_e(L"b\\replay.prp", "bbb", L"Bravo"),
                                       mk_e(L"c\\replay.prp", "ccc", L"Charlie")};
        BulkRenameSpec spec;
        spec.prefix = L"Ranked — ";
        spec.suffix = L" (clip)";
        spec.use_find_replace = true;
        spec.find_text = L"a";
        spec.replace_text = L"X";
        auto pv = preview_bulk_rename(es, {L"a\\replay.prp", L"b\\replay.prp"}, spec);
        bool pv_ok = pv.size() == 2 && pv[0].new_name == L"Ranked — XlphX (clip)" &&
                     pv[1].new_name == L"Ranked — BrXvo (clip)" && pv[0].ok && pv[1].ok && !pv[0].warning && !pv[1].warning;
        BulkRenameSpec coll;
        coll.use_find_replace = true;
        coll.find_text = L"Alpha";
        coll.replace_text = L"Charlie";
        auto pcol = preview_bulk_rename(es, {L"a\\replay.prp"}, coll);
        bool coll_ok = pcol.size() == 1 && pcol[0].ok && pcol[0].warning && pcol[0].collision_with == L"Charlie";
        BulkRenameSpec invalid;
        invalid.use_find_replace = true;
        invalid.find_text = L"Alpha";
        invalid.replace_text = L"";
        auto pinv = preview_bulk_rename(es, {L"a\\replay.prp"}, invalid);
        bool inv_ok = pinv.size() == 1 && !pinv[0].ok && !pinv[0].message.empty();
        std::vector<ReplayEntry> es_same = {mk_e(L"a\\replay.prp", "aaa", L"Replay"),
                                             mk_e(L"b\\replay.prp", "bbb", L"Replay")};
        BulkRenameSpec same;
        same.use_find_replace = false;
        same.prefix = L"Same ";
        auto psame = preview_bulk_rename(es_same, {L"a\\replay.prp", L"b\\replay.prp"}, same);
        bool same_ok = psame.size() == 2 && psame[0].ok && psame[1].ok && psame[0].warning && psame[1].warning;
        check("v150 batch rename preview: prefix/suffix/find-replace case-insensitive, collision warnings, empty-name invalid",
              pv_ok && coll_ok && inv_ok && same_ok);
    }
    {
        BulkDateSpec sh;
        sh.mode = BulkDateSpec::ShiftSeconds;
        sh.shift_seconds = 30 * 60;
        std::wstring iso;
        std::string err;
        bool shift_ok = bulk_date_apply(L"2027-01-04T12:34:37Z", sh, iso, err) && iso == L"2027-01-04T13:04:37Z";
        sh.shift_seconds = -2 * 3600;
        std::wstring iso2;
        bool shift2 = bulk_date_apply(L"2027-01-04T12:34:37Z", sh, iso2, err) && iso2 == L"2027-01-04T10:34:37Z";
        sh.shift_seconds = 86400;
        std::wstring iso3;
        bool shift3 = bulk_date_apply(L"2027-01-04T12:34:37Z", sh, iso3, err) && iso3 == L"2027-01-05T12:34:37Z";
        BulkDateSpec setsp;
        setsp.mode = BulkDateSpec::SetLocal;
        setsp.set_local = L"2027-01-04 13:05";
        std::wstring iso4, exp_set;
        normalize_local_datetime_input(L"2027-01-04 13:05", exp_set, err);
        bool set_ok = bulk_date_apply(L"2027-01-04T12:34:37Z", setsp, iso4, err) && iso4 == exp_set &&
                      iso4 != L"2027-01-04T12:34:37Z";
        int64_t secs = 0;
        std::wstring serr;
        bool parse_ok = parse_bulk_shift_spec(L"+30m", secs, serr) && secs == 1800 &&
                        parse_bulk_shift_spec(L"-2h", secs, serr) && secs == -7200 &&
                        parse_bulk_shift_spec(L"1d 2h", secs, serr) && secs == 93600 &&
                        parse_bulk_shift_spec(L"+1.5h", secs, serr) && secs == 5400 &&
                        !parse_bulk_shift_spec(L"abc", secs, serr) && !parse_bulk_shift_spec(L"30", secs, serr);
        auto mk_e = [](const wchar_t* key, const char* mid, const wchar_t* name, const wchar_t* happened) {
            ReplayEntry e;
            e.file.name = key;
            e.meta.match_id = mid;
            e.meta.display_name = name;
            e.meta.happened_at = happened;
            return e;
        };
        auto d1 = mk_e(L"a\\replay.prp", "aaa", L"Alpha", L"2027-01-04T12:34:37Z");
        std::vector<ReplayEntry> des = {d1};
        BulkDateSpec pvspec;
        pvspec.mode = BulkDateSpec::ShiftSeconds;
        pvspec.shift_seconds = 3600;
        auto dpv = preview_bulk_date(des, {L"a\\replay.prp"}, pvspec);
        bool dpv_ok = dpv.size() == 1 && dpv[0].ok && dpv[0].new_iso == L"2027-01-04T13:34:37Z";
        check("v150 batch date: ShiftSeconds preserves exact seconds/timezone (minute/hour/day), SetLocal normalizes; shift parser",
              shift_ok && shift2 && shift3 && set_ok && parse_ok && dpv_ok);
    }

    // ---- v1.5: library_view metadata search/filter counts/multi-selection/split -----
    {
        auto mk_item = [](const wchar_t* key, const wchar_t* name, bool live, bool imported, bool partial, bool expired,
                          bool has_map, long long map, const wchar_t* map_name, long long mode, const wchar_t* mode_name) {
            LibraryViewItem it;
            it.key = key;
            it.display_name = name;
            it.match_id = "aaaa111122223333-bbbb444455556666";
            it.live = live;
            it.imported = imported;
            it.partial = partial;
            it.expired = expired;
            it.has_map = has_map;
            it.map = map;
            it.map_name = map_name;
            it.has_mode = has_map;
            it.mode = mode;
            it.mode_name = mode_name;
            return it;
        };
        LibraryViewItem a = mk_item(L"a\\replay.prp", L"Ranked Night", true, true, false, false, true, 91,
                                    L"Temple of Anubis", 20, L"Assault");
        a.user_tags = {"clutch", "ranked"};
        a.notes = "review this scrim later";
        a.collection = "Season 2";
        a.rating = 5;
        LibraryViewItem b = mk_item(L"b\\replay.prp", L"Practice Warmup", false, true, false, false, true, 0x688,
                                    L"Practice Range", 24, L"Practice Range");
        b.notes = "warmup";
        b.collection = "Practice";
        LibraryViewItem c = mk_item(L"c\\replay.prp", L"Old Clip", false, true, true, true, false, 0, L"", 0, L"");
        std::vector<LibraryViewItem> items = {a, b, c};
        auto search = [&](const wchar_t* q) {
            LibraryViewState st;
            st.search = q;
            return library_view_apply(items, st);
        };
        bool search_ok = search(L"anubis") == std::vector<size_t>({0}) &&
                         search(L"ASSAULT 91") == std::vector<size_t>({0}) &&
                         search(L"clutch") == std::vector<size_t>({0}) &&
                         search(L"season 2") == std::vector<size_t>({0}) &&
                         search(L"review") == std::vector<size_t>({0}) &&
                         search(L"5star") == std::vector<size_t>({0}) &&
                         search(L"practice") == std::vector<size_t>({1}) &&
                         search(L"nothing-here").empty();
        auto counts_all = library_filter_counts(items, L"");
        auto counts_pr = library_filter_counts(items, L"practice");
        bool counts_ok = counts_all.size() == 6 && counts_all[0] == 3 && counts_all[1] == 1 && counts_all[2] == 3 &&
                         counts_all[3] == 1 && counts_all[4] == 1 && counts_all[5] == 1 && counts_pr[0] == 1 &&
                         counts_pr[1] == 0 && counts_pr[2] == 1 && counts_pr[3] == 0;
        check("v150 library_view: search covers name/match/map+mode names/numeric ids/tags/notes/collection/rating; filter counts",
              search_ok && counts_ok);

        LibrarySelectionState sel;
        std::wstring anchor;
        std::vector<std::wstring> vis = {L"a\\replay.prp", L"b\\replay.prp", L"c\\replay.prp"};
        library_selection_click(sel, vis[0], vis, false, false, anchor);
        library_selection_click(sel, vis[1], vis, true, false, anchor);
        bool ctrl_ok = sel.count() == 2 && sel.is_selected(vis[0]) && sel.is_selected(vis[1]) && anchor == vis[1];
        library_selection_click(sel, vis[2], vis, false, true, anchor);
        bool shift_ok = sel.count() == 2 && sel.is_selected(vis[1]) && sel.is_selected(vis[2]) &&
                        !sel.is_selected(vis[0]) && sel.selected_key == vis[2];
        LibrarySelectionState sel2;
        std::vector<std::wstring> visible_filtered = {L"a\\replay.prp", L"c\\replay.prp"};
        library_selection_select_all_visible(sel2, visible_filtered);
        bool all_vis_ok = sel2.count() == 2 && sel2.is_selected(vis[0]) && sel2.is_selected(vis[2]) &&
                          !sel2.is_selected(vis[1]);
        // Selection keys survive filtering (prune only removes deleted keys).
        sel2.prune(vis);
        bool persist_ok = sel2.count() == 2;
        double r1 = clamp_library_split_ratio(0.9, 676.0);
        double l1 = library_split_left_width(676.0, 0.46);
        double l2 = library_split_left_width(636.0, 0.9);
        bool split_ok = r1 <= 0.75 && l1 > 220 && l1 < 676 - 10 - 240 && l2 <= 636 - 10 - 240 && l2 >= 220;
        check("v150 library_view: Ctrl/Shift multi-select over filtered view, select-all visible, retained across filter, splitter clamp",
              ctrl_ok && shift_ok && all_vis_ok && persist_ok && split_ok);
    }

    // ---- v1.5: staged import preflight/duplicates/name edit/recursive --------------
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v150_stage_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring lib = join_path(troot, L"lib");
        ensure_dir(lib);
        Config cfg;
        cfg.export_dir = lib;
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        auto put32 = [](std::string& s, size_t off, uint32_t v) {
            for (int i = 0; i < 4; ++i) s[off + (size_t)i] = (char)((v >> (8 * i)) & 0xFF);
        };
        (void)put32;
        const uint64_t A0 = 0x1111111122222222ull, A1 = 0x3333333344444444ull;
        const uint64_t B0 = 0x5555555566666666ull, B1 = 0x7777777788888888ull;
        const uint64_t C0 = 0x99999999aaaaaaa1ull, C1 = 0xbbbbbbbbccccccc2ull;
        const uint64_t E0 = 0xddddddddeeeeeee3ull, E1 = 0xffffffff00000004ull;
        std::string reelA = make_test_reel(A0, A1);
        std::string reelB = make_test_reel(B0, B1);
        std::string reelC = make_test_reel(C0, C1);
        std::string reelE = make_test_reel(E0, E1);
        std::string reelConflict = reelA;
        float step = 2.75f;
        memcpy(&reelConflict[kPrpHeaderSize + 16], &step, 4);
        std::wstring srcA = join_path(troot, L"a.prp");
        write_str(srcA, reelA);
        AddDemoResult ra = add_demo_to_library(lib, srcA, AddDemoOptions{}, troot, cfg);
        std::wstring copyA = join_path(troot, L"a_copy.prp");
        write_str(copyA, reelA);
        std::wstring srcB = join_path(troot, L"b.prp");
        write_str(srcB, reelB);
        std::wstring srcB2 = join_path(troot, L"b_copy.prp");
        write_str(srcB2, reelB);
        std::wstring srcD = join_path(troot, L"conflict.prp");
        write_str(srcD, reelConflict);
        std::wstring badFile = join_path(troot, L"bad.prp");
        write_str(badFile, "not a replay");
        std::wstring partialFile = join_path(troot, L"x.partial.prp");
        write_str(partialFile, reelB);
        std::wstring recRoot = join_path(troot, L"Batch");
        std::wstring cDir = join_path(recRoot, L"Event C");
        std::wstring eDir = join_path(join_path(recRoot, L"Nested"), L"Event E");
        ensure_dir(cDir);
        ensure_dir(eDir);
        write_str(join_path(cDir, L"replay.prp"), reelC);
        write_str(join_path(cDir, L"meta.json"),
                  "{\"version\":1,\"match_id\":\"99999999aaaaaaa1-bbbbbbbbccccccc2\",\"name\":\"Event C Custom\","
                  "\"happened_at\":\"2027-02-03T04:05:06Z\",\"source\":\"manual\",\"custom_keep\":\"yes\"}");
        write_str(join_path(eDir, L"replay.prp"), reelE);
        write_str(join_path(eDir, L"meta.json"),
                  "{\"version\":1,\"match_id\":\"ddddddddeeeeeee3-ffffffff00000004\",\"name\":\"Event E\","
                  "\"happened_at\":\"2027-02-04T05:06:07Z\",\"source\":\"manual\"}");
        StageImportResult st = stage_import_paths(lib, {copyA, srcB, srcD, badFile, partialFile, recRoot}, true);
        auto find_row = [&](const std::wstring& path) -> const StagedImportRow* {
            for (const auto& r : st.rows)
                if (iequals_w(r.source_path, path)) return &r;
            return nullptr;
        };
        const StagedImportRow* rA = find_row(copyA);
        const StagedImportRow* rB = find_row(srcB);
        const StagedImportRow* rD = find_row(srcD);
        const StagedImportRow* rBad = find_row(badFile);
        const StagedImportRow* rPart = find_row(partialFile);
        const StagedImportRow* rC = find_row(cDir);
        const StagedImportRow* rE = find_row(eDir);
        bool preflight_ok = st.rows.size() == 7 && rA && rA->status == "identical" && !rA->include && !rA->blocked &&
                            rA->identical && rB && rB->status == "ready" && rB->include && rB->has_map &&
                            rB->map_name == L"Temple of Anubis" && rD && rD->status == "conflict" && rD->blocked &&
                            !rD->include && rBad && rBad->status == "invalid" && rBad->blocked && rPart &&
                            rPart->status == "partial" && rPart->blocked && rC && rC->status == "ready" &&
                            rC->proposed_name == L"Event C Custom" &&
                            rC->proposed_date == local_display_from_iso(L"2027-02-03T04:05:06Z") && rE &&
                            rE->status == "ready" && rE->proposed_name == L"Event E" &&
                            dir_exists(replay_demo_folder(lib, "1111111122222222-3333333344444444"));
        check("v150 staged import: recursive scan, identical/conflict/invalid/partial preflight, meta name/date/duration/map; library untouched",
              ra.ok && preflight_ok, fmt("rows=%zu", st.rows.size()));

        // Within-batch duplicate -> remove first -> restage ready.
        StageImportResult sb = stage_import_paths(lib, {srcB, srcB2}, false);
        bool batch_dup = sb.rows.size() == 2 && sb.rows[0].status == "ready" && sb.rows[1].status == "duplicate-batch" &&
                         !sb.rows[1].include && !sb.rows[1].blocked;
        if (sb.rows.size() == 2) {
            sb.rows.erase(sb.rows.begin());
            restage_import_rows(lib, sb.rows);
        }
        bool restaged = sb.rows.size() == 1 && sb.rows[0].status == "ready" && sb.rows[0].include;
        // Name/date edit validation + source never modified.
        std::wstring err;
        StagedImportRow editRow = sb.rows.empty() ? StagedImportRow{} : sb.rows[0];
        bool edit_ok = staged_import_row_edit(editRow, L"  Corrected Name  ", L"2027-03-04 05:06", err) &&
                       editRow.proposed_name == L"Corrected Name" && editRow.proposed_date == L"2027-03-04 05:06" &&
                       editRow.date_override();
        bool bad_name_rejected = !staged_import_row_edit(editRow, L"   ", L"2027-03-04 05:06", err) &&
                                 editRow.proposed_name == L"Corrected Name";
        bool bad_date_rejected = !staged_import_row_edit(editRow, L"Corrected Name", L"not-a-date", err) &&
                                 editRow.proposed_date == L"2027-03-04 05:06";
        std::string beforeB;
        read_file(srcB, beforeB);
        AddDemoOptions ao;
        ao.name = editRow.proposed_name;
        if (editRow.date_override()) ao.date = editRow.proposed_date;
        AddDemoResult commit = add_demo_to_library(lib, editRow.source_path, ao, troot, cfg);
        std::string afterB;
        read_file(srcB, afterB);
        ReplayEntry committed;
        bool have_committed = false;
        for (const auto& e : list_replay_entries(lib, false))
            if (lower_s(e.meta.match_id) == "5555555566666666-7777777788888888") {
                committed = e;
                have_committed = true;
            }
        std::wstring exp_iso;
        std::string derr_check;
        normalize_local_datetime_input(L"2027-03-04 05:06", exp_iso, derr_check);
        bool commit_ok = commit.ok && have_committed && committed.meta.display_name == L"Corrected Name" &&
                         committed.meta.happened_at == exp_iso && beforeB == afterB;
        check("v150 staged import: within-batch duplicate removed/restaged, name/date edit validation, commit name/date override, source untouched",
              batch_dup && restaged && edit_ok && bad_name_rejected && bad_date_rejected && commit_ok,
              wide_to_utf8(err));
        remove_tree(troot);
        check("v150 staged import: temp dir cleaned", !dir_exists(troot), wide_to_utf8(troot));
    }

    // ---- v1.5: LauncherJobQueue progress/cancel/retry/per-item/payload ------------
    {
        LauncherJobQueue q;
        auto payload = std::make_shared<int>(0);
        std::vector<int> attempts(3, 0);
        std::atomic<bool> gate{false};
        std::atomic<int> started{0};
        LauncherJobSpec spec;
        spec.kind = "selftest-job";
        spec.label = L"Selftest job";
        spec.payload = payload;
        spec.retryable = true;
        for (int i = 0; i < 3; ++i) spec.items.push_back({std::to_string(i), L"Item " + std::to_wstring(i)});
        spec.run_item = [&](LauncherJobContext& ctx, const LauncherJobItem& item) {
            int idx = item.id[0] - '0';
            attempts[(size_t)idx]++;
            ctx.set_progress(L"Working", idx, 3);
            if (idx == 0 && attempts[0] == 1) {
                started.store(1);
                while (!gate.load() && !ctx.cancelled()) Sleep(1);
            }
            JobItemOutcome o;
            o.id = item.id;
            o.label = item.label;
            if (idx == 1 && attempts[1] == 1) {
                o.ok = false;
                o.message = L"transient failure";
            } else {
                o.ok = true;
                o.message = L"ok";
            }
            (*payload)++;
            return o;
        };
        uint64_t jid = q.submit(spec);
        for (int i = 0; i < 5000 && started.load() == 0; ++i) Sleep(1);
        bool busy_ok = q.busy() && q.pending() == 1;
        JobProgressInfo prog = q.progress();
        bool prog_ok = prog.determinate && prog.total == 3 && prog.current == 0 && prog.text == L"Working";
        gate.store(true);
        q.wait_idle();
        auto notes = q.drain_completions();
        bool note_ok = notes.size() == 1 && notes[0].job_id == jid && notes[0].kind == "selftest-job" &&
                       !notes[0].ok && notes[0].items.size() == 3 && notes[0].items[0].ok &&
                       !notes[0].items[1].ok && notes[0].items[1].message == L"transient failure" &&
                       notes[0].items[2].ok && *payload == 3;
        // Retry failed items: only item 1 should run again and succeed.
        uint64_t rid = 0;
        bool retry_submitted = q.retry_last_failed(&rid);
        q.wait_idle();
        auto rnotes = q.drain_completions();
        bool retry_ok = retry_submitted && rnotes.size() == 1 && rnotes[0].ok && rnotes[0].items.size() == 1 &&
                        rnotes[0].items[0].id == "1" && rnotes[0].items[0].ok && attempts[0] == 1 &&
                        attempts[1] == 2 && attempts[2] == 1 && *payload == 4 && !q.has_retryable_failure();
        check("v150 jobs: itemized progress determinate, per-item outcomes, payload, retry only failed items succeeds",
              busy_ok && prog_ok && note_ok && retry_ok,
              fmt("busy=%d prog=%d,%d/%d notes=%zu attempts=%d,%d,%d", (int)busy_ok, (int)prog.determinate, prog.current,
                  prog.total, notes.size(), attempts[0], attempts[1], attempts[2]));

        LauncherJobQueue q2;
        std::atomic<int> calls{0};
        std::atomic<bool> cstarted{false};
        LauncherJobSpec cs;
        cs.kind = "cancel-job";
        cs.label = L"Cancel test";
        for (int i = 0; i < 4; ++i) cs.items.push_back({std::to_string(i), L"Item " + std::to_wstring(i)});
        cs.run_item = [&](LauncherJobContext& ctx, const LauncherJobItem& item) {
            calls++;
            cstarted.store(true);
            while (!ctx.cancelled()) Sleep(1);
            JobItemOutcome o;
            o.id = item.id;
            o.label = item.label;
            o.ok = false;
            o.cancelled = true;
            o.message = L"cancelled";
            return o;
        };
        q2.submit(cs);
        for (int i = 0; i < 5000 && !cstarted.load(); ++i) Sleep(1);
        q2.request_cancel();
        q2.wait_idle();
        auto cn = q2.drain_completions();
        bool cancel_ok = cn.size() == 1 && cn[0].cancelled && !cn[0].ok && cn[0].items.size() == 4 &&
                         calls.load() == 1 && cn[0].items[0].cancelled && cn[0].items[3].cancelled;

        LauncherJobQueue q3;
        LauncherJobSpec ts;
        ts.kind = "task-job";
        ts.label = L"Custom task";
        auto tpayload = std::make_shared<int>(42);
        ts.payload = tpayload;
        ts.task = [](LauncherJobContext& ctx) {
            ctx.set_progress(L"Indeterminate step");
            ctx.set_summary(L"custom summary");
        };
        q3.submit(ts);
        q3.wait_idle();
        auto tn = q3.drain_completions();
        bool task_ok = tn.size() == 1 && tn[0].ok && tn[0].summary == L"custom summary" &&
                       tn[0].payload == tpayload;
        LauncherJobSpec es;
        es.kind = "throw-job";
        es.label = L"Throw";
        es.task = [](LauncherJobContext&) { throw std::runtime_error("queue boom"); };
        q3.submit(es);
        q3.wait_idle();
        auto en = q3.drain_completions();
        bool throw_ok = en.size() == 1 && !en[0].ok && en[0].error == "queue boom";
        check("v150 jobs: cancellation marks remaining items cancelled without running them; custom task summary/payload; exception captured",
              cancel_ok && task_ok && throw_ok,
              fmt("cancel=%d calls=%d task=%d throw=%d", (int)cancel_ok, calls.load(), (int)task_ok, (int)throw_ok));

        // Pending retry survives automatic housekeeping follow-ups (post-job refresh/sync,
        // staging preflight) so Retry Failed stays available; a new user job or retry
        // success clears/replaces it.
        LauncherJobQueue q4;
        std::vector<int> q4_attempts(2, 0);
        LauncherJobSpec failImport;
        failImport.kind = "import";
        failImport.label = L"Import";
        failImport.retryable = true;
        failImport.items.push_back({"a", L"A"});
        failImport.items.push_back({"b", L"B"});
        failImport.run_item = [&](LauncherJobContext&, const LauncherJobItem& item) {
            int idx = item.id == "a" ? 0 : 1;
            q4_attempts[(size_t)idx]++;
            JobItemOutcome o;
            o.id = item.id;
            o.label = item.label;
            o.ok = !(idx == 1 && q4_attempts[1] == 1);
            return o;
        };
        q4.submit(failImport);
        q4.wait_idle();
        q4.drain_completions();
        bool pending_after_import = q4.has_retryable_failure();
        LauncherJobSpec autoRefresh;
        autoRefresh.kind = "refresh";
        autoRefresh.label = L"Auto refresh";
        autoRefresh.retryable = true;
        autoRefresh.keep_retry_state = true;
        autoRefresh.task = [](LauncherJobContext&) {};
        q4.submit(autoRefresh);
        q4.wait_idle();
        q4.drain_completions();
        bool pending_after_refresh = q4.has_retryable_failure();
        LauncherJobSpec autoSync = autoRefresh;
        autoSync.kind = "sync";
        autoSync.label = L"Auto sync";
        q4.submit(autoSync);
        q4.wait_idle();
        q4.drain_completions();
        bool pending_after_sync = q4.has_retryable_failure();
        LauncherJobSpec stage;
        stage.kind = "stage-import";
        stage.label = L"Stage";
        stage.retryable = false;
        stage.keep_retry_state = true;
        stage.task = [](LauncherJobContext&) {};
        q4.submit(stage);
        q4.wait_idle();
        q4.drain_completions();
        bool pending_after_stage = q4.has_retryable_failure();
        uint64_t q4_retry = 0;
        bool q4_retry_submit = q4.retry_last_failed(&q4_retry);
        q4.wait_idle();
        auto q4r = q4.drain_completions();
        bool retry_only_b = q4_retry_submit && q4r.size() == 1 && q4r[0].items.size() == 1 &&
                            q4r[0].items[0].id == "b" && q4r[0].ok && q4_attempts[0] == 1 &&
                            q4_attempts[1] == 2 && !q4.has_retryable_failure();
        // A new user-initiated job (retryable=false is irrelevant here; success) clears pending retry.
        LauncherJobSpec failAgain = failImport;
        q4_attempts[1] = 0;  // fail once more (first attempt on new submission)
        q4.submit(failAgain);
        q4.wait_idle();
        q4.drain_completions();
        bool pending_again = q4.has_retryable_failure();
        LauncherJobSpec userExport;
        userExport.kind = "export";
        userExport.label = L"Export";
        userExport.retryable = true;
        userExport.task = [](LauncherJobContext&) {};
        q4.submit(userExport);
        q4.wait_idle();
        q4.drain_completions();
        bool cleared_by_user_job = !q4.has_retryable_failure();
        check("v150 jobs: retryable failure survives automatic refresh/sync/stage follow-ups; retry runs only failed item; new user job clears",
              pending_after_import && pending_after_refresh && pending_after_sync && pending_after_stage &&
                  retry_only_b && pending_again && cleared_by_user_job,
              fmt("p=%d/%d/%d/%d retry=%d again=%d clear=%d", (int)pending_after_import, (int)pending_after_refresh,
                  (int)pending_after_sync, (int)pending_after_stage, (int)retry_only_b, (int)pending_again,
                  (int)cleared_by_user_job));
    }

    // ---- v1.5: UndoStack metadata undo/redo + conflict refusal --------------------
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v150_undo_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        ensure_dir(troot);
        std::wstring f1 = join_path(troot, L"meta1.json"), f2 = join_path(troot, L"meta2.json");
        auto write_str = [](const std::wstring& p, const std::string& s) {
            std::string e;
            return write_file_atomic(p, s.data(), s.size(), &e);
        };
        write_str(f1, "{\"v\":\"after1\"}");
        write_str(f2, "{\"v\":\"after2\"}");
        UndoRecord rec;
        rec.label = L"Rename 2 replays";
        rec.files.push_back({f1, "{\"v\":\"before1\"}", "{\"v\":\"after1\"}"});
        rec.files.push_back({f2, "{\"v\":\"before2\"}", "{\"v\":\"after2\"}"});
        UndoStack st(2);
        st.push(rec);
        std::wstring label, uerr;
        bool undo_ok = st.undo(&label, &uerr) && label == L"Rename 2 replays";
        std::string v1, v2;
        read_file(f1, v1);
        read_file(f2, v2);
        undo_ok = undo_ok && v1 == "{\"v\":\"before1\"}" && v2 == "{\"v\":\"before2\"}" && st.can_redo() &&
                  !st.can_undo() && st.redo_label() == L"Rename 2 replays";
        bool redo_ok = st.redo(&label, &uerr);
        read_file(f1, v1);
        read_file(f2, v2);
        redo_ok = redo_ok && v1 == "{\"v\":\"after1\"}" && v2 == "{\"v\":\"after2\"}" && st.can_undo() &&
                  !st.can_redo();
        // External change conflict: undo refuses, writes nothing, stack intact.
        write_str(f2, "{\"v\":\"external\"}");
        std::wstring cerr;
        bool conflict_refused = !st.undo(nullptr, &cerr) && !cerr.empty() && st.can_undo();
        read_file(f1, v1);
        read_file(f2, v2);
        bool untouched = v1 == "{\"v\":\"after1\"}" && v2 == "{\"v\":\"external\"}";
        // capacity keeps newest
        UndoRecord r1, r2, r3;
        r1.label = L"one";
        r2.label = L"two";
        r3.label = L"three";
        r1.files.push_back({f1, "a", "b"});
        r2.files.push_back({f1, "a", "b"});
        r3.files.push_back({f1, "a", "b"});
        st.push(r1);
        st.push(r2);
        st.push(r3);
        bool cap_ok = st.undo_size() == 2 && st.undo_label() == L"three";
        check("v150 undo/redo: restores before/after meta bytes atomically, external-change conflict refused, capacity",
              undo_ok && redo_ok && conflict_refused && untouched && cap_ok,
              wide_to_utf8(cerr));
        remove_tree(troot);
    }

    // ---- v1.5: preferences search/filter/sort/splitter/metadata line/dirs ---------
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v150_pref_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring home = join_path(troot, L"home");
        ensure_dir(home);
        Config cfg;
        UiPrefs ui;
        PreferencesInfo info;
        std::string err;
        bool ok = load_preferences(home, cfg, ui, info, err, nullptr);
        bool defaults_ok = ok && ui.library_search.empty() && ui.library_split_ratio == 0.46 &&
                           ui.library_metadata_line == true && ui.last_export_dir.empty() && ui.last_import_dir.empty();
        // Old schema-2 config without new ui keys still loads defaults.
        std::wstring cfgp = runtime_paths(home).config_path;
        JValue doc;
        {
            std::string raw;
            read_file(cfgp, raw);
            std::string perr;
            json_parse(raw, doc, perr);
            if (JValue* u = doc.get("ui")) {
                for (auto it = u->obj.begin(); it != u->obj.end();) {
                    if (it->first == "library_search" || it->first == "library_split_ratio" ||
                        it->first == "library_metadata_line" || it->first == "last_export_dir" ||
                        it->first == "last_import_dir")
                        it = u->obj.erase(it);
                    else
                        ++it;
                }
            }
            std::string out = json_dump(doc, 1) + "\n";
            std::string e;
            write_file_atomic(cfgp, out.data(), out.size(), &e);
        }
        Config cfg2;
        UiPrefs ui2;
        PreferencesInfo info2;
        bool ok2 = load_preferences(home, cfg2, ui2, info2, err, nullptr);
        bool old_ok = ok2 && ui2.library_search.empty() && ui2.library_split_ratio == 0.46 &&
                      ui2.library_metadata_line == true;
        // Persist new prefs + clamp invalid splitter ratio.
        Config c3 = cfg2;
        UiPrefs u3;
        u3.library_search = L"anubis clutch";
        u3.library_filter = "live_imported";
        u3.library_sort = "name_asc";
        u3.library_split_ratio = 5.0;  // out of range -> clamp to <=0.75 on save
        u3.library_metadata_line = false;
        u3.last_export_dir = join_path(troot, L"exports");
        u3.last_import_dir = join_path(troot, L"imports");
        bool saved = save_preferences(home, c3, u3, err);
        Config cfg3;
        UiPrefs ui3;
        PreferencesInfo info3;
        bool ok3 = load_preferences(home, cfg3, ui3, info3, err, nullptr);
        bool persisted = saved && ok3 && ui3.library_search == L"anubis clutch" && ui3.library_filter == "live_imported" &&
                         ui3.library_sort == "name_asc" && ui3.library_split_ratio <= 0.75 &&
                         ui3.library_split_ratio >= 0.20 && ui3.library_metadata_line == false &&
                         ui3.last_export_dir == join_path(troot, L"exports") &&
                         ui3.last_import_dir == join_path(troot, L"imports");
        JValue doc3;
        {
            std::string raw, perr;
            read_file(cfgp, raw);
            json_parse(raw, doc3, perr);
        }
        bool keys_ok = doc3.type == JValue::Object && doc3.get("ui") && doc3.get("ui")->get("library_search") &&
                       doc3.get("ui")->get("library_split_ratio") && doc3.get("ui")->get("library_metadata_line") &&
                       doc3.get("ui")->get("last_export_dir") && doc3.get("ui")->get("last_import_dir");
        check("v150 prefs: search/filter/sort/splitter ratio/metadata line/export+import dirs persist; old config defaults; invalid ratio clamped",
              defaults_ok && old_ok && persisted && keys_ok);
        remove_tree(troot);
    }

    // ---- v1.5: shortcut mapping respects text-field focus + modal traps -----------
    {
        bool shortcuts_ok =
            resolve_launcher_shortcut(true, false, 'F', false, false, true) == LauncherShortcut::FocusSearch &&
            resolve_launcher_shortcut(true, false, 'A', false, false, true) == LauncherShortcut::SelectAllVisible &&
            resolve_launcher_shortcut(true, false, 'Z', false, false, true) == LauncherShortcut::Undo &&
            resolve_launcher_shortcut(true, true, 'Z', false, false, true) == LauncherShortcut::Redo &&
            resolve_launcher_shortcut(true, false, 'Y', false, false, true) == LauncherShortcut::Redo &&
            resolve_launcher_shortcut(false, false, VK_F2, false, false, true) == LauncherShortcut::RenameSelected &&
            resolve_launcher_shortcut(false, false, VK_DELETE, false, false, true) == LauncherShortcut::DeleteRequest &&
            resolve_launcher_shortcut(false, false, VK_F5, false, false, false) == LauncherShortcut::RefreshLibrary &&
            resolve_launcher_shortcut(false, false, VK_ESCAPE, false, false, true) == LauncherShortcut::Escape &&
            resolve_launcher_shortcut(false, false, VK_DOWN, false, false, true) == LauncherShortcut::MoveDown &&
            resolve_launcher_shortcut(false, false, VK_HOME, false, false, true) == LauncherShortcut::MoveHome &&
            resolve_launcher_shortcut(false, false, VK_NEXT, false, false, true) == LauncherShortcut::MovePageDown;
        bool guards_ok =
            resolve_launcher_shortcut(true, false, 'A', true, false, true) == LauncherShortcut::None &&
            resolve_launcher_shortcut(true, false, 'Z', true, false, true) == LauncherShortcut::None &&
            resolve_launcher_shortcut(false, false, VK_DELETE, true, false, true) == LauncherShortcut::None &&
            resolve_launcher_shortcut(true, false, 'F', false, true, true) == LauncherShortcut::None &&
            resolve_launcher_shortcut(false, false, VK_F2, false, true, true) == LauncherShortcut::None &&
            resolve_launcher_shortcut(true, false, 'A', false, false, false) == LauncherShortcut::None &&
            resolve_launcher_shortcut(true, false, 'F', false, false, false) == LauncherShortcut::None &&
            resolve_launcher_shortcut(false, false, VK_F5, true, false, true) == LauncherShortcut::None;
        check("v150 shortcuts: Ctrl+F/Ctrl+A/Ctrl+Z/Ctrl+Y/F2/Delete/F5/Esc/nav map correctly; disabled during text-field focus or modal",
              shortcuts_ok && guards_ok);
    }

    // ---- v1.5: creator metadata roundtrip + export bundle + unknown preservation ----
    {
        std::wstring troot = join_path(temp_dir(), L"iris_selftest_v150_meta_" +
                                                       std::to_wstring((unsigned long)GetCurrentProcessId()));
        remove_tree(troot);
        std::wstring lib = join_path(troot, L"lib");
        ensure_dir(lib);
        Config cfg;
        cfg.export_dir = lib;
        const uint64_t M0 = 0x0a0a0a0a0b0b0b0bull, M1 = 0x0c0c0c0c0d0d0d0dull;
        std::string reel = make_test_reel(M0, M1);
        std::wstring src = join_path(troot, L"m.prp");
        {
            std::string e;
            write_file_atomic(src, reel.data(), reel.size(), &e);
        }
        AddDemoResult ra = add_demo_to_library(lib, src, AddDemoOptions{}, troot, cfg);
        ExportFile ef;
        std::string ee;
        bool got = ra.ok && export_from_rel_path(lib, ra.library_rel, ef, &ee);
        ReplayMeta m;
        std::string err;
        bool loaded = got && load_replay_meta(lib, ef, m, false, &err);
        if (loaded) {
            m.user_tags = {"ranked", "clutch"};
            m.notes = "line one\nline two";
            m.rating = 4;
            m.collection = "Season 2";
            if (m.raw_json.type != JValue::Object) m.raw_json = JValue::make_object();
            m.raw_json.set("custom_unknown_field", JValue::string("keep me"));
            m.updated_utc = now_iso();
        }
        bool saved = loaded && save_replay_meta(m, &err);
        ReplayMeta m2;
        std::string lerr;
        bool reloaded = saved && load_replay_meta(lib, ef, m2, false, &lerr);
        JValue rawj;
        std::string rawperr;
        json_parse(m2.raw_json.type == JValue::Object ? json_dump(m2.raw_json, 1) : std::string("{}"), rawj, rawperr);
        bool roundtrip_ok = reloaded && m2.user_tags.size() == 2 && m2.user_tags[0] == "ranked" &&
                            m2.user_tags[1] == "clutch" && m2.notes == "line one\nline two" && m2.rating == 4 &&
                            m2.collection == "Season 2" && m2.raw_json.get("custom_unknown_field") &&
                            m2.raw_json.get("custom_unknown_field")->s == "keep me" &&
                            m2.display_name == m.display_name && m2.happened_at == m.happened_at;
        std::wstring dest = join_path(troot, L"bundles");
        ExportBundleResult br = export_replay_bundle(lib, ef, dest);
        JValue bmeta;
        std::string braw, bperr;
        bool bundle_ok = false;
        if (br.ok && read_file(br.meta_path, braw) && json_parse(braw, bmeta, bperr) && bmeta.type == JValue::Object) {
            const JValue* tags = bmeta.get("user_tags");
            bundle_ok = tags && tags->type == JValue::Array && tags->arr.size() == 2 && tags->arr[0].s == "ranked" &&
                        tags->arr[1].s == "clutch" && bmeta.get("notes") && bmeta.get("notes")->s == "line one\nline two" &&
                        bmeta.get("rating") && bmeta.get("rating")->i64_or(0) == 4 && bmeta.get("collection") &&
                        bmeta.get("collection")->s == "Season 2" && bmeta.get("custom_unknown_field") &&
                        bmeta.get("custom_unknown_field")->s == "keep me" && bmeta.get("name") &&
                        bmeta.get("name")->s == wide_to_utf8(m.display_name) &&
                        bmeta.get("happened_at") && bmeta.get("happened_at")->s == wide_to_utf8(m.happened_at);
        }
        // Legacy meta without the optional fields loads defaults and stays clean.
        ReplayMeta oldm;
        oldm.match_id = "0a0a0a0a0b0b0b0b-0c0c0c0c0d0d0d0d";
        oldm.display_name = L"Old";
        oldm.happened_at = L"2027-01-01T00:00:00Z";
        oldm.raw_json = JValue::make_object();
        std::wstring oldp = join_path(troot, L"oldmeta.json");
        oldm.meta_path = oldp;
        bool old_saved = save_replay_meta(oldm, &err);
        JValue oldj;
        std::string rawold, operr;
        bool old_clean = old_saved && read_file(oldp, rawold) && json_parse(rawold, oldj, operr) &&
                         !oldj.get("user_tags") && !oldj.get("notes") && !oldj.get("rating") &&
                         !oldj.get("collection");
        check("v150 metadata roundtrip: user_tags/notes(multiline)/rating/collection + unknown field preserved through save, reload and export bundle",
              ra.ok && got && saved && roundtrip_ok && br.ok && bundle_ok && old_clean,
              br.error.empty() ? m2.notes : br.error);
        remove_tree(troot);
    }

    size_t passed = 0;
    for (const auto& c : checks)
        if (c.ok) ++passed;
    bool all = !checks.empty() && passed == checks.size();
    cli_out_utf8(fmt("SELFTEST %s (%zu/%zu checks)\n", all ? "PASS" : "FAIL", passed, checks.size()));
    return all ? 0 : 1;
}

}  // namespace ct
