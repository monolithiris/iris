// util.cpp
#include "util.h"

#include <shlobj.h>

#include <algorithm>
#include <cstdio>
#include <cstring>
#include <ctime>
#include <cwchar>

namespace ct {

std::wstring utf8_to_wide(const std::string& s) {
    if (s.empty()) return std::wstring();
    int n = MultiByteToWideChar(CP_UTF8, 0, s.data(), (int)s.size(), nullptr, 0);
    if (n <= 0) return std::wstring();
    std::wstring out((size_t)n, L'\0');
    MultiByteToWideChar(CP_UTF8, 0, s.data(), (int)s.size(), &out[0], n);
    return out;
}

std::string wide_to_utf8(const std::wstring& s) {
    if (s.empty()) return std::string();
    int n = WideCharToMultiByte(CP_UTF8, 0, s.data(), (int)s.size(), nullptr, 0, nullptr, nullptr);
    if (n <= 0) return std::string();
    std::string out((size_t)n, '\0');
    WideCharToMultiByte(CP_UTF8, 0, s.data(), (int)s.size(), &out[0], n, nullptr, nullptr);
    return out;
}

std::string latin1_to_utf8(const std::string& s) {
    std::string out;
    out.reserve(s.size());
    for (unsigned char c : s) {
        if (c < 0x80) {
            out.push_back((char)c);
        } else {
            out.push_back((char)(0xC0 | (c >> 6)));
            out.push_back((char)(0x80 | (c & 0x3F)));
        }
    }
    return out;
}

std::wstring lower_w(std::wstring s) {
    for (auto& c : s) {
        if (c >= L'A' && c <= L'Z') c = (wchar_t)(c - L'A' + L'a');
    }
    return s;
}

std::string lower_s(std::string s) {
    for (auto& c : s) {
        if (c >= 'A' && c <= 'Z') c = (char)(c - 'A' + 'a');
    }
    return s;
}

bool iequals_w(const std::wstring& a, const std::wstring& b) {
    return lower_w(a) == lower_w(b);
}

bool starts_with_icase(const std::string& s, const char* prefix) {
    size_t n = std::strlen(prefix);
    if (s.size() < n) return false;
    for (size_t i = 0; i < n; ++i) {
        char a = s[i], b = prefix[i];
        if (a >= 'A' && a <= 'Z') a = (char)(a - 'A' + 'a');
        if (b >= 'A' && b <= 'Z') b = (char)(b - 'A' + 'a');
        if (a != b) return false;
    }
    return true;
}

std::wstring exe_path() {
    std::wstring buf(1024, L'\0');
    for (;;) {
        DWORD n = GetModuleFileNameW(nullptr, &buf[0], (DWORD)buf.size());
        if (n == 0) return std::wstring();
        if (n < buf.size()) {
            buf.resize(n);
            return buf;
        }
        buf.resize(buf.size() * 2);
    }
}

std::wstring parent_dir(const std::wstring& path) {
    size_t p = path.find_last_of(L"\\/");
    if (p == std::wstring::npos) return std::wstring();
    if (p == 2 && path[1] == L':') return path.substr(0, 3);
    return path.substr(0, p);
}

std::wstring file_name(const std::wstring& path) {
    size_t p = path.find_last_of(L"\\/");
    if (p == std::wstring::npos) return path;
    return path.substr(p + 1);
}

std::wstring exe_dir() { return parent_dir(exe_path()); }

namespace {

std::wstring read_env_nonempty(const wchar_t* name) {
    DWORD n = GetEnvironmentVariableW(name, nullptr, 0);
    if (n == 0) return std::wstring();
    std::wstring buf((size_t)n, L'\0');
    DWORD got = GetEnvironmentVariableW(name, &buf[0], n);
    if (got == 0 || got >= n) return std::wstring();
    buf.resize(got);
    size_t a = 0, b = buf.size();
    while (a < b && (buf[a] == L' ' || buf[a] == L'\t')) ++a;
    while (b > a && (buf[b - 1] == L' ' || buf[b - 1] == L'\t')) --b;
    buf = buf.substr(a, b - a);
    while (buf.size() > 3 && (buf.back() == L'\\' || buf.back() == L'/')) buf.pop_back();
    return buf;
}

}  // namespace

std::wstring resolve_runtime_home(const std::wstring& exe_dir_path, const std::wstring& env_ct,
                                  const std::wstring& env_iris, const std::wstring& default_home) {
    // 1) explicit home overrides, 2) portable/custom install with config beside exe,
    // 3) default legacy Documents\Overwatch\iris location.
    if (!env_ct.empty()) return env_ct;
    if (!env_iris.empty()) return env_iris;
    if (!exe_dir_path.empty() && file_exists(join_path(exe_dir_path, L"config.json"))) return exe_dir_path;
    if (!default_home.empty()) return default_home;
    return exe_dir_path;
}

std::wstring base_dir() {
    // End-user persistent data lives in Documents\Overwatch\iris by default.
    // Precedence: IRIS_HOME, IRIS_HOME, <exe_dir>\config.json portable/custom
    // install (installer writes /GAMEEXE config there), then default Documents home.
    // Default installed exe_dir == Documents\Overwatch\iris is unchanged.
    std::wstring env_ct = read_env_nonempty(L"IRIS_HOME");
    std::wstring env_iris = read_env_nonempty(L"IRIS_HOME");
    std::wstring d = exe_dir();
    std::wstring default_home;
    wchar_t docs[MAX_PATH];
    if (SUCCEEDED(SHGetFolderPathW(nullptr, CSIDL_PERSONAL, nullptr, 0, docs)) && docs[0]) {
        default_home = join_path(docs, L"Overwatch\\iris");
    } else {
        wchar_t up[MAX_PATH];
        DWORD n = GetEnvironmentVariableW(L"USERPROFILE", up, MAX_PATH);
        if (n > 0 && n < MAX_PATH) {
            default_home = join_path(up, L"Documents\\Overwatch\\iris");
        } else if (iequals_w(file_name(d), L"bin")) {
            std::wstring p = parent_dir(d);
            if (!p.empty()) default_home = p;
        }
        if (default_home.empty()) default_home = d;
    }
    return resolve_runtime_home(d, env_ct, env_iris, default_home);
}

std::wstring runtime_home() { return base_dir(); }

RuntimePaths runtime_paths(const std::wstring& base, const std::wstring& export_dir_override) {
    RuntimePaths p;
    p.home = base;
    p.config_path = join_path(base, L"config.json");
    p.logs_dir = join_path(base, L"logs");
    p.data_dir = join_path(base, L"data");
    p.replays_dir = export_dir_override.empty() ? join_path(p.data_dir, L"replays")
                                                : resolve_path(base, export_dir_override);
    p.state_dir = join_path(base, L"state");
    p.capture_dir = join_path(base, L"capture");
    p.screenshots_dir = join_path(base, L"screenshots");
    p.temp_dir = join_path(base, L"temp");
    p.status_dir = join_path(base, L"status");
    return p;
}

std::wstring repo_dir() {
    // The source/build repo (bin\iris.exe, src\, vendor\openwatch, tools\).
    wchar_t buf[MAX_PATH];
    DWORD n = GetEnvironmentVariableW(L"IRIS_REPO", buf, MAX_PATH);
    if (n > 0 && n < MAX_PATH) return std::wstring(buf);
    std::vector<std::wstring> cands;
    std::wstring d = exe_dir();
    cands.push_back(d);
    if (iequals_w(file_name(d), L"bin")) cands.push_back(parent_dir(d));
    else cands.push_back(parent_dir(d));
    cands.push_back(L"C:\\iris");
    for (const auto& c : cands) {
        if (!c.empty() && file_exists(join_path(c, L"vendor\\openwatch\\go.mod"))) return c;
    }
    return std::wstring();  // no dev repo (installed layout)
}

std::wstring join_path(const std::wstring& a, const std::wstring& b) {
    if (a.empty()) return b;
    if (b.empty()) return a;
    wchar_t last = a.back();
    if (last == L'\\' || last == L'/') return a + b;
    return a + L"\\" + b;
}

std::wstring known_documents_dir() {
    wchar_t docs[MAX_PATH];
    if (SUCCEEDED(SHGetFolderPathW(nullptr, CSIDL_PERSONAL, nullptr, 0, docs)) && docs[0]) return docs;
    wchar_t up[MAX_PATH];
    DWORD n = GetEnvironmentVariableW(L"USERPROFILE", up, MAX_PATH);
    if (n > 0 && n < MAX_PATH) return join_path(up, L"Documents");
    return std::wstring();
}

bool is_abs_path(const std::wstring& p) {
    if (p.size() >= 3 && (p[0] == L'\\' || p[0] == L'/') && p[1] == p[0]) return true;
    if (p.size() >= 2 && p[1] == L':') return true;
    if (!p.empty() && (p[0] == L'\\' || p[0] == L'/')) return true;
    return false;
}

std::wstring resolve_path(const std::wstring& base, const std::wstring& p) {
    if (p.empty()) return std::wstring();
    if (is_abs_path(p)) return p;
    return join_path(base, p);
}

bool file_exists(const std::wstring& path) {
    DWORD a = GetFileAttributesW(path.c_str());
    return a != INVALID_FILE_ATTRIBUTES && !(a & FILE_ATTRIBUTE_DIRECTORY);
}

bool dir_exists(const std::wstring& path) {
    DWORD a = GetFileAttributesW(path.c_str());
    return a != INVALID_FILE_ATTRIBUTES && (a & FILE_ATTRIBUTE_DIRECTORY);
}

bool ensure_dir(const std::wstring& path) {
    if (path.empty()) return false;
    if (dir_exists(path)) return true;
    std::wstring p = parent_dir(path);
    if (!p.empty() && p != path && !dir_exists(p)) {
        if (!ensure_dir(p)) return false;
    }
    if (CreateDirectoryW(path.c_str(), nullptr)) return true;
    return GetLastError() == ERROR_ALREADY_EXISTS;
}

std::wstring temp_dir() {
    wchar_t buf[MAX_PATH + 1];
    DWORD n = GetTempPathW(MAX_PATH, buf);
    if (n == 0 || n > MAX_PATH) return L".";
    std::wstring s(buf, n);
    while (s.size() > 3 && (s.back() == L'\\' || s.back() == L'/')) s.pop_back();
    return s;
}

bool remove_tree(const std::wstring& dir) {
    WIN32_FIND_DATAW fd{};
    std::wstring pat = join_path(dir, L"*");
    HANDLE h = FindFirstFileW(pat.c_str(), &fd);
    if (h == INVALID_HANDLE_VALUE) {
        return RemoveDirectoryW(dir.c_str()) != 0 || GetLastError() == ERROR_FILE_NOT_FOUND;
    }
    bool ok = true;
    do {
        std::wstring name = fd.cFileName;
        if (name == L"." || name == L"..") continue;
        std::wstring full = join_path(dir, name);
        if (fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) {
            if (!remove_tree(full)) ok = false;
        } else {
            if (!DeleteFileW(full.c_str())) ok = false;
        }
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    if (!RemoveDirectoryW(dir.c_str()) && GetLastError() != ERROR_FILE_NOT_FOUND) ok = false;
    return ok;
}

bool clipboard_set_text_unicode(HWND owner, const std::wstring& text) {
    if (!OpenClipboard(owner)) return false;
    bool ok = false;
    if (EmptyClipboard()) {
        size_t bytes = (text.size() + 1) * sizeof(wchar_t);
        HGLOBAL h = GlobalAlloc(GMEM_MOVEABLE, bytes);
        if (h) {
            void* p = GlobalLock(h);
            if (p) {
                memcpy(p, text.c_str(), bytes);
                GlobalUnlock(h);
                if (SetClipboardData(CF_UNICODETEXT, h)) {
                    ok = true;  // system owns h on success
                } else {
                    GlobalFree(h);
                }
            } else {
                GlobalFree(h);
            }
        }
    }
    CloseClipboard();
    return ok;
}

bool clipboard_set_text_unicode_with(HWND owner, const std::wstring& text,
                                     const std::function<bool(HWND, const std::wstring&)>& impl) {
    if (impl) return impl(owner, text);
    return clipboard_set_text_unicode(owner, text);
}

bool apply_cut_selection(std::wstring& text, int sel_a, int sel_b, int& caret, int& anchor, bool clipboard_ok) {
    if (!clipboard_ok) return false;
    int n = (int)text.size();
    int a = std::max(0, std::min(n, std::min(sel_a, sel_b)));
    int b = std::max(0, std::min(n, std::max(sel_a, sel_b)));
    if (b <= a) return false;
    text.erase((size_t)a, (size_t)(b - a));
    caret = a;
    anchor = -1;
    return true;
}

bool read_file(const std::wstring& path, std::string& out) {
    out.clear();
    HANDLE h = CreateFileW(path.c_str(), GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                           nullptr, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return false;
    LARGE_INTEGER sz{};
    if (!GetFileSizeEx(h, &sz) || sz.QuadPart < 0 || sz.QuadPart > (LONGLONG)1024 * 1024 * 1024) {
        CloseHandle(h);
        return false;
    }
    out.resize((size_t)sz.QuadPart);
    size_t done = 0;
    while (done < out.size()) {
        DWORD want = (DWORD)std::min<size_t>(out.size() - done, 1u << 20);
        DWORD got = 0;
        if (!ReadFile(h, &out[done], want, &got, nullptr) || got == 0) {
            CloseHandle(h);
            out.clear();
            return false;
        }
        done += got;
    }
    CloseHandle(h);
    return true;
}

bool write_file_atomic(const std::wstring& path, const void* data, size_t len, std::string* err) {
    std::wstring dir = parent_dir(path);
    if (!dir.empty() && !ensure_dir(dir)) {
        if (err) *err = "cannot create directory " + wide_to_utf8(dir);
        return false;
    }
    static volatile LONG counter = 0;
    LONG seq = InterlockedIncrement(&counter);
    wchar_t tmp[MAX_PATH * 2];
    _snwprintf_s(tmp, _countof(tmp), _TRUNCATE, L"%s.%lu.%ld.tmp", path.c_str(), (unsigned long)GetCurrentProcessId(),
                 (long)seq);
    HANDLE h = CreateFileW(tmp, GENERIC_WRITE, 0, nullptr, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) {
        if (err) *err = "cannot create temp file (err " + std::to_string(GetLastError()) + ")";
        return false;
    }
    const uint8_t* p = (const uint8_t*)data;
    size_t done = 0;
    bool ok = true;
    while (done < len) {
        DWORD want = (DWORD)std::min<size_t>(len - done, 1u << 20);
        DWORD wrote = 0;
        if (!WriteFile(h, p + done, want, &wrote, nullptr) || wrote == 0) {
            ok = false;
            break;
        }
        done += wrote;
    }
    if (ok) ok = FlushFileBuffers(h) != 0;
    DWORD werr = ok ? 0 : GetLastError();
    CloseHandle(h);
    if (!ok) {
        DeleteFileW(tmp);
        if (err) *err = "write failed (err " + std::to_string(werr) + ")";
        return false;
    }
    if (!MoveFileExW(tmp, path.c_str(), MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH)) {
        DWORD e = GetLastError();
        DeleteFileW(tmp);
        if (err) *err = "atomic replace failed (err " + std::to_string(e) + ")";
        return false;
    }
    return true;
}

std::string hex_encode(const uint8_t* data, size_t len) {
    static const char* d = "0123456789abcdef";
    std::string out;
    out.resize(len * 2);
    for (size_t i = 0; i < len; ++i) {
        out[i * 2] = d[data[i] >> 4];
        out[i * 2 + 1] = d[data[i] & 15];
    }
    return out;
}

bool is_hex64(const std::string& s) {
    if (s.size() != 64) return false;
    for (char c : s) {
        if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'))) return false;
    }
    return true;
}

bool hex_decode(const std::string& hex, std::vector<uint8_t>& out) {
    out.clear();
    if (hex.size() % 2) return false;
    out.reserve(hex.size() / 2);
    auto nib = [](char c) -> int {
        if (c >= '0' && c <= '9') return c - '0';
        if (c >= 'a' && c <= 'f') return c - 'a' + 10;
        if (c >= 'A' && c <= 'F') return c - 'A' + 10;
        return -1;
    };
    for (size_t i = 0; i + 1 < hex.size(); i += 2) {
        int a = nib(hex[i]), b = nib(hex[i + 1]);
        if (a < 0 || b < 0) return false;
        out.push_back((uint8_t)((a << 4) | b));
    }
    return true;
}

std::string iso_from_unix(int64_t t) {
    time_t tt = (time_t)t;
    struct tm lt{};
    localtime_s(&lt, &tt);
    char base[64];
    strftime(base, sizeof(base), "%Y-%m-%dT%H:%M:%S", &lt);
    struct tm as_local = lt;
    time_t local_epoch = _mktime64(&as_local);
    time_t as_utc = _mkgmtime(&lt);
    long off = (long)(as_utc - local_epoch);  // local = UTC + off (negative west of Greenwich)
    char sign = off < 0 ? '-' : '+';
    if (off < 0) off = -off;
    int oh = (int)(off / 3600), om = (int)((off % 3600) / 60);
    char buf[96];
    _snprintf_s(buf, _countof(buf), _TRUNCATE, "%s%c%02d:%02d", base, sign, oh, om);
    return std::string(buf);
}

std::string now_iso() { return iso_from_unix((int64_t)time(nullptr)); }
uint64_t now_unix() { return (uint64_t)time(nullptr); }

double file_mtime_unix(const std::wstring& path) {
    WIN32_FILE_ATTRIBUTE_DATA d{};
    if (!GetFileAttributesExW(path.c_str(), GetFileExInfoStandard, &d)) return 0.0;
    ULARGE_INTEGER u{};
    u.LowPart = d.ftLastWriteTime.dwLowDateTime;
    u.HighPart = d.ftLastWriteTime.dwHighDateTime;
    // 100ns intervals since 1601-01-01 -> unix seconds
    return (double)((long double)u.QuadPart / 10000000.0L - 11644473600.0L);
}

std::vector<wchar_t> make_env_block(const std::vector<std::pair<std::wstring, std::wstring>>& vars) {
    std::vector<wchar_t> out;
    std::vector<std::wstring> prefixes;
    for (const auto& kv : vars) prefixes.push_back(lower_w(kv.first) + L"=");
    LPWCH env = GetEnvironmentStringsW();
    if (env) {
        const wchar_t* p = env;
        while (*p) {
            std::wstring s(p);
            p += s.size() + 1;
            std::wstring ls = lower_w(s);
            bool drop = false;
            for (const auto& pre : prefixes) {
                if (ls.rfind(pre, 0) == 0) {
                    drop = true;
                    break;
                }
            }
            if (drop) continue;
            out.insert(out.end(), s.begin(), s.end());
            out.push_back(L'\0');
        }
        FreeEnvironmentStringsW(env);
    }
    for (const auto& kv : vars) {
        std::wstring s = kv.first + L"=" + kv.second;
        out.insert(out.end(), s.begin(), s.end());
        out.push_back(L'\0');
    }
    out.push_back(L'\0');
    return out;
}

std::vector<wchar_t> build_openwatch_child_env(const std::wstring& home, const std::wstring& state_dir,
                                                const std::wstring& library_dir) {
    return make_env_block({{L"OPENWATCH_CONFIG_DIR", state_dir},
                           {L"IRIS_LIBRARY_DIR", library_dir},
                           {L"IRIS_HOME", home},
                           {L"IRIS_HOME", home}});
}

// ---------------------------------------------------------------------------
// CLI output
// ---------------------------------------------------------------------------
static HANDLE g_cli_out = nullptr;
static HANDLE g_cli_err = nullptr;
static bool g_cli_init = false;

static HANDLE open_console_handle(DWORD which) {
    HANDLE h = GetStdHandle(which);
    if (h != nullptr && h != INVALID_HANDLE_VALUE && GetFileType(h) != FILE_TYPE_UNKNOWN) return h;
    if (!g_cli_init) {
        g_cli_init = true;
        AttachConsole(ATTACH_PARENT_PROCESS);
    }
    SECURITY_ATTRIBUTES sa{sizeof(sa), nullptr, TRUE};
    HANDLE c = CreateFileW(L"CONOUT$", GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE, &sa,
                           OPEN_EXISTING, 0, nullptr);
    if (c != INVALID_HANDLE_VALUE) return c;
    return nullptr;
}

void cli_init() {
    if (g_cli_out) return;
    g_cli_out = open_console_handle(STD_OUTPUT_HANDLE);
    g_cli_err = open_console_handle(STD_ERROR_HANDLE);
    if (!g_cli_err) g_cli_err = g_cli_out;
}

static void write_all(HANDLE h, const std::string& s) {
    if (!h || h == INVALID_HANDLE_VALUE) return;
    size_t done = 0;
    while (done < s.size()) {
        DWORD wrote = 0;
        if (!WriteFile(h, s.data() + done, (DWORD)(s.size() - done), &wrote, nullptr) || wrote == 0) break;
        done += wrote;
    }
}

void cli_out_utf8(const std::string& s) {
    if (!g_cli_out && !g_cli_err) cli_init();
    write_all(g_cli_out, s);
}

void cli_out(const std::wstring& s) { cli_out_utf8(wide_to_utf8(s)); }

void cli_err(const std::wstring& s) {
    if (!g_cli_out && !g_cli_err) cli_init();
    write_all(g_cli_err ? g_cli_err : g_cli_out, wide_to_utf8(s));
}

}  // namespace ct
