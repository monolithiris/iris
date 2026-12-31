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
#include "prp.h"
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

    size_t passed = 0;
    for (const auto& c : checks)
        if (c.ok) ++passed;
    bool all = !checks.empty() && passed == checks.size();
    cli_out_utf8(fmt("SELFTEST %s (%zu/%zu checks)\n", all ? "PASS" : "FAIL", passed, checks.size()));
    return all ? 0 : 1;
}

}  // namespace ct
