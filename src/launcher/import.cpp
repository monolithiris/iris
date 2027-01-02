// import.cpp -- built-in native .prp importer (no Python), OpenWatch path resolution,
// first-run client profile / data pack bootstrap and OpenWatch command builders.
#ifndef _CRT_RAND_S
#define _CRT_RAND_S
#endif
#include "import.h"

#include <algorithm>
#include <cerrno>
#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <ctime>
#include <set>
#include <vector>

#include "json.h"
#include "util.h"

namespace ct {

namespace {

// ---------------------------------------------------------------------------
// Small helpers
// ---------------------------------------------------------------------------

std::wstring trim_w(const std::wstring& s) {
    size_t a = 0, b = s.size();
    auto ws = [](wchar_t c) {
        return c == L' ' || c == L'\t' || c == L'\r' || c == L'\n' || c == L'\v' || c == L'\f';
    };
    while (a < b && ws(s[a])) ++a;
    while (b > a && ws(s[b - 1])) --b;
    return s.substr(a, b - a);
}

std::string trim_s(const std::string& s) {
    size_t a = 0, b = s.size();
    auto ws = [](unsigned char c) {
        return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f';
    };
    while (a < b && ws((unsigned char)s[a])) ++a;
    while (b > a && ws((unsigned char)s[b - 1])) --b;
    return s.substr(a, b - a);
}

void strip_bom(std::string& s) {
    if (s.size() >= 3 && (unsigned char)s[0] == 0xEF && (unsigned char)s[1] == 0xBB && (unsigned char)s[2] == 0xBF)
        s.erase(0, 3);
}

bool read_text_bom(const std::wstring& path, std::string& out) {
    if (!read_file(path, out)) return false;
    strip_bom(out);
    return true;
}

uint32_t rd32(const std::string& d, size_t off) {
    uint32_t v = 0;
    std::memcpy(&v, d.data() + off, 4);
    return v;
}
uint64_t rd64(const std::string& d, size_t off) {
    uint64_t v = 0;
    std::memcpy(&v, d.data() + off, 8);
    return v;
}
float rdf32(const std::string& d, size_t off) {
    float v = 0;
    std::memcpy(&v, d.data() + off, 4);
    return v;
}

uint32_t crc32_ieee(const std::string& data) {
    static const std::vector<uint32_t> table = [] {
        std::vector<uint32_t> t(256);
        for (uint32_t i = 0; i < 256; ++i) {
            uint32_t c = i;
            for (int k = 0; k < 8; ++k) c = (c & 1) ? (0xEDB88320u ^ (c >> 1)) : (c >> 1);
            t[i] = c;
        }
        return t;
    }();
    uint32_t c = 0xFFFFFFFFu;
    for (unsigned char b : data) c = table[(c ^ b) & 0xFFu] ^ (c >> 8);
    return c ^ 0xFFFFFFFFu;
}

std::string iso_utc_from_epoch(int64_t t) {
    time_t tt = (time_t)t;
    struct tm tm{};
    gmtime_s(&tm, &tt);
    char b[48];
    strftime(b, sizeof(b), "%Y-%m-%dT%H:%M:%SZ", &tm);
    return std::string(b);
}

std::string stamp_utc_now() {
    time_t now = time(nullptr);
    struct tm tm{};
    gmtime_s(&tm, &now);
    char b[48];
    strftime(b, sizeof(b), "%Y%m%dT%H%M%SZ", &tm);
    return std::string(b);
}

bool parse_iso_utc(const std::wstring& text, int64_t& out_epoch, std::string& err) {
    std::wstring s = trim_w(text);
    if (s.empty()) {
        err = "empty time";
        return false;
    }
    int tz_sign = 0;
    int tz_h = 0, tz_m = 0;
    // Strip timezone suffix.
    if (!s.empty() && (s.back() == L'Z' || s.back() == L'z')) {
        s.pop_back();
    } else {
        size_t tzpos = std::wstring::npos;
        for (size_t i = 10; i < s.size(); ++i) {
            if (s[i] == L'+' || s[i] == L'-') {
                tzpos = i;
                break;
            }
        }
        if (tzpos != std::wstring::npos) {
            tz_sign = (s[tzpos] == L'-') ? -1 : 1;
            std::wstring off = s.substr(tzpos + 1);
            s = s.substr(0, tzpos);
            if (off.size() < 2) {
                err = "bad timezone offset";
                return false;
            }
            tz_h = (off[0] - L'0') * 10 + (off[1] - L'0');
            bool digits_ok = off[0] >= L'0' && off[0] <= L'9' && off[1] >= L'0' && off[1] <= L'9';
            if (!digits_ok) {
                err = "bad timezone offset";
                return false;
            }
            if (off.size() > 2) {
                if (off[2] != L':') {
                    err = "bad timezone offset";
                    return false;
                }
                if (off.size() < 4 || off[3] < L'0' || off[3] > L'9' || off[4] < L'0' || off[4] > L'9') {
                    err = "bad timezone offset";
                    return false;
                }
                tz_m = (off[3] - L'0') * 10 + (off[4] - L'0');
            }
            if (tz_h > 23 || tz_m > 59) {
                err = "bad timezone offset";
                return false;
            }
        }
    }
    if (s.size() < 10) {
        err = "too short";
        return false;
    }
    auto digit = [&](size_t i) { return s[i] >= L'0' && s[i] <= L'9'; };
    for (size_t i = 0; i < 10; ++i) {
        if (i == 4 || i == 7) continue;
        if (!digit(i)) {
            err = "bad date";
            return false;
        }
    }
    if (s[4] != L'-' || s[7] != L'-') {
        err = "bad date";
        return false;
    }
    int year = (int)(s[0] - L'0') * 1000 + (int)(s[1] - L'0') * 100 + (int)(s[2] - L'0') * 10 + (int)(s[3] - L'0');
    int month = (int)(s[5] - L'0') * 10 + (int)(s[6] - L'0');
    int day = (int)(s[8] - L'0') * 10 + (int)(s[9] - L'0');
    int hour = 0, minute = 0, second = 0;
    if (s.size() > 10) {
        if (s[10] != L'T' && s[10] != L't' && s[10] != L' ') {
            err = "bad date/time separator";
            return false;
        }
        std::wstring t = s.substr(11);
        // Drop fractional seconds.
        size_t dot = t.find(L'.');
        if (dot != std::wstring::npos) t = t.substr(0, dot);
        if (t.size() != 5 && t.size() != 8) {
            err = "bad time";
            return false;
        }
        for (size_t i = 0; i < t.size(); ++i) {
            if (i == 2 || i == 5) {
                if (t[i] != L':') {
                    err = "bad time";
                    return false;
                }
                continue;
            }
            if (t[i] < L'0' || t[i] > L'9') {
                err = "bad time";
                return false;
            }
        }
        hour = (int)(t[0] - L'0') * 10 + (int)(t[1] - L'0');
        minute = (int)(t[3] - L'0') * 10 + (int)(t[4] - L'0');
        if (t.size() == 8) second = (int)(t[6] - L'0') * 10 + (int)(t[7] - L'0');
    }
    if (year < 1970 || year > 9999 || month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 ||
        second > 60) {
        err = "out of range";
        return false;
    }
    static const int mdays[12] = {31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31};
    int dim = mdays[month - 1];
    bool leap = (year % 4 == 0 && year % 100 != 0) || (year % 400 == 0);
    if (month == 2 && leap) dim = 29;
    if (day > dim) {
        err = "day out of range";
        return false;
    }
    struct tm tm{};
    tm.tm_year = year - 1900;
    tm.tm_mon = month - 1;
    tm.tm_mday = day;
    tm.tm_hour = hour;
    tm.tm_min = minute;
    tm.tm_sec = second;
    tm.tm_isdst = 0;
    __time64_t e = _mkgmtime64(&tm);
    if (e == -1) {
        err = "not a valid time";
        return false;
    }
    int64_t tz_off = (int64_t)tz_sign * ((int64_t)tz_h * 3600 + (int64_t)tz_m * 60);
    out_epoch = (int64_t)e - tz_off;
    return true;
}

std::wstring quote_arg(const std::wstring& a) {
    if (!a.empty() && a.find_first_of(L" \t\n\v\"") == std::wstring::npos) return a;
    std::wstring out;
    out.push_back(L'"');
    for (auto it = a.begin();; ++it) {
        size_t backslashes = 0;
        while (it != a.end() && *it == L'\\') {
            ++it;
            ++backslashes;
        }
        if (it == a.end()) {
            out.append(backslashes * 2, L'\\');
            break;
        }
        if (*it == L'"') {
            out.append(backslashes * 2 + 1, L'\\');
            out.push_back(L'"');
        } else {
            out.append(backslashes, L'\\');
            out.push_back(*it);
        }
    }
    out.push_back(L'"');
    return out;
}

bool ends_with_icase(const std::wstring& s, const std::wstring& suffix) {
    if (s.size() < suffix.size()) return false;
    std::wstring tail = lower_w(s.substr(s.size() - suffix.size()));
    return tail == lower_w(suffix);
}

bool dir_nonempty(const std::wstring& dir) {
    WIN32_FIND_DATAW fd{};
    HANDLE h = FindFirstFileW(join_path(dir, L"*").c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) return false;
    bool any = false;
    do {
        std::wstring n = fd.cFileName;
        if (n == L"." || n == L"..") continue;
        any = true;
        break;
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    return any;
}

// ---------------------------------------------------------------------------
// Hidden child process runner (used for first-run client prepare / data build)
// ---------------------------------------------------------------------------

struct ProcOutcome {
    bool started = false;
    bool cancelled = false;
    bool timed_out = false;
    bool ok = false;
    int exit_code = -1;
    std::string output;
    std::string error;
};

void append_capped(std::string& dst, const char* data, size_t n, size_t cap) {
    if (dst.size() + n <= cap) {
        dst.append(data, n);
        return;
    }
    if (n >= cap) {
        dst.assign(data + (n - cap), cap);
        return;
    }
    size_t keep = cap - n;
    if (dst.size() > keep) dst.erase(0, dst.size() - keep);
    dst.append(data, n);
}

ProcOutcome run_process_capture(const std::wstring& exe, const std::wstring& cmdline, const std::wstring& cwd,
                                const std::wstring& state_dir, int timeout_ms, std::atomic<bool>* cancel) {
    ProcOutcome r;
    SECURITY_ATTRIBUTES sa{sizeof(sa), nullptr, TRUE};
    HANDLE rd = nullptr, wr = nullptr;
    if (!CreatePipe(&rd, &wr, &sa, 0)) {
        r.error = "CreatePipe failed";
        return r;
    }
    SetHandleInformation(rd, HANDLE_FLAG_INHERIT, 0);
    HANDLE nul = CreateFileW(L"NUL", GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE, &sa, OPEN_EXISTING, 0, nullptr);
    STARTUPINFOW si{};
    si.cb = sizeof(si);
    si.dwFlags = STARTF_USESTDHANDLES | STARTF_USESHOWWINDOW;
    si.wShowWindow = SW_HIDE;
    si.hStdOutput = wr;
    si.hStdError = wr;
    si.hStdInput = (nul != INVALID_HANDLE_VALUE) ? nul : nullptr;
    std::vector<wchar_t> env = make_env_block({{L"OPENWATCH_CONFIG_DIR", state_dir}});
    std::vector<wchar_t> cmdbuf(cmdline.begin(), cmdline.end());
    cmdbuf.push_back(L'\0');
    PROCESS_INFORMATION pi{};
    BOOL ok = CreateProcessW(exe.c_str(), cmdbuf.data(), nullptr, nullptr, TRUE,
                             CREATE_NO_WINDOW | CREATE_UNICODE_ENVIRONMENT, env.data(),
                             cwd.empty() ? nullptr : cwd.c_str(), &si, &pi);
    if (nul != INVALID_HANDLE_VALUE) CloseHandle(nul);
    CloseHandle(wr);
    if (!ok) {
        DWORD e = GetLastError();
        CloseHandle(rd);
        r.error = "CreateProcess failed (error " + std::to_string(e) + ")";
        return r;
    }
    r.started = true;
    const size_t kCap = 512 * 1024;
    auto drain = [&]() {
        for (;;) {
            DWORD avail = 0;
            if (!PeekNamedPipe(rd, nullptr, 0, nullptr, &avail, nullptr)) break;
            if (avail == 0) break;
            char buf[8192];
            DWORD want = (DWORD)std::min<size_t>(avail, sizeof(buf));
            DWORD got = 0;
            if (!ReadFile(rd, buf, want, &got, nullptr) || got == 0) break;
            append_capped(r.output, buf, got, kCap);
        }
    };
    ULONGLONG start = GetTickCount64();
    bool killed = false;
    for (;;) {
        drain();
        DWORD w = WaitForSingleObject(pi.hProcess, 50);
        if (w == WAIT_OBJECT_0) break;
        if (cancel && cancel->load()) {
            TerminateProcess(pi.hProcess, 1);
            WaitForSingleObject(pi.hProcess, 3000);
            r.cancelled = true;
            killed = true;
            break;
        }
        if (timeout_ms > 0 && GetTickCount64() - start > (ULONGLONG)timeout_ms) {
            TerminateProcess(pi.hProcess, 1);
            WaitForSingleObject(pi.hProcess, 3000);
            r.timed_out = true;
            killed = true;
            break;
        }
    }
    drain();
    CloseHandle(rd);
    DWORD code = 1;
    GetExitCodeProcess(pi.hProcess, &code);
    CloseHandle(pi.hProcess);
    CloseHandle(pi.hThread);
    r.exit_code = (int)code;
    r.ok = !killed && code == 0;
    if (r.cancelled)
        r.error = "cancelled";
    else if (r.timed_out)
        r.error = "timed out";
    return r;
}

// ---------------------------------------------------------------------------
// .prp parser (read_reel / BuildStream validation)
// ---------------------------------------------------------------------------

constexpr size_t kHeaderSize = 0xA9;
constexpr size_t kFrameHeaderSize = 20;
constexpr uint32_t kMaxFramePayload = 0x40000 - kFrameHeaderSize;
constexpr uint8_t kFlagCompressed = 0x01;
constexpr uint8_t kFlagSection = 0x02;
constexpr uint32_t kSnapshotBit = 0x80000000u;
constexpr uint64_t kModePracticeRange = 0x0230000000000018ull;
constexpr uint64_t kModeTutorial = 0x0230000000000019ull;

struct Frame {
    bool snap = false;
    uint32_t records = 0;
    double step = 0.0;
    uint32_t tick = 0;
    uint32_t number = 0;
};

struct ReelInfo {
    uint64_t size = 0;
    uint32_t build = 0;
    uint64_t map_guid = 0;
    uint64_t mode_guid = 0;
    uint64_t param = 0;
    uint32_t tick_ms = 0;
    uint32_t step_ms = 0;
    uint64_t match[2] = {0, 0};
    uint8_t flags = 0;
    bool has_section = false;
    uint32_t section_len = 0;
    uint64_t section_first_tick = 0, section_last_tick = 0;
    uint32_t section_frames = 0;
    size_t frames = 0;
    size_t snapshots = 0;
    size_t first_player_keyframe = 0;
    uint32_t first_snapshot_records = 0;
    double skipped_seconds = 0.0;
    double total_seconds = 0.0;
    double stream_seconds = 0.0;
    size_t stream_chunks = 0;
    size_t stream_frames = 0;
};

bool read_reel(const std::wstring& path, ReelInfo& info, std::string& err) {
    std::string data;
    if (!read_file(path, data)) {
        err = "cannot read " + wide_to_utf8(path);
        return false;
    }
    std::string p8 = wide_to_utf8(path);
    const size_t size = data.size();
    if (size < kHeaderSize || data[0] != 'p' || data[1] != 'r' || data[2] != 'p' || (unsigned char)data[3] != 9) {
        err = p8 + ": not a reel file of version 9 (needs a 0xa9-byte header starting 'prp\\x09'; "
                  "replays.readReel rejects it, stream.go:117-119)";
        return false;
    }
    info.size = size;
    info.flags = (uint8_t)data[0x48];
    if (info.flags & kFlagCompressed) {
        char b[64];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "0x%02x", (unsigned)info.flags);
        err = p8 + ": flags byte " + b +
              " has bit 0 (compressed body), which OpenWatch's BuildStream refuses (stream.go:120-122)";
        return false;
    }
    info.build = rd32(data, 0x04);
    info.map_guid = rd64(data, 0x08);
    info.mode_guid = rd64(data, 0x10);
    info.param = rd64(data, 0x18);
    info.tick_ms = rd32(data, 0x20);
    info.step_ms = rd32(data, 0x24);
    uint64_t seq_lo = rd32(data, 0x38), seq_hi = rd32(data, 0x3C), src_lo = rd32(data, 0x40), src_hi = rd32(data, 0x44);
    info.match[0] = (seq_hi << 32) | seq_lo;
    info.match[1] = (src_hi << 32) | src_lo;

    size_t pos = kHeaderSize;
    if (info.flags & kFlagSection) {
        if (size - pos < 4) {
            err = p8 + ": the reel's section is cut short (stream.go:125-127)";
            return false;
        }
        info.has_section = true;
        info.section_len = rd32(data, pos);
        if ((uint64_t)info.section_len > (uint64_t)(size - pos - 4)) {
            err = p8 + ": the reel's section is longer than the file (stream.go:129-131)";
            return false;
        }
        if (info.section_len >= 0x28) {
            info.section_first_tick = rd64(data, pos + 4 + 12);
            info.section_last_tick = rd64(data, pos + 4 + 20);
            info.section_frames = rd32(data, pos + 4 + 32);
        }
        pos += 4 + (size_t)info.section_len;
    }

    std::vector<Frame> frames;
    while (pos < size) {
        if (size - pos < kFrameHeaderSize) {
            err = p8 + ": frame " + std::to_string(frames.size() + 1) + ": " + std::to_string(size - pos) +
                  " bytes left, under a frame header (stream.go:135-137)";
            return false;
        }
        uint32_t number = rd32(data, pos);
        uint32_t tick = rd32(data, pos + 4);
        uint32_t payload_len = rd32(data, pos + 8);
        uint32_t records = rd32(data, pos + 12);
        float step = rdf32(data, pos + 16);
        if (payload_len > kMaxFramePayload || (uint64_t)payload_len > (uint64_t)(size - pos - kFrameHeaderSize)) {
            err = p8 + ": frame " + std::to_string(frames.size() + 1) + ": a payload of " +
                  std::to_string(payload_len) + " bytes (stream.go:141-143)";
            return false;
        }
        Frame f;
        f.snap = (number & kSnapshotBit) != 0;
        f.records = records;
        f.step = (double)step;
        f.tick = tick;
        f.number = number & 0x7FFFFFFFu;
        frames.push_back(f);
        pos += kFrameHeaderSize + payload_len;
    }
    if (frames.empty() || !frames[0].snap) {
        err = p8 + ": a reel that does not start with a snapshot (stream.go:150-152)";
        return false;
    }
    info.frames = frames.size();
    info.snapshots = 0;
    for (const auto& f : frames)
        if (f.snap) ++info.snapshots;

    long long base = -1;
    size_t fp = 0;
    for (size_t k = 0; k < frames.size(); ++k) {
        if (!frames[k].snap) continue;
        if (base < 0) {
            base = (long long)frames[k].records;
            continue;
        }
        if ((long long)frames[k].records > base) {
            fp = k;
            break;
        }
    }
    info.first_player_keyframe = fp;
    info.first_snapshot_records = base >= 0 ? (uint32_t)base : 0;

    double total = 0.0;
    for (const auto& f : frames) total += f.step;
    double skipped = 0.0;
    for (size_t k = 0; k < fp; ++k) skipped += frames[k].step;
    if (total <= 0.0 && info.step_ms > 0) total = (double)info.step_ms / 1000.0;
    if (total <= 0.0) total = 1.0;
    info.total_seconds = total;
    info.skipped_seconds = skipped;

    size_t chunks = 0;
    bool have_cur = false;
    double cur = 0.0, t = 0.0;
    for (size_t k = fp; k < frames.size(); ++k) {
        if (!have_cur || (frames[k].snap && t - cur >= 10.0)) {
            cur = t;
            have_cur = true;
            ++chunks;
        }
        t += frames[k].step;
    }
    info.stream_seconds = t;
    info.stream_chunks = chunks;
    info.stream_frames = frames.size() - fp;
    return true;
}

std::string match_label(const uint64_t m[2]) {
    char b[64];
    _snprintf_s(b, sizeof(b), _TRUNCATE, "%016llx-%016llx", (unsigned long long)m[0], (unsigned long long)m[1]);
    return std::string(b);
}

bool parse_match_arg(const std::wstring& wtext, uint64_t out[2], std::string& err) {
    std::string s = trim_s(wide_to_utf8(wtext));
    if (s.rfind("r/", 0) == 0) s = s.substr(2);
    if (!s.empty() && s.back() == '/') s.pop_back();
    if (s.size() != 33 || s[16] != '-') {
        err = "--match '" + wide_to_utf8(wtext) + "': give the match id as <16 hex>-<16 hex>";
        return false;
    }
    auto hexval = [](char c) -> int {
        if (c >= '0' && c <= '9') return c - '0';
        if (c >= 'a' && c <= 'f') return c - 'a' + 10;
        if (c >= 'A' && c <= 'F') return c - 'A' + 10;
        return -1;
    };
    for (int part = 0; part < 2; ++part) {
        uint64_t v = 0;
        for (int i = 0; i < 16; ++i) {
            int d = hexval(s[(size_t)part * 17 + i]);
            if (d < 0) {
                err = "--match '" + wide_to_utf8(wtext) + "': give the match id as <16 hex>-<16 hex>";
                return false;
            }
            v = (v << 4) | (uint64_t)d;
        }
        out[part] = v;
    }
    return true;
}

std::vector<std::string> manifest_notes(const std::wstring& prp, const ReelInfo& info) {
    std::vector<std::string> notes;
    std::wstring parent = parent_dir(prp);
    std::wstring base = file_name(prp);
    size_t dot = base.find_last_of(L'.');
    std::wstring stem = (dot == std::wstring::npos) ? base : base.substr(0, dot);
    std::wstring cands[2] = {join_path(parent, L"manifest.json"), join_path(parent, stem + L".manifest.json")};
    for (const auto& cand : cands) {
        if (!file_exists(cand)) continue;
        std::string raw;
        if (!read_text_bom(cand, raw)) {
            notes.push_back("sidecar " + wide_to_utf8(file_name(cand)) + " not parsed (cannot read); ignored");
            break;
        }
        JValue j;
        std::string perr;
        bool parsed = json_parse(raw, j, perr);
        uint64_t m0 = 0, m1 = 0;
        bool ok = false;
        if (parsed && j.type == JValue::Object) {
            const JValue* header = j.get("header");
            const JValue* iid = header && header->type == JValue::Object ? header->get("instance_id") : nullptr;
            if (iid && iid->type == JValue::Object) {
                unsigned long long sh = 0, sl = 0, rh = 0, rl = 0;
                const JValue* v;
                v = iid->get("seq_hi");
                if (v) sh = v->u64_or(0);
                v = iid->get("seq_lo");
                if (v) sl = v->u64_or(0);
                v = iid->get("src_hi");
                if (v) rh = v->u64_or(0);
                v = iid->get("src_lo");
                if (v) rl = v->u64_or(0);
                m0 = ((sh & 0xFFFFFFFFull) << 32) | (sl & 0xFFFFFFFFull);
                m1 = ((rh & 0xFFFFFFFFull) << 32) | (rl & 0xFFFFFFFFull);
                ok = true;
            }
        }
        if (!ok) {
            notes.push_back("sidecar " + wide_to_utf8(file_name(cand)) + " not parsed (" +
                            (perr.empty() ? std::string("missing header.instance_id") : perr) + "); ignored");
            break;
        }
        uint64_t sm[2] = {m0, m1};
        uint64_t zero[2] = {0, 0};
        if ((m0 != info.match[0] || m1 != info.match[1]) && (m0 != 0 || m1 != 0)) {
            notes.push_back("sidecar " + wide_to_utf8(file_name(cand)) + " names match " + match_label(sm) +
                            " but the .prp header names " + match_label(info.match) + "; the importer uses the .prp header");
        } else {
            (void)zero;
        }
        break;
    }
    return notes;
}

// ---------------------------------------------------------------------------
// Account resolution
// ---------------------------------------------------------------------------

struct AccountInfo {
    std::string login;
    std::string display;
    uint64_t id = 0;
    std::string source;
    std::vector<std::string> notes;
};

bool resolve_account(const std::wstring& state_dir, const ImportOptions& opt, AccountInfo& acct, std::string& err) {
    std::vector<std::string> notes;
    std::wstring profiles_dir = join_path(state_dir, L"profiles");
    std::wstring default_file = join_path(state_dir, L"default_account.txt");
    struct Prof {
        std::wstring name;
        std::wstring path;
        std::string stem;
    };
    std::vector<Prof> profiles;
    if (dir_exists(profiles_dir)) {
        WIN32_FIND_DATAW fd{};
        HANDLE h = FindFirstFileW(join_path(profiles_dir, L"*.json").c_str(), &fd);
        if (h != INVALID_HANDLE_VALUE) {
            do {
                if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) continue;
                Prof p;
                p.name = fd.cFileName;
                p.path = join_path(profiles_dir, p.name);
                size_t dot = p.name.find_last_of(L'.');
                p.stem = wide_to_utf8(dot == std::wstring::npos ? p.name : p.name.substr(0, dot));
                profiles.push_back(p);
            } while (FindNextFileW(h, &fd));
            FindClose(h);
        }
        std::sort(profiles.begin(), profiles.end(), [](const Prof& a, const Prof& b) { return a.name < b.name; });
    }

    std::string login;
    std::string source;
    std::wstring account_arg = trim_w(opt.account);
    if (!account_arg.empty()) {
        login = wide_to_utf8(account_arg);
        source = "--account";
    }
    if (login.empty() && file_exists(default_file)) {
        std::string text;
        if (!read_text_bom(default_file, text)) {
            notes.push_back("could not read " + wide_to_utf8(default_file));
        } else {
            text = trim_s(text);
            if (!text.empty()) {
                login = text;
                source = wide_to_utf8(default_file);
            }
        }
    }
    if (login.empty() && !profiles.empty()) {
        const Prof* chosen = nullptr;
        for (const auto& p : profiles) {
            if (lower_s(p.stem) == "player") {
                chosen = &p;
                break;
            }
        }
        if (!chosen && profiles.size() == 1) chosen = &profiles[0];
        if (!chosen) {
            double best = -1.0;
            for (const auto& p : profiles) {
                double mt = file_mtime_unix(p.path);
                if (mt > best) {
                    best = mt;
                    chosen = &p;
                }
            }
            if (chosen) {
                notes.push_back("several profiles exist in " + wide_to_utf8(profiles_dir) + "; chose newest " +
                                wide_to_utf8(chosen->name) +
                                ". Pass --account NAME to attach the replay to another local account.");
            }
        }
        if (chosen) {
            login = chosen->stem;
            source = wide_to_utf8(chosen->path);
            if (profiles.size() > 1 && lower_s(chosen->stem) != "player")
                source += " (newest of " + std::to_string(profiles.size()) + " profiles)";
        }
    }
    if (login.empty()) {
        login = "Player";
        source = "fallback (no --account, default_account.txt or profiles/ found)";
        notes.push_back("no local account found under " + wide_to_utf8(state_dir) +
                        "; using account name 'Player'. If your OpenWatch account has a different login name, pass --account NAME.");
    }

    std::wstring prof_file;
    for (const auto& p : profiles) {
        if (lower_s(p.stem) == lower_s(login)) {
            prof_file = p.path;
            break;
        }
    }
    std::string display;
    std::wstring name_arg = trim_w(opt.name);
    if (!name_arg.empty()) display = wide_to_utf8(name_arg);
    if (display.empty() && !prof_file.empty()) {
        std::string raw;
        if (read_text_bom(prof_file, raw)) {
            JValue pj;
            std::string perr;
            if (json_parse(raw, pj, perr) && pj.type == JValue::Object) {
                const JValue* pn = pj.get("player_name");
                if (pn && pn->type == JValue::String) {
                    std::string s = trim_s(pn->s);
                    if (!s.empty()) display = s;
                }
            } else {
                notes.push_back("could not read player_name from " + wide_to_utf8(prof_file));
            }
        }
    }
    if (display.empty()) display = login;

    uint64_t acct_id = 0;
    std::string id_source;
    if (!trim_w(opt.account_id).empty()) {
        std::string a = trim_s(wide_to_utf8(opt.account_id));
        errno = 0;
        char* end = nullptr;
        unsigned long long v = std::strtoull(a.c_str(), &end, 0);
        if (a.empty() || end != a.c_str() + a.size() || errno == ERANGE) {
            err = "--account-id '" + a + "': not a number (decimal or 0x...)";
            return false;
        }
        if (v == 0) {
            err = "--account-id '" + a + "': must be a non-zero uint64";
            return false;
        }
        acct_id = (uint64_t)v;
        id_source = "given by --account-id";
    } else {
        acct_id = openwatch_account_id(login);
        id_source = "CRC32 of lowercase account name (accounts.ID)";
        bool non_ascii = false;
        for (unsigned char c : login)
            if (c > 127) non_ascii = true;
        if (non_ascii)
            notes.push_back("account name has non-ASCII characters; the numeric ID uses ASCII lowercase; if the account "
                            "does not see the replay, pass the numeric ID with --account-id.");
    }
    acct.login = login;
    acct.display = display;
    acct.id = acct_id;
    acct.source = "login from " + source + "; ID from " + id_source;
    acct.notes = std::move(notes);
    return true;
}

// ---------------------------------------------------------------------------
// Replay index helpers
// ---------------------------------------------------------------------------

bool entry_match(const JValue& e, uint64_t& a, uint64_t& b) {
    if (e.type != JValue::Object) return false;
    const JValue* m = e.get("match");
    if (!m || m->type != JValue::Array || m->arr.size() != 2) return false;
    uint64_t vals[2] = {0, 0};
    for (int i = 0; i < 2; ++i) {
        const JValue& x = m->arr[(size_t)i];
        if (x.type == JValue::Int) {
            if (x.i < 0) return false;
            vals[i] = (uint64_t)x.i;
        } else if (x.type == JValue::UInt) {
            vals[i] = x.u;
        } else {
            return false;
        }
    }
    a = vals[0];
    b = vals[1];
    return true;
}

bool is_random_prp_name(const std::string& s) {
    if (s.size() != 36) return false;
    if (s.compare(32, 4, ".prp") != 0) return false;
    for (size_t i = 0; i < 32; ++i) {
        char c = s[i];
        if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'))) return false;
    }
    return true;
}

bool load_index(const std::wstring& index_path, JValue& ix, std::string& orig_raw, bool& existed, std::string& err) {
    existed = file_exists(index_path);
    orig_raw.clear();
    if (!existed) {
        ix = JValue::make_object();
        ix.set("replays", JValue::make_array());
        return true;
    }
    if (!read_file(index_path, orig_raw)) {
        err = "cannot read " + wide_to_utf8(index_path);
        return false;
    }
    std::string text = orig_raw;
    strip_bom(text);
    std::string perr;
    if (!json_parse(text, ix, perr)) {
        err = wide_to_utf8(index_path) + " is not valid JSON (" + perr +
              "); OpenWatch would refuse to start with it, so it is left untouched. Fix or move the file away first.";
        return false;
    }
    if (ix.type != JValue::Object) {
        err = wide_to_utf8(index_path) + ": top level is not a JSON object; left untouched";
        return false;
    }
    JValue* replays = ix.get("replays");
    if (!replays) {
        ix.set("replays", JValue::make_array());
    } else if (replays->type == JValue::Null) {
        *replays = JValue::make_array();
    } else if (replays->type != JValue::Array) {
        err = wide_to_utf8(index_path) + ": 'replays' is not a list; left untouched";
        return false;
    }
    return true;
}

std::string new_replay_file_name(const std::wstring& replays_dir, const std::set<std::string>& used) {
    for (int attempt = 0; attempt < 100; ++attempt) {
        unsigned int r[4] = {0, 0, 0, 0};
        for (int i = 0; i < 4; ++i) rand_s(&r[i]);
        char b[64];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "%08x%08x%08x%08x.prp", r[0], r[1], r[2], r[3]);
        std::string name(b);
        if (!used.count(name) && !file_exists(join_path(replays_dir, utf8_to_wide(name)))) return name;
    }
    return std::string();
}

bool copy_file_atomic(const std::wstring& src, const std::wstring& dest, uint64_t expected_size, std::string& err) {
    std::wstring tmp = dest + L".tmp";
    HANDLE hsrc = CreateFileW(src.c_str(), GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, nullptr,
                              OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (hsrc == INVALID_HANDLE_VALUE) {
        err = "cannot open " + wide_to_utf8(src) + " (error " + std::to_string(GetLastError()) + ")";
        return false;
    }
    HANDLE hdst = CreateFileW(tmp.c_str(), GENERIC_WRITE, 0, nullptr, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (hdst == INVALID_HANDLE_VALUE) {
        err = "cannot create " + wide_to_utf8(tmp) + " (error " + std::to_string(GetLastError()) + ")";
        CloseHandle(hsrc);
        return false;
    }
    std::vector<char> buf(1 << 20);
    bool ok = true;
    uint64_t total = 0;
    for (;;) {
        DWORD got = 0;
        if (!ReadFile(hsrc, buf.data(), (DWORD)buf.size(), &got, nullptr)) {
            ok = false;
            break;
        }
        if (got == 0) break;
        DWORD done = 0;
        while (done < got) {
            DWORD wrote = 0;
            if (!WriteFile(hdst, buf.data() + done, got - done, &wrote, nullptr) || wrote == 0) {
                ok = false;
                break;
            }
            done += wrote;
        }
        if (!ok) break;
        total += got;
    }
    if (ok) ok = FlushFileBuffers(hdst) != 0;
    DWORD werr = ok ? 0 : GetLastError();
    CloseHandle(hdst);
    CloseHandle(hsrc);
    if (!ok) {
        DeleteFileW(tmp.c_str());
        err = "copy failed (error " + std::to_string(werr) + ")";
        return false;
    }
    if (total != expected_size) {
        DeleteFileW(tmp.c_str());
        err = "copy of " + wide_to_utf8(src) + " is " + std::to_string(total) + " bytes, expected " +
              std::to_string(expected_size);
        return false;
    }
    if (!MoveFileExW(tmp.c_str(), dest.c_str(), MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH)) {
        DWORD e = GetLastError();
        DeleteFileW(tmp.c_str());
        err = "cannot rename " + wide_to_utf8(tmp) + " (error " + std::to_string(e) + ")";
        return false;
    }
    return true;
}

bool write_index_atomic(const std::wstring& replays_dir, const std::wstring& index_path, const JValue& ix,
                        const std::string& orig_raw, bool orig_existed, std::wstring& backup_name, std::string& err) {
    backup_name.clear();
    bool exists_now = file_exists(index_path);
    std::string current_raw;
    if (exists_now) {
        if (!read_file(index_path, current_raw)) {
            err = "cannot read " + wide_to_utf8(index_path);
            return false;
        }
    }
    if (exists_now != orig_existed || (exists_now && current_raw != orig_raw)) {
        err = wide_to_utf8(index_path) +
              " changed on disk while importing (is an OpenWatch server running?); nothing was replaced. Stop the "
              "server and retry.";
        return false;
    }
    if (exists_now) {
        std::string stamp = stamp_utc_now();
        std::wstring backup = join_path(replays_dir, utf8_to_wide("index.json.bak-" + stamp));
        int n = 1;
        while (file_exists(backup)) {
            backup = join_path(replays_dir, utf8_to_wide("index.json.bak-" + stamp + "-" + std::to_string(n)));
            ++n;
        }
        if (!CopyFileW(index_path.c_str(), backup.c_str(), TRUE)) {
            err = "cannot back up index.json (error " + std::to_string(GetLastError()) + ")";
            return false;
        }
        HANDLE hb = CreateFileW(backup.c_str(), GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ, nullptr, OPEN_EXISTING,
                                FILE_ATTRIBUTE_NORMAL, nullptr);
        if (hb != INVALID_HANDLE_VALUE) {
            FlushFileBuffers(hb);
            CloseHandle(hb);
        }
        backup_name = file_name(backup);
    }
    std::string data = json_dump(ix, 1) + "\n";
    std::wstring tmp = join_path(replays_dir, L"index.json.tmp");
    HANDLE h = CreateFileW(tmp.c_str(), GENERIC_WRITE, 0, nullptr, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) {
        err = "cannot create " + wide_to_utf8(tmp) + " (error " + std::to_string(GetLastError()) + ")";
        return false;
    }
    size_t done = 0;
    bool ok = true;
    while (done < data.size()) {
        DWORD want = (DWORD)std::min<size_t>(data.size() - done, 1u << 20);
        DWORD wrote = 0;
        if (!WriteFile(h, data.data() + done, want, &wrote, nullptr) || wrote == 0) {
            ok = false;
            break;
        }
        done += wrote;
    }
    if (ok) ok = FlushFileBuffers(h) != 0;
    DWORD werr = ok ? 0 : GetLastError();
    CloseHandle(h);
    if (!ok) {
        DeleteFileW(tmp.c_str());
        err = "write failed for index.json.tmp (error " + std::to_string(werr) + ")";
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

void append_std_line(std::string& out, const std::string& line) {
    out += line;
    out += "\n";
}

}  // namespace

uint64_t openwatch_account_id(const std::string& name) {
    std::string key = lower_s(trim_s(name));
    return 0x10000000ull | ((uint64_t)crc32_ieee(key) & 0x0FFFFFFFull);
}

bool validate_prp_reel_file(const std::wstring& path, std::string& err) {
    ReelInfo info;
    return read_reel(path, info, err);
}

// ---------------------------------------------------------------------------
// OpenWatch path resolution, command builders, first-run bootstrap
// ---------------------------------------------------------------------------

OpenwatchPaths resolve_openwatch(const std::wstring& base, const Config& cfg) {
    OpenwatchPaths out;
    std::wstring repo = repo_dir();
    std::wstring dev_exe;
    if (!repo.empty()) dev_exe = join_path(repo, L"vendor\\openwatch\\build\\openwatch.exe");
    std::wstring inst_exe = join_path(base, L"openwatch\\openwatch.exe");
    const std::wstring dev_suffix = L"vendor\\openwatch\\build\\openwatch.exe";

    std::wstring configured = cfg.openwatch_exe;
    bool auto_mode = configured.empty() || iequals_w(configured, kDefaultOpenwatchExe) || ends_with_icase(configured, dev_suffix);
    if (!auto_mode) {
        std::wstring p = configured;
        if (!is_abs_path(p)) {
            std::wstring base_cand = resolve_path(base, p);
            p = file_exists(base_cand) ? base_cand : resolve_path(repo, p);
        }
        out.exe = p;
        std::wstring d = cfg.openwatch_dir;
        if (!d.empty()) {
            if (!is_abs_path(d)) {
                std::wstring base_d = resolve_path(base, d);
                d = dir_exists(base_d) ? base_d : resolve_path(repo, d);
            }
            if (dir_exists(d)) out.dir = d;
        }
        if (out.dir.empty()) out.dir = parent_dir(out.exe);
        return out;
    }
    // Auto: (1) dev repo vendor build when the exe itself lives in the repo; (2) installed
    // <base>\openwatch; (3) portable bundle next to the exe (<exe_dir>\openwatch); (4) dev
    // repo vendor build as a fallback when no bundled layout exists on a dev machine.
    std::wstring ed = exe_dir();
    std::wstring portable_exe = join_path(ed, L"openwatch\\openwatch.exe");
    bool exe_in_repo = !repo.empty() &&
                       (iequals_w(ed, repo) || (lower_w(ed).size() > lower_w(repo).size() &&
                                                lower_w(ed).compare(0, lower_w(repo).size(), lower_w(repo)) == 0 &&
                                                (ed[lower_w(repo).size()] == L'\\' || ed[lower_w(repo).size()] == L'/')));
    if (exe_in_repo && file_exists(dev_exe))
        out.exe = dev_exe;
    else if (file_exists(inst_exe))
        out.exe = inst_exe;
    else if (file_exists(portable_exe))
        out.exe = portable_exe;
    else if (file_exists(dev_exe))
        out.exe = dev_exe;
    else
        out.exe = inst_exe;  // report the installed location in missing-binary errors
    out.dir = parent_dir(out.exe);
    return out;
}

Play219Resolution pick_play_21_9_resolution(int screen_w, int screen_h) {
    // OW 1.74's 21:9 content aspect is 3440/1440 (2.3889), not 21/9 (2.3333):
    // a 1920x822 client produced 1904x797 game content with ~12px letterbox
    // bars. The game clamps WindowedWidth to the desktop width (so 1920 gives
    // a 1904px client); choose WindowedHeight for the resulting client width
    // so the 21:9 content fills the window without bars.
    static const int kWidths[] = {3440, 2560, 1920, 1680, 1280};
    auto height_for = [&](int w) {
        const int client_w = (screen_w > 0 && w >= screen_w) ? std::max(320, screen_w - 16) : w;
        return std::max(180, (int)std::lround((double)client_w * 1440.0 / 3440.0));
    };
    if (screen_w > 0 && screen_h > 0) {
        for (int w : kWidths) {
            const int h = height_for(w);
            if (w <= screen_w && h <= screen_h) return {w, h};
        }
        int w = std::max(320, std::min(screen_w, 4096));
        int h = std::max(180, (int)std::lround((double)w * 1440.0 / 3440.0));
        if (h > screen_h) h = std::max(180, screen_h);
        return {w, h};
    }
    return {1920, 797};
}

std::vector<std::wstring> build_play_21_9_args(bool enabled) {
    if (!enabled) return {};
    // Only the verified non-fullscreen switch is retained; window size is driven
    // through Settings\ow1Settings.ini (this OW1 build ignores --tank_windowResX/Y).
    return {L"--game-arg=--tank_NoFullScreen=1"};
}

std::wstring build_play_command(const std::wstring& base, const Config& cfg) {
    OpenwatchPaths ow = resolve_openwatch(base, cfg);
    const OpenwatchPorts& po = cfg.openwatch_ports;
    std::wstring logdir = resolve_path(base, cfg.log_dir.empty() ? kDefaultLogDir : cfg.log_dir);
    std::wstring game = effective_game_path(cfg);
    std::wstring acct = cfg.account.empty() ? kDefaultAccount : cfg.account;
    std::wstring cmd = L"\"" + ow.exe + L"\" play --game \"" + game + L"\" --account \"" + acct + L"\"" +
                       L" --bnet-port " + std::to_wstring(po.bnet) + L" --signon-port " + std::to_wstring(po.signon) +
                       L" --relay-port " + std::to_wstring(po.relay) + L" --lobby-port " + std::to_wstring(po.lobby) +
                       L" --game-port " + std::to_wstring(po.game) + L" --replays-port " + std::to_wstring(po.replays) +
                       L" --ingest-port " + std::to_wstring(po.ingest) + L" --log-dir \"" + logdir + L"\"";
    for (const std::wstring& arg : build_play_21_9_args(cfg.play_21_9)) cmd += L" " + arg;
    return cmd;
}


// ---------------------------------------------------------------------------
// Play Offline 21:9 INI settings patch + reversible backup
// ---------------------------------------------------------------------------
namespace {

const char* const kIniRenderKeys[7] = {
    "WindowMode", "MaximizedWindow", "WindowedWidth", "WindowedHeight", "WindowedPosX", "WindowedPosY",
    "Use219AspectRatio",
};

std::string ini_trim(const std::string& s) {
    size_t a = 0, b = s.size();
    auto ws = [](char c) { return c == ' ' || c == '\t' || c == '\r' || c == '\n'; };
    while (a < b && ws(s[a])) ++a;
    while (b > a && ws(s[b - 1])) --b;
    return s.substr(a, b - a);
}

std::string ini_without_bom(const std::string& s) {
    if (s.size() >= 3 && (unsigned char)s[0] == 0xEF && (unsigned char)s[1] == 0xBB && (unsigned char)s[2] == 0xBF)
        return s.substr(3);
    return s;
}

bool ini_section_name(const std::string& text, std::string& name) {
    std::string s = ini_without_bom(text);
    size_t a = 0;
    while (a < s.size() && (s[a] == ' ' || s[a] == '\t')) ++a;
    if (a >= s.size() || s[a] != '[') return false;
    size_t b = s.find(']', a + 1);
    if (b == std::string::npos) return false;
    for (size_t i = b + 1; i < s.size(); ++i) {
        if (s[i] != ' ' && s[i] != '\t' && s[i] != '\r' && s[i] != '\n') return false;
    }
    name = ini_trim(s.substr(a + 1, b - a - 1));
    return true;
}

bool ini_is_render_section(const std::string& text) {
    std::string name;
    return ini_section_name(text, name) && lower_s(name) == "render.13";
}

bool ini_key_value(const std::string& text, std::string& key, std::string& value) {
    std::string s = ini_without_bom(text);
    size_t a = 0;
    while (a < s.size() && (s[a] == ' ' || s[a] == '\t')) ++a;
    if (a >= s.size() || s[a] == ';' || s[a] == '#' || s[a] == '[') return false;
    size_t eq = s.find('=', a);
    if (eq == std::string::npos) return false;
    key = ini_trim(s.substr(a, eq - a));
    if (key.empty()) return false;
    value = ini_trim(s.substr(eq + 1));
    return true;
}

bool ini_replace_value(const std::string& text, const std::string& new_value, std::string& out) {
    // Handle BOM offset if a key somehow appears on the first line.
    size_t bom = (text.size() >= 3 && (unsigned char)text[0] == 0xEF && (unsigned char)text[1] == 0xBB &&
                  (unsigned char)text[2] == 0xBF)
                     ? 3
                     : 0;
    size_t eq = text.find('=', bom);
    if (eq == std::string::npos) return false;
    size_t vstart = eq + 1;
    while (vstart < text.size() && (text[vstart] == ' ' || text[vstart] == '\t')) ++vstart;
    size_t vend = text.size();
    while (vend > vstart && (text[vend - 1] == ' ' || text[vend - 1] == '\t' || text[vend - 1] == '\r')) --vend;
    out = text.substr(0, vstart) + new_value + text.substr(vend);
    return true;
}

struct IniLine {
    std::string text;
    std::string eol;
};

std::vector<IniLine> ini_split_lines(const std::string& content) {
    std::vector<IniLine> lines;
    size_t i = 0;
    while (i < content.size()) {
        size_t j = i;
        while (j < content.size() && content[j] != '\r' && content[j] != '\n') ++j;
        IniLine ln;
        ln.text = content.substr(i, j - i);
        if (j < content.size()) {
            if (content[j] == '\r' && j + 1 < content.size() && content[j + 1] == '\n') {
                ln.eol = "\r\n";
                j += 2;
            } else {
                ln.eol = content.substr(j, 1);
                j += 1;
            }
        }
        lines.push_back(std::move(ln));
        i = j;
    }
    return lines;
}

std::string ini_join_lines(const std::vector<IniLine>& lines) {
    std::string out;
    for (const IniLine& ln : lines) {
        out += ln.text;
        out += ln.eol;
    }
    return out;
}

std::string ini_default_eol(const std::vector<IniLine>& lines) {
    for (const IniLine& ln : lines) {
        if (ln.eol == "\r\n") return "\r\n";
    }
    for (const IniLine& ln : lines) {
        if (ln.eol == "\n") return "\n";
    }
    return "\r\n";
}

bool ini_find_render_section(const std::vector<IniLine>& lines, size_t& hdr, size_t& end) {
    bool found = false;
    for (size_t i = 0; i < lines.size(); ++i) {
        std::string name;
        if (!ini_section_name(lines[i].text, name)) continue;
        if (found) {
            end = i;
            return true;
        }
        if (lower_s(name) == "render.13") {
            hdr = i;
            found = true;
        }
    }
    if (found) {
        end = lines.size();
        return true;
    }
    return false;
}

void ini_append_line(std::vector<IniLine>& body, const std::string& text, const std::string& eol) {
    if (!body.empty() && body.back().eol.empty()) body.back().eol = eol;
    IniLine ln;
    ln.text = text;
    ln.eol = eol;
    body.push_back(std::move(ln));
}

std::string sanitize_ini_value(const std::map<std::string, std::string>& values, const char* key) {
    auto it = values.find(key);
    return it == values.end() ? std::string() : it->second;
}

std::string make_backup_json(const std::map<std::wstring, IniRenderBackup>& files) {
    JValue root = JValue::make_object();
    root.set("schema", JValue::integer(1));
    JValue arr = JValue::make_array();
    for (const auto& kv : files) {
        JValue e = JValue::make_object();
        e.set("path", JValue::string(wide_to_utf8(kv.first)));
        e.set("section_present", JValue::boolean(kv.second.section_present));
        JValue f = JValue::make_object();
        for (const char* key : kIniRenderKeys) {
            auto it = kv.second.fields.find(key);
            IniFieldState st;
            if (it != kv.second.fields.end()) st = it->second;
            JValue fs = JValue::make_object();
            fs.set("present", JValue::boolean(st.present));
            fs.set("value", JValue::string(st.value));
            f.set(key, std::move(fs));
        }
        e.set("fields", std::move(f));
        arr.arr.push_back(std::move(e));
    }
    root.set("files", std::move(arr));
    return json_dump(root, 1) + "\n";
}

bool parse_backup_json(const std::string& raw, std::map<std::wstring, IniRenderBackup>& files, std::string& err) {
    files.clear();
    JValue j;
    std::string perr;
    if (!json_parse(raw, j, perr) || j.type != JValue::Object) {
        err = perr.empty() ? "invalid JSON" : perr;
        return false;
    }
    const JValue* sv = j.get("schema");
    if (!sv || sv->i64_or(0) != 1) {
        err = "unsupported backup schema";
        return false;
    }
    const JValue* fa = j.get("files");
    if (!fa || fa->type != JValue::Array) {
        err = "missing files array";
        return false;
    }
    for (const JValue& e : fa->arr) {
        if (e.type != JValue::Object) {
            err = "bad file entry";
            return false;
        }
        const JValue* pv = e.get("path");
        if (!pv || pv->type != JValue::String || pv->s.empty()) {
            err = "missing file path";
            return false;
        }
        std::wstring path = utf8_to_wide(pv->s);
        if (path.empty()) {
            err = "bad file path";
            return false;
        }
        IniRenderBackup b;
        const JValue* sp = e.get("section_present");
        if (sp && sp->type == JValue::Bool) b.section_present = sp->b;
        const JValue* fo = e.get("fields");
        if (!fo || fo->type != JValue::Object) {
            err = "missing fields object";
            return false;
        }
        for (const char* key : kIniRenderKeys) {
            IniFieldState st;
            if (const JValue* fv = fo->get(key)) {
                if (fv->type != JValue::Object) {
                    err = "bad field entry";
                    return false;
                }
                const JValue* pr = fv->get("present");
                const JValue* va = fv->get("value");
                if (pr && pr->type == JValue::Bool) st.present = pr->b;
                if (va && va->type == JValue::String) st.value = va->s;
            }
            b.fields[key] = st;
        }
        files[path] = std::move(b);
    }
    if (files.empty()) {
        err = "empty backup";
        return false;
    }
    return true;
}

bool patch_settings_file(const std::wstring& path, const std::string& original,
                         const std::map<std::string, std::string>& values, std::wstring& err) {
    std::string patched;
    std::string perr;
    if (!patch_ini_render(original, values, patched, &perr)) {
        err = L"21:9 mode: cannot patch " + path + L": " + utf8_to_wide(perr);
        return false;
    }
    std::string werr;
    if (!write_file_atomic(path, patched.data(), patched.size(), &werr)) {
        err = L"21:9 mode: cannot write " + path + L": " + utf8_to_wide(werr);
        return false;
    }
    std::string readback;
    if (!read_file(path, readback)) {
        write_file_atomic(path, original.data(), original.size(), nullptr);
        err = L"21:9 mode: readback failed for " + path;
        return false;
    }
    IniRenderBackup check = parse_ini_render(readback);
    bool ok = check.section_present;
    for (const auto& kv : values) {
        auto it = check.fields.find(kv.first);
        if (it == check.fields.end() || !it->second.present || it->second.value != kv.second) {
            ok = false;
            break;
        }
    }
    if (!ok) {
        write_file_atomic(path, original.data(), original.size(), nullptr);
        err = L"21:9 mode: settings readback verification failed for " + path;
        return false;
    }
    return true;
}

bool restore_settings_file(const std::wstring& path, const std::string& original,
                           const IniRenderBackup& backup, std::wstring& err) {
    std::string restored;
    std::string rerr;
    if (!restore_ini_render(original, backup, restored, &rerr)) {
        err = L"21:9 mode: cannot restore " + path + L": " + utf8_to_wide(rerr);
        return false;
    }
    if (restored != original) {
        std::string werr;
        if (!write_file_atomic(path, restored.data(), restored.size(), &werr)) {
            err = L"21:9 mode: cannot restore " + path + L": " + utf8_to_wide(werr);
            return false;
        }
        std::string readback;
        if (!read_file(path, readback)) {
            write_file_atomic(path, original.data(), original.size(), nullptr);
            err = L"21:9 mode: restore readback failed for " + path;
            return false;
        }
        IniRenderBackup check = parse_ini_render(readback);
        bool ok = check.section_present == backup.section_present;
        for (const char* key : kIniRenderKeys) {
            auto want = backup.fields.find(key);
            auto got = check.fields.find(key);
            bool wp = want != backup.fields.end() && want->second.present;
            bool gp = got != check.fields.end() && got->second.present;
            if (wp != gp || (wp && want->second.value != got->second.value)) {
                ok = false;
                break;
            }
        }
        if (!ok) {
            write_file_atomic(path, original.data(), original.size(), nullptr);
            err = L"21:9 mode: restore verification failed for " + path;
            return false;
        }
    }
    return true;
}

}  // namespace

IniRenderBackup parse_ini_render(const std::string& content) {
    IniRenderBackup b;
    for (const char* key : kIniRenderKeys) b.fields[key] = IniFieldState{};
    std::vector<IniLine> lines = ini_split_lines(content);
    size_t hdr = 0, end = 0;
    if (!ini_find_render_section(lines, hdr, end)) return b;
    b.section_present = true;
    for (size_t i = hdr + 1; i < end; ++i) {
        std::string key, value;
        if (!ini_key_value(lines[i].text, key, value)) continue;
        std::string low = lower_s(key);
        for (const char* ck : kIniRenderKeys) {
            if (low == lower_s(ck)) {
                IniFieldState& st = b.fields[ck];
                if (!st.present) {
                    st.present = true;
                    st.value = value;
                }
            }
        }
    }
    return b;
}

bool patch_ini_render(const std::string& content, const std::map<std::string, std::string>& values,
                      std::string& out, std::string* err) {
    std::vector<IniLine> lines = ini_split_lines(content);
    size_t hdr = 0, end = 0;
    if (!ini_find_render_section(lines, hdr, end)) {
        if (err) *err = "missing [Render.13] section";
        return false;
    }
    std::string eol = ini_default_eol(lines);
    std::vector<IniLine> body(lines.begin() + (std::ptrdiff_t)(hdr + 1), lines.begin() + (std::ptrdiff_t)end);
    for (const char* ck : kIniRenderKeys) {
        auto vit = values.find(ck);
        if (vit == values.end()) continue;
        const std::string& nv = vit->second;
        bool found = false;
        for (IniLine& ln : body) {
            std::string key, value;
            if (!ini_key_value(ln.text, key, value)) continue;
            if (lower_s(key) != lower_s(ck)) continue;
            std::string replaced;
            if (!ini_replace_value(ln.text, nv, replaced)) {
                if (err) *err = std::string("cannot replace ") + ck;
                return false;
            }
            ln.text = replaced;
            found = true;
        }
        if (!found) {
            if (body.empty() && lines[hdr].eol.empty()) lines[hdr].eol = eol;
            ini_append_line(body, std::string(ck) + " = " + nv, eol);
        }
    }
    std::vector<IniLine> result;
    result.reserve(lines.size() + body.size());
    result.insert(result.end(), lines.begin(), lines.begin() + (std::ptrdiff_t)(hdr + 1));
    result.insert(result.end(), body.begin(), body.end());
    result.insert(result.end(), lines.begin() + (std::ptrdiff_t)end, lines.end());
    out = ini_join_lines(result);
    return true;
}

bool restore_ini_render(const std::string& content, const IniRenderBackup& backup,
                        std::string& out, std::string* err) {
    std::vector<IniLine> lines = ini_split_lines(content);
    size_t hdr = 0, end = 0;
    if (!ini_find_render_section(lines, hdr, end)) {
        if (err) *err = "missing [Render.13] section";
        return false;
    }
    std::string eol = ini_default_eol(lines);
    std::vector<IniLine> body(lines.begin() + (std::ptrdiff_t)(hdr + 1), lines.begin() + (std::ptrdiff_t)end);
    for (const char* ck : kIniRenderKeys) {
        auto it = backup.fields.find(ck);
        bool have_orig = it != backup.fields.end() && it->second.present;
        std::string orig_val = have_orig ? it->second.value : std::string();
        bool replaced = false;
        for (size_t bi = 0; bi < body.size();) {
            std::string key, value;
            if (!ini_key_value(body[bi].text, key, value) || lower_s(key) != lower_s(ck)) {
                ++bi;
                continue;
            }
            if (!have_orig) {
                body.erase(body.begin() + (std::ptrdiff_t)bi);
                continue;
            }
            if (replaced) {
                body.erase(body.begin() + (std::ptrdiff_t)bi);
                continue;
            }
            std::string replaced_line;
            if (!ini_replace_value(body[bi].text, orig_val, replaced_line)) {
                if (err) *err = std::string("cannot restore ") + ck;
                return false;
            }
            body[bi].text = replaced_line;
            replaced = true;
            ++bi;
        }
        if (have_orig && !replaced) {
            if (body.empty() && lines[hdr].eol.empty()) lines[hdr].eol = eol;
            ini_append_line(body, std::string(ck) + " = " + orig_val, eol);
        }
    }
    std::vector<IniLine> result;
    result.reserve(lines.size() + body.size());
    result.insert(result.end(), lines.begin(), lines.begin() + (std::ptrdiff_t)(hdr + 1));
    result.insert(result.end(), body.begin(), body.end());
    result.insert(result.end(), lines.begin() + (std::ptrdiff_t)end, lines.end());
    out = ini_join_lines(result);
    return true;
}

std::wstring overwatch_settings_ini_path() {
    std::wstring docs = known_documents_dir();
    if (docs.empty()) return std::wstring();
    return join_path(docs, L"Overwatch\\Settings\\ow1Settings.ini");
}

std::wstring overwatch_replay_settings_ini_path() {
    std::wstring docs = known_documents_dir();
    if (docs.empty()) return std::wstring();
    return join_path(docs, L"Overwatch\\ReplaySettings\\ow1Settings.ini");
}

namespace {

bool ini_find_section_key(const std::string& content, const char* section_lower, const char* key_lower,
                          std::string& value_out) {
    std::vector<IniLine> lines = ini_split_lines(content);
    bool in_section = false;
    for (const IniLine& ln : lines) {
        std::string name;
        if (ini_section_name(ln.text, name)) {
            in_section = (lower_s(name) == section_lower);
            continue;
        }
        if (!in_section) continue;
        std::string k, v;
        if (!ini_key_value(ln.text, k, v)) continue;
        if (lower_s(k) == key_lower) {
            value_out = v;
            return true;
        }
    }
    return false;
}

bool parse_ini_float_value(const std::string& raw, double& out) {
    std::string v = ini_trim(raw);
    if (v.size() >= 2 && v.front() == '"' && v.back() == '"') v = ini_trim(v.substr(1, v.size() - 2));
    if (v.empty()) return false;
    errno = 0;
    char* end = nullptr;
    double d = std::strtod(v.c_str(), &end);
    if (end == v.c_str() || errno == ERANGE || !std::isfinite(d)) return false;
    while (end && (*end == ' ' || *end == '\t')) ++end;
    if (end && *end != '\0') return false;
    out = d;
    return true;
}

std::wstring render_scale_percent_text(double v) {
    wchar_t buf[64];
    const double pct = v * 100.0;
    if (std::fabs(pct - std::ceil(pct)) < 0.05) std::swprintf(buf, 64, L"%.0f%%", pct);
    else std::swprintf(buf, 64, L"%.1f%%", pct);
    return buf;
}

}  // namespace

RenderScaleCheck check_render_scale_100_at(const std::wstring& settings_ini,
                                           const std::wstring& replay_settings_ini) {
    RenderScaleCheck r;
    const std::wstring files[2] = {settings_ini, replay_settings_ini};
    for (const std::wstring& path : files) {
        if (path.empty() || !file_exists(path)) continue;
        std::string raw;
        if (!read_file(path, raw)) {
            r.ok = false;
            r.source = path;
            r.error = L"Render Scale check: cannot read " + path + L" to verify 100% render scale.";
            return r;
        }
        std::string val;
        if (!ini_find_section_key(raw, "gpu.6", "gpuscaler", val)) continue;
        double scale = 0.0;
        if (!parse_ini_float_value(val, scale)) {
            r.ok = false;
            r.source = path;
            r.error = L"Render Scale check: cannot parse GPUScaler in " + path +
                      L". Open Overwatch > Options > Video and set Render Scale to 100%.";
            return r;
        }
        r.checked = true;
        r.value = scale;
        r.source = path;
        if (std::fabs(scale - 1.0) > 0.001) {
            r.ok = false;
            r.error = L"Render Scale must be 100% in Overwatch Video Settings before Play Offline (found " +
                      render_scale_percent_text(scale) + L" in " + path +
                      L"). Open Overwatch > Options > Video > Render Scale, set it to 100%, then try again.";
            return r;
        }
    }
    return r;
}

RenderScaleCheck check_render_scale_100() {
    return check_render_scale_100_at(overwatch_settings_ini_path(), overwatch_replay_settings_ini_path());
}

namespace {

bool ini_has_section_name(const std::string& content, const char* section_lower) {
    std::vector<IniLine> lines = ini_split_lines(content);
    for (const IniLine& ln : lines) {
        std::string name;
        if (ini_section_name(ln.text, name) && lower_s(name) == section_lower) return true;
    }
    return false;
}

// Set or remove one key inside an existing INI section, preserving every
// other line/comment/EOL. present=false removes the key (if it exists).
bool ini_patch_section_key(const std::string& content, const char* section_lower,
                           const char* key_lower, bool present, const std::string& value,
                           std::string& out, std::string* err) {
    std::vector<IniLine> lines = ini_split_lines(content);
    size_t hdr = 0, end = lines.size();
    bool found = false;
    for (size_t i = 0; i < lines.size(); ++i) {
        std::string name;
        if (!ini_section_name(lines[i].text, name)) continue;
        if (found) {
            end = i;
            break;
        }
        if (lower_s(name) == section_lower) {
            hdr = i;
            found = true;
        }
    }
    if (!found) {
        if (!present) {
            out = content;
            return true;
        }
        if (err) *err = std::string("INI section not found: ") + section_lower;
        return false;
    }
    bool replaced = false;
    for (size_t i = hdr + 1; i < end && i < lines.size();) {
        std::string k, v;
        if (!ini_key_value(lines[i].text, k, v) || lower_s(k) != key_lower) {
            ++i;
            continue;
        }
        if (!present) {
            lines.erase(lines.begin() + static_cast<std::ptrdiff_t>(i));
            --end;
            continue;
        }
        std::string nt;
        if (!ini_replace_value(lines[i].text, value, nt)) {
            if (err) *err = "INI value replace failed";
            return false;
        }
        lines[i].text = nt;
        if (lines[i].eol.empty()) lines[i].eol = ini_default_eol(lines);
        replaced = true;
        ++i;
    }
    if (present && !replaced) {
        size_t pos = end;
        // Keep the inserted key inside the section, before trailing blank lines.
        while (pos > hdr + 1 && trim_s(lines[pos - 1].text).empty()) --pos;
        IniLine nl;
        nl.text = std::string(key_lower) + " = " + value;
        // Preserve the conventional key casing used by the game (GPUScaler).
        if (lower_s(key_lower) == "gpuscaler") nl.text = "GPUScaler = " + value;
        nl.eol = ini_default_eol(lines);
        if (pos > 0 && lines[pos - 1].eol.empty()) lines[pos - 1].eol = nl.eol;
        lines.insert(lines.begin() + static_cast<std::ptrdiff_t>(pos), nl);
    }
    out = ini_join_lines(lines);
    return true;
}

bool snapshot_one_render_scale(const std::wstring& path, RenderScaleFileState& fs, std::wstring& err) {
    fs = RenderScaleFileState{};
    fs.path = path;
    if (path.empty() || !file_exists(path)) {
        fs.file_exists = false;
        return true;
    }
    fs.file_exists = true;
    std::string raw;
    if (!read_file(path, raw)) {
        err = L"Cannot read " + path + L" to snapshot render scale.";
        return false;
    }
    fs.section_present = ini_has_section_name(raw, "gpu.6");
    if (fs.section_present) {
        std::string val;
        if (ini_find_section_key(raw, "gpu.6", "gpuscaler", val)) {
            fs.key_present = true;
            fs.value = val;
        }
    }
    return true;
}

bool restore_one_render_scale(const RenderScaleFileState& fs, std::wstring& err) {
    if (!fs.file_exists) return true;
    if (!file_exists(fs.path)) return true;  // file removed by the user; nothing to restore
    std::string raw;
    if (!read_file(fs.path, raw)) {
        err = L"Cannot read " + fs.path + L" to restore render scale.";
        return false;
    }
    std::string patched, perr;
    if (!ini_patch_section_key(raw, "gpu.6", "gpuscaler", fs.key_present, fs.value, patched, &perr)) {
        err = L"Cannot restore render scale in " + fs.path + L": " + utf8_to_wide(perr);
        return false;
    }
    if (patched != raw) {
        std::string werr;
        if (!write_file_atomic(fs.path, patched.data(), patched.size(), &werr)) {
            err = L"Cannot write " + fs.path + L": " + utf8_to_wide(werr);
            return false;
        }
    }
    std::string check;
    if (!read_file(fs.path, check)) {
        err = L"Render scale restore readback failed for " + fs.path;
        return false;
    }
    std::string val;
    const bool now_present = ini_find_section_key(check, "gpu.6", "gpuscaler", val);
    if (now_present != fs.key_present || (fs.key_present && val != fs.value)) {
        err = L"Render scale restore verification failed for " + fs.path;
        return false;
    }
    return true;
}

}  // namespace

std::wstring render_scale_backup_path(const std::wstring& base) {
    return join_path(runtime_paths(base).state_dir, L"render-scale-200-backup.json");
}

bool write_render_scale_backup_file(const std::wstring& path, const RenderScaleBackup& backup,
                                    std::wstring& err) {
    JValue root = JValue::make_object();
    root.set("schema", JValue::integer(1));
    JValue arr = JValue::make_array();
    for (const RenderScaleFileState& fs : backup.files) {
        JValue e = JValue::make_object();
        e.set("path", JValue::string(wide_to_utf8(fs.path)));
        e.set("file_exists", JValue::boolean(fs.file_exists));
        e.set("section_present", JValue::boolean(fs.section_present));
        e.set("key_present", JValue::boolean(fs.key_present));
        e.set("value", JValue::string(fs.value));
        arr.arr.push_back(std::move(e));
    }
    root.set("files", std::move(arr));
    const std::string text = json_dump(root, 1) + "\n";
    std::string werr;
    if (!write_file_atomic(path, text.data(), text.size(), &werr)) {
        err = L"Cannot write render-scale backup " + path + L": " + utf8_to_wide(werr);
        return false;
    }
    return true;
}

bool read_render_scale_backup_file(const std::wstring& path, RenderScaleBackup& backup,
                                   std::wstring& err) {
    backup = RenderScaleBackup{};
    std::string raw;
    if (!read_file(path, raw)) {
        err = L"Cannot read render-scale backup " + path;
        return false;
    }
    JValue j;
    std::string perr;
    if (!json_parse(raw, j, perr) || j.type != JValue::Object) {
        err = L"Render-scale backup is corrupt: " + path;
        return false;
    }
    const JValue* fa = j.get("files");
    if (!fa || fa->type != JValue::Array) {
        err = L"Render-scale backup has no files array: " + path;
        return false;
    }
    for (const JValue& e : fa->arr) {
        if (e.type != JValue::Object) continue;
        RenderScaleFileState fs;
        if (const JValue* pv = e.get("path"))
            if (pv->type == JValue::String) fs.path = utf8_to_wide(pv->s);
        if (fs.path.empty()) continue;
        if (const JValue* v = e.get("file_exists"))
            if (v->type == JValue::Bool) fs.file_exists = v->b;
        if (const JValue* v = e.get("section_present"))
            if (v->type == JValue::Bool) fs.section_present = v->b;
        if (const JValue* v = e.get("key_present"))
            if (v->type == JValue::Bool) fs.key_present = v->b;
        if (const JValue* v = e.get("value"))
            if (v->type == JValue::String) fs.value = v->s;
        backup.files.push_back(std::move(fs));
    }
    if (backup.files.empty()) {
        err = L"Render-scale backup has no file entries: " + path;
        return false;
    }
    return true;
}

bool force_render_scale_200_at(const std::wstring& settings_ini,
                               const std::wstring& replay_settings_ini,
                               const std::wstring& backup_path,
                               RenderScaleBackup& backup_out,
                               RenderScaleSettingsResult& r) {
    r = RenderScaleSettingsResult{};
    r.backup_path = backup_path;
    backup_out = RenderScaleBackup{};
    std::wstring err;
    RenderScaleFileState a, b;
    if (!snapshot_one_render_scale(settings_ini, a, err) ||
        !snapshot_one_render_scale(replay_settings_ini, b, err)) {
        r.error = err;
        return false;
    }
    backup_out.files.push_back(a);
    backup_out.files.push_back(b);
    int sections = 0;
    for (const auto& fs : backup_out.files)
        if (fs.file_exists && fs.section_present) ++sections;
    if (sections == 0) {
        r.error = L"Render Scale 200%: no [GPU.6] section found in " + settings_ini +
                  L" or " + replay_settings_ini;
        return false;
    }
    if (!write_render_scale_backup_file(backup_path, backup_out, err)) {
        r.error = err;
        return false;
    }
    RenderScaleBackup verify;
    if (!read_render_scale_backup_file(backup_path, verify, err)) {
        DeleteFileW(backup_path.c_str());
        r.error = err;
        return false;
    }
    bool any_changed = false;
    std::vector<size_t> patched;
    for (size_t i = 0; i < backup_out.files.size(); ++i) {
        const RenderScaleFileState& fs = backup_out.files[i];
        if (!fs.file_exists || !fs.section_present) continue;
        std::string raw;
        if (!read_file(fs.path, raw)) {
            r.error = L"Cannot read " + fs.path + L" to force render scale.";
            break;
        }
        std::string patched_text, perr;
        if (!ini_patch_section_key(raw, "gpu.6", "gpuscaler", true, "\"2.000000\"", patched_text, &perr)) {
            r.error = L"Cannot force render scale in " + fs.path + L": " + utf8_to_wide(perr);
            break;
        }
        if (patched_text != raw) {
            std::string werr;
            if (!write_file_atomic(fs.path, patched_text.data(), patched_text.size(), &werr)) {
                r.error = L"Cannot write " + fs.path + L": " + utf8_to_wide(werr);
                break;
            }
            any_changed = true;
        }
        std::string check, val;
        if (!read_file(fs.path, check) || !ini_find_section_key(check, "gpu.6", "gpuscaler", val) ||
            val != "\"2.000000\"") {
            r.error = L"Render scale 200% readback failed for " + fs.path;
            break;
        }
        patched.push_back(i);
        r.ok = true;
    }
    if (!patched.empty() && patched.size() == static_cast<size_t>(sections)) {
        r.ok = true;
        r.changed = any_changed;
        r.backup_created = true;
        return true;
    }
    // Roll back any files already patched, then remove the backup.
    for (size_t idx : patched) {
        std::wstring rerr;
        restore_one_render_scale(backup_out.files[idx], rerr);
    }
    DeleteFileW(backup_path.c_str());
    r.ok = false;
    r.backup_created = false;
    if (r.error.empty()) r.error = L"Render Scale 200% failed to patch all settings files.";
    return false;
}

bool restore_render_scale_at(const RenderScaleBackup& backup, RenderScaleSettingsResult& r) {
    r = RenderScaleSettingsResult{};
    bool any = false;
    for (const RenderScaleFileState& fs : backup.files) {
        if (!fs.file_exists) continue;
        std::wstring err;
        if (!restore_one_render_scale(fs, err)) {
            r.ok = false;
            r.error = err;
            return false;
        }
        any = true;
    }
    r.ok = true;
    r.restored = any;
    return true;
}

bool restore_render_scale_from_file(const std::wstring& backup_path,
                                    RenderScaleSettingsResult& r) {
    r = RenderScaleSettingsResult{};
    r.backup_path = backup_path;
    RenderScaleBackup backup;
    std::wstring err;
    if (!read_render_scale_backup_file(backup_path, backup, err)) {
        r.error = err;
        return false;
    }
    if (!restore_render_scale_at(backup, r)) return false;
    DeleteFileW(backup_path.c_str());
    r.backup_path = backup_path;
    return true;
}

Play219SettingsResult configure_play_21_9_settings_at(const std::wstring& base,
                                                      const std::wstring& settings_ini,
                                                      const std::wstring& replay_settings_ini,
                                                      bool enable_21_9, int screen_w, int screen_h) {
    Play219SettingsResult r;
    r.backup_path = join_path(runtime_paths(base).state_dir, L"settings-21-9-backup.json");
    if (!enable_21_9) {
        if (!file_exists(r.backup_path)) {
            r.ok = true;
            return r;
        }
        std::string raw;
        if (!read_file(r.backup_path, raw)) {
            r.error = L"21:9 mode: cannot read settings backup " + r.backup_path;
            return r;
        }
        std::map<std::wstring, IniRenderBackup> files;
        std::string perr;
        if (!parse_backup_json(raw, files, perr)) {
            r.error = L"21:9 mode: settings backup is corrupt (" + utf8_to_wide(perr) + L"): " + r.backup_path;
            return r;
        }
        bool any_changed = false;
        for (const auto& kv : files) {
            const std::wstring& path = kv.first;
            if (path.empty() || !file_exists(path)) continue;  // nothing to restore
            std::string cur;
            if (!read_file(path, cur)) {
                r.error = L"21:9 mode: cannot read " + path + L" to restore settings";
                return r;
            }
            std::wstring rerr;
            if (!restore_settings_file(path, cur, kv.second, rerr)) {
                r.error = rerr;
                return r;
            }
            r.patched_files.push_back(path);
            any_changed = true;
        }
        if (!DeleteFileW(r.backup_path.c_str()) && GetLastError() != ERROR_FILE_NOT_FOUND) {
            r.error = L"21:9 mode: settings restored but cannot clear backup " + r.backup_path;
            return r;
        }
        r.ok = true;
        r.restored = true;
        r.changed = any_changed;
        return r;
    }

    // ---- enable: patch Settings\ow1Settings.ini (+ optional ReplaySettings copy) ----
    if (settings_ini.empty() || !file_exists(settings_ini)) {
        r.error = L"21:9 mode: Overwatch settings file not found: " +
                  (settings_ini.empty() ? std::wstring(L"(Documents path unresolved)") : settings_ini);
        return r;
    }
    std::string main_raw;
    if (!read_file(settings_ini, main_raw)) {
        r.error = L"21:9 mode: cannot read Overwatch settings file: " + settings_ini;
        return r;
    }
    if (!parse_ini_render(main_raw).section_present) {
        r.error = L"21:9 mode: [Render.13] section missing in " + settings_ini;
        return r;
    }
    struct Target {
        std::wstring path;
        std::string content;
    };
    std::vector<Target> targets;
    targets.push_back({settings_ini, main_raw});
    if (!replay_settings_ini.empty() && file_exists(replay_settings_ini)) {
        std::string replay_raw;
        if (read_file(replay_settings_ini, replay_raw) && parse_ini_render(replay_raw).section_present) {
            targets.push_back({replay_settings_ini, replay_raw});
        }
        // If ReplaySettings lacks [Render.13] (or is unreadable), skip it safely.
    }

    std::map<std::wstring, IniRenderBackup> backup_files;
    bool have_backup = file_exists(r.backup_path);
    bool backup_missing_aspect_key = false;
    if (have_backup) {
        std::string raw;
        std::string perr;
        if (!read_file(r.backup_path, raw) || !parse_backup_json(raw, backup_files, perr)) {
            r.error = L"21:9 mode: settings backup is corrupt; refusing to overwrite it: " + r.backup_path;
            return r;
        }
        backup_missing_aspect_key = (raw.find("\"Use219AspectRatio\"") == std::string::npos);
    }
    bool backup_dirty = !have_backup;
    for (const Target& t : targets) {
        if (backup_files.find(t.path) == backup_files.end()) {
            backup_files[t.path] = parse_ini_render(t.content);
            backup_dirty = true;
        }
    }
    if (backup_missing_aspect_key) {
        // Old 6-field backups did not record Use219AspectRatio. Add its current
        // (pre-patch) state so OFF can restore it too; keep other originals.
        for (const Target& t : targets) {
            auto it = backup_files.find(t.path);
            if (it == backup_files.end()) continue;
            IniRenderBackup cur = parse_ini_render(t.content);
            auto f = cur.fields.find("Use219AspectRatio");
            it->second.fields["Use219AspectRatio"] = (f != cur.fields.end() ? f->second : IniFieldState{});
        }
        backup_dirty = true;
    }
    if (backup_dirty) {
        std::string json = make_backup_json(backup_files);
        std::string werr;
        if (!write_file_atomic(r.backup_path, json.data(), json.size(), &werr)) {
            r.error = L"21:9 mode: cannot save settings backup: " + utf8_to_wide(werr);
            return r;
        }
        std::string check_raw;
        std::string perr;
        std::map<std::wstring, IniRenderBackup> verify;
        if (!read_file(r.backup_path, check_raw) || !parse_backup_json(check_raw, verify, perr)) {
            r.error = L"21:9 mode: settings backup verification failed: " + r.backup_path;
            return r;
        }
        if (!have_backup) r.backup_created = true;
    }

    Play219Resolution wr = pick_play_21_9_resolution(screen_w, screen_h);
    int px = screen_w > wr.width ? (screen_w - wr.width) / 2 : 0;
    int py = screen_h > wr.height ? (screen_h - wr.height) / 2 : 0;
    std::map<std::string, std::string> values;
    values["WindowMode"] = "\"2\"";
    values["MaximizedWindow"] = "\"0\"";
    values["WindowedWidth"] = "\"" + std::to_string(wr.width) + "\"";
    values["WindowedHeight"] = "\"" + std::to_string(wr.height) + "\"";
    values["WindowedPosX"] = "\"" + std::to_string(px) + "\"";
    values["WindowedPosY"] = "\"" + std::to_string(py) + "\"";
    // Video Settings > Aspect Ratio = 21:9 (the game's stored flag; required
    // in addition to the 21:9 window dimensions for true ultrawide framing).
    values["Use219AspectRatio"] = "\"1\"";

    std::vector<std::pair<std::wstring, std::string>> applied;
    auto rollback = [&]() {
        bool all_ok = true;
        for (auto it = applied.rbegin(); it != applied.rend(); ++it) {
            if (!write_file_atomic(it->first, it->second.data(), it->second.size(), nullptr)) all_ok = false;
        }
        if (all_ok && r.backup_created && !have_backup) DeleteFileW(r.backup_path.c_str());
    };
    std::map<std::string, std::string> values_no_aspect = values;
    values_no_aspect.erase("Use219AspectRatio");
    for (const Target& t : targets) {
        const bool is_replay_copy = !replay_settings_ini.empty() && t.path == replay_settings_ini;
        std::string base_content = t.content;
        const std::map<std::string, std::string>* use_values = &values;
        if (is_replay_copy) {
            // Aspect Ratio is a main video setting; the ReplaySettings copy keeps
            // its original aspect state (usually absent). Setting Use219AspectRatio
            // there caused replay-load rendering to go black.
            IniRenderBackup clean = backup_files[t.path];
            clean.fields["Use219AspectRatio"] = IniFieldState{};
            std::string restored;
            std::string ierr;
            if (!restore_ini_render(base_content, clean, restored, &ierr)) {
                rollback();
                r.error = L"21:9 mode: cannot normalize ReplaySettings copy " + t.path + L": " +
                          utf8_to_wide(ierr);
                return r;
            }
            base_content = restored;
            use_values = &values_no_aspect;
        }
        std::wstring perr;
        if (!patch_settings_file(t.path, base_content, *use_values, perr)) {
            rollback();
            r.error = perr;
            return r;
        }
        applied.push_back({t.path, t.content});
        r.patched_files.push_back(t.path);
    }
    r.ok = true;
    r.changed = true;
    return r;
}

Play219SettingsResult configure_play_21_9_settings(const std::wstring& base, bool enable_21_9, int screen_w,
                                                   int screen_h) {
    return configure_play_21_9_settings_at(base, overwatch_settings_ini_path(), overwatch_replay_settings_ini_path(),
                                           enable_21_9, screen_w, screen_h);
}

bool openwatch_profile_ready(const std::wstring& state_dir) {
    return file_exists(join_path(state_dir, L"local\\client_profile.json"));
}

namespace {

std::wstring normalize_game_path_cmp(const std::wstring& p) {
    if (p.empty()) return std::wstring();
    wchar_t buf[4096];
    DWORD n = GetFullPathNameW(p.c_str(), _countof(buf), buf, nullptr);
    std::wstring s = (n > 0 && n < _countof(buf)) ? std::wstring(buf, n) : p;
    for (auto& c : s) {
        if (c == L'/') c = L'\\';
    }
    while (s.size() > 3 && s.back() == L'\\') s.pop_back();
    return lower_w(s);
}

}  // namespace

bool profile_matches_game(const std::wstring& state_dir, const std::wstring& game_path) {
    if (game_path.empty()) return false;
    std::string raw;
    if (!read_file(join_path(state_dir, L"local\\client_profile.json"), raw)) return false;
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB && (unsigned char)raw[2] == 0xBF)
        raw.erase(0, 3);
    JValue j;
    std::string perr;
    if (!json_parse(raw, j, perr) || j.type != JValue::Object) return false;
    const JValue* v = j.get("game_path");
    if (!v || v->type != JValue::String || v->s.empty()) return false;
    return normalize_game_path_cmp(utf8_to_wide(v->s)) == normalize_game_path_cmp(game_path);
}

bool openwatch_data_ready(const std::wstring& state_dir) {
    return file_exists(join_path(state_dir, L"local\\cache\\pack.json")) &&
           dir_nonempty(join_path(state_dir, L"local\\collision"));
}

std::wstring build_client_prepare_command(const std::wstring& exe, const std::wstring& game_path) {
    return L"\"" + exe + L"\" client prepare --game " + quote_arg(game_path);
}

std::wstring build_data_build_command(const std::wstring& exe, const std::wstring& game_path) {
    return L"\"" + exe + L"\" data build --game " + quote_arg(game_path);
}

FirstRunResult ensure_openwatch_first_run(const std::wstring& base, const Config& cfg, const std::wstring& state_dir,
                                          const std::wstring& game_path,
                                          const std::function<void(const std::wstring&)>& progress,
                                          std::atomic<bool>* cancel) {
    FirstRunResult r;
    OpenwatchPaths ow = resolve_openwatch(base, cfg);
    if (!file_exists(ow.exe)) {
        r.step = "resolve";
        r.error = "OpenWatch binary not found: " + wide_to_utf8(ow.exe) +
                  ". Reinstall iris (or run the installer) so openwatch\\openwatch.exe is present.";
        return r;
    }
    if (ow.dir.empty() || !dir_exists(ow.dir)) {
        r.step = "resolve";
        r.error = "OpenWatch working directory not found: " + wide_to_utf8(ow.dir);
        return r;
    }
    std::wstring state = state_dir.empty() ? join_path(base, L"state") : state_dir;
    if (!dir_exists(state) && !ensure_dir(state)) {
        r.step = "resolve";
        r.error = "Cannot create state directory: " + wide_to_utf8(state);
        return r;
    }
    std::wstring game = game_path.empty() ? effective_game_path(cfg) : game_path;
    if (game.empty()) {
        r.step = "resolve";
        r.error = "Game executable is not configured. Set game_path in config.json or pass --game PATH.";
        return r;
    }
    if (!file_exists(game)) {
        r.step = "resolve";
        r.error = "Game executable not found: " + wide_to_utf8(game) +
                  ". Set game_path in config.json or pass --game PATH.";
        return r;
    }
    if (progress) progress(L"OpenWatch: preparing first-run data...");

    bool need_prepare = !openwatch_profile_ready(state) || !profile_matches_game(state, game);
    if (need_prepare) {
        if (progress) progress(L"Preparing OpenWatch client profile...");
        std::wstring cmd = build_client_prepare_command(ow.exe, game);
        r.last_cmdline = cmd;
        r.log_lines.push_back("run: " + wide_to_utf8(cmd));
        ProcOutcome po = run_process_capture(ow.exe, cmd, ow.dir, state, 0, cancel);
        append_capped(r.output, po.output.data(), po.output.size(), 512 * 1024);
        if (!po.started) {
            r.step = "client prepare";
            r.error = "OpenWatch client prepare could not start: " + po.error;
            return r;
        }
        r.ran_client_prepare = true;
        r.exit_code = po.exit_code;
        r.log_lines.push_back("exit " + std::to_string(po.exit_code));
        if (po.cancelled) {
            r.cancelled = true;
            r.step = "client prepare";
            r.error = "cancelled";
            return r;
        }
        if (!po.ok) {
            r.step = "client prepare";
            r.error = "OpenWatch client prepare failed (exit " + std::to_string(po.exit_code) + ")";
            return r;
        }
        if (!openwatch_profile_ready(state)) {
            r.step = "client prepare";
            r.error = "OpenWatch client prepare finished but " +
                      wide_to_utf8(join_path(state, L"local\\client_profile.json")) + " was not created.";
            return r;
        }
        if (!profile_matches_game(state, game)) {
            r.step = "client prepare";
            r.error = "OpenWatch client prepare finished but client_profile.json does not match " +
                      wide_to_utf8(game) + ".";
            return r;
        }
    }

    if (!openwatch_data_ready(state)) {
        if (progress) progress(L"Preparing OpenWatch data (first run, a few minutes)...");
        std::wstring cmd = build_data_build_command(ow.exe, game);
        r.last_cmdline = cmd;
        r.log_lines.push_back("run: " + wide_to_utf8(cmd));
        ProcOutcome po = run_process_capture(ow.exe, cmd, ow.dir, state, 0, cancel);
        append_capped(r.output, po.output.data(), po.output.size(), 512 * 1024);
        if (!po.started) {
            r.step = "data build";
            r.error = "OpenWatch data build could not start: " + po.error;
            return r;
        }
        r.ran_data_build = true;
        r.exit_code = po.exit_code;
        r.log_lines.push_back("exit " + std::to_string(po.exit_code));
        if (po.cancelled) {
            r.cancelled = true;
            r.step = "data build";
            r.error = "cancelled";
            return r;
        }
        if (!po.ok) {
            r.step = "data build";
            r.error = "OpenWatch data build failed (exit " + std::to_string(po.exit_code) + ")";
            return r;
        }
        if (!openwatch_data_ready(state)) {
            r.step = "data build";
            r.error = "OpenWatch data build finished but " +
                      wide_to_utf8(join_path(state, L"local\\cache\\pack.json")) +
                      " or a non-empty local\\collision is still missing.";
            return r;
        }
    }
    r.ok = true;
    return r;
}

// ---------------------------------------------------------------------------
// Native importer
// ---------------------------------------------------------------------------

ImportResult run_import_native(const std::wstring& base, const Config& cfg, const std::wstring& prp_path,
                               const ImportOptions& opt) {
    (void)cfg;
    ImportResult res;
    res.cmdline = L"built-in importer";
    auto fail = [&](int code, const std::string& msg) {
        res.exit_code = code;
        res.ok = false;
        res.error = utf8_to_wide(msg);
        return res;
    };

    std::wstring state_dir = opt.state_dir.empty() ? join_path(base, L"state") : opt.state_dir;
    std::wstring replays_dir = join_path(state_dir, L"local\\replays");
    std::wstring index_path = join_path(replays_dir, L"index.json");
    std::wstring admin_file = join_path(state_dir, L"local\\admin.json");

    // Validate options that mirror the Python CLI choices.
    if (!(opt.instance == 1 || opt.instance == 2 || opt.instance == 7 || opt.instance == 9 || opt.instance == 11))
        return fail(2, "import: --instance must be one of 1, 2, 7, 9, 11");
    if (!(opt.team == 1 || opt.team == 2)) return fail(2, "import: --team must be 1 or 2");
    if (!(opt.winner == -1 || opt.winner == 0 || opt.winner == 1 || opt.winner == 2))
        return fail(2, "import: --winner must be -1, 0, 1 or 2");

    std::wstring prp = prp_path;
    if (prp.empty() || !file_exists(prp)) return fail(2, "import: --prp " + wide_to_utf8(prp) + ": no such file");

    std::vector<std::string> notes;
    ReelInfo info;
    std::string rerr;
    if (!read_reel(prp, info, rerr)) return fail(2, "import: " + rerr);
    {
        auto mn = manifest_notes(prp, info);
        notes.insert(notes.end(), mn.begin(), mn.end());
    }

    if (info.match[0] == 0 && info.match[1] == 0) {
        if (trim_w(opt.match).empty())
            return fail(2, "import: " + wide_to_utf8(prp) +
                               ": the header's instance_id (0x38..0x47) is zero, so there is no match UUID to list it "
                               "under; pass --match <16 hex>-<16 hex>");
        uint64_t wanted[2] = {0, 0};
        std::string merr;
        if (!parse_match_arg(opt.match, wanted, merr)) return fail(2, "import: " + merr);
        info.match[0] = wanted[0];
        info.match[1] = wanted[1];
    } else if (!trim_w(opt.match).empty()) {
        uint64_t wanted[2] = {0, 0};
        std::string merr;
        if (!parse_match_arg(opt.match, wanted, merr)) return fail(2, "import: " + merr);
        if (wanted[0] != info.match[0] || wanted[1] != info.match[1])
            return fail(2, "import: --match " + match_label(wanted) + " differs from the header's instance_id " +
                               match_label(info.match) + "; use the header id (or omit --match)");
    }

    if (info.mode_guid == kModePracticeRange || info.mode_guid == kModeTutorial) {
        char mb[32];
        _snprintf_s(mb, sizeof(mb), _TRUNCATE, "0x%016llx", (unsigned long long)info.mode_guid);
        std::string msg = wide_to_utf8(prp) + ": mode " + mb +
                          " is Practice Range/Tutorial. OpenWatch never files training recordings in the store "
                          "(handlers/replays.go:577-580) and Store.Recent() does not list them as recent rows "
                          "(store.go:448-465), so it would not appear in Career > Replays.";
        if (!opt.allow_training) return fail(2, "import: " + msg + " Pass --allow-training to import it anyway.");
        notes.push_back(msg + " Imported with --allow-training; it will likely stay hidden.");
    }

    if (info.first_player_keyframe > 0) {
        char nb[512];
        _snprintf_s(nb, _countof(nb), _TRUNCATE,
                    "OpenWatch's stream builder will start the served stream at frame index %zu (%.3f s in): "
                    "BuildStream -> firstPlayerKeyframe picks the first snapshot whose record count exceeds frame 0's "
                    "%u (internal/replays/stream.go:156-175). Served: %zu chunk(s), %.3f s of the file's %.3f s.",
                    info.first_player_keyframe, info.skipped_seconds, info.first_snapshot_records, info.stream_chunks,
                    info.stream_seconds, info.total_seconds);
        notes.push_back(nb);
    }

    AccountInfo acct;
    std::string aerr;
    if (!resolve_account(state_dir, opt, acct, aerr)) return fail(2, "import: " + aerr);
    for (const auto& n : acct.notes) notes.push_back(n);

    res.stale_admin = file_exists(admin_file);
    res.used_allow_running = res.stale_admin && opt.allow_running;
    if (res.stale_admin) {
        std::string msg = wide_to_utf8(admin_file) +
                          " exists, so an OpenWatch server appears to be running on this state folder. A running server "
                          "holds index.json in memory and overwrites external edits on its next store write, and it "
                          "reads index.json only at startup. Stop the server, import, then start it again.";
        if (!opt.allow_running)
            return fail(3, "import: " + msg +
                               " Pass --allow-running only if you know the server is stopped (stale admin.json).");
        notes.push_back("WARNING: --allow-running given while local/admin.json exists; restart the server after importing.");
    }

    JValue ix;
    std::string orig_raw;
    bool orig_existed = false;
    std::string ierr;
    if (!load_index(index_path, ix, orig_raw, orig_existed, ierr)) return fail(2, "import: " + ierr);
    JValue* replays = ix.get("replays");
    if (!replays || replays->type != JValue::Array) return fail(2, "import: index.json 'replays' is not a list");

    std::vector<const JValue*> duplicates;
    std::set<std::string> used_files;
    for (const auto& e : replays->arr) {
        uint64_t ma = 0, mb = 0;
        if (entry_match(e, ma, mb) && ma == info.match[0] && mb == info.match[1]) duplicates.push_back(&e);
        if (e.type == JValue::Object) {
            const JValue* f = e.get("file");
            if (f && f->type == JValue::String) used_files.insert(f->s);
        }
    }
    if (!duplicates.empty() && !opt.replace) {
        std::string old_file = "?";
        if (duplicates[0]->type == JValue::Object) {
            const JValue* f = duplicates[0]->get("file");
            if (f && f->type == JValue::String) old_file = f->s;
        }
        return fail(2, "import: the store already has an entry for match " + match_label(info.match) + " (file " +
                           old_file + "); pass --replace to replace it");
    }

    std::string file_name = new_replay_file_name(replays_dir, used_files);
    if (file_name.empty()) return fail(2, "import: could not find a free random replay file name");

    int64_t end_epoch = 0;
    if (!trim_w(opt.when).empty()) {
        std::string werr;
        if (!parse_iso_utc(opt.when, end_epoch, werr))
            return fail(2, "import: --when '" + wide_to_utf8(opt.when) + "': not an ISO-8601 time (" + werr + ")");
    } else {
        end_epoch = (int64_t)time(nullptr);
    }
    double seconds = std::nearbyint(info.total_seconds * 1000.0) / 1000.0;
    int64_t start_epoch = (int64_t)std::floor((double)end_epoch - seconds);

    JValue entry = JValue::make_object();
    {
        JValue match = JValue::make_array();
        match.arr.push_back(JValue::uinteger(info.match[0]));
        match.arr.push_back(JValue::uinteger(info.match[1]));
        entry.set("match", std::move(match));
    }
    entry.set("file", JValue::string(file_name));
    entry.set("bytes", JValue::uinteger(info.size));
    entry.set("map", JValue::uinteger(info.map_guid));
    entry.set("mode", JValue::uinteger(info.mode_guid));
    entry.set("instance", JValue::integer(opt.instance));
    entry.set("start", JValue::string(iso_utc_from_epoch(start_epoch)));
    entry.set("end", JValue::string(iso_utc_from_epoch(end_epoch)));
    entry.set("seconds", JValue::real(seconds));
    entry.set("winner", JValue::integer(opt.winner));
    {
        JValue players = JValue::make_array();
        JValue p = JValue::make_object();
        p.set("account", JValue::uinteger(acct.id));
        p.set("name", JValue::string(acct.display));
        p.set("team", JValue::integer(opt.team));
        players.arr.push_back(std::move(p));
        entry.set("players", std::move(players));
    }

    static const char* kInstanceNames[] = {"", "Unranked", "Custom Game", "", "", "", "", "VS AI", "", "Ranked", "",
                                           "Ruleset"};
    const char* inst_name = (opt.instance >= 0 && opt.instance <= 11) ? kInstanceNames[opt.instance] : "";
    char summary[1024];
    std::string out;
    _snprintf_s(summary, sizeof(summary), _TRUNCATE,
                "replay: %s (%llu bytes, frames=%zu, snapshots=%zu, duration=%.3f s, flags=0x%02x)",
                wide_to_utf8(prp).c_str(), (unsigned long long)info.size, info.frames, info.snapshots,
                info.total_seconds, (unsigned)info.flags);
    append_std_line(out, summary);
    _snprintf_s(summary, sizeof(summary), _TRUNCATE,
                "header: match=%s map=0x%016llx mode=0x%016llx build=%u tickMS=%u stepMS=%u",
                match_label(info.match).c_str(), (unsigned long long)info.map_guid, (unsigned long long)info.mode_guid,
                info.build, info.tick_ms, info.step_ms);
    append_std_line(out, summary);
    _snprintf_s(summary, sizeof(summary), _TRUNCATE,
                "stream: BuildStream serves from frame index %zu -> %zu frames, %zu chunks, %.3f s",
                info.first_player_keyframe, info.stream_frames, info.stream_chunks, info.stream_seconds);
    append_std_line(out, summary);
    append_std_line(out, "account: login='" + acct.login + "' display='" + acct.display + "' id=" +
                             std::to_string(acct.id) + " (0x" +
                             [&] {
                                 char hb[32];
                                 _snprintf_s(hb, sizeof(hb), _TRUNCATE, "%llx", (unsigned long long)acct.id);
                                 return std::string(hb);
                             }() +
                             ") [" + acct.source + "]");
    _snprintf_s(summary, sizeof(summary), _TRUNCATE, "winner=%d instance=%d (%s) team=%d", opt.winner, opt.instance,
                inst_name, opt.team);
    append_std_line(out, summary);
    append_std_line(out, "state: " + wide_to_utf8(state_dir));
    append_std_line(out, "store: " + wide_to_utf8(replays_dir) + " (index " +
                             (orig_existed ? "exists" : "will be created") + ", " +
                             std::to_string(replays->arr.size()) + " existing entries)");
    for (const auto& n : notes) append_std_line(out, "note: " + n);

    if (opt.dry_run) {
        append_std_line(out, "index entry (planned, not written):");
        append_std_line(out, json_dump(entry, 2));
        append_std_line(out, "dry-run: no files were written");
        res.output = out;
        res.exit_code = 0;
        res.ok = true;
        res.cmdline = L"built-in importer (dry-run)";
        return res;
    }

    if (!ensure_dir(replays_dir)) return fail(1, "import: cannot create " + wide_to_utf8(replays_dir));
    std::wstring dest = join_path(replays_dir, utf8_to_wide(file_name));
    res.copied_path = dest;
    std::string cerr;
    if (!copy_file_atomic(prp, dest, info.size, cerr)) return fail(1, "import: " + cerr);

    // Build new replays list: remove replaced entries, append the new entry.
    JValue kept = JValue::make_array();
    std::vector<std::string> old_files;
    for (const auto& e : replays->arr) {
        uint64_t ma = 0, mb = 0;
        if (entry_match(e, ma, mb) && ma == info.match[0] && mb == info.match[1]) {
            if (e.type == JValue::Object) {
                const JValue* f = e.get("file");
                if (f && f->type == JValue::String) old_files.push_back(f->s);
            }
            continue;
        }
        kept.arr.push_back(e);
    }
    kept.arr.push_back(entry);
    ix.set("replays", std::move(kept));

    std::wstring backup_name;
    std::string werr;
    if (!write_index_atomic(replays_dir, index_path, ix, orig_raw, orig_existed, backup_name, werr)) {
        DeleteFileW(dest.c_str());
        bool changed = werr.find("changed on disk") != std::string::npos;
        return fail(changed ? 2 : 1, "import: " + werr);
    }

    // On --replace, remove old unreferenced store files with valid random names.
    std::set<std::string> referenced;
    const JValue* new_replays = ix.get("replays");
    if (new_replays && new_replays->type == JValue::Array) {
        for (const auto& e : new_replays->arr) {
            if (e.type != JValue::Object) continue;
            const JValue* f = e.get("file");
            if (f && f->type == JValue::String) referenced.insert(f->s);
        }
    }
    std::vector<std::string> removed_old;
    for (const auto& old : old_files) {
        if (old == file_name || referenced.count(old) || !is_random_prp_name(old)) continue;
        std::wstring old_path = join_path(replays_dir, utf8_to_wide(old));
        if (file_exists(old_path) && DeleteFileW(old_path.c_str())) removed_old.push_back(old);
    }

    append_std_line(out, "copied: " + wide_to_utf8(dest));
    append_std_line(out, "index: " + wide_to_utf8(index_path) +
                             (backup_name.empty() ? " (new)" : " (backup: " + wide_to_utf8(backup_name) + ")"));
    if (!removed_old.empty()) {
        std::string s = "removed old replaced file(s): ";
        for (size_t i = 0; i < removed_old.size(); ++i) {
            if (i) s += ", ";
            s += removed_old[i];
        }
        append_std_line(out, s);
    }
    append_std_line(out, "index entry:");
    append_std_line(out, json_dump(entry, 2));
    append_std_line(out, "done: start the OpenWatch server, sign in as the account above, open Career Profile > Replays "
                         "and click VIEW.");
    res.output = out;
    res.exit_code = 0;
    res.ok = true;
    res.backup_path = backup_name;
    res.cmdline = L"built-in importer";
    return res;
}

}  // namespace ct
