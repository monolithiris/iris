// json.h -- small dependency-free JSON value, parser and pretty printer.
#pragma once
#include <cstdint>
#include <string>
#include <utility>
#include <vector>

namespace ct {

struct JValue {
    enum Type { Null, Bool, Int, UInt, Double, String, Array, Object };
    Type type = Null;
    bool b = false;
    long long i = 0;
    unsigned long long u = 0;
    double d = 0.0;
    std::string s;
    std::vector<JValue> arr;
    std::vector<std::pair<std::string, JValue>> obj;

    static JValue make_null() { return JValue(); }
    static JValue boolean(bool v) {
        JValue j;
        j.type = Bool;
        j.b = v;
        return j;
    }
    static JValue integer(long long v) {
        JValue j;
        j.type = Int;
        j.i = v;
        return j;
    }
    static JValue uinteger(unsigned long long v) {
        JValue j;
        if (v <= (unsigned long long)9223372036854775807LL) {
            j.type = Int;
            j.i = (long long)v;
        } else {
            j.type = UInt;
            j.u = v;
        }
        return j;
    }
    static JValue real(double v) {
        JValue j;
        j.type = Double;
        j.d = v;
        return j;
    }
    static JValue string(std::string v) {
        JValue j;
        j.type = String;
        j.s = std::move(v);
        return j;
    }
    static JValue make_array() {
        JValue j;
        j.type = Array;
        return j;
    }
    static JValue make_object() {
        JValue j;
        j.type = Object;
        return j;
    }

    const JValue* get(const char* key) const {
        for (const auto& kv : obj)
            if (kv.first == key) return &kv.second;
        return nullptr;
    }
    JValue* get(const char* key) {
        for (auto& kv : obj)
            if (kv.first == key) return &kv.second;
        return nullptr;
    }
    void set(const char* key, JValue v) {
        if (type != Object) {
            type = Object;
            obj.clear();
        }
        for (auto& kv : obj) {
            if (kv.first == key) {
                kv.second = std::move(v);
                return;
            }
        }
        obj.emplace_back(key, std::move(v));
    }
    bool is_null() const { return type == Null; }

    bool as_u64(unsigned long long& out) const {
        switch (type) {
            case Int:
                if (i < 0) return false;
                out = (unsigned long long)i;
                return true;
            case UInt: out = u; return true;
            case Double:
                if (!(d >= 0.0) || d > 18446744073709551615.0) return false;
                out = (unsigned long long)d;
                return true;
            default: return false;
        }
    }
    bool as_i64(long long& out) const {
        switch (type) {
            case Int: out = i; return true;
            case UInt:
                if (u > (unsigned long long)9223372036854775807LL) return false;
                out = (long long)u;
                return true;
            case Double: out = (long long)d; return true;
            default: return false;
        }
    }
    double as_double() const {
        switch (type) {
            case Int: return (double)i;
            case UInt: return (double)u;
            case Double: return d;
            default: return 0.0;
        }
    }
    unsigned long long u64_or(unsigned long long def) const {
        unsigned long long v;
        return as_u64(v) ? v : def;
    }
    long long i64_or(long long def) const {
        long long v;
        return as_i64(v) ? v : def;
    }
    double dbl_or(double def) const {
        if (type == Int || type == UInt || type == Double) return as_double();
        return def;
    }
};

bool json_parse(const std::string& text, JValue& out, std::string& err);
std::string json_dump(const JValue& v, int indent = 1);
std::string json_float(double v);  // shortest-ish %.17g with a forced decimal point
std::string json_escape(const std::string& s);

}  // namespace ct
