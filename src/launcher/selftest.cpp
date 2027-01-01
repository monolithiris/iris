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
#include <string>
#include <thread>
#include <vector>

#include "capture.h"
#include "http.h"
#include "json.h"
#include "library.h"
#include "live.h"
#include "prp.h"
#include "replaymeta.h"
#include "selftest.h"
#include "sha256.h"
#include "util.h"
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

}  // namespace

int run_selftest(const std::wstring& fixture_dir) {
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

    size_t passed = 0;
    for (const auto& c : checks)
        if (c.ok) ++passed;
    bool all = !checks.empty() && passed == checks.size();
    cli_out_utf8(fmt("SELFTEST %s (%zu/%zu checks)\n", all ? "PASS" : "FAIL", passed, checks.size()));
    return all ? 0 : 1;
}

}  // namespace ct
