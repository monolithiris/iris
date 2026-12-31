// zstdraw.cpp
#include "zstdraw.h"

#include <cstring>

namespace ct {

static uint32_t rd_le32(const uint8_t* p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}

bool zstd_raw_decode(const uint8_t* frame, size_t len, std::string& out, std::string& err) {
    out.clear();
    err.clear();
    if (!frame || len < 4) {
        err = "zstd frame too short (no magic)";
        return false;
    }
    uint32_t magic = rd_le32(frame);
    if (magic != 0xFD2FB528u) {
        if ((magic & 0xFFFFFFF0u) == 0x184D2A50u) {
            err = "skippable zstd frame not supported";
        } else {
            char b[64];
            _snprintf_s(b, sizeof(b), _TRUNCATE, "not a zstd frame (magic %08x)", magic);
            err = b;
        }
        return false;
    }
    if (len < 5) {
        err = "truncated zstd frame header";
        return false;
    }
    size_t pos = 4;
    uint8_t fhd = frame[pos++];
    int fcs_flag = (fhd >> 6) & 3;
    bool single_segment = ((fhd >> 5) & 1) != 0;
    bool reserved = ((fhd >> 3) & 1) != 0;
    bool checksum = ((fhd >> 2) & 1) != 0;
    int dict_flag = fhd & 3;
    if (reserved) {
        err = "invalid zstd frame header (reserved bit set)";
        return false;
    }
    if (!single_segment) {
        if (pos >= len) {
            err = "truncated zstd window descriptor";
            return false;
        }
        pos += 1;
    }
    static const size_t kDictSize[4] = {0, 1, 2, 4};
    size_t dict_size = kDictSize[dict_flag];
    if (pos + dict_size > len) {
        err = "truncated zstd dictionary id";
        return false;
    }
    pos += dict_size;
    size_t fcs_size = 0;
    switch (fcs_flag) {
        case 0: fcs_size = single_segment ? 1 : 0; break;
        case 1: fcs_size = 2; break;
        case 2: fcs_size = 4; break;
        case 3: fcs_size = 8; break;
    }
    if (pos + fcs_size > len) {
        err = "truncated zstd frame content size";
        return false;
    }
    bool has_fcs = fcs_size > 0;
    uint64_t fcs = 0;
    if (fcs_size == 1) {
        fcs = frame[pos];
    } else if (fcs_size == 2) {
        fcs = (uint64_t)frame[pos] | ((uint64_t)frame[pos + 1] << 8);
        fcs += 256;
    } else if (fcs_size == 4) {
        fcs = rd_le32(frame + pos);
    } else if (fcs_size == 8) {
        fcs = (uint64_t)rd_le32(frame + pos) | ((uint64_t)rd_le32(frame + pos + 4) << 32);
    }
    pos += fcs_size;
    if (has_fcs && fcs > (uint64_t)64 * 1024 * 1024) {
        err = "zstd frame content size too large";
        return false;
    }
    if (has_fcs) out.reserve((size_t)fcs);

    int block_index = 0;
    for (;;) {
        if (pos + 3 > len) {
            err = "zstd block header cut short";
            return false;
        }
        uint32_t head = (uint32_t)frame[pos] | ((uint32_t)frame[pos + 1] << 8) | ((uint32_t)frame[pos + 2] << 16);
        pos += 3;
        bool last = (head & 1) != 0;
        uint32_t type = (head >> 1) & 3;
        uint32_t n = head >> 3;
        if (type == 0) {  // Raw_Block
            if (n > 128 * 1024) {
                err = "raw zstd block larger than 128 KiB";
                return false;
            }
            if (pos + n > len) {
                err = "raw zstd block truncated";
                return false;
            }
            out.append((const char*)frame + pos, n);
            pos += n;
        } else if (type == 1) {  // RLE_Block
            if (n > 128 * 1024) {
                err = "RLE zstd block larger than 128 KiB";
                return false;
            }
            if (pos + 1 > len) {
                err = "RLE zstd block truncated";
                return false;
            }
            out.append(n, (char)frame[pos]);
            pos += 1;
        } else if (type == 2) {
            char b[160];
            _snprintf_s(b, sizeof(b), _TRUNCATE,
                        "compressed zstd block (type 2) at block %d is not supported; only raw-block frames are handled",
                        block_index);
            err = b;
            return false;
        } else {
            err = "reserved zstd block type 3";
            return false;
        }
        ++block_index;
        if (out.size() > (size_t)128 * 1024 * 1024) {
            err = "zstd output too large";
            return false;
        }
        if (last) break;
    }
    if (checksum) {
        if (pos + 4 > len) {
            err = "zstd content checksum truncated";
            return false;
        }
        err = "zstd content checksum flag not supported";
        return false;
    }
    if (pos != len) {
        err = "trailing bytes after last zstd block";
        return false;
    }
    if (has_fcs && out.size() != fcs) {
        char b[128];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "zstd decoded size %zu != frame content size %llu", out.size(),
                    (unsigned long long)fcs);
        err = b;
        return false;
    }
    return true;
}

bool zstd_raw_decode(const std::string& frame, std::string& out, std::string& err) {
    return zstd_raw_decode((const uint8_t*)frame.data(), frame.size(), out, err);
}

std::string zstd_raw_encode(const uint8_t* data, size_t len) {
    std::string out;
    out.reserve(len + 16 + 3 * (len / (128 * 1024) + 1));
    const uint8_t hdr[9] = {0x28, 0xB5, 0x2F, 0xFD, 0xA0, 0, 0, 0, 0};
    out.append((const char*)hdr, 4);
    out.push_back((char)0xA0);  // FHD: fcs_flag=2 (4 bytes), single_segment=1
    uint32_t sz = (uint32_t)len;
    for (int i = 0; i < 4; ++i) out.push_back((char)((sz >> (8 * i)) & 0xFF));
    if (len == 0) {
        out.push_back(1);
        out.push_back(0);
        out.push_back(0);
        return out;
    }
    for (size_t pos = 0; pos < len; pos += 128 * 1024) {
        size_t end = pos + 128 * 1024 < len ? pos + 128 * 1024 : len;
        uint32_t head = (uint32_t)(end - pos) << 3;
        if (end == len) head |= 1;
        out.push_back((char)(head & 0xFF));
        out.push_back((char)((head >> 8) & 0xFF));
        out.push_back((char)((head >> 16) & 0xFF));
        out.append((const char*)data + pos, end - pos);
    }
    return out;
}

}  // namespace ct
