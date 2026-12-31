// zstdraw.h -- minimal zstd single-frame decoder for raw-block frames
// (OpenWatch internal/replays/stream.go zstdRaw: RFC 8878 frame, magic 28 b5 2f fd,
//  frame header with 4-byte content size + single segment, blocks <= 128 KiB, raw).
// RLE blocks (type 1) are also decoded; compressed blocks (type 2) are rejected
// with a clear error instead of being silently skipped.
#pragma once
#include <cstddef>
#include <cstdint>
#include <string>

namespace ct {

bool zstd_raw_decode(const uint8_t* frame, size_t len, std::string& out, std::string& err);
bool zstd_raw_decode(const std::string& frame, std::string& out, std::string& err);

// Helper used by selftest (not used by capture): produces a raw-block frame like
// OpenWatch's zstdRaw (single segment, 4-byte FCS, <= 128 KiB raw blocks).
std::string zstd_raw_encode(const uint8_t* data, size_t len);

}  // namespace ct
