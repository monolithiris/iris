// memory.h -- strictly read-only inspection of mygame.exe (OW 1.74 build 104319).
// Only OpenProcess(0x0410 = PROCESS_VM_READ|PROCESS_QUERY_INFORMATION),
// ReadProcessMemory, VirtualQueryEx and Toolhelp32 are used. No write APIs.
#pragma once

#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <atomic>
#include <cstdint>
#include <string>
#include <vector>

#include "json.h"
#include "prp.h"

namespace ct {

constexpr uint64_t kCtlVtableRva = 0x2618A60ull;
constexpr uint64_t kDsVtableRva = 0x2618E58ull;
constexpr DWORD kReadOnlyAccess = 0x0410;  // PROCESS_VM_READ | PROCESS_QUERY_INFORMATION

bool is_canonical_ptr(uint64_t p);

struct SnapRegion {
    uint64_t base = 0;
    uint64_t size = 0;
    uint64_t offset = 0;
};

struct Target {
    DWORD pid = 0;
    HANDLE h = nullptr;
    DWORD access = 0;
    uint64_t base = 0;
    uint64_t image_size = 0;
    // Offline memory snapshot diagnostics (optional, read-only): <dir>/<name>.bin + <name>_regions.json
    bool is_snapshot = false;
    HANDLE snap_file = nullptr;
    std::vector<SnapRegion> snap_regions;

    Target() = default;
    ~Target();
    Target(const Target&) = delete;
    Target& operator=(const Target&) = delete;

    // module_name is the configured game executable's file name (e.g. mygame.exe or Overwatch.exe).
    bool open(DWORD pid_, const std::wstring& module_name, std::wstring* err = nullptr);
    bool open_snapshot(const std::wstring& name, const std::wstring& snapshot_dir, uint64_t base_override,
                       std::wstring* err = nullptr);
    void close();
    bool read(uint64_t addr, void* buf, size_t size) const;
    std::string read_bytes(uint64_t addr, size_t size) const;
    bool read_u32(uint64_t addr, uint32_t& out) const;
    bool read_u64(uint64_t addr, uint64_t& out) const;
    bool read_f64(uint64_t addr, double& out) const;
};

std::vector<DWORD> find_processes(const std::wstring& exe_name);
bool find_module(DWORD pid, const std::wstring& module_name, uint64_t& base, uint64_t& size);
std::string read_cstring(const Target& t, uint64_t addr, size_t maxlen);

struct ScanStats {
    size_t regions = 0;
    double mb = 0.0;
    double sec = 0.0;
    int vtable_hits = 0;
    int controllers = 0;
};
std::vector<uint64_t> scan_controllers(const Target& t, ScanStats& stats, const std::atomic<bool>* cancel = nullptr);

struct LiveChunk {
    ChunkMeta meta;
    uint64_t obj = 0;
    uint32_t state = 0;
    uint64_t stream = 0;
};

struct ControllerInfo {
    bool valid = false;  // vtable verified and controller struct readable
    uint64_t ctl = 0;
    uint32_t status = 0;
    uint64_t session = 0;
    uint64_t stream = 0;
    std::string source;
    std::string kind = "idle";  // idle | local-file | no-datasource | unsupported-datasource | http-chunks | initializing
    bool active = false;
    bool has_header = false;
    PrpHeader header;
    std::string match_id;
    std::string header_raw;
    bool has_duration = false;
    double duration_s = 0.0;
    double clock_s = 0.0;
    uint64_t data_source = 0;
    bool has_ds_vtable = false;
    uint64_t ds_vtable_rva = 0;
    std::string ds_base_str;
    bool has_chunks = false;
    size_t chunk_count = 0;
    std::vector<LiveChunk> chunks;
    std::vector<std::string> warnings;
    bool has_manifest = false;
    JValue manifest;
};

bool read_controller_info(const Target& t, uint64_t ctl, ControllerInfo& info);
bool read_decoded_chunk(const Target& t, const LiveChunk& ch, const std::vector<LiveChunk>& all, std::string& out,
                        std::string& err, std::string& warning, StreamInfo* parse_out = nullptr);

// Archiver's expected decoded length for chunk index (advance to next offset, else size-15/-18).
bool expected_decoded_len(const std::vector<ChunkMeta>& chunks, size_t index, uint64_t& out);

}  // namespace ct
