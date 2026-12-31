// json.cpp
#include "json.h"

#include <cerrno>
#include <charconv>
#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>

namespace ct {

namespace {

struct Parser {
    const std::string& t;
    size_t p = 0;
    std::string err;
    explicit Parser(const std::string& text) : t(text) {}

    void ws() {
        while (p < t.size()) {
            char c = t[p];
            if (c == ' ' || c == '\t' || c == '\r' || c == '\n')
                ++p;
            else
                break;
        }
    }
    bool fail(const std::string& m) {
        if (err.empty()) {
            char b[64];
            _snprintf_s(b, sizeof(b), _TRUNCATE, " at offset %zu", p);
            err = m + b;
        }
        return false;
    }
    static void append_utf8(std::string& out, uint32_t cp) {
        if (cp < 0x80) {
            out.push_back((char)cp);
        } else if (cp < 0x800) {
            out.push_back((char)(0xC0 | (cp >> 6)));
            out.push_back((char)(0x80 | (cp & 0x3F)));
        } else if (cp < 0x10000) {
            out.push_back((char)(0xE0 | (cp >> 12)));
            out.push_back((char)(0x80 | ((cp >> 6) & 0x3F)));
            out.push_back((char)(0x80 | (cp & 0x3F)));
        } else {
            out.push_back((char)(0xF0 | (cp >> 18)));
            out.push_back((char)(0x80 | ((cp >> 12) & 0x3F)));
            out.push_back((char)(0x80 | ((cp >> 6) & 0x3F)));
            out.push_back((char)(0x80 | (cp & 0x3F)));
        }
    }
    bool parse_hex4(uint32_t& out) {
        if (p + 4 > t.size()) return fail("truncated \\u escape");
        uint32_t v = 0;
        for (int k = 0; k < 4; ++k) {
            char c = t[p++];
            v <<= 4;
            if (c >= '0' && c <= '9')
                v |= (uint32_t)(c - '0');
            else if (c >= 'a' && c <= 'f')
                v |= (uint32_t)(c - 'a' + 10);
            else if (c >= 'A' && c <= 'F')
                v |= (uint32_t)(c - 'A' + 10);
            else return fail("invalid \\u escape");
        }
        out = v;
        return true;
    }
    bool parse_string(std::string& out) {
        if (p >= t.size() || t[p] != '"') return fail("expected string");
        ++p;
        out.clear();
        while (p < t.size()) {
            unsigned char c = (unsigned char)t[p++];
            if (c == '"') return true;
            if (c < 0x20) return fail("control character in string");
            if (c != '\\') {
                out.push_back((char)c);
                continue;
            }
            if (p >= t.size()) return fail("truncated escape");
            char e = t[p++];
            switch (e) {
                case '"': out.push_back('"'); break;
                case '\\': out.push_back('\\'); break;
                case '/': out.push_back('/'); break;
                case 'b': out.push_back('\b'); break;
                case 'f': out.push_back('\f'); break;
                case 'n': out.push_back('\n'); break;
                case 'r': out.push_back('\r'); break;
                case 't': out.push_back('\t'); break;
                case 'u': {
                    uint32_t cp = 0;
                    if (!parse_hex4(cp)) return false;
                    if (cp >= 0xD800 && cp <= 0xDBFF) {
                        if (p + 2 <= t.size() && t[p] == '\\' && t[p + 1] == 'u') {
                            p += 2;
                            uint32_t lo = 0;
                            if (!parse_hex4(lo)) return false;
                            if (lo >= 0xDC00 && lo <= 0xDFFF) {
                                cp = 0x10000 + ((cp - 0xD800) << 10) + (lo - 0xDC00);
                            } else {
                                cp = 0xFFFD;
                            }
                        } else {
                            cp = 0xFFFD;
                        }
                    } else if (cp >= 0xDC00 && cp <= 0xDFFF) {
                        cp = 0xFFFD;
                    }
                    append_utf8(out, cp);
                    break;
                }
                default: return fail("bad escape");
            }
        }
        return fail("unterminated string");
    }
    bool parse_number(JValue& out) {
        size_t start = p;
        if (p < t.size() && t[p] == '-') ++p;
        if (p >= t.size()) return fail("bad number");
        if (t[p] == '0') {
            ++p;
        } else if (t[p] >= '1' && t[p] <= '9') {
            while (p < t.size() && t[p] >= '0' && t[p] <= '9') ++p;
        } else {
            return fail("bad number");
        }
        bool is_float = false;
        if (p < t.size() && t[p] == '.') {
            is_float = true;
            ++p;
            if (p >= t.size() || t[p] < '0' || t[p] > '9') return fail("bad fraction");
            while (p < t.size() && t[p] >= '0' && t[p] <= '9') ++p;
        }
        if (p < t.size() && (t[p] == 'e' || t[p] == 'E')) {
            is_float = true;
            ++p;
            if (p < t.size() && (t[p] == '+' || t[p] == '-')) ++p;
            if (p >= t.size() || t[p] < '0' || t[p] > '9') return fail("bad exponent");
            while (p < t.size() && t[p] >= '0' && t[p] <= '9') ++p;
        }
        std::string num = t.substr(start, p - start);
        if (is_float) {
            errno = 0;
            char* end = nullptr;
            double d = strtod(num.c_str(), &end);
            if (end != num.c_str() + num.size() || !std::isfinite(d)) return fail("bad float");
            out = JValue::real(d);
        } else if (!num.empty() && num[0] == '-') {
            errno = 0;
            char* end = nullptr;
            long long v = strtoll(num.c_str(), &end, 10);
            if (errno == ERANGE || end != num.c_str() + num.size()) return fail("integer out of range");
            out = JValue::integer(v);
        } else {
            errno = 0;
            char* end = nullptr;
            unsigned long long v = strtoull(num.c_str(), &end, 10);
            if (errno == ERANGE || end != num.c_str() + num.size()) return fail("integer out of range");
            out = JValue::uinteger(v);
        }
        return true;
    }
    bool parse_value(JValue& out, int depth) {
        if (depth > 64) return fail("nesting too deep");
        ws();
        if (p >= t.size()) return fail("unexpected end of JSON");
        char c = t[p];
        if (c == '{') {
            ++p;
            out = JValue::make_object();
            ws();
            if (p < t.size() && t[p] == '}') {
                ++p;
                return true;
            }
            for (;;) {
                ws();
                std::string key;
                if (!parse_string(key)) return false;
                ws();
                if (p >= t.size() || t[p] != ':') return fail("expected ':'");
                ++p;
                JValue v;
                if (!parse_value(v, depth + 1)) return false;
                out.set(key.c_str(), std::move(v));
                ws();
                if (p >= t.size()) return fail("unterminated object");
                if (t[p] == ',') {
                    ++p;
                    continue;
                }
                if (t[p] == '}') {
                    ++p;
                    return true;
                }
                return fail("expected ',' or '}'");
            }
        }
        if (c == '[') {
            ++p;
            out = JValue::make_array();
            ws();
            if (p < t.size() && t[p] == ']') {
                ++p;
                return true;
            }
            for (;;) {
                JValue v;
                if (!parse_value(v, depth + 1)) return false;
                out.arr.push_back(std::move(v));
                ws();
                if (p >= t.size()) return fail("unterminated array");
                if (t[p] == ',') {
                    ++p;
                    continue;
                }
                if (t[p] == ']') {
                    ++p;
                    return true;
                }
                return fail("expected ',' or ']'");
            }
        }
        if (c == '"') {
            std::string s;
            if (!parse_string(s)) return false;
            out = JValue::string(std::move(s));
            return true;
        }
        if (t.compare(p, 4, "true") == 0) {
            p += 4;
            out = JValue::boolean(true);
            return true;
        }
        if (t.compare(p, 5, "false") == 0) {
            p += 5;
            out = JValue::boolean(false);
            return true;
        }
        if (t.compare(p, 4, "null") == 0) {
            p += 4;
            out = JValue::make_null();
            return true;
        }
        if (c == '-' || (c >= '0' && c <= '9')) return parse_number(out);
        return fail("unexpected character");
    }
};

std::string spaces(int n) { return n > 0 ? std::string((size_t)n, ' ') : std::string(); }

void dump_value(const JValue& v, std::string& out, int indent, int level) {
    switch (v.type) {
        case JValue::Null: out += "null"; break;
        case JValue::Bool: out += v.b ? "true" : "false"; break;
        case JValue::Int: out += std::to_string(v.i); break;
        case JValue::UInt: out += std::to_string(v.u); break;
        case JValue::Double: out += json_float(v.d); break;
        case JValue::String: out += json_escape(v.s); break;
        case JValue::Array: {
            if (v.arr.empty()) {
                out += "[]";
                break;
            }
            out += '[';
            if (indent <= 0) {
                for (size_t i = 0; i < v.arr.size(); ++i) {
                    if (i) out += ',';
                    dump_value(v.arr[i], out, indent, level + 1);
                }
            } else {
                for (size_t i = 0; i < v.arr.size(); ++i) {
                    out += '\n';
                    out += spaces((level + 1) * indent);
                    dump_value(v.arr[i], out, indent, level + 1);
                    if (i + 1 < v.arr.size()) out += ',';
                }
                out += '\n';
                out += spaces(level * indent);
            }
            out += ']';
            break;
        }
        case JValue::Object: {
            if (v.obj.empty()) {
                out += "{}";
                break;
            }
            out += '{';
            if (indent <= 0) {
                for (size_t i = 0; i < v.obj.size(); ++i) {
                    if (i) out += ',';
                    out += json_escape(v.obj[i].first);
                    out += ':';
                    dump_value(v.obj[i].second, out, indent, level + 1);
                }
            } else {
                for (size_t i = 0; i < v.obj.size(); ++i) {
                    out += '\n';
                    out += spaces((level + 1) * indent);
                    out += json_escape(v.obj[i].first);
                    out += ": ";
                    dump_value(v.obj[i].second, out, indent, level + 1);
                    if (i + 1 < v.obj.size()) out += ',';
                }
                out += '\n';
                out += spaces(level * indent);
            }
            out += '}';
            break;
        }
    }
}

}  // namespace

std::string json_escape(const std::string& s) {
    std::string out;
    out.reserve(s.size() + 2);
    out.push_back('"');
    for (unsigned char c : s) {
        switch (c) {
            case '"': out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\b': out += "\\b"; break;
            case '\f': out += "\\f"; break;
            case '\n': out += "\\n"; break;
            case '\r': out += "\\r"; break;
            case '\t': out += "\\t"; break;
            default:
                if (c < 0x20) {
                    char b[8];
                    _snprintf_s(b, sizeof(b), _TRUNCATE, "\\u%04x", (unsigned)c);
                    out += b;
                } else {
                    out.push_back((char)c);
                }
        }
    }
    out.push_back('"');
    return out;
}

std::string json_float(double v) {
    if (!std::isfinite(v)) return "null";
    char buf[64];
    auto res = std::to_chars(buf, buf + sizeof(buf), v);
    std::string s;
    if (res.ec == std::errc()) {
        s.assign(buf, res.ptr);
    } else {
        _snprintf_s(buf, sizeof(buf), _TRUNCATE, "%.17g", v);
        s = buf;
    }
    if (s.find_first_of(".eE") == std::string::npos) s += ".0";
    return s;
}

bool json_parse(const std::string& text, JValue& out, std::string& err) {
    Parser ps(text);
    JValue v;
    if (!ps.parse_value(v, 0)) {
        err = ps.err.empty() ? "JSON parse error" : ps.err;
        return false;
    }
    ps.ws();
    if (ps.p != text.size()) {
        ps.fail("trailing characters after JSON value");
        err = ps.err;
        return false;
    }
    out = std::move(v);
    err.clear();
    return true;
}

std::string json_dump(const JValue& v, int indent) {
    std::string out;
    dump_value(v, out, indent, 0);
    return out;
}

}  // namespace ct
