// map_names.h -- human-readable map/mode name lookup with embedded fallback.
// Loads vendor/openwatch/data/game_maplist_174.json when available (decoded
// 32-bit IDs from tagged 0x08000000.../0x02300000... keys), otherwise uses a
// built-in table of common maps/modes. Unknown IDs still display cleanly.
#pragma once

#include <cstdint>
#include <string>
#include <unordered_map>

namespace ct {

struct MapModeCatalog {
    std::unordered_map<uint32_t, std::wstring> maps;
    std::unordered_map<uint32_t, std::wstring> modes;
    bool loaded_from_file = false;
    std::wstring source;  // file path or "embedded"

    static MapModeCatalog embedded();
    static MapModeCatalog from_json_text(const std::string& json_text, const std::wstring& source_label = L"");
    // Tries repo_dir()/vendor/openwatch/data, exe_dir()/vendor/openwatch/data,
    // C:\iris\vendor\openwatch\data; falls back to embedded table.
    static MapModeCatalog load_default();

    std::wstring map_name(uint32_t id) const;
    std::wstring mode_name(uint32_t id) const;
    // "Temple of Anubis (91)" / "Map 999"; empty input -> "—".
    std::wstring map_display(bool has_map, long long id) const;
    std::wstring mode_display(bool has_mode, long long id) const;
    // Combined "Temple of Anubis (91) · Assault (20)" or "Map/Mode: —".
    std::wstring map_mode_display(bool has_map, long long map_id, bool has_mode, long long mode_id) const;
};

const MapModeCatalog& map_mode_catalog();  // process-wide lazy loader

}  // namespace ct
