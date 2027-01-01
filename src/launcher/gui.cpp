// gui.cpp -- iris Win32 window: launcher buttons + read-only replay capture UI.
#include "gui.h"

#include <shellapi.h>

#include <algorithm>
#include <atomic>
#include <cstdio>
#include <functional>
#include <memory>
#include <mutex>
#include <string>
#include <thread>
#include <vector>

#include "capture.h"
#include "harvest.h"
#include "http.h"
#include "import.h"
#include "memory.h"
#include "overlay.h"
#include "util.h"

namespace ct {

namespace {

enum {
    IDC_STATUS = 101,
    IDC_BTN_PLAY,
    IDC_BTN_STOP,
    IDC_BTN_CAPTURE,
    IDC_BTN_OPEN,
    IDC_BTN_EDITOR,
    IDC_BTN_IMPORT,
    IDC_CHK_AUTO,
    IDC_LBL_FILES,
    IDC_LIST,
    IDC_BTN_HARVEST,
    IDC_CHK_HARVEST
};

const UINT WM_APP_WORKER_DONE = WM_APP + 1;
const UINT WM_APP_PROGRESS = WM_APP + 2;
const UINT WM_APP_OVERLAY_DONE = WM_APP + 3;
const UINT_PTR TIMER_POLL = 1;
const ULONGLONG AUTO_RETRY_MS = 30000;

struct WorkerOutcome {
    int op = 0;  // 1 = scan, 2 = capture, 3 = import
    bool scan_performed = false;
    bool game_present = false;
    DWORD pid = 0;
    uint64_t base = 0;
    uint64_t ctl_addr = 0;
    ScanStats scan;
    std::vector<uint64_t> ctl_addrs;
    bool controller_found = false;
    std::string kind, match_id, source, ds_base;
    bool active = false;
    uint32_t status = 0;
    size_t chunk_count = 0, decoded_ready = 0;
    double duration_s = 0.0, clock_s = 0.0;
    bool has_header = false;
    uint32_t build = 0;
    std::string attach_error;
    bool has_capture = false;
    CaptureResult cap;
    bool has_import = false;
    ImportResult imp;
    bool has_prep = false;
    FirstRunResult prep;
    bool has_harvest = false;
    HarvestSummary harvest;
    std::wstring message;
};

struct App {
    HINSTANCE inst = nullptr;
    HWND hwnd = nullptr;
    HFONT font = nullptr;
    std::wstring base;
    Config cfg;
    std::string cfg_err;
    std::wstring footer_note;

    HWND lblStatus = nullptr, btnPlay = nullptr, btnStop = nullptr, btnCapture = nullptr, btnOpen = nullptr,
         btnEditor = nullptr, btnImport = nullptr, chkAuto = nullptr, lblFiles = nullptr, lstFiles = nullptr,
         btnHarvest = nullptr, chkHarvest = nullptr;

    // OpenWatch child started by Play Offline (own process tree only, via job object)
    HANDLE job = nullptr;
    HANDLE child = nullptr;
    DWORD childPid = 0;
    bool childRunning = false;
    bool jobAssigned = false;
    std::vector<DWORD> extOpenwatchProcs;  // any openwatch.exe processes observed by the poll (read-only Toolhelp32)

    // Read-only polling state
    bool gameRunning = false;
    size_t gameCount = 0;
    DWORD gamePid = 0;
    uint64_t gameBase = 0;
    Target pollTarget;
    bool pollTargetOpen = false;
    std::string attachError;
    bool ctlCacheValid = false;
    std::vector<uint64_t> ctlAddrs;
    uint64_t ctlPollAddr = 0;
    ULONGLONG lastScanTick = 0;
    bool ctlFound = false;
    std::string ctlKind = "idle";
    std::string ctlMatch;
    bool ctlActive = false;
    uint32_t ctlStatus = 0;
    uint32_t ctlBuild = 0;
    size_t ctlChunks = 0, ctlDecodedReady = 0;
    double ctlDuration = 0.0, ctlClock = 0.0;
    std::string ctlSource;

    // Auto monitor dedupe by match id
    std::wstring autoMatch;
    bool autoComplete = false;
    ULONGLONG autoLastAttempt = 0;

    // Worker
    std::thread worker;
    std::atomic<bool> busy{false};
    std::atomic<bool> cancel{false};
    std::mutex mu;
    std::wstring progressText;
    WorkerOutcome outcome;
    int workerOp = 0;  // 1 scan, 2 capture, 3 import, 4 play first-run prep, 5 local harvest
    bool inPoll = false;

    // Local replay auto-harvest signature (index.json mtime/size; no memory scans)
    bool haveHarvestSig = false;
    uint64_t harvestSigMtime = 0;
    uint64_t harvestSigSize = 0;

    // Overlay injector background thread (after Play Offline launches OpenWatch)
    std::thread overlayThread;
    std::atomic<bool> overlayCancel{false};
    std::mutex overlayMu;
    std::wstring overlayMsg;

    std::wstring statusGame = L"Game: starting...";
    std::wstring statusReplay = L"Replay: —";
    std::wstring statusCapture = L"Capture: no capture yet";
    std::wstring statusHarvest = L"Local replays: —";
    std::wstring statusFooter;

    std::vector<ExportFile> exports;
    int exportSel = -1;

    void post_progress(const std::wstring& s) {
        {
            std::lock_guard<std::mutex> lk(mu);
            progressText = s;
        }
        if (hwnd) PostMessageW(hwnd, WM_APP_PROGRESS, 0, 0);
    }
};

App* g_app = nullptr;

std::wstring trim_root_display(const std::wstring& root) {
    std::wstring r = normalize_root(root, kDefaultReplayRoot);
    if (r.rfind(L"http://", 0) == 0) r = r.substr(7);
    while (!r.empty() && r.back() == L'/') r.pop_back();
    return r;
}

OpenwatchPaths openwatch_paths(App* app) { return resolve_openwatch(app->base, app->cfg); }
std::wstring openwatch_exe_path(App* app) { return openwatch_paths(app).exe; }
std::wstring openwatch_dir_path(App* app) { return openwatch_paths(app).dir; }
std::wstring editor_exe_path(App* app) { return resolve_path(app->base, app->cfg.editor_exe); }

void update_footer(App* app) {
    std::wstring ow;
    if (app->childRunning)
        ow = L"OpenWatch: running (PID " + std::to_wstring(app->childPid) + L")";
    else if (!app->extOpenwatchProcs.empty())
        ow = L"OpenWatch: external server running (PID " + std::to_wstring(app->extOpenwatchProcs[0]) + L")";
    else
        ow = L"OpenWatch: not running";
    if (!file_exists(openwatch_exe_path(app))) ow += L" [openwatch.exe MISSING]";
    std::wstring f;
    if (!app->cfg_err.empty()) f = L"config error (defaults used)";
    if (!app->footer_note.empty()) {
        if (!f.empty()) f += L" | ";
        f += app->footer_note;
    }
    if (!f.empty()) f += L" | ";
    f += ow + L" | root " + trim_root_display(app->cfg.replay_root);
    if (app->cfg.game_path.empty())
        f += L" | game_path NOT SET";
    else if (!file_exists(app->cfg.game_path))
        f += L" | game exe MISSING: " + app->cfg.game_path;
    if (!app->cfg.editor_exe.empty() && file_exists(editor_exe_path(app))) f += L" | editor set";
    app->statusFooter = f;
}

void update_live_lines(App* app) {
    std::wstring gname = game_exe_name(app->cfg);
    if (!app->gameRunning || app->gamePid == 0) {
        if (gname.empty())
            app->statusGame = L"Game: not configured (set game_path in config.json)";
        else
            app->statusGame = L"Game: " + gname + L" not running";
        app->statusReplay = L"Replay: —";
        return;
    }
    std::wstring g = L"Game: " + gname + L" PID " + std::to_wstring(app->gamePid);
    if (app->gameBase) {
        wchar_t b[64];
        _snwprintf_s(b, _countof(b), _TRUNCATE, L"0x%llx", (unsigned long long)app->gameBase);
        g += L" | base ";
        g += b;
    }
    if (app->ctlBuild) g += L" | build " + std::to_wstring(app->ctlBuild);
    if (!app->attachError.empty()) g += L" | attach failed";
    app->statusGame = g;
    if (!app->ctlCacheValid) {
        app->statusReplay = L"Replay: scanning memory for ReplayController (read-only)...";
        return;
    }
    if (!app->ctlFound) {
        app->statusReplay = L"Replay: no active ReplayController";
        return;
    }
    std::wstring m = utf8_to_wide(app->ctlMatch);
    if (app->ctlKind == "http-chunks") {
        std::wstring s = L"Replay: STREAMED " + m + L" — decoded buffers ready " +
                         std::to_wstring(app->ctlDecodedReady) + L"/" + std::to_wstring(app->ctlChunks);
        if (app->ctlDuration > 0.0) {
            wchar_t d[64];
            _snwprintf_s(d, _countof(d), _TRUNCATE, L" | %.2f s", app->ctlDuration);
            s += d;
        }
        app->statusReplay = s;
    } else if (app->ctlKind == "local-file") {
        app->statusReplay = m.empty() ? L"Replay: local file (not server-streamed; nothing to capture)"
                                      : L"Replay: local file " + m + L" (not server-streamed; nothing to capture)";
    } else if (app->ctlKind == "no-datasource") {
        app->statusReplay = L"Replay: no data source (not streamed; nothing to capture)";
    } else if (app->ctlKind == "unsupported-datasource") {
        app->statusReplay = L"Replay: unsupported data source (not archivable)";
    } else if (app->ctlKind == "initializing") {
        app->statusReplay = L"Replay: session initializing (retrying next poll)";
    } else {
        app->statusReplay = L"Replay: controller idle (no replay session)";
    }
}

void refresh_ui(App* app) {
    if (!app->hwnd) return;
    update_footer(app);
    std::wstring txt = app->statusGame + L"\r\n" + app->statusReplay + L"\r\n" + app->statusCapture + L"\r\n" +
                       app->statusHarvest + L"\r\n" + app->statusFooter;
    SetWindowTextW(app->lblStatus, txt.c_str());
    bool ext_ow = !app->extOpenwatchProcs.empty();
    EnableWindow(app->btnPlay,
                 (!app->gameRunning && !app->childRunning && !app->busy.load() && !ext_ow) ? TRUE : FALSE);
    EnableWindow(app->btnStop, app->childRunning ? TRUE : FALSE);
    EnableWindow(app->btnCapture, (app->gameRunning && !app->busy.load()) ? TRUE : FALSE);
    EnableWindow(app->btnHarvest, app->busy.load() ? FALSE : TRUE);
    std::wstring editor = editor_exe_path(app);
    bool ed_ok = !app->cfg.editor_exe.empty() && file_exists(editor) && !app->exports.empty() && !app->busy.load();
    EnableWindow(app->btnEditor, ed_ok ? TRUE : FALSE);
    bool imp_ok = !app->exports.empty() && !app->childRunning && !app->busy.load() && !ext_ow;
    EnableWindow(app->btnImport, imp_ok ? TRUE : FALSE);
}

void refresh_file_list(App* app, const std::wstring& select_name = L"") {
    std::wstring sel = select_name;
    if (sel.empty() && app->exportSel >= 0 && (size_t)app->exportSel < app->exports.size()) {
        sel = app->exports[app->exportSel].name;
    }
    app->exports = list_exports(effective_export_dir(app->base, app->cfg));
    SendMessageW(app->lstFiles, LB_RESETCONTENT, 0, 0);
    int newsel = -1;
    for (size_t i = 0; i < app->exports.size(); ++i) {
        std::wstring disp = app->exports[i].name;
        SendMessageW(app->lstFiles, LB_ADDSTRING, 0, (LPARAM)disp.c_str());
        if (!sel.empty() && iequals_w(app->exports[i].name, sel)) newsel = (int)i;
    }
    if (newsel < 0 && !app->exports.empty()) newsel = 0;
    app->exportSel = newsel;
    if (newsel >= 0) SendMessageW(app->lstFiles, LB_SETCURSEL, (WPARAM)newsel, 0);
}

void fill_from_info(WorkerOutcome& o, const ControllerInfo& info, uint64_t addr) {
    o.controller_found = info.valid;
    o.ctl_addr = addr;
    if (!info.valid) return;
    o.kind = info.kind;
    o.active = info.active;
    o.status = info.status;
    o.source = info.source;
    o.match_id = info.match_id;
    o.has_header = info.has_header;
    if (info.has_header) o.build = info.header.build;
    o.duration_s = info.duration_s;
    o.clock_s = info.clock_s;
    o.ds_base = info.ds_base_str;
    o.chunk_count = info.chunks.size();
    o.decoded_ready = 0;
    for (const auto& c : info.chunks)
        if (c.state == 3) ++o.decoded_ready;
}

bool choose_controller(const Target& t, const std::vector<uint64_t>& addrs, ControllerInfo& best, uint64_t& best_addr) {
    bool have = false, have_active = false;
    for (uint64_t a : addrs) {
        ControllerInfo info;
        if (!read_controller_info(t, a, info) || !info.valid) continue;
        if (info.kind == "http-chunks") {
            best = info;
            best_addr = a;
            return true;
        }
        if (!have || (info.active && !have_active) || (info.active == have_active && info.kind != "idle" && best.kind == "idle")) {
            best = info;
            best_addr = a;
            have = true;
            have_active = info.active;
        }
    }
    return have;
}

void apply_summary(App* app, const WorkerOutcome& o) {
    app->ctlFound = o.controller_found;
    if (!o.controller_found) return;
    app->ctlPollAddr = o.ctl_addr;
    app->ctlKind = o.kind;
    app->ctlActive = o.active;
    app->ctlStatus = o.status;
    app->ctlSource = o.source;
    app->ctlMatch = o.match_id;
    app->ctlChunks = o.chunk_count;
    app->ctlDecodedReady = o.decoded_ready;
    app->ctlDuration = o.duration_s;
    app->ctlClock = o.clock_s;
    if (o.has_header) app->ctlBuild = o.build;
}

void finish_worker(App* app, WorkerOutcome&& o) {
    {
        std::lock_guard<std::mutex> lk(app->mu);
        app->outcome = std::move(o);
    }
    if (app->hwnd) PostMessageW(app->hwnd, WM_APP_WORKER_DONE, 0, 0);
}

void start_capture_worker(App* app, bool scan_first, DWORD known_pid, uint64_t known_ctl);
void start_scan_worker(App* app, DWORD pid);

void auto_capture_if_needed(App* app) {
    if (!app->cfg.auto_monitor || app->busy.load() || !app->gameRunning) return;
    if (!app->ctlFound || app->ctlKind != "http-chunks" || app->ctlMatch.empty()) return;
    std::wstring m = utf8_to_wide(app->ctlMatch);
    ULONGLONG now = GetTickCount64();
    if (m != app->autoMatch) {
        app->autoMatch = m;
        app->autoComplete = false;
        app->autoLastAttempt = 0;
    }
    if (app->autoComplete) return;
    if (app->autoLastAttempt != 0 && now - app->autoLastAttempt < AUTO_RETRY_MS) return;
    app->autoLastAttempt = now;
    app->statusCapture = L"Capture: auto-capturing " + m + L" ...";
    start_capture_worker(app, false, app->gamePid, app->ctlPollAddr);
}

void start_scan_worker(App* app, DWORD pid) {
    if (app->busy.exchange(true)) return;
    if (app->worker.joinable()) app->worker.join();
    app->workerOp = 1;
    app->cancel.store(false);
    {
        std::lock_guard<std::mutex> lk(app->mu);
        app->progressText.clear();
    }
    std::wstring gname = game_exe_name(app->cfg);
    app->worker = std::thread([app, pid, gname]() {
        WorkerOutcome o;
        o.op = 1;
        o.pid = pid;
        Target t;
        std::wstring err;
        if (!t.open(pid, gname, &err)) {
            o.attach_error = wide_to_utf8(err);
            finish_worker(app, std::move(o));
            return;
        }
        o.game_present = true;
        o.base = t.base;
        o.scan_performed = true;
        o.ctl_addrs = scan_controllers(t, o.scan, &app->cancel);
        ControllerInfo info;
        uint64_t addr = 0;
        if (choose_controller(t, o.ctl_addrs, info, addr)) fill_from_info(o, info, addr);
        finish_worker(app, std::move(o));
    });
}

void start_capture_worker(App* app, bool scan_first, DWORD known_pid, uint64_t known_ctl) {
    if (app->busy.exchange(true)) return;
    if (app->worker.joinable()) app->worker.join();
    app->workerOp = 2;
    app->cancel.store(false);
    {
        std::lock_guard<std::mutex> lk(app->mu);
        app->progressText.clear();
    }
    std::wstring gname = game_exe_name(app->cfg);
    app->worker = std::thread([app, scan_first, known_pid, known_ctl, gname]() {
        WorkerOutcome o;
        o.op = 2;
        auto pids = gname.empty() ? std::vector<DWORD>() : find_processes(gname);
        DWORD pid = pids.empty() ? 0 : pids[0];
        if (pid == 0) {
            o.message = gname.empty() ? L"game executable is not configured (set game_path in config.json)"
                                      : (gname + L" is not running");
            finish_worker(app, std::move(o));
            return;
        }
        o.pid = pid;
        o.game_present = true;
        Target t;
        std::wstring err;
        if (!t.open(pid, gname, &err)) {
            o.attach_error = wide_to_utf8(err);
            o.message = L"cannot attach read-only: " + err;
            finish_worker(app, std::move(o));
            return;
        }
        o.base = t.base;
        ControllerInfo info;
        uint64_t addr = 0;
        bool have = false;
        if (!scan_first && known_ctl != 0 && known_pid == pid) {
            if (read_controller_info(t, known_ctl, info) && info.valid && info.kind == "http-chunks") {
                have = true;
                addr = known_ctl;
            }
        }
        if (!have) {
            o.scan_performed = true;
            o.ctl_addrs = scan_controllers(t, o.scan, &app->cancel);
            have = choose_controller(t, o.ctl_addrs, info, addr);
        }
        if (!have) {
            o.message = L"no ReplayController found";
            finish_worker(app, std::move(o));
            return;
        }
        fill_from_info(o, info, addr);
        if (info.kind != "http-chunks") {
            o.message = L"replay is not a streamed server replay (" + utf8_to_wide(info.kind) + L"); nothing to capture";
            finish_worker(app, std::move(o));
            return;
        }
        CaptureInput ci;
        ci.cfg = &app->cfg;
        ci.match_id = info.match_id;
        ci.runtime_manifest = &info.manifest;
        ci.live_chunks = &info.chunks;
        ci.mem = &t;
        ci.game_pid = pid;
        ci.timeout_s = app->cfg.http_timeout_s;
        ci.retries = app->cfg.http_retries;
        ci.retry_delay_s = app->cfg.http_retry_delay_s;
        ci.cancel = &app->cancel;
        ci.progress = [app](const std::wstring& s) { app->post_progress(s); };
        o.cap = capture_replay(ci);
        o.has_capture = true;
        o.match_id = o.cap.match_id;
        finish_worker(app, std::move(o));
    });
}

bool index_signature(const std::wstring& path, uint64_t& mtime100, uint64_t& size) {
    WIN32_FILE_ATTRIBUTE_DATA d{};
    if (!GetFileAttributesExW(path.c_str(), GetFileExInfoStandard, &d)) return false;
    ULARGE_INTEGER mt{}, sz{};
    mt.LowPart = d.ftLastWriteTime.dwLowDateTime;
    mt.HighPart = d.ftLastWriteTime.dwHighDateTime;
    sz.LowPart = d.nFileSizeLow;
    sz.HighPart = d.nFileSizeHigh;
    mtime100 = mt.QuadPart;
    size = sz.QuadPart;
    return true;
}

void start_harvest_worker(App* app, bool force) {
    if (app->busy.exchange(true)) return;
    if (app->worker.joinable()) app->worker.join();
    app->workerOp = 5;
    app->cancel.store(false);
    {
        std::lock_guard<std::mutex> lk(app->mu);
        app->progressText.clear();
    }
    std::wstring state = join_path(app->base, L"state");
    std::wstring out = effective_export_dir(app->base, app->cfg);
    app->worker = std::thread([app, state, out, force]() {
        WorkerOutcome o;
        o.op = 5;
        o.has_harvest = true;
        o.harvest = harvest_local_replays(state, out, force, &app->cancel,
                                          [app](const std::wstring& s) { app->post_progress(s); });
        finish_worker(app, std::move(o));
    });
}

void auto_harvest_if_needed(App* app) {
    if (!app->cfg.harvest_local_auto) return;
    if (app->busy.load()) return;
    std::wstring idx = join_path(app->base, L"state\\local\\replays\\index.json");
    uint64_t mt = 0, sz = 0;
    if (!index_signature(idx, mt, sz)) return;
    if (app->haveHarvestSig && app->harvestSigMtime == mt && app->harvestSigSize == sz) return;
    app->haveHarvestSig = true;
    app->harvestSigMtime = mt;
    app->harvestSigSize = sz;
    app->statusHarvest = L"Local replays: harvesting new finished replays ...";
    start_harvest_worker(app, false);
}

void join_overlay_thread(App* app) {
    app->overlayCancel.store(true);
    if (app->overlayThread.joinable()) app->overlayThread.join();
    app->overlayCancel.store(false);
}

void start_overlay_injector(App* app) {
    join_overlay_thread(app);
    if (!app->cfg.overlay_enabled) return;
    std::wstring gname = game_exe_name(app->cfg);
    if (gname.empty()) return;
    bool found = false;
    std::wstring dll = resolve_overlay_dll(app->base, app->cfg, &found);
    if (!found || dll.empty()) {
        log_overlay_inject(app->base, L"skip: overlay DLL not found (expected " + dll + L")");
        app->footer_note = L"Overlay skipped: DLL not found";
        return;
    }
    std::wstring base = app->base;
    int wait_ms = app->cfg.overlay_wait_ms;
    app->overlayCancel.store(false);
    app->footer_note = L"Overlay: waiting for " + gname + L"...";
    app->overlayThread = std::thread([app, gname, dll, base, wait_ms]() {
        ULONGLONG start = GetTickCount64();
        DWORD pid = 0;
        bool cancelled = false;
        for (;;) {
            if (app->overlayCancel.load()) {
                cancelled = true;
                break;
            }
            auto pids = find_processes(gname);
            if (!pids.empty()) {
                pid = pids[0];
                break;
            }
            if (wait_ms > 0 && (GetTickCount64() - start) >= (ULONGLONG)wait_ms) break;
            for (int i = 0; i < 5 && !app->overlayCancel.load(); ++i) Sleep(100);
        }
        std::wstring msg;
        if (cancelled) {
            msg = L"Overlay: cancelled";
        } else if (pid == 0) {
            msg = L"Editor overlay: timed out waiting for " + gname;
            log_overlay_inject(base, L"timeout waiting for " + gname + L" (" + std::to_wstring(wait_ms) + L" ms)");
        } else {
            InjectResult ir = inject_dll(pid, dll);
            std::wstring pre;
            for (size_t i = 0; i < ir.preloaded.size(); ++i) pre += (i ? L"," : L"") + ir.preloaded[i];
            if (ir.ok) {
                msg = ir.already_loaded ? (L"Editor overlay already loaded (PID " + std::to_wstring(pid) + L")")
                                        : (L"Editor overlay loaded (PID " + std::to_wstring(pid) + L")");
                log_overlay_inject(base, L"ok pid=" + std::to_wstring(pid) + L" dll=" + dll +
                                              (ir.already_loaded ? L" already_loaded=true" : L"") +
                                              (pre.empty() ? L"" : L" preloaded=" + pre));
            } else {
                msg = L"Editor overlay FAILED (PID " + std::to_wstring(pid) + L"): " + utf8_to_wide(ir.error);
                log_overlay_inject(base, L"failed pid=" + std::to_wstring(pid) + L" dll=" + dll +
                                              (pre.empty() ? L"" : L" preloaded=" + pre) +
                                              L" error=" + utf8_to_wide(ir.error));
            }
        }
        {
            std::lock_guard<std::mutex> lk(app->overlayMu);
            app->overlayMsg = msg;
        }
        if (app->hwnd) PostMessageW(app->hwnd, WM_APP_OVERLAY_DONE, 0, 0);
    });
}

void poll_once_ui(App* app) {
    if (app->inPoll) return;
    app->inPoll = true;
    auto_harvest_if_needed(app);

    // OpenWatch child exit detection
    if (app->childRunning && app->child) {
        if (WaitForSingleObject(app->child, 0) == WAIT_OBJECT_0) {
            DWORD code = 0;
            GetExitCodeProcess(app->child, &code);
            app->childRunning = false;
            CloseHandle(app->child);
            app->child = nullptr;
            if (app->job) {
                CloseHandle(app->job);
                app->job = nullptr;
            }
            app->footer_note = L"OpenWatch exited (code " + std::to_wstring(code) + L")";
        }
    }

    app->extOpenwatchProcs = find_processes(L"openwatch.exe");
    std::wstring gname = game_exe_name(app->cfg);
    auto pids = gname.empty() ? std::vector<DWORD>() : find_processes(gname);
    DWORD pid = pids.empty() ? 0 : pids[0];
    app->gameCount = pids.size();
    bool running = pid != 0;
    if (pid != app->gamePid || running != app->gameRunning) {
        if (app->pollTargetOpen) {
            app->pollTarget.close();
            app->pollTargetOpen = false;
        }
        app->gameRunning = running;
        app->gamePid = pid;
        app->gameBase = 0;
        app->attachError.clear();
        app->ctlCacheValid = false;
        app->ctlAddrs.clear();
        app->ctlPollAddr = 0;
        app->ctlFound = false;
        app->ctlKind = "idle";
        app->ctlMatch.clear();
        app->ctlActive = false;
        app->ctlStatus = 0;
        app->ctlBuild = 0;
        app->ctlChunks = 0;
        app->ctlDecodedReady = 0;
        app->ctlDuration = 0.0;
        app->ctlClock = 0.0;
        app->lastScanTick = 0;
        app->autoLastAttempt = 0;
        if (running) {
            std::wstring e;
            if (app->pollTarget.open(pid, gname, &e)) {
                app->pollTargetOpen = true;
                app->gameBase = app->pollTarget.base;
            } else {
                app->attachError = wide_to_utf8(e);
            }
        }
    }

    if (!app->gameRunning) {
        update_live_lines(app);
        refresh_ui(app);
        app->inPoll = false;
        return;
    }
    if (app->busy.load() || !app->pollTargetOpen) {
        update_live_lines(app);
        refresh_ui(app);
        app->inPoll = false;
        return;
    }
    if (!app->ctlCacheValid || app->ctlAddrs.empty()) {
        ULONGLONG now = GetTickCount64();
        if (!app->ctlCacheValid || now - app->lastScanTick >= 5000) {
            app->lastScanTick = now;
            update_live_lines(app);
            refresh_ui(app);
            start_scan_worker(app, app->gamePid);
        }
    } else {
        ControllerInfo info;
        uint64_t addr = 0;
        if (choose_controller(app->pollTarget, app->ctlAddrs, info, addr)) {
            WorkerOutcome o;
            fill_from_info(o, info, addr);
            apply_summary(app, o);
        } else {
            // controller vtable no longer valid -> rescan on next tick
            app->ctlCacheValid = false;
            app->ctlAddrs.clear();
            app->ctlFound = false;
            app->lastScanTick = 0;
        }
    }
    update_live_lines(app);
    auto_capture_if_needed(app);
    refresh_ui(app);
    app->inPoll = false;
}

bool start_openwatch_child(App* app, std::wstring& err) {
    OpenwatchPaths ow = openwatch_paths(app);
    std::wstring exe = ow.exe;
    std::wstring dir = ow.dir;
    if (!file_exists(exe)) {
        err = L"OpenWatch binary not found: " + exe +
              L"\nReinstall iris or run the installer so openwatch\\openwatch.exe is present.";
        return false;
    }
    if (!dir_exists(dir)) dir = parent_dir(exe);
    if (dir.empty() || !dir_exists(dir)) {
        err = L"OpenWatch working directory not found: " + dir;
        return false;
    }
    // OpenWatch config dir: <base>\state. Only the directory itself is created when missing;
    // existing state contents are never touched by iris.
    std::wstring state = join_path(app->base, L"state");
    if (!dir_exists(state)) CreateDirectoryW(state.c_str(), nullptr);
    if (!dir_exists(state)) {
        err = L"Cannot create state directory: " + state;
        return false;
    }
    // Isolated offline port set (openwatch_ports) so Play Offline works beside an
    // existing OpenWatchLauncher/SSH tunnel; --log-dir keeps DLL logs in <base>\logs\openwatch-dll.
    std::wstring logdir = resolve_path(app->base, app->cfg.log_dir.empty() ? kDefaultLogDir : app->cfg.log_dir);
    ensure_dir(logdir);
    std::wstring cmd = build_play_command(app->base, app->cfg);
    std::vector<wchar_t> env = make_env_block({{L"OPENWATCH_CONFIG_DIR", state}});

    HANDLE job = CreateJobObjectW(nullptr, nullptr);
    if (!job) {
        err = L"CreateJobObject failed (error " + std::to_wstring(GetLastError()) + L")";
        return false;
    }
    JOBOBJECT_EXTENDED_LIMIT_INFORMATION jeli{};
    jeli.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
    SetInformationJobObject(job, JobObjectExtendedLimitInformation, &jeli, sizeof(jeli));

    STARTUPINFOW si{};
    si.cb = sizeof(si);
    PROCESS_INFORMATION pi{};
    std::vector<wchar_t> cmdbuf(cmd.begin(), cmd.end());
    cmdbuf.push_back(L'\0');
    BOOL ok = CreateProcessW(exe.c_str(), cmdbuf.data(), nullptr, nullptr, FALSE,
                             CREATE_SUSPENDED | CREATE_UNICODE_ENVIRONMENT | CREATE_NO_WINDOW, env.data(), dir.c_str(),
                             &si, &pi);
    if (!ok) {
        DWORD e = GetLastError();
        CloseHandle(job);
        err = L"CreateProcess failed for OpenWatch (error " + std::to_wstring(e) + L")";
        return false;
    }
    bool assigned = AssignProcessToJobObject(job, pi.hProcess) != 0;
    ResumeThread(pi.hThread);
    CloseHandle(pi.hThread);
    app->job = job;
    app->jobAssigned = assigned;
    app->child = pi.hProcess;
    app->childPid = pi.dwProcessId;
    app->childRunning = true;
    return true;
}

// Stop terminates only the process tree started by Play Offline (job object);
// falls back to the direct child if job assignment was refused by the OS.
void stop_openwatch_child(App* app) {
    join_overlay_thread(app);
    if (!app->childRunning) return;
    if (app->job && app->jobAssigned) {
        TerminateJobObject(app->job, 1);
    } else if (app->child) {
        TerminateProcess(app->child, 1);
    }
    if (app->child) {
        WaitForSingleObject(app->child, 3000);
        CloseHandle(app->child);
        app->child = nullptr;
    }
    if (app->job) {
        CloseHandle(app->job);
        app->job = nullptr;
    }
    app->jobAssigned = false;
    app->childRunning = false;
    app->footer_note = L"OpenWatch stopped";
}

void start_play_prep_worker(App* app) {
    if (app->busy.exchange(true)) return;
    if (app->worker.joinable()) app->worker.join();
    app->workerOp = 4;
    app->cancel.store(false);
    {
        std::lock_guard<std::mutex> lk(app->mu);
        app->progressText.clear();
    }
    std::wstring state = join_path(app->base, L"state");
    app->worker = std::thread([app, state]() {
        WorkerOutcome o;
        o.op = 4;
        o.has_prep = true;
        o.prep = ensure_openwatch_first_run(
            app->base, app->cfg, state, effective_game_path(app->cfg),
            [app](const std::wstring& s) { app->post_progress(s); }, &app->cancel);
        finish_worker(app, std::move(o));
    });
}

void on_play_offline(App* app) {
    std::wstring gpath = effective_game_path(app->cfg);
    std::wstring gname = game_exe_name(app->cfg);
    if (gpath.empty()) {
        std::wstring msg = L"Game executable is not configured.\nSet game_path in config.json or pass --game PATH.";
        app->footer_note = L"Play Offline failed: game_path not set";
        refresh_ui(app);
        MessageBoxW(app->hwnd, msg.c_str(), L"iris", MB_OK | MB_ICONWARNING);
        return;
    }
    if (!file_exists(gpath)) {
        std::wstring msg = L"Game executable not found:\n" + gpath +
                           L"\n\nSet game_path in config.json or pass --set-game PATH.";
        app->footer_note = L"Play Offline failed: game exe missing";
        refresh_ui(app);
        MessageBoxW(app->hwnd, msg.c_str(), L"iris", MB_OK | MB_ICONWARNING);
        return;
    }
    auto pids = find_processes(gname);
    if (!pids.empty()) {
        std::wstring msg = gname + L" is already running (PID " + std::to_wstring(pids[0]) +
                           L").\nClose it first: Play Offline refuses to launch a second game.";
        app->footer_note = L"Play Offline refused: " + gname + L" already running";
        refresh_ui(app);
        MessageBoxW(app->hwnd, msg.c_str(), L"iris", MB_OK | MB_ICONINFORMATION);
        return;
    }
    if (app->childRunning) {
        MessageBoxW(app->hwnd, L"OpenWatch is already running (started by iris).", L"iris",
                    MB_OK | MB_ICONINFORMATION);
        return;
    }
    auto owp = find_processes(L"openwatch.exe");
    if (!owp.empty()) {
        std::wstring msg = L"An OpenWatch server is already running (openwatch.exe PID " + std::to_wstring(owp[0]) +
                           L").\nStop it before Play Offline so the isolated offline ports stay free.";
        app->footer_note = L"Play Offline refused: openwatch.exe already running";
        refresh_ui(app);
        MessageBoxW(app->hwnd, msg.c_str(), L"iris", MB_OK | MB_ICONINFORMATION);
        return;
    }
    OpenwatchPaths ow = openwatch_paths(app);
    if (!file_exists(ow.exe)) {
        std::wstring msg = L"OpenWatch binary not found:\n" + ow.exe +
                           L"\n\nReinstall iris or run the installer so the openwatch\\openwatch.exe bundle is present.";
        app->footer_note = L"Play Offline failed: OpenWatch missing";
        refresh_ui(app);
        MessageBoxW(app->hwnd, msg.c_str(), L"iris", MB_OK | MB_ICONWARNING);
        return;
    }
    if (!dir_exists(ow.dir)) {
        std::wstring msg = L"OpenWatch working directory not found:\n" + ow.dir +
                           L"\n\nReinstall iris or run the installer.";
        app->footer_note = L"Play Offline failed: OpenWatch missing";
        refresh_ui(app);
        MessageBoxW(app->hwnd, msg.c_str(), L"iris", MB_OK | MB_ICONWARNING);
        return;
    }
    std::wstring state = join_path(app->base, L"state");
    bool profile_ok = openwatch_profile_ready(state) && profile_matches_game(state, gpath);
    if (!profile_ok || !openwatch_data_ready(state)) {
        app->footer_note = L"Preparing OpenWatch first-run data...";
        app->statusCapture = profile_ok
                                 ? L"Preparing OpenWatch data (first run, a few minutes)..."
                                 : L"Preparing OpenWatch client profile...";
        start_play_prep_worker(app);
        refresh_ui(app);
        return;
    }
    std::wstring err;
    if (!start_openwatch_child(app, err)) {
        app->footer_note = L"Play Offline failed";
        refresh_ui(app);
        MessageBoxW(app->hwnd, err.c_str(), L"iris", MB_OK | MB_ICONWARNING);
        return;
    }
    app->footer_note.clear();
    start_overlay_injector(app);
    refresh_ui(app);
}

void on_capture_clicked(App* app) {
    if (app->busy.load()) return;
    if (!app->gameRunning) {
        std::wstring gname = game_exe_name(app->cfg);
        auto pids = gname.empty() ? std::vector<DWORD>() : find_processes(gname);
        if (pids.empty()) {
            app->statusCapture = gname.empty()
                                     ? L"Capture: game executable is not configured (set game_path in config.json)"
                                     : (L"Capture: " + gname + L" is not running");
            refresh_ui(app);
            return;
        }
    }
    app->autoLastAttempt = GetTickCount64();
    app->footer_note.clear();
    app->statusCapture = L"Capture: scanning memory + capturing (read-only)...";
    start_capture_worker(app, true, 0, 0);
    refresh_ui(app);
}

void on_harvest_clicked(App* app) {
    if (app->busy.load()) return;
    // Record the current index signature so auto-harvest does not immediately repeat this run.
    std::wstring idx = join_path(app->base, L"state\\local\\replays\\index.json");
    uint64_t mt = 0, sz = 0;
    if (index_signature(idx, mt, sz)) {
        app->haveHarvestSig = true;
        app->harvestSigMtime = mt;
        app->harvestSigSize = sz;
    }
    app->footer_note.clear();
    app->statusHarvest = L"Local replays: harvesting state\\local\\replays ...";
    start_harvest_worker(app, false);
    refresh_ui(app);
}

void open_replays_folder(App* app) {
    std::wstring dir = effective_export_dir(app->base, app->cfg);
    ensure_dir(dir);
    ShellExecuteW(app->hwnd, L"open", dir.c_str(), nullptr, nullptr, SW_SHOWNORMAL);
}

void play_in_editor(App* app) {
    std::wstring exe = editor_exe_path(app);
    if (app->cfg.editor_exe.empty() || !file_exists(exe)) {
        MessageBoxW(app->hwnd, L"No editor configured.\nSet \"editor_exe\" in config.json to your replay editor executable.",
                    L"iris", MB_OK | MB_ICONINFORMATION);
        return;
    }
    std::wstring prp;
    if (app->exportSel >= 0 && (size_t)app->exportSel < app->exports.size())
        prp = app->exports[app->exportSel].full_path;
    else if (!app->exports.empty())
        prp = app->exports[0].full_path;
    if (prp.empty()) {
        MessageBoxW(app->hwnd, L"No exported replay available. Capture a replay first.", L"iris",
                    MB_OK | MB_ICONINFORMATION);
        return;
    }
    std::wstring params = L"\"" + prp + L"\"";
    ShellExecuteW(app->hwnd, L"open", exe.c_str(), params.c_str(), app->base.c_str(), SW_SHOWNORMAL);
}

void start_import_worker(App* app, const std::wstring& prp_path) {
    if (app->busy.exchange(true)) return;
    if (app->worker.joinable()) app->worker.join();
    app->workerOp = 3;
    app->cancel.store(false);
    {
        std::lock_guard<std::mutex> lk(app->mu);
        app->progressText.clear();
    }
    app->worker = std::thread([app, prp_path]() {
        WorkerOutcome o;
        o.op = 3;
        o.has_import = true;
        ImportOptions opt;
        opt.state_dir = join_path(app->base, L"state");
        opt.account = app->cfg.account;
        // The click handler verified that no openwatch.exe is running, so an existing
        // state\local\admin.json can only be stale (left by a hard-killed server).
        opt.allow_running = true;
        o.imp = run_import_native(app->base, app->cfg, prp_path, opt);
        finish_worker(app, std::move(o));
    });
}

void on_import_clicked(App* app) {
    if (app->busy.load()) return;
    if (app->childRunning) {
        MessageBoxW(app->hwnd,
                    L"Stop the offline server first (OpenWatch is running in this launcher).\nImport requires the server stopped.",
                    L"iris", MB_OK | MB_ICONINFORMATION);
        return;
    }
    auto owp = find_processes(L"openwatch.exe");
    if (!owp.empty()) {
        std::wstring msg = L"An openwatch.exe server is running (PID " + std::to_wstring(owp[0]) +
                           L").\nStop the server before importing a replay into the offline server.";
        app->footer_note = L"Import refused: openwatch.exe running";
        refresh_ui(app);
        MessageBoxW(app->hwnd, msg.c_str(), L"iris", MB_OK | MB_ICONINFORMATION);
        return;
    }
    std::wstring prp;
    if (app->exportSel >= 0 && (size_t)app->exportSel < app->exports.size())
        prp = app->exports[app->exportSel].full_path;
    else if (!app->exports.empty())
        prp = app->exports[0].full_path;
    if (prp.empty()) {
        MessageBoxW(app->hwnd, L"No exported replay available. Capture a replay first.", L"iris",
                    MB_OK | MB_ICONINFORMATION);
        return;
    }
    app->footer_note.clear();
    app->statusCapture = L"Import: importing " + file_name(prp) + L" to offline server ...";
    start_import_worker(app, prp);
    refresh_ui(app);
}

void open_in_explorer_select(const std::wstring& path) {
    std::wstring params = L"/select,\"" + path + L"\"";
    ShellExecuteW(nullptr, L"open", L"explorer.exe", params.c_str(), nullptr, SW_SHOWNORMAL);
}

void on_worker_done(App* app) {
    WorkerOutcome o;
    {
        std::lock_guard<std::mutex> lk(app->mu);
        o = std::move(app->outcome);
    }
    if (app->worker.joinable()) app->worker.join();
    app->busy.store(false);
    {
        std::lock_guard<std::mutex> lk(app->mu);
        app->progressText.clear();
    }
    bool same_pid = (o.pid == 0 || app->gamePid == 0 || o.pid == app->gamePid);
    if (!o.attach_error.empty() && !o.game_present) app->attachError = o.attach_error;
    if (o.game_present && o.pid && app->gamePid == 0) app->gamePid = o.pid;
    if (same_pid && o.base && app->gameBase == 0) app->gameBase = o.base;
    if (same_pid && o.scan_performed) {
        app->ctlAddrs = o.ctl_addrs;
        app->ctlCacheValid = true;
        app->lastScanTick = GetTickCount64();
        if (o.ctl_addrs.empty()) {
            app->ctlFound = false;
            app->ctlMatch.clear();
            app->ctlKind = "idle";
            app->ctlPollAddr = 0;
        }
    }
    if (same_pid && o.controller_found) apply_summary(app, o);

    if (o.has_harvest) {
        const HarvestSummary& hs = o.harvest;
        if (!hs.ok) {
            app->statusHarvest = L"Local harvest: FAILED - " +
                                 utf8_to_wide(hs.error.empty() ? std::string("unknown error") : hs.error);
        } else if (hs.total == 0) {
            app->statusHarvest = L"Local replays: index is empty";
        } else {
            std::wstring s = L"Local replay harvest: " + std::to_wstring(hs.exported) + L" exported, " +
                             std::to_wstring(hs.updated) + L" updated, " + std::to_wstring(hs.skipped) +
                             L" skipped, " + std::to_wstring(hs.failed) + L" failed";
            if (hs.failed > 0) {
                for (const auto& it : hs.items) {
                    if (it.status == "failed" && !it.error.empty()) {
                        s += L" (" + utf8_to_wide(it.error) + L")";
                        break;
                    }
                }
            }
            app->statusHarvest = s;
            if (hs.exported + hs.updated > 0) refresh_file_list(app);
        }
    }
    if (o.has_capture) {
        const CaptureResult& cr = o.cap;
        std::wstring m = utf8_to_wide(cr.match_id);
        if (cr.ok) {
            std::wstring s = cr.complete ? L"Capture: COMPLETE " : L"Capture: PARTIAL ";
            s += std::to_wstring(cr.decoded_chunks) + L"/" + std::to_wstring(cr.total_chunks) + L" chunks";
            wchar_t b[160];
            _snwprintf_s(b, _countof(b), _TRUNCATE, L" — %.2f s of %.2f s", cr.captured_until_s, cr.duration_total_s);
            s += b;
            s += L" — " + utf8_to_wide(cr.prp_file) + L" | fetched " + std::to_wstring(cr.downloaded.size()) +
                 L", failed " + std::to_wstring(cr.failed.size());
            app->statusCapture = s;
            app->footer_note.clear();
        } else {
            app->statusCapture = L"Capture: FAILED - " + utf8_to_wide(cr.error);
            app->footer_note.clear();
        }
        app->autoMatch = m;
        app->autoComplete = cr.complete;
        app->autoLastAttempt = GetTickCount64();
        refresh_file_list(app, cr.prp_file.empty() ? L"" : utf8_to_wide(cr.prp_file));
    } else if (o.op == 2) {
        if (!o.message.empty())
            app->statusCapture = L"Capture: " + o.message;
        else if (!o.controller_found)
            app->statusCapture = L"Capture: no ReplayController found";
    }
    if (o.op == 1 && !o.attach_error.empty()) {
        app->statusCapture = L"Scan failed: " + utf8_to_wide(o.attach_error);
    }
    if (o.has_import) {
        const ImportResult& im = o.imp;
        if (!im.error.empty()) {
            app->statusCapture = L"Import: FAILED - " + im.error;
            refresh_ui(app);
            std::wstring text = L"Import to offline server failed:\n\n" + im.error;
            MessageBoxW(app->hwnd, text.c_str(), L"iris", MB_OK | MB_ICONWARNING);
        } else {
            std::string out = im.output;
            const size_t kMax = 1800;
            if (out.size() > kMax) out = "..." + out.substr(out.size() - kMax);
            std::wstring wout = utf8_to_wide(out);
            while (!wout.empty() && (wout.back() == L'\r' || wout.back() == L'\n' || wout.back() == L' ')) wout.pop_back();
            if (im.ok) {
                app->statusCapture = L"Import: OK - replay imported to offline server";
                app->footer_note.clear();
                std::wstring text = L"Replay imported to the offline server.\n\n" + wout;
                if (im.used_allow_running)
                    text += L"\n\n(note: stale state\\local\\admin.json was present; it was allowed because no openwatch.exe is running)";
                refresh_ui(app);
                MessageBoxW(app->hwnd, text.c_str(), L"iris", MB_OK | MB_ICONINFORMATION);
            } else {
                app->statusCapture = L"Import: FAILED (exit " + std::to_wstring(im.exit_code) + L")";
                app->footer_note.clear();
                std::wstring text = L"Import to offline server failed (exit " + std::to_wstring(im.exit_code) + L"):\n\n" + wout;
                refresh_ui(app);
                MessageBoxW(app->hwnd, text.c_str(), L"iris", MB_OK | MB_ICONWARNING);
            }
        }
    }
    if (o.has_prep) {
        const FirstRunResult& fr = o.prep;
        // Keep a log of the first-run preparation for troubleshooting.
        std::string log;
        for (const auto& line : fr.log_lines) log += line + "\n";
        if (!fr.output.empty()) log += fr.output;
        std::wstring log_path = join_path(app->base, L"logs\\openwatch-prep.log");
        if (fr.ran_client_prepare || fr.ran_data_build || !fr.ok) {
            std::string lerr;
            write_file_atomic(log_path, log.data(), log.size(), &lerr);
        }
        if (fr.ok) {
            app->footer_note.clear();
            // Re-check that nothing conflicting started while data was being prepared.
            std::wstring gname = game_exe_name(app->cfg);
            auto game_pids = gname.empty() ? std::vector<DWORD>() : find_processes(gname);
            auto ow_pids = find_processes(L"openwatch.exe");
            if (!game_pids.empty() || !ow_pids.empty() || app->childRunning) {
                app->footer_note = L"OpenWatch preparation finished; start Play Offline again when the game/server is closed";
                refresh_ui(app);
            } else {
                std::wstring serr;
                if (!start_openwatch_child(app, serr)) {
                    app->footer_note = L"Play Offline failed";
                    refresh_ui(app);
                    MessageBoxW(app->hwnd, serr.c_str(), L"iris", MB_OK | MB_ICONWARNING);
                } else {
                    start_overlay_injector(app);
                    refresh_ui(app);
                }
            }
        } else if (!fr.cancelled) {
            app->footer_note = L"OpenWatch first-run preparation failed";
            app->statusCapture = L"OpenWatch setup FAILED (" + utf8_to_wide(fr.step) + L"): " + utf8_to_wide(fr.error);
            refresh_ui(app);
            std::string out = fr.output;
            const size_t kMax = 1800;
            if (out.size() > kMax) out = "..." + out.substr(out.size() - kMax);
            std::wstring wout = utf8_to_wide(out);
            while (!wout.empty() && (wout.back() == L'\r' || wout.back() == L'\n' || wout.back() == L' ')) wout.pop_back();
            std::wstring text = L"OpenWatch first-run preparation failed (" + utf8_to_wide(fr.step) + L"):\n\n" +
                                utf8_to_wide(fr.error);
            if (!wout.empty()) text += L"\n\n" + wout;
            text += L"\n\nLog: " + log_path;
            MessageBoxW(app->hwnd, text.c_str(), L"iris", MB_OK | MB_ICONWARNING);
        }
    }
    update_live_lines(app);
    auto_capture_if_needed(app);
    refresh_ui(app);
}

HWND make_child(HWND parent, const wchar_t* cls, const wchar_t* text, DWORD style, int x, int y, int w, int h, int id,
                HFONT font, HINSTANCE inst) {
    HWND c = CreateWindowExW(0, cls, text, WS_CHILD | WS_VISIBLE | style, x, y, w, h, parent, (HMENU)(INT_PTR)id, inst,
                             nullptr);
    if (c && font) SendMessageW(c, WM_SETFONT, (WPARAM)font, TRUE);
    return c;
}

LRESULT CALLBACK wnd_proc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_CREATE) {
        App* app = g_app;
        if (!app) return -1;
        app->hwnd = hwnd;
        SetWindowLongPtrW(hwnd, GWLP_USERDATA, (LONG_PTR)app);
        app->font = CreateFontW(-12, 0, 0, 0, FW_NORMAL, FALSE, FALSE, FALSE, DEFAULT_CHARSET, OUT_DEFAULT_PRECIS,
                                CLIP_DEFAULT_PRECIS, DEFAULT_QUALITY, DEFAULT_PITCH | FF_DONTCARE,
                                L"Segoe UI");
        HFONT f = app->font;
        // Client area 588x328
        app->lblStatus = make_child(hwnd, L"STATIC", L"", SS_LEFT, 12, 8, 564, 92, IDC_STATUS, f, app->inst);
        app->btnPlay = make_child(hwnd, L"BUTTON", L"Play Offline", BS_PUSHBUTTON | WS_TABSTOP, 12, 104, 96, 28,
                                  IDC_BTN_PLAY, f, app->inst);
        app->btnStop = make_child(hwnd, L"BUTTON", L"Stop", BS_PUSHBUTTON | WS_TABSTOP, 114, 104, 56, 28, IDC_BTN_STOP,
                                  f, app->inst);
        app->btnCapture = make_child(hwnd, L"BUTTON", L"Capture Replay", BS_PUSHBUTTON | WS_TABSTOP, 176, 104, 110,
                                     28, IDC_BTN_CAPTURE, f, app->inst);
        app->btnOpen = make_child(hwnd, L"BUTTON", L"Open Replays Folder", BS_PUSHBUTTON | WS_TABSTOP, 292, 104, 122,
                                  28, IDC_BTN_OPEN, f, app->inst);
        app->btnHarvest = make_child(hwnd, L"BUTTON", L"Harvest Local Replays", BS_PUSHBUTTON | WS_TABSTOP, 420, 104,
                                     156, 28, IDC_BTN_HARVEST, f, app->inst);
        app->btnEditor = make_child(hwnd, L"BUTTON", L"Play in Editor", BS_PUSHBUTTON | WS_TABSTOP, 12, 138, 108, 28,
                                    IDC_BTN_EDITOR, f, app->inst);
        app->btnImport = make_child(hwnd, L"BUTTON", L"Import to Offline Server", BS_PUSHBUTTON | WS_TABSTOP, 126, 138,
                                    170, 28, IDC_BTN_IMPORT, f, app->inst);
        app->chkAuto = make_child(hwnd, L"BUTTON", L"Auto-monitor", BS_AUTOCHECKBOX | WS_TABSTOP, 302, 143, 120, 20,
                                  IDC_CHK_AUTO, f, app->inst);
        if (app->cfg.auto_monitor) SendMessageW(app->chkAuto, BM_SETCHECK, BST_CHECKED, 0);
        app->chkHarvest = make_child(hwnd, L"BUTTON", L"Auto-harvest local", BS_AUTOCHECKBOX | WS_TABSTOP, 432, 143, 144,
                                     20, IDC_CHK_HARVEST, f, app->inst);
        if (app->cfg.harvest_local_auto) SendMessageW(app->chkHarvest, BM_SETCHECK, BST_CHECKED, 0);
        app->lblFiles = make_child(hwnd, L"STATIC", L"Exported replays (data\\replays):", SS_LEFT, 12, 172, 564, 18,
                                   IDC_LBL_FILES, f, app->inst);
        app->lstFiles = make_child(hwnd, L"LISTBOX", L"", WS_VSCROLL | WS_BORDER | LBS_NOTIFY | LBS_NOINTEGRALHEIGHT | WS_TABSTOP,
                                   12, 192, 564, 124, IDC_LIST, f, app->inst);
        if (!app->cfg.harvest_local_auto) app->statusHarvest = L"Local replays: auto-harvest off";
        refresh_file_list(app);
        update_live_lines(app);
        refresh_ui(app);
        SetTimer(hwnd, TIMER_POLL, (UINT)app->cfg.poll_ms, nullptr);
        poll_once_ui(app);
        return 0;
    }

    App* app = (App*)GetWindowLongPtrW(hwnd, GWLP_USERDATA);
    switch (msg) {
        case WM_COMMAND: {
            if (!app) break;
            int id = LOWORD(wp);
            int code = HIWORD(wp);
            if (id == IDC_BTN_PLAY && code == BN_CLICKED) {
                on_play_offline(app);
            } else if (id == IDC_BTN_STOP && code == BN_CLICKED) {
                if (app->childRunning) {
                    stop_openwatch_child(app);
                    refresh_ui(app);
                }
            } else if (id == IDC_BTN_CAPTURE && code == BN_CLICKED) {
                on_capture_clicked(app);
            } else if (id == IDC_BTN_OPEN && code == BN_CLICKED) {
                open_replays_folder(app);
            } else if (id == IDC_BTN_EDITOR && code == BN_CLICKED) {
                play_in_editor(app);
            } else if (id == IDC_BTN_IMPORT && code == BN_CLICKED) {
                on_import_clicked(app);
            } else if (id == IDC_BTN_HARVEST && code == BN_CLICKED) {
                on_harvest_clicked(app);
            } else if (id == IDC_CHK_AUTO && code == BN_CLICKED) {
                bool on = SendMessageW(app->chkAuto, BM_GETCHECK, 0, 0) == BST_CHECKED;
                app->cfg.auto_monitor = on;
                std::string e2;
                save_config(app->base, app->cfg, e2);
                if (on) auto_capture_if_needed(app);
                refresh_ui(app);
            } else if (id == IDC_CHK_HARVEST && code == BN_CLICKED) {
                bool on = SendMessageW(app->chkHarvest, BM_GETCHECK, 0, 0) == BST_CHECKED;
                app->cfg.harvest_local_auto = on;
                std::string e2;
                save_config(app->base, app->cfg, e2);
                if (on) {
                    app->haveHarvestSig = false;
                    app->statusHarvest = L"Local replays: auto-harvest on";
                    auto_harvest_if_needed(app);
                } else {
                    app->statusHarvest = L"Local replays: auto-harvest off";
                }
                refresh_ui(app);
            } else if (id == IDC_LIST && code == LBN_SELCHANGE) {
                int sel = (int)SendMessageW(app->lstFiles, LB_GETCURSEL, 0, 0);
                app->exportSel = (sel == LB_ERR) ? -1 : sel;
                refresh_ui(app);
            } else if (id == IDC_LIST && code == LBN_DBLCLK) {
                int sel = (int)SendMessageW(app->lstFiles, LB_GETCURSEL, 0, 0);
                if (sel != LB_ERR && (size_t)sel < app->exports.size())
                    open_in_explorer_select(app->exports[sel].full_path);
            }
            return 0;
        }
        case WM_TIMER:
            if (app && wp == TIMER_POLL) poll_once_ui(app);
            return 0;
        case WM_APP_PROGRESS: {
            if (app && app->busy.load()) {
                std::wstring s;
                {
                    std::lock_guard<std::mutex> lk(app->mu);
                    s = app->progressText;
                }
                if (!s.empty()) {
                    if (app->workerOp == 4)
                        app->statusCapture = s;
                    else if (app->workerOp == 5)
                        app->statusHarvest = L"Local replays: " + s;
                    else
                        app->statusCapture = L"Capture: " + s;
                    refresh_ui(app);
                }
            }
            return 0;
        }
        case WM_APP_WORKER_DONE:
            if (app) on_worker_done(app);
            return 0;
        case WM_APP_OVERLAY_DONE: {
            if (app) {
                std::wstring msg;
                {
                    std::lock_guard<std::mutex> lk(app->overlayMu);
                    msg = app->overlayMsg;
                }
                if (!msg.empty() && msg != L"Overlay: cancelled") app->footer_note = msg;
                refresh_ui(app);
            }
            return 0;
        }
        case WM_CLOSE:
            DestroyWindow(hwnd);
            return 0;
        case WM_DESTROY: {
            if (app) {
                KillTimer(hwnd, TIMER_POLL);
                app->cancel.store(true);
                if (app->worker.joinable()) app->worker.join();
                join_overlay_thread(app);
                if (app->childRunning) {
                    if (app->job && app->jobAssigned)
                        TerminateJobObject(app->job, 1);
                    else if (app->child)
                        TerminateProcess(app->child, 1);
                    if (app->child) {
                        WaitForSingleObject(app->child, 2000);
                        CloseHandle(app->child);
                        app->child = nullptr;
                    }
                    if (app->job) {
                        CloseHandle(app->job);
                        app->job = nullptr;
                    }
                    app->childRunning = false;
                }
                if (app->pollTargetOpen) {
                    app->pollTarget.close();
                    app->pollTargetOpen = false;
                }
                if (app->font) {
                    DeleteObject(app->font);
                    app->font = nullptr;
                }
                app->hwnd = nullptr;
            }
            PostQuitMessage(0);
            return 0;
        }
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

}  // namespace

int run_gui(HINSTANCE hInst, int nCmdShow, const std::wstring& game_override) {
    auto owner = std::make_unique<App>();
    App* app = owner.get();
    g_app = app;
    app->inst = hInst;
    app->base = base_dir();
    bool created = false;
    if (!load_or_create_config(app->base, app->cfg, app->cfg_err, &created)) {
        app->cfg = Config{};
        app->cfg.export_dir = effective_export_dir(app->base, app->cfg);
    }
    if (!game_override.empty()) app->cfg.game_path = game_override;
    WNDCLASSEXW wc{};
    wc.cbSize = sizeof(wc);
    wc.lpfnWndProc = wnd_proc;
    wc.hInstance = hInst;
    wc.hCursor = LoadCursorW(nullptr, IDC_ARROW);
    wc.hbrBackground = (HBRUSH)(COLOR_BTNFACE + 1);
    wc.lpszClassName = L"irisMainWindow";
    wc.hIcon = LoadIconW(nullptr, IDI_APPLICATION);
    wc.hIconSm = wc.hIcon;
    if (!RegisterClassExW(&wc)) {
        g_app = nullptr;
        return 1;
    }
    DWORD style = WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX;
    RECT rc{0, 0, 588, 328};
    AdjustWindowRect(&rc, style, FALSE);
    HWND hwnd = CreateWindowExW(0, wc.lpszClassName, L"iris", style, CW_USEDEFAULT, CW_USEDEFAULT,
                                rc.right - rc.left, rc.bottom - rc.top, nullptr, nullptr, hInst, nullptr);
    if (!hwnd) {
        g_app = nullptr;
        return 1;
    }
    ShowWindow(hwnd, nCmdShow);
    UpdateWindow(hwnd);
    MSG msg;
    while (GetMessageW(&msg, nullptr, 0, 0) > 0) {
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
    }
    g_app = nullptr;
    return (int)msg.wParam;
}

}  // namespace ct
