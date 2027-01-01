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
#include <string>
#include <thread>
#include <vector>

#include "capture.h"
#include "http.h"
#include "json.h"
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
            std::wstring partial_path =
                join_path(tdir, utf8_to_wide(std::string(kSelftestMatch) + ".partial.prp"));
            std::wstring complete_path = join_path(tdir, utf8_to_wide(std::string(kSelftestMatch) + ".prp"));
            std::string pbytes;
            check("HTTP capture: <match>.partial.prp written, complete <match>.prp NOT claimed",
                  file_exists(partial_path) && !file_exists(complete_path) && read_file(partial_path, pbytes) &&
                      sha256_hex(pbytes) == kSelftestPrpSha,
                  cr.prp_path);
            std::wstring mdir = join_path(tdir, utf8_to_wide(kSelftestMatch));
            int wire_files = count_files(join_path(mdir, L"wire"), L"*.zst");
            int dec_files = count_files(join_path(mdir, L"decoded"), L"*.bin");
            check("HTTP capture: raw files kept (7 wire/*.zst, 7 decoded/chunkNN.bin, manifest.json)",
                  wire_files == 7 && dec_files == 7 && file_exists(join_path(mdir, L"manifest.json")),
                  fmt("wire=%d decoded=%d", wire_files, dec_files));

            std::wstring scp = join_path(tdir, utf8_to_wide(std::string(kSelftestMatch) + ".manifest.json"));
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
            check("sidecar: capture metadata (decoded 7/18, failed 11, *.partial.prp, sha256, prefix 7)",
                  scok && cap && failed && failed->type == JValue::Object && failed->obj.size() == 11 && ctotal &&
                      ctotal->u64_or(0) == 18 && cdec && cdec->u64_or(0) == 7 && cprefix && cprefix->u64_or(0) == 7 &&
                      pfile && pfile->type == JValue::String && pfile->s == std::string(kSelftestMatch) + ".partial.prp" &&
                      psha && psha->type == JValue::String && psha->s == kSelftestPrpSha,
                  scok && failed ? fmt("failed=%zu", failed->obj.size()) : std::string("bad sidecar"));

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
            std::wstring stale = join_path(t2, utf8_to_wide(synmatch) + L".partial.prp");
            std::string werr;
            write_file_atomic(stale, "stale", 5, &werr);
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
        std::wstring complete_path = join_path(t2, utf8_to_wide(synmatch) + L".prp");
        std::wstring partial_path = join_path(t2, utf8_to_wide(synmatch) + L".partial.prp");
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
            std::wstring scp = join_path(t2, utf8_to_wide(synmatch) + L".manifest.json");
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
        check("complete capture: 2/2 chunks, state=complete, file <match>.prp written",
              s2ok && crc.ok && crc.complete && crc.state == "complete" && crc.decoded_chunks == 2 &&
                  crc.wire_chunks == 2 && crc.downloaded.size() == 2 && have_complete && crc.prp_file == synmatch + ".prp",
              crc.error.empty() ? crc.prp_path : crc.error);
        check("complete capture: stale <match>.partial.prp removed", !file_exists(partial_path));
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
            std::wstring prp = join_path(t3, utf8_to_wide(M1) + L".prp");
            std::wstring sc = join_path(t3, utf8_to_wide(M1) + L".manifest.json");
            std::wstring partial = join_path(t3, utf8_to_wide(M1) + L".partial.prp");
            std::wstring meta1 = join_path(t3, utf8_to_wide(M1) + L".meta.json");
            std::string prp_bytes, sc_raw, psha1, meta_raw;
            bool have1 = read_file(prp, prp_bytes) && sha256_hex(prp_bytes) == r1.prp_sha256;
            bool sc1 = read_file(sc, sc_raw) && sc_raw.find("\"complete\": true") != std::string::npos &&
                       sc_raw.find("\"strict\": true") != std::string::npos;
            bool meta1_ok = read_file(meta1, meta_raw) && meta_raw.find("\"source\": \"http\"") != std::string::npos &&
                            meta_raw.find("\"name\": \"Replay 00000000\"") != std::string::npos &&
                            meta_raw.find("\"map\": 91") != std::string::npos;
            check("strict: complete harvest 2/2 -> <match>.prp + sidecar + meta only, no partial/temp leftovers",
                  sok && r1.ok && r1.complete && r1.decoded_chunks == 2 && r1.total_chunks == 2 && have1 && sc1 && meta1_ok &&
                      !file_exists(partial) && count_files(t3, L"*") == 3 && count_dirs(t3, L".iris-harvest-*") == 0 &&
                      r1.prp_file == M1 + ".prp" && std::fabs(r1.deadline_s - 11.0) < 1e-9,
                  r1.ok ? fmt("size=%zu elapsed=%.2f", r1.prp_size, r1.elapsed_s) : r1.error);
            psha1 = r1.prp_sha256;
            // stale partial + user-edited meta + second run replaces complete export atomically (meta preserved)
            {
                std::string werr;
                write_file_atomic(partial, "stale-partial", 13, &werr);
                ExportFile ef;
                ef.name = utf8_to_wide(M1) + L".prp";
                ef.full_path = prp;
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
            bool meta_kept = read_file(meta1, meta_after) && meta_after.find("\"name\": \"User Named Match\"") != std::string::npos;
            check("strict: re-harvest atomically replaces prior export, removes stale .partial.prp, keeps edited meta",
                  r2.ok && r2.complete && r2.replaced_existing && have2 && meta_kept && !file_exists(partial) &&
                      count_files(t3, L"*") == 3 && count_dirs(t3, L".iris-harvest-*") == 0,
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
                write_file_atomic(join_path(t4, utf8_to_wide(M2) + L".prp"), "garbage-incomplete", 18, &werr);
                write_file_atomic(join_path(t4, utf8_to_wide(M2) + L".manifest.json"), "{\"complete\":false}", 17,
                                  &werr);
                write_file_atomic(join_path(t4, utf8_to_wide(M2) + L".partial.prp"), "stale", 5, &werr);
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
                      count_files(t4, L"*") == 0 && count_dirs(t4, L".iris-harvest-*") == 0,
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
        bool metaA_exists = file_exists(join_path(tmeta, utf8_to_wide(A) + L".meta.json"));
        check("meta: local-store sidecar -> lazy <match>.meta.json (name Replay <id8>, happened_at=start UTC, source, seconds)",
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
        double cmtime = file_mtime_unix(join_path(tmeta, utf8_to_wide(C) + L".prp"));
        check("meta: strict HTTP sidecar defaults (source http, generated-time happened_at, duration, map/mode)",
              eb && eb->meta.has_meta_file && eb->meta.source == "http" && eb->meta.happened_at == L"2026-12-31T16:10:00Z" &&
                  std::fabs(eb->meta.duration_s - 77.28) < 1e-6 && eb->meta.has_map && eb->meta.map == 91 &&
                  eb->meta.has_mode && eb->meta.mode == 20 && eb->meta.display_name == L"Replay 11112222",
              eb ? (wide_to_utf8(eb->meta.happened_at) + " " + eb->meta.source + " " + fmt("%.2f", eb->meta.duration_s))
                 : std::string("missing"));
        check("meta: bare export defaults (Replay <id8>, unknown source, happened_at from file mtime UTC, meta written)",
              ec && ec->meta.has_meta_file && ec->meta.source == "unknown" && ec->meta.display_name == L"Replay aaaabbbb" &&
                  std::fabs((double)ec->meta.happened_epoch - cmtime) <= 3.0 && !ec->meta.happened_at.empty() &&
                  ec->meta.happened_epoch > 0 && file_exists(join_path(tmeta, utf8_to_wide(C) + L".meta.json")),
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
        std::wstring dp = join_path(tmeta, utf8_to_wide(D) + L".prp");
        std::wstring dm = join_path(tmeta, utf8_to_wide(D) + L".manifest.json");
        std::wstring dmeta = join_path(tmeta, utf8_to_wide(D) + L".meta.json");
        std::wstring rawdir = join_path(join_path(tmeta, utf8_to_wide(D)), L"wire");
        ensure_dir(rawdir);
        write_str(dp, "PRPDATA-D");
        write_str(dm, "{\"schema\":1}");
        write_str(join_path(rawdir, L"x.zst"), "raw");
        ExportFile edf;
        edf.name = utf8_to_wide(D) + L".prp";
        edf.full_path = dp;
        edf.size = 9;
        edf.mtime = file_mtime_unix(dp);
        ReplayMeta dmta;
        load_replay_meta(tmeta, edf, dmta, true, nullptr);
        std::string del_err;
        bool del_ok = delete_replay_entry(tmeta, edf, &del_err);
        bool complete_gone = !file_exists(dp) && !file_exists(dm) && !file_exists(dmeta) &&
                             !dir_exists(join_path(tmeta, utf8_to_wide(D)));
        // partial of B
        std::wstring bpart = utf8_to_wide(B) + L".partial.prp";
        write_str(join_path(tmeta, bpart), "PRPDATA-B-PARTIAL");
        ensure_replay_meta(tmeta, bpart);
        std::wstring bpartmeta = join_path(tmeta, utf8_to_wide(B) + L".partial.meta.json");
        ExportFile epf;
        epf.name = bpart;
        epf.full_path = join_path(tmeta, bpart);
        epf.partial = true;
        epf.size = 18;
        epf.mtime = file_mtime_unix(epf.full_path);
        bool part_del = delete_replay_entry(tmeta, epf, &del_err);
        bool part_gone = !file_exists(epf.full_path) && !file_exists(bpartmeta);
        bool complete_kept = file_exists(join_path(tmeta, utf8_to_wide(B) + L".prp")) &&
                             file_exists(join_path(tmeta, utf8_to_wide(B) + L".manifest.json")) &&
                             file_exists(join_path(tmeta, utf8_to_wide(B) + L".meta.json"));
        check("meta: delete complete removes .prp/sidecars/meta/raw folder; delete partial leaves complete export intact",
              del_ok && complete_gone && part_del && part_gone && complete_kept,
              del_err.empty() ? "ok" : del_err);
        remove_tree(tmeta);
        check("meta: temp dir cleaned", !dir_exists(tmeta), wide_to_utf8(tmeta));
    }

    size_t passed = 0;
    for (const auto& c : checks)
        if (c.ok) ++passed;
    bool all = !checks.empty() && passed == checks.size();
    cli_out_utf8(fmt("SELFTEST %s (%zu/%zu checks)\n", all ? "PASS" : "FAIL", passed, checks.size()));
    return all ? 0 : 1;
}

}  // namespace ct
