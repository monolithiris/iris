// iris -- small Win32 launcher / read-only replay capture utility.
// util.h: string, path, file (atomic write) and CLI output helpers.
#pragma once

#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <cstdint>
#include <functional>
#include <string>
#include <utility>
#include <vector>

namespace ct {

std::wstring utf8_to_wide(const std::string& s);
std::string wide_to_utf8(const std::wstring& s);
std::string latin1_to_utf8(const std::string& s);
std::wstring lower_w(std::wstring s);
std::string lower_s(std::string s);
bool iequals_w(const std::wstring& a, const std::wstring& b);
bool starts_with_icase(const std::string& s, const char* prefix);

// Paths
std::wstring exe_path();
std::wstring exe_dir();
std::wstring base_dir();  // runtime home: IRIS_HOME, IRIS_HOME, exe_dir with config.json, or Documents\Overwatch\iris
std::wstring runtime_home();  // alias of base_dir (single canonical home resolution)
// Pure home-resolution precedence helper (testable):
//   1) env IRIS_HOME   2) env IRIS_HOME
//   3) exe_dir if <exe_dir>\config.json exists (portable/custom install layout)
//   4) default_home (Documents\Overwatch\iris or legacy fallback)
std::wstring resolve_runtime_home(const std::wstring& exe_dir_path, const std::wstring& env_ct,
                                  const std::wstring& env_iris, const std::wstring& default_home);
std::wstring repo_dir();  // source/build repo: IRIS_REPO, exe dir / its parent if bin, or C:\iris
std::wstring join_path(const std::wstring& a, const std::wstring& b);
std::wstring known_documents_dir();  // CSIDL_PERSONAL fallback USERPROFILE\Documents
std::wstring parent_dir(const std::wstring& path);
std::wstring file_name(const std::wstring& path);
bool is_abs_path(const std::wstring& p);
std::wstring resolve_path(const std::wstring& base, const std::wstring& p);
bool file_exists(const std::wstring& path);
bool dir_exists(const std::wstring& path);
bool ensure_dir(const std::wstring& path);  // recursive
std::wstring temp_dir();
bool remove_tree(const std::wstring& dir);

// Centralized launcher runtime-path layout under one resolved home. The
// environment convention is HOME env (IRIS_HOME or IRIS_HOME) plus the
// standard subfolders: config.json, logs\, data\replays\, state\, capture\,
// screenshots\, temp\, status\. install_dir is <home>\openwatch (installed
// layout; dev repos may still resolve vendor\openwatch separately).
struct RuntimePaths {
    std::wstring home;
    std::wstring config_path;
    std::wstring logs_dir;
    std::wstring data_dir;
    std::wstring replays_dir;
    std::wstring state_dir;
    std::wstring capture_dir;
    std::wstring screenshots_dir;
    std::wstring temp_dir;
    std::wstring status_dir;
};
RuntimePaths runtime_paths(const std::wstring& base, const std::wstring& export_dir_override = L"");

// Environment block for OpenWatch/game child processes so the injected overlay
// resolves the same runtime home (IRIS_HOME + IRIS_HOME) and state/library.
std::vector<wchar_t> build_openwatch_child_env(const std::wstring& home, const std::wstring& state_dir,
                                                const std::wstring& library_dir);

// Clipboard + inline-edit cut helper. Returns true only when the clipboard
// transfer succeeded; cut erases the selection only after a successful
// transfer (pure helper testable with a simulated failure).
bool clipboard_set_text_unicode(HWND owner, const std::wstring& text);
bool clipboard_set_text_unicode_with(HWND owner, const std::wstring& text,
                                     const std::function<bool(HWND, const std::wstring&)>& impl);
bool apply_cut_selection(std::wstring& text, int sel_a, int sel_b, int& caret, int& anchor, bool clipboard_ok);

// Files
bool read_file(const std::wstring& path, std::string& out);
bool write_file_atomic(const std::wstring& path, const void* data, size_t len, std::string* err);

// Hex / time
std::string hex_encode(const uint8_t* data, size_t len);
bool is_hex64(const std::string& s);
bool hex_decode(const std::string& hex, std::vector<uint8_t>& out);
std::string now_iso();
std::string iso_from_unix(int64_t t);
uint64_t now_unix();
double file_mtime_unix(const std::wstring& path);

// Environment block for CreateProcessW(CREATE_UNICODE_ENVIRONMENT): parent environment
// with the given variables replaced/added.
std::vector<wchar_t> make_env_block(const std::vector<std::pair<std::wstring, std::wstring>>& vars);

// CLI output (GUI-subsystem exe: uses inherited stdout or attaches to parent console)
void cli_init();
void cli_out(const std::wstring& s);
void cli_out_utf8(const std::string& s);
void cli_err(const std::wstring& s);

}  // namespace ct
