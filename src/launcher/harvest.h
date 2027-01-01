// harvest.h -- headless local-store replay harvester (no replay playback, no memory scan).
// Reads <state_dir>\local\replays\index.json and finished *.prp files from the OpenWatch
// cache, validates them with the existing .prp parser, and exports atomic copies plus
// <match>.manifest.json sidecars into the export directory.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <atomic>
#include <cstdint>
#include <functional>
#include <string>
#include <vector>

namespace ct {

struct HarvestItem {
    std::string match_id;
    std::string source_file;
    std::string dest_file;
    std::string sidecar_file;
    std::string status;  // exported | updated | skipped | failed
    std::string error;
    std::string sha256;
    uint64_t bytes = 0;
};

struct HarvestSummary {
    bool ok = false;
    std::string error;
    std::wstring state_dir;
    std::wstring out_dir;
    std::string index_path;
    int total = 0;
    int exported = 0;
    int updated = 0;
    int skipped = 0;
    int failed = 0;
    std::vector<HarvestItem> items;
};

// Reads index.json, validates each finished .prp entry (including index match id vs
// non-zero .prp header match id) and extracts only NEW store recordings atomically to
// <out_dir>\<match>\replay.prp with manifest.json + meta.json (v1.2.0 library layout).
// Never writes to state_dir. Existing library copies are never overwritten or modified:
// identical replay.prp bytes are skipped completely (no sidecar/meta writes), differing
// library content is a failed conflict. force no longer replaces existing files.
// only_match (non-empty 16hex-16hex) restricts extraction to that one store entry.
// incoming\*.part is never read.
HarvestSummary harvest_local_replays(const std::wstring& state_dir, const std::wstring& out_dir, bool force,
                                     std::atomic<bool>* cancel = nullptr,
                                     const std::function<void(const std::wstring&)>& progress = nullptr,
                                     const std::string& only_match = std::string());

}  // namespace ct
