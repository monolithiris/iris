// memory.cpp -- strictly read-only mygame.exe inspection.
#include "memory.h"

#include <tlhelp32.h>

#include <algorithm>
#include <cstdio>
#include <cstring>

#include "util.h"

namespace ct {

namespace {

// Controller (ReplayController, vtable RVA 0x2618a60)
constexpr size_t kCtlOffSource = 0x18;
constexpr size_t kCtlOffSession = 0xD8;
constexpr size_t kCtlOffStream = 0xE0;
constexpr size_t kCtlOffStatus = 0xF8;
constexpr size_t kCtlSize = 0x188;

// 0x280 replay wrapper / session object (ctl+0xd8)
constexpr size_t kSessHeader = 0x20;
constexpr size_t kSessDataSource = 0x1F8;
constexpr size_t kSessDuration = 0x258;
constexpr size_t kSessClock = 0x260;

// data source object (session+0x1f8)
constexpr size_t kDsBaseStr = 0x10;
constexpr size_t kDsChunkArray = 0x48;
constexpr size_t kDsChunkCount = 0x50;
constexpr size_t kDsChunkCap = 0x58;
constexpr size_t kDsSize = 0xC0;

// chunk object (0x100 bytes)
constexpr size_t kChunkHashPtr = 0x00;
constexpr size_t kChunkOffset = 0x20;
constexpr size_t kChunkTime = 0x28;
constexpr size_t kChunkEnd = 0x30;
constexpr size_t kChunkSize = 0x38;
constexpr size_t kChunkKfPtr = 0x40;
constexpr size_t kChunkKfCount = 0x48;
constexpr size_t kChunkHashRaw = 0xD0;
constexpr size_t kChunkState = 0xF0;
constexpr size_t kChunkStream = 0xF8;
constexpr size_t kChunkObjSize = 0x100;

// stream descriptor (chunk+0xf8)
constexpr size_t kDescLength = 0x1C;
constexpr size_t kDescPos = 0x20;
constexpr size_t kDescBuffer = 0x28;

inline uint32_t rd32(const uint8_t* p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}
inline uint64_t rd64(const uint8_t* p) { return (uint64_t)rd32(p) | ((uint64_t)rd32(p + 4) << 32); }
inline double rdf64(const uint8_t* p) {
    double d;
    memcpy(&d, p, 8);
    return d;
}

bool is_remote_source(const std::string& source) {
    std::string sl = lower_s(source);
    if (sl.find("manifest.json") != std::string::npos) return true;
    return starts_with_icase(sl, "http://") || starts_with_icase(sl, "https://") || starts_with_icase(sl, "r/") ||
           starts_with_icase(sl, "tournament://");
}

std::string trim_ws(const std::string& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == ' ' || s[a] == '\t' || s[a] == '\r' || s[a] == '\n')) ++a;
    while (b > a && (s[b - 1] == ' ' || s[b - 1] == '\t' || s[b - 1] == '\r' || s[b - 1] == '\n')) --b;
    return s.substr(a, b - a);
}

bool read_chunk_object(const Target& t, uint64_t obj, size_t index, LiveChunk& out, std::vector<std::string>& warnings) {
    if (!is_canonical_ptr(obj)) return false;
    std::string raw = t.read_bytes(obj, kChunkObjSize);
    if (raw.size() < kChunkObjSize) return false;
    const uint8_t* p = (const uint8_t*)raw.data();
    std::string hash;
    uint64_t hp = rd64(p + kChunkHashPtr);
    if (hp > 0x10000 && hp < 0x7FFFFFFFFFFFull) {
        std::string s = lower_s(trim_ws(read_cstring(t, hp, 80)));
        if (is_hex64(s)) hash = s;
    }
    if (hash.empty()) {
        hash = hex_encode(p + kChunkHashRaw, 32);
    }
    if (!is_hex64(hash)) {
        char b[96];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "chunk %zu: unreadable hash at obj 0x%llx", index,
                    (unsigned long long)obj);
        warnings.push_back(b);
        return false;
    }
    LiveChunk c;
    c.obj = obj;
    c.meta.index = index;
    c.meta.hash = hash;
    c.meta.offset = rd64(p + kChunkOffset);
    c.meta.time = rdf64(p + kChunkTime);
    c.meta.end = rdf64(p + kChunkEnd);
    c.meta.size = rd64(p + kChunkSize);
    uint64_t kf_ptr = rd64(p + kChunkKfPtr);
    uint32_t kf_count = rd32(p + kChunkKfCount);
    if (kf_count > 0 && kf_count <= kMaxKeyframes && is_canonical_ptr(kf_ptr)) {
        std::string kd = t.read_bytes(kf_ptr, (size_t)kf_count * 16);
        if (kd.size() == (size_t)kf_count * 16) {
            c.meta.keyframes.reserve(kf_count);
            for (uint32_t k = 0; k < kf_count; ++k) {
                Keyframe kf;
                kf.t = rdf64((const uint8_t*)kd.data() + (size_t)k * 16);
                kf.o = rd64((const uint8_t*)kd.data() + (size_t)k * 16 + 8);
                c.meta.keyframes.push_back(kf);
            }
        } else {
            char b[96];
            _snprintf_s(b, sizeof(b), _TRUNCATE, "chunk %zu: keyframe vector unreadable", index);
            warnings.push_back(b);
        }
    }
    c.state = rd32(p + kChunkState);
    uint64_t st = rd64(p + kChunkStream);
    c.stream = is_canonical_ptr(st) ? st : 0;
    out = std::move(c);
    return true;
}

}  // namespace

bool is_canonical_ptr(uint64_t p) { return p > 0x10000 && p < 0x7FFFFFFFFFFFull && (p % 8) == 0; }

Target::~Target() { close(); }

void Target::close() {
    if (h) {
        CloseHandle(h);
        h = nullptr;
    }
    if (snap_file) {
        CloseHandle(snap_file);
        snap_file = nullptr;
    }
    is_snapshot = false;
    snap_regions.clear();
}

bool Target::open(DWORD pid_, const std::wstring& module_name, std::wstring* err) {
    close();
    pid = pid_;
    base = 0;
    image_size = 0;
    access = kReadOnlyAccess;
    h = OpenProcess(kReadOnlyAccess, FALSE, pid);
    if (!h) {
        if (err) *err = L"OpenProcess(0x0410) failed, error " + std::to_wstring(GetLastError());
        return false;
    }
    if (!find_module(pid, module_name, base, image_size) || !base) {
        if (err) *err = L"module " + module_name + L" not found in target module list";
        close();
        return false;
    }
    return true;
}

// Offline diagnostic source: a memory snapshot (<name>.bin + <name>_regions.json,
// same layout as replay_archiver.py SnapshotSource). Never touches a live process.
bool Target::open_snapshot(const std::wstring& name, const std::wstring& snapshot_dir, uint64_t base_override,
                           std::wstring* err) {
    close();
    is_snapshot = true;
    pid = 0;
    access = 0;
    base = base_override;
    image_size = 0;
    std::wstring idx_path = join_path(snapshot_dir, name + L"_regions.json");
    std::wstring bin_path = join_path(snapshot_dir, name + L".bin");
    std::string raw;
    if (!read_file(idx_path, raw)) {
        if (err) *err = L"snapshot regions file not found: " + idx_path;
        close();
        return false;
    }
    JValue j;
    std::string perr;
    if (!json_parse(raw, j, perr) || j.type != JValue::Array) {
        if (err) *err = L"snapshot regions JSON invalid: " + utf8_to_wide(perr);
        close();
        return false;
    }
    snap_regions.reserve(j.arr.size());
    for (const JValue& e : j.arr) {
        if (e.type != JValue::Array || e.arr.size() < 3) continue;
        SnapRegion r;
        r.base = e.arr[0].u64_or(0);
        r.size = e.arr[1].u64_or(0);
        r.offset = e.arr[2].u64_or(0);
        snap_regions.push_back(r);
    }
    std::sort(snap_regions.begin(), snap_regions.end(),
              [](const SnapRegion& a, const SnapRegion& b) { return a.base < b.base; });
    snap_file = CreateFileW(bin_path.c_str(), GENERIC_READ, FILE_SHARE_READ, nullptr, OPEN_EXISTING,
                            FILE_ATTRIBUTE_NORMAL | FILE_FLAG_RANDOM_ACCESS, nullptr);
    if (snap_file == INVALID_HANDLE_VALUE) {
        snap_file = nullptr;
        if (err) *err = L"snapshot bin file not found: " + bin_path;
        close();
        return false;
    }
    return true;
}

bool Target::read(uint64_t addr, void* buf, size_t size) const {
    if (addr == 0 || size == 0) return false;
    if (is_snapshot) {
        if (!snap_file) return false;
        auto it = std::upper_bound(snap_regions.begin(), snap_regions.end(), addr,
                                   [](uint64_t a, const SnapRegion& r) { return a < r.base; });
        if (it == snap_regions.begin()) return false;
        --it;
        if (addr < it->base || addr + size > it->base + it->size) return false;
        LARGE_INTEGER off;
        off.QuadPart = (LONGLONG)(it->offset + (addr - it->base));
        OVERLAPPED ov{};
        ov.Offset = off.LowPart;
        ov.OffsetHigh = off.HighPart;
        DWORD got = 0;
        if (!ReadFile(snap_file, buf, (DWORD)size, &got, &ov) || got != size) return false;
        return true;
    }
    if (!h) return false;
    SIZE_T got = 0;
    if (!ReadProcessMemory(h, (LPCVOID)(uintptr_t)addr, buf, size, &got)) return false;
    return got == size;
}

std::string Target::read_bytes(uint64_t addr, size_t size) const {
    std::string out;
    if (addr == 0 || size == 0) return out;
    out.resize(size);
    if (is_snapshot) {
        if (!read(addr, &out[0], size)) {
            out.clear();
            return out;
        }
        return out;
    }
    if (!h) {
        out.clear();
        return out;
    }
    SIZE_T got = 0;
    if (!ReadProcessMemory(h, (LPCVOID)(uintptr_t)addr, &out[0], size, &got)) {
        out.clear();
        return out;
    }
    out.resize(got);
    return out;
}

bool Target::read_u32(uint64_t addr, uint32_t& out) const {
    uint8_t b[4];
    if (!read(addr, b, 4)) return false;
    out = rd32(b);
    return true;
}

bool Target::read_u64(uint64_t addr, uint64_t& out) const {
    uint8_t b[8];
    if (!read(addr, b, 8)) return false;
    out = rd64(b);
    return true;
}

bool Target::read_f64(uint64_t addr, double& out) const {
    uint8_t b[8];
    if (!read(addr, b, 8)) return false;
    out = rdf64(b);
    return true;
}

std::vector<DWORD> find_processes(const std::wstring& exe_name) {
    std::vector<DWORD> out;
    HANDLE snap = CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0);
    if (snap == INVALID_HANDLE_VALUE) return out;
    PROCESSENTRY32W pe{};
    pe.dwSize = sizeof(pe);
    if (Process32FirstW(snap, &pe)) {
        do {
            if (iequals_w(pe.szExeFile, exe_name)) out.push_back(pe.th32ProcessID);
        } while (Process32NextW(snap, &pe));
    }
    CloseHandle(snap);
    std::sort(out.begin(), out.end());
    return out;
}

bool find_module(DWORD pid, const std::wstring& module_name, uint64_t& base, uint64_t& size) {
    base = 0;
    size = 0;
    HANDLE snap = CreateToolhelp32Snapshot(TH32CS_SNAPMODULE | TH32CS_SNAPMODULE32, pid);
    if (snap == INVALID_HANDLE_VALUE) return false;
    MODULEENTRY32W me{};
    me.dwSize = sizeof(me);
    bool found = false;
    if (Module32FirstW(snap, &me)) {
        do {
            if (iequals_w(me.szModule, module_name)) {
                base = (uint64_t)(uintptr_t)me.modBaseAddr;
                size = me.modBaseSize;
                found = true;
                break;
            }
        } while (Module32NextW(snap, &me));
    }
    CloseHandle(snap);
    return found;
}

std::string read_cstring(const Target& t, uint64_t addr, size_t maxlen) {
    if (!(addr > 0x10000 && addr < 0x7FFFFFFFFFFFull)) return std::string();
    std::string d = t.read_bytes(addr, maxlen);
    if (d.empty()) return std::string();
    size_t z = d.find('\0');
    if (z != std::string::npos) d.resize(z);
    return latin1_to_utf8(d);
}

std::vector<uint64_t> scan_controllers(const Target& t, ScanStats& stats, const std::atomic<bool>* cancel) {
    stats = ScanStats{};
    std::vector<uint64_t> hits;
    uint64_t vt = t.base + kCtlVtableRva;
    uint8_t vt_bytes[8];
    for (int i = 0; i < 8; ++i) vt_bytes[i] = (uint8_t)(vt >> (8 * i));

    LARGE_INTEGER freq{}, t0{};
    QueryPerformanceFrequency(&freq);
    QueryPerformanceCounter(&t0);

    uint64_t total_bytes = 0;
    std::string carry;
    uint64_t carry_addr = 0;
    const size_t kBlock = 4u * 1024 * 1024;

    // Committed, readable private/mapped regions (same filter as replay_archiver.py).
    std::vector<std::pair<uint64_t, uint64_t>> wanted;
    if (t.is_snapshot) {
        for (const auto& r : t.snap_regions) wanted.emplace_back(r.base, r.size);
    } else {
        uint64_t addr = 0x10000;
        MEMORY_BASIC_INFORMATION mbi{};
        while (addr < 0x7FFFFFFFFFFFull) {
            if (cancel && cancel->load()) break;
            SIZE_T q = VirtualQueryEx(t.h, (LPCVOID)(uintptr_t)addr, &mbi, sizeof(mbi));
            if (q == 0) break;
            uint64_t rbase = (uint64_t)(uintptr_t)mbi.BaseAddress;
            uint64_t rsize = (uint64_t)mbi.RegionSize;
            if (rsize == 0) break;
            DWORD prot = mbi.Protect & 0xFF;
            bool readable =
                prot == 0x02 || prot == 0x04 || prot == 0x08 || prot == 0x20 || prot == 0x40 || prot == 0x80;
            bool want = mbi.State == MEM_COMMIT && (mbi.Type == MEM_PRIVATE || mbi.Type == MEM_MAPPED) &&
                        readable && !(mbi.Protect & 0x100) && !(mbi.Protect & 0x200);
            if (want) wanted.emplace_back(rbase, rsize);
            uint64_t next = rbase + rsize;
            if (next <= addr) break;
            addr = next;
        }
    }
    stats.regions = wanted.size();

    for (const auto& rg : wanted) {
        if (cancel && cancel->load()) break;
        uint64_t rbase = rg.first, rsize = rg.second;
        carry.clear();
        carry_addr = 0;
        for (uint64_t off = 0; off < rsize;) {
            if (cancel && cancel->load()) break;
            size_t n = (size_t)std::min<uint64_t>(kBlock, rsize - off);
            uint64_t a = rbase + off;
            std::string d = t.read_bytes(a, n);
            off += n;
            if (d.empty()) {
                carry.clear();
                carry_addr = 0;
                continue;
            }
            total_bytes += d.size();
            std::string blob;
            uint64_t blob_base;
            if (!carry.empty()) {
                blob = carry;
                blob += d;
                blob_base = carry_addr;
            } else {
                blob.swap(d);
                blob_base = a;
            }
            size_t first = (size_t)((8 - (blob_base & 7)) & 7);
            const char* bp = blob.data();
            size_t blen = blob.size();
            for (size_t p = first; p + 8 <= blen; p += 8) {
                if (bp[p] == (char)vt_bytes[0] && memcmp(bp + p, vt_bytes, 8) == 0) {
                    if (hits.size() < 64) hits.push_back(blob_base + p);
                }
            }
            if (blen >= 7) {
                carry.assign(bp + blen - 7, 7);
                carry_addr = blob_base + blen - 7;
            } else {
                carry = blob;
                carry_addr = blob_base;
            }
        }
    }

    std::vector<uint64_t> verified;
    uint32_t status = 0;
    uint64_t sess = 0, stream = 0, vt2 = 0;
    for (uint64_t h : hits) {
        if (std::find(verified.begin(), verified.end(), h) != verified.end()) continue;
        if (!t.read_u64(h, vt2) || vt2 != vt) continue;
        if (!t.read_u32(h + kCtlOffStatus, status) || status > 0xFFFF) continue;
        if (!t.read_u64(h + kCtlOffSession, sess)) continue;
        if (sess != 0 && !is_canonical_ptr(sess)) continue;
        if (!t.read_u64(h + kCtlOffStream, stream)) continue;
        if (stream != 0 && !is_canonical_ptr(stream)) continue;
        verified.push_back(h);
    }
    LARGE_INTEGER t1{};
    QueryPerformanceCounter(&t1);
    stats.vtable_hits = (int)hits.size();
    stats.controllers = (int)verified.size();
    stats.mb = (double)total_bytes / 1048576.0;
    stats.sec = freq.QuadPart ? (double)(t1.QuadPart - t0.QuadPart) / (double)freq.QuadPart : 0.0;
    return verified;
}

bool read_controller_info(const Target& t, uint64_t ctl, ControllerInfo& info) {
    info = ControllerInfo{};
    info.ctl = ctl;
    uint64_t vt = 0;
    if (!t.read_u64(ctl, vt) || vt != t.base + kCtlVtableRva) return false;
    std::string raw = t.read_bytes(ctl, kCtlSize);
    if (raw.size() < 0xF9) {
        info = ControllerInfo{};
        return false;
    }
    const uint8_t* p = (const uint8_t*)raw.data();
    info.valid = true;
    info.session = rd64(p + kCtlOffSession);
    info.stream = rd64(p + kCtlOffStream);
    info.status = rd32(p + kCtlOffStatus);

    uint64_t src_ptr = rd64(p + kCtlOffSource);
    std::string source;
    if (src_ptr > 0x10000 && src_ptr < 0x7FFFFFFFFFFFull) {
        std::string body = t.read_bytes(src_ptr, 512);
        if (!body.empty()) {
            size_t z = body.find('\0');
            if (z != std::string::npos) body.resize(z);
            size_t i = 0;
            while (i < body.size() && !((unsigned char)body[i] >= 32 && (unsigned char)body[i] < 127)) ++i;
            body = body.substr(i);
            if (body.size() > 400) body.resize(400);
            source = latin1_to_utf8(body);
        }
    }
    if (source.empty()) {
        std::string inl((const char*)p + kCtlOffSource, 64);
        size_t z = inl.find('\0');
        if (z != std::string::npos) inl.resize(z);
        bool printable = !inl.empty();
        for (unsigned char c : inl)
            if (!(c >= 32 && c < 127)) printable = false;
        if (printable) source = inl;
    }
    info.source = source;

    if (info.session == 0 && info.stream == 0) {
        info.kind = "idle";
        info.active = false;
        return true;
    }

    if (info.session) {
        std::string hdr = t.read_bytes(info.session + kSessHeader, kPrpHeaderSize);
        PrpHeader ph{};
        std::string mid, herr;
        if (hdr.size() < kPrpHeaderSize || !parse_prp_header((const uint8_t*)hdr.data(), hdr.size(), ph, mid, herr)) {
            info.kind = "initializing";
            info.active = false;
            return true;
        }
        info.has_header = true;
        info.header = ph;
        info.match_id = mid;
        info.header_raw = hdr;
        t.read_f64(info.session + kSessDuration, info.duration_s);
        t.read_f64(info.session + kSessClock, info.clock_s);
        info.has_duration = true;
        t.read_u64(info.session + kSessDataSource, info.data_source);
        uint64_t ds = info.data_source;
        bool remote = is_remote_source(source);
        if (!is_canonical_ptr(ds)) {
            info.kind = remote ? "no-datasource" : "local-file";
            info.active = true;
            return true;
        }
        std::string ds_raw = t.read_bytes(ds, kDsSize);
        if (ds_raw.size() < kDsSize) {
            info.kind = "initializing";
            info.active = false;
            return true;
        }
        const uint8_t* dp = (const uint8_t*)ds_raw.data();
        uint64_t ds_vt = rd64(dp);
        info.has_ds_vtable = ds_vt != 0;
        info.ds_vtable_rva = (ds_vt > t.base) ? (ds_vt - t.base) : 0;
        if (info.ds_vtable_rva != kDsVtableRva) {
            char b[128];
            _snprintf_s(b, sizeof(b), _TRUNCATE, "data source vtable RVA 0x%llx != 0x%llx",
                        (unsigned long long)info.ds_vtable_rva, (unsigned long long)kDsVtableRva);
            info.warnings.push_back(b);
        }
        uint64_t arr = rd64(dp + kDsChunkArray);
        uint64_t count = rd64(dp + kDsChunkCount);
        uint64_t cap = rd64(dp + kDsChunkCap);
        info.chunk_count = (size_t)count;
        if (!(is_canonical_ptr(arr) && count >= 1 && count <= kMaxChunks && cap >= count)) {
            info.kind = remote ? "unsupported-datasource" : "local-file";
            info.active = true;
            return true;
        }
        if (info.ds_vtable_rva != kDsVtableRva && !remote) {
            info.kind = "local-file";
            info.active = true;
            return true;
        }
        // Only interpret +0x10 as a string once the object validated as a chunk data source.
        info.ds_base_str = read_cstring(t, rd64(dp + kDsBaseStr), 96);
        std::string ptrs_raw = t.read_bytes(arr, (size_t)count * 8);
        if (ptrs_raw.size() != (size_t)count * 8) {
            info.kind = "initializing";
            info.active = false;
            return true;
        }
        info.chunks.clear();
        info.chunks.reserve((size_t)count);
        for (size_t i = 0; i < (size_t)count; ++i) {
            uint64_t obj = rd64((const uint8_t*)ptrs_raw.data() + i * 8);
            LiveChunk c;
            if (!read_chunk_object(t, obj, i, c, info.warnings)) {
                info.chunks.clear();
                info.kind = "initializing";
                info.active = false;
                return true;
            }
            info.chunks.push_back(std::move(c));
        }
        std::vector<ChunkMeta> metas;
        metas.reserve(info.chunks.size());
        for (const auto& c : info.chunks) metas.push_back(c.meta);
        info.has_chunks = true;
        info.manifest = build_runtime_manifest(info.header, metas);
        info.has_manifest = true;
        info.kind = "http-chunks";
        info.active = true;
        return true;
    }

    // No +0xd8 wrapper session but +0xe0 stream present: local single-file (mode 7).
    if (info.stream) {
        std::string hdr = t.read_bytes(info.stream + kSessHeader, kPrpHeaderSize);
        PrpHeader ph{};
        std::string mid, herr;
        if (hdr.size() >= kPrpHeaderSize && parse_prp_header((const uint8_t*)hdr.data(), hdr.size(), ph, mid, herr)) {
            info.kind = "local-file";
            info.active = true;
            info.has_header = true;
            info.header = ph;
            info.match_id = mid;
            info.header_raw = hdr;
            t.read_f64(info.stream + kSessDuration, info.duration_s);
            t.read_f64(info.stream + kSessClock, info.clock_s);
            info.has_duration = true;
        }
    }
    return true;
}

bool expected_decoded_len(const std::vector<ChunkMeta>& chunks, size_t index, uint64_t& out) {
    if (index >= chunks.size()) return false;
    uint64_t size = chunks[index].size;
    if (index + 1 < chunks.size()) {
        uint64_t cur = chunks[index].offset, nxt = chunks[index + 1].offset;
        if (nxt > cur) {
            out = nxt - cur;
            return true;
        }
    }
    uint64_t overhead = index <= 2 ? 15 : 18;
    if (size < overhead) return false;
    out = size - overhead;
    return true;
}

bool read_decoded_chunk(const Target& t, const LiveChunk& ch, const std::vector<LiveChunk>& all, std::string& out,
                        std::string& err, std::string& warning, StreamInfo* parse_out) {
    out.clear();
    err.clear();
    warning.clear();
    if (ch.state != 3) {
        err = "state=" + std::to_string(ch.state);
        return false;
    }
    uint64_t desc = ch.stream;
    if (!is_canonical_ptr(desc)) {
        err = "invalid stream descriptor ptr";
        return false;
    }
    std::string sd = t.read_bytes(desc, 0x40);
    if (sd.size() < 0x30) {
        err = "unreadable stream descriptor";
        return false;
    }
    const uint8_t* sp = (const uint8_t*)sd.data();
    uint32_t length = rd32(sp + kDescLength);
    uint64_t bufptr = rd64(sp + kDescBuffer);
    if (!(length > 0 && length <= kMaxChunkSize) || !is_canonical_ptr(bufptr)) {
        char b[128];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "implausible descriptor length=%u buf=0x%llx", (unsigned)length,
                    (unsigned long long)bufptr);
        err = b;
        return false;
    }
    if ((uint64_t)length > ch.meta.size) {
        char b[128];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "decoded length %u > manifest size %llu", (unsigned)length,
                    (unsigned long long)ch.meta.size);
        err = b;
        return false;
    }
    std::string data = t.read_bytes(bufptr, length);
    if (data.size() != length) {
        char b[96];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "short buffer read %zu/%u", data.size(), (unsigned)length);
        err = b;
        return false;
    }
    uint32_t state2 = 0;
    if (!t.read_u32(ch.obj + kChunkState, state2) || state2 != 3) {
        err = "chunk state changed during read";
        return false;
    }
    std::vector<ChunkMeta> metas;
    metas.reserve(all.size());
    for (const auto& c : all) metas.push_back(c.meta);
    uint64_t exp = 0;
    if (expected_decoded_len(metas, ch.meta.index, exp) && (uint64_t)length != exp) {
        char b[160];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "decoded len %u != expected %llu (manifest size %llu)", (unsigned)length,
                    (unsigned long long)exp, (unsigned long long)ch.meta.size);
        warning = b;
    }
    StreamInfo ps = parse_record_stream(data);
    if (parse_out) *parse_out = ps;
    if (!ps.ok) {
        err = "decoded buffer is not a valid record stream: " + ps.error;
        return false;
    }
    out = std::move(data);
    return true;
}

}  // namespace ct
