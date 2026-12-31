// iris -- small Win32 launcher / read-only replay capture utility.
// util.h: string, path, file (atomic write) and CLI output helpers.
#pragma once

#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <cstdint>
#include <string>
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
std::wstring base_dir();  // runtime data dir: IRIS_HOME or Documents\Overwatch\iris
std::wstring repo_dir();  // source/build repo: IRIS_REPO, exe dir / its parent if bin, or C:\iris
std::wstring join_path(const std::wstring& a, const std::wstring& b);
std::wstring parent_dir(const std::wstring& path);
std::wstring file_name(const std::wstring& path);
bool is_abs_path(const std::wstring& p);
std::wstring resolve_path(const std::wstring& base, const std::wstring& p);
bool file_exists(const std::wstring& path);
bool dir_exists(const std::wstring& path);
bool ensure_dir(const std::wstring& path);  // recursive
std::wstring temp_dir();
bool remove_tree(const std::wstring& dir);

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
