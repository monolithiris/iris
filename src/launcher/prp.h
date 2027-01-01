// prp.h -- 0xa9-byte .prp header, record-stream validator and assembler.
// Mirrors ow2/tools/replay_archiver.py (parse_prp_header, parse_record_stream,
// build_header_from_manifest, assemble_prp) and OpenWatch internal/replays/stream.go
// manifest generation (section flag cleared, ClientBuild filled when build == 0).
#pragma once
#include <cstdint>
#include <map>
#include <string>
#include <vector>

#include "json.h"

namespace ct {

constexpr size_t kPrpHeaderSize = 0xA9;
constexpr uint32_t kMapTypeTag = 0x08000000u;
constexpr uint32_t kModeTypeTag = 0x02300000u;
constexpr uint32_t kClientBuild = 104319u;
constexpr uint8_t kFlagSection = 0x02;
constexpr size_t kRecordHeaderSize = 20;
constexpr uint32_t kMaxRecordPayload = 0x3FFFECu;
constexpr uint64_t kMaxChunkSize = 64ull * 1024 * 1024;
constexpr size_t kMaxChunks = 4096;
constexpr size_t kMaxKeyframes = 8192;

struct PrpHeader {
    uint32_t magic = 0;
    uint32_t build = 0;
    uint32_t map = 0;
    uint32_t mode = 0;
    uint64_t param = 0;
    uint8_t flags = 0;
    uint32_t tickMS = 0;
    uint32_t stepMS = 0;
    uint64_t team0_color = 0;
    uint64_t team1_color = 0;
    uint32_t seq_lo = 0, seq_hi = 0, src_lo = 0, src_hi = 0;
};

struct Keyframe {
    double t = 0.0;
    uint64_t o = 0;
};

struct ChunkMeta {
    size_t index = 0;
    uint64_t offset = 0;
    double time = 0.0;
    double end = 0.0;
    uint64_t size = 0;
    std::string hash;
    std::vector<Keyframe> keyframes;
};

struct StreamInfo {
    bool ok = false;
    std::string error;
    uint64_t records = 0;
    uint64_t keyframes = 0;
    bool has_first = false;
    uint64_t first_seq = 0;
    uint64_t last_seq = 0;
    double cumulative_time_s = 0.0;
    bool terminated = false;
    size_t bytes = 0;
};

std::string match_id_from_header(const PrpHeader& h);
bool parse_prp_header(const uint8_t* data, size_t len, PrpHeader& h, std::string& match_id, std::string& err);

// ---- Consolidated map/mode ID decoding (v1.4.1) ----------------------------
// Native .prp headers store map/mode in 64-bit fields whose high 32 bits may
// carry a type tag (map 0x08000000, mode 0x02300000) and whose low 32 bits are
// the actual ID. Untagged 32-bit IDs are also valid. All imports/headers use
// these helpers instead of reading raw 64-bit qwords.
struct PrpMapMode {
    bool has_map = false;
    bool has_mode = false;
    uint32_t map = 0;
    uint32_t mode = 0;
};
uint32_t decode_map_mode_id(uint64_t raw);  // masks to low 32 bits (tagged or untagged)
bool is_tagged_map_mode_id(uint64_t raw, bool is_map);
// Safe on short/incomplete buffers: missing magic/fields yield 0/unknown, never out-of-bounds.
PrpMapMode decode_prp_map_mode(const uint8_t* data, size_t len);
PrpMapMode decode_prp_map_mode(const std::string& data);
StreamInfo parse_record_stream(const uint8_t* data, size_t len);
StreamInfo parse_record_stream(const std::string& data);
std::string build_header_from_manifest(const JValue& manifest, bool* ok = nullptr, std::string* err = nullptr);
bool manifest_match_id(const JValue& manifest, std::string& out);
bool get_manifest_chunks(const JValue& manifest, std::vector<ChunkMeta>& out, std::string& err);
JValue build_runtime_manifest(const PrpHeader& hdr, const std::vector<ChunkMeta>& chunks);

struct AssembleReport {
    bool ok = false;
    std::string error;
    size_t chunks = 0;
    size_t total_chunks = 0;
    bool complete = false;
    bool appended_terminator = false;
    uint64_t records = 0;
    uint64_t keyframes = 0;
    uint64_t last_seq = 0;
    double cumulative_time_s = 0.0;
    size_t prp_size = 0;
    std::string prp_sha256;
    StreamInfo parse;
};

bool assemble_prp(const JValue& manifest, const std::map<size_t, std::string>& decoded_by_index, std::string& out,
                  AssembleReport& rep);

}  // namespace ct
