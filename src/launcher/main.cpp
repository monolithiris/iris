// main.cpp -- iris entry point: CLI modes (--selftest, --status, --capture-once,
// --fetch-match) or the Win32 GUI when started without arguments.
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>
#include <shellapi.h>

#include <cstdarg>
#include <cstdio>
#include <cstdlib>
#include <set>
#include <string>
#include <vector>

#include "capture.h"
#include "gui.h"
#include "harvest.h"
#include "http.h"
#include "import.h"
#include "json.h"
#include "library.h"
#include "live.h"
#include "memory.h"
#include "overlay.h"
#include "prp.h"
#include "replaymeta.h"
#include "selftest.h"
#include "util.h"

namespace ct {

namespace {

// Default fixture dir: sibling "ReplayArchive" next to the iris runtime folder
// (e.g. Documents\Overwatch\ReplayArchive); override with --fixture DIR.
std::wstring default_fixture_dir() {
    return ct::join_path(ct::parent_dir(ct::base_dir()), L"ReplayArchive");
}

struct CliArgs {
    std::vector<std::wstring> v;
    bool has(const wchar_t* name) const {
        for (const auto& s : v)
            if (s == name) return true;
        return false;
    }
    std::wstring value(const wchar_t* name, const std::wstring& def = L"") const {
        for (size_t i = 0; i < v.size(); ++i) {
            if (v[i] == name) {
                if (i + 1 < v.size()) return v[i + 1];
                return def;
            }
        }
        return def;
    }
};

std::wstring wfmt(const wchar_t* f, ...) {
    wchar_t b[1024];
    va_list ap;
    va_start(ap, f);
    _vsnwprintf_s(b, _countof(b), _TRUNCATE, f, ap);
    va_end(ap);
    return std::wstring(b);
}

std::string hexstr(uint64_t v) {
    char b[32];
    _snprintf_s(b, sizeof(b), _TRUNCATE, "0x%llx", (unsigned long long)v);
    return std::string(b);
}

JValue string_array(const std::vector<std::string>& items) {
    JValue arr = JValue::make_array();
    for (const auto& s : items) arr.arr.push_back(JValue::string(s));
    return arr;
}

bool parse_u64_hex(const std::wstring& s, uint64_t& out) {
    std::wstring x = s;
    if (x.rfind(L"0x", 0) == 0 || x.rfind(L"0X", 0) == 0) x = x.substr(2);
    if (x.empty()) return false;
    wchar_t* end = nullptr;
    unsigned long long v = wcstoull(x.c_str(), &end, 16);
    if (end == x.c_str() || *end != 0) return false;
    out = (uint64_t)v;
    return true;
}

int int_arg(const CliArgs& a, const wchar_t* name, int def) {
    std::wstring v = a.value(name);
    if (v.empty()) return def;
    wchar_t* end = nullptr;
    long n = wcstol(v.c_str(), &end, 10);
    if (end == v.c_str() || *end != 0) return def;
    return (int)n;
}

double dbl_arg(const CliArgs& a, const wchar_t* name, double def) {
    std::wstring v = a.value(name);
    if (v.empty()) return def;
    wchar_t* end = nullptr;
    double d = wcstod(v.c_str(), &end);
    if (end == v.c_str() || *end != 0) return def;
    return d;
}

// Prefer an http-chunks controller, then an active one, then any valid one.
bool choose_controller_cli(const Target& t, const std::vector<uint64_t>& addrs, ControllerInfo& best,
                           uint64_t& best_addr) {
    bool have = false, have_active = false;
    for (uint64_t a : addrs) {
        ControllerInfo info;
        if (!read_controller_info(t, a, info) || !info.valid) continue;
        if (info.kind == "http-chunks") {
            best = info;
            best_addr = a;
            return true;
        }
        if (!have || (info.active && !have_active) ||
            (info.active == have_active && info.kind != "idle" && best.kind == "idle")) {
            best = info;
            best_addr = a;
            have = true;
            have_active = info.active;
        }
    }
    return have;
}

bool apply_game_override(const CliArgs& a, Config& cfg) {
    std::wstring g = a.value(L"--game");
    if (!g.empty()) cfg.game_path = g;
    return !cfg.game_path.empty();
}

// Resolve the configured game process. exe_name is the configured executable's
// actual file name (mygame.exe, Overwatch.exe, ...); empty means not configured.
bool resolve_pid(const std::wstring& exe_name, const std::wstring& pid_arg, DWORD& pid, std::wstring& err,
                 size_t* count_out = nullptr) {
    auto pids = exe_name.empty() ? std::vector<DWORD>() : find_processes(exe_name);
    if (count_out) *count_out = pids.size();
    if (!pid_arg.empty()) {
        wchar_t* end = nullptr;
        unsigned long v = wcstoul(pid_arg.c_str(), &end, 10);
        if (end == pid_arg.c_str() || *end != 0 || v == 0) {
            err = L"invalid --pid value: " + pid_arg;
            return false;
        }
        pid = (DWORD)v;
        return true;
    }
    if (exe_name.empty()) {
        err = L"game executable is not configured (set game_path in config.json or pass --game PATH)";
        return false;
    }
    if (pids.empty()) {
        err = exe_name + L" is not running";
        return false;
    }
    pid = pids[0];
    return true;
}

struct Source {
    bool is_snapshot = false;
    DWORD pid = 0;
    size_t process_count = 0;
    uint64_t base = 0;
    std::vector<uint64_t> manual_ctl;  // --ctl-addr (skips the memory scan)
    std::wstring desc;
};

// Open either the live configured game process (read-only 0x0410) or an offline snapshot
// (--snapshot NAME [--snapshot-dir DIR] --ctl-addr HEX|--base HEX).
bool open_source(const CliArgs& a, const std::wstring& exe_name, Target& t, Source& src, std::wstring& err) {
    std::wstring snap = a.value(L"--snapshot");
    std::wstring ctl_arg = a.value(L"--ctl-addr");
    std::wstring base_arg = a.value(L"--base");
    uint64_t ctl_addr = 0;
    bool have_ctl = false;
    if (!ctl_arg.empty()) {
        if (!parse_u64_hex(ctl_arg, ctl_addr)) {
            err = L"invalid --ctl-addr: " + ctl_arg;
            return false;
        }
        have_ctl = true;
    }
    if (!snap.empty()) {
        std::wstring sdir = a.value(L"--snapshot-dir", temp_dir());
        uint64_t base_override = 0;
        if (!base_arg.empty() && !parse_u64_hex(base_arg, base_override)) {
            err = L"invalid --base: " + base_arg;
            return false;
        }
        src.is_snapshot = true;
        if (!t.open_snapshot(snap, sdir, base_override, &err)) return false;
        if (have_ctl) {
            if (t.base == 0) {
                uint64_t vt = 0;
                if (!t.read_u64(ctl_addr, vt) || vt < kCtlVtableRva) {
                    err = L"cannot derive image base from --ctl-addr";
                    t.close();
                    return false;
                }
                t.base = vt - kCtlVtableRva;
            }
            src.manual_ctl.push_back(ctl_addr);
        }
        if (t.base == 0) {
            err = L"snapshot mode needs --base or --ctl-addr";
            t.close();
            return false;
        }
        src.base = t.base;
        src.desc = L"snapshot=" + snap + L" base=" + utf8_to_wide(hexstr(t.base)) + L" (offline snapshot, read-only)";
        return true;
    }
    std::wstring pid_arg = a.value(L"--pid");
    DWORD pid = 0;
    size_t cnt = 0;
    if (!resolve_pid(exe_name, pid_arg, pid, err, &cnt)) return false;
    src.pid = pid;
    src.process_count = cnt;
    if (!t.open(pid, exe_name, &err)) return false;
    src.base = t.base;
    src.desc = L"pid=" + std::to_wstring(pid) + L" base=" + utf8_to_wide(hexstr(t.base)) + L" access=0x410 (read-only)";
    if (have_ctl) src.manual_ctl.push_back(ctl_addr);
    return true;
}

void print_usage() {
    cli_out(
        L"iris -- OW2/OW1 replay launcher + read-only replay capture\n"
        L"\n"
        L"Usage:\n"
        L"  iris.exe [--game PATH]       start the GUI (optional game exe override)\n"
        L"  iris.exe --set-game PATH     verify PATH exists and save it as game_path in config.json\n"
        L"  iris.exe --selftest [--fixture DIR]\n"
        L"  iris.exe --repair-replay-meta MATCH [--out DIR] [--json]\n"
        L"                                      back up malformed meta.json (.corrupt-*) and rebuild defaults\n"
        L"                                      offline selftest (ReplayArchive fixture + loopback HTTP)\n"
        L"  iris.exe --status [--pid N] [--game PATH]\n"
        L"                                      print JSON status (game, controller, replay, exports)\n"
        L"  iris.exe --capture-once [--pid N] [--game PATH] [--root URL] [--out DIR]\n"
        L"                                  [--retries N] [--retry-delay S] [--timeout S]\n"
        L"                                      one read-only live poll + capture (server fetch + live buffers)\n"
        L"  iris.exe --fetch-match <match> [--root URL] [--out DIR] [--manifest PATH]\n"
        L"                                  [--retries N] [--retry-delay S] [--timeout S] [--deadline S]\n"
        L"                                      strict fetch + verify + assemble without the game (no partial files)\n"
        L"  iris.exe --harvest-match <match> [--root URL] [--out DIR] [--manifest FILE]\n"
        L"                                  [--retries N] [--retry-delay S] [--timeout S] [--deadline S]\n"
        L"                                      headless HTTP harvest alias for --fetch-match (strict)\n"
        L"  iris.exe --scan-live [--pid N] [--game PATH] [--root URL] [--json]\n"
        L"                                      read-only game memory scan for replay ids + roots, verify manifests\n"
        L"  iris.exe --harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR]\n"
        L"                                  [--timeout S]\n"
        L"                                      scan live game + strict headless harvest (selected/first verified)\n"
        L"  iris.exe --harvest-local [--state-dir DIR] [--out DIR] [--force] [--match ID]\n"
        L"                                      export NEW finished local OpenWatch replays (never overwrites library copies)\n"
        L"  iris.exe --list-replays [--out DIR] [--state-dir DIR] [--json]\n"
        L"                                      migrate/list library + store recordings, tags/career visibility (creates meta.json when missing)\n"
        L"  iris.exe --set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]\n"
        L"                                      set display name and/or happened date (YYYY-MM-DD or \"YYYY-MM-DD HH:MM\", local)\n"
        L"  iris.exe --delete-replay <match> [--out DIR] [--state-dir DIR] [--allow-running]\n"
        L"                                      delete a library replay folder (and its Play Offline copy when stopped; partial keeps complete)\n"
        L"  iris.exe --add-demo <file.prp|folder> [--out DIR] [--name NAME] [--date DATE]\n"
        L"                      [--import] [--account NAME] [--state-dir DIR] [--allow-running] [--json]\n"
        L"                                      manually add a .prp or demo folder to the library (strict validation)\n"
        L"  iris.exe --export-bundle <match> --dest DIR [--out DIR] [--json]\n"
        L"                      [--on-collision keep-both|replace|cancel] [--replace]\n"
        L"                                      export <Sanitized Name>\\<Sanitized Name>.prp + meta.json for sharing\n"
        L"                                      collisions default to keep-both (unique suffix); replace needs explicit opt-in;\n"
        L"                                      cancel exits with code 4 and leaves existing bundles untouched\n"
        L"  iris.exe --export-all-bundles --dest DIR [--out DIR] [--json]\n"
        L"                      [--on-collision keep-both|replace|cancel] [--replace]\n"
        L"                                      batch-export all complete library replays (per-item outcomes; safe defaults)\n"
        L"  iris.exe --migrate-replay-meta [--out DIR] [--revert] [--json]\n"
        L"                                      reversible map/mode tagged-qword correction for meta.json (idempotent)\n"
        L"                                      --revert restores legacy_map/legacy_mode raw values\n"
        L"  iris.exe --clear-stale-marker [--state-dir DIR] [--json]\n"
        L"                                      safe recovery: if state\\local\\admin.json is stale (no openwatch.exe/\n"
        L"                                      child alive), moves it aside so sync/delete work; refuses if active\n"
        L"  iris.exe --check-live <match> [--root URL] [--out DIR] [--timeout MS] [--json]\n"
        L"                                      GET manifest.json (200=LIVE, 404=EXPIRED), update meta live_origin\n"
        L"  iris.exe --add-to-offline <match> [--state-dir DIR] [--account NAME] [--allow-running] [--json]\n"
        L"                                      import a library replay into the offline OpenWatch store\n"
        L"  iris.exe --remove-from-offline <match> [--state-dir DIR] [--allow-running] [--json]\n"
        L"                                      remove a replay from the offline OpenWatch store (keeps library copy)\n"
        L"  iris.exe --inject-overlay [--pid N] [--game PATH] [--overlay PATH]\n"
        L"                                      explicit automation: inject overlay DLL (live use is unsupported/risky)\n"
        L"  iris.exe --inject-full-suite [--pid N] [--game PATH] [--overlay PATH] --accept-injection-risk\n"
        L"                                      LIVE-GAME iris Full Suite injection; refuses without the risk flag; may crash\n"
        L"                                      the game or trigger anti-cheat/bans - use only on your own account at your own risk\n"
        L"  iris.exe --print-play-command [--game PATH]\n"
        L"                                      print the exact OpenWatch Play Offline command + ports (JSON)\n"
        L"  iris.exe --import <file.prp> [--state-dir DIR] [--account NAME] [--allow-running]\n"
        L"                                  [--replace] [--dry-run] [--account-id N] [--name NAME]\n"
        L"                                  [--match LO-HI] [--instance N] [--team N] [--winner N]\n"
        L"                                  [--when ISO] [--allow-training]\n"
        L"                                      built-in importer for a .prp (server must be stopped)\n"
        L"  iris.exe --prepare [--state-dir DIR] [--game PATH]\n"
        L"                                      prepare OpenWatch first-run client profile + data pack\n"
        L"      --game PATH may also be given with --status / --capture-once / --print-play-command\n"
        L"      as a one-run override (not saved); game_path in config.json is auto-detected when empty.\n"
        L"  Offline diagnostics (same flags on --status / --capture-once):\n"
        L"      --snapshot NAME [--snapshot-dir DIR] [--ctl-addr HEX] [--base HEX]\n"
        L"                                      read a replay_archiver.py-style memory snapshot instead of a process\n"
        L"  iris.exe --help\n");
}

std::wstring index_list(const std::vector<size_t>& v) {
    std::wstring s = L"[";
    for (size_t i = 0; i < v.size(); ++i) {
        if (i) s += L",";
        s += std::to_wstring(v[i]);
    }
    s += L"]";
    return s;
}

void print_capture_result(const CaptureResult& cr) {
    cli_out(L"[capture] match=" + utf8_to_wide(cr.match_id) + L" state=" + utf8_to_wide(cr.state) +
            L" complete=" + (cr.complete ? L"true" : L"false") + L" decoded=" + std::to_wstring(cr.decoded_chunks) +
            L"/" + std::to_wstring(cr.total_chunks) + L" wire=" + std::to_wstring(cr.wire_chunks) + L"/" +
            std::to_wstring(cr.total_chunks) + L" contiguous_prefix=" + std::to_wstring(cr.contiguous_prefix) +
            wfmt(L" until=%.2f s of %.2f s", cr.captured_until_s, cr.duration_total_s) + L"\n");
    cli_out(L"[capture] manifest_source=" + utf8_to_wide(cr.manifest_source) + L" downloaded=" +
            index_list(cr.downloaded) + L" skipped_wire=" + index_list(cr.skipped_wire) + L" decoded_from_wire=" +
            index_list(cr.decoded_from_wire) + L" live_decoded=" + index_list(cr.live_decoded) + L" failed=" +
            std::to_wstring(cr.failed.size()) + L"\n");
    if (cr.ok) {
        cli_out(L"[capture] prp=" + utf8_to_wide(cr.prp_path) + L" size=" + std::to_wstring(cr.prp_size) +
                L" sha256=" + utf8_to_wide(cr.prp_sha256) + L" records=" + std::to_wstring(cr.records) +
                L" keyframes=" + std::to_wstring(cr.keyframes) + L" last_seq=" + std::to_wstring(cr.last_seq) +
                L" appended_terminator=" + (cr.appended_terminator ? L"true" : L"false") + L"\n");
    } else {
        cli_out(L"[capture] prp=(none) error=" + utf8_to_wide(cr.error) + L"\n");
    }
    if (!cr.sidecar_path.empty()) cli_out(L"[capture] sidecar=" + utf8_to_wide(cr.sidecar_path) + L"\n");
    for (const auto& kv : cr.failed)
        cli_out(L"[capture] failed[" + std::to_wstring(kv.first) + L"]: " + utf8_to_wide(kv.second) + L"\n");
    for (const auto& n : cr.notes) cli_out(L"[capture] note: " + utf8_to_wide(n) + L"\n");
}

int cli_status(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    bool created = false;
    if (!load_or_create_config(base, cfg, cfg_err, &created)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    apply_game_override(a, cfg);
    std::wstring game_path = effective_game_path(cfg);
    std::wstring game_exe = game_exe_name(cfg);
    bool game_path_exists = !game_path.empty() && file_exists(game_path);
    JValue root = JValue::make_object();
    root.set("tool", JValue::string("iris"));
    root.set("version", JValue::string(wide_to_utf8(kToolVersion)));
    root.set("base_dir", JValue::string(wide_to_utf8(base)));
    root.set("config", config_to_json(cfg));
    root.set("config_created", JValue::boolean(created));
    if (!cfg_err.empty()) root.set("config_error", JValue::string(cfg_err));
    std::wstring root_norm = normalize_root(cfg.replay_root, kDefaultReplayRoot);
    root.set("replay_root", JValue::string(wide_to_utf8(root_norm)));
    root.set("game_path", JValue::string(wide_to_utf8(game_path)));
    root.set("game_exe", JValue::string(wide_to_utf8(game_exe)));
    root.set("game_process", JValue::string(wide_to_utf8(game_exe)));
    root.set("game_path_exists", JValue::boolean(game_path_exists));
    if (game_path.empty())
        root.set("game_note", JValue::string("game executable is not configured: set game_path in config.json or pass --game PATH"));
    else if (!game_path_exists)
        root.set("game_note", JValue::string("game executable not found: " + wide_to_utf8(game_path)));
    OpenwatchPaths ow = resolve_openwatch(base, cfg);
    root.set("openwatch_exe", JValue::string(wide_to_utf8(ow.exe)));
    root.set("openwatch_dir", JValue::string(wide_to_utf8(ow.dir)));
    root.set("openwatch_present", JValue::boolean(file_exists(ow.exe)));
    std::wstring ed_exe = resolve_path(base, cfg.editor_exe);
    root.set("editor_present", JValue::boolean(!cfg.editor_exe.empty() && file_exists(ed_exe)));

    auto pids = game_exe.empty() ? std::vector<DWORD>() : find_processes(game_exe);
    JValue gpid_arr = JValue::make_array();
    for (DWORD p : pids) gpid_arr.arr.push_back(JValue::uinteger(p));
    root.set("game_pids", gpid_arr);
    root.set("mygame_pids", gpid_arr);  // backward-compatible alias
    std::wstring snap = a.value(L"--snapshot");
    std::wstring pid_arg = a.value(L"--pid");
    bool snapshot_mode = !snap.empty();
    DWORD pid = 0;
    std::wstring perr;
    size_t count = 0;
    bool pid_ok = !snapshot_mode && resolve_pid(game_exe, pid_arg, pid, perr, &count);

    JValue game = JValue::make_object();
    game.set("running", JValue::boolean(!snapshot_mode && pid_ok && pid != 0));
    game.set("process_count", JValue::uinteger(count));
    game.set("pid", (!snapshot_mode && pid_ok && pid != 0) ? JValue::uinteger(pid) : JValue::make_null());
    game.set("exe", JValue::string(wide_to_utf8(game_exe)));
    game.set("process", JValue::string(wide_to_utf8(game_exe)));
    game.set("source", JValue::string(snapshot_mode ? "snapshot" : "live"));
    JValue scanj = JValue::make_object();
    JValue ctlj = JValue::make_object();
    ctlj.set("found", JValue::boolean(false));

    bool have_target = false;
    Target t;
    std::wstring attach_err;
    std::vector<uint64_t> addrs;
    if (snapshot_mode) {
        Source src;
        std::wstring serr;
        if (open_source(a, game_exe, t, src, serr)) {
            have_target = true;
            addrs = src.manual_ctl;
            game.set("snapshot", JValue::string(wide_to_utf8(snap)));
            game.set("base", JValue::string(hexstr(t.base)));
        } else {
            attach_err = serr;
        }
    } else if (pid_ok && pid != 0) {
        std::wstring terr;
        if (t.open(pid, game_exe, &terr)) {
            have_target = true;
            game.set("base", JValue::string(hexstr(t.base)));
            game.set("access", JValue::string("0x410"));
            std::wstring ctl_arg = a.value(L"--ctl-addr");
            uint64_t ctl_addr = 0;
            if (!ctl_arg.empty() && parse_u64_hex(ctl_arg, ctl_addr)) addrs.push_back(ctl_addr);
        } else {
            attach_err = terr;
        }
    } else if (!perr.empty()) {
        game.set("note", JValue::string(wide_to_utf8(perr)));
    }
    if (!attach_err.empty()) game.set("attach_error", JValue::string(wide_to_utf8(attach_err)));
    if (have_target) {
        if (addrs.empty()) {
            ScanStats st;
            addrs = scan_controllers(t, st);
            scanj.set("regions", JValue::uinteger(st.regions));
            scanj.set("mb", JValue::real(st.mb));
            scanj.set("sec", JValue::real(st.sec));
            scanj.set("vtable_hits", JValue::integer(st.vtable_hits));
            scanj.set("controllers", JValue::integer(st.controllers));
        } else {
            scanj.set("manual_ctl", JValue::boolean(true));
            scanj.set("controllers", JValue::integer((long long)addrs.size()));
        }
        ControllerInfo best;
        uint64_t baddr = 0;
        if (choose_controller_cli(t, addrs, best, baddr)) {
            ctlj.set("found", JValue::boolean(true));
            ctlj.set("address", JValue::string(hexstr(baddr)));
            ctlj.set("status_f8", JValue::uinteger(best.status));
            ctlj.set("kind", JValue::string(best.kind));
            ctlj.set("active", JValue::boolean(best.active));
            ctlj.set("source", JValue::string(best.source));
            ctlj.set("session", JValue::string(hexstr(best.session)));
            ctlj.set("stream", JValue::string(hexstr(best.stream)));
            if (!best.match_id.empty()) ctlj.set("match_id", JValue::string(best.match_id));
            if (best.has_header) {
                ctlj.set("build", JValue::uinteger(best.header.build));
                game.set("build", JValue::uinteger(best.header.build));
            }
            if (best.has_duration) {
                ctlj.set("duration_s", JValue::real(best.duration_s));
                ctlj.set("clock_s", JValue::real(best.clock_s));
            }
            ctlj.set("data_source", JValue::string(hexstr(best.data_source)));
            if (!best.ds_base_str.empty()) ctlj.set("data_source_base", JValue::string(best.ds_base_str));
            if (best.has_chunks) {
                size_t ready = 0;
                for (const auto& c : best.chunks)
                    if (c.state == 3) ++ready;
                ctlj.set("chunk_count", JValue::uinteger(best.chunks.size()));
                ctlj.set("decoded_ready", JValue::uinteger(ready));
            }
            if (!best.warnings.empty()) {
                JValue w = JValue::make_array();
                for (const auto& s : best.warnings) w.arr.push_back(JValue::string(s));
                ctlj.set("warnings", std::move(w));
            }
        }
    }
    root.set("game", std::move(game));
    root.set("scan", std::move(scanj));
    root.set("controller", std::move(ctlj));

    JValue ex = JValue::make_array();
    for (const auto& e : list_exports(effective_export_dir(base, cfg))) {
        JValue o = JValue::make_object();
        o.set("file", JValue::string(wide_to_utf8(e.name)));
        o.set("size", JValue::uinteger(e.size));
        o.set("partial", JValue::boolean(e.partial));
        ex.arr.push_back(std::move(o));
    }
    root.set("exports", std::move(ex));
    cli_out_utf8(json_dump(root, 1) + "\n");
    return 0;
}

int cli_capture_once(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    apply_game_override(a, cfg);
    Target t;
    Source src;
    std::wstring serr;
    if (!open_source(a, game_exe_name(cfg), t, src, serr)) {
        cli_err(L"[live] " + serr + L"\n");
        return 2;
    }
    cli_out(L"[live] attached " + src.desc + L"\n");
    std::vector<uint64_t> addrs = src.manual_ctl;
    if (addrs.empty()) {
        ScanStats st;
        addrs = scan_controllers(t, st);
        cli_out(wfmt(L"[scan] %zu regions, %.1f MB, %.2f s, controller hits=%d\n", st.regions, st.mb, st.sec,
                     (int)addrs.size()));
    } else {
        cli_out(L"[scan] using --ctl-addr (memory scan skipped)\n");
    }
    if (addrs.empty()) {
        cli_err(L"[live] no ReplayController found\n");
        return 2;
    }
    ControllerInfo info;
    uint64_t addr = 0;
    if (!choose_controller_cli(t, addrs, info, addr)) {
        cli_err(L"[live] no readable ReplayController\n");
        return 2;
    }
    cli_out(L"[live] controller=" + utf8_to_wide(hexstr(addr)) + L" status_f8=" + std::to_wstring(info.status) +
            L" kind=" + utf8_to_wide(info.kind) + L" active=" + (info.active ? L"true" : L"false") + L" source=\"" +
            utf8_to_wide(info.source) + L"\"\n");
    if (!info.match_id.empty()) {
        cli_out(L"[live] match=" + utf8_to_wide(info.match_id) +
                (info.has_duration ? wfmt(L" clock=%.3f s duration=%.3f s", info.clock_s, info.duration_s) : L"") +
                L"\n");
    }
    if (info.kind == "http-chunks") {
        cli_out(L"[live] streamed replay detected: chunks=" + std::to_wstring(info.chunks.size()) + L"; capturing\n");
        CaptureInput ci;
        ci.cfg = &cfg;
        ci.match_id = info.match_id;
        ci.runtime_manifest = &info.manifest;
        ci.live_chunks = &info.chunks;
        ci.mem = &t;
        ci.game_pid = src.pid;
        ci.out_dir = a.value(L"--out");
        ci.root = a.value(L"--root");
        ci.timeout_s = int_arg(a, L"--timeout", cfg.http_timeout_s);
        ci.retries = int_arg(a, L"--retries", cfg.http_retries);
        ci.retry_delay_s = dbl_arg(a, L"--retry-delay", cfg.http_retry_delay_s);
        ci.progress = [](const std::wstring& s) { cli_out(L"[fetch] " + s + L"\n"); };
        CaptureResult cr = capture_replay(ci);
        print_capture_result(cr);
        return cr.ok ? 0 : 3;
    }
    if (info.kind == "local-file") {
        cli_out(L"[live] local replay file active (mode 7/local stream); no server chunks to archive\n");
    } else if (info.kind == "no-datasource") {
        cli_out(L"[live] replay session active but has no data source; not archivable\n");
    } else if (info.kind == "unsupported-datasource") {
        cli_out(L"[live] replay session active but data source is not archivable (unsupported-datasource)\n");
    } else if (info.kind == "initializing") {
        cli_out(L"[live] replay session is initializing; retry shortly\n");
    } else {
        cli_out(L"[live] controller idle (no active replay session)\n");
    }
    for (const auto& w : info.warnings) cli_out(L"[live] warning: " + utf8_to_wide(w) + L"\n");
    return 0;
}

int cli_fetch_match(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::string match = lower_s(wide_to_utf8(
        a.has(L"--fetch-match") ? a.value(L"--fetch-match") : a.value(L"--harvest-match")));
    std::wstring manifest_arg = a.value(L"--manifest");
    std::string local_raw;
    bool have_local = false;
    if (!manifest_arg.empty()) {
        std::wstring mp = resolve_path(base, manifest_arg);
        if (!read_file(mp, local_raw)) {
            cli_err(L"[fetch] cannot read manifest file: " + manifest_arg + L"\n");
            return 2;
        }
        have_local = true;
        if (match.empty()) {
            JValue m;
            std::string perr;
            if (json_parse(local_raw, m, perr)) manifest_match_id(m, match);
        }
    }
    if (!is_match_id(match)) {
        cli_err(L"[fetch] --fetch-match/--harvest-match needs a match id (16hex-16hex) or --manifest PATH\n");
        return 2;
    }
    StrictHarvestInput hi;
    hi.match_id = match;
    hi.root = a.has(L"--root") ? a.value(L"--root") : cfg.replay_root;
    std::wstring out_arg = a.value(L"--out");
    hi.out_dir = out_arg.empty() ? effective_export_dir(base, cfg) : resolve_path(base, out_arg);
    if (have_local) hi.local_manifest_raw = &local_raw;
    hi.chunk_timeout_s = std::max(1, std::min(300, int_arg(a, L"--timeout", 10)));
    hi.retries = std::max(1, std::min(10, int_arg(a, L"--retries", 2)));
    hi.retry_delay_s = dbl_arg(a, L"--retry-delay", 0.5);
    double deadline = dbl_arg(a, L"--deadline", cfg.live_harvest_timeout_s);
    hi.overall_timeout_s = deadline > 0.0 ? deadline : 0.0;
    hi.progress = [](const std::wstring& s) { cli_out(L"[fetch] " + s + L"\n"); };
    StrictHarvestResult r = harvest_replay_strict(hi);
    if (r.ok) {
        cli_out(L"[capture] match=" + utf8_to_wide(r.match_id) + L" state=complete complete=true decoded=" +
                std::to_wstring(r.decoded_chunks) + L"/" + std::to_wstring(r.total_chunks) + L" wire=" +
                std::to_wstring(r.total_chunks) + L"/" + std::to_wstring(r.total_chunks) + L" contiguous_prefix=" +
                std::to_wstring(r.total_chunks) + wfmt(L" until=%.2f s of %.2f s", r.duration_s, r.duration_s) + L"\n");
        std::wstring idx = L"[";
        for (size_t i = 0; i < r.total_chunks; ++i) {
            if (i) idx += L",";
            idx += std::to_wstring(i);
        }
        idx += L"]";
        cli_out(L"[capture] manifest_source=" + utf8_to_wide(r.manifest_source) + L" downloaded=" + idx +
                L" skipped_wire=[] decoded_from_wire=[] live_decoded=[] failed=0\n");
        cli_out(L"[capture] prp=" + utf8_to_wide(r.prp_path) + L" size=" + std::to_wstring(r.prp_size) + L" sha256=" +
                utf8_to_wide(r.prp_sha256) + L" records=" + std::to_wstring(r.records) + L" keyframes=" +
                std::to_wstring(r.keyframes) + L" last_seq=" + std::to_wstring(r.last_seq) + L"\n");
        if (!r.sidecar_path.empty()) cli_out(L"[capture] sidecar=" + utf8_to_wide(r.sidecar_path) + L"\n");
        cli_out(wfmt(L"[harvest] ok elapsed=%.2f s deadline=%.1f s chunks=%zu/%zu wire=%llu bytes replaced_existing=%s\n",
                     r.elapsed_s, r.deadline_s, r.decoded_chunks, r.total_chunks, (unsigned long long)r.wire_bytes,
                     r.replaced_existing ? L"true" : L"false"));
        return 0;
    }
    cli_out(L"[capture] match=" + utf8_to_wide(r.match_id) + L" state=failed complete=false decoded=" +
            std::to_wstring(r.decoded_chunks) + L"/" + std::to_wstring(r.total_chunks) + L" prp=(none) error=Harvest failed: " +
            utf8_to_wide(r.error) + L"\n");
    cli_err(L"[harvest] FAILED: Harvest failed: " + utf8_to_wide(r.error) + L"\n");
    if (r.deadline_s > 0.0) cli_err(wfmt(L"[harvest] elapsed=%.2f s deadline=%.1f s\n", r.elapsed_s, r.deadline_s));
    else cli_err(wfmt(L"[harvest] elapsed=%.2f s deadline=auto\n", r.elapsed_s));
    return 3;
}

// Resolve the live target PID: explicit --pid, else configured game executable's process.
bool resolve_live_pid(const CliArgs& a, const Config& cfg, DWORD& pid, std::wstring& exe, std::wstring& err) {
    exe = game_exe_name(cfg);
    std::wstring pid_arg = a.value(L"--pid");
    if (!pid_arg.empty()) {
        wchar_t* end = nullptr;
        unsigned long v = wcstoul(pid_arg.c_str(), &end, 10);
        if (end == pid_arg.c_str() || *end != 0 || v == 0) {
            err = L"invalid --pid value: " + pid_arg;
            return false;
        }
        pid = (DWORD)v;
        return true;
    }
    if (exe.empty()) {
        err = L"game executable is not configured (set game_path in config.json, pass --game PATH, or pass --pid N)";
        return false;
    }
    auto pids = find_processes(exe);
    if (pids.empty()) {
        err = exe + L" is not running";
        return false;
    }
    pid = pids[0];
    return true;
}

int cli_scan_live(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    apply_game_override(a, cfg);
    DWORD pid = 0;
    std::wstring exe, perr;
    if (!resolve_live_pid(a, cfg, pid, exe, perr)) {
        cli_err(L"[scan-live] error: " + perr + L"\n");
        return 2;
    }
    LiveScanOptions opt;
    opt.pid = pid;
    opt.module_name = exe;
    std::wstring root_arg = a.value(L"--root");
    opt.extra_roots.push_back(root_arg.empty() ? cfg.replay_root : root_arg);
    opt.probe_timeout_ms = 3000;
    bool json_out = a.has(L"--json");
    opt.progress = [json_out](const std::wstring& s) {
        if (!json_out) cli_out(L"[scan-live] " + s + L"\n");
    };
    LiveScanResult r = scan_live_replays(opt);
    if (!r.ok) {
        cli_err(L"[scan-live] error: " + utf8_to_wide(r.error) + L"\n");
        return 2;
    }
    // Local Play Offline store roots are not a live game server: exclude such matches/tags.
    std::vector<LiveMatch> live_matches;
    for (const auto& m : r.matches) {
        if (m.verified && is_local_offline_root(m.root)) continue;
        live_matches.push_back(m);
    }
    size_t verified = 0;
    for (const auto& m : live_matches)
        if (m.verified) ++verified;
    // Library + offline-store presence for the same tags as the GUI.
    std::set<std::string> lib_matches;
    {
        auto entries = list_replay_entries(effective_export_dir(base, cfg), false);
        for (const auto& e : entries)
            if (!e.file.partial) lib_matches.insert(lower_s(e.meta.match_id));
    }
    std::set<std::string> offline_matches;
    offline_store_matches(join_path(base, L"state"), offline_matches, nullptr);
    auto scan_tags = [&](const LiveMatch& m) {
        LiveOrigin lo;
        lo.present = true;
        lo.root = m.root;
        lo.match_id = m.match_id;
        lo.status = m.verified ? "live" : (m.status == "expired" ? "expired" : "unreachable");
        if (m.verified || m.status == "expired") lo.last_seen_utc = now_iso_utc();
        bool in_lib = lib_matches.count(lower_s(m.match_id)) != 0;
        bool offline_ready = offline_matches.count(lower_s(m.match_id)) != 0;
        return compute_availability(in_lib, false, lo, offline_ready);
    };
    if (json_out) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(true));
        j.set("pid", JValue::uinteger(r.pid));
        j.set("game_exe", JValue::string(wide_to_utf8(r.module_name)));
        j.set("base", JValue::string(hexstr(r.base)));
        j.set("regions", JValue::uinteger(r.regions));
        j.set("mb_scanned", JValue::real(r.mb_scanned));
        j.set("scan_sec", JValue::real(r.scan_sec));
        j.set("match_hits", JValue::uinteger(r.match_hits));
        JValue roots = JValue::make_array();
        for (const auto& rt : r.roots) {
            JValue o = JValue::make_object();
            o.set("url", JValue::string(wide_to_utf8(rt.url)));
            o.set("memory_hits", JValue::integer(rt.memory_hits));
            o.set("source", JValue::string(rt.source));
            roots.arr.push_back(std::move(o));
        }
        j.set("roots", std::move(roots));
        JValue robs = JValue::make_array();
        for (const auto& s : r.roots_observed) robs.arr.push_back(JValue::string(s));
        j.set("roots_observed", std::move(robs));
        JValue matches = JValue::make_array();
        for (const auto& m : live_matches) {
            JValue o = JValue::make_object();
            o.set("match_id", JValue::string(m.match_id));
            o.set("verified", JValue::boolean(m.verified));
            o.set("status", JValue::string(m.status));
            if (!m.root.empty()) o.set("root", JValue::string(m.root));
            if (m.verified) {
                o.set("chunks", JValue::uinteger(m.chunks));
                o.set("wire_bytes", JValue::uinteger(m.wire_bytes));
                o.set("duration_s", JValue::real(m.duration_s));
                o.set("build", JValue::uinteger(m.build));
                o.set("map", JValue::uinteger(m.map));
                o.set("mode", JValue::uinteger(m.mode));
            }
            o.set("memory_hits", JValue::integer(m.memory_hits));
            o.set("manifest_ref", JValue::boolean(m.manifest_ref));
            {
                AvailabilityTags t = scan_tags(m);
                o.set("in_library", JValue::boolean(lib_matches.count(lower_s(m.match_id)) != 0));
                o.set("offline_ready", JValue::boolean(offline_matches.count(lower_s(m.match_id)) != 0));
                o.set("primary_tag", JValue::string(t.primary));
                o.set("tags", string_array(t.tags));
            }
            if (!m.error.empty()) o.set("error", JValue::string(m.error));
            matches.arr.push_back(std::move(o));
        }
        j.set("matches", std::move(matches));
        j.set("verified", JValue::uinteger(verified));
        cli_out_utf8(json_dump(j, 1) + "\n");
        return 0;
    }
    cli_out(wfmt(L"[scan-live] pid=%lu exe=%s base=0x%llx regions=%zu scanned=%.1f MB in %.2f s\n",
                 (unsigned long)r.pid, r.module_name.c_str(), (unsigned long long)r.base, r.regions, r.mb_scanned,
                 r.scan_sec));
    cli_out(L"[scan-live] roots (probe order):\n");
    for (const auto& rt : r.roots) {
        std::wstring line = L"[scan-live]   " + rt.url + L" (" + utf8_to_wide(rt.source);
        if (rt.memory_hits > 0) line += L", memory hits=" + std::to_wstring(rt.memory_hits);
        line += L")\n";
        cli_out(line);
    }
    for (const auto& m : live_matches) {
        std::wstring line = L"[scan-live] match " + utf8_to_wide(m.match_id) + L" " + utf8_to_wide(m.status);
        line += L" tags=[" + utf8_to_wide(scan_tags(m).joined()) + L"]";
        if (m.verified) {
            line += L" root=" + utf8_to_wide(m.root) + L" chunks=" + std::to_wstring(m.chunks) + L" wire=" +
                    std::to_wstring(m.wire_bytes) + wfmt(L" bytes duration=%.2f s build=%u map=%u mode=%u", m.duration_s,
                                                         m.build, m.map, m.mode);
        } else if (!m.error.empty()) {
            line += L" error=" + utf8_to_wide(m.error);
        }
        line += L" hits=" + std::to_wstring(m.memory_hits) + L"\n";
        cli_out(line);
    }
    cli_out(L"[scan-live] total matches=" + std::to_wstring(live_matches.size()) + L" verified=" + std::to_wstring(verified) +
            L" roots=" + std::to_wstring(r.roots.size()) + L"\n");
    return 0;
}

int cli_harvest_live(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    apply_game_override(a, cfg);
    DWORD pid = 0;
    std::wstring exe, perr;
    if (!resolve_live_pid(a, cfg, pid, exe, perr)) {
        cli_err(L"[harvest-live] error: " + perr + L"\n");
        return 2;
    }
    std::wstring match_arg = lower_w(a.value(L"--match"));
    std::wstring root_arg = a.value(L"--root");
    std::wstring out_arg = a.value(L"--out");
    std::wstring out = out_arg.empty() ? effective_export_dir(base, cfg) : resolve_path(base, out_arg);
    double timeout = dbl_arg(a, L"--timeout", cfg.live_harvest_timeout_s);

    LiveScanOptions opt;
    opt.pid = pid;
    opt.module_name = exe;
    opt.extra_roots.push_back(cfg.replay_root);
    opt.probe_timeout_ms = 3000;
    opt.progress = [](const std::wstring& s) { cli_out(L"[harvest-live] " + s + L"\n"); };
    LiveScanResult scan = scan_live_replays(opt);
    if (!scan.ok) {
        if (!match_arg.empty() && !root_arg.empty()) {
            cli_out(L"[harvest-live] scan unavailable (" + utf8_to_wide(scan.error) + L"); using --match/--root\n");
        } else {
            cli_err(L"[harvest-live] scan failed: " + utf8_to_wide(scan.error) + L"\n");
            return 2;
        }
    }
    std::string match;
    std::wstring root;
    if (!match_arg.empty()) {
        match = wide_to_utf8(match_arg);
        if (!is_match_id(match)) {
            cli_err(L"[harvest-live] invalid --match id (expected 16hex-16hex): " + match_arg + L"\n");
            return 2;
        }
        for (const auto& m : scan.matches) {
            if (m.match_id == match && m.verified) {
                root = utf8_to_wide(m.root);
                break;
            }
        }
        if (!root_arg.empty()) root = root_arg;
        if (root.empty()) {
            cli_err(L"[harvest-live] match " + match_arg +
                    L" was not verified by the live scan; pass --root URL to fetch it directly\n");
            return 2;
        }
    } else {
        for (const auto& m : scan.matches) {
            if (m.verified) {
                match = m.match_id;
                root = utf8_to_wide(m.root);
                break;
            }
        }
        if (match.empty()) {
            cli_err(L"[harvest-live] no verified live replay found (" + std::to_wstring(scan.matches.size()) +
                    L" match ids discovered; " + std::to_wstring(scan.roots.size()) + L" roots probed)\n");
            return 2;
        }
        if (!root_arg.empty()) root = root_arg;
    }

    StrictHarvestInput hi;
    hi.match_id = match;
    hi.root = root;
    hi.out_dir = out;
    hi.chunk_timeout_s = 10;
    hi.retries = 2;
    hi.retry_delay_s = 0.5;
    hi.overall_timeout_s = timeout > 0.0 ? timeout : 0.0;
    hi.progress = [](const std::wstring& s) { cli_out(L"[harvest-live] " + s + L"\n"); };
    cli_out(L"[harvest-live] selected match=" + utf8_to_wide(match) + L" root=" +
            normalize_root(root, kDefaultReplayRoot) + L" out=" + out + L"\n");
    StrictHarvestResult r = harvest_replay_strict(hi);
    if (r.ok) {
        cli_out(L"[harvest-live] ok match=" + utf8_to_wide(r.match_id) + L" root=" + utf8_to_wide(r.root) +
                wfmt(L" chunks=%zu/%zu wire=%llu bytes duration=%.2f s elapsed=%.2f s deadline=%.1f s", r.decoded_chunks,
                     r.total_chunks, (unsigned long long)r.wire_bytes, r.duration_s, r.elapsed_s, r.deadline_s) +
                L" prp=" + utf8_to_wide(r.prp_path) + L" size=" + std::to_wstring(r.prp_size) + L" sha256=" +
                utf8_to_wide(r.prp_sha256) + L" records=" + std::to_wstring(r.records) + L" keyframes=" +
                std::to_wstring(r.keyframes) + L" last_seq=" + std::to_wstring(r.last_seq) + L" sidecar=" +
                utf8_to_wide(r.sidecar_path) + L"\n");
        return 0;
    }
    cli_err(L"[harvest-live] FAILED match=" + utf8_to_wide(r.match_id) + wfmt(L" elapsed=%.2f s", r.elapsed_s) +
            (r.deadline_s > 0.0 ? wfmt(L" deadline=%.1f s", r.deadline_s) : std::wstring(L" deadline=auto")) +
            wfmt(L" chunks=%zu/%zu: Harvest failed: ", r.decoded_chunks, r.total_chunks) + utf8_to_wide(r.error) + L"\n");
    return 3;
}

int cli_harvest_local(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::wstring state_arg = a.value(L"--state-dir");
    std::wstring state = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
    std::wstring out_arg = a.value(L"--out");
    std::wstring out = out_arg.empty() ? effective_export_dir(base, cfg) : resolve_path(base, out_arg);
    bool force = a.has(L"--force");
    std::string only_match = lower_s(wide_to_utf8(lower_w(a.value(L"--match"))));
    if (!only_match.empty() && !is_match_id(only_match)) {
        cli_err(L"[harvest] invalid --match id (expected 16hex-16hex): " + a.value(L"--match") + L"\n");
        return 2;
    }
    HarvestSummary hs = harvest_local_replays(state, out, force, nullptr,
                                              [](const std::wstring& s) { cli_out(L"[harvest] " + s + L"\n"); },
                                              only_match);
    cli_out(L"[harvest] state_dir=" + hs.state_dir + L"\n");
    cli_out(L"[harvest] out_dir=" + hs.out_dir + L"\n");
    if (!hs.ok && !hs.error.empty()) cli_err(L"[harvest] error: " + utf8_to_wide(hs.error) + L"\n");
    for (const auto& it : hs.items) {
        std::wstring line = L"[harvest] match=" + (it.match_id.empty() ? L"(invalid)" : utf8_to_wide(it.match_id)) +
                            L" status=" + utf8_to_wide(it.status);
        if (!it.source_file.empty()) line += L" source=" + utf8_to_wide(it.source_file);
        if (!it.dest_file.empty()) line += L" file=" + utf8_to_wide(it.dest_file);
        if (it.bytes) line += L" bytes=" + std::to_wstring(it.bytes);
        if (!it.sha256.empty()) line += L" sha256=" + utf8_to_wide(it.sha256);
        if (!it.error.empty()) line += L" error=" + utf8_to_wide(it.error);
        cli_out(line + L"\n");
    }
    cli_out(L"[harvest] total=" + std::to_wstring(hs.total) + L" exported=" + std::to_wstring(hs.exported) +
            L" updated=" + std::to_wstring(hs.updated) + L" skipped=" + std::to_wstring(hs.skipped) +
            L" failed=" + std::to_wstring(hs.failed) + L"\n");
    return (hs.ok && hs.failed == 0) ? 0 : 1;
}

std::wstring cli_export_dir(const CliArgs& a, const std::wstring& base, const Config& cfg) {
    std::wstring out_arg = a.value(L"--out");
    return out_arg.empty() ? effective_export_dir(base, cfg) : resolve_path(base, out_arg);
}

std::wstring trim_w(const std::wstring& s) {
    size_t x = 0, y = s.size();
    while (x < y && (s[x] == L' ' || s[x] == L'\t' || s[x] == L'\r' || s[x] == L'\n')) ++x;
    while (y > x && (s[y - 1] == L' ' || s[y - 1] == L'\t' || s[y - 1] == L'\r' || s[y - 1] == L'\n')) --y;
    return s.substr(x, y - x);
}

// Find a library replay by match id, relative path, or legacy file name.
// Prefers a complete export over a partial sibling.
bool cli_find_export(const std::wstring& dir, std::wstring match_arg, ExportFile& out) {
    migrate_replay_library(dir, nullptr, nullptr);
    std::wstring m = lower_w(trim_w(match_arg));
    for (auto& c : m)
        if (c == L'/') c = L'\\';
    std::string want = wide_to_utf8(m);
    if (want.size() >= 4 && want.compare(want.size() - 4, 4, ".prp") == 0) want.resize(want.size() - 4);
    bool explicit_partial = want.size() >= 8 && want.compare(want.size() - 8, 8, ".partial") == 0;
    if (explicit_partial) want.resize(want.size() - 8);
    auto files = list_exports(dir);
    for (int pass = 0; pass < 2; ++pass) {
        bool want_partial = explicit_partial ? pass == 0 : pass == 1;
        for (const auto& f : files) {
            if (f.partial != want_partial) continue;
            std::string mid = lower_s(f.match_id);
            if (mid == want || iequals_w(f.name, m) || iequals_w(file_name(f.name), m) ||
                lower_s(replay_match_id_from_name(file_name(f.name))) == want) {
                out = f;
                return true;
            }
        }
    }
    // Fallback: match meta.match_id (folder id may be sanitized).
    auto entries = list_replay_entries(dir, false);
    for (int pass = 0; pass < 2; ++pass) {
        bool want_partial = explicit_partial ? pass == 0 : pass == 1;
        for (const auto& e : entries) {
            if (e.file.partial != want_partial) continue;
            if (lower_s(e.meta.match_id) == want || iequals_w(e.file.name, m)) {
                out = e.file;
                return true;
            }
        }
    }
    return false;
}

std::set<std::string> cli_offline_matches(const CliArgs& a, const std::wstring& base) {
    std::wstring state_arg = a.value(L"--state-dir");
    std::wstring state = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
    std::set<std::string> set;
    offline_store_matches(state, set, nullptr);
    return set;
}

JValue replay_entry_to_json(const std::wstring& dir, const ReplayEntry& e, const std::set<std::string>& offline,
                            const OfflineStoreInventory* store = nullptr, uint64_t account_id = 0) {
    bool offline_present = offline.count(lower_s(e.meta.match_id)) != 0;
    const OfflineStoreEntry* sentry = nullptr;
    if (store) {
        std::string want = lower_s(e.meta.match_id);
        for (const auto& se : store->entries) {
            if (lower_s(se.match_id) != want) continue;
            if (!sentry || (!sentry->healthy && se.healthy)) sentry = &se;
        }
    }
    bool store_index_present = sentry != nullptr;
    bool store_healthy = sentry && sentry->healthy;
    if (!store && offline_present) {
        store_index_present = true;
        store_healthy = true;
    }
    CareerVisibility cv;
    if (sentry && store) cv = compute_career_visibility(*sentry, store->entries, account_id);
    AvailabilityTags t = compute_availability(true, e.file.partial, e.meta.live_origin, offline_present);
    JValue o = JValue::make_object();
    o.set("match_id", JValue::string(e.meta.match_id));
    o.set("name", JValue::string(wide_to_utf8(e.meta.display_name)));
    o.set("happened_at", JValue::string(wide_to_utf8(e.meta.happened_at)));
    o.set("happened_local", JValue::string(wide_to_utf8(local_display_from_iso(e.meta.happened_at))));
    o.set("source", JValue::string(e.meta.source));
    o.set("duration_s", JValue::real(e.meta.duration_s));
    o.set("duration_known", JValue::boolean(e.meta.duration_s > 0.0));
    if (e.meta.has_map) o.set("map", JValue::integer(e.meta.map));
    if (e.meta.has_mode) o.set("mode", JValue::integer(e.meta.mode));
    o.set("updated_utc", JValue::string(e.meta.updated_utc));
    o.set("size", JValue::uinteger(e.file.size));
    o.set("partial", JValue::boolean(e.file.partial));
    o.set("file", JValue::string(wide_to_utf8(e.file.name)));
    o.set("prp_path", JValue::string(wide_to_utf8(e.file.full_path)));
    o.set("library_dir", JValue::string(wide_to_utf8(e.file.folder.empty() ? dir : e.file.folder)));
    o.set("manifest_path", JValue::string(wide_to_utf8(replay_manifest_path_for_entry(dir, e.file))));
    o.set("meta", JValue::string(wide_to_utf8(e.meta.meta_path)));
    o.set("meta_exists", JValue::boolean(e.meta.has_meta_file));
    if (e.meta.meta_invalid || e.meta.meta_unreadable) {
        o.set("meta_invalid", JValue::boolean(e.meta.meta_invalid));
        o.set("meta_unreadable", JValue::boolean(e.meta.meta_unreadable));
        o.set("meta_warning", JValue::string(e.meta.meta_error + " (original preserved; Repair Metadata required)"));
    }
    o.set("offline_ready", JValue::boolean(offline_present));
    o.set("recorded", JValue::boolean(false));
    o.set("in_library", JValue::boolean(true));
    o.set("store_index_present", JValue::boolean(store_index_present));
    o.set("store_healthy", JValue::boolean(store_healthy));
    o.set("offline_healthy", JValue::boolean(store_healthy));
    o.set("career_visible", JValue::boolean(cv.visible));
    o.set("career_hidden_reason", JValue::string(cv.reason));
    o.set("tags", string_array(t.tags));
    o.set("primary_tag", JValue::string(t.primary));
    JValue av = JValue::make_object();
    av.set("live", JValue::boolean(t.live));
    av.set("offline", JValue::boolean(t.offline));  // legacy alias for imported
    av.set("imported", JValue::boolean(t.offline));
    av.set("partial", JValue::boolean(t.partial));
    av.set("expired", JValue::boolean(t.expired));
    av.set("recorded", JValue::boolean(t.recorded));
    av.set("offline_ready", JValue::boolean(t.offline_ready));
    av.set("offline_present", JValue::boolean(offline_present));
    av.set("offline_healthy", JValue::boolean(store_healthy));
    av.set("store_healthy", JValue::boolean(store_healthy));
    av.set("career_visible", JValue::boolean(cv.visible));
    av.set("live_only", JValue::boolean(false));
    o.set("availability", std::move(av));
    if (e.meta.live_origin.present) {
        JValue lo = JValue::make_object();
        lo.set("root", JValue::string(e.meta.live_origin.root));
        lo.set("match_id", JValue::string(e.meta.live_origin.match_id));
        lo.set("last_seen_utc", JValue::string(e.meta.live_origin.last_seen_utc));
        lo.set("status", JValue::string(e.meta.live_origin.status));
        lo.set("local", JValue::boolean(is_local_offline_root(e.meta.live_origin.root)));
        o.set("live_origin", std::move(lo));
        o.set("live_origin_local", JValue::boolean(is_local_offline_root(e.meta.live_origin.root)));
    } else {
        o.set("live_origin", JValue::make_null());
        o.set("live_origin_local", JValue::boolean(false));
    }
    return o;
}

JValue store_recording_to_json(const OfflineStoreEntry& se, const OfflineStoreInventory& inv, uint64_t account_id) {
    CareerVisibility cv = compute_career_visibility(se, inv.entries, account_id);
    JValue o = JValue::make_object();
    o.set("match_id", JValue::string(se.match_id));
    std::string nm = "Recording " + (se.match_id.size() >= 8 ? se.match_id.substr(0, 8) : se.match_id);
    o.set("name", JValue::string(nm));
    o.set("file", JValue::string(se.file));
    o.set("bytes", JValue::uinteger(se.bytes));
    o.set("healthy", JValue::boolean(se.healthy));
    o.set("start", JValue::string(se.start));
    o.set("end", JValue::string(se.end));
    o.set("seconds", JValue::real(se.seconds));
    o.set("map", JValue::uinteger(se.map));
    o.set("mode", JValue::uinteger(se.mode));
    o.set("winner", JValue::integer(se.winner));
    o.set("training", JValue::boolean(se.training));
    o.set("source", JValue::string("recorded"));
    o.set("recorded", JValue::boolean(true));
    o.set("store_only", JValue::boolean(true));
    o.set("in_library", JValue::boolean(false));
    o.set("store_index_present", JValue::boolean(true));
    o.set("store_healthy", JValue::boolean(se.healthy));
    bool linked = false;
    if (account_id != 0) {
        for (const auto& p : se.players)
            if (!p.bot && p.account == account_id) linked = true;
    }
    o.set("account_linked", JValue::boolean(linked));
    JValue players = JValue::make_array();
    for (const auto& p : se.players) {
        JValue pj = JValue::make_object();
        pj.set("account", JValue::uinteger(p.account));
        pj.set("bot", JValue::boolean(p.bot));
        players.arr.push_back(std::move(pj));
    }
    o.set("players", std::move(players));
    o.set("pinned", JValue::boolean(cv.pinned));
    JValue pins = JValue::make_array();
    for (uint64_t a : se.pinned_by) pins.arr.push_back(JValue::uinteger(a));
    o.set("pinned_by", std::move(pins));
    o.set("career_visible", JValue::boolean(cv.visible));
    o.set("career_hidden_reason", JValue::string(cv.reason));
    return o;
}

int cli_list_replays(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    if (a.value(L"--out").empty()) adopt_legacy_demo_imports(base, cfg, dir);
    auto entries = list_replay_entries(dir, true);
    std::wstring state_arg = a.value(L"--state-dir");
    std::wstring state = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
    OfflineStoreInventory store = read_offline_store(state);
    std::set<std::string> offline;
    for (const auto& se : store.entries)
        if (se.healthy) offline.insert(lower_s(se.match_id));
    const uint64_t account_id = account_id_from_name(cfg.account);
    std::set<std::string> lib_ids;
    for (const auto& e : entries) lib_ids.insert(lower_s(e.meta.match_id));
    std::vector<const OfflineStoreEntry*> store_only;
    {
        std::set<std::string> seen;
        for (const auto& se : store.entries) {
            if (!se.healthy) continue;
            std::string id = lower_s(se.match_id);
            if (lib_ids.count(id) || seen.count(id)) continue;
            seen.insert(id);
            store_only.push_back(&se);
        }
    }
    bool json_out = a.has(L"--json");
    if (json_out) {
        JValue j = JValue::make_object();
        j.set("out_dir", JValue::string(wide_to_utf8(dir)));
        j.set("count", JValue::uinteger(entries.size()));
        j.set("account", JValue::string(wide_to_utf8(cfg.account)));
        j.set("account_id", JValue::uinteger(account_id));
        j.set("store_index_exists", JValue::boolean(store.index_exists));
        j.set("store_index_parsed", JValue::boolean(store.index_parsed));
        JValue arr = JValue::make_array();
        for (const auto& e : entries)
            arr.arr.push_back(replay_entry_to_json(dir, e, offline, &store, account_id));
        j.set("replays", std::move(arr));
        JValue sr = JValue::make_array();
        for (const OfflineStoreEntry* se : store_only)
            sr.arr.push_back(store_recording_to_json(*se, store, account_id));
        j.set("store_recordings", std::move(sr));
        cli_out_utf8(json_dump(j, 1) + "\n");
        return 0;
    }
    cli_out(L"[replays] out_dir=" + dir + L" count=" + std::to_wstring(entries.size()) + L"\n");
    for (const auto& e : entries) {
        bool offline_present = offline.count(lower_s(e.meta.match_id)) != 0;
        AvailabilityTags t = compute_availability(true, e.file.partial, e.meta.live_origin, offline_present);
        std::wstring line = L"[replays] match=" + utf8_to_wide(e.meta.match_id) + L" name=\"" + e.meta.display_name +
                            L"\" tags=[" + utf8_to_wide(t.joined()) + L"] happened_at=" + e.meta.happened_at + L" local=\"" +
                            local_display_from_iso(e.meta.happened_at) + L"\" source=" + utf8_to_wide(e.meta.source);
        if (e.meta.duration_s > 0.0) line += wfmt(L" duration=%.3f", e.meta.duration_s);
        else line += L" duration=unknown";
        line += L" size=" + std::to_wstring(e.file.size) + L" partial=" + (e.file.partial ? L"true" : L"false") +
                L" file=" + e.file.name;
        if (e.meta.live_origin.present) line += L" live_origin=" + utf8_to_wide(e.meta.live_origin.status);
        if (e.meta.meta_invalid || e.meta.meta_unreadable)
            line += L" meta_warning=\"" + utf8_to_wide(e.meta.meta_error) + L" (preserved)\"";
        cli_out(line + L"\n");
    }
    cli_out(L"[replays] store_recordings count=" + std::to_wstring(store_only.size()) + L"\n");
    for (const OfflineStoreEntry* se : store_only) {
        CareerVisibility cv = compute_career_visibility(*se, store.entries, account_id);
        std::string nm = "Recording " + (se->match_id.size() >= 8 ? se->match_id.substr(0, 8) : se->match_id);
        std::wstring line = L"[replays] recorded match=" + utf8_to_wide(se->match_id) + L" name=\"" +
                            utf8_to_wide(nm) + L"\" tags=[RECORDED] file=" + utf8_to_wide(se->file) + L" start=" +
                            utf8_to_wide(se->start) + L" end=" + utf8_to_wide(se->end) +
                            wfmt(L" seconds=%.3f", se->seconds) + L" bytes=" + std::to_wstring(se->bytes) +
                            L" career=" + (cv.visible ? std::wstring(L"visible")
                                                       : (L"hidden:" + utf8_to_wide(cv.reason)));
        cli_out(line + L"\n");
    }
    return 0;
}

int cli_set_replay_meta(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    std::wstring match_arg = a.value(L"--set-replay-meta");
    if (trim_w(match_arg).empty()) {
        cli_err(L"[set-replay-meta] --set-replay-meta needs a match id\n");
        return 2;
    }
    ExportFile ef;
    if (!cli_find_export(dir, match_arg, ef)) {
        cli_err(L"[set-replay-meta] replay not found in " + dir + L": " + match_arg + L"\n");
        return 2;
    }
    ReplayMeta m;
    std::string err;
    if (!load_replay_meta(dir, ef, m, true, &err)) {
        cli_err(L"[set-replay-meta] cannot load metadata: " + utf8_to_wide(err) + L"\n");
        return 1;
    }
    bool changed = false;
    if (a.has(L"--name")) {
        std::wstring nm = trim_w(a.value(L"--name"));
        if (nm.empty()) {
            cli_err(L"[set-replay-meta] --name cannot be empty\n");
            return 2;
        }
        m.display_name = nm;
        changed = true;
    }
    if (a.has(L"--date")) {
        std::wstring iso;
        std::string derr;
        if (!normalize_local_datetime_input(a.value(L"--date"), iso, derr)) {
            cli_err(L"[set-replay-meta] invalid --date: " + utf8_to_wide(derr) +
                    L" (use YYYY-MM-DD or \"YYYY-MM-DD HH:MM\", local time)\n");
            return 2;
        }
        m.happened_at = iso;
        int64_t ep = 0;
        std::string perr;
        if (parse_datetime_to_epoch(iso, false, ep, perr)) m.happened_epoch = ep;
        changed = true;
    }
    if (changed || !m.has_meta_file) {
        m.updated_utc = now_iso();
        if (!save_replay_meta(m, &err)) {
            cli_err(L"[set-replay-meta] " + utf8_to_wide(err) + L"\n");
            return 1;
        }
        m.has_meta_file = true;
    }
    ReplayEntry re;
    re.file = ef;
    re.meta = m;
    if (a.has(L"--json")) {
        std::wstring state_arg = a.value(L"--state-dir");
        std::wstring state = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
        OfflineStoreInventory store = read_offline_store(state);
        std::set<std::string> offline;
        for (const auto& se : store.entries)
            if (se.healthy) offline.insert(lower_s(se.match_id));
        uint64_t account_id = account_id_from_name(cfg.account);
        cli_out_utf8(json_dump(replay_entry_to_json(dir, re, offline, &store, account_id), 1) + "\n");
    } else {
        cli_out(L"[set-replay-meta] ok match=" + utf8_to_wide(m.match_id) + L" name=\"" + m.display_name +
                L"\" happened_at=" + m.happened_at + L" local=\"" + local_display_from_iso(m.happened_at) + L"\" meta=" +
                m.meta_path + L"\n");
    }
    return 0;
}

int cli_repair_replay_meta(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    std::wstring match_arg = a.value(L"--repair-replay-meta");
    ExportFile ef;
    if (trim_w(match_arg).empty() || !cli_find_export(dir, match_arg, ef)) {
        cli_err(L"[repair-replay-meta] replay not found in " + dir + L": " + match_arg + L"\n");
        return 2;
    }
    ReplayMeta m;
    std::wstring backup;
    std::string err;
    bool ok = repair_replay_meta(dir, ef, m, &backup, &err);
    if (a.has(L"--json")) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(ok));
        j.set("match_id", JValue::string(m.match_id));
        j.set("name", JValue::string(wide_to_utf8(m.display_name)));
        j.set("meta", JValue::string(wide_to_utf8(m.meta_path)));
        if (!backup.empty()) j.set("backup", JValue::string(wide_to_utf8(backup)));
        if (!err.empty()) j.set("error", JValue::string(err));
        cli_out_utf8(json_dump(j, 1) + "\n");
    } else if (ok) {
        cli_out(L"[repair-replay-meta] ok match=" + utf8_to_wide(m.match_id) + L" name=\"" + m.display_name +
                L"\"" + (backup.empty() ? L"" : L" backup=" + backup) + L"\n");
    } else {
        cli_err(L"[repair-replay-meta] error: " + utf8_to_wide(err) + L"\n");
    }
    return ok ? 0 : 1;
}

int cli_delete_replay(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    std::wstring match_arg = a.value(L"--delete-replay");
    ExportFile ef;
    if (trim_w(match_arg).empty() || !cli_find_export(dir, match_arg, ef)) {
        cli_err(L"[delete-replay] replay not found in " + dir + L": " + match_arg + L"\n");
        return 2;
    }
    ReplayMeta m;
    std::string lerr;
    load_replay_meta(dir, ef, m, false, &lerr);
    std::string mid = !m.match_id.empty() ? m.match_id : ef.match_id;
    std::wstring state_arg = a.value(L"--state-dir");
    std::wstring state = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
    bool allow = a.has(L"--allow-running") || a.has(L"--server-stopped");
    DeleteDemoResult dr = delete_library_demo(state, dir, ef, mid, allow);
    if (dr.ok) {
        cli_out(L"[delete-replay] ok file=" + ef.name +
                (ef.partial ? L" partial=1" : (dr.store_removed ? L" offline_store_removed=" + std::to_wstring(dr.store_entries_removed) : L" offline_store_removed=0")) +
                (dr.warning.empty() ? L"" : L" warning=" + utf8_to_wide(dr.warning)) + L"\n");
    } else {
        cli_err(L"[delete-replay] error: " + utf8_to_wide(dr.error) + L"\n");
        return dr.refused_running ? 3 : 1;
    }
    return 0;
}

int cli_add_demo(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::wstring input = a.value(L"--add-demo");
    if (trim_w(input).empty()) {
        cli_err(L"[add-demo] --add-demo needs a .prp file or demo folder path\n");
        return 2;
    }
    std::wstring out = cli_export_dir(a, base, cfg);
    AddDemoOptions opt;
    opt.name = a.value(L"--name");
    opt.date = a.value(L"--date");
    opt.import_to_offline = a.has(L"--import");
    std::wstring state_arg = a.value(L"--state-dir");
    opt.state_dir = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
    opt.account = a.value(L"--account", cfg.account);
    opt.allow_running = a.has(L"--allow-running") || a.has(L"--server-stopped");
    AddDemoResult r = add_demo_to_library(out, input, opt, base, cfg);
    if (a.has(L"--json")) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(r.ok));
        j.set("exit_code", JValue::integer(r.exit_code));
        j.set("match_id", JValue::string(r.match_id));
        j.set("name", JValue::string(wide_to_utf8(r.display_name)));
        j.set("happened_at", JValue::string(wide_to_utf8(r.happened_at)));
        j.set("source_path", JValue::string(wide_to_utf8(r.source_path)));
        j.set("library_rel", JValue::string(wide_to_utf8(r.library_rel)));
        j.set("prp_path", JValue::string(wide_to_utf8(r.prp_path)));
        j.set("folder", JValue::string(wide_to_utf8(r.folder)));
        j.set("meta_path", JValue::string(wide_to_utf8(r.meta_path)));
        j.set("duplicate", JValue::boolean(r.duplicate));
        j.set("duplicate_identical", JValue::boolean(r.duplicate_identical));
        j.set("updated_meta", JValue::boolean(r.updated_meta));
        j.set("import_requested", JValue::boolean(r.import_requested));
        j.set("imported", JValue::boolean(r.imported));
        j.set("import_skipped", JValue::boolean(r.import_skipped));
        j.set("import_message", JValue::string(r.import_message));
        j.set("import_error", JValue::string(r.import_error));
        j.set("error", JValue::string(r.error));
        cli_out_utf8(json_dump(j, 1) + "\n");
    } else {
        if (r.ok) {
            cli_out(L"[add-demo] ok match=" + utf8_to_wide(r.match_id) + L" name=\"" + r.display_name + L"\" date=" +
                    r.happened_at + L" file=" + r.library_rel + L" meta=" + r.meta_path + L"\n");
            if (r.duplicate)
                cli_out(L"[add-demo] duplicate identical content — library copy kept" +
                        std::wstring(r.updated_meta ? L" (metadata updated)" : L"") + L"\n");
            if (r.import_requested) {
                if (r.imported)
                    cli_out(L"[add-demo] offline game: " + utf8_to_wide(r.import_message) + L"\n");
                else
                    cli_err(L"[add-demo] offline import failed: " + utf8_to_wide(r.import_error) + L"\n");
            }
        } else {
            cli_err(L"[add-demo] error: " + utf8_to_wide(r.error) + L"\n");
        }
    }
    if (!r.ok) return r.exit_code > 0 ? r.exit_code : 1;
    if (r.import_requested && !r.imported) return 4;
    return 0;
}

bool parse_export_collision_policy(const CliArgs& a, ExportCollisionPolicy& pol, std::wstring& err) {
    err.clear();
    pol = ExportCollisionPolicy::KeepBoth;
    if (a.has(L"--on-collision")) {
        std::wstring v = lower_w(a.value(L"--on-collision"));
        if (v == L"keep-both" || v == L"keep_both" || v == L"keepboth") pol = ExportCollisionPolicy::KeepBoth;
        else if (v == L"replace") pol = ExportCollisionPolicy::Replace;
        else if (v == L"cancel") pol = ExportCollisionPolicy::Cancel;
        else {
            err = L"invalid --on-collision value (use keep-both|replace|cancel): " + a.value(L"--on-collision");
            return false;
        }
    } else if (a.has(L"--replace")) {
        pol = ExportCollisionPolicy::Replace;
    }
    return true;
}

JValue export_bundle_result_json(const ExportBundleResult& r) {
    JValue j = JValue::make_object();
    j.set("ok", JValue::boolean(r.ok));
    j.set("exit_code", JValue::integer(r.exit_code));
    j.set("outcome", JValue::string(r.outcome));
    j.set("error", JValue::string(r.error));
    j.set("name", JValue::string(wide_to_utf8(r.display_name)));
    j.set("sanitized_name", JValue::string(wide_to_utf8(r.sanitized_name)));
    j.set("destination_root", JValue::string(wide_to_utf8(r.destination_root)));
    j.set("requested_bundle_dir", JValue::string(wide_to_utf8(r.requested_bundle_dir)));
    j.set("bundle_dir", JValue::string(wide_to_utf8(r.bundle_dir)));
    j.set("prp_path", JValue::string(wide_to_utf8(r.prp_path)));
    j.set("meta_path", JValue::string(wide_to_utf8(r.meta_path)));
    j.set("collision", JValue::boolean(r.collision));
    j.set("collision_reason", JValue::string(r.collision_reason));
    j.set("collided_with", JValue::string(wide_to_utf8(r.collided_with)));
    j.set("kept_both", JValue::boolean(r.kept_both));
    j.set("replaced", JValue::boolean(r.replaced));
    j.set("cancelled", JValue::boolean(r.cancelled));
    return j;
}

int cli_export_bundle(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    ExportCollisionPolicy policy = ExportCollisionPolicy::KeepBoth;
    std::wstring perr;
    if (!parse_export_collision_policy(a, policy, perr)) {
        cli_err(L"[export-bundle] " + perr + L"\n");
        return 2;
    }
    std::wstring match_arg = a.value(L"--export-bundle");
    std::wstring dest_arg = a.value(L"--dest");
    if (trim_w(match_arg).empty() || trim_w(dest_arg).empty()) {
        cli_err(L"[export-bundle] usage: --export-bundle <match> --dest DIR [--on-collision keep-both|replace|cancel]\n");
        return 2;
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    ExportFile ef;
    if (!cli_find_export(dir, match_arg, ef)) {
        cli_err(L"[export-bundle] replay not found in " + dir + L": " + match_arg + L"\n");
        return 2;
    }
    ExportBundleResult r = export_replay_bundle(dir, ef, resolve_path(base, dest_arg), policy);
    if (a.has(L"--json")) {
        cli_out_utf8(json_dump(export_bundle_result_json(r), 1) + "\n");
    } else if (r.ok) {
        cli_out(L"[export-bundle] ok outcome=" + utf8_to_wide(r.outcome) + L" name=\"" + r.display_name + L"\" prp=" +
                r.prp_path + L" meta=" + r.meta_path + L"\n");
    } else {
        cli_err(L"[export-bundle] " + (r.cancelled ? std::wstring(L"cancelled") : std::wstring(L"error")) + L": " +
                utf8_to_wide(r.error) + L"\n");
    }
    if (r.ok) return 0;
    if (r.cancelled) return 4;
    return r.exit_code > 0 ? r.exit_code : 1;
}

int cli_export_all_bundles(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    ExportCollisionPolicy policy = ExportCollisionPolicy::KeepBoth;
    std::wstring perr;
    if (!parse_export_collision_policy(a, policy, perr)) {
        cli_err(L"[export-all-bundles] " + perr + L"\n");
        return 2;
    }
    std::wstring dest_arg = a.value(L"--dest");
    if (trim_w(dest_arg).empty()) {
        cli_err(L"[export-all-bundles] usage: --export-all-bundles --dest DIR [--on-collision keep-both|replace|cancel]\n");
        return 2;
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    auto entries = list_replay_entries(dir, false);
    std::vector<ExportFile> files;
    for (const auto& e : entries)
        if (!e.file.partial) files.push_back(e.file);
    if (files.empty()) {
        cli_err(L"[export-all-bundles] no complete library replays found in " + dir + L"\n");
        return 2;
    }
    ExportBundleOptions opt;
    opt.policy = policy;
    auto results = export_replay_bundles(dir, files, resolve_path(base, dest_arg), opt);
    int okc = 0, keepc = 0, replc = 0, cancc = 0, errc = 0;
    for (const auto& r : results) {
        if (r.ok) ++okc;
        if (r.kept_both) ++keepc;
        if (r.replaced) ++replc;
        if (r.cancelled) ++cancc;
        if (!r.ok && !r.cancelled) ++errc;
    }
    if (a.has(L"--json")) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(errc == 0 && cancc == 0));
        j.set("count", JValue::uinteger(results.size()));
        j.set("succeeded", JValue::integer(okc));
        j.set("kept_both", JValue::integer(keepc));
        j.set("replaced", JValue::integer(replc));
        j.set("cancelled", JValue::integer(cancc));
        j.set("errors", JValue::integer(errc));
        JValue arr = JValue::make_array();
        for (const auto& r : results) arr.arr.push_back(export_bundle_result_json(r));
        j.set("results", std::move(arr));
        cli_out_utf8(json_dump(j, 1) + "\n");
    } else {
        for (size_t i = 0; i < results.size(); ++i) {
            const auto& r = results[i];
            std::wstring line = L"[export-all-bundles] item=" + std::to_wstring(i + 1) + L" outcome=" +
                                utf8_to_wide(r.outcome) + L" ok=" + (r.ok ? L"true" : L"false") + L" name=\"" +
                                r.display_name + L"\"";
            if (r.ok) line += L" prp=" + r.prp_path;
            if (!r.error.empty()) line += L" error=" + utf8_to_wide(r.error);
            if (r.ok) cli_out(line + L"\n");
            else cli_err(line + L"\n");
        }
        cli_out(L"[export-all-bundles] total=" + std::to_wstring(results.size()) + L" ok=" + std::to_wstring(okc) +
                L" kept_both=" + std::to_wstring(keepc) + L" replaced=" + std::to_wstring(replc) + L" cancelled=" +
                std::to_wstring(cancc) + L" errors=" + std::to_wstring(errc) + L"\n");
    }
    if (errc > 0) return 1;
    if (cancc > 0) return 4;
    return 0;
}

int cli_migrate_replay_meta(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    bool revert = a.has(L"--revert");
    MetaMigrationReport rep = revert ? revert_replay_meta_map_mode(dir) : migrate_replay_meta_map_mode(dir);
    if (a.has(L"--json")) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(rep.errors == 0));
        j.set("reverted", JValue::boolean(revert));
        j.set("directory", JValue::string(wide_to_utf8(dir)));
        j.set("scanned", JValue::integer(rep.scanned));
        j.set("corrected", JValue::integer(rep.corrected));
        j.set("reverted_count", JValue::integer(rep.reverted));
        j.set("errors", JValue::integer(rep.errors));
        JValue files = JValue::make_array();
        for (const auto& f : rep.changed_files) files.arr.push_back(JValue::string(f));
        j.set("changed_files", std::move(files));
        JValue errs = JValue::make_array();
        for (const auto& e : rep.error_messages) errs.arr.push_back(JValue::string(e));
        j.set("error_messages", std::move(errs));
        cli_out_utf8(json_dump(j, 1) + "\n");
    } else {
        cli_out(L"[migrate-replay-meta] dir=" + dir + L" scanned=" + std::to_wstring(rep.scanned) + L" corrected=" +
                std::to_wstring(rep.corrected) + L" reverted=" + std::to_wstring(rep.reverted) + L" errors=" +
                std::to_wstring(rep.errors) + L"\n");
        for (const auto& f : rep.changed_files) cli_out(L"[migrate-replay-meta] changed " + utf8_to_wide(f) + L"\n");
        for (const auto& e : rep.error_messages) cli_err(L"[migrate-replay-meta] error " + utf8_to_wide(e) + L"\n");
    }
    return rep.errors > 0 ? 1 : 0;
}

int cli_clear_stale_marker(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    std::wstring state_arg = a.value(L"--state-dir");
    std::wstring state = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
    ClearStaleMarkerResult r = clear_stale_admin_marker(state, false);
    if (a.has(L"--json")) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(r.ok));
        j.set("removed", JValue::boolean(r.removed));
        j.set("refused_active", JValue::boolean(r.refused_active));
        j.set("exit_code", JValue::integer(r.exit_code));
        j.set("error", JValue::string(r.error));
        j.set("admin_path", JValue::string(wide_to_utf8(r.admin_path)));
        j.set("backup_path", JValue::string(wide_to_utf8(r.backup_path)));
        cli_out_utf8(json_dump(j, 1) + "\n");
    } else if (r.ok) {
        if (r.removed)
            cli_out(L"[clear-stale-marker] ok removed=1 admin=" + r.admin_path + L" backup=" + r.backup_path + L"\n");
        else
            cli_out(L"[clear-stale-marker] ok removed=0 (no admin.json marker present)\n");
    } else {
        cli_err(L"[clear-stale-marker] error: " + utf8_to_wide(r.error) + L"\n");
    }
    if (r.ok) return 0;
    return r.exit_code > 0 ? r.exit_code : 1;
}

int cli_check_live(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    std::wstring match_arg = a.value(L"--check-live");
    if (trim_w(match_arg).empty()) {
        cli_err(L"[check-live] --check-live needs a match id\n");
        return 2;
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    ExportFile ef;
    if (!cli_find_export(dir, match_arg, ef)) {
        cli_err(L"[check-live] replay not found in " + dir + L": " + match_arg + L"\n");
        return 2;
    }
    std::wstring root = a.value(L"--root");
    int timeout = int_arg(a, L"--timeout", 3000);
    CheckLiveResult r = check_live_entry(dir, ef, root, timeout);
    if (a.has(L"--json")) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(r.ok));
        j.set("error", JValue::string(r.error));
        j.set("match_id", JValue::string(r.match_id));
        j.set("root", JValue::string(r.root));
        j.set("status", JValue::string(r.status));
        j.set("expired", JValue::boolean(r.expired));
        j.set("http_status", JValue::integer(r.http_status));
        j.set("chunks", JValue::uinteger(r.chunks));
        j.set("wire_bytes", JValue::uinteger(r.wire_bytes));
        j.set("duration_s", JValue::real(r.duration_s));
        cli_out_utf8(json_dump(j, 1) + "\n");
    } else if (r.ok) {
        cli_out(L"[check-live] ok match=" + utf8_to_wide(r.match_id) + L" status=" + utf8_to_wide(r.status) +
                (r.expired ? L" (EXPIRED)" : L" (LIVE)") + L" http=" + std::to_wstring(r.http_status) + L" root=" +
                utf8_to_wide(r.root) + L"\n");
    } else {
        cli_err(L"[check-live] error: " + utf8_to_wide(r.error) + L"\n");
    }
    return r.ok ? 0 : 1;
}

int cli_add_to_offline(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    std::wstring match_arg = a.value(L"--add-to-offline");
    if (trim_w(match_arg).empty()) {
        cli_err(L"[add-to-offline] --add-to-offline needs a match id\n");
        return 2;
    }
    std::wstring dir = cli_export_dir(a, base, cfg);
    ExportFile ef;
    if (!cli_find_export(dir, match_arg, ef)) {
        cli_err(L"[add-to-offline] replay not found in " + dir + L": " + match_arg + L"\n");
        return 2;
    }
    if (ef.partial) {
        cli_err(L"[add-to-offline] partial replay cannot be imported (complete it first)\n");
        return 2;
    }
    ReplayMeta m;
    std::string lerr;
    load_replay_meta(dir, ef, m, false, &lerr);
    std::string mid = !m.match_id.empty() ? m.match_id : ef.match_id;
    std::wstring state_arg = a.value(L"--state-dir");
    std::wstring state = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
    bool allow = a.has(L"--allow-running") || a.has(L"--server-stopped");
    AddOfflineResult r = add_to_offline_store(base, cfg, state, ef.full_path, mid, a.value(L"--account", cfg.account),
                                               allow, a.has(L"--replace"));
    if (a.has(L"--json")) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(r.ok));
        j.set("already", JValue::boolean(r.already));
        j.set("exit_code", JValue::integer(r.exit_code));
        j.set("error", JValue::string(r.error));
        j.set("match_id", JValue::string(mid));
        j.set("copied_path", JValue::string(wide_to_utf8(r.copied_path)));
        cli_out_utf8(json_dump(j, 1) + "\n");
    } else if (r.ok) {
        cli_out(L"[add-to-offline] ok match=" + utf8_to_wide(mid) +
                (r.already ? L" (already in Offline Game)" : L" (added to Offline Game)") + L"\n");
    } else {
        cli_err(L"[add-to-offline] error: " + utf8_to_wide(r.error) + L"\n");
    }
    if (!r.ok) return r.exit_code > 0 ? r.exit_code : 1;
    return 0;
}

int cli_remove_from_offline(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    std::wstring match_arg = a.value(L"--remove-from-offline");
    if (trim_w(match_arg).empty()) {
        cli_err(L"[remove-from-offline] --remove-from-offline needs a match id\n");
        return 2;
    }
    std::wstring state_arg = a.value(L"--state-dir");
    std::wstring state = state_arg.empty() ? join_path(base, L"state") : resolve_path(base, state_arg);
    RemoveOfflineResult r =
        remove_from_offline_store(state, wide_to_utf8(trim_w(match_arg)), a.has(L"--allow-running") || a.has(L"--server-stopped"));
    if (a.has(L"--json")) {
        JValue j = JValue::make_object();
        j.set("ok", JValue::boolean(r.ok));
        j.set("found", JValue::boolean(r.found));
        j.set("removed", JValue::integer(r.removed));
        j.set("exit_code", JValue::integer(r.exit_code));
        j.set("error", JValue::string(r.error));
        j.set("index_path", JValue::string(wide_to_utf8(r.index_path)));
        JValue files = JValue::make_array();
        for (const auto& f : r.removed_files) files.arr.push_back(JValue::string(f));
        j.set("removed_files", std::move(files));
        cli_out_utf8(json_dump(j, 1) + "\n");
    } else if (r.ok) {
        cli_out(L"[remove-from-offline] ok match=" + trim_w(match_arg) + L" removed=" + std::to_wstring(r.removed) +
                L" files=" + std::to_wstring(r.removed_files.size()) + L"\n");
    } else {
        cli_err(L"[remove-from-offline] error: " + utf8_to_wide(r.error) + L"\n");
    }
    if (!r.ok) return r.exit_code > 0 ? r.exit_code : 1;
    return 0;
}

int cli_inject_overlay_impl(const CliArgs& a, bool full_suite) {
    cli_init();
    const wchar_t* tag = full_suite ? L"inject-full-suite" : L"inject-overlay";
    std::wstring pfx = std::wstring(L"[") + tag + L"] ";
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::wstring game_arg = a.value(L"--game");
    if (!game_arg.empty()) cfg.game_path = game_arg;
    std::wstring pid_arg = a.value(L"--pid");
    DWORD pid = 0;
    if (!pid_arg.empty()) {
        wchar_t* end = nullptr;
        unsigned long v = wcstoul(pid_arg.c_str(), &end, 10);
        if (end == pid_arg.c_str() || *end != 0 || v == 0) {
            cli_err(pfx + L"error: invalid --pid value: " + pid_arg + L"\n");
            return 1;
        }
        pid = (DWORD)v;
    } else {
        std::wstring exe = game_exe_name(cfg);
        if (exe.empty()) {
            cli_err(pfx + L"error: game executable is not configured (set game_path in config.json or pass --game PATH)\n");
            return 1;
        }
        auto pids = find_processes(exe);
        if (pids.empty()) {
            cli_err(pfx + L"error: " + exe + L" is not running\n");
            std::wstring line = std::wstring(full_suite ? L"full-suite cli " : L"cli ") + L"failed pid=(none) game=" + exe +
                                L" error=process not running";
            log_overlay_inject(base, line);
            return 1;
        }
        pid = pids[0];
    }
    std::wstring ov_arg = a.value(L"--overlay");
    std::wstring ov;
    if (!ov_arg.empty()) {
        ov = ov_arg;
        if (!is_abs_path(ov)) {
            std::wstring b = resolve_path(base, ov);
            if (file_exists(b)) ov = b;
        }
        if (!file_exists(ov)) {
            cli_err(pfx + L"error: overlay DLL not found: " + ov + L"\n");
            log_overlay_inject(base, std::wstring(full_suite ? L"full-suite cli " : L"cli ") + L"failed pid=" +
                                         std::to_wstring(pid) + L" dll=" + ov + L" error=overlay DLL not found");
            return 1;
        }
    } else {
        bool found = false;
        ov = resolve_overlay_dll(base, cfg, &found);
        if (!found) {
            cli_err(pfx + L"error: overlay DLL not found: " + ov +
                    L" (place it there, set overlay_dll in config.json, or pass --overlay PATH)\n");
            log_overlay_inject(base, std::wstring(full_suite ? L"full-suite cli " : L"cli ") + L"failed pid=" +
                                         std::to_wstring(pid) + L" dll=" + ov + L" error=overlay DLL not found");
            return 1;
        }
    }
    if (full_suite) {
        cli_err(L"[inject-full-suite] WARNING: live game injection of iris Full Suite is experimental/unsupported; it may "
                L"crash the game, trigger anti-cheat/false-positive bans, or violate server rules. Proceeding because "
                L"--accept-injection-risk was given.\n");
        log_overlay_inject(base, L"full-suite cli requested pid=" + std::to_wstring(pid) + L" dll=" + ov +
                                      L" risk=accepted");
    }
    InjectResult ir = inject_dll(pid, ov);
    std::wstring line = std::wstring(full_suite ? L"full-suite cli " : L"cli ") + L"pid=" + std::to_wstring(ir.pid) +
                        L" dll=" + (ir.dll.empty() ? ov : ir.dll) + L" ok=" + (ir.ok ? L"true" : L"false") +
                        (ir.already_loaded ? L" already_loaded=true" : L"");
    if (!ir.preloaded.empty()) {
        line += L" preloaded=";
        for (size_t i = 0; i < ir.preloaded.size(); ++i) {
            if (i) line += L",";
            line += ir.preloaded[i];
        }
    }
    if (!ir.error.empty()) line += L" error=" + utf8_to_wide(ir.error);
    if (full_suite) line += L" risk=accepted";
    log_overlay_inject(base, line);
    cli_out(pfx + line + L"\n");
    if (!ir.ok) {
        cli_err(pfx + L"error: " + utf8_to_wide(ir.error) + L"\n");
        return 1;
    }
    if (full_suite)
        cli_out(L"[inject-full-suite] risk note: live injection is experimental/unsupported; you accepted full responsibility.\n");
    return 0;
}

int cli_inject_overlay(const CliArgs& a) { return cli_inject_overlay_impl(a, false); }

int cli_inject_full_suite(const CliArgs& a) {
    cli_init();
    if (!a.has(L"--accept-injection-risk") && !a.has(L"--i-understand-risk")) {
        cli_err(L"[inject-full-suite] LIVE GAME INJECTION - USE AT YOUR OWN RISK\n");
        cli_err(L"[inject-full-suite] iris Full Suite injection into a running live/official game is experimental and "
                L"unsupported.\n");
        cli_err(L"[inject-full-suite] It may not work fully, may crash or destabilize the game, and may trigger "
                L"false-positive anti-cheat detections, automated bans, or violate server rules.\n");
        cli_err(L"[inject-full-suite] Only use it on your own account and at your own risk; prefer Play Offline or a "
                L"private test environment.\n");
        cli_err(L"[inject-full-suite] REFUSED: re-run with --accept-injection-risk to confirm you understand and accept "
                L"full responsibility. Nothing was injected.\n");
        return 2;
    }
    return cli_inject_overlay_impl(a, true);
}

int cli_print_play_command(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    apply_game_override(a, cfg);
    std::wstring game_path = effective_game_path(cfg);
    std::wstring game_exe = game_exe_name(cfg);
    OpenwatchPaths ow = resolve_openwatch(base, cfg);
    std::wstring exe = ow.exe;
    std::wstring dir = ow.dir;
    std::wstring logdir = resolve_path(base, cfg.log_dir.empty() ? kDefaultLogDir : cfg.log_dir);
    std::wstring state = join_path(base, L"state");
    JValue root = JValue::make_object();
    root.set("base_dir", JValue::string(wide_to_utf8(base)));
    root.set("game_path", JValue::string(wide_to_utf8(game_path)));
    root.set("game_exe", JValue::string(wide_to_utf8(game_exe)));
    root.set("game_path_exists", JValue::boolean(!game_path.empty() && file_exists(game_path)));
    if (game_path.empty())
        root.set("game_note", JValue::string("game executable is not configured: set game_path in config.json or pass --game PATH"));
    else if (!file_exists(game_path))
        root.set("game_note", JValue::string("game executable not found: " + wide_to_utf8(game_path)));
    root.set("openwatch_exe", JValue::string(wide_to_utf8(exe)));
    root.set("openwatch_present", JValue::boolean(file_exists(exe)));
    root.set("openwatch_dir", JValue::string(wide_to_utf8(dir)));
    root.set("log_dir", JValue::string(wide_to_utf8(logdir)));
    root.set("state_dir", JValue::string(wide_to_utf8(state)));
    root.set("iris_home", JValue::string(wide_to_utf8(base)));
    root.set("env", JValue::string("OPENWATCH_CONFIG_DIR=" + wide_to_utf8(state)));
    {
        JValue ev = JValue::make_object();
        ev.set("OPENWATCH_CONFIG_DIR", JValue::string(wide_to_utf8(state)));
        ev.set("IRIS_LIBRARY_DIR", JValue::string(wide_to_utf8(effective_export_dir(base, cfg))));
        ev.set("IRIS_HOME", JValue::string(wide_to_utf8(base)));
        ev.set("IRIS_HOME", JValue::string(wide_to_utf8(base)));
        root.set("openwatch_child_env", std::move(ev));
    }
    {
        StaleMarkerStatus sm = check_stale_marker(state, false);
        JValue sj = JValue::make_object();
        sj.set("admin_present", JValue::boolean(sm.admin_present));
        sj.set("openwatch_running", JValue::boolean(sm.openwatch_running));
        sj.set("active", JValue::boolean(sm.active));
        sj.set("stale", JValue::boolean(sm.stale));
        sj.set("admin_path", JValue::string(wide_to_utf8(sm.admin_path)));
        root.set("stale_marker", std::move(sj));
    }
    JValue ports = JValue::make_object();
    const OpenwatchPorts& po = cfg.openwatch_ports;
    ports.set("bnet", JValue::integer(po.bnet));
    ports.set("signon", JValue::integer(po.signon));
    ports.set("relay", JValue::integer(po.relay));
    ports.set("lobby", JValue::integer(po.lobby));
    ports.set("game", JValue::integer(po.game));
    ports.set("replays", JValue::integer(po.replays));
    ports.set("ingest", JValue::integer(po.ingest));
    root.set("openwatch_ports", std::move(ports));
    root.set("play_21_9", JValue::boolean(cfg.play_21_9));
    root.set("play_21_9_settings_ini", JValue::string(wide_to_utf8(overwatch_settings_ini_path())));
    {
        RenderScaleCheck rscale = check_render_scale_100();
        root.set("render_scale_100", JValue::boolean(rscale.ok));
        root.set("render_scale_value", JValue::real(rscale.value));
        root.set("render_scale_check", JValue::string(rscale.ok ? std::string("ok (100% render scale)")
                                                               : wide_to_utf8(rscale.error)));
    }
    root.set("play_command", JValue::string(wide_to_utf8(build_play_command(base, cfg))));
    JValue owp = JValue::make_array();
    for (DWORD p : find_processes(L"openwatch.exe")) owp.arr.push_back(JValue::uinteger(p));
    root.set("openwatch_pids", std::move(owp));
    JValue gp = JValue::make_array();
    if (!game_exe.empty()) {
        for (DWORD p : find_processes(game_exe)) gp.arr.push_back(JValue::uinteger(p));
    }
    root.set("game_pids", gp);
    root.set("mygame_pids", gp);  // backward-compatible alias
    root.set("import_mode", JValue::string("built-in"));
    cli_out_utf8(json_dump(root, 1) + "\n");
    return 0;
}

int cli_import(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::wstring prp = a.value(L"--import");
    if (prp.empty()) {
        cli_err(L"[import] --import needs a .prp file path\n");
        return 2;
    }
    ImportOptions opt;
    opt.state_dir = a.value(L"--state-dir", join_path(base, L"state"));
    opt.account = a.value(L"--account", cfg.account);
    opt.account_id = a.value(L"--account-id");
    opt.name = a.value(L"--name");
    opt.match = a.value(L"--match");
    opt.instance = int_arg(a, L"--instance", 2);
    opt.team = int_arg(a, L"--team", 1);
    opt.winner = int_arg(a, L"--winner", -1);
    opt.when = a.value(L"--when");
    opt.replace = a.has(L"--replace");
    opt.dry_run = a.has(L"--dry-run");
    opt.allow_running = a.has(L"--allow-running");
    opt.allow_training = a.has(L"--allow-training");
    ImportResult im = run_import_native(base, cfg, prp, opt);
    cli_out(L"[import] importer: " + im.cmdline + L"\n");
    if (!im.error.empty()) {
        cli_err(L"[import] error: " + im.error + L"\n");
        return im.exit_code > 0 ? im.exit_code : 2;
    }
    cli_out_utf8(im.output);
    if (im.output.empty() || im.output.back() != '\n') cli_out(L"\n");
    cli_out(L"[import] exit=" + std::to_wstring(im.exit_code) + L" ok=" + (im.ok ? L"true" : L"false") + L"\n");
    return im.ok ? 0 : (im.exit_code != 0 ? im.exit_code : 1);
}

int cli_prepare(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
        cli_err(L"[config] " + utf8_to_wide(cfg_err) + L" (using defaults)\n");
    }
    std::wstring state = a.value(L"--state-dir", join_path(base, L"state"));
    std::wstring game = a.value(L"--game", effective_game_path(cfg));
    if (game.empty()) {
        cli_err(L"[prepare] failed (resolve): Game executable is not configured. Set game_path in config.json or pass --game PATH.\n");
        return 1;
    }
    FirstRunResult fr = ensure_openwatch_first_run(
        base, cfg, state, game, [](const std::wstring& s) { cli_out(L"[prepare] " + s + L"\n"); }, nullptr);
    for (const auto& line : fr.log_lines) cli_out(L"[prepare] " + utf8_to_wide(line) + L"\n");
    if (!fr.output.empty()) {
        cli_out_utf8(fr.output);
        if (fr.output.back() != '\n') cli_out(L"\n");
    }
    if (!fr.ok) {
        cli_err(L"[prepare] failed (" + utf8_to_wide(fr.step) + L"): " + utf8_to_wide(fr.error) + L"\n");
        return fr.cancelled ? 130 : 1;
    }
    cli_out(L"[prepare] ok\n");
    return 0;
}

int cli_set_game(const CliArgs& a) {
    cli_init();
    std::wstring base = base_dir();
    Config cfg;
    std::string cfg_err;
    if (!load_or_create_config(base, cfg, cfg_err, nullptr)) {
        cfg = Config{};
        cfg.export_dir = effective_export_dir(base, cfg);
    }
    std::wstring p = a.value(L"--set-game");
    if (p.empty()) {
        cli_err(L"[set-game] --set-game needs a game executable path\n");
        return 2;
    }
    if (p.size() >= 2 && p.front() == L'"' && p.back() == L'"') p = p.substr(1, p.size() - 2);
    if (!is_abs_path(p)) {
        wchar_t buf[4096];
        DWORD n = GetFullPathNameW(p.c_str(), _countof(buf), buf, nullptr);
        if (n > 0 && n < _countof(buf)) p = std::wstring(buf, n);
    }
    if (!file_exists(p)) {
        cli_err(L"[set-game] error: game executable not found: " + p + L"\n");
        return 1;
    }
    cfg.game_path = p;
    std::string serr;
    if (!save_config(base, cfg, serr)) {
        cli_err(L"[set-game] error: cannot write config.json: " + utf8_to_wide(serr) + L"\n");
        return 1;
    }
    cli_out(L"[set-game] game_path=" + p + L"\n");
    cli_out(L"[set-game] game_exe=" + game_exe_name(cfg) + L"\n");
    return 0;
}

}  // namespace

}  // namespace ct

int WINAPI wWinMain(HINSTANCE hInst, HINSTANCE, PWSTR, int nCmdShow) {
    int argc = 0;
    LPWSTR* argv = CommandLineToArgvW(GetCommandLineW(), &argc);
    ct::CliArgs a;
    if (argv) {
        for (int i = 1; i < argc; ++i) a.v.push_back(argv[i]);
        LocalFree(argv);
    }
    if (a.v.empty()) return ct::run_gui(hInst, nCmdShow);
    if (a.has(L"--help") || a.has(L"-h") || a.has(L"/?")) {
        ct::cli_init();
        ct::print_usage();
        return 0;
    }
    if (a.has(L"--set-game")) return ct::cli_set_game(a);
    if (a.has(L"--selftest")) {
        ct::cli_init();
        std::wstring fixture = a.value(L"--fixture", ct::default_fixture_dir());
        return ct::run_selftest(fixture);
    }
    if (a.has(L"--status")) return ct::cli_status(a);
    if (a.has(L"--capture-once")) return ct::cli_capture_once(a);
    if (a.has(L"--fetch-match") || a.has(L"--harvest-match")) return ct::cli_fetch_match(a);
    if (a.has(L"--scan-live")) return ct::cli_scan_live(a);
    if (a.has(L"--harvest-live")) return ct::cli_harvest_live(a);
    if (a.has(L"--harvest-local")) return ct::cli_harvest_local(a);
    if (a.has(L"--list-replays")) return ct::cli_list_replays(a);
    if (a.has(L"--set-replay-meta")) return ct::cli_set_replay_meta(a);
    if (a.has(L"--repair-replay-meta")) return ct::cli_repair_replay_meta(a);
    if (a.has(L"--delete-replay")) return ct::cli_delete_replay(a);
    if (a.has(L"--add-demo")) return ct::cli_add_demo(a);
    if (a.has(L"--export-bundle")) return ct::cli_export_bundle(a);
    if (a.has(L"--export-all-bundles")) return ct::cli_export_all_bundles(a);
    if (a.has(L"--migrate-replay-meta")) return ct::cli_migrate_replay_meta(a);
    if (a.has(L"--clear-stale-marker")) return ct::cli_clear_stale_marker(a);
    if (a.has(L"--check-live")) return ct::cli_check_live(a);
    if (a.has(L"--add-to-offline")) return ct::cli_add_to_offline(a);
    if (a.has(L"--remove-from-offline")) return ct::cli_remove_from_offline(a);
    if (a.has(L"--inject-overlay")) return ct::cli_inject_overlay(a);
    if (a.has(L"--inject-full-suite")) return ct::cli_inject_full_suite(a);
    if (a.has(L"--print-play-command")) return ct::cli_print_play_command(a);
    if (a.has(L"--import")) return ct::cli_import(a);
    if (a.has(L"--prepare")) return ct::cli_prepare(a);
    // `iris.exe --game PATH` (no other mode) starts the GUI with a one-run override.
    if (a.has(L"--game") && a.v.size() == 2) return ct::run_gui(hInst, nCmdShow, a.value(L"--game"));
    ct::cli_init();
    ct::cli_err(L"iris: unknown arguments\n\n");
    ct::print_usage();
    return 2;
}
