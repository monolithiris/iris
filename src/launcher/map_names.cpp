// map_names.cpp
#include "map_names.h"

#include <algorithm>
#include <cstdlib>
#include <vector>

#include "json.h"
#include "util.h"

namespace ct {

namespace {

uint32_t low32_from_hex_key(const std::string& key) {
    std::string s = key;
    if (s.rfind("0x", 0) == 0 || s.rfind("0X", 0) == 0) s = s.substr(2);
    if (s.empty()) return 0;
    char* end = nullptr;
    unsigned long long v = strtoull(s.c_str(), &end, 16);
    if (end == s.c_str()) return 0;
    return (uint32_t)(v & 0xFFFFFFFFull);
}

}  // namespace

MapModeCatalog MapModeCatalog::embedded() {
    MapModeCatalog c;
    c.source = L"embedded";
    auto add_m = [&](uint32_t id, const wchar_t* name) { c.maps[id] = name; };
    auto add_o = [&](uint32_t id, const wchar_t* name) {
        if (!c.modes.count(id) || c.modes[id] == L"N/A") c.modes[id] = name;
    };
    add_m(0x005B, L"Temple of Anubis");
    add_m(0x00D4, L"King's Row");
    add_m(0x0165, L"Hanamura");
    add_m(0x0184, L"Watchpoint: Gibraltar");
    add_m(0x01D4, L"Numbani");
    add_m(0x01DB, L"Volskaya Industries");
    add_m(0x02AF, L"Hollywood");
    add_m(0x02C3, L"Dorado");
    add_m(0x04B7, L"Nepal");
    add_m(0x05BB, L"Route 66");
    add_m(0x0661, L"Tutorial");
    add_m(0x0662, L"Lijiang Tower");
    add_m(0x066D, L"Ilios");
    add_m(0x0688, L"Practice Range");
    add_m(0x068D, L"Eichenwalde");
    add_m(0x069E, L"Oasis");
    add_m(0x06B3, L"Estádio das Rãs");
    add_m(0x06C9, L"Junkenstein's Revenge");
    add_m(0x06D1, L"Ecopoint: Antarctica");
    add_m(0x06D3, L"Horizon Lunar Colony");
    add_m(0x0705, L"Necropolis");
    add_m(0x070C, L"Black Forest");
    add_m(0x0711, L"Lijiang Garden");
    add_m(0x0712, L"Lijiang Night Market");
    add_o(0x0014, L"Assault");
    add_o(0x0015, L"Escort");
    add_o(0x0016, L"Hybrid");
    add_o(0x0017, L"Control");
    add_o(0x0018, L"Practice Range");
    add_o(0x005A, L"Practice Range");
    add_o(0x0019, L"Tutorial");
    add_o(0x0010, L"Skirmish");
    add_o(0x0070, L"Bounty Hunter");
    add_o(0x001E, L"Deathmatch");
    add_o(0x001D, L"Team Deathmatch");
    add_o(0x0009, L"Elimination");
    add_o(0x0007, L"Capture the Flag");
    add_o(0x0020, L"Lúcioball");
    add_o(0x0067, L"Assault Test");
    add_o(0x0003, L"Junkenstein's Revenge");
    add_o(0x002A, L"Junkenstein's Revenge");
    add_o(0x0046, L"Freezethaw Elimination");
    add_o(0x0008, L"Mei's Snowball Offensive");
    add_o(0x0059, L"Snowball Deathmatch");
    return c;
}

MapModeCatalog MapModeCatalog::from_json_text(const std::string& json_text, const std::wstring& source_label) {
    MapModeCatalog c = embedded();  // keep fallback names for IDs missing from file
    std::string raw = json_text;
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB &&
        (unsigned char)raw[2] == 0xBF)
        raw.erase(0, 3);
    JValue j;
    std::string err;
    if (!json_parse(raw, j, err) || j.type != JValue::Object) {
        c.source = source_label.empty() ? L"embedded (invalid map data)" : source_label;
        return c;
    }
    bool any = false;
    for (const auto& kv : j.obj) {
        uint32_t map_id = low32_from_hex_key(kv.first);
        if (map_id == 0 || kv.second.type != JValue::Object) continue;
        const JValue* name = kv.second.get("name");
        if (name && name->type == JValue::String && !name->s.empty()) {
            c.maps[map_id] = utf8_to_wide(name->s);
            any = true;
        }
        if (const JValue* modes = kv.second.get("modes"); modes && modes->type == JValue::Array) {
            for (const auto& m : modes->arr) {
                if (m.type != JValue::Array || m.arr.size() < 2) continue;
                if (m.arr[0].type != JValue::String || m.arr[1].type != JValue::String) continue;
                uint32_t mid = low32_from_hex_key(m.arr[0].s);
                if (mid == 0) continue;
                std::wstring nm = utf8_to_wide(m.arr[1].s);
                if (nm.empty() || nm == L"N/A") continue;
                c.modes[mid] = nm;  // file data overrides embedded fallback names
            }
        }
    }
    c.loaded_from_file = any;
    c.source = source_label;
    return c;
}

MapModeCatalog MapModeCatalog::load_default() {
    std::vector<std::wstring> cands;
    auto add_cand = [&](const std::wstring& root) {
        if (root.empty()) return;
        cands.push_back(join_path(root, L"vendor\\openwatch\\data\\game_maplist_174.json"));
        cands.push_back(join_path(root, L"data\\game_maplist_174.json"));
    };
    add_cand(repo_dir());
    add_cand(exe_dir());
    add_cand(base_dir());
    add_cand(L"C:\\iris");
    for (const auto& p : cands) {
        if (!file_exists(p)) continue;
        std::string raw;
        if (!read_file(p, raw)) continue;
        MapModeCatalog c = from_json_text(raw, p);
        if (c.loaded_from_file) return c;
    }
    return embedded();
}

std::wstring MapModeCatalog::map_name(uint32_t id) const {
    auto it = maps.find(id);
    if (it == maps.end()) return std::wstring();
    return it->second;
}

std::wstring MapModeCatalog::mode_name(uint32_t id) const {
    auto it = modes.find(id);
    if (it == modes.end()) return std::wstring();
    return it->second;
}

std::wstring MapModeCatalog::map_display(bool has_map, long long id) const {
    if (!has_map) return L"—";
    uint32_t v = (uint32_t)(id & 0xFFFFFFFFll);
    std::wstring nm = map_name(v);
    if (!nm.empty()) return nm + L" (" + std::to_wstring(v) + L")";
    return L"Map " + std::to_wstring(v);
}

std::wstring MapModeCatalog::mode_display(bool has_mode, long long id) const {
    if (!has_mode) return L"—";
    uint32_t v = (uint32_t)(id & 0xFFFFFFFFll);
    std::wstring nm = mode_name(v);
    if (!nm.empty()) return nm + L" (" + std::to_wstring(v) + L")";
    return L"Mode " + std::to_wstring(v);
}

std::wstring MapModeCatalog::map_mode_display(bool has_map, long long map_id, bool has_mode, long long mode_id) const {
    if (!has_map && !has_mode) return L"—";
    std::wstring out;
    if (has_map) out += L"Map: " + map_display(true, map_id);
    if (has_mode) {
        if (!out.empty()) out += L" · ";
        out += L"Mode: " + mode_display(true, mode_id);
    }
    return out;
}

const MapModeCatalog& map_mode_catalog() {
    static const MapModeCatalog catalog = MapModeCatalog::load_default();
    return catalog;
}

}  // namespace ct
