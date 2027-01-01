// prp.cpp
#include "prp.h"

#include <cmath>
#include <cstdio>
#include <cstring>

#include "sha256.h"
#include "util.h"

namespace ct {

namespace {

inline uint32_t rd32(const uint8_t* p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}
inline uint64_t rd64(const uint8_t* p) { return (uint64_t)rd32(p) | ((uint64_t)rd32(p + 4) << 32); }
inline float rdf32(const uint8_t* p) {
    float f;
    memcpy(&f, p, 4);
    return f;
}
inline double rdf64(const uint8_t* p) {
    double d;
    memcpy(&d, p, 8);
    return d;
}
inline void wr32(uint8_t* p, uint32_t v) {
    p[0] = (uint8_t)(v & 0xFF);
    p[1] = (uint8_t)((v >> 8) & 0xFF);
    p[2] = (uint8_t)((v >> 16) & 0xFF);
    p[3] = (uint8_t)((v >> 24) & 0xFF);
}
inline void wr64(uint8_t* p, uint64_t v) {
    wr32(p, (uint32_t)(v & 0xFFFFFFFFu));
    wr32(p + 4, (uint32_t)(v >> 32));
}

uint64_t field_u64(const JValue* h, const char* key, uint64_t def) {
    if (!h) return def;
    const JValue* v = h->get(key);
    if (!v) return def;
    unsigned long long u;
    if (v->as_u64(u)) return (uint64_t)u;
    return def;
}

}  // namespace

uint32_t decode_map_mode_id(uint64_t raw) { return (uint32_t)(raw & 0xFFFFFFFFull); }

bool is_tagged_map_mode_id(uint64_t raw, bool is_map) {
    if (raw <= 0xFFFFFFFFull) return false;  // legitimate untagged 32-bit ID
    uint32_t hi = (uint32_t)(raw >> 32);
    return hi == (is_map ? kMapTypeTag : kModeTypeTag);
}

PrpMapMode decode_prp_map_mode(const uint8_t* data, size_t len) {
    PrpMapMode r;
    if (!data || len < 4 || memcmp(data, "prp\x09", 4) != 0) return r;
    if (len >= 0x10) {
        uint32_t v = decode_map_mode_id(rd64(data + 0x08));
        if (v != 0) {
            r.has_map = true;
            r.map = v;
        }
    }
    if (len >= 0x18) {
        uint32_t v = decode_map_mode_id(rd64(data + 0x10));
        if (v != 0) {
            r.has_mode = true;
            r.mode = v;
        }
    }
    return r;
}

PrpMapMode decode_prp_map_mode(const std::string& data) {
    return decode_prp_map_mode((const uint8_t*)data.data(), data.size());
}

std::string match_id_from_header(const PrpHeader& h) {
    char buf[64];
    _snprintf_s(buf, sizeof(buf), _TRUNCATE, "%08x%08x-%08x%08x", (unsigned)h.seq_hi, (unsigned)h.seq_lo,
                (unsigned)h.src_hi, (unsigned)h.src_lo);
    return std::string(buf);
}

bool parse_prp_header(const uint8_t* data, size_t len, PrpHeader& h, std::string& match_id, std::string& err) {
    err.clear();
    if (!data || len < kPrpHeaderSize) {
        err = "short header";
        return false;
    }
    if (memcmp(data, "prp\x09", 4) != 0) {
        err = "bad magic";
        return false;
    }
    uint32_t tick = rd32(data + 0x20);
    uint32_t step = rd32(data + 0x24);
    if (tick < 1 || tick > 1000) {
        err = "tickMS out of range";
        return false;
    }
    h = PrpHeader{};
    h.magic = 0x09707270u;
    h.build = rd32(data + 0x04);
    h.map = rd32(data + 0x08);
    h.mode = rd32(data + 0x10);
    h.param = rd64(data + 0x18);
    h.flags = data[0x48];
    h.tickMS = tick;
    h.stepMS = step;
    h.team0_color = rd64(data + 0x28);
    h.team1_color = rd64(data + 0x30);
    h.seq_lo = rd32(data + 0x38);
    h.seq_hi = rd32(data + 0x3C);
    h.src_lo = rd32(data + 0x40);
    h.src_hi = rd32(data + 0x44);
    match_id = match_id_from_header(h);
    return true;
}

StreamInfo parse_record_stream(const uint8_t* data, size_t len) {
    StreamInfo r;
    size_t off = 0;
    uint64_t prev = 0;
    uint64_t nrec = 0, kf = 0;
    double cum = 0.0;
    bool has_first = false;
    uint64_t first_seq = 0, last_seq = 0;
    bool terminated = false;
    auto fail = [&](const std::string& e) {
        r.ok = false;
        r.error = e;
        r.records = nrec;
        r.keyframes = kf;
        r.has_first = has_first;
        r.first_seq = first_seq;
        r.last_seq = last_seq;
        r.cumulative_time_s = cum;
        r.terminated = terminated;
        r.bytes = off;
        return r;
    };
    while (off < len) {
        if (off + kRecordHeaderSize > len) return fail("truncated record header");
        uint32_t seqf = rd32(data + off);
        uint32_t ps = rd32(data + off + 8);
        float td = rdf32(data + off + 16);
        uint64_t seq = (uint64_t)(seqf & 0x7FFFFFFFu);
        if (seq < prev) {
            char b[96];
            _snprintf_s(b, sizeof(b), _TRUNCATE, "sequence regression %llu < %llu", (unsigned long long)seq,
                        (unsigned long long)prev);
            return fail(b);
        }
        if (ps == 0) {
            terminated = true;
            off += kRecordHeaderSize;
            if (off != len) return fail("data after terminator");
            break;
        }
        if (ps > kMaxRecordPayload) {
            char b[96];
            _snprintf_s(b, sizeof(b), _TRUNCATE, "payloadSize too large %u", (unsigned)ps);
            return fail(b);
        }
        if (!(td >= 0.0f && (double)td <= 86400.0)) {
            char b[96];
            _snprintf_s(b, sizeof(b), _TRUNCATE, "bad timeDelta %g", (double)td);
            return fail(b);
        }
        if ((uint64_t)off + kRecordHeaderSize + ps > len) return fail("short payload");
        if (nrec > 0) cum += (double)td;
        if (seqf & 0x80000000u) ++kf;
        if (!has_first) {
            has_first = true;
            first_seq = seq;
        }
        prev = seq;
        last_seq = seq;
        ++nrec;
        off += kRecordHeaderSize + ps;
    }
    if (nrec == 0) return fail("no records");
    r.ok = true;
    r.error.clear();
    r.records = nrec;
    r.keyframes = kf;
    r.has_first = has_first;
    r.first_seq = first_seq;
    r.last_seq = last_seq;
    r.cumulative_time_s = cum;
    r.terminated = terminated;
    r.bytes = off;
    return r;
}

StreamInfo parse_record_stream(const std::string& data) {
    return parse_record_stream((const uint8_t*)data.data(), data.size());
}

bool manifest_match_id(const JValue& manifest, std::string& out) {
    out.clear();
    const JValue* h = manifest.get("header");
    if (!h || h->type != JValue::Object) return false;
    const JValue* iid = h->get("instance_id");
    if (!iid || iid->type != JValue::Object) return false;
    PrpHeader ph{};
    ph.seq_hi = (uint32_t)field_u64(iid, "seq_hi", 0);
    ph.seq_lo = (uint32_t)field_u64(iid, "seq_lo", 0);
    ph.src_hi = (uint32_t)field_u64(iid, "src_hi", 0);
    ph.src_lo = (uint32_t)field_u64(iid, "src_lo", 0);
    out = match_id_from_header(ph);
    return true;
}

bool get_manifest_chunks(const JValue& manifest, std::vector<ChunkMeta>& out, std::string& err) {
    out.clear();
    err.clear();
    const JValue* channels = manifest.get("channels");
    if (!channels || channels->type != JValue::Array || channels->arr.empty()) {
        err = "manifest has no channels";
        return false;
    }
    const JValue& ch0 = channels->arr[0];
    const JValue* chunks = ch0.get("chunks");
    if (!chunks || chunks->type != JValue::Array) {
        err = "manifest channels[0] has no chunks array";
        return false;
    }
    if (chunks->arr.size() > kMaxChunks) {
        err = "manifest has too many chunks";
        return false;
    }
    out.reserve(chunks->arr.size());
    for (size_t i = 0; i < chunks->arr.size(); ++i) {
        const JValue& c = chunks->arr[i];
        if (c.type != JValue::Object) {
            err = "chunk entry is not an object";
            return false;
        }
        ChunkMeta m;
        m.index = i;
        m.offset = field_u64(&c, "offset", 0);
        const JValue* v;
        v = c.get("time");
        m.time = v ? v->dbl_or(0.0) : 0.0;
        v = c.get("end");
        m.end = v ? v->dbl_or(0.0) : 0.0;
        m.size = field_u64(&c, "size", 0);
        v = c.get("hash");
        if (!v || v->type != JValue::String) {
            err = "chunk entry missing hash string";
            return false;
        }
        m.hash = lower_s(v->s);
        const JValue* kfs = c.get("keyframes");
        if (kfs && kfs->type == JValue::Array) {
            if (kfs->arr.size() > kMaxKeyframes) {
                err = "chunk has too many keyframes";
                return false;
            }
            for (const JValue& k : kfs->arr) {
                if (k.type != JValue::Object) continue;
                Keyframe kf{};
                const JValue* t = k.get("t");
                const JValue* o = k.get("o");
                kf.t = t ? t->dbl_or(0.0) : 0.0;
                kf.o = field_u64(&k, "o", 0);
                m.keyframes.push_back(kf);
            }
        }
        out.push_back(std::move(m));
    }
    return true;
}

std::string build_header_from_manifest(const JValue& manifest, bool* ok, std::string* err) {
    if (ok) *ok = false;
    const JValue* h = manifest.get("header");
    if (!h || h->type != JValue::Object) {
        if (err) *err = "manifest has no header object";
        return std::string();
    }
    uint8_t buf[kPrpHeaderSize];
    memset(buf, 0, sizeof(buf));
    memcpy(buf, "prp\x09", 4);

    uint32_t build = (uint32_t)field_u64(h, "build", 0);
    if (build == 0) build = kClientBuild;  // OpenWatch stream.go: fill ClientBuild when header has 0
    wr32(buf + 0x04, build);

    uint32_t mapv = (uint32_t)field_u64(h, "map", 0);
    uint64_t mapq = mapv == 0 ? 0 : (((uint64_t)kMapTypeTag << 32) | (uint64_t)mapv);
    wr64(buf + 0x08, mapq);

    uint32_t modev = (uint32_t)field_u64(h, "mode", 0);
    uint64_t modeq = modev == 0 ? 0 : (((uint64_t)kModeTypeTag << 32) | (uint64_t)modev);
    wr64(buf + 0x10, modeq);

    wr64(buf + 0x18, field_u64(h, "param", 0));
    wr32(buf + 0x20, (uint32_t)field_u64(h, "tickMS", 1));
    wr32(buf + 0x24, (uint32_t)field_u64(h, "stepMS", 0));
    wr32(buf + 0x28, 0);
    // team0_color / team1_color are 64-bit qwords at 0x28 / 0x30
    wr64(buf + 0x28, field_u64(h, "team0_color", 0));
    wr64(buf + 0x30, field_u64(h, "team1_color", 0));

    const JValue* iid = h->get("instance_id");
    if (iid && iid->type == JValue::Object) {
        wr32(buf + 0x38, (uint32_t)field_u64(iid, "seq_lo", 0));
        wr32(buf + 0x3C, (uint32_t)field_u64(iid, "seq_hi", 0));
        wr32(buf + 0x40, (uint32_t)field_u64(iid, "src_lo", 0));
        wr32(buf + 0x44, (uint32_t)field_u64(iid, "src_hi", 0));
    }
    // Format flags: clear the section flag (assembled chunks carry no sections),
    // mirroring OpenWatch's manifest() (header[0x48] &^ flagSection).
    uint8_t flags = (uint8_t)(field_u64(h, "flags", 0) & 0xFF);
    flags = (uint8_t)(flags & ~kFlagSection);
    buf[0x48] = flags;
    // 0x49..0xa8 left zero (same as replay_archiver.build_header_from_manifest).
    if (ok) *ok = true;
    return std::string((const char*)buf, sizeof(buf));
}

JValue build_runtime_manifest(const PrpHeader& hdr, const std::vector<ChunkMeta>& chunks) {
    JValue root = JValue::make_object();
    root.set("version", JValue::integer(1));
    root.set("epoch", JValue::integer(1));
    root.set("final", JValue::boolean(true));
    root.set("paused", JValue::boolean(false));
    root.set("desc_hi", JValue::integer(0));
    root.set("desc_lo", JValue::integer(0));

    JValue h = JValue::make_object();
    h.set("magic", JValue::uinteger(hdr.magic));
    h.set("build", JValue::uinteger(hdr.build));
    h.set("map", JValue::uinteger(hdr.map));
    h.set("mode", JValue::uinteger(hdr.mode));
    h.set("param", JValue::uinteger(hdr.param));
    h.set("flags", JValue::uinteger(hdr.flags));
    h.set("tickMS", JValue::uinteger(hdr.tickMS));
    h.set("stepMS", JValue::uinteger(hdr.stepMS));
    h.set("team0_color", JValue::uinteger(hdr.team0_color));
    h.set("team1_color", JValue::uinteger(hdr.team1_color));
    JValue iid = JValue::make_object();
    iid.set("seq_hi", JValue::uinteger(hdr.seq_hi));
    iid.set("seq_lo", JValue::uinteger(hdr.seq_lo));
    iid.set("src_hi", JValue::uinteger(hdr.src_hi));
    iid.set("src_lo", JValue::uinteger(hdr.src_lo));
    h.set("instance_id", std::move(iid));
    root.set("header", std::move(h));

    JValue ch = JValue::make_object();
    ch.set("channel", JValue::integer(1));
    JValue arr = JValue::make_array();
    for (const auto& c : chunks) {
        JValue jc = JValue::make_object();
        jc.set("offset", JValue::uinteger(c.offset));
        jc.set("time", JValue::real(c.time));
        jc.set("end", JValue::real(c.end));
        jc.set("size", JValue::uinteger(c.size));
        jc.set("hash", JValue::string(c.hash));
        JValue kfs = JValue::make_array();
        for (const auto& kf : c.keyframes) {
            JValue jk = JValue::make_object();
            jk.set("t", JValue::real(kf.t));
            jk.set("o", JValue::uinteger(kf.o));
            kfs.arr.push_back(std::move(jk));
        }
        jc.set("keyframes", std::move(kfs));
        arr.arr.push_back(std::move(jc));
    }
    ch.set("chunks", std::move(arr));
    JValue chans = JValue::make_array();
    chans.arr.push_back(std::move(ch));
    root.set("channels", std::move(chans));
    return root;
}

bool assemble_prp(const JValue& manifest, const std::map<size_t, std::string>& decoded_by_index, std::string& out,
                  AssembleReport& rep) {
    out.clear();
    rep = AssembleReport{};
    std::vector<ChunkMeta> chunks;
    std::string err;
    if (!get_manifest_chunks(manifest, chunks, err)) {
        rep.error = err;
        return false;
    }
    size_t total = chunks.size();
    size_t prefix = 0;
    while (prefix < total) {
        auto it = decoded_by_index.find(prefix);
        if (it == decoded_by_index.end() || it->second.empty()) break;
        ++prefix;
    }
    rep.total_chunks = total;
    rep.chunks = prefix;
    rep.complete = (prefix == total && total > 0);
    if (prefix == 0) {
        rep.error = "no contiguous decoded chunks from chunk 0";
        return false;
    }
    bool hok = false;
    std::string herr;
    std::string header = build_header_from_manifest(manifest, &hok, &herr);
    if (!hok) {
        rep.error = herr;
        return false;
    }
    std::string stream;
    size_t stream_size = 0;
    for (size_t i = 0; i < prefix; ++i) stream_size += decoded_by_index.at(i).size();
    stream.reserve(stream_size + kRecordHeaderSize);
    for (size_t i = 0; i < prefix; ++i) stream += decoded_by_index.at(i);
    StreamInfo ps = parse_record_stream(stream);
    rep.parse = ps;
    if (!ps.ok) {
        rep.error = "record stream parse failed: " + ps.error;
        return false;
    }
    bool appended = false;
    if (!ps.terminated) {
        uint8_t term[kRecordHeaderSize];
        memset(term, 0, sizeof(term));
        wr32(term, (uint32_t)(ps.last_seq & 0x7FFFFFFFu));
        // payloadSize = 0, fields 1/3 = 0, timeDelta = 0.0f
        stream.append((const char*)term, sizeof(term));
        appended = true;
    }
    out.reserve(header.size() + stream.size());
    out = header;
    out += stream;
    rep.ok = true;
    rep.error.clear();
    rep.appended_terminator = appended;
    rep.records = ps.records;
    rep.keyframes = ps.keyframes;
    rep.last_seq = ps.last_seq;
    rep.cumulative_time_s = ps.cumulative_time_s;
    rep.prp_size = out.size();
    rep.prp_sha256 = sha256_hex(out);
    return true;
}

}  // namespace ct
