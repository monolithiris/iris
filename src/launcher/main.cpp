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
#include <string>
#include <vector>

#include "capture.h"
#include "gui.h"
#include "harvest.h"
#include "http.h"
#include "import.h"
#include "json.h"
#include "memory.h"
#include "overlay.h"
#include "prp.h"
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
        L"                                      offline selftest (ReplayArchive fixture + loopback HTTP)\n"
        L"  iris.exe --status [--pid N] [--game PATH]\n"
        L"                                      print JSON status (game, controller, replay, exports)\n"
        L"  iris.exe --capture-once [--pid N] [--game PATH] [--root URL] [--out DIR]\n"
        L"                                  [--retries N] [--retry-delay S] [--timeout S]\n"
        L"                                      one read-only live poll + capture (server fetch + live buffers)\n"
        L"  iris.exe --fetch-match <match> [--root URL] [--out DIR] [--manifest PATH]\n"
        L"                                  [--retries N] [--retry-delay S] [--timeout S]\n"
        L"                                      fetch + verify + assemble without the game\n"
        L"  iris.exe --harvest-match <match> [--root URL] [--out DIR] [--manifest FILE]\n"
        L"                                  [--retries N] [--retry-delay S] [--timeout S]\n"
        L"                                      headless HTTP harvest alias for --fetch-match\n"
        L"  iris.exe --harvest-local [--state-dir DIR] [--out DIR] [--force]\n"
        L"                                      export finished local OpenWatch replays (no game/server needed)\n"
        L"  iris.exe --inject-overlay [--pid N] [--game PATH] [--overlay PATH]\n"
        L"                                      inject the editor overlay DLL into a running game now\n"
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
        if (!read_file(manifest_arg, local_raw)) {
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
    CaptureInput ci;
    ci.cfg = &cfg;
    ci.match_id = match;
    ci.out_dir = a.value(L"--out");
    ci.root = a.value(L"--root");
    if (have_local) ci.local_manifest_raw = &local_raw;
    ci.timeout_s = int_arg(a, L"--timeout", cfg.http_timeout_s);
    ci.retries = int_arg(a, L"--retries", cfg.http_retries);
    ci.retry_delay_s = dbl_arg(a, L"--retry-delay", cfg.http_retry_delay_s);
    ci.progress = [](const std::wstring& s) { cli_out(L"[fetch] " + s + L"\n"); };
    CaptureResult cr = capture_replay(ci);
    print_capture_result(cr);
    return cr.ok ? 0 : 3;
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
    HarvestSummary hs =
        harvest_local_replays(state, out, force, nullptr, [](const std::wstring& s) { cli_out(L"[harvest] " + s + L"\n"); });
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

int cli_inject_overlay(const CliArgs& a) {
    cli_init();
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
            cli_err(L"[inject-overlay] error: invalid --pid value: " + pid_arg + L"\n");
            return 1;
        }
        pid = (DWORD)v;
    } else {
        std::wstring exe = game_exe_name(cfg);
        if (exe.empty()) {
            cli_err(L"[inject-overlay] error: game executable is not configured (set game_path in config.json or pass --game PATH)\n");
            return 1;
        }
        auto pids = find_processes(exe);
        if (pids.empty()) {
            cli_err(L"[inject-overlay] error: " + exe + L" is not running\n");
            std::wstring line = L"cli failed pid=(none) game=" + exe + L" error=process not running";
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
            cli_err(L"[inject-overlay] error: overlay DLL not found: " + ov + L"\n");
            log_overlay_inject(base, L"cli failed pid=" + std::to_wstring(pid) + L" dll=" + ov +
                                         L" error=overlay DLL not found");
            return 1;
        }
    } else {
        bool found = false;
        ov = resolve_overlay_dll(base, cfg, &found);
        if (!found) {
            cli_err(L"[inject-overlay] error: overlay DLL not found: " + ov +
                    L" (place it there, set overlay_dll in config.json, or pass --overlay PATH)\n");
            log_overlay_inject(base, L"cli failed pid=" + std::to_wstring(pid) + L" dll=" + ov +
                                         L" error=overlay DLL not found");
            return 1;
        }
    }
    InjectResult ir = inject_dll(pid, ov);
    std::wstring line = L"cli pid=" + std::to_wstring(ir.pid) + L" dll=" + (ir.dll.empty() ? ov : ir.dll) +
                        L" ok=" + (ir.ok ? L"true" : L"false") +
                        (ir.already_loaded ? L" already_loaded=true" : L"");
    if (!ir.preloaded.empty()) {
        line += L" preloaded=";
        for (size_t i = 0; i < ir.preloaded.size(); ++i) {
            if (i) line += L",";
            line += ir.preloaded[i];
        }
    }
    if (!ir.error.empty()) line += L" error=" + utf8_to_wide(ir.error);
    log_overlay_inject(base, line);
    cli_out(L"[inject-overlay] " + line + L"\n");
    if (!ir.ok) {
        cli_err(L"[inject-overlay] error: " + utf8_to_wide(ir.error) + L"\n");
        return 1;
    }
    return 0;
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
    root.set("env", JValue::string("OPENWATCH_CONFIG_DIR=" + wide_to_utf8(state)));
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
    if (a.has(L"--harvest-local")) return ct::cli_harvest_local(a);
    if (a.has(L"--inject-overlay")) return ct::cli_inject_overlay(a);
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
