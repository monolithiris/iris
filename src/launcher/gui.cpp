// gui.cpp -- iris launcher: custom-drawn Win32 UI (Play / Live Game / Replays) with
// offline OpenWatch launch, read-only live replay discovery, strict harvest, overlay injection.
#include "gui.h"

#include <commdlg.h>
#include <objbase.h>
#include <shellapi.h>
#include <shlobj.h>
#include <shobjidl.h>
#include <windowsx.h>
#ifdef small
#undef small
#endif

#include <algorithm>
#include <atomic>
#include <cmath>
#include <cstdarg>
#include <cstdio>
#include <cstring>
#include <functional>
#include <map>
#include <memory>
#include <mutex>
#include <set>
#include <string>
#include <thread>
#include <unordered_map>
#include <vector>

#include "activity_log.h"
#include "capture.h"
#include "editdraft.h"
#include "harvest.h"
#include "http.h"
#include "import.h"
#include "jobs.h"
#include "library.h"
#include "library_view.h"
#include "live.h"
#include "memory.h"
#include "overlay.h"
#include "preferences.h"
#include "replaymeta.h"
#include "text_layout.h"
#include "theme.h"
#include "util.h"
#include "window_layout.h"

namespace ct {

namespace {

// ===========================================================================
// Palette (logical RGB hex -> COLORREF)
// ===========================================================================
constexpr COLORREF hexrgb(unsigned int hex) {
    return (COLORREF)(((hex & 0xFFu) << 16) | (hex & 0xFF00u) | ((hex >> 16) & 0xFFu));
}
constexpr COLORREF C_INVALID = 0xFFFFFFFFu;
constexpr COLORREF C_SURFACE = hexrgb(0x141518);
constexpr COLORREF C_SIDEBAR = hexrgb(0x1a1b1e);
constexpr COLORREF C_PANEL = hexrgb(0x202124);
constexpr COLORREF C_CARD_BORDER = hexrgb(0x2d2e32);
constexpr COLORREF C_INK = hexrgb(0xf7f7f5);
constexpr COLORREF C_MUTED = hexrgb(theme::kMutedRgb);
constexpr COLORREF C_DIM = hexrgb(theme::kDimRgb);  // >=4.5:1 on all dark backgrounds (see theme.h)
constexpr COLORREF C_LINE = hexrgb(0x38393d);
constexpr COLORREF C_HOVER = hexrgb(0x303136);
constexpr COLORREF C_SUCCESS = hexrgb(0x9aca9e);
constexpr COLORREF C_ERROR = hexrgb(0xf28b82);
constexpr COLORREF C_ACCENT = hexrgb(0xa78bfa);
constexpr COLORREF C_ACCENT_HOVER = hexrgb(0xbca9ff);
constexpr COLORREF C_ACCENT_DEEP = hexrgb(0x8b6ef0);
constexpr COLORREF C_ACCENT_TINT = hexrgb(0x27213f);
constexpr COLORREF C_ACCENT_TINT_HOVER = hexrgb(0x2f2850);
constexpr COLORREF C_ACCENT_BORDER = hexrgb(0x5b4a9e);
constexpr COLORREF C_TITLE = hexrgb(0x0f1012);
constexpr COLORREF C_TITLE_LINE = hexrgb(0x28292d);
constexpr COLORREF C_TITLE_HOVER = hexrgb(0x28292d);
constexpr COLORREF C_CLOSE_HOVER = hexrgb(0x9e322c);
constexpr COLORREF C_ROW = hexrgb(0x1b1c20);
constexpr COLORREF C_ROW_HOVER = hexrgb(0x2a2b31);
constexpr COLORREF C_BTN_BG = hexrgb(0x1c1d21);
constexpr COLORREF C_BTN_HOVER = hexrgb(0x2a2638);
constexpr COLORREF C_BTN_BORDER = hexrgb(0x38393d);
constexpr COLORREF C_BTN_BORDER_HOVER = hexrgb(0x4b4760);
constexpr COLORREF C_DISABLED_BG = hexrgb(0x1b1c1f);
constexpr COLORREF C_DISABLED_INK = hexrgb(0x6a6b70);
constexpr COLORREF C_DISABLED_BORDER = hexrgb(0x2a2b2f);
constexpr COLORREF C_TRACK = hexrgb(0x2c2d33);
constexpr COLORREF C_PILL_OK_BG = hexrgb(0x1f2f25);
constexpr COLORREF C_PILL_ERR_BG = hexrgb(0x352322);
constexpr COLORREF C_PILL_NEUTRAL_BG = hexrgb(0x292a2f);
constexpr COLORREF C_PILL_REC_BG = hexrgb(0x2f2b1d);
constexpr COLORREF C_PILL_REC_FG = hexrgb(0xe3c07b);
constexpr COLORREF C_CHECK_ON = C_ACCENT;
constexpr COLORREF C_SCROLL_THUMB = hexrgb(0x4b4c55);
constexpr COLORREF C_BORDER_EDGE = hexrgb(0x2a2b30);

// ===========================================================================
// Actions & UI hits
// ===========================================================================
enum {
    ACT_NONE = 0,
    ACT_TITLE_MIN = 1,
    ACT_TITLE_MAX,
    ACT_TITLE_CLOSE,
    ACT_TAB_PLAY,
    ACT_TAB_LIVE,
    ACT_TAB_REPLAYS,
    ACT_PLAY_TOGGLE,
    ACT_CANCEL,
    ACT_OPEN_REPLAYS_FOLDER,
    ACT_LIVE_SCAN,
    ACT_LIVE_INJECT,
    ACT_LIVE_HARVEST,
    ACT_LIVE_ITEM_BASE = 1000,
    ACT_REPLAYS_HARVEST,
    ACT_REPLAYS_EDITOR,
    ACT_REPLAYS_CAPTURE,
    ACT_REPLAYS_ADD_DEMO,
    ACT_REPLAYS_OPEN_FOLDER,
    ACT_REPLAYS_EXPORT_BUNDLE,
    ACT_REPLAYS_CHECK_LIVE,
    ACT_REPLAYS_HARVEST_SELECTED,
    ACT_REPLAYS_SUBTAB_LIBRARY,
    ACT_REPLAYS_SUBTAB_SETTINGS,
    ACT_REPLAYS_SYNC_OFFLINE,
    ACT_REPLAYS_EXTRACT_RECORDING,
    ACT_REPLAYS_ITEM_BASE = 2000,
    ACT_TOGGLE_AUTO_MONITOR = 3001,
    ACT_TOGGLE_AUTO_HARVEST,
    ACT_EDIT_NAME,
    ACT_EDIT_DATE,
    ACT_SAVE_DETAILS,
    ACT_DELETE_REPLAY,
    ACT_DELETE_CANCEL,
    ACT_DELETE_CONFIRM,
    ACT_ADD_DEMO_FILES,
    ACT_ADD_DEMO_FOLDER,
    ACT_ADD_DEMO_CANCEL,
    ACT_INJECT_ACK,
    ACT_INJECT_CANCEL,
    ACT_INJECT_CONFIRM,
    ACT_REPLAYS_CLEAR_STALE_MARKER,
    ACT_REPAIR_META,
    ACT_EXPORT_KEEP_BOTH,
    ACT_EXPORT_REPLACE,
    ACT_EXPORT_CANCEL,
    ACT_EXPORT_REPLACE_CANCEL,
    ACT_EXPORT_REPLACE_CONFIRM,
    ACT_TOGGLE_PLAY_21_9,
    ACT_COMPAT_TIP
};

struct Hit {
    RECT r{};
    int act = 0;
    int param = 0;
    bool enabled = true;
    bool focusable = true;
};

const UINT WM_APP_WORKER_DONE = WM_APP + 1;
const UINT WM_APP_PROGRESS = WM_APP + 2;
const UINT WM_APP_OVERLAY_DONE = WM_APP + 3;
const UINT_PTR TIMER_POLL = 1;
const UINT_PTR TIMER_ANIM = 2;
const ULONGLONG AUTO_RETRY_MS = 30000;

const wchar_t* kAppTitle = L"iris";

// ===========================================================================
// Worker outcome / application state
// ===========================================================================
struct ReplayRow {
    bool live_only = false;
    bool store_only = false;   // Play Offline store recording, not extracted to library
    bool in_library = false;
    bool store_index_present = false;
    bool store_healthy = false;
    bool career_visible = false;
    std::string career_reason;
    OfflineStoreEntry store_entry;
    ReplayEntry entry;   // library row
    LiveMatch live;      // live-only virtual row
    AvailabilityTags tags;
    bool offline_present = false;  // healthy copy in Play Offline store
    std::wstring key;    // unique selection key: library rel path, "live:<match>" or "store:<match>"
};

struct WorkerOutcome {
    int op = 0;  // 1 controller scan, 2 capture, 4 prep, 5 local harvest, 6 live scan, 7 strict harvest, 8 check live, 9 add demo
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
    bool harvest_single = false;
    std::wstring harvest_select_key;
    bool has_live_scan = false;
    LiveScanResult live_scan;
    bool has_strict = false;
    StrictHarvestResult strict;
    bool has_check_live = false;
    CheckLiveResult check_live;
    bool check_live_only = false;
    std::string check_live_match;
    std::wstring check_live_key;
    std::wstring check_live_root;
    bool has_add_demo = false;
    std::vector<AddDemoResult> add_demo_results;
    std::wstring message;
};

struct Fonts {
    HFONT body = nullptr;       // 13
    HFONT bodyStrong = nullptr; // 13 semibold
    HFONT small = nullptr;      // 11.5
    HFONT smallStrong = nullptr;
    HFONT tiny = nullptr;  // 10.5
    HFONT heading = nullptr;    // 22 semibold
    HFONT heading2 = nullptr;   // 14.5 semibold
    HFONT button = nullptr;     // 13
    HFONT buttonStrong = nullptr;
    HFONT brand = nullptr;      // 16 semibold
    HFONT title = nullptr;      // 12.5 semibold
    HFONT mono = nullptr;       // 12.5 Consolas
    HFONT monoSmall = nullptr;  // 11 Consolas
};

struct App {
    HINSTANCE inst = nullptr;
    HWND hwnd = nullptr;
    std::wstring base;
    Config cfg;
    std::string cfg_err;
    std::wstring footer_note;

    // UI / GDI
    UINT dpi = 96;
    int clientW = 0, clientH = 0;
    int tab = 0;  // 0 Play, 1 Live Game, 2 Replays
    Fonts fonts;
    HDC backDC = nullptr;
    HBITMAP backBmp = nullptr;
    HBITMAP backOld = nullptr;
    int backW = 0, backH = 0;
    std::unordered_map<unsigned int, HBRUSH> brushes;
    std::unordered_map<unsigned long long, HPEN> pens;
    HICON iconBig = nullptr, iconSmall = nullptr;
    std::vector<Hit> hits;
    int hoverAct = 0, hoverParam = 0;
    int pressAct = 0, pressParam = 0;
    int focusAct = 0, focusParam = 0;
    bool focusVisible = false;  // keyboard focus cue (Tab/Shift+Tab) visible
    bool trackingMouse = false;
    ULONGLONG lastClickTick = 0;
    int lastClickAct = 0, lastClickParam = 0;
    int wheelAccum = 0;
    RECT liveListRect{};
    RECT replaysListRect{};
    int liveScroll = 0;
    int replaysScroll = 0;
    bool synthDown = false;

    // OpenWatch child started by Play Offline (own process tree only, via job object)
    HANDLE job = nullptr;
    HANDLE child = nullptr;
    DWORD childPid = 0;
    bool childRunning = false;
    bool jobAssigned = false;
    std::vector<DWORD> extOpenwatchProcs;

    // Read-only polling state
    bool gameRunning = false;
    size_t gameCount = 0;
    DWORD gamePid = 0;
    uint64_t gameBase = 0;
    Target pollTarget;
    bool pollTargetOpen = false;
    std::string attachError;

    // Render scale 200% during play, restored after the game exits.
    RenderScaleBackup renderScaleBackup;
    bool renderScaleForced = false;
    bool renderScaleGameSeen = false;
    bool renderScaleRecoveryChecked = false;
    bool renderScaleFromDisk = false;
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

    // Worker (background job slot; holds busy until WM_APP_WORKER_DONE is consumed)
    JobRunner jobs{true};
    std::mutex mu;
    WorkerOutcome outcome;
    bool inPoll = false;
    bool animTimer = false;

    // Preferences / presentation modules (v1.4.2)
    UiPrefs uiPrefs;
    LibraryViewState libView;
    ActivityLog activity;

    // Local replay auto-harvest signature (index.json mtime/size; no memory scans)
    bool haveHarvestSig = false;
    uint64_t harvestSigMtime = 0;
    uint64_t harvestSigSize = 0;

    // Overlay injector background thread (auto after Play Offline / manual from Live tab)
    std::thread overlayThread;
    std::atomic<bool> overlayCancel{false};
    std::mutex overlayMu;
    std::wstring overlayMsg;
    bool overlayWorking = false;

    // Live Game state
    std::vector<LiveMatch> liveMatches;
    std::vector<LiveRoot> liveRoots;
    int liveSel = -1;
    DWORD liveScannedPid = 0;
    bool liveScanned = false;
    std::wstring liveScanStatus;  // live progress while scanning
    std::wstring liveScanInfo;    // summary / error after scan
    int liveScanKind = 0;         // 0 idle, 1 busy, 2 ok, 3 error
    std::wstring liveHarvestText;
    int liveHarvestKind = 0;  // 0 idle, 1 busy, 2 ok, 3 error, 4 neutral notice
    size_t liveHarvestChunks = 0;
    MapModeCatalog mapModeCatalog;
    bool mapModeCatalogTried = false;

    // Status strings
    std::wstring overlayStatus = L"not injected";
    int overlayKind = 0;  // 0 neutral, 1 ok, 2 error, 3 pending
    std::wstring overlayLogTail;
    std::wstring prepLine;
    int prepKind = 0;  // 0 needs prep, 1 ready, 3 busy
    std::wstring prepProgress;
    std::wstring statusGame = L"Game: starting...";
    std::wstring statusReplay = L"Replay: —";
    std::wstring statusCapture = L"Capture: no capture yet";
    std::wstring statusHarvest = L"Local replays: —";
    std::wstring statusImport;
    int statusImportKind = 0;  // 0 neutral, 1 ok, 2 error
    std::wstring statusFooter;
    bool harvestBusyStatus = false;
    bool captureBusyStatus = false;
    bool legacyImportsChecked = false;

    // Replay Manager: library entries + combined rows (library + live-only + store-only)
    std::vector<ReplayEntry> replays;
    std::vector<ReplayRow> rows;
    std::set<std::string> offlineStoreMatches;
    OfflineStoreInventory offlineStore;
    int replaysSubTab = 0;   // 0 Library, 1 Settings
    int exportSel = -1;      // index into rows
    bool addDemoModal = false;
    bool pendingHarvestFromReplays = false;
    std::wstring pendingHarvestKey;
    std::wstring checkLiveRoot;
    bool checkLiveOnly = false;
    std::string checkLiveMatch;
    std::wstring checkLiveKey;
    int activeEdit = 0;  // 0 none, 1 name, 2 happened date
    std::wstring editName, editDate;
    int editCaret = 0;
    int editAnchor = -1;
    std::wstring editKey;        // stable key bound to active edit buffer (never row index)
    std::string editMatchId;
    std::wstring editBaseName, editBaseIso, editBaseDateLocal;
    EditDraftModel editModel;    // v1.4.1 key-bound drafts survive background refreshes
    RECT nameFieldRect{};
    RECT dateFieldRect{};
    std::wstring detailsStatus;
    int detailsStatusKind = 0;  // 0 neutral, 1 ok, 2 error
    bool confirmDelete = false;
    std::wstring confirmKey;      // stable row key captured when delete dialog opened
    std::string confirmMatchId;   // identity captured with the dialog
    std::wstring confirmName;
    bool confirmPartial = false;
    // Metadata preservation warning (malformed/unreadable meta.json count/text)
    int metaWarnCount = 0;
    std::wstring metaWarnText;
    // Export Bundle collision modal (Keep Both default / Replace confirmation / Cancel)
    bool exportCollisionModal = false;
    int exportCollisionStage = 0;  // 0 choose policy, 1 confirm replace
    ExportFile exportPendingFile;
    std::wstring exportPendingDest;
    std::wstring exportPendingKey;
    std::wstring exportPendingName;
    std::wstring exportPendingSanitized;
    std::wstring exportPendingExisting;
    std::wstring exportPendingReason;
    // Live "iris Full Suite" injection warning modal
    bool injectModal = false;
    bool injectAck = false;
    std::wstring liveInjectRiskNote;  // persistent note after a live-game injection attempt

    void post_progress(const std::wstring& s) {
        jobs.set_progress(s);
        if (hwnd) PostMessageW(hwnd, WM_APP_PROGRESS, 0, 0);
    }
};

App* g_app = nullptr;

// Forward declarations
void refresh_ui(App* app);
void save_cfg(App* app);

void log_activity(App* app, ActivitySeverity sev, const char* op, const std::wstring& msg,
                  const std::wstring& detail = L"") {
    if (app) app->activity.add(sev, op ? op : "app", msg, detail);
}

bool any_modal_open(const App* app) {
    return app && (app->confirmDelete || app->addDemoModal || app->injectModal || app->exportCollisionModal);
}
void start_live_scan_worker(App* app);
void start_live_harvest_worker(App* app);
void start_manual_overlay_inject(App* app);
void on_tab_changed(App* app, int tab);
void paint_app(App* app, HDC dc, int w, int h);
void activate(App* app, int act, int param);
void on_worker_done(App* app);
int text_width(HDC dc, const std::wstring& s, HFONT f);

// ===========================================================================
// Small helpers
// ===========================================================================
std::wstring fmt_w(const wchar_t* f, ...) {
    wchar_t b[1024];
    va_list ap;
    va_start(ap, f);
    _vsnwprintf_s(b, _countof(b), _TRUNCATE, f, ap);
    va_end(ap);
    return std::wstring(b);
}

std::wstring fmt_mmss(double seconds) {
    long long total = seconds > 0.0 ? (long long)(seconds + 0.5) : 0;
    if (total < 0) total = 0;
    wchar_t b[32];
    _snwprintf_s(b, _countof(b), _TRUNCATE, L"%02lld:%02lld", total / 60, total % 60);
    return std::wstring(b);
}

std::wstring trim_root_display(const std::wstring& root) {
    std::wstring r = normalize_root(root, kDefaultReplayRoot);
    if (r.rfind(L"http://", 0) == 0) r = r.substr(7);
    else if (r.rfind(L"https://", 0) == 0) r = r.substr(8);
    while (r.size() > 1 && r.back() == L'/') r.pop_back();
    return r;
}

std::wstring truncate_text(const std::wstring& s, size_t max_chars) {
    if (s.size() <= max_chars) return s;
    return s.substr(0, max_chars > 1 ? max_chars - 1 : 0) + L"…";
}

OpenwatchPaths openwatch_paths(App* app) { return resolve_openwatch(app->base, app->cfg); }
std::wstring openwatch_exe_path(App* app) { return openwatch_paths(app).exe; }

// Map/mode display names for live scan rows come from OpenWatch's bundled
// game_maplist_174.json; missing file/ids fall back to numeric labels.
const MapModeCatalog& app_map_catalog(App* app) {
    if (!app->mapModeCatalogTried) {
        app->mapModeCatalogTried = true;
        std::vector<std::wstring> candidates;
        OpenwatchPaths ow = openwatch_paths(app);
        if (!ow.dir.empty()) candidates.push_back(join_path(join_path(ow.dir, L"data"), L"game_maplist_174.json"));
        candidates.push_back(join_path(app->base, L"openwatch\\data\\game_maplist_174.json"));
        candidates.push_back(join_path(app->base, L"vendor\\openwatch\\data\\game_maplist_174.json"));
        for (const auto& p : candidates) {
            if (load_map_mode_catalog(p, app->mapModeCatalog)) break;
        }
    }
    return app->mapModeCatalog;
}

std::wstring default_live_or_store_title(uint32_t map_id, uint32_t mode_id, const std::wstring& fallback_prefix,
                                          const std::string& match_id) {
    const std::wstring mm = map_mode_default_display_name(map_id, mode_id);
    if (!mm.empty()) return mm;
    return fallback_prefix + utf8_to_wide(match_id.substr(0, 8));
}
std::wstring editor_exe_path(App* app) { return resolve_path(app->base, app->cfg.editor_exe); }
std::wstring export_dir_path(App* app) { return effective_export_dir(app->base, app->cfg); }

std::wstring state_dir_path(App* app) { return runtime_paths(app->base).state_dir; }
std::wstring logs_dir_path(App* app) { return runtime_paths(app->base).logs_dir; }

// Server-running checks for library <-> offline store sync/delete.
// Cached variant avoids a process snapshot per paint; full variant is used for actions.
bool offline_server_running_cached(App* app) {
    if (app->childRunning) return true;
    if (!app->extOpenwatchProcs.empty()) return true;
    std::wstring admin = join_path(join_path(state_dir_path(app), L"local"), L"admin.json");
    return file_exists(admin);
}
// admin.json exists but neither launcher child nor openwatch.exe is alive.
bool stale_admin_marker_ui(App* app) {
    if (app->childRunning || !app->extOpenwatchProcs.empty()) return false;
    std::wstring admin = join_path(join_path(state_dir_path(app), L"local"), L"admin.json");
    return file_exists(admin);
}
std::wstring stale_marker_admin_path(App* app) {
    return join_path(join_path(state_dir_path(app), L"local"), L"admin.json");
}
bool offline_server_running_ui(App* app) {
    if (offline_server_running_cached(app)) return true;
    return offline_store_server_running(state_dir_path(app));
}

void refresh_file_list(App* app, const std::wstring& select_key, bool reset_edit);

// Auto-sync library demos into the offline OpenWatch store. manual=true is the
// Settings button (explicit status); manual=false is silent best-effort after
// Add Demo/Harvest/Capture and appends a short note when demos were added.
SyncOfflineResult sync_offline_now(App* app, bool manual) {
    SyncOfflineResult sr = sync_library_to_offline_store(app->base, app->cfg, state_dir_path(app),
                                                         export_dir_path(app), true, app->cfg.account);
    if (manual) {
        if (sr.skipped_running) {
            app->statusImportKind = 2;
            if (sr.skipped_stale_marker || stale_admin_marker_ui(app)) {
                app->statusImport = L"Sync skipped: stale Play Offline marker (state\\local\\admin.json) exists but OpenWatch "
                                    L"is not running — click Clear Stale Marker in Settings to recover.";
            } else {
                app->statusImport = L"Sync skipped: Play Offline/OpenWatch is running — close it first.";
            }
        } else if (sr.failed > 0) {
            app->statusImportKind = 2;
            app->statusImport = L"Sync: " + std::to_wstring(sr.added) + L" added, " + std::to_wstring(sr.failed) +
                                L" failed" + (sr.error.empty() ? L"" : L" — " + truncate_text(utf8_to_wide(sr.error), 150));
        } else if (sr.added > 0) {
            app->statusImportKind = 1;
            app->statusImport = L"Synced " + std::to_wstring(sr.added) + L" demo(s) to Play Offline store" +
                                (sr.already ? L" (" + std::to_wstring(sr.already) + L" already present)" : L"") + L".";
        } else {
            app->statusImportKind = 1;
            app->statusImport = L"Play Offline store is up to date (" + std::to_wstring(sr.already) +
                                L" already present" +
                                (sr.skipped_partial ? L", " + std::to_wstring(sr.skipped_partial) + L" partial skipped" : L"") +
                                L").";
        }
        refresh_file_list(app, L"", false);
    } else if (sr.added > 0) {
        std::wstring note = L"synced " + std::to_wstring(sr.added) + L" to Play Offline";
        if (app->statusImport.empty()) {
            app->statusImportKind = 1;
            app->statusImport = L"Library " + note + L".";
        } else {
            app->statusImport += L" · " + note;
        }
    }
    // Activity ring buffer entry (does not alter status strings above).
    if (sr.skipped_running) {
        log_activity(app, ActivitySeverity::Warning, "sync",
                     sr.skipped_stale_marker ? L"Sync skipped: stale Play Offline marker"
                                             : L"Sync skipped: Play Offline/OpenWatch is running",
                     utf8_to_wide(sr.skipped_reason));
    } else if (sr.failed > 0) {
        log_activity(app, ActivitySeverity::Error, "sync",
                     L"Sync: " + std::to_wstring(sr.added) + L" added, " + std::to_wstring(sr.failed) + L" failed",
                     utf8_to_wide(sr.error));
    } else if (sr.added > 0) {
        log_activity(app, ActivitySeverity::Success, "sync",
                     L"Synced " + std::to_wstring(sr.added) + L" demo(s) to Play Offline store",
                     L"already=" + std::to_wstring(sr.already) + L" partial=" + std::to_wstring(sr.skipped_partial));
    } else if (manual) {
        log_activity(app, ActivitySeverity::Info, "sync", L"Play Offline store is up to date");
    }
    return sr;
}

bool export_saved(App* app, const std::string& match_id) {
    std::string want = lower_s(match_id);
    for (const auto& e : app->replays)
        if (lower_s(e.meta.match_id) == want) return true;
    return false;
}

const ReplayRow* selected_row(App* app) {
    if (app->exportSel < 0 || (size_t)app->exportSel >= app->rows.size()) return nullptr;
    return &app->rows[(size_t)app->exportSel];
}

const ReplayEntry* library_entry_for_match(App* app, const std::string& match_id, bool complete_only) {
    std::string want = lower_s(match_id);
    for (const auto& e : app->replays) {
        if (lower_s(e.meta.match_id) != want) continue;
        if (complete_only && e.file.partial) continue;
        return &e;
    }
    return nullptr;
}

std::wstring trim_ws_ui(const std::wstring& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == L' ' || s[a] == L'\t' || s[a] == L'\r' || s[a] == L'\n')) ++a;
    while (b > a && (s[b - 1] == L' ' || s[b - 1] == L'\t' || s[b - 1] == L'\r' || s[b - 1] == L'\n')) --b;
    return s.substr(a, b - a);
}

// Warning shown before live/official game injection (GUI modal + CLI --inject-full-suite).
const wchar_t* kLiveInjectWarnLines[] = {
    L"iris Full Suite injection into a live OpenWatch / official server session is experimental and unsupported. It may not work fully.",
    L"It may crash, freeze or destabilize the game — the match in progress or unsaved progress can be lost.",
    L"It may trigger false-positive anti-cheat detections or automated bans, or violate server rules.",
    L"Only proceed on your own account and at your own risk. Prefer Play Offline or a private test environment.",
};

void set_notice(App* app, int* kind_ptr, std::wstring* text_ptr, int kind, const std::wstring& text) {
    if (kind_ptr) *kind_ptr = kind;
    if (text_ptr) *text_ptr = text;
}

void read_overlay_log_tail(App* app) {
    app->overlayLogTail.clear();
    std::wstring path = join_path(runtime_paths(app->base).logs_dir, L"overlay-inject.log");
    HANDLE h = CreateFileW(path.c_str(), GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, nullptr,
                           OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return;
    LARGE_INTEGER sz{};
    if (!GetFileSizeEx(h, &sz) || sz.QuadPart <= 0) {
        CloseHandle(h);
        return;
    }
    LONGLONG start = sz.QuadPart > 4096 ? sz.QuadPart - 4096 : 0;
    LARGE_INTEGER off{};
    off.QuadPart = start;
    SetFilePointerEx(h, off, nullptr, FILE_BEGIN);
    std::string buf((size_t)(sz.QuadPart - start), '\0');
    DWORD got = 0;
    BOOL ok = ReadFile(h, &buf[0], (DWORD)buf.size(), &got, nullptr);
    CloseHandle(h);
    if (!ok || got == 0) return;
    buf.resize(got);
    size_t end = buf.find_last_not_of("\r\n \t");
    if (end == std::string::npos) return;
    size_t nl = buf.rfind('\n', end);
    std::string line = nl == std::string::npos ? buf.substr(0, end + 1) : buf.substr(nl + 1, end - nl);
    while (!line.empty() && (line.back() == '\r' || line.back() == '\n')) line.pop_back();
    app->overlayLogTail = truncate_text(utf8_to_wide(line), 150);
}

// ===========================================================================
// Status computation
// ===========================================================================
void update_footer(App* app) {
    std::wstring ow;
    if (app->childRunning)
        ow = L"OpenWatch: running (PID " + std::to_wstring(app->childPid) + L")";
    else if (!app->extOpenwatchProcs.empty())
        ow = L"OpenWatch: external server running (PID " + std::to_wstring(app->extOpenwatchProcs[0]) + L")";
    else
        ow = L"OpenWatch: not running";
    std::wstring owexe = openwatch_exe_path(app);
    if (!file_exists(owexe)) ow += L" [openwatch.exe MISSING]";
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
        f += L" | game exe MISSING";
    if (!app->cfg.editor_exe.empty() && file_exists(editor_exe_path(app))) f += L" | editor configured";
    app->statusFooter = f;
}

void compute_prep_state(App* app) {
    std::wstring state = state_dir_path(app);
    std::wstring gpath = effective_game_path(app->cfg);
    bool pok = openwatch_profile_ready(state) && (gpath.empty() || profile_matches_game(state, gpath));
    bool dok = openwatch_data_ready(state);
    if (app->jobs.busy() && app->jobs.kind_int() == 4) {
        app->prepKind = 3;
        app->prepLine = app->prepProgress.empty() ? L"Preparing OpenWatch first-run data…" : app->prepProgress;
    } else if (pok && dok) {
        app->prepKind = 1;
        app->prepLine = L"Profile ready · data pack ready";
    } else {
        app->prepKind = 0;
        app->prepLine = std::wstring(L"Needs preparation (") + (pok ? L"profile ready" : L"profile missing") + L" · " +
                        (dok ? L"data pack ready" : L"data pack missing") + L") — runs on Play Offline";
    }
}

void update_overlay_from_module(App* app) {
    if (app->overlayWorking) return;
    if (app->gameRunning && app->gamePid) {
        bool found = false;
        std::wstring dll = resolve_overlay_dll(app->base, app->cfg, &found);
        if (found && overlay_module_loaded(app->gamePid, dll)) {
            app->overlayStatus = L"injected (PID " + std::to_wstring(app->gamePid) + L")";
            app->overlayKind = 1;
            return;
        }
    }
    if (app->overlayKind != 3) {
        app->overlayStatus = L"not injected";
        app->overlayKind = 0;
    }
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
    if (app->gameBase) g += L" | base " + fmt_w(L"0x%llx", (unsigned long long)app->gameBase);
    if (app->ctlBuild) g += L" | build " + std::to_wstring(app->ctlBuild);
    if (!app->attachError.empty()) g += L" | attach failed";
    app->statusGame = g;
    if (!app->ctlCacheValid) {
        app->statusReplay = app->cfg.auto_monitor
                                ? L"Replay: scanning memory for ReplayController (read-only)…"
                                : L"Replay: idle — on-demand only (Auto-monitor off)";
        return;
    }
    if (!app->ctlFound) {
        app->statusReplay = L"Replay: no active ReplayController";
        return;
    }
    std::wstring m = utf8_to_wide(app->ctlMatch);
    if (app->ctlKind == "http-chunks") {
        std::wstring s = L"Replay: STREAMED " + m + L" — decoded buffers " + std::to_wstring(app->ctlDecodedReady) +
                         L"/" + std::to_wstring(app->ctlChunks);
        if (app->ctlDuration > 0.0) s += fmt_w(L" | %.2f s", app->ctlDuration);
        app->statusReplay = s;
    } else if (app->ctlKind == "local-file") {
        app->statusReplay = m.empty() ? L"Replay: local file (not server-streamed)"
                                      : L"Replay: local file " + m + L" (not server-streamed)";
    } else if (app->ctlKind == "no-datasource") {
        app->statusReplay = L"Replay: no data source (not streamed)";
    } else if (app->ctlKind == "unsupported-datasource") {
        app->statusReplay = L"Replay: unsupported data source";
    } else if (app->ctlKind == "initializing") {
        app->statusReplay = L"Replay: session initializing…";
    } else {
        app->statusReplay = L"Replay: controller idle (no replay session)";
    }
}

void refresh_ui(App* app) {
    if (!app->hwnd) return;
    update_footer(app);
    compute_prep_state(app);
    InvalidateRect(app->hwnd, nullptr, FALSE);
}

void ensure_anim_timer(App* app) {
    if (!app->hwnd || app->animTimer) return;
    SetTimer(app->hwnd, TIMER_ANIM, 80, nullptr);
    app->animTimer = true;
}
void stop_anim_timer(App* app) {
    if (!app->hwnd || !app->animTimer) return;
    KillTimer(app->hwnd, TIMER_ANIM);
    app->animTimer = false;
}

// ===========================================================================
// Replay Manager: exports + <match>.meta.json
// ===========================================================================
// Rebuilds the combined Replays list (library entries + live-only rows from the
// current Live Game scan) and availability tags. Row building stays in gui.cpp;
// filtering/sorting/selection reconciliation is delegated to the pure
// library_view module. Default state (no search, Filter::All, Sort::Default)
// preserves the legacy order exactly (all rows shown).
void rebuild_rows(App* app) {
    std::wstring prev_key;
    if (app->exportSel >= 0 && (size_t)app->exportSel < app->rows.size()) prev_key = app->rows[(size_t)app->exportSel].key;
    int prev_index = app->exportSel;
    app->offlineStoreMatches.clear();
    app->offlineStore = read_offline_store(state_dir_path(app));
    const uint64_t account_id = account_id_from_name(app->cfg.account);
    std::map<std::string, size_t> store_by_id;
    for (size_t i = 0; i < app->offlineStore.entries.size(); ++i) {
        const OfflineStoreEntry& se = app->offlineStore.entries[i];
        std::string id = lower_s(se.match_id);
        if (se.healthy) app->offlineStoreMatches.insert(id);
        auto it = store_by_id.find(id);
        if (it == store_by_id.end() || (!app->offlineStore.entries[it->second].healthy && se.healthy))
            store_by_id[id] = i;
    }
    auto store_career = [&](const OfflineStoreEntry& se, bool& vis, std::string& reason) {
        CareerVisibility cv = compute_career_visibility(se, app->offlineStore.entries, account_id);
        vis = cv.visible;
        reason = cv.reason;
    };
    std::vector<ReplayRow> built;
    std::vector<LibraryViewItem> view_items;
    std::set<std::string> lib_ids;
    for (const auto& e : app->replays) {
        ReplayRow r;
        r.live_only = false;
        r.store_only = false;
        r.in_library = true;
        r.entry = e;
        std::string id = lower_s(e.meta.match_id);
        lib_ids.insert(id);
        auto sit = store_by_id.find(id);
        if (sit != store_by_id.end()) {
            const OfflineStoreEntry& se = app->offlineStore.entries[sit->second];
            r.store_entry = se;
            r.store_index_present = true;
            r.store_healthy = se.healthy;
            store_career(se, r.career_visible, r.career_reason);
        }
        r.offline_present = r.store_healthy;
        r.tags = compute_availability(true, e.file.partial, e.meta.live_origin, r.offline_present);
        r.key = e.file.name;
        LibraryViewItem it;
        it.key = r.key;
        it.match_id = e.meta.match_id;
        it.display_name = e.meta.display_name;
        it.happened_at = e.meta.happened_at;
        it.happened_epoch = e.meta.happened_epoch;
        it.mtime = e.meta.mtime;
        it.duration_s = e.meta.duration_s;
        it.size = e.file.size;
        it.live_only = false;
        it.partial = r.tags.partial;
        it.live = r.tags.live;
        it.imported = true;
        it.expired = r.tags.expired;
        it.recorded = false;
        it.offline_present = r.offline_present;
        it.store_only = false;
        it.in_library = true;
        it.store_index_present = r.store_index_present;
        it.store_healthy = r.store_healthy;
        it.career_visible = r.career_visible;
        it.career_reason = utf8_to_wide(r.career_reason);
        if (r.store_index_present) {
            it.store_file = r.store_entry.file;
            it.store_bytes = r.store_entry.bytes;
            it.store_start = r.store_entry.start;
            it.store_end = r.store_entry.end;
            it.store_seconds = r.store_entry.seconds;
        }
        it.has_map = e.meta.has_map;
        it.map = e.meta.map;
        it.has_mode = e.meta.has_mode;
        it.mode = e.meta.mode;
        it.source = e.meta.source;
        built.push_back(std::move(r));
        view_items.push_back(std::move(it));
    }
    std::set<std::string> live_ids;
    for (const auto& m : app->liveMatches) {
        if (!m.verified || m.root.empty()) continue;
        if (is_local_offline_root(m.root)) continue;  // Play Offline store content, not live
        std::string id = lower_s(m.match_id);
        if (lib_ids.count(id)) continue;
        ReplayRow r;
        r.live_only = true;
        r.store_only = false;
        r.in_library = false;
        r.live = m;
        auto sit = store_by_id.find(id);
        if (sit != store_by_id.end()) {
            const OfflineStoreEntry& se = app->offlineStore.entries[sit->second];
            r.store_entry = se;
            r.store_index_present = true;
            r.store_healthy = se.healthy;
            store_career(se, r.career_visible, r.career_reason);
        }
        r.offline_present = r.store_healthy;
        LiveOrigin lo;
        lo.present = true;
        lo.root = m.root;
        lo.match_id = m.match_id;
        lo.status = "live";
        r.tags = compute_availability(false, false, lo, r.offline_present);
        r.key = L"live:" + utf8_to_wide(id);
        live_ids.insert(id);
        LibraryViewItem it;
        it.key = r.key;
        it.match_id = m.match_id;
        it.display_name = default_live_or_store_title(m.map, m.mode, L"Replay ", m.match_id);
        it.happened_epoch = 0;
        it.mtime = 0.0;
        it.duration_s = m.duration_s;
        it.live_only = true;
        it.live = r.tags.live;
        it.imported = false;
        it.expired = r.tags.expired;
        it.recorded = false;
        it.offline_present = r.offline_present;
        it.store_only = false;
        it.in_library = false;
        it.store_index_present = r.store_index_present;
        it.store_healthy = r.store_healthy;
        it.career_visible = r.career_visible;
        it.career_reason = utf8_to_wide(r.career_reason);
        it.has_map = m.map != 0;
        it.map = m.map;
        it.has_mode = m.mode != 0;
        it.mode = m.mode;
        built.push_back(std::move(r));
        view_items.push_back(std::move(it));
    }
    std::set<std::string> store_added;
    for (const auto& se : app->offlineStore.entries) {
        if (!se.healthy) continue;
        std::string id = lower_s(se.match_id);
        if (lib_ids.count(id) || live_ids.count(id) || store_added.count(id)) continue;
        store_added.insert(id);
        ReplayRow r;
        r.live_only = false;
        r.store_only = true;
        r.in_library = false;
        r.store_index_present = true;
        r.store_healthy = true;
        r.offline_present = true;
        r.store_entry = se;
        store_career(se, r.career_visible, r.career_reason);
        r.tags = compute_availability(false, false, LiveOrigin{}, true, true);
        r.key = L"store:" + utf8_to_wide(id);
        LibraryViewItem it;
        it.key = r.key;
        it.match_id = id;
        it.display_name = default_live_or_store_title(decode_map_mode_id(se.map), decode_map_mode_id(se.mode),
                                                     L"Recording ", id);
        std::wstring happened = utf8_to_wide(!se.start.empty() ? se.start : se.end);
        it.happened_at = happened;
        it.happened_epoch = se.start_epoch > 0 ? se.start_epoch : se.end_epoch;
        it.mtime = (double)(se.end_epoch > 0 ? se.end_epoch : se.start_epoch);
        double dur = se.seconds;
        if (dur <= 0.0 && se.start_epoch > 0 && se.end_epoch > se.start_epoch)
            dur = (double)(se.end_epoch - se.start_epoch);
        it.duration_s = dur;
        it.size = se.bytes;
        it.live_only = false;
        it.partial = false;
        it.live = false;
        it.imported = false;
        it.expired = false;
        it.recorded = true;
        it.offline_present = true;
        it.store_only = true;
        it.in_library = false;
        it.store_index_present = true;
        it.store_healthy = true;
        it.career_visible = r.career_visible;
        it.career_reason = utf8_to_wide(r.career_reason);
        it.store_file = se.file;
        it.store_bytes = se.bytes;
        it.store_start = se.start;
        it.store_end = se.end;
        it.store_seconds = se.seconds;
        it.has_map = se.map != 0;
        it.map = decode_map_mode_id(se.map);
        it.has_mode = se.mode != 0;
        it.mode = decode_map_mode_id(se.mode);
        it.source = "recorded";
        built.push_back(std::move(r));
        view_items.push_back(std::move(it));
    }
    std::vector<size_t> order = library_view_apply(view_items, app->libView);
    app->rows.clear();
    app->rows.reserve(order.size());
    std::vector<std::wstring> visible_keys;
    visible_keys.reserve(order.size());
    for (size_t idx : order) {
        visible_keys.push_back(built[idx].key);
        app->rows.push_back(std::move(built[idx]));
    }
    app->exportSel = library_view_reconcile_selection(visible_keys, prev_key, prev_index);
}

std::wstring career_status_text(const Config& cfg, bool visible, const std::string& reason) {
    if (visible) return L"Career: visible";
    std::string r = reason.empty() ? std::string("not listed in Career") : reason;
    std::wstring w = utf8_to_wide(r);
    if (!cfg.account.empty() && r.find("account") != std::string::npos) w += L" (\"" + cfg.account + L"\")";
    return L"Career: hidden — " + w;
}

EditTarget edit_target_from_row(const ReplayRow& row) {
    EditTarget t;
    t.key = row.key;
    t.match_id = row.entry.meta.match_id;
    t.display_name = row.entry.meta.display_name;
    t.happened_at = row.entry.meta.happened_at;
    t.local_date = local_display_from_iso(row.entry.meta.happened_at);
    t.editable = !row.live_only && !row.store_only && !row.entry.file.partial && !row.entry.meta.meta_invalid &&
                 !row.entry.meta.meta_unreadable;
    return t;
}

std::vector<EditTarget> edit_targets_from_rows(App* app) {
    std::vector<EditTarget> out;
    for (const auto& row : app->rows) {
        if (row.live_only || row.store_only || row.entry.file.partial) continue;
        out.push_back(edit_target_from_row(row));
    }
    return out;
}

void edit_stash_from_ui(App* app) {
    if (app->activeEdit == 0 || app->editKey.empty()) return;
    EditDraft d;
    d.present = true;
    d.field = app->activeEdit;
    d.key = app->editKey;
    d.match_id = app->editMatchId;
    d.base_display_name = app->editBaseName;
    d.base_happened_at = app->editBaseIso;
    d.base_date_local = app->editBaseDateLocal;
    d.name = app->editName;
    d.date = app->editDate;
    d.caret = app->editCaret;
    d.anchor = app->editAnchor;
    d.error = app->detailsStatusKind == 2 && !app->detailsStatus.empty();
    d.error_text = d.error ? app->detailsStatus : L"";
    app->editModel.active = d;
    app->editModel.has_active = true;
    app->editModel.drafts[EditDraftModel::normalize_key(d.key)] = d;
}

void edit_apply_active_to_ui(App* app) {
    const EditDraft& d = app->editModel.active;
    app->activeEdit = d.field ? d.field : 1;
    app->editName = d.name;
    app->editDate = d.date;
    app->editCaret = d.caret;
    app->editAnchor = d.anchor;
    app->editKey = d.key;
    app->editMatchId = d.match_id;
    app->editBaseName = d.base_display_name;
    app->editBaseIso = d.base_happened_at;
    app->editBaseDateLocal = d.base_date_local;
    if (d.error && !d.error_text.empty()) {
        app->detailsStatus = d.error_text;
        app->detailsStatusKind = 2;
    } else if (app->detailsStatusKind == 2) {
        app->detailsStatus.clear();
        app->detailsStatusKind = 0;
    }
}

void edit_detach_ui(App* app) {
    app->activeEdit = 0;
    app->editAnchor = -1;
    app->editCaret = 0;
    app->editKey.clear();
    app->editMatchId.clear();
    app->editBaseName.clear();
    app->editBaseIso.clear();
    app->editBaseDateLocal.clear();
    app->editModel.has_active = false;
    app->editModel.active = EditDraft{};
}

void load_edit_buffers(App* app, bool reset_status) {
    edit_detach_ui(app);
    if (reset_status) {
        app->detailsStatus.clear();
        app->detailsStatusKind = 0;
    }
    const ReplayRow* row = selected_row(app);
    if (row && !row->live_only && !row->store_only && !row->entry.file.partial) {
        const ReplayMeta& m = row->entry.meta;
        app->editName = m.display_name;
        app->editDate = local_display_from_iso(m.happened_at);
        app->editKey = row->key;
        app->editMatchId = m.match_id;
        app->editBaseName = m.display_name;
        app->editBaseIso = m.happened_at;
        app->editBaseDateLocal = app->editDate;
    } else {
        app->editName.clear();
        app->editDate.clear();
    }
}

// Bind selected row to its stored draft if one exists (restores text/caret/
// selection/validation error); otherwise load fresh working buffers.
bool bind_edit_to_selected(App* app, bool reset_status) {
    const ReplayRow* row = selected_row(app);
    if (!row || row->live_only || row->store_only || row->entry.file.partial) {
        load_edit_buffers(app, reset_status);
        return false;
    }
    EditTarget t = edit_target_from_row(*row);
    if (app->editModel.select_target(t)) {
        edit_apply_active_to_ui(app);
        return true;
    }
    load_edit_buffers(app, reset_status);
    return false;
}

void refresh_file_list(App* app, const std::wstring& select_key = L"", bool reset_edit = true) {
    edit_stash_from_ui(app);  // persist active draft before rebuilding rows
    std::wstring cur_key;
    if (app->exportSel >= 0 && (size_t)app->exportSel < app->rows.size()) cur_key = app->rows[(size_t)app->exportSel].key;
    // While any modal is open, background refreshes must not move the selection
    // to another replay (delete dialog identity relies on captured target; the
    // visible selection stays on the same key if it still exists).
    const bool modal_open = any_modal_open(app);
    std::wstring req_key = !modal_open && !select_key.empty() ? select_key : cur_key;
    int prev_sel = app->exportSel;
    if (!app->legacyImportsChecked) {
        app->legacyImportsChecked = true;
        LegacyAdoptResult la = adopt_legacy_demo_imports(app->base, app->cfg, export_dir_path(app));
        if (la.dir_present && (la.imported > 0 || la.skipped > 0)) {
            if (la.imported > 0) {
                app->statusImportKind = 1;
                app->statusImport = L"Imported " + std::to_wstring(la.imported) +
                                    L" legacy recording(s) from Documents\\demos into the library.";
                log_activity(app, ActivitySeverity::Success, "import",
                             L"Imported legacy overlay recordings",
                             L"imported=" + std::to_wstring(la.imported) +
                                 L" skipped=" + std::to_wstring(la.skipped));
            }
            if (la.skipped > 0) {
                log_activity(app, ActivitySeverity::Warning, "import",
                             L"Some legacy overlay recordings were skipped",
                             L"skipped=" + std::to_wstring(la.skipped) + L" reason=" +
                                 utf8_to_wide(la.error));
            }
        }
    }
    app->replays = list_replay_entries(export_dir_path(app), true);
    // Metadata preservation warning: malformed/unreadable existing meta.json is
    // preserved byte-for-byte; surface a visible warning until explicitly repaired.
    int mw_count = 0;
    std::wstring mw_text;
    for (const auto& e : app->replays) {
        if (e.meta.meta_invalid || e.meta.meta_unreadable) {
            if (mw_count == 0) {
                mw_text = L"Metadata warning: \"" + e.meta.display_name + L"\" has " +
                          (e.meta.meta_unreadable ? L"unreadable" : L"malformed") +
                          L" meta.json — original bytes preserved. Select it and use Repair Metadata.";
            }
            ++mw_count;
        }
    }
    app->metaWarnCount = mw_count;
    app->metaWarnText = mw_count > 1 ? (mw_text + L" (+" + std::to_wstring(mw_count - 1) + L" more)") : mw_text;
    rebuild_rows(app);
    std::vector<EditTarget> targets = edit_targets_from_rows(app);
    // Reconcile preserves the edited key when it still exists; if the original
    // disappeared the draft is retained in editModel.drafts and conflict queued.
    std::wstring chosen = app->editModel.reconcile(targets, req_key, cur_key);
    int newsel = -1;
    for (size_t i = 0; i < app->rows.size(); ++i) {
        if (!chosen.empty() && iequals_w(app->rows[i].key, chosen)) newsel = (int)i;
    }
    if (newsel < 0) {
        for (size_t i = 0; i < app->rows.size(); ++i) {
            if (!req_key.empty() && iequals_w(app->rows[i].key, req_key)) newsel = (int)i;
        }
    }
    if (newsel < 0 && !app->rows.empty())
        newsel = std::min(std::max(0, prev_sel), (int)app->rows.size() - 1);
    if (newsel < 0 && !app->rows.empty()) newsel = 0;
    app->exportSel = newsel;
    std::wstring conflict = app->editModel.take_conflict();
    bool restored = false;
    const ReplayRow* selrow = selected_row(app);
    if (selrow && !selrow->live_only && !selrow->store_only && !selrow->entry.file.partial) {
        EditTarget t = edit_target_from_row(*selrow);
        restored = app->editModel.select_target(t);
    } else {
        app->editModel.has_active = false;
        app->editModel.active = EditDraft{};
    }
    if (restored) {
        edit_apply_active_to_ui(app);
        if (!conflict.empty()) {
            app->detailsStatus = conflict;
            app->detailsStatusKind = 2;
        }
    } else {
        load_edit_buffers(app, reset_edit);
        if (!conflict.empty()) {
            app->detailsStatus = conflict;
            app->detailsStatusKind = 2;
        }
    }
    if (app->replaysListRect.bottom > 0 && app->hwnd) InvalidateRect(app->hwnd, &app->replaysListRect, FALSE);
}

std::wstring& active_edit_text(App* app) { return app->activeEdit == 2 ? app->editDate : app->editName; }

void edit_sel_bounds(App* app, int& a, int& b) {
    int n = (int)active_edit_text(app).size();
    int c = std::max(0, std::min(n, app->editCaret));
    if (app->editAnchor < 0) {
        a = b = c;
        return;
    }
    int an = std::max(0, std::min(n, app->editAnchor));
    a = std::min(an, c);
    b = std::max(an, c);
}

void edit_delete_sel(App* app) {
    std::wstring& t = active_edit_text(app);
    int a, b;
    edit_sel_bounds(app, a, b);
    if (b > a) {
        t.erase((size_t)a, (size_t)(b - a));
        app->editCaret = a;
    }
    app->editAnchor = -1;
}

void edit_insert(App* app, wchar_t ch) {
    std::wstring& t = active_edit_text(app);
    int limit = app->activeEdit == 2 ? 40 : 90;
    int a, b;
    edit_sel_bounds(app, a, b);
    if ((int)t.size() - (b - a) >= limit) return;
    if (b > a) t.erase((size_t)a, (size_t)(b - a));
    int c = std::min((int)t.size(), a);
    t.insert(t.begin() + c, ch);
    app->editCaret = c + 1;
    app->editAnchor = -1;
}

void edit_copy(App* app, bool cut) {
    std::wstring& t = active_edit_text(app);
    int a, b;
    edit_sel_bounds(app, a, b);
    if (b <= a) return;
    std::wstring sub = t.substr((size_t)a, (size_t)(b - a));
    bool clipboard_ok = clipboard_set_text_unicode(app->hwnd, sub);
    if (cut) {
        if (!apply_cut_selection(t, a, b, app->editCaret, app->editAnchor, clipboard_ok)) {
            if (!clipboard_ok) {
                app->detailsStatus = L"Cut failed: clipboard is busy or unavailable — selection kept.";
                app->detailsStatusKind = 2;
            } else {
                app->detailsStatus.clear();
                app->detailsStatusKind = 0;
            }
            return;
        }
        edit_stash_from_ui(app);
    } else if (!clipboard_ok) {
        app->detailsStatus = L"Copy failed: clipboard is busy or unavailable.";
        app->detailsStatusKind = 2;
    }
}

void edit_paste(App* app) {
    if (!OpenClipboard(app->hwnd)) return;
    HANDLE h = GetClipboardData(CF_UNICODETEXT);
    std::wstring ins;
    if (h) {
        const wchar_t* p = (const wchar_t*)GlobalLock(h);
        if (p) {
            for (const wchar_t* q = p; *q; ++q)
                if (*q >= 32 && *q != 127) ins.push_back(*q);
            GlobalUnlock(h);
        }
    }
    CloseClipboard();
    for (wchar_t ch : ins) edit_insert(app, ch);
}

int caret_from_x(App* app, const RECT& field, const std::wstring& text, int clickX) {
    HDC dc = GetDC(app->hwnd);
    int n = (int)text.size();
    int caret_clamped = std::max(0, std::min(n, app->editCaret));
    int prefix_to_caret = text_width(dc, text.substr(0, (size_t)caret_clamped), app->fonts.body);
    // Shared drawing/pointer layout: same inset and horizontal scrollX as paint.
    int caret = edit_caret_from_click(clickX, field.left, field.right, (int)app->dpi, prefix_to_caret, n,
                                      [&](int i) {
                                          return text_width(dc, text.substr(0, (size_t)std::max(0, std::min(n, i))),
                                                            app->fonts.body);
                                      });
    ReleaseDC(app->hwnd, dc);
    return caret;
}

// Saves the active inline edit (Name + happened date) to its ORIGINAL replay
// (key-bound, identity rechecked). Returns false and keeps the draft on
// validation error, conflict, or write failure.
bool commit_edit(App* app) {
    if (app->activeEdit == 0) return true;
    edit_stash_from_ui(app);
    std::vector<EditTarget> targets = edit_targets_from_rows(app);
    EditSavePlan plan = app->editModel.prepare_save(targets);
    if (!plan.ok) {
        app->detailsStatus = plan.error;
        app->detailsStatusKind = 2;
        if (app->editModel.has_active) app->editModel.set_error(plan.error);
        return false;
    }
    ReplayRow* target = nullptr;
    for (auto& row : app->rows) {
        if (!row.live_only && !row.store_only && !row.entry.file.partial && iequals_w(row.key, plan.raw_key)) {
            target = &row;
            break;
        }
    }
    if (!target || (!plan.match_id.empty() && lower_s(target->entry.meta.match_id) != lower_s(plan.match_id))) {
        app->detailsStatus = L"Cannot save: the original replay identity no longer matches. Your draft was kept; nothing was written.";
        app->detailsStatusKind = 2;
        app->editModel.set_error(app->detailsStatus);
        return false;
    }
    ReplayMeta& m = target->entry.meta;
    m.display_name = plan.name;
    m.happened_at = plan.iso_utc;
    m.updated_utc = now_iso();
    int64_t ep = 0;
    std::string perr;
    if (parse_datetime_to_epoch(plan.iso_utc, false, ep, perr)) m.happened_epoch = ep;
    std::string serr;
    if (!save_replay_meta(m, &serr)) {
        app->detailsStatus = L"Save failed: " + utf8_to_wide(serr);
        app->detailsStatusKind = 2;
        app->editModel.set_error(app->detailsStatus);
        return false;
    }
    m.has_meta_file = true;
    std::wstring saved_key = target->key;
    app->editModel.commit_success();
    edit_detach_ui(app);
    app->detailsStatus = L"Saved.";
    app->detailsStatusKind = 1;
    refresh_file_list(app, saved_key, false);  // re-sorts by edited date, keeps status and selection
    return true;
}

void perform_delete_confirmed(App* app) {
    app->confirmDelete = false;
    DeleteConfirmTarget target;
    target.key = app->confirmKey;
    target.match_id = app->confirmMatchId;
    target.partial = app->confirmPartial;
    target.display_name = app->confirmName;
    app->confirmKey.clear();
    app->confirmMatchId.clear();
    app->confirmName.clear();
    app->confirmPartial = false;
    app->focusAct = 0;
    app->focusParam = 0;

    // Resolve ONLY the captured stable key + identity against the current
    // library entries (never the current selection/row index).
    std::vector<ReplayEntry> fresh = list_replay_entries(export_dir_path(app), false);
    int idx = -1;
    DeleteTargetState st = resolve_delete_target(fresh, target, &idx);
    if (st != DeleteTargetState::Ok || idx < 0 || (size_t)idx >= fresh.size()) {
        bool missing = (st == DeleteTargetState::Missing);
        std::wstring nm = target.display_name.empty() ? target.key : target.display_name;
        std::wstring msg = missing
                               ? (L"Delete cancelled: \"" + nm + L"\" is no longer in the library. Nothing was deleted.")
                               : (L"Delete cancelled: \"" + nm + L"\" changed identity since the dialog opened. Nothing was deleted.");
        app->detailsStatus = msg;
        app->detailsStatusKind = 2;
        app->statusImportKind = 2;
        app->statusImport = msg;
        log_activity(app, ActivitySeverity::Warning, "delete",
                     missing ? L"Delete cancelled: target missing" : L"Delete cancelled: target identity changed",
                     nm);
        edit_detach_ui(app);
        refresh_file_list(app, L"", false);
        refresh_ui(app);
        return;
    }
    const ReplayEntry& ent = fresh[(size_t)idx];
    ExportFile ef = ent.file;
    std::wstring nm = ent.meta.display_name;
    std::wstring del_key = ent.file.name;
    bool was_partial = ef.partial;
    if (!was_partial && offline_server_running_ui(app)) {
        bool stale = stale_admin_marker_ui(app);
        app->detailsStatus = stale ? L"Delete refused: stale Play Offline marker exists — clear it in Settings to recover."
                                   : L"Delete refused: close Play Offline/game first.";
        app->detailsStatusKind = 2;
        app->statusImportKind = 2;
        app->statusImport = stale
                                ? L"Delete refused: stale Play Offline marker (state\\local\\admin.json) exists but OpenWatch "
                                  L"is not running — click Clear Stale Marker in Settings, then retry."
                                : L"Delete refused: close Play Offline/game first so its Play Offline copy can be removed too.";
        refresh_ui(app);
        return;
    }
    DeleteDemoResult dr = delete_library_demo(state_dir_path(app), export_dir_path(app), ef, ent.meta.match_id, false);
    if (dr.ok) {
        app->editModel.drafts.erase(EditDraftModel::normalize_key(del_key));
        if (app->editModel.has_active && iequals_w(app->editModel.active.key, del_key)) app->editModel.revert_active();
    }
    edit_detach_ui(app);
    refresh_file_list(app);
    if (dr.ok) {
        if (!dr.warning.empty()) {
            app->statusImportKind = 2;
            app->statusImport = L"Deleted library copy \"" + nm + L"\", but Play Offline cleanup failed: " +
                                utf8_to_wide(dr.warning);
            app->detailsStatus = app->statusImport;
            app->detailsStatusKind = 2;
        } else {
            app->statusImportKind = 1;
            app->statusImport = was_partial ? (L"Deleted partial \"" + nm + L"\" — complete copy kept if present.")
                                            : (L"Deleted library copy \"" + nm + L"\"" +
                                               (dr.store_removed ? L" and its Play Offline copy." : L"."));
            app->detailsStatus = was_partial ? L"Partial deleted." : L"Library copy deleted.";
            app->detailsStatusKind = 1;
        }
    } else {
        app->statusImportKind = 2;
        app->statusImport = dr.refused_running ? L"Delete refused: close Play Offline/game first."
                                               : (L"Delete failed: " + utf8_to_wide(dr.error));
        app->detailsStatus = app->statusImport;
        app->detailsStatusKind = 2;
    }
    if (dr.ok && dr.warning.empty()) {
        log_activity(app, ActivitySeverity::Success, "delete",
                     was_partial ? (L"Deleted partial \"" + nm + L"\"") : (L"Deleted library copy \"" + nm + L"\""),
                     dr.store_removed ? L"Play Offline copy removed" : L"");
    } else if (dr.ok) {
        log_activity(app, ActivitySeverity::Warning, "delete", L"Deleted library copy \"" + nm + L"\"",
                     utf8_to_wide(dr.warning));
    } else {
        log_activity(app, ActivitySeverity::Error, "delete", L"Delete failed", utf8_to_wide(dr.error));
    }
    refresh_ui(app);
}

// ===========================================================================
// OpenWatch child process + overlay
// ===========================================================================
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
    std::wstring state = state_dir_path(app);
    if (!dir_exists(state)) CreateDirectoryW(state.c_str(), nullptr);
    if (!dir_exists(state)) {
        err = L"Cannot create state directory: " + state;
        return false;
    }
    // Apply (or restore) the reversible 21:9 window settings before the game starts.
    Play219SettingsResult s219 = configure_play_21_9_settings(app->base, app->cfg.play_21_9,
                                                              GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN));
    if (!s219.ok) {
        err = s219.error;
        return false;
    }
    // Render scale: force 200% during play (all modes) and restore the original
    // [GPU.6] GPUScaler values after the game exits. Recover a leftover backup
    // from a previous crash first (Play Offline refuses while a game is running).
    const std::wstring rs_backup = render_scale_backup_path(app->base);
    if (file_exists(rs_backup) && !app->renderScaleForced) {
        RenderScaleSettingsResult rec;
        if (!restore_render_scale_from_file(rs_backup, rec)) {
            err = rec.error.empty() ? (L"Render Scale recovery failed: " + rs_backup) : rec.error;
            return false;
        }
    }
    RenderScaleBackup rsb;
    RenderScaleSettingsResult rsr;
    if (!force_render_scale_200_at(overwatch_settings_ini_path(), overwatch_replay_settings_ini_path(),
                                   rs_backup, rsb, rsr)) {
        err = rsr.error;
        return false;
    }
    auto rollback_render_scale = [&]() {
        RenderScaleSettingsResult rr;
        restore_render_scale_at(rsb, rr);
        DeleteFileW(rs_backup.c_str());
    };
    std::wstring logdir = resolve_path(app->base, app->cfg.log_dir.empty() ? kDefaultLogDir : app->cfg.log_dir);
    ensure_dir(logdir);
    std::wstring cmd = build_play_command(app->base, app->cfg);
    std::wstring library_dir = export_dir_path(app);
    // Pass the resolved runtime home to OpenWatch and the injected overlay.
    std::vector<wchar_t> env = build_openwatch_child_env(app->base, state, library_dir);

    HANDLE job = CreateJobObjectW(nullptr, nullptr);
    if (!job) {
        rollback_render_scale();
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
        rollback_render_scale();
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
    app->renderScaleBackup = rsb;
    app->renderScaleForced = true;
    app->renderScaleGameSeen = false;
    app->renderScaleRecoveryChecked = true;
    app->renderScaleFromDisk = false;
    return true;
}

void restore_render_scale_now(App* app, const wchar_t* why) {
    if (!app || !app->renderScaleForced) return;
    RenderScaleSettingsResult rr;
    if (restore_render_scale_at(app->renderScaleBackup, rr)) {
        DeleteFileW(render_scale_backup_path(app->base).c_str());
        app->renderScaleForced = false;
        app->renderScaleGameSeen = false;
        app->renderScaleFromDisk = false;
        app->footer_note = std::wstring(L"Render scale restored (") + (why ? why : L"exit") + L")";
    } else {
        // Keep the backup file and App state so recovery can retry/next start.
        app->renderScaleGameSeen = false;
        app->footer_note = L"Render scale restore failed (backup kept): " +
                           (rr.error.empty() ? render_scale_backup_path(app->base) : rr.error);
    }
}

void recover_render_scale_backup(App* app, bool game_running) {
    if (!app || app->renderScaleRecoveryChecked) return;
    app->renderScaleRecoveryChecked = true;
    if (app->renderScaleForced) return;
    const std::wstring bp = render_scale_backup_path(app->base);
    if (!file_exists(bp)) return;
    RenderScaleBackup backup;
    std::wstring err;
    if (!read_render_scale_backup_file(bp, backup, err)) {
        app->footer_note = L"Render scale backup unreadable: " + bp;
        return;
    }
    if (game_running) {
        // Launcher restarted while the game from a previous session is still
        // running: remember the original snapshot and restore when it exits.
        app->renderScaleBackup = backup;
        app->renderScaleForced = true;
        app->renderScaleGameSeen = true;
        app->renderScaleFromDisk = true;
        return;
    }
    RenderScaleSettingsResult rr;
    if (restore_render_scale_at(backup, rr)) {
        DeleteFileW(bp.c_str());
        if (rr.restored) app->footer_note = L"Recovered render scale from previous session";
    } else {
        app->footer_note = L"Render scale recovery failed (backup kept): " +
                           (rr.error.empty() ? bp : rr.error);
    }
}

void stop_openwatch_child(App* app) {
    app->overlayCancel.store(true);
    if (app->overlayThread.joinable()) app->overlayThread.join();
    app->overlayCancel.store(false);
    if (app->childRunning) {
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
        if (app->overlayKind == 3) {
            app->overlayStatus = L"not injected";
            app->overlayKind = 0;
        }
    }
    restore_render_scale_now(app, L"session stop");
}

void join_overlay_thread(App* app) {
    app->overlayCancel.store(true);
    if (app->overlayThread.joinable()) app->overlayThread.join();
    app->overlayCancel.store(false);
}

void start_overlay_injector(App* app) {
    join_overlay_thread(app);
    if (!app->cfg.overlay_enabled) {
        app->overlayStatus = L"disabled in config (overlay_enabled=false)";
        app->overlayKind = 0;
        return;
    }
    std::wstring gname = game_exe_name(app->cfg);
    if (gname.empty()) return;
    bool found = false;
    std::wstring dll = resolve_overlay_dll(app->base, app->cfg, &found);
    if (!found || dll.empty()) {
        log_overlay_inject(app->base, L"skip: overlay DLL not found (expected " + dll + L")");
        app->footer_note = L"Overlay skipped: DLL not found";
        app->overlayStatus = L"DLL not found: " + dll;
        app->overlayKind = 2;
        return;
    }
    std::wstring base = app->base;
    int wait_ms = app->cfg.overlay_wait_ms;
    app->overlayCancel.store(false);
    app->footer_note = L"Overlay: waiting for " + gname + L"...";
    app->overlayStatus = L"waiting for " + gname + L"…";
    app->overlayKind = 3;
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

void start_manual_overlay_inject(App* app) {
    if (app->overlayWorking) return;
    if (!app->gameRunning || app->gamePid == 0) {
        app->overlayStatus = L"not injected (game is not running)";
        app->overlayKind = 2;
        refresh_ui(app);
        return;
    }
    join_overlay_thread(app);
    bool found = false;
    std::wstring dll = resolve_overlay_dll(app->base, app->cfg, &found);
    if (!found || dll.empty()) {
        app->overlayStatus = L"DLL not found: " + dll;
        app->overlayKind = 2;
        log_overlay_inject(app->base, L"full-suite live skip: overlay DLL not found (expected " + dll +
                                          L") risk=accepted");
        refresh_ui(app);
        return;
    }
    DWORD pid = app->gamePid;
    std::wstring gname = game_exe_name(app->cfg);
    if (gname.empty()) gname = L"mygame.exe";
    std::wstring base = app->base;
    app->overlayWorking = true;
    app->liveInjectRiskNote = L"Live injection used — experimental, unsupported; you accepted full responsibility.";
    app->overlayStatus = L"injecting iris Full Suite into " + gname + L" (PID " + std::to_wstring(pid) + L")…";
    app->overlayKind = 3;
    log_overlay_inject(base, L"full-suite live inject requested pid=" + std::to_wstring(pid) + L" dll=" + dll +
                                  L" risk=accepted");
    app->overlayThread = std::thread([app, pid, dll, base, gname]() {
        InjectResult ir = inject_dll(pid, dll);
        std::wstring pre;
        for (size_t i = 0; i < ir.preloaded.size(); ++i) pre += (i ? L"," : L"") + ir.preloaded[i];
        std::wstring msg;
        if (ir.ok) {
            msg = ir.already_loaded ? (L"iris Full Suite already loaded (PID " + std::to_wstring(pid) + L")")
                                    : (L"iris Full Suite loaded (PID " + std::to_wstring(pid) + L")");
            log_overlay_inject(base, L"full-suite live ok pid=" + std::to_wstring(pid) + L" dll=" + dll +
                                          (ir.already_loaded ? L" already_loaded=true" : L"") +
                                          (pre.empty() ? L"" : L" preloaded=" + pre) + L" risk=accepted");
        } else {
            msg = L"iris Full Suite injection FAILED (PID " + std::to_wstring(pid) + L"): " + utf8_to_wide(ir.error);
            log_overlay_inject(base, L"full-suite live failed pid=" + std::to_wstring(pid) + L" dll=" + dll +
                                          (pre.empty() ? L"" : L" preloaded=" + pre) +
                                          L" error=" + utf8_to_wide(ir.error) + L" risk=accepted");
        }
        {
            std::lock_guard<std::mutex> lk(app->overlayMu);
            app->overlayMsg = msg;
        }
        if (app->hwnd) PostMessageW(app->hwnd, WM_APP_OVERLAY_DONE, 0, 0);
    });
    refresh_ui(app);
}

// ===========================================================================
// Worker threads
// ===========================================================================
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
    if (!app->cfg.auto_monitor || app->jobs.busy() || !app->gameRunning) return;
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
    app->statusCapture = L"Capture: auto-capturing " + m + L" …";
    start_capture_worker(app, false, app->gamePid, app->ctlPollAddr);
}

void start_scan_worker(App* app, DWORD pid) {
    if (app->jobs.busy()) return;
    ensure_anim_timer(app);
    std::wstring gname = game_exe_name(app->cfg);
    app->jobs.submit(JobKind::ControllerScan, [app, pid, gname](JobContext& ctx) {
        WorkerOutcome o;
        o.op = 1;
        o.pid = pid;
        Target t;
        std::wstring err;
        if (!t.open(pid, gname, &err)) {
            o.attach_error = wide_to_utf8(err);
            ctx.add_item("scan", gname.empty() ? L"Game memory" : gname, false, err);
            finish_worker(app, std::move(o));
            return;
        }
        o.game_present = true;
        o.base = t.base;
        o.scan_performed = true;
        o.ctl_addrs = scan_controllers(t, o.scan, app->jobs.cancel_flag());
        ControllerInfo info;
        uint64_t addr = 0;
        bool found = choose_controller(t, o.ctl_addrs, info, addr);
        if (found) fill_from_info(o, info, addr);
        ctx.add_item("controller", L"Controller scan", found,
                     found ? utf8_to_wide(info.kind) : std::wstring(L"no ReplayController found"));
        finish_worker(app, std::move(o));
    });
}

void start_capture_worker(App* app, bool scan_first, DWORD known_pid, uint64_t known_ctl) {
    if (app->jobs.busy()) return;
    ensure_anim_timer(app);
    Config cfg = app->cfg;  // snapshot before spawning worker (UI may mutate cfg)
    std::wstring gname = game_exe_name(cfg);
    app->jobs.submit(JobKind::Capture, [app, scan_first, known_pid, known_ctl, gname, cfg](JobContext& ctx) {
        WorkerOutcome o;
        o.op = 2;
        auto pids = gname.empty() ? std::vector<DWORD>() : find_processes(gname);
        DWORD pid = pids.empty() ? 0 : pids[0];
        if (pid == 0) {
            o.message = gname.empty() ? L"game executable is not configured (set game_path in config.json)"
                                      : (gname + L" is not running");
            ctx.add_item("capture", L"Capture", false, o.message);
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
            ctx.add_item("capture", L"Capture", false, o.message);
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
            o.ctl_addrs = scan_controllers(t, o.scan, app->jobs.cancel_flag());
            have = choose_controller(t, o.ctl_addrs, info, addr);
        }
        if (!have) {
            o.message = L"no ReplayController found";
            ctx.add_item("capture", L"Capture", false, o.message);
            finish_worker(app, std::move(o));
            return;
        }
        fill_from_info(o, info, addr);
        if (info.kind != "http-chunks") {
            o.message = L"replay is not a streamed server replay (" + utf8_to_wide(info.kind) + L"); nothing to capture";
            ctx.add_item("capture", L"Capture", false, o.message);
            finish_worker(app, std::move(o));
            return;
        }
        CaptureInput ci;
        ci.cfg = &cfg;
        ci.match_id = info.match_id;
        ci.runtime_manifest = &info.manifest;
        ci.live_chunks = &info.chunks;
        ci.mem = &t;
        ci.game_pid = pid;
        ci.timeout_s = cfg.http_timeout_s;
        ci.retries = cfg.http_retries;
        ci.retry_delay_s = cfg.http_retry_delay_s;
        ci.cancel = app->jobs.cancel_flag();
        ci.progress = [app](const std::wstring& s) { app->post_progress(s); };
        o.cap = capture_replay(ci);
        o.has_capture = true;
        o.match_id = o.cap.match_id;
        ctx.add_item(o.match_id.empty() ? "capture" : o.match_id, L"Capture", o.cap.ok, utf8_to_wide(o.cap.error));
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
    if (app->jobs.busy()) return;
    ensure_anim_timer(app);
    std::wstring state = join_path(app->base, L"state");
    std::wstring out = export_dir_path(app);
    app->jobs.submit(JobKind::LocalHarvest, [app, state, out, force](JobContext& ctx) {
        WorkerOutcome o;
        o.op = 5;
        o.has_harvest = true;
        o.harvest = harvest_local_replays(state, out, force, app->jobs.cancel_flag(),
                                          [app](const std::wstring& s) { app->post_progress(s); });
        for (const auto& it : o.harvest.items) {
            bool ok = it.status != "failed";
            bool skipped = it.status == "skipped";
            ctx.add_item(it.match_id, utf8_to_wide(it.dest_file.empty() ? it.source_file : it.dest_file), ok,
                         utf8_to_wide(it.error), skipped);
        }
        if (!o.harvest.ok && !o.harvest.error.empty()) ctx.set_summary(L"Local harvest failed: " + utf8_to_wide(o.harvest.error));
        finish_worker(app, std::move(o));
    });
}

void start_extract_recording_worker(App* app, const std::string& match_id) {
    if (app->jobs.busy()) return;
    ensure_anim_timer(app);
    std::wstring state = state_dir_path(app);
    std::wstring out = export_dir_path(app);
    app->detailsStatus = L"Extracting recording to library…";
    app->detailsStatusKind = 0;
    refresh_ui(app);
    app->jobs.submit(JobKind::LocalHarvest, [app, state, out, match_id](JobContext& ctx) {
        WorkerOutcome o;
        o.op = 5;
        o.has_harvest = true;
        o.harvest_single = true;
        o.harvest_select_key = utf8_to_wide(match_id) + L"\\replay.prp";
        o.harvest = harvest_local_replays(state, out, false, app->jobs.cancel_flag(),
                                          [app](const std::wstring& s) { app->post_progress(s); }, match_id);
        for (const auto& it : o.harvest.items) {
            bool ok = it.status != "failed";
            bool skipped = it.status == "skipped";
            ctx.add_item(it.match_id, utf8_to_wide(it.dest_file.empty() ? it.source_file : it.dest_file), ok,
                         utf8_to_wide(it.error), skipped);
        }
        if (!o.harvest.ok && !o.harvest.error.empty())
            ctx.set_summary(L"Extract failed: " + utf8_to_wide(o.harvest.error));
        finish_worker(app, std::move(o));
    });
}

void auto_harvest_if_needed(App* app) {
    if (!app->cfg.harvest_local_auto) return;
    if (app->jobs.busy()) return;
    std::wstring idx = join_path(join_path(join_path(state_dir_path(app), L"local"), L"replays"), L"index.json");
    uint64_t mt = 0, sz = 0;
    if (!index_signature(idx, mt, sz)) return;
    if (app->haveHarvestSig && app->harvestSigMtime == mt && app->harvestSigSize == sz) return;
    app->haveHarvestSig = true;
    app->harvestSigMtime = mt;
    app->harvestSigSize = sz;
    app->statusHarvest = L"Local replays: harvesting new finished replays …";
    start_harvest_worker(app, false);
}

void start_live_scan_worker(App* app) {
    if (app->jobs.busy()) return;
    ensure_anim_timer(app);
    DWORD pid = app->gamePid;
    std::wstring gname = game_exe_name(app->cfg);
    std::wstring extra = app->cfg.replay_root;
    app->liveScanStatus = L"Scanning game memory (read-only)…";
    app->liveScanInfo = L"Scanning game memory (read-only)…";
    app->liveScanKind = 1;
    app->liveHarvestText.clear();
    app->liveHarvestKind = 0;
    refresh_ui(app);
    app->jobs.submit(JobKind::LiveScan, [app, pid, gname, extra](JobContext& ctx) {
        WorkerOutcome o;
        o.op = 6;
        o.pid = pid;
        o.has_live_scan = true;
        LiveScanOptions opt;
        opt.pid = pid;
        opt.module_name = gname;
        if (!extra.empty()) opt.extra_roots.push_back(extra);
        opt.probe_timeout_ms = 3000;
        opt.cancel = app->jobs.cancel_flag();
        opt.progress = [app](const std::wstring& s) { app->post_progress(s); };
        o.live_scan = scan_live_replays(opt);
        if (o.live_scan.ok) {
            for (const auto& m : o.live_scan.matches) {
                bool ok = m.verified || m.status == "expired";
                ctx.add_item(m.match_id, utf8_to_wide(m.match_id), ok,
                             utf8_to_wide(m.verified ? m.root : (m.error.empty() ? m.status : m.error)),
                             !ok);
            }
        } else if (!o.live_scan.cancelled) {
            ctx.add_item("scan", L"Live scan", false, utf8_to_wide(o.live_scan.error));
        }
        finish_worker(app, std::move(o));
    });
}

void start_strict_harvest_worker(App* app, const std::string& match, const std::wstring& root, bool from_replays) {
    if (app->jobs.busy()) return;
    ensure_anim_timer(app);
    std::wstring out = export_dir_path(app);
    double timeout = app->cfg.live_harvest_timeout_s;
    DWORD game_pid = app->gamePid;
    app->pendingHarvestFromReplays = from_replays;
    app->pendingHarvestKey = utf8_to_wide(match) + L"\\replay.prp";
    if (from_replays) {
        app->detailsStatus = L"Starting strict harvest…";
        app->detailsStatusKind = 0;
    } else {
        app->liveHarvestText = L"Starting strict harvest…";
        app->liveHarvestKind = 1;
        app->liveHarvestChunks = 0;
    }
    refresh_ui(app);
    app->jobs.submit(JobKind::StrictHarvest, [app, match, root, out, timeout, game_pid](JobContext& ctx) {
        WorkerOutcome o;
        o.op = 7;
        o.pid = game_pid;
        o.match_id = match;
        o.has_strict = true;
        StrictHarvestInput hi;
        hi.match_id = match;
        hi.root = root;
        hi.out_dir = out;
        hi.chunk_timeout_s = 10;
        hi.retries = 2;
        hi.retry_delay_s = 0.5;
        hi.overall_timeout_s = timeout > 0.0 ? timeout : 0.0;
        hi.cancel = app->jobs.cancel_flag();
        hi.progress = [app](const std::wstring& s) { app->post_progress(s); };
        o.strict = harvest_replay_strict(hi);
        JobItemOutcome item;
        item.id = match;
        item.label = utf8_to_wide(o.strict.prp_file.empty() ? match : o.strict.prp_file);
        item.ok = o.strict.ok;
        item.cancelled = o.strict.cancelled;
        item.message = o.strict.ok ? std::wstring() : utf8_to_wide(o.strict.error);
        ctx.add_item(item);
        finish_worker(app, std::move(o));
    });
}

void start_live_harvest_worker(App* app) {
    if (app->jobs.busy()) return;
    if (app->liveSel < 0 || (size_t)app->liveSel >= app->liveMatches.size()) return;
    const LiveMatch& m = app->liveMatches[(size_t)app->liveSel];
    if (!m.verified || m.root.empty()) return;
    start_strict_harvest_worker(app, m.match_id, utf8_to_wide(m.root), false);
}

void start_check_live_worker(App* app, bool live_only, const ExportFile& ef, const std::string& match,
                             const std::wstring& root, const std::wstring& key) {
    if (app->jobs.busy()) return;
    ensure_anim_timer(app);
    app->checkLiveOnly = live_only;
    app->checkLiveMatch = match;
    app->checkLiveKey = key;
    app->checkLiveRoot = root;
    app->detailsStatus = L"Checking live origin…";
    app->detailsStatusKind = 0;
    refresh_ui(app);
    std::wstring out = export_dir_path(app);
    app->jobs.submit(JobKind::CheckLive, [app, live_only, ef, match, root, key, out](JobContext& ctx) {
        WorkerOutcome o;
        o.op = 8;
        o.has_check_live = true;
        o.check_live_only = live_only;
        o.check_live_match = match;
        o.check_live_key = key;
        o.check_live_root = root;
        if (live_only) o.check_live = check_live_url(root, match, 3000);
        else o.check_live = check_live_entry(out, ef, root, 3000);
        ctx.add_item(match, utf8_to_wide(match), o.check_live.ok,
                     o.check_live.ok ? utf8_to_wide(o.check_live.status) : utf8_to_wide(o.check_live.error));
        finish_worker(app, std::move(o));
    });
}

void start_add_demo_worker(App* app, const std::vector<std::wstring>& paths, bool import_offline, bool allow_running) {
    if (paths.empty()) return;
    if (app->jobs.busy()) return;
    ensure_anim_timer(app);
    std::wstring base = app->base;
    Config cfg = app->cfg;
    std::wstring out = export_dir_path(app);
    std::wstring state = state_dir_path(app);
    std::wstring account = cfg.account;
    app->statusImportKind = 0;
    app->statusImport = L"Adding " + std::to_wstring(paths.size()) + (paths.size() == 1 ? L" demo" : L" demos") +
                        L" to library…";
    refresh_ui(app);
    app->jobs.submit(JobKind::AddDemo, [app, paths, import_offline, allow_running, base, cfg, out, state, account](
                                           JobContext& ctx) {
        WorkerOutcome o;
        o.op = 9;
        o.has_add_demo = true;
        for (size_t i = 0; i < paths.size(); ++i) {
            const auto& p = paths[i];
            AddDemoOptions opt;
            opt.import_to_offline = import_offline;
            opt.state_dir = state;
            opt.account = account;
            opt.allow_running = allow_running;
            AddDemoResult r = add_demo_to_library(out, p, opt, base, cfg);
            bool skipped = r.ok && r.duplicate && r.duplicate_identical;
            ctx.add_item(wide_to_utf8(p), r.ok ? (r.display_name.empty() ? file_name(p) : r.display_name) : file_name(p),
                         r.ok, r.ok ? std::wstring() : utf8_to_wide(r.error), skipped);
            o.add_demo_results.push_back(std::move(r));
        }
        finish_worker(app, std::move(o));
    });
}

void start_play_prep_worker(App* app) {
    if (app->jobs.busy()) return;
    app->prepProgress.clear();
    ensure_anim_timer(app);
    std::wstring state = state_dir_path(app);
    std::wstring base = app->base;
    Config cfg = app->cfg;  // snapshot before spawning worker
    std::wstring gpath = effective_game_path(cfg);
    app->jobs.submit(JobKind::Prep, [app, state, base, cfg, gpath](JobContext& ctx) {
        WorkerOutcome o;
        o.op = 4;
        o.has_prep = true;
        o.prep = ensure_openwatch_first_run(
            base, cfg, state, gpath, [app](const std::wstring& s) { app->post_progress(s); },
            app->jobs.cancel_flag());
        ctx.add_item("prep", L"OpenWatch first-run preparation", o.prep.ok, utf8_to_wide(o.prep.error));
        finish_worker(app, std::move(o));
    });
}

// ===========================================================================
// User actions
// ===========================================================================
void on_play_offline(App* app) {
    std::wstring gpath = effective_game_path(app->cfg);
    std::wstring gname = game_exe_name(app->cfg);
    auto notice = [&](int kind, const std::wstring& s) {
        app->statusImportKind = kind;
        app->statusImport = s;
    };
    if (gpath.empty()) {
        app->footer_note = L"Play Offline failed: game_path not set";
        notice(2, L"Game executable is not configured. Set game_path in config.json or pass --set-game PATH.");
        refresh_ui(app);
        return;
    }
    if (!file_exists(gpath)) {
        app->footer_note = L"Play Offline failed: game exe missing";
        notice(2, L"Game executable not found: " + gpath + L" — set game_path with --set-game PATH.");
        refresh_ui(app);
        return;
    }
    auto pids = find_processes(gname);
    if (!pids.empty()) {
        app->footer_note = L"Play Offline refused: " + gname + L" already running";
        notice(2, gname + L" is already running (PID " + std::to_wstring(pids[0]) +
                       L"). Close it first — Play Offline refuses to launch a second game.");
        refresh_ui(app);
        return;
    }
    if (app->childRunning) {
        notice(0, L"OpenWatch is already running (started by iris).");
        refresh_ui(app);
        return;
    }
    auto owp = find_processes(L"openwatch.exe");
    if (!owp.empty()) {
        app->footer_note = L"Play Offline refused: openwatch.exe already running";
        notice(2, L"An OpenWatch server is already running (openwatch.exe PID " + std::to_wstring(owp[0]) +
                       L"). Stop it before Play Offline so the isolated offline ports stay free.");
        refresh_ui(app);
        return;
    }
    OpenwatchPaths ow = openwatch_paths(app);
    if (!file_exists(ow.exe)) {
        app->footer_note = L"Play Offline failed: OpenWatch missing";
        notice(2, L"OpenWatch binary not found: " + ow.exe + L" — reinstall or run the installer.");
        refresh_ui(app);
        return;
    }
    if (!dir_exists(ow.dir)) {
        app->footer_note = L"Play Offline failed: OpenWatch missing";
        notice(2, L"OpenWatch working directory not found: " + ow.dir);
        refresh_ui(app);
        return;
    }
    std::wstring state = state_dir_path(app);
    bool profile_ok = openwatch_profile_ready(state) && profile_matches_game(state, gpath);
    if (!profile_ok || !openwatch_data_ready(state)) {
        app->footer_note = L"Preparing OpenWatch first-run data…";
        app->statusImportKind = 0;
        app->statusImport = profile_ok ? L"Preparing OpenWatch data (first run, a few minutes)…"
                                       : L"Preparing OpenWatch client profile…";
        app->prepProgress = app->statusImport;
        start_play_prep_worker(app);
        refresh_ui(app);
        return;
    }
    // Sync complete library demos into the offline store before the server starts.
    SyncOfflineResult sr = sync_library_to_offline_store(app->base, app->cfg, state, export_dir_path(app), true, app->cfg.account);
    std::wstring err;
    if (!start_openwatch_child(app, err)) {
        app->footer_note = L"Play Offline failed";
        notice(2, err);
        refresh_ui(app);
        return;
    }
    app->footer_note.clear();
    std::wstring started = L"OpenWatch started (PID " + std::to_wstring(app->childPid) + L") — waiting for the game…";
    if (app->cfg.play_21_9) {
        Play219Resolution r = pick_play_21_9_resolution(GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN));
        started += L" | 21:9 settings: Windowed " + std::to_wstring(r.width) + L"x" + std::to_wstring(r.height);
    }
    if (sr.added > 0) started += L" · synced " + std::to_wstring(sr.added) + L" demo(s) to Play Offline";
    if (sr.skipped_running && !sr.skipped_reason.empty())
        started += L" · sync skipped: " + truncate_text(utf8_to_wide(sr.skipped_reason), 90);
    notice(1, started);
    start_overlay_injector(app);
    refresh_file_list(app, L"", false);
    refresh_ui(app);
}

void on_capture_clicked(App* app) {
    if (app->jobs.busy()) return;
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
    app->statusCapture = L"Capture: scanning memory + capturing (read-only)…";
    start_capture_worker(app, true, 0, 0);
    refresh_ui(app);
}

void on_harvest_clicked(App* app) {
    if (app->jobs.busy()) return;
    std::wstring idx = join_path(join_path(join_path(state_dir_path(app), L"local"), L"replays"), L"index.json");
    uint64_t mt = 0, sz = 0;
    if (index_signature(idx, mt, sz)) {
        app->haveHarvestSig = true;
        app->harvestSigMtime = mt;
        app->harvestSigSize = sz;
    }
    app->footer_note.clear();
    app->statusHarvest = L"Local replays: harvesting state\\local\\replays …";
    start_harvest_worker(app, false);
    refresh_ui(app);
}

void open_replays_folder(App* app) {
    std::wstring dir = export_dir_path(app);
    ensure_dir(dir);
    ShellExecuteW(app->hwnd, L"open", dir.c_str(), nullptr, nullptr, SW_SHOWNORMAL);
}

void play_in_editor(App* app) {
    std::wstring exe = editor_exe_path(app);
    if (app->cfg.editor_exe.empty() || !file_exists(exe)) {
        app->statusImportKind = 2;
        app->statusImport = L"Play in Editor: no editor configured. Set \"editor_exe\" in config.json.";
        refresh_ui(app);
        return;
    }
    const ReplayRow* row = selected_row(app);
    if (!row || row->live_only || row->store_only || row->entry.file.partial || row->entry.file.full_path.empty()) {
        app->statusImportKind = 2;
        app->statusImport = L"Play in Editor: select a complete library replay first.";
        refresh_ui(app);
        return;
    }
    std::wstring prp = row->entry.file.full_path;
    std::wstring params = L"\"" + prp + L"\"";
    ShellExecuteW(app->hwnd, L"open", exe.c_str(), params.c_str(), app->base.c_str(), SW_SHOWNORMAL);
}

void open_in_explorer_select(const std::wstring& path) {
    std::wstring params = L"/select,\"" + path + L"\"";
    ShellExecuteW(nullptr, L"open", L"explorer.exe", params.c_str(), nullptr, SW_SHOWNORMAL);
}

// ---- Modern Explorer-style Common Item Dialogs (IFileOpenDialog COM) --------
// OleInitialize/CoUninitialize bracket every dialog; cancellation returns empty
// results and is treated as a graceful no-op by callers.
struct ComDialogScope {
    bool uninit = false;
    ComDialogScope() {
        HRESULT hr = OleInitialize(nullptr);
        if (SUCCEEDED(hr)) {
            uninit = true;
        } else if (hr == RPC_E_CHANGED_MODE) {
            // Already initialized on this thread with another model; dialogs still work.
        }
    }
    ~ComDialogScope() {
        if (uninit) OleUninitialize();
    }
};

std::vector<std::wstring> pick_demo_files(App* app) {
    std::vector<std::wstring> out;
    ComDialogScope com;
    IFileOpenDialog* dlg = nullptr;
    HRESULT hr = CoCreateInstance(CLSID_FileOpenDialog, nullptr, CLSCTX_INPROC_SERVER, IID_PPV_ARGS(&dlg));
    if (SUCCEEDED(hr) && dlg) {
        DWORD opts = 0;
        if (SUCCEEDED(dlg->GetOptions(&opts)))
            dlg->SetOptions(opts | FOS_ALLOWMULTISELECT | FOS_FILEMUSTEXIST | FOS_FORCEFILESYSTEM |
                            FOS_PATHMUSTEXIST | FOS_NOCHANGEDIR);
        dlg->SetTitle(L"Choose replay .prp files");
        COMDLG_FILTERSPEC types[] = {{L"Replay files (*.prp)", L"*.prp"}, {L"All files (*.*)", L"*.*"}};
        dlg->SetFileTypes(ARRAYSIZE(types), types);
        dlg->SetFileTypeIndex(1);
        dlg->SetDefaultExtension(L"prp");
        hr = dlg->Show(app->hwnd);
        if (SUCCEEDED(hr)) {
            IShellItemArray* items = nullptr;
            if (SUCCEEDED(dlg->GetResults(&items)) && items) {
                DWORD count = 0;
                if (SUCCEEDED(items->GetCount(&count))) {
                    for (DWORD i = 0; i < count; ++i) {
                        IShellItem* item = nullptr;
                        if (FAILED(items->GetItemAt(i, &item)) || !item) continue;
                        PWSTR path = nullptr;
                        if (SUCCEEDED(item->GetDisplayName(SIGDN_FILESYSPATH, &path)) && path) {
                            out.push_back(path);
                            CoTaskMemFree(path);
                        }
                        item->Release();
                    }
                }
                items->Release();
            }
        }
        dlg->Release();
    }
    return out;
}

std::wstring pick_folder_dialog(App* app, const wchar_t* title) {
    std::wstring out;
    ComDialogScope com;
    IFileOpenDialog* dlg = nullptr;
    HRESULT hr = CoCreateInstance(CLSID_FileOpenDialog, nullptr, CLSCTX_INPROC_SERVER, IID_PPV_ARGS(&dlg));
    if (SUCCEEDED(hr) && dlg) {
        DWORD opts = 0;
        if (SUCCEEDED(dlg->GetOptions(&opts)))
            dlg->SetOptions(opts | FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST | FOS_NOCHANGEDIR);
        if (title && *title) dlg->SetTitle(title);
        hr = dlg->Show(app->hwnd);
        if (SUCCEEDED(hr)) {
            IShellItem* item = nullptr;
            if (SUCCEEDED(dlg->GetResult(&item)) && item) {
                PWSTR path = nullptr;
                if (SUCCEEDED(item->GetDisplayName(SIGDN_FILESYSPATH, &path)) && path) {
                    out = path;
                    CoTaskMemFree(path);
                }
                item->Release();
            }
        }
        dlg->Release();
    }
    return out;
}

void on_add_demo_paths(App* app, std::vector<std::wstring> paths) {
    if (any_modal_open(app)) {
        app->statusImportKind = 2;
        app->statusImport = L"Add Demo blocked: finish or cancel the open dialog first.";
        refresh_ui(app);
        return;
    }
    if (app->jobs.busy()) return;
    std::vector<std::wstring> filtered;
    for (auto& p : paths) {
        if (p.empty()) continue;
        if (dir_exists(p) || (file_exists(p) && iequals_w(p.substr(p.size() >= 4 ? p.size() - 4 : 0), L".prp")))
            filtered.push_back(p);
    }
    if (filtered.empty()) {
        app->statusImportKind = 2;
        app->statusImport = L"Add Demo: choose .prp file(s) or a demo folder.";
        app->detailsStatus = app->statusImport;
        app->detailsStatusKind = 2;
        refresh_ui(app);
        return;
    }
    app->footer_note.clear();
    start_add_demo_worker(app, filtered, false, false);
}

void finish_export_bundle(App* app, const ExportBundleResult& br, const std::wstring& key) {
    if (br.ok) {
        app->statusImportKind = 1;
        if (br.outcome == "keep-both") {
            app->statusImport = L"Bundle exported (kept both — existing bundle untouched): \"" + br.display_name + L"\" → " +
                               br.bundle_dir;
            app->detailsStatus = L"Bundle exported to " + br.bundle_dir + L" (kept both)";
        } else if (br.outcome == "replaced") {
            app->statusImport = L"Bundle exported (replaced existing bundle): \"" + br.display_name + L"\" → " + br.bundle_dir;
            app->detailsStatus = L"Bundle exported to " + br.bundle_dir + L" (replaced existing)";
        } else {
            app->statusImport = L"Bundle exported: \"" + br.display_name + L"\" → " + br.bundle_dir;
            app->detailsStatus = L"Bundle exported to " + br.bundle_dir;
        }
        app->detailsStatusKind = 1;
    } else if (br.cancelled) {
        app->statusImportKind = 0;
        app->statusImport = L"Bundle export cancelled — existing bundle untouched.";
        app->detailsStatus = app->statusImport;
        app->detailsStatusKind = 0;
    } else {
        app->statusImportKind = 2;
        app->statusImport = L"Export Bundle failed: " + utf8_to_wide(br.error);
        app->detailsStatus = app->statusImport;
        app->detailsStatusKind = 2;
    }
    if (br.ok) {
        log_activity(app, ActivitySeverity::Success, "export",
                     L"Bundle exported (" + utf8_to_wide(br.outcome.empty() ? "success" : br.outcome) + L"): \"" +
                         br.display_name + L"\"",
                     br.bundle_dir);
    } else if (br.cancelled) {
        log_activity(app, ActivitySeverity::Warning, "export", L"Bundle export cancelled — existing bundle untouched",
                     br.destination_root);
    } else {
        log_activity(app, ActivitySeverity::Error, "export", L"Export Bundle failed", utf8_to_wide(br.error));
    }
    refresh_file_list(app, key, false);
    refresh_ui(app);
}

void execute_export_bundle(App* app, ExportCollisionPolicy policy) {
    ExportBundleOptions opt;
    opt.policy = policy;
    ExportBundleResult br =
        export_replay_bundle_ex(export_dir_path(app), app->exportPendingFile, app->exportPendingDest, opt);
    std::wstring key = app->exportPendingKey;
    app->exportCollisionModal = false;
    app->exportCollisionStage = 0;
    finish_export_bundle(app, br, key);
}

void on_export_bundle_clicked(App* app) {
    if (app->jobs.busy()) return;
    const ReplayRow* row = selected_row(app);
    if (!row || row->live_only || row->store_only || row->entry.file.partial) {
        app->statusImportKind = 2;
        app->statusImport = L"Export Bundle: select a complete library replay first.";
        refresh_ui(app);
        return;
    }
    ReplayRow copy = *row;
    std::wstring dest = pick_folder_dialog(app, L"Choose folder to export bundle into");
    if (dest.empty()) return;
    ExportBundleResult pf = preflight_export_bundle(export_dir_path(app), copy.entry.file, dest);
    if (!pf.ok) {
        app->statusImportKind = 2;
        app->statusImport = L"Export Bundle failed: " + utf8_to_wide(pf.error);
        app->detailsStatus = app->statusImport;
        app->detailsStatusKind = 2;
        refresh_file_list(app, copy.key, false);
        refresh_ui(app);
        return;
    }
    app->exportPendingFile = copy.entry.file;
    app->exportPendingDest = dest;
    app->exportPendingKey = copy.key;
    app->exportPendingName = copy.entry.meta.display_name;
    app->exportPendingSanitized = pf.sanitized_name;
    app->exportPendingExisting = pf.collided_with;
    app->exportPendingReason = utf8_to_wide(pf.collision_reason);
    if (pf.collision) {
        app->exportCollisionModal = true;
        app->exportCollisionStage = 0;
        app->focusAct = ACT_EXPORT_KEEP_BOTH;
        app->focusParam = 0;
        app->focusVisible = true;
        app->hoverAct = 0;
        app->hoverParam = 0;
        app->pressAct = 0;
        app->pressParam = 0;
        refresh_ui(app);
        UpdateWindow(app->hwnd);
        return;
    }
    execute_export_bundle(app, ExportCollisionPolicy::KeepBoth);
}

void on_open_selected_folder(App* app) {
    std::wstring dir = export_dir_path(app);
    const ReplayRow* row = selected_row(app);
    if (row && row->store_only) {
        dir = join_path(join_path(state_dir_path(app), L"local"), L"replays");
    } else if (row && !row->live_only) {
        if (!row->entry.file.folder.empty()) dir = row->entry.file.folder;
        else dir = parent_dir(row->entry.file.full_path);
    }
    ensure_dir(dir);
    ShellExecuteW(app->hwnd, L"open", dir.c_str(), nullptr, nullptr, SW_SHOWNORMAL);
}

void on_check_live_clicked(App* app) {
    if (app->jobs.busy()) return;
    const ReplayRow* row = selected_row(app);
    if (!row) return;
    if (row->store_only) {
        app->detailsStatus = L"Check Live: this recording has no live origin.";
        app->detailsStatusKind = 2;
        refresh_ui(app);
        return;
    }
    if (row->live_only) {
        if (row->live.root.empty()) {
            app->detailsStatus = L"Check Live: no live root known for this replay.";
            app->detailsStatusKind = 2;
            refresh_ui(app);
            return;
        }
        start_check_live_worker(app, true, ExportFile{}, row->live.match_id, utf8_to_wide(row->live.root), row->key);
    } else {
        if (!row->entry.meta.live_origin.present || row->entry.meta.live_origin.root.empty()) {
            app->detailsStatus = L"Check Live: this replay has no live origin.";
            app->detailsStatusKind = 2;
            refresh_ui(app);
            return;
        }
        if (is_local_offline_root(row->entry.meta.live_origin.root)) {
            app->detailsStatus = L"Check Live: local Play Offline source is not a live server.";
            app->detailsStatusKind = 0;
            refresh_ui(app);
            return;
        }
        start_check_live_worker(app, false, row->entry.file, row->entry.meta.match_id,
                                utf8_to_wide(row->entry.meta.live_origin.root), row->key);
    }
}

void on_harvest_selected_clicked(App* app) {
    if (app->jobs.busy()) return;
    const ReplayRow* row = selected_row(app);
    if (!row) return;
    if (row->store_only) {
        app->detailsStatus = L"Harvest Replay: use Extract to Library for a Play Offline recording.";
        app->detailsStatusKind = 0;
        refresh_ui(app);
        return;
    }
    if (row->live_only) {
        if (!row->live.verified || row->live.root.empty()) return;
        start_strict_harvest_worker(app, row->live.match_id, utf8_to_wide(row->live.root), true);
    } else {
        if (!row->entry.meta.live_origin.present || row->entry.meta.live_origin.root.empty()) {
            app->detailsStatus = L"Harvest Replay: this replay has no live origin.";
            app->detailsStatusKind = 2;
            refresh_ui(app);
            return;
        }
        if (is_local_offline_root(row->entry.meta.live_origin.root)) {
            app->detailsStatus = L"Harvest Replay: local Play Offline source is not a live server.";
            app->detailsStatusKind = 0;
            refresh_ui(app);
            return;
        }
        std::string match = row->entry.meta.match_id;
        if (!is_match_id(match)) match = row->entry.meta.live_origin.match_id;
        if (!is_match_id(match)) {
            app->detailsStatus = L"Harvest Replay: invalid match id.";
            app->detailsStatusKind = 2;
            refresh_ui(app);
            return;
        }
        start_strict_harvest_worker(app, match, utf8_to_wide(row->entry.meta.live_origin.root), true);
    }
}

void on_extract_recording_clicked(App* app) {
    if (app->jobs.busy()) return;
    const ReplayRow* row = selected_row(app);
    if (!row || !row->store_only) {
        app->detailsStatus = L"Extract to Library: select a Play Offline recording first.";
        app->detailsStatusKind = 2;
        refresh_ui(app);
        return;
    }
    if (!row->store_healthy) {
        app->detailsStatus = L"Extract to Library: store copy is missing or damaged.";
        app->detailsStatusKind = 2;
        refresh_ui(app);
        return;
    }
    start_extract_recording_worker(app, row->store_entry.match_id);
}

void on_tab_changed(App* app, int tab) {
    app->tab = tab;
    if (app->uiPrefs.last_tab != tab) {
        app->uiPrefs.last_tab = tab;
        save_cfg(app);
    }
    if (tab == 1) {
        // Scan once on tab entry when the game is running (never polled in the background).
        if (app->gameRunning && !(app->liveScanned && app->liveScannedPid == app->gamePid) &&
            !(app->jobs.busy() && app->jobs.kind_int() == 6)) {
            start_live_scan_worker(app);
        }
    } else if (tab == 2) {
        refresh_file_list(app);
    }
    InvalidateRect(app->hwnd, nullptr, FALSE);
}

// ===========================================================================
// Poll timer
// ===========================================================================
// The overlay runs inside the game's kill-on-close job and cannot launch
// explorer.exe from there (ShellExecute/CreateProcess return access denied).
// It queues folder-open requests here; the launcher opens them normally.
void service_overlay_open_folder(App* app) {
    if (app->base.empty()) return;
    const std::wstring req =
        join_path(join_path(app->base, L"overlay"), L"open_folder_request.txt");
    if (!file_exists(req)) return;
    std::string raw;
    if (!read_file(req, raw)) return;  // retry next poll
    while (!raw.empty() && (raw.back() == '\r' || raw.back() == '\n' ||
                            raw.back() == ' ' || raw.back() == '\t'))
        raw.pop_back();
    size_t first = 0;
    while (first < raw.size() && (raw[first] == ' ' || raw[first] == '\t')) ++first;
    raw.erase(0, first);
    if (raw.size() >= 2 && raw.front() == '"' && raw.back() == '"')
        raw = raw.substr(1, raw.size() - 2);
    if (raw.empty()) return;
    std::wstring dir = utf8_to_wide(raw);
    if (!dir.empty()) {
        ensure_dir(dir);
        ShellExecuteW(app->hwnd, L"open", dir.c_str(), nullptr, nullptr, SW_SHOWNORMAL);
        DeleteFileW(req.c_str());
    }
}

void poll_once_ui(App* app) {
    if (app->inPoll) return;
    app->inPoll = true;
    service_overlay_open_folder(app);
    auto_harvest_if_needed(app);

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
    // Crash recovery for a leftover render-scale backup (restore when the game
    // is not running; remember and restore on exit when it is).
    recover_render_scale_backup(app, running);
    if (app->renderScaleForced) {
        if (running) {
            app->renderScaleGameSeen = true;
        } else if (app->renderScaleGameSeen || !app->childRunning) {
            restore_render_scale_now(app, L"game exit");
        }
    }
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
        // Live Game state follows the running game instance.
        app->liveMatches.clear();
        app->liveRoots.clear();
        app->liveSel = -1;
        app->liveScanned = false;
        app->liveScannedPid = 0;
        app->liveScanStatus.clear();
        app->liveScanInfo.clear();
        app->liveScanKind = 0;
        app->liveHarvestText.clear();
        app->liveHarvestKind = 0;
        if (app->tab == 2) refresh_file_list(app);
        if (running) {
            std::wstring e;
            if (app->pollTarget.open(pid, gname, &e)) {
                app->pollTargetOpen = true;
                app->gameBase = app->pollTarget.base;
            } else {
                app->attachError = wide_to_utf8(e);
            }
        }
        update_overlay_from_module(app);
    }

    if (!app->gameRunning) {
        update_live_lines(app);
        update_footer(app);
        compute_prep_state(app);
        InvalidateRect(app->hwnd, nullptr, FALSE);
        app->inPoll = false;
        return;
    }
    if (app->jobs.busy() || !app->pollTargetOpen) {
        update_live_lines(app);
        update_footer(app);
        compute_prep_state(app);
        InvalidateRect(app->hwnd, nullptr, FALSE);
        app->inPoll = false;
        return;
    }
    if (!app->ctlCacheValid || app->ctlAddrs.empty()) {
        // On-demand fix: never scan game memory every 5 s unless Auto-monitor is explicitly on.
        if (app->cfg.auto_monitor) {
            ULONGLONG now = GetTickCount64();
            if (now - app->lastScanTick >= 5000) {
                app->lastScanTick = now;
                update_live_lines(app);
                update_footer(app);
                start_scan_worker(app, app->gamePid);
            }
        }
    } else {
        ControllerInfo info;
        uint64_t addr = 0;
        if (choose_controller(app->pollTarget, app->ctlAddrs, info, addr)) {
            WorkerOutcome o;
            fill_from_info(o, info, addr);
            apply_summary(app, o);
        } else {
            app->ctlCacheValid = false;
            app->ctlAddrs.clear();
            app->ctlFound = false;
            app->lastScanTick = 0;
        }
    }
    update_live_lines(app);
    auto_capture_if_needed(app);
    update_footer(app);
    compute_prep_state(app);
    read_overlay_log_tail(app);
    InvalidateRect(app->hwnd, nullptr, FALSE);
    app->inPoll = false;
}

// ===========================================================================
// Worker completion
// ===========================================================================
void on_worker_done(App* app) {
    WorkerOutcome o;
    {
        std::lock_guard<std::mutex> lk(app->mu);
        o = std::move(app->outcome);
    }
    app->jobs.join();
    app->jobs.acknowledge();
    stop_anim_timer(app);
    // Log per-item job outcomes into the activity ring buffer (v1.5 drawer source).
    for (auto& n : app->jobs.drain_notifications()) {
        ActivitySeverity sev = !n.ok ? ActivitySeverity::Error
                                     : (n.cancelled ? ActivitySeverity::Warning : ActivitySeverity::Success);
        std::wstring msg = n.summary;
        if (msg.empty()) {
            size_t okc = 0, failc = 0, skipc = 0;
            for (const auto& it : n.items) {
                if (it.cancelled) ++skipc;
                else if (it.ok) ++okc;
                else ++failc;
            }
            msg = utf8_to_wide(job_kind_name(n.kind));
            if (!n.items.empty())
                msg += L": " + std::to_wstring(okc) + L" ok, " + std::to_wstring(failc) + L" failed" +
                       (skipc ? (L", " + std::to_wstring(skipc) + L" skipped") : L"");
            if (n.cancelled) msg += L" (cancelled)";
        }
        std::wstring detail;
        for (const auto& it : n.items) {
            if (it.ok && !it.skipped) continue;
            if (!detail.empty()) detail += L" · ";
            detail += it.label;
            if (!it.message.empty()) detail += L": " + it.message;
        }
        if (!n.error.empty()) {
            if (!detail.empty()) detail += L" · ";
            detail += utf8_to_wide(n.error);
        }
        log_activity(app, sev, job_kind_name(n.kind), msg, detail);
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

    if (o.has_live_scan) {
        const LiveScanResult& r = o.live_scan;
        if (r.cancelled) {
            app->liveScanKind = 0;
            app->liveScanInfo = L"Scan cancelled.";
            app->liveScanStatus.clear();
        } else if (!r.ok) {
            app->liveScanKind = 3;
            app->liveScanInfo = L"Scan failed: " + utf8_to_wide(r.error.empty() ? std::string("unknown error") : r.error);
            app->liveScanStatus.clear();
        } else if (!same_pid && app->gamePid != 0) {
            app->liveScanKind = 0;
            app->liveScanInfo = L"Game process changed during scan — scan again.";
            app->liveScanStatus.clear();
        } else {
            // Local Play Offline store roots are never live matches/rows.
            std::vector<LiveMatch> kept;
            for (const auto& m : r.matches) {
                if (m.verified && is_local_offline_root(m.root)) continue;
                kept.push_back(m);
            }
            app->liveMatches = kept;
            app->liveRoots = r.roots;
            app->liveScanned = true;
            app->liveScannedPid = r.pid;
            app->liveScanStatus.clear();
            size_t verified = 0;
            for (const auto& m : kept)
                if (m.verified) ++verified;
            std::wstring info = L"Scanned " + fmt_w(L"%.1f MB", r.mb_scanned) + L" in " + fmt_w(L"%.2f s", r.scan_sec) +
                                L" · " + std::to_wstring(kept.size()) + L" replay id" +
                                (kept.size() == 1 ? L"" : L"s") + L" · " + std::to_wstring(verified) + L" verified";
            app->liveScanInfo = info;
            app->liveScanKind = kept.empty() ? 0 : (verified > 0 ? 2 : 3);
            app->liveSel = -1;
            for (size_t i = 0; i < app->liveMatches.size(); ++i) {
                if (app->liveMatches[i].verified) {
                    app->liveSel = (int)i;
                    break;
                }
            }
            app->liveHarvestText.clear();
            app->liveHarvestKind = 0;
            app->liveScroll = 0;
            // Sync verified/expired live origins into library meta (preserves names/dates/unknown fields).
            for (const auto& lm : kept) {
                if (!lm.verified && lm.status != "expired") continue;
                if (is_local_offline_root(lm.root)) continue;
                const ReplayEntry* le = library_entry_for_match(app, lm.match_id, true);
                if (!le) continue;
                std::string root = lm.verified ? lm.root : (le->meta.live_origin.present ? le->meta.live_origin.root : lm.root);
                if (root.empty() || is_local_offline_root(root)) continue;
                set_live_origin_for_entry(export_dir_path(app), le->file, root, lm.match_id,
                                          lm.verified ? "live" : "expired", nullptr);
            }
            refresh_file_list(app);
        }
    }
    if (o.has_strict) {
        const StrictHarvestResult& r = o.strict;
        bool from_rep = app->pendingHarvestFromReplays;
        app->pendingHarvestFromReplays = false;
        std::wstring msg;
        if (r.ok) {
            msg = L"Harvest complete: " + std::to_wstring(r.decoded_chunks) + L"/" + std::to_wstring(r.total_chunks) +
                  L" chunks · " + fmt_w(L"%.2f MB", (double)r.wire_bytes / 1048576.0) + L" in " +
                  fmt_w(L"%.2f s", r.elapsed_s) + L" → " + utf8_to_wide(r.prp_file);
            if (!from_rep) {
                app->liveHarvestKind = 2;
                app->liveHarvestText = msg;
            }
            app->statusImportKind = 1;
            app->statusImport = L"Live harvest: saved " + utf8_to_wide(r.prp_file) + L" (" +
                                std::to_wstring(r.decoded_chunks) + L"/" + std::to_wstring(r.total_chunks) +
                                L" chunks, " + fmt_w(L"%.2f s", r.elapsed_s) + L")";
            refresh_file_list(app, utf8_to_wide(r.prp_file));
            if (from_rep) {
                app->detailsStatus = L"Harvest complete — saved to library (" +
                                     std::to_wstring(r.decoded_chunks) + L"/" + std::to_wstring(r.total_chunks) +
                                     L" chunks, " + fmt_w(L"%.2f s", r.elapsed_s) + L").";
                app->detailsStatusKind = 1;
            }
            if (!offline_server_running_ui(app)) {
                sync_offline_now(app, false);
                refresh_file_list(app, utf8_to_wide(r.prp_file), false);
            }
        } else if (r.cancelled) {
            if (!from_rep) {
                app->liveHarvestKind = 4;
                app->liveHarvestText = L"Harvest cancelled — no partial files were kept.";
            }
            app->statusImportKind = 0;
            app->statusImport = L"Live harvest cancelled — no partial files were kept.";
            refresh_file_list(app);
            if (from_rep) {
                app->detailsStatus = L"Harvest cancelled — no partial files were kept.";
                app->detailsStatusKind = 0;
            }
        } else {
            if (!from_rep) {
                app->liveHarvestKind = 3;
                app->liveHarvestText = L"Harvest failed: " + utf8_to_wide(r.error);
            }
            app->statusImportKind = 2;
            app->statusImport = L"Live harvest failed: " + utf8_to_wide(r.error);
            refresh_file_list(app);
            if (from_rep) {
                app->detailsStatus = L"Harvest failed: " + utf8_to_wide(r.error);
                app->detailsStatusKind = 2;
            }
        }
    }
    if (o.has_check_live) {
        const CheckLiveResult& r = o.check_live;
        std::wstring msg;
        int kind = 0;
        int stKind = 0;
        if (!r.ok) {
            msg = L"Check Live failed: " + utf8_to_wide(r.error);
            kind = 2;
            stKind = 2;
        } else if (r.expired) {
            msg = L"Check Live: EXPIRED (HTTP 404) — live_origin updated.";
            kind = 0;
            stKind = 0;
        } else {
            msg = L"Check Live: LIVE (HTTP 200) — live_origin updated.";
            kind = 1;
            stKind = 1;
        }
        if (o.check_live_only) {
            for (auto& lm : app->liveMatches) {
                if (lower_s(lm.match_id) != lower_s(r.match_id) && lower_s(lm.match_id) != lower_s(o.check_live_match))
                    continue;
                if (r.ok) {
                    if (r.expired) {
                        lm.verified = false;
                        lm.status = "expired";
                        lm.error = "manifest not found (HTTP 404)";
                    } else {
                        lm.verified = true;
                        lm.status = "verified";
                        lm.root = r.root;
                        lm.chunks = r.chunks;
                        lm.wire_bytes = r.wire_bytes;
                        lm.duration_s = r.duration_s;
                        lm.error.clear();
                    }
                }
            }
        }
        refresh_file_list(app, o.check_live_key, false);
        app->detailsStatus = msg;
        app->detailsStatusKind = kind;
        app->statusImportKind = stKind;
        app->statusImport = msg;
    }
    if (o.has_add_demo) {
        int okc = 0, dup = 0, failc = 0;
        std::wstring first_ok_key;
        std::wstring first_err;
        for (const auto& res : o.add_demo_results) {
            if (res.ok) {
                ++okc;
                if (res.duplicate) ++dup;
                if (first_ok_key.empty()) first_ok_key = res.library_rel;
            } else {
                ++failc;
                if (first_err.empty())
                    first_err = file_name(res.source_path) + L": " + utf8_to_wide(res.error);
            }
        }
        std::wstring msg = L"Add Demo: " + std::to_wstring(okc) + L" added/kept";
        if (dup) msg += L" · " + std::to_wstring(dup) + L" identical duplicate(s)";
        if (failc) {
            msg += L" · " + std::to_wstring(failc) + L" failed";
            if (!first_err.empty()) msg += L" — " + first_err;
        }
        app->statusImportKind = failc ? 2 : 1;
        app->statusImport = msg;
        app->detailsStatus = msg;
        app->detailsStatusKind = failc ? 2 : 1;
        if (okc > 0 && !offline_server_running_ui(app)) {
            sync_offline_now(app, false);
            app->detailsStatus = app->statusImport;
            refresh_file_list(app, first_ok_key, false);
        } else {
            refresh_file_list(app, first_ok_key);
        }
    }
    if (o.has_harvest) {
        const HarvestSummary& hs = o.harvest;
        if (o.harvest_single) {
            if (!hs.ok) {
                std::wstring err = utf8_to_wide(hs.error.empty() ? std::string("unknown error") : hs.error);
                app->statusHarvest = L"Extract failed: " + err;
                app->statusImportKind = 2;
                app->statusImport = L"Extract to Library failed: " + err;
                refresh_file_list(app, L"", false);
                app->detailsStatus = app->statusImport;
                app->detailsStatusKind = 2;
            } else if (hs.items.empty()) {
                app->statusHarvest = L"Local replays: recording not found in Play Offline store";
                app->statusImportKind = 2;
                app->statusImport = L"Extract to Library failed: recording not found in Play Offline store.";
                app->detailsStatus = app->statusImport;
                app->detailsStatusKind = 2;
            } else {
                const HarvestItem& it = hs.items[0];
                if (it.status == "exported" || it.status == "skipped") {
                    std::wstring msg = it.status == "exported"
                                           ? (L"Extracted to library: " + utf8_to_wide(it.dest_file))
                                           : std::wstring(L"Recording already in library (identical copy kept)");
                    app->statusHarvest = L"Local replays: " + msg;
                    app->statusImportKind = 1;
                    app->statusImport = msg;
                    refresh_file_list(app, o.harvest_select_key, false);
                    app->detailsStatus = msg;
                    app->detailsStatusKind = 1;
                } else {
                    std::wstring err = utf8_to_wide(it.error.empty() ? std::string("extract failed") : it.error);
                    app->statusHarvest = L"Local replays: extract failed - " + err;
                    app->statusImportKind = 2;
                    app->statusImport = L"Extract to Library failed: " + err;
                    refresh_file_list(app, L"", false);
                    app->detailsStatus = app->statusImport;
                    app->detailsStatusKind = 2;
                }
            }
        } else if (!hs.ok) {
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
            if (hs.exported + hs.updated > 0) {
                refresh_file_list(app);
                if (!offline_server_running_ui(app)) {
                    sync_offline_now(app, false);
                    refresh_file_list(app);
                    app->detailsStatus = app->statusImport;
                }
            }
        }
    }
    if (o.has_capture) {
        const CaptureResult& cr = o.cap;
        std::wstring m = utf8_to_wide(cr.match_id);
        if (cr.ok) {
            std::wstring s = cr.complete ? L"Capture: COMPLETE " : L"Capture: PARTIAL ";
            s += std::to_wstring(cr.decoded_chunks) + L"/" + std::to_wstring(cr.total_chunks) + L" chunks";
            s += fmt_w(L" — %.2f s of %.2f s", cr.captured_until_s, cr.duration_total_s);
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
        if (cr.ok && !offline_server_running_ui(app)) {
            sync_offline_now(app, false);
            refresh_file_list(app, cr.prp_file.empty() ? L"" : utf8_to_wide(cr.prp_file), false);
        }
    } else if (o.op == 2) {
        if (!o.message.empty())
            app->statusCapture = L"Capture: " + o.message;
        else if (!o.controller_found)
            app->statusCapture = L"Capture: no ReplayController found";
    }
    if (o.op == 1 && !o.attach_error.empty()) app->statusCapture = L"Scan failed: " + utf8_to_wide(o.attach_error);
    if (o.has_import) {
        const ImportResult& im = o.imp;
        if (!im.error.empty()) {
            app->statusImportKind = 2;
            app->statusImport = L"Import FAILED: " + im.error;
        } else {
            std::string out = im.output;
            const size_t kMax = 600;
            if (out.size() > kMax) out = "..." + out.substr(out.size() - kMax);
            std::wstring wout = utf8_to_wide(out);
            while (!wout.empty() && (wout.back() == L'\r' || wout.back() == L'\n' || wout.back() == L' ')) wout.pop_back();
            if (im.ok) {
                app->statusImportKind = 1;
                app->footer_note.clear();
                app->statusImport = L"Import OK — replay imported to offline server. " + truncate_text(wout, 220);
            } else {
                app->statusImportKind = 2;
                app->footer_note.clear();
                app->statusImport = L"Import FAILED (exit " + std::to_wstring(im.exit_code) + L"): " +
                                    truncate_text(wout, 240);
            }
        }
    }
    if (o.has_prep) {
        const FirstRunResult& fr = o.prep;
        std::string log;
        for (const auto& line : fr.log_lines) log += line + "\n";
        if (!fr.output.empty()) log += fr.output;
        std::wstring log_path = join_path(logs_dir_path(app), L"openwatch-prep.log");
        if (fr.ran_client_prepare || fr.ran_data_build || !fr.ok) {
            std::string lerr;
            write_file_atomic(log_path, log.data(), log.size(), &lerr);
        }
        if (fr.ok) {
            app->footer_note.clear();
            std::wstring gname = game_exe_name(app->cfg);
            auto game_pids = gname.empty() ? std::vector<DWORD>() : find_processes(gname);
            auto ow_pids = find_processes(L"openwatch.exe");
            if (!game_pids.empty() || !ow_pids.empty() || app->childRunning) {
                app->footer_note = L"OpenWatch preparation finished; start Play Offline again when the game/server is closed";
                app->statusImportKind = 0;
                app->statusImport = app->footer_note;
                refresh_ui(app);
            } else {
                // Sync library demos into the offline store before OpenWatch starts (server stopped).
                SyncOfflineResult sr = sync_library_to_offline_store(app->base, app->cfg, state_dir_path(app),
                                                                     export_dir_path(app), true, app->cfg.account);
                std::wstring sync_note = sr.added > 0 ? (L" · synced " + std::to_wstring(sr.added) + L" demo(s) to Play Offline")
                                                      : L"";
                std::wstring serr;
                if (!start_openwatch_child(app, serr)) {
                    app->footer_note = L"Play Offline failed";
                    app->statusImportKind = 2;
                    app->statusImport = L"Play Offline failed: " + serr;
                    refresh_ui(app);
                } else {
                    app->statusImportKind = 1;
                    app->statusImport = L"First-run preparation complete — OpenWatch started (PID " +
                                        std::to_wstring(app->childPid) + L")" + sync_note;
                    start_overlay_injector(app);
                    refresh_file_list(app, L"", false);
                    refresh_ui(app);
                }
            }
        } else if (!fr.cancelled) {
            app->footer_note = L"OpenWatch first-run preparation failed";
            app->statusImportKind = 2;
            app->statusImport = L"OpenWatch setup FAILED (" + utf8_to_wide(fr.step) + L"): " + utf8_to_wide(fr.error) +
                                L" — log: " + log_path;
            refresh_ui(app);
        } else {
            app->footer_note = L"OpenWatch preparation cancelled";
            app->statusImportKind = 0;
            app->statusImport = L"First-run preparation cancelled.";
            refresh_ui(app);
        }
    }
    update_live_lines(app);
    auto_capture_if_needed(app);
    refresh_ui(app);
}

// ===========================================================================
// Action dispatch (mouse / keyboard)
// ===========================================================================
void save_cfg(App* app) {
    std::string e2;
    if (!save_preferences(app->base, app->cfg, app->uiPrefs, e2)) {
        app->footer_note = L"config save failed: " + utf8_to_wide(e2);
        log_activity(app, ActivitySeverity::Error, "config", L"Failed to save config.json", utf8_to_wide(e2));
    }
}

void activate(App* app, int act, int param) {
    if (act == ACT_NONE) return;
    // ---- modal dialogs capture all actions
    if (app->exportCollisionModal) {
        if (app->exportCollisionStage == 0) {
            if (act == ACT_EXPORT_KEEP_BOTH) {
                execute_export_bundle(app, ExportCollisionPolicy::KeepBoth);
            } else if (act == ACT_EXPORT_REPLACE) {
                app->exportCollisionStage = 1;
                app->focusAct = ACT_EXPORT_REPLACE_CANCEL;
                app->focusParam = 0;
                app->focusVisible = true;
                InvalidateRect(app->hwnd, nullptr, FALSE);
            } else if (act == ACT_EXPORT_CANCEL || act == ACT_TITLE_CLOSE) {
                app->exportCollisionModal = false;
                app->exportCollisionStage = 0;
                app->statusImportKind = 0;
                app->statusImport = L"Bundle export cancelled — existing bundle untouched.";
                app->detailsStatus = app->statusImport;
                app->detailsStatusKind = 0;
                app->focusAct = 0;
                app->focusParam = 0;
                refresh_ui(app);
            }
        } else {
            if (act == ACT_EXPORT_REPLACE_CONFIRM) {
                execute_export_bundle(app, ExportCollisionPolicy::Replace);
            } else if (act == ACT_EXPORT_REPLACE_CANCEL || act == ACT_EXPORT_CANCEL || act == ACT_TITLE_CLOSE) {
                app->exportCollisionStage = 0;
                app->focusAct = ACT_EXPORT_REPLACE;
                app->focusParam = 0;
                app->focusVisible = true;
                InvalidateRect(app->hwnd, nullptr, FALSE);
            }
        }
        InvalidateRect(app->hwnd, nullptr, FALSE);
        return;
    }
    if (app->injectModal) {
        switch (act) {
            case ACT_INJECT_ACK:
                app->injectAck = !app->injectAck;
                app->focusAct = ACT_INJECT_ACK;
                app->focusParam = 0;
                break;
            case ACT_INJECT_CANCEL:
                app->injectModal = false;
                app->injectAck = false;
                app->focusAct = 0;
                app->focusParam = 0;
                break;
            case ACT_INJECT_CONFIRM:
                if (app->injectAck) {
                    app->injectModal = false;
                    app->injectAck = false;
                    app->focusAct = 0;
                    app->focusParam = 0;
                    app->footer_note = L"Live injection: experimental/unsupported — you accepted all risk";
                    app->liveInjectRiskNote = L"Live injection used — experimental, unsupported; you accepted full responsibility.";
                    if (app->gameRunning && !app->overlayWorking) start_manual_overlay_inject(app);
                }
                break;
            default:
                break;
        }
        InvalidateRect(app->hwnd, nullptr, FALSE);
        return;
    }
    if (app->confirmDelete) {
        if (act == ACT_DELETE_CANCEL || act == ACT_TITLE_CLOSE) {
            app->confirmDelete = false;
            app->confirmKey.clear();
            app->confirmMatchId.clear();
            app->confirmName.clear();
            app->confirmPartial = false;
            app->focusAct = 0;
            app->focusParam = 0;
            InvalidateRect(app->hwnd, nullptr, FALSE);
        } else if (act == ACT_DELETE_CONFIRM) {
            perform_delete_confirmed(app);
        }
        return;
    }
    if (app->addDemoModal) {
        switch (act) {
            case ACT_ADD_DEMO_FILES: {
                app->addDemoModal = false;
                app->focusAct = 0;
                app->focusParam = 0;
                std::vector<std::wstring> files = pick_demo_files(app);
                if (!files.empty()) on_add_demo_paths(app, files);
                else InvalidateRect(app->hwnd, nullptr, FALSE);
                break;
            }
            case ACT_ADD_DEMO_FOLDER: {
                app->addDemoModal = false;
                app->focusAct = 0;
                app->focusParam = 0;
                std::wstring folder = pick_folder_dialog(app, L"Choose demo folder");
                if (!folder.empty()) {
                    std::vector<std::wstring> paths;
                    paths.push_back(folder);
                    on_add_demo_paths(app, paths);
                } else {
                    InvalidateRect(app->hwnd, nullptr, FALSE);
                }
                break;
            }
            case ACT_ADD_DEMO_CANCEL:
                app->addDemoModal = false;
                app->focusAct = 0;
                app->focusParam = 0;
                InvalidateRect(app->hwnd, nullptr, FALSE);
                break;
            default:
                break;
        }
        return;
    }
    switch (act) {
        case ACT_TITLE_MIN: ShowWindow(app->hwnd, SW_MINIMIZE); return;
        case ACT_TITLE_MAX: ShowWindow(app->hwnd, IsZoomed(app->hwnd) ? SW_RESTORE : SW_MAXIMIZE); return;
        case ACT_TITLE_CLOSE: PostMessageW(app->hwnd, WM_CLOSE, 0, 0); return;
        case ACT_TAB_PLAY: case ACT_TAB_LIVE: case ACT_TAB_REPLAYS: {
            int newtab = act - ACT_TAB_PLAY;
            if (app->tab == 2 && newtab != 2 && app->activeEdit != 0) {
                if (!commit_edit(app)) {
                    InvalidateRect(app->hwnd, nullptr, FALSE);
                    return;
                }
            }
            on_tab_changed(app, newtab);
            refresh_ui(app);
            return;
        }
        case ACT_PLAY_TOGGLE:
            if (app->childRunning) {
                if (!app->jobs.busy()) {
                    stop_openwatch_child(app);
                    refresh_ui(app);
                }
            } else if (!app->jobs.busy()) {
                on_play_offline(app);
            }
            return;
        case ACT_CANCEL:
            if (app->jobs.busy()) {
                app->jobs.request_cancel();
                InvalidateRect(app->hwnd, nullptr, FALSE);
            }
            return;
        case ACT_OPEN_REPLAYS_FOLDER:
            open_replays_folder(app);
            return;
        case ACT_LIVE_SCAN:
            if (!app->jobs.busy() && app->gameRunning) start_live_scan_worker(app);
            return;
        case ACT_LIVE_INJECT:
            // Never inject directly from the Live Game tab: open the explicit risk modal first.
            if (app->gameRunning && !app->overlayWorking) {
                app->injectModal = true;
                app->injectAck = false;
                app->focusAct = ACT_INJECT_CANCEL;
                app->focusParam = 0;
                app->hoverAct = 0;
                app->hoverParam = 0;
                app->pressAct = 0;
                app->pressParam = 0;
                InvalidateRect(app->hwnd, nullptr, FALSE);
                UpdateWindow(app->hwnd);
            }
            return;
        case ACT_INJECT_ACK:
            app->injectAck = !app->injectAck;
            InvalidateRect(app->hwnd, nullptr, FALSE);
            return;
        case ACT_INJECT_CANCEL:
            app->injectModal = false;
            app->injectAck = false;
            InvalidateRect(app->hwnd, nullptr, FALSE);
            return;
        case ACT_INJECT_CONFIRM:
            InvalidateRect(app->hwnd, nullptr, FALSE);
            return;
        case ACT_LIVE_HARVEST:
            if (!app->jobs.busy()) start_live_harvest_worker(app);
            return;
        case ACT_REPLAYS_HARVEST:
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            on_harvest_clicked(app);
            return;
        case ACT_REPLAYS_SUBTAB_LIBRARY:
        case ACT_REPLAYS_SUBTAB_SETTINGS: {
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            app->replaysSubTab = act == ACT_REPLAYS_SUBTAB_SETTINGS ? 1 : 0;
            if (app->uiPrefs.replays_subtab != app->replaysSubTab) {
                app->uiPrefs.replays_subtab = app->replaysSubTab;
                save_cfg(app);
            }
            app->replaysListRect = RECT{};
            app->nameFieldRect = RECT{};
            app->dateFieldRect = RECT{};
            refresh_ui(app);
            return;
        }
        case ACT_REPLAYS_SYNC_OFFLINE: {
            if (app->jobs.busy()) return;
            if (offline_server_running_ui(app)) {
                app->statusImportKind = 2;
                if (stale_admin_marker_ui(app)) {
                    app->statusImport = L"Sync skipped: stale Play Offline marker (state\\local\\admin.json) exists but "
                                        L"OpenWatch is not running — click Clear Stale Marker to recover.";
                } else {
                    app->statusImport = L"Sync skipped: Play Offline/OpenWatch is running — close it first.";
                }
                refresh_ui(app);
                return;
            }
            app->statusImportKind = 0;
            app->statusImport = L"Syncing library demos to Play Offline store…";
            refresh_ui(app);
            if (app->hwnd) UpdateWindow(app->hwnd);
            sync_offline_now(app, true);
            refresh_ui(app);
            return;
        }
        case ACT_REPLAYS_CLEAR_STALE_MARKER: {
            if (app->jobs.busy()) return;
            ClearStaleMarkerResult cr = clear_stale_admin_marker(state_dir_path(app), app->childRunning);
            if (cr.ok) {
                if (cr.removed) {
                    app->statusImportKind = 1;
                    app->statusImport = L"Cleared stale Play Offline marker (OpenWatch was not running). Retrying sync…";
                    app->detailsStatus = L"Stale marker cleared: " + cr.admin_path;
                    app->detailsStatusKind = 1;
                    refresh_ui(app);
                    if (app->hwnd) UpdateWindow(app->hwnd);
                    sync_offline_now(app, true);
                } else {
                    app->statusImportKind = 1;
                    app->statusImport = L"No stale Play Offline marker was present.";
                }
            } else if (cr.refused_active) {
                app->statusImportKind = 2;
                app->statusImport = L"Clear stale marker refused: OpenWatch/Play Offline appears active — stop it first.";
                app->detailsStatus = app->statusImport;
                app->detailsStatusKind = 2;
            } else {
                app->statusImportKind = 2;
                app->statusImport = L"Clear stale marker failed: " + utf8_to_wide(cr.error);
                app->detailsStatus = app->statusImport;
                app->detailsStatusKind = 2;
            }
            if (cr.ok) {
                log_activity(app, cr.removed ? ActivitySeverity::Success : ActivitySeverity::Info, "stale-marker",
                             cr.removed ? L"Cleared stale Play Offline marker" : L"No stale Play Offline marker was present",
                             cr.removed ? cr.backup_path : cr.admin_path);
            } else {
                log_activity(app, cr.refused_active ? ActivitySeverity::Warning : ActivitySeverity::Error, "stale-marker",
                             cr.refused_active ? L"Clear stale marker refused: OpenWatch/Play Offline appears active"
                                               : L"Clear stale marker failed",
                             utf8_to_wide(cr.error));
            }
            refresh_ui(app);
            return;
        }
        case ACT_REPAIR_META: {
            if (app->jobs.busy()) return;
            const ReplayRow* rr = selected_row(app);
            if (!rr || rr->live_only || rr->store_only || rr->entry.file.partial) return;
            if (!rr->entry.meta.meta_invalid && !rr->entry.meta.meta_unreadable) return;
            std::wstring keep_key = rr->key;
            ReplayMeta repaired;
            std::wstring backup;
            std::string rerr;
            bool okr = repair_replay_meta(export_dir_path(app), rr->entry.file, repaired, &backup, &rerr);
            if (okr) {
                std::wstring bname = backup.empty() ? std::wstring() : file_name(backup);
                app->detailsStatus = L"Metadata repaired — original backed up as " + bname;
                app->detailsStatusKind = 1;
                app->statusImportKind = 1;
                app->statusImport = L"Repaired metadata for \"" + repaired.display_name + L"\" (original preserved as " +
                                    bname + L").";
                log_activity(app, ActivitySeverity::Success, "metadata-repair",
                             L"Metadata repaired for \"" + repaired.display_name + L"\"", backup);
            } else {
                app->detailsStatus = L"Metadata repair failed: " + utf8_to_wide(rerr);
                app->detailsStatusKind = 2;
                app->statusImportKind = 2;
                app->statusImport = app->detailsStatus;
                log_activity(app, ActivitySeverity::Error, "metadata-repair", L"Metadata repair failed", utf8_to_wide(rerr));
            }
            refresh_file_list(app, keep_key, false);
            refresh_ui(app);
            return;
        }
        case ACT_REPLAYS_EDITOR:
            play_in_editor(app);
            return;
        case ACT_REPLAYS_CAPTURE:
            on_capture_clicked(app);
            return;
        case ACT_REPLAYS_ADD_DEMO:
            if (app->jobs.busy()) return;
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            app->addDemoModal = true;
            app->focusAct = ACT_ADD_DEMO_CANCEL;
            app->focusParam = 0;
            app->hoverAct = 0;
            app->hoverParam = 0;
            app->pressAct = 0;
            app->pressParam = 0;
            InvalidateRect(app->hwnd, nullptr, FALSE);
            UpdateWindow(app->hwnd);
            return;
        case ACT_REPLAYS_OPEN_FOLDER:
            on_open_selected_folder(app);
            return;
        case ACT_REPLAYS_EXPORT_BUNDLE:
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            on_export_bundle_clicked(app);
            return;
        case ACT_REPLAYS_CHECK_LIVE:
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            on_check_live_clicked(app);
            return;
        case ACT_REPLAYS_HARVEST_SELECTED:
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            on_harvest_selected_clicked(app);
            return;
        case ACT_REPLAYS_EXTRACT_RECORDING:
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            on_extract_recording_clicked(app);
            return;
        case ACT_EDIT_NAME:
        case ACT_EDIT_DATE: {
            const ReplayRow* rr = selected_row(app);
            if (!rr || rr->live_only || rr->store_only || rr->entry.file.partial) return;
            int field = act == ACT_EDIT_DATE ? 2 : 1;
            if (app->activeEdit != 0 && app->activeEdit != field) {
                if (!commit_edit(app)) {
                    InvalidateRect(app->hwnd, nullptr, FALSE);
                    return;
                }
            }
            EditTarget t = edit_target_from_row(*rr);
            if (!app->editModel.has_active || !iequals_w(app->editModel.active.key, t.key)) {
                app->editModel.begin(t, field);
            } else {
                app->editModel.active.field = field;
                app->editModel.has_active = true;
            }
            edit_apply_active_to_ui(app);
            app->activeEdit = field;
            app->editAnchor = -1;
            app->editCaret = (int)active_edit_text(app).size();
            edit_stash_from_ui(app);
            InvalidateRect(app->hwnd, nullptr, FALSE);
            return;
        }
        case ACT_SAVE_DETAILS: {
            const ReplayRow* rr = selected_row(app);
            if (!rr || rr->live_only || rr->store_only || rr->entry.file.partial) return;
            if (app->activeEdit == 0) {
                // Explicit save of current buffers: bind them to the selected row's stable key.
                EditTarget t = edit_target_from_row(*rr);
                app->editModel.begin(t, 1);
                edit_apply_active_to_ui(app);
                app->activeEdit = 1;
                edit_stash_from_ui(app);
            }
            commit_edit(app);
            InvalidateRect(app->hwnd, nullptr, FALSE);
            return;
        }
        case ACT_DELETE_REPLAY: {
            if (app->jobs.busy()) return;
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            // Re-read selected row after commit_edit (refresh_file_list may rebuild rows).
            const ReplayRow* rr = selected_row(app);
            if (!rr || rr->live_only || rr->store_only) return;
            if (!rr->entry.file.partial && offline_server_running_ui(app)) {
                bool stale = stale_admin_marker_ui(app);
                app->detailsStatus = stale ? L"Delete refused: stale Play Offline marker exists — clear it in Settings to recover."
                                           : L"Delete refused: close Play Offline/game first.";
                app->detailsStatusKind = 2;
                app->statusImportKind = 2;
                app->statusImport = stale
                                        ? L"Delete refused: stale Play Offline marker (state\\local\\admin.json) exists but "
                                          L"OpenWatch is not running — click Clear Stale Marker in Settings, then retry."
                                        : L"Delete refused: close Play Offline/game first so its Play Offline copy can be removed too.";
                refresh_ui(app);
                return;
            }
            // Capture stable key + identity for the confirm dialog; confirm later
            // resolves this key (never the current selection/row index).
            app->confirmDelete = true;
            app->confirmKey = rr->key;
            app->confirmMatchId = rr->entry.meta.match_id;
            app->confirmName = rr->entry.meta.display_name;
            app->confirmPartial = rr->entry.file.partial;
            app->focusAct = ACT_DELETE_CANCEL;
            app->focusParam = 0;
            app->hoverAct = 0;
            app->hoverParam = 0;
            app->pressAct = 0;
            app->pressParam = 0;
            InvalidateRect(app->hwnd, nullptr, FALSE);
            UpdateWindow(app->hwnd);
            return;
        }
        case ACT_DELETE_CANCEL:
            app->confirmDelete = false;
            app->confirmKey.clear();
            app->confirmMatchId.clear();
            app->confirmName.clear();
            app->confirmPartial = false;
            InvalidateRect(app->hwnd, nullptr, FALSE);
            return;
        case ACT_DELETE_CONFIRM:
            InvalidateRect(app->hwnd, nullptr, FALSE);
            return;
        case ACT_TOGGLE_AUTO_MONITOR:
            app->cfg.auto_monitor = !app->cfg.auto_monitor;
            save_cfg(app);
            if (app->cfg.auto_monitor) {
                app->lastScanTick = 0;
                auto_capture_if_needed(app);
            } else {
                app->footer_note.clear();
            }
            refresh_ui(app);
            return;
        case ACT_TOGGLE_AUTO_HARVEST:
            app->cfg.harvest_local_auto = !app->cfg.harvest_local_auto;
            save_cfg(app);
            if (app->cfg.harvest_local_auto) {
                app->haveHarvestSig = false;
                app->statusHarvest = L"Local replays: auto-harvest on";
                auto_harvest_if_needed(app);
            } else {
                app->statusHarvest = L"Local replays: auto-harvest off";
            }
            refresh_ui(app);
            return;
        case ACT_TOGGLE_PLAY_21_9:
            app->cfg.play_21_9 = !app->cfg.play_21_9;
            save_cfg(app);
            refresh_ui(app);
            return;
        default: break;
    }
    if (act >= ACT_LIVE_ITEM_BASE && act < ACT_LIVE_ITEM_BASE + 500) {
        int idx = act - ACT_LIVE_ITEM_BASE;
        if (idx >= 0 && (size_t)idx < app->liveMatches.size()) {
            if (app->liveSel != idx) {
                app->liveSel = idx;
                app->liveHarvestText.clear();
                app->liveHarvestKind = 0;
            }
            InvalidateRect(app->hwnd, nullptr, FALSE);
        }
        return;
    }
    if (act >= ACT_REPLAYS_ITEM_BASE && act < ACT_REPLAYS_ITEM_BASE + 1000) {
        int idx = act - ACT_REPLAYS_ITEM_BASE;
        if (idx >= 0 && (size_t)idx < app->rows.size()) {
            ULONGLONG now = GetTickCount64();
            bool dbl = (app->lastClickAct == act && app->lastClickParam == param &&
                        now - app->lastClickTick <= (ULONGLONG)GetDoubleClickTime());
            app->lastClickAct = act;
            app->lastClickParam = param;
            app->lastClickTick = now;
            if (app->activeEdit != 0 && !commit_edit(app)) {
                InvalidateRect(app->hwnd, nullptr, FALSE);
                return;
            }
            if (app->exportSel != idx) {
                app->exportSel = idx;
                bind_edit_to_selected(app, true);
            }
            if (dbl && app->exportSel >= 0 && (size_t)app->exportSel < app->rows.size()) {
                const ReplayRow& row = app->rows[(size_t)app->exportSel];
                if (row.store_only) {
                    std::wstring dir = join_path(join_path(state_dir_path(app), L"local"), L"replays");
                    ensure_dir(dir);
                    ShellExecuteW(app->hwnd, L"open", dir.c_str(), nullptr, nullptr, SW_SHOWNORMAL);
                } else if (!row.live_only)
                    open_in_explorer_select(row.entry.file.full_path);
                else
                    open_replays_folder(app);
                refresh_ui(app);
            } else {
                refresh_ui(app);
            }
        }
        return;
    }
}

// ===========================================================================
// Window proc helpers: hit testing, mouse, keyboard, DPI
// ===========================================================================
typedef UINT(WINAPI* PfnGetDpiForWindow)(HWND);

UINT query_dpi(HWND hwnd) {
    static PfnGetDpiForWindow fn = nullptr;
    static bool tried = false;
    if (!tried) {
        tried = true;
        HMODULE u = GetModuleHandleW(L"user32.dll");
        if (u) fn = (PfnGetDpiForWindow)(void*)GetProcAddress(u, "GetDpiForWindow");
    }
    if (fn && hwnd) {
        UINT d = fn(hwnd);
        if (d >= 72 && d <= 480) return d;
    }
    HDC dc = GetDC(nullptr);
    UINT d = dc ? (UINT)GetDeviceCaps(dc, LOGPIXELSX) : 96;
    if (dc) ReleaseDC(nullptr, dc);
    return d >= 72 && d <= 480 ? d : 96;
}

const Hit* hit_at(App* app, int x, int y, bool enabled_only) {
    for (auto it = app->hits.rbegin(); it != app->hits.rend(); ++it) {
        if (enabled_only && !it->enabled) continue;
        if (x >= it->r.left && x < it->r.right && y >= it->r.top && y < it->r.bottom) return &*it;
    }
    return nullptr;
}

void update_hover(App* app, int x, int y) {
    const Hit* h = hit_at(app, x, y, true);
    int a = h ? h->act : 0;
    int p = h ? h->param : 0;
    if (a != app->hoverAct || p != app->hoverParam) {
        app->hoverAct = a;
        app->hoverParam = p;
        InvalidateRect(app->hwnd, nullptr, FALSE);
    }
}

// ===========================================================================
// GDI resources & drawing primitives
// ===========================================================================
HFONT make_font(UINT dpi, int px, int weight, const wchar_t* face) {
    LOGFONTW lf{};
    lf.lfHeight = -MulDiv(px, (int)dpi, 96);
    lf.lfWeight = weight;
    lf.lfCharSet = DEFAULT_CHARSET;
    lf.lfOutPrecision = OUT_DEFAULT_PRECIS;
    lf.lfClipPrecision = CLIP_DEFAULT_PRECIS;
    lf.lfQuality = CLEARTYPE_QUALITY;
    lf.lfPitchAndFamily = DEFAULT_PITCH | FF_DONTCARE;
    wcscpy_s(lf.lfFaceName, face);
    return CreateFontIndirectW(&lf);
}

void destroy_fonts(App* app) {
    HFONT* list[] = {&app->fonts.body,       &app->fonts.bodyStrong, &app->fonts.small,    &app->fonts.smallStrong,
                     &app->fonts.tiny,       &app->fonts.heading,    &app->fonts.heading2, &app->fonts.button,
                     &app->fonts.buttonStrong, &app->fonts.brand,    &app->fonts.title,    &app->fonts.mono,
                     &app->fonts.monoSmall};
    for (HFONT* f : list) {
        if (*f) {
            DeleteObject(*f);
            *f = nullptr;
        }
    }
}

void create_fonts(App* app) {
    destroy_fonts(app);
    UINT d = app->dpi;
    const wchar_t* ui = L"Segoe UI";
    const wchar_t* semi = L"Segoe UI Semibold";
    app->fonts.body = make_font(d, 13, FW_NORMAL, ui);
    app->fonts.bodyStrong = make_font(d, 13, FW_SEMIBOLD, semi);
    app->fonts.small = make_font(d, 12, FW_NORMAL, ui);
    app->fonts.smallStrong = make_font(d, 11, FW_SEMIBOLD, semi);
    app->fonts.tiny = make_font(d, 11, FW_NORMAL, ui);
    app->fonts.heading = make_font(d, 22, FW_SEMIBOLD, semi);
    app->fonts.heading2 = make_font(d, 15, FW_SEMIBOLD, semi);
    app->fonts.button = make_font(d, 13, FW_NORMAL, ui);
    app->fonts.buttonStrong = make_font(d, 13, FW_SEMIBOLD, semi);
    app->fonts.brand = make_font(d, 17, FW_SEMIBOLD, semi);
    app->fonts.title = make_font(d, 12, FW_SEMIBOLD, semi);
    app->fonts.mono = make_font(d, 13, FW_NORMAL, L"Consolas");
    app->fonts.monoSmall = make_font(d, 11, FW_NORMAL, L"Consolas");
}

void release_gdi(App* app) {
    if (app->backDC) {
        if (app->backOld) SelectObject(app->backDC, app->backOld);
        DeleteDC(app->backDC);
        app->backDC = nullptr;
        app->backOld = nullptr;
    }
    if (app->backBmp) {
        DeleteObject(app->backBmp);
        app->backBmp = nullptr;
    }
    for (auto& kv : app->brushes) DeleteObject(kv.second);
    app->brushes.clear();
    for (auto& kv : app->pens) DeleteObject(kv.second);
    app->pens.clear();
    app->backW = app->backH = 0;
}

HBRUSH get_brush(App* app, COLORREF c) {
    auto it = app->brushes.find(c);
    if (it != app->brushes.end()) return it->second;
    HBRUSH b = CreateSolidBrush(c);
    app->brushes[c] = b;
    return b;
}

HPEN get_pen(App* app, COLORREF c, int w) {
    unsigned long long key = ((unsigned long long)c << 20) | (unsigned int)(w & 0xFFFFF);
    auto it = app->pens.find(key);
    if (it != app->pens.end()) return it->second;
    HPEN p = CreatePen(PS_SOLID, w < 1 ? 1 : w, c);
    app->pens[key] = p;
    return p;
}

void fill_rect(App* app, HDC dc, int l, int t, int r, int b, COLORREF c) {
    RECT rc{l, t, r, b};
    FillRect(dc, &rc, get_brush(app, c));
}

void fill_round(App* app, HDC dc, const RECT& r, int radius, COLORREF fill, COLORREF border, int bw) {
    if (r.right <= r.left || r.bottom <= r.top) return;
    HBRUSH br = fill == C_INVALID ? (HBRUSH)GetStockObject(NULL_BRUSH) : get_brush(app, fill);
    HPEN pn = border == C_INVALID ? (HPEN)GetStockObject(NULL_PEN) : get_pen(app, border, bw);
    HGDIOBJ ob = SelectObject(dc, br);
    HGDIOBJ op = SelectObject(dc, pn);
    RoundRect(dc, r.left, r.top, r.right, r.bottom, radius * 2, radius * 2);
    SelectObject(dc, op);
    SelectObject(dc, ob);
}

void stroke_round(App* app, HDC dc, const RECT& r, int radius, COLORREF border, int bw) {
    fill_round(app, dc, r, radius, C_INVALID, border, bw);
}

void fill_circle(App* app, HDC dc, const RECT& r, COLORREF fill, COLORREF border, int bw) {
    HBRUSH br = fill == C_INVALID ? (HBRUSH)GetStockObject(NULL_BRUSH) : get_brush(app, fill);
    HPEN pn = border == C_INVALID ? (HPEN)GetStockObject(NULL_PEN) : get_pen(app, border, bw);
    HGDIOBJ ob = SelectObject(dc, br);
    HGDIOBJ op = SelectObject(dc, pn);
    Ellipse(dc, r.left, r.top, r.right, r.bottom);
    SelectObject(dc, op);
    SelectObject(dc, ob);
}

void draw_line(App* app, HDC dc, int x1, int y1, int x2, int y2, COLORREF c, int w) {
    HPEN pn = get_pen(app, c, w);
    HGDIOBJ op = SelectObject(dc, pn);
    MoveToEx(dc, x1, y1, nullptr);
    LineTo(dc, x2, y2);
    SelectObject(dc, op);
}

void draw_text(HDC dc, const std::wstring& s, RECT r, HFONT f, COLORREF c, UINT flags) {
    if (s.empty()) return;
    HFONT old = (HFONT)SelectObject(dc, f);
    SetBkMode(dc, TRANSPARENT);
    SetTextColor(dc, c);
    DrawTextW(dc, s.c_str(), (int)s.size(), &r, flags | DT_NOPREFIX);
    SelectObject(dc, old);
}

int text_width(HDC dc, const std::wstring& s, HFONT f) {
    if (s.empty()) return 0;
    HFONT old = (HFONT)SelectObject(dc, f);
    SIZE sz{};
    GetTextExtentPoint32W(dc, s.c_str(), (int)s.size(), &sz);
    SelectObject(dc, old);
    return sz.cx;
}

void ellipsize_to_width(HDC dc, std::wstring& s, HFONT f, int maxw) {
    if (text_width(dc, s, f) <= maxw) return;
    const std::wstring ell = L"…";
    while (!s.empty() && text_width(dc, s + ell, f) > maxw) s.pop_back();
    while (!s.empty() && s.back() == L' ') s.pop_back();
    s += ell;
}

void wrap_lines(HDC dc, const std::wstring& text, HFONT f, int maxw, int maxlines, std::vector<std::wstring>& out) {
    out.clear();
    if (maxw <= 0 || maxlines <= 0 || text.empty()) return;
    std::vector<std::wstring> all;
    size_t pos = 0;
    for (;;) {
        size_t nl = text.find(L'\n', pos);
        std::wstring para = text.substr(pos, nl == std::wstring::npos ? std::wstring::npos : nl - pos);
        if (para.empty()) {
            all.push_back(L"");
        } else {
            size_t i = 0;
            std::wstring cur;
            while (i < para.size()) {
                while (i < para.size() && para[i] == L' ') ++i;
                size_t j = i;
                while (j < para.size() && para[j] != L' ') ++j;
                if (j == i) break;
                std::wstring word = para.substr(i, j - i);
                i = j;
                std::wstring cand = cur.empty() ? word : cur + L" " + word;
                if (text_width(dc, cand, f) <= maxw) {
                    cur = cand;
                    continue;
                }
                if (!cur.empty()) {
                    all.push_back(cur);
                    cur.clear();
                }
                if (text_width(dc, word, f) > maxw) {
                    std::wstring part;
                    for (wchar_t ch : word) {
                        if (!part.empty() && text_width(dc, part + ch, f) > maxw) {
                            all.push_back(part);
                            part.clear();
                        }
                        part += ch;
                    }
                    cur = part;
                } else {
                    cur = word;
                }
            }
            if (!cur.empty()) all.push_back(cur);
        }
        if (nl == std::wstring::npos) break;
        pos = nl + 1;
        if (pos >= text.size()) break;
    }
    bool truncated = (int)all.size() > maxlines;
    if (truncated) all.resize((size_t)maxlines);
    if (truncated && !all.empty()) ellipsize_to_width(dc, all.back(), f, maxw);
    out = std::move(all);
}

void draw_wrapped(HDC dc, const std::wstring& text, int x, int y, int w, int maxlines, int line_h, HFONT f, COLORREF c) {
    std::vector<std::wstring> lines;
    wrap_lines(dc, text, f, w, maxlines, lines);
    for (size_t i = 0; i < lines.size(); ++i) {
        RECT r{x, y + (int)i * line_h, x + w, y + (int)(i + 1) * line_h};
        draw_text(dc, lines[i], r, f, c, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
    }
}

bool contains_ci(const std::wstring& s, const wchar_t* needle) {
    return lower_w(s).find(lower_w(needle)) != std::wstring::npos;
}

std::wstring human_size(uint64_t bytes) {
    if (bytes >= 1024ull * 1024ull * 1024ull) return fmt_w(L"%.2f GB", (double)bytes / 1073741824.0);
    if (bytes >= 1024ull * 1024ull) return fmt_w(L"%.2f MB", (double)bytes / 1048576.0);
    if (bytes >= 1024ull) return fmt_w(L"%.0f KB", (double)bytes / 1024.0);
    return fmt_w(L"%llu B", (unsigned long long)bytes);
}

void draw_check_glyph(App* app, HDC dc, const RECT& box, COLORREF c) {
    int w = box.right - box.left;
    int x = box.left, y = box.top;
    int w1 = std::max(1, w / 8);
    draw_line(app, dc, x + (int)std::lround(w * 0.24), y + (int)std::lround(w * 0.52), x + (int)std::lround(w * 0.43),
              y + (int)std::lround(w * 0.71), c, w1);
    draw_line(app, dc, x + (int)std::lround(w * 0.43), y + (int)std::lround(w * 0.71), x + (int)std::lround(w * 0.77),
              y + (int)std::lround(w * 0.31), c, w1);
}

void draw_iris_mark(App* app, HDC dc, int x, int y, int size) {
    RECT r{x, y, x + size, y + size};
    fill_round(app, dc, r, std::max(2, size / 4), C_ACCENT_DEEP, C_INVALID, 0);
    // subtle top highlight band
    RECT hi{x + 1, y + 1, x + size - 1, y + size / 2};
    fill_round(app, dc, hi, std::max(2, size / 4), hexrgb(0x9a80f6), C_INVALID, 0);
    fill_round(app, dc, r, std::max(2, size / 4), C_INVALID, hexrgb(0xbca9ff), 1);
    int cx = x + size / 2, cy = y + size / 2;
    int rx = std::max(3, (int)(size * 0.30)), ry = std::max(2, (int)(size * 0.20));
    RECT eye{cx - rx, cy - ry, cx + rx + 1, cy + ry + 1};
    fill_circle(app, dc, eye, hexrgb(0xf7f7f5), C_INVALID, 0);
    int rx2 = std::max(2, (int)(rx * 0.66)), ry2 = std::max(1, (int)(ry * 0.60));
    RECT inner{cx - rx2, cy - ry2, cx + rx2 + 1, cy + ry2 + 1};
    fill_circle(app, dc, inner, C_ACCENT_DEEP, C_INVALID, 0);
    int pr = std::max(1, (int)(size * 0.10));
    RECT pupil{cx - pr, cy - pr, cx + pr + 1, cy + pr + 1};
    fill_circle(app, dc, pupil, hexrgb(0x1c1538), C_INVALID, 0);
}

void draw_nav_glyph(App* app, HDC dc, int kind, const RECT& r, COLORREF c) {
    int w = r.right - r.left;
    int x = r.left, y = r.top;
    if (kind == 0) {
        // Play triangle
        POINT pts[3] = {{x + w * 28 / 100, y + w * 14 / 100},
                        {x + w * 80 / 100, y + w * 50 / 100},
                        {x + w * 28 / 100, y + w * 86 / 100}};
        HBRUSH br = get_brush(app, c);
        HGDIOBJ ob = SelectObject(dc, br);
        HGDIOBJ op = SelectObject(dc, GetStockObject(NULL_PEN));
        Polygon(dc, pts, 3);
        SelectObject(dc, op);
        SelectObject(dc, ob);
    } else if (kind == 1) {
        // Broadcast ring + dot
        int lw = std::max(1, w / 10);
        RECT ring{x + w * 12 / 100, y + w * 12 / 100, x + w * 88 / 100, y + w * 88 / 100};
        fill_circle(app, dc, ring, C_INVALID, c, lw);
        RECT dot{x + w * 37 / 100, y + w * 37 / 100, x + w * 63 / 100 + 1, y + w * 63 / 100 + 1};
        fill_circle(app, dc, dot, c, C_INVALID, 0);
    } else {
        // Replay list: 3 dots + 3 lines
        int lw = std::max(1, w / 9);
        int ys[3] = {y + w * 22 / 100, y + w * 50 / 100, y + w * 78 / 100};
        for (int i = 0; i < 3; ++i) {
            RECT d{x + w * 8 / 100, ys[i] - w * 6 / 100, x + w * 20 / 100 + 1, ys[i] + w * 6 / 100 + 1};
            fill_circle(app, dc, d, c, C_INVALID, 0);
            draw_line(app, dc, x + w * 32 / 100, ys[i], x + w * 90 / 100, ys[i], c, lw);
        }
    }
}

void draw_pill(App* app, HDC dc, int right, int centerY, const std::wstring& text, COLORREF bg, COLORREF fg, double scale) {
    int tw = text_width(dc, text, app->fonts.smallStrong);
    int ph = (int)std::lround(21.0 * scale);
    int pw = tw + (int)std::lround(18.0 * scale);
    RECT pr{right - pw, centerY - ph / 2, right, centerY - ph / 2 + ph};
    fill_round(app, dc, pr, ph / 2, bg, C_INVALID, 0);
    draw_text(dc, text, pr, app->fonts.smallStrong, fg, DT_CENTER | DT_SINGLELINE | DT_VCENTER);
}

COLORREF kind_color(int kind) {
    switch (kind) {
        case 1: return C_SUCCESS;
        case 2: return C_ERROR;
        case 3: return C_ACCENT;
        default: return C_MUTED;
    }
}

COLORREF pill_bg(int kind) {
    switch (kind) {
        case 1: return C_PILL_OK_BG;
        case 2: return C_PILL_ERR_BG;
        case 3: return C_ACCENT_TINT;
        default: return C_PILL_NEUTRAL_BG;
    }
}

void draw_scrollbar(App* app, HDC dc, const RECT& listRect, int scroll, int maxScroll, int contentH, int scale) {
    if (maxScroll <= 0) return;
    int tw = std::max(3, (int)std::lround(3.0 * scale));
    int x = listRect.right - std::max(5, (int)std::lround(6.0 * scale));
    RECT track{x, listRect.top + 2 * scale / 1, x + tw, listRect.bottom - 2 * scale / 1};
    if (track.bottom - track.top < 20) return;
    fill_round(app, dc, track, tw / 2, C_TRACK, C_INVALID, 0);
    double frac = (double)(listRect.bottom - listRect.top) / (double)std::max(1, contentH);
    int thumbH = std::max((int)std::lround(22.0 * scale), (int)((track.bottom - track.top) * frac));
    if (thumbH > track.bottom - track.top) thumbH = track.bottom - track.top;
    int travel = (track.bottom - track.top) - thumbH;
    int ty = track.top + (maxScroll > 0 ? (int)((double)scroll / (double)maxScroll * travel) : 0);
    RECT thumb{track.left, ty, track.right, ty + thumbH};
    fill_round(app, dc, thumb, tw / 2, C_SCROLL_THUMB, C_INVALID, 0);
}

// ===========================================================================
// Full custom paint (double-buffered)
// ===========================================================================
void paint_app(App* app, HDC dc, int w, int h) {
    app->hits.clear();
    const double s = (double)app->dpi / 96.0;
    auto sc = [&](double v) { return (int)std::lround(v * s); };
    auto LR = [&](double x, double y, double ww, double hh) -> RECT {
        return RECT{sc(x), sc(y), sc(x + ww), sc(y + hh)};
    };
    const double lw = (double)w / s;
    const double lh = (double)h / s;
    bool compatTipShown = false;
    double compatTipX = 0.0, compatTipY = 0.0, compatTipW = 0.0, compatTipH = 22.0;

    auto add_hit = [&](int act, int param, double x, double y, double ww, double hh, bool enabled, bool focusable) {
        Hit hit;
        hit.r = LR(x, y, ww, hh);
        hit.act = act;
        hit.param = param;
        hit.enabled = enabled;
        hit.focusable = focusable;
        app->hits.push_back(hit);
    };
    auto is_hover = [&](int act, int param) { return app->hoverAct == act && app->hoverParam == param; };
    auto is_press = [&](int act, int param) { return app->pressAct == act && app->pressParam == param; };
    auto is_kfocus = [&](int act, int param) {
        return app->focusVisible && app->focusAct != 0 && app->focusAct == act && app->focusParam == param;
    };

    enum { BTN_SECONDARY = 0, BTN_PRIMARY = 1, BTN_WARN = 2, BTN_DANGER = 3 };
    auto draw_button = [&](double x, double y, double ww, double hh, const std::wstring& label, int act, int param,
                           bool enabled, int style) {
        RECT r = LR(x, y, ww, hh);
        bool hov = enabled && is_hover(act, param);
        bool pressed = hov && is_press(act, param);
        int radius = std::max(4, sc(8));
        COLORREF fill, border, ink;
        if (style == BTN_PRIMARY) {
            fill = enabled ? (pressed ? C_ACCENT_DEEP : (hov ? C_ACCENT_HOVER : C_ACCENT)) : hexrgb(0x2b2740);
            border = enabled ? C_INVALID : hexrgb(0x3a3452);
            ink = enabled ? hexrgb(0x17131f) : hexrgb(0x8b8699);
        } else if (style == BTN_WARN) {
            fill = enabled ? (pressed ? hexrgb(0x4a371d) : (hov ? hexrgb(0x3d2f1b) : hexrgb(0x2d2418))) : hexrgb(0x232018);
            border = enabled ? (hov ? hexrgb(0xf0b25e) : hexrgb(0x7d5a2a)) : hexrgb(0x41382a);
            ink = enabled ? hexrgb(0xf5bd6f) : hexrgb(0x8a7a62);
        } else if (style == BTN_DANGER) {
            fill = enabled ? (pressed ? hexrgb(0x8f3323) : (hov ? hexrgb(0xc9523a) : hexrgb(0xb2442f))) : hexrgb(0x35231f);
            border = enabled ? hexrgb(0xe06a52) : hexrgb(0x4a322d);
            ink = enabled ? hexrgb(0xfff6f3) : hexrgb(0x97776f);
        } else {
            fill = enabled ? (pressed ? hexrgb(0x35313f) : (hov ? C_BTN_HOVER : C_BTN_BG)) : C_DISABLED_BG;
            border = enabled ? (hov ? C_BTN_BORDER_HOVER : C_BTN_BORDER) : C_DISABLED_BORDER;
            ink = enabled ? C_INK : C_DISABLED_INK;
        }
        if (style == BTN_DANGER && enabled) {
            // Danger outline uses a red-tinted secondary look for non-modal Delete buttons
            if (act == ACT_DELETE_REPLAY) {
                fill = pressed ? hexrgb(0x3a2422) : (hov ? hexrgb(0x3a2523) : C_BTN_BG);
                border = hov ? hexrgb(0xd06550) : hexrgb(0x5a3633);
                ink = hexrgb(0xf0958b);
            }
        }
        fill_round(app, dc, r, radius, fill, border, std::max(1, sc(1)));
        if (enabled && is_kfocus(act, param)) {
            // Subtle accent keyboard focus cue (2px purple border, not a white stroke).
            stroke_round(app, dc, r, radius, style == BTN_PRIMARY ? C_ACCENT_HOVER : C_ACCENT, std::max(2, sc(2)));
        }
        HFONT f = (style == BTN_PRIMARY || style == BTN_WARN || style == BTN_DANGER) ? app->fonts.buttonStrong
                                                                                      : app->fonts.button;
        if (style == BTN_WARN) {
            int tw = text_width(dc, label, f);
            int iconW = sc(13), gap = sc(6);
            int total = iconW + gap + tw;
            int midOff = (int)((r.right - r.left - total) / 2);
            int startX = r.left + std::max(sc(6), midOff);
            int cy = r.top + (r.bottom - r.top) / 2;
            // warning triangle with exclamation mark
            int hh2 = sc(11);
            POINT tri[3] = {{startX + iconW / 2, cy - hh2 / 2}, {startX + iconW, cy + hh2 / 2},
                            {startX, cy + hh2 / 2}};
            HPEN pn = get_pen(app, ink, std::max(1, sc(1)));
            HBRUSH br = get_brush(app, ink);
            HGDIOBJ op = SelectObject(dc, pn);
            HGDIOBJ ob = SelectObject(dc, br);
            Polygon(dc, tri, 3);
            SelectObject(dc, ob);
            SelectObject(dc, op);
            int ex = startX + iconW / 2, ey = cy + sc(1);
            draw_line(app, dc, ex, ey - sc(3), ex, ey + sc(1), hexrgb(0x2d2418), std::max(1, sc(2)));
            RECT tr{startX + iconW + gap, r.top, r.right - sc(6), r.bottom};
            draw_text(dc, label, tr, f, ink, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
        } else {
            RECT tr = r;
            tr.left += sc(8);
            tr.right -= sc(8);
            draw_text(dc, label, tr, f, ink, DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
        }
        add_hit(act, param, x, y, ww, hh, enabled, true);
    };

    auto draw_checkbox = [&](double x, double y, const std::wstring& label, bool checked, int act) -> double {
        int box = sc(16);
        RECT br = LR(x, y, 16, 16);
        bool hov = app->hoverAct == act;
        bool kfocus = is_kfocus(act, 0);
        fill_round(app, dc, br, std::max(2, sc(4)), checked ? C_ACCENT : (hov || kfocus ? C_ROW_HOVER : C_BTN_BG),
                   checked ? C_ACCENT : (kfocus ? C_ACCENT : (hov ? C_ACCENT_BORDER : C_BTN_BORDER)),
                   std::max(1, sc((kfocus || checked) ? 2 : 1)));
        if (checked) draw_check_glyph(app, dc, br, hexrgb(0x17131f));
        if (kfocus) {
            RECT ring{br.left - sc(1), br.top - sc(1), br.right + sc(1), br.bottom + sc(1)};
            stroke_round(app, dc, ring, std::max(2, sc(5)), checked ? C_ACCENT_HOVER : C_ACCENT, std::max(2, sc(2)));
        }
        int tw = text_width(dc, label, app->fonts.small);
        RECT tr = LR(x + 16 + 7, y - 3, (double)tw / s + 8, 22);
        draw_text(dc, label, tr, app->fonts.small, (checked || hov || kfocus) ? C_INK : C_MUTED,
                  DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        double hitW = 16 + 7 + (double)tw / s + 8;
        add_hit(act, 0, x, y - 5, hitW, 26, true, true);
        return hitW;
    };

    auto draw_indeterminate = [&](double x, double y, double ww, double hh) {
        RECT track = LR(x, y, ww, hh);
        fill_round(app, dc, track, std::max(1, sc((int)hh / 2)), C_TRACK, C_INVALID, 0);
        double phase = (double)(GetTickCount64() % 1500) / 1500.0;
        double segW = ww * 0.28;
        double sx = x + phase * (ww - segW);
        RECT seg = LR(sx, y, segW, hh);
        fill_round(app, dc, seg, std::max(1, sc((int)hh / 2)), C_ACCENT, C_INVALID, 0);
    };

    // -----------------------------------------------------------------------
    // Background
    // -----------------------------------------------------------------------
    fill_rect(app, dc, 0, 0, w, h, C_SURFACE);
    const int titleH = sc(36);
    const int sideW = sc(176);

    // -----------------------------------------------------------------------
    // Title bar
    // -----------------------------------------------------------------------
    fill_rect(app, dc, 0, 0, w, titleH, C_TITLE);
    fill_rect(app, dc, 0, titleH - std::max(1, sc(1)), w, titleH, C_TITLE_LINE);
    {
        int mk = sc(18);
        draw_iris_mark(app, dc, sc(11), (titleH - mk) / 2, mk);
        RECT tr = LR(35, 0, 200, 36);
        draw_text(dc, L"iris", tr, app->fonts.title, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
    }
    {
        const double btnW = 44.0;
        int btnH = sc(36);
        struct TB { int act; int glyph; };
        TB tbs[3] = {{ACT_TITLE_MIN, 0}, {ACT_TITLE_MAX, 1}, {ACT_TITLE_CLOSE, 2}};
        for (int i = 0; i < 3; ++i) {
            double bx = lw - btnW * (3 - i);
            RECT r = LR(bx, 0, btnW, 36);
            bool hov = app->hoverAct == tbs[i].act;
            if (hov) fill_rect(app, dc, r.left, r.top, r.right, r.bottom, tbs[i].glyph == 2 ? C_CLOSE_HOVER : C_TITLE_HOVER);
            int cx = r.left + (r.right - r.left) / 2;
            int cy = r.top + (r.bottom - r.top) / 2;
            int g = std::max(4, sc(5));
            int pw = std::max(1, sc(1));
            if (tbs[i].glyph == 0) {
                draw_line(app, dc, cx - g, cy, cx + g, cy, C_INK, pw);
            } else if (tbs[i].glyph == 1) {
                if (IsZoomed(app->hwnd)) {
                    RECT f{cx - g + sc(1), cy - g + sc(3), cx + g - sc(3), cy + g};
                    stroke_round(app, dc, f, 1, C_INK, pw);
                    draw_line(app, dc, cx - g + sc(3), cy - g + sc(3), cx - g + sc(3), cy - g + sc(1), C_INK, pw);
                    draw_line(app, dc, cx - g + sc(3), cy - g + sc(1), cx + g - sc(1), cy - g + sc(1), C_INK, pw);
                    draw_line(app, dc, cx + g - sc(1), cy - g + sc(1), cx + g - sc(1), cy + g - sc(3), C_INK, pw);
                } else {
                    RECT f{cx - g, cy - g, cx + g + 1, cy + g + 1};
                    stroke_round(app, dc, f, 1, C_INK, pw);
                }
            } else {
                draw_line(app, dc, cx - g, cy - g, cx + g, cy + g, C_INK, pw);
                draw_line(app, dc, cx + g, cy - g, cx - g, cy + g, C_INK, pw);
            }
            add_hit(tbs[i].act, 0, bx, 0, btnW, 36, true, false);
        }
    }

    // -----------------------------------------------------------------------
    // Sidebar
    // -----------------------------------------------------------------------
    fill_rect(app, dc, 0, titleH, sideW, h, C_SIDEBAR);
    fill_rect(app, dc, sideW - std::max(1, sc(1)), titleH, sideW, h, C_LINE);
    {
        int mk = sc(28);
        draw_iris_mark(app, dc, sc(14), titleH + sc(16), mk);
        draw_text(dc, L"iris", LR(50, 36 + 11, 114, 24), app->fonts.brand, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        draw_text(dc, std::wstring(L"v") + kToolVersion + L" · OW2 tools", LR(50, 36 + 34, 120, 14), app->fonts.tiny, C_DIM,
                  DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
    }
    {
        const wchar_t* names[3] = {L"Play", L"Live Game", L"Replays"};
        double navY = 36 + 72;
        for (int i = 0; i < 3; ++i) {
            double nx = 12, nw = 152, nh = 40, gap = 8;
            RECT r = LR(nx, navY, nw, nh);
            bool sel = app->tab == i;
            int act = ACT_TAB_PLAY + i;
            bool hov = app->hoverAct == act;
            bool kfocus = is_kfocus(act, 0);
            if (sel) {
                fill_round(app, dc, r, sc(9), hov ? C_ACCENT_TINT_HOVER : C_ACCENT_TINT, C_ACCENT_BORDER, std::max(1, sc(1)));
                RECT bar = LR(nx + 4, navY + 11, 3, 18);
                fill_round(app, dc, bar, std::max(1, sc(2)), C_ACCENT, C_INVALID, 0);
            } else if (hov || kfocus) {
                fill_round(app, dc, r, sc(9), kfocus ? C_ACCENT_TINT : hexrgb(0x26272d),
                           kfocus ? C_ACCENT_BORDER : C_INVALID, kfocus ? std::max(1, sc(1)) : 0);
            }
            if (kfocus) stroke_round(app, dc, r, sc(9), C_ACCENT, std::max(2, sc(2)));
            draw_nav_glyph(app, dc, i, LR(nx + 19, navY + 12, 16, 16), sel ? C_ACCENT : ((hov || kfocus) ? C_INK : C_MUTED));
            draw_text(dc, names[i], LR(nx + 45, navY, nw - 50, nh), sel ? app->fonts.bodyStrong : app->fonts.body,
                      sel ? C_INK : ((hov || kfocus) ? C_INK : C_MUTED), DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            add_hit(act, 0, nx, navY, nw, nh, true, true);
            navY += nh + gap;
        }
    }
    {
        // Sidebar footer
        draw_text(dc, std::wstring(L"v") + kToolVersion, LR(14, lh - 30, 148, 16), app->fonts.tiny, C_DIM,
                  DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        std::wstring cnt = std::to_wstring(app->replays.size()) + (app->replays.size() == 1 ? L" export" : L" exports");
        draw_text(dc, cnt, LR(14, lh - 30, 148, 16), app->fonts.tiny, C_DIM, DT_RIGHT | DT_SINGLELINE | DT_VCENTER);
    }

    // -----------------------------------------------------------------------
    // Content area
    // -----------------------------------------------------------------------
    const double x0 = 176 + 24;
    const double y0 = 36 + 20;
    const double cw = lw - 176 - 48;
    const double bottom = lh - 18;
    const bool busy = app->jobs.busy();
    const bool ext_ow = !app->extOpenwatchProcs.empty();
    const std::wstring gname = game_exe_name(app->cfg);
    const std::wstring gpath = effective_game_path(app->cfg);
    const std::wstring owexe = openwatch_exe_path(app);

    if (app->tab == 0) {
        // -------------------------------------------------------------------
        // PLAY TAB
        // -------------------------------------------------------------------
        draw_text(dc, L"Play Offline", LR(x0, y0, cw, 28), app->fonts.heading, C_INK,
                  DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        {
            // Compatibility hint chip + hover tooltip (stream/overlay settings).
            const std::wstring tip_label = L"Compatibility tips";
            const int heading_w = text_width(dc, L"Play Offline", app->fonts.heading);
            const int label_w = text_width(dc, tip_label, app->fonts.tiny);
            const double chip_x = x0 + (double)heading_w / s + 14.0;
            const double chip_y = y0 + 3.0;
            const double chip_w = (14.0 + 5.0 + (double)label_w / s + 10.0);
            const double chip_h = 22.0;
            const bool tip_hov = is_hover(ACT_COMPAT_TIP, 0);
            RECT chip = LR(chip_x, chip_y, chip_w, chip_h);
            fill_round(app, dc, chip, sc(11), tip_hov ? C_ACCENT_TINT_HOVER : C_BTN_BG,
                       tip_hov ? C_ACCENT_BORDER : C_BTN_BORDER, std::max(1, sc(1)));
            RECT ic = LR(chip_x + 6.0, chip_y + 4.0, 14.0, 14.0);
            fill_circle(app, dc, ic, tip_hov ? C_ACCENT : C_ACCENT_TINT,
                        tip_hov ? C_ACCENT_HOVER : C_ACCENT_BORDER, std::max(1, sc(1)));
            draw_text(dc, L"i", ic, app->fonts.tiny, tip_hov ? hexrgb(0x17131f) : C_ACCENT,
                      DT_CENTER | DT_SINGLELINE | DT_VCENTER);
            draw_text(dc, tip_label, LR(chip_x + 14.0 + 5.0, chip_y, chip_w - 19.0, chip_h),
                      app->fonts.tiny, tip_hov ? C_INK : C_MUTED, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            add_hit(ACT_COMPAT_TIP, 0, chip_x, chip_y, chip_w, chip_h, true, false);
            compatTipShown = true;
            compatTipX = chip_x;
            compatTipY = chip_y;
            compatTipW = chip_w;
            compatTipH = chip_h;
        }
        draw_text(dc, L"Offline client — iris runs its own local server. Live Game instead connects to a remote server.",
                  LR(x0, y0 + 30, cw, 18), app->fonts.small, C_MUTED, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
        double y = y0 + 56;
        bool prepBusy = busy && app->jobs.kind_int() == 4;
        bool play_enabled = false;
        bool stop_mode = app->childRunning;
        std::wstring play_label;
        if (stop_mode) {
            play_label = L"Stop OpenWatch Server";
            play_enabled = true;
        } else if (prepBusy) {
            play_label = L"Preparing…";
            play_enabled = false;
        } else {
            play_label = L"Play Offline";
            play_enabled = !app->gameRunning && !busy && !ext_ow;
        }
        draw_button(x0, y, 230, 44, play_label, ACT_PLAY_TOGGLE, 0, play_enabled, BTN_PRIMARY);
        if (prepBusy) draw_button(x0 + 230 + 10, y, 96, 44, L"Cancel", ACT_CANCEL, 0, true, BTN_SECONDARY);
        {
            double cbx = x0 + 230 + 10 + (prepBusy ? 96 + 10 : 0);
            draw_checkbox(cbx, y + 14, L"21:9 mode", app->cfg.play_21_9, ACT_TOGGLE_PLAY_21_9);
        }
        draw_button(x0 + cw - 150, y, 150, 44, L"Open Replays Folder", ACT_OPEN_REPLAYS_FOLDER, 0, true, BTN_SECONDARY);

        std::wstring hint;
        COLORREF hc = C_MUTED;
        if (app->childRunning) {
            hint = L"OpenWatch is running (PID " + std::to_wstring(app->childPid) +
                   L"). Stop it to release the isolated offline ports.";
            hc = C_SUCCESS;
        } else if (prepBusy) {
            hint = L"Preparing OpenWatch first-run data — this can take a few minutes. Cancel is safe.";
            hc = C_ACCENT;
        } else if (app->gameRunning) {
            hint = gname + L" is already running (PID " + std::to_wstring(app->gamePid) +
                   L") — close the game to start the offline session.";
            hc = hexrgb(0xe0bd82);
        } else if (ext_ow) {
            hint = L"An external OpenWatch server is running (PID " + std::to_wstring(app->extOpenwatchProcs[0]) +
                   L") — stop it before going offline.";
            hc = hexrgb(0xe0bd82);
        } else if (busy) {
            hint = L"Another task is running — wait for it to finish or cancel it.";
        } else if (gpath.empty()) {
            hint = L"Game executable is not configured — set game_path in config.json or run --set-game PATH.";
            hc = C_ERROR;
        } else if (!file_exists(gpath)) {
            hint = L"Game executable not found: " + gpath;
            hc = C_ERROR;
        } else if (!file_exists(owexe)) {
            hint = L"Bundled OpenWatch binary not found: " + owexe;
            hc = C_ERROR;
        } else {
            hint = L"Ready - isolated offline ports (replays 23728, sign-on 23726); Play launches OpenWatch and injects the overlay. Render Scale: 200% during play (restored after game exit).";
            if (app->cfg.play_21_9) {
                Play219Resolution r = pick_play_21_9_resolution(GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN));
                hint += L" 21:9 settings: Windowed " + std::to_wstring(r.width) + L"x" + std::to_wstring(r.height) + L".";
            }
        }
        draw_text(dc, hint, LR(x0, y + 48, cw, 16), app->fonts.small, hc, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);

        double cardTop = y + 72;
        double cardH = 192;
        RECT card = LR(x0, cardTop, cw, cardH);
        fill_round(app, dc, card, sc(10), C_PANEL, C_CARD_BORDER, std::max(1, sc(1)));
        double px = x0 + 16, py = cardTop + 13;
        draw_text(dc, L"Status", LR(px, py, 160, 22), app->fonts.heading2, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        {
            std::wstring pill_text;
            COLORREF pbg = C_PILL_NEUTRAL_BG, pfg = C_MUTED;
            if (app->childRunning) {
                pill_text = L"RUNNING";
                pbg = C_PILL_OK_BG;
                pfg = C_SUCCESS;
            } else if (prepBusy) {
                pill_text = L"PREPARING";
                pbg = C_ACCENT_TINT;
                pfg = C_ACCENT;
            } else if (busy) {
                pill_text = L"WORKING";
            } else if (app->gameRunning) {
                pill_text = L"GAME RUNNING";
            } else {
                pill_text = L"OFFLINE · IDLE";
            }
            draw_pill(app, dc, sc(x0 + cw - 16), sc(py + 11), pill_text, pbg, pfg, s);
        }
        double ry = py + 30;
        auto srow = [&](const std::wstring& label, COLORREF dot, const std::wstring& value, COLORREF vcol) {
            RECT dr = LR(px + 1, ry + 6.5, 7, 7);
            fill_circle(app, dc, dr, dot, C_INVALID, 0);
            draw_text(dc, label, LR(px + 16, ry, 84, 21), app->fonts.small, C_MUTED, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            draw_text(dc, value, LR(px + 104, ry, cw - 32 - 104, 21), app->fonts.body, vcol,
                      DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            ry += 23;
        };
        // Game
        {
            COLORREF dot = app->gameRunning ? C_SUCCESS : ((gpath.empty() || !file_exists(gpath)) ? C_ERROR : C_DIM);
            std::wstring v;
            COLORREF vc = C_INK;
            if (app->gameRunning) {
                v = (gname.empty() ? std::wstring(L"game") : gname) + L" · PID " + std::to_wstring(app->gamePid);
            } else if (gname.empty()) {
                v = L"not configured (set game_path in config.json)";
                vc = hexrgb(0xe0bd82);
            } else if (!file_exists(gpath)) {
                v = gname + L" · executable not found";
                vc = C_ERROR;
            } else {
                v = gname + L" · not running";
            }
            srow(L"Game", dot, v, vc);
        }
        // OpenWatch
        {
            COLORREF dot = app->childRunning ? C_SUCCESS : (ext_ow ? C_SUCCESS : (file_exists(owexe) ? C_DIM : C_ERROR));
            std::wstring v;
            COLORREF vc = C_INK;
            if (app->childRunning) {
                v = L"running · PID " + std::to_wstring(app->childPid) + L" (started by iris)";
            } else if (ext_ow) {
                v = L"external server running · PID " + std::to_wstring(app->extOpenwatchProcs[0]);
            } else if (!file_exists(owexe)) {
                v = L"bundled binary missing";
                vc = C_ERROR;
            } else {
                v = L"stopped · bundled build present";
            }
            srow(L"OpenWatch", dot, v, vc);
        }
        // Overlay
        srow(L"Overlay", kind_color(app->overlayKind), app->overlayStatus,
             app->overlayKind == 2 ? C_ERROR : C_INK);
        // Replay monitor
        {
            std::wstring v;
            if (app->cfg.auto_monitor) {
                v = app->statusReplay;
                if (v.rfind(L"Replay: ", 0) == 0) v = v.substr(8);
            } else if (app->ctlCacheValid && app->ctlFound) {
                v = app->statusReplay;
                if (v.rfind(L"Replay: ", 0) == 0) v = v.substr(8);
            } else {
                v = L"Auto-monitor off · on-demand capture only";
            }
            srow(L"Replay monitor", app->cfg.auto_monitor ? C_ACCENT : C_DIM, v, C_INK);
        }
        // First run
        {
            COLORREF dot = app->prepKind == 1 ? C_SUCCESS : (app->prepKind == 3 ? C_ACCENT : C_DIM);
            COLORREF vc = app->prepKind == 1 ? C_INK : (app->prepKind == 3 ? C_ACCENT : C_MUTED);
            srow(L"First run", dot, app->prepLine, vc);
        }
        if (prepBusy) draw_indeterminate(px, cardTop + cardH - 16, cw - 32, 4);

        double actTop = cardTop + cardH + 12;
        double actH = std::max(72.0, bottom - actTop);
        RECT acard = LR(x0, actTop, cw, actH);
        fill_round(app, dc, acard, sc(10), C_PANEL, C_CARD_BORDER, std::max(1, sc(1)));
        draw_text(dc, L"Activity", LR(px, actTop + 12, 200, 22), app->fonts.heading2, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        double ly = actTop + 38;
        double limit = actTop + actH - 12;
        auto act_line = [&](const std::wstring& text, int maxLines, HFONT f, COLORREF c, int lineH) {
            if (text.empty() || ly >= limit) return;
            int canLines = std::min(maxLines, std::max(0, (int)((limit - ly) / lineH)));
            if (canLines <= 0) return;
            draw_wrapped(dc, text, sc(px), sc(ly), sc(cw - 32), canLines, sc(lineH), f, c);
            ly += canLines * lineH;
        };
        if (!app->statusImport.empty()) {
            COLORREF c = app->statusImportKind == 2 ? C_ERROR : (app->statusImportKind == 1 ? C_SUCCESS : C_ACCENT);
            act_line(app->statusImport, 1, app->fonts.small, c, 17);
        }
        if (!app->footer_note.empty()) {
            COLORREF c = (contains_ci(app->footer_note, L"fail") || contains_ci(app->footer_note, L"refus") ||
                          contains_ci(app->footer_note, L"missing"))
                             ? C_ERROR
                             : C_ACCENT;
            act_line(app->footer_note, 1, app->fonts.small, c, 17);
        }
        act_line(app->statusFooter, 2, app->fonts.tiny, C_MUTED, 15);
        if (!app->overlayLogTail.empty()) act_line(L"Last overlay log: " + app->overlayLogTail, 1, app->fonts.tiny, C_DIM, 15);
        act_line(L"Logs: logs\\openwatch-prep.log · logs\\overlay-inject.log", 1, app->fonts.tiny, C_DIM, 15);
    } else if (app->tab == 1) {
        // -------------------------------------------------------------------
        // LIVE GAME TAB
        // -------------------------------------------------------------------
        double y = y0;
        draw_text(dc, L"Live Game", LR(x0, y, cw, 28), app->fonts.heading, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        y += 30;
        const std::wstring hint =
            L"Connected to remote server — open a replay in-game, then Scan Live Game → Harvest Replay.";
        draw_text(dc, hint, LR(x0, y, cw, 16), app->fonts.small, C_MUTED,
                  DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
        y += 16 + 10;
        const bool hasRisk = !app->liveInjectRiskNote.empty();
        const double statusH = hasRisk ? 98 : 78;
        RECT card = LR(x0, y, cw, statusH);
        fill_round(app, dc, card, sc(10), C_PANEL, C_CARD_BORDER, std::max(1, sc(1)));
        double rowY = y + 11;
        auto lrow = [&](const std::wstring& label, COLORREF dot, const std::wstring& value, COLORREF vcol) {
            fill_circle(app, dc, LR(x0 + 16 + 1, rowY + 6.5, 7, 7), dot, C_INVALID, 0);
            draw_text(dc, label, LR(x0 + 32, rowY, 96, 20), app->fonts.small, C_MUTED, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            draw_text(dc, value, LR(x0 + 132, rowY, cw - 32 - 116, 20), app->fonts.body, vcol,
                      DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            rowY += 20.5;
        };
        {
            std::wstring v;
            COLORREF vc = C_INK;
            if (app->gameRunning) {
                v = (gname.empty() ? std::wstring(L"game") : gname) + L" · PID " + std::to_wstring(app->gamePid) + L" · memory scan is read-only";
            } else if (gname.empty()) {
                v = L"not configured (set game_path in config.json)";
                vc = hexrgb(0xe0bd82);
            } else {
                v = gname + L" · not running — launch the game through OpenWatch first";
                vc = C_MUTED;
            }
            lrow(L"Game", app->gameRunning ? C_SUCCESS : C_DIM, v, vc);
        }
        {
            std::wstring rootText;
            COLORREF rc = C_INK;
            COLORREF dot = C_DIM;
            if (app->liveSel >= 0 && (size_t)app->liveSel < app->liveMatches.size() && app->liveMatches[app->liveSel].verified) {
                rootText = utf8_to_wide(app->liveMatches[app->liveSel].root);
                rc = C_ACCENT;
                dot = C_SUCCESS;
            } else {
                for (const auto& m : app->liveMatches) {
                    if (m.verified) {
                        rootText = utf8_to_wide(m.root);
                        rc = C_ACCENT;
                        dot = C_SUCCESS;
                        break;
                    }
                }
            }
            if (rootText.empty()) {
                rootText = app->liveRoots.empty()
                               ? L"—  ·  scan to detect (config " + trim_root_display(app->cfg.replay_root) + L")"
                               : app->liveRoots[0].url;
                rc = C_MUTED;
            }
            lrow(L"Replay root", dot, rootText, rc);
        }
        lrow(L"Overlay", kind_color(app->overlayKind), app->overlayStatus, app->overlayKind == 2 ? C_ERROR : C_INK);
        if (hasRisk) {
            fill_circle(app, dc, LR(x0 + 16 + 1, rowY + 6.5, 7, 7), hexrgb(0xe0bd82), C_INVALID, 0);
            draw_text(dc, L"Risk", LR(x0 + 32, rowY, 96, 20), app->fonts.small, hexrgb(0xe0bd82),
                      DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            draw_text(dc, app->liveInjectRiskNote, LR(x0 + 132, rowY, cw - 32 - 116, 20), app->fonts.small,
                      hexrgb(0xe0bd82), DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            rowY += 20.5;
        }

        y += statusH + 10;
        double bh = 36;
        bool scanning = busy && app->jobs.kind_int() == 6;
        bool harvesting = busy && app->jobs.kind_int() == 7;
        bool scan_enabled = app->gameRunning && !busy;
        double bx = x0;
        draw_button(bx, y, 140, bh, scanning ? L"Scanning…" : L"Scan Live Game", ACT_LIVE_SCAN, 0, scan_enabled, BTN_PRIMARY);
        bx += 140 + 6;
        if (scanning) {
            draw_button(bx, y, 66, bh, L"Cancel", ACT_CANCEL, 0, true, BTN_SECONDARY);
            bx += 66 + 6;
        }
        bool inject_enabled = app->gameRunning && !app->overlayWorking;
        draw_button(bx, y, 246, bh,
                    app->overlayWorking ? L"Injecting iris Full Suite…" : L"Inject iris Full Suite (Live Game)",
                    ACT_LIVE_INJECT, 0, inject_enabled, BTN_WARN);

        y += bh + 6;
        {
            std::wstring info;
            int ik = 0;
            if (scanning) {
                info = app->liveScanStatus.empty() ? L"Scanning game memory (read-only)…" : app->liveScanStatus;
                ik = 1;
            } else if (!app->gameRunning) {
                info = L"Game is not running — start the game through OpenWatch, then Scan Live Game.";
            } else if (!app->liveScanInfo.empty()) {
                info = app->liveScanInfo;
                ik = app->liveScanKind;
            } else {
                info = L"No scan yet for this game session — click Scan Live Game.";
            }
            COLORREF ic = ik == 1 ? C_ACCENT : (ik == 2 ? C_SUCCESS : (ik == 3 ? C_ERROR : C_MUTED));
            draw_text(dc, info, LR(x0, y, cw, 16), app->fonts.small, ic, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            y += 16 + 8;
        }

        const double msgH = 34;
        const double harvestH = 40;
        double harvestY = bottom - msgH - 6 - harvestH;
        double listTop = y;
        double listH = std::max(78.0, harvestY - 10 - listTop);
        RECT listCard = LR(x0, listTop, cw, listH);
        fill_round(app, dc, listCard, sc(10), C_PANEL, C_CARD_BORDER, std::max(1, sc(1)));
        draw_text(dc, L"Live replays", LR(x0 + 14, listTop + 9, 200, 22), app->fonts.heading2, C_INK,
                  DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        {
            size_t verifiedCount = 0;
            for (const auto& m : app->liveMatches)
                if (m.verified) ++verifiedCount;
            std::wstring ct = app->liveMatches.empty()
                                  ? std::wstring(L"none found")
                                  : (std::to_wstring(app->liveMatches.size()) + L" found · " + std::to_wstring(verifiedCount) +
                                     L" verified");
            draw_text(dc, ct, LR(x0 + 14, listTop + 9, cw - 28, 22), app->fonts.small, C_MUTED,
                      DT_RIGHT | DT_SINGLELINE | DT_VCENTER);
        }
        RECT listRect = LR(x0 + 8, listTop + 36, cw - 16, listH - 44);
        app->liveListRect = listRect;
        {
            const double rowH = 50.0, rowGap = 6.0;
            int n = (int)app->liveMatches.size();
            int rowStepDev = sc(rowH + rowGap);
            int contentH = n > 0 ? sc(4.0) + n * rowStepDev : 0;
            int listPxH = listRect.bottom - listRect.top;
            int maxScroll = std::max(0, contentH - listPxH);
            if (app->liveScroll > maxScroll) app->liveScroll = maxScroll;
            if (app->liveScroll < 0) app->liveScroll = 0;

            int saved = SaveDC(dc);
            HRGN clip = CreateRectRgn(listRect.left, listRect.top, listRect.right, listRect.bottom);
            SelectClipRgn(dc, clip);
            const MapModeCatalog& mcat = app_map_catalog(app);
            for (int i = 0; i < n; ++i) {
                int rowTopDev = listRect.top + sc(2) + i * rowStepDev - app->liveScroll;
                int rowBotDev = rowTopDev + sc(rowH);
                if (rowBotDev < listRect.top || rowTopDev > listRect.bottom) continue;
                const LiveMatch& m = app->liveMatches[i];
                int act = ACT_LIVE_ITEM_BASE + i;
                bool sel = app->liveSel == i;
                bool hov = app->hoverAct == act;
                bool kfocus = is_kfocus(act, 0);
                RECT rr{listRect.left + sc(4), rowTopDev, listRect.right - sc(8), rowBotDev};
                COLORREF rfill = sel ? (hov ? C_ACCENT_TINT_HOVER : C_ACCENT_TINT)
                                     : ((hov || kfocus) ? (kfocus ? C_ACCENT_TINT : C_ROW_HOVER) : C_ROW);
                fill_round(app, dc, rr, sc(8), rfill, (sel || kfocus) ? C_ACCENT_BORDER : C_INVALID,
                           std::max(1, sc((sel || kfocus) ? 2 : 1)));
                if (kfocus) stroke_round(app, dc, rr, sc(8), C_ACCENT, std::max(2, sc(2)));
                if (sel) {
                    RECT bar{rr.left + sc(4), rr.top + sc(10), rr.left + sc(7), rr.bottom - sc(10)};
                    fill_round(app, dc, bar, sc(2), C_ACCENT, C_INVALID, 0);
                }
                struct LPD { std::wstring text; COLORREF bg; COLORREF fg; int w; };
                std::vector<LPD> lpds;
                auto add_lpd = [&](const std::wstring& text, COLORREF bg, COLORREF fg) {
                    LPD pd;
                    pd.text = text;
                    pd.bg = bg;
                    pd.fg = fg;
                    pd.w = text_width(dc, text, app->fonts.smallStrong) + sc(18);
                    lpds.push_back(pd);
                };
                if (m.verified) {
                    if (export_saved(app, m.match_id)) {
                        add_lpd(L"LIVE", C_ACCENT_TINT_HOVER, C_ACCENT);
                        add_lpd(L"IMPORTED", C_PILL_OK_BG, C_SUCCESS);
                    } else {
                        add_lpd(L"LIVE", C_ACCENT_TINT_HOVER, C_ACCENT);
                    }
                } else if (m.status == "expired") {
                    add_lpd(L"EXPIRED", C_PILL_ERR_BG, C_ERROR);
                } else {
                    add_lpd(L"UNREACHABLE", C_PILL_NEUTRAL_BG, C_MUTED);
                }
                int pillH = sc(21);
                int gapP = sc(4);
                int totalW = 0;
                for (const auto& pd : lpds) totalW += pd.w + gapP;
                if (!lpds.empty()) totalW -= gapP;
                int px = rr.right - sc(10) - totalW;
                for (const auto& pd : lpds) {
                    RECT pr{px, rr.top + sc(7), px + pd.w, rr.top + sc(7) + pillH};
                    fill_round(app, dc, pr, pillH / 2, pd.bg, C_INVALID, 0);
                    draw_text(dc, pd.text, pr, app->fonts.smallStrong, pd.fg, DT_CENTER | DT_SINGLELINE | DT_VCENTER);
                    px += pd.w + gapP;
                }
                RECT tr{rr.left + sc(16), rr.top + sc(6), rr.right - sc(10) - totalW - sc(8), rr.top + sc(27)};
                std::wstring top_line = utf8_to_wide(m.match_id);
                std::wstring sub;
                if (m.verified) {
                    top_line = mcat.map_label(m.map) + L" · " + mcat.mode_label(m.mode);
                    const std::string short_id = m.match_id.size() > 8 ? m.match_id.substr(0, 8) : m.match_id;
                    sub = utf8_to_wide(short_id) + L" · " + fmt_mmss(m.duration_s) +
                          fmt_w(L" · %zu chunks · %s · %s", m.chunks,
                                human_size(m.wire_bytes).c_str(),
                                trim_root_display(utf8_to_wide(m.root)).c_str());
                } else {
                    sub = utf8_to_wide(m.error.empty() ? std::string("manifest unavailable") : m.error);
                    if (m.manifest_ref) sub += L" · replay open in game";
                    else sub += L" · " + std::to_wstring(m.memory_hits) + L" memory hits";
                }
                draw_text(dc, top_line, tr, m.verified ? app->fonts.bodyStrong : app->fonts.mono,
                          sel ? C_INK : hexrgb(0xe9e9e6), DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                RECT sr{rr.left + sc(16), rr.top + sc(27), rr.right - sc(10), rr.bottom - sc(4)};
                draw_text(dc, sub, sr, app->fonts.small, sel ? hexrgb(0xc9c4de) : C_MUTED,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                Hit h;
                h.r = rr;
                IntersectRect(&h.r, &rr, &listRect);
                if (!IsRectEmpty(&h.r)) {
                    h.act = act;
                    h.param = 0;
                    h.enabled = true;
                    h.focusable = true;
                    app->hits.push_back(h);
                }
            }
            RestoreDC(dc, saved);
            DeleteObject(clip);

            if (n == 0) {
                std::wstring l1, l2;
                if (scanning) {
                    l1 = L"Scanning game memory (read-only)…";
                    l2 = L"Looking for replay ids (r/<id>/) and replay roots in the running game.";
                } else if (!app->liveScanned) {
                    l1 = L"No scan yet.";
                    l2 = L"Click Scan Live Game to look for replay ids in the running game.";
                } else {
                    l1 = L"No replay ids found in game memory.";
                    l2 = L"In-game: Career → Replays → open a replay (or press Share), then Scan Live Game.";
                }
                int midY = (listRect.top + listRect.bottom) / 2;
                RECT r1{listRect.left + sc(16), midY - sc(20), listRect.right - sc(16), midY - sc(2)};
                RECT r2{listRect.left + sc(16), midY + sc(2), listRect.right - sc(16), midY + sc(20)};
                draw_text(dc, l1, r1, scanning ? app->fonts.bodyStrong : app->fonts.body, scanning ? C_ACCENT : C_MUTED,
                          DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                draw_text(dc, l2, r2, app->fonts.small, C_DIM, DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            } else {
                draw_scrollbar(app, dc, listRect, app->liveScroll, maxScroll, contentH, sc(1) > 1 ? sc(1) : 1);
            }
        }

        // Harvest row
        bool selected_verified = app->liveSel >= 0 && (size_t)app->liveSel < app->liveMatches.size() &&
                                 app->liveMatches[app->liveSel].verified;
        bool harvest_enabled = selected_verified && !busy;
        draw_button(x0, harvestY, 172, harvestH, harvesting ? L"Harvesting…" : L"Harvest Replay", ACT_LIVE_HARVEST, 0,
                    harvest_enabled, BTN_PRIMARY);
        double hx = x0 + 172 + 8;
        if (harvesting) {
            draw_button(hx, harvestY, 82, harvestH, L"Cancel", ACT_CANCEL, 0, true, BTN_SECONDARY);
            hx += 82 + 8;
        }
        if (x0 + cw - hx > 150) {
            draw_text(dc, L"Strict · no partial files", LR(hx, harvestY, x0 + cw - hx, harvestH), app->fonts.small, C_DIM,
                      DT_RIGHT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
        }
        // Harvest message / progress
        {
            std::wstring msg;
            COLORREF mc = C_DIM;
            if (harvesting) {
                msg = app->liveHarvestText.empty() ? L"Starting strict harvest…" : app->liveHarvestText;
                mc = C_ACCENT;
            } else if (app->liveHarvestKind == 2) {
                msg = app->liveHarvestText;
                mc = C_SUCCESS;
            } else if (app->liveHarvestKind == 3) {
                msg = app->liveHarvestText;
                mc = C_ERROR;
            } else if (app->liveHarvestKind == 4 || app->liveHarvestKind == 1) {
                msg = app->liveHarvestText;
                mc = C_MUTED;
            } else {
                msg = L"Select a verified replay, then Harvest Replay. Headless HTTP harvest (manifest → chunks → verify → assemble); output: " +
                      export_dir_path(app);
            }
            draw_wrapped(dc, msg, sc(x0), sc(bottom - msgH), sc(cw), 2, sc(16), app->fonts.small, mc);
        }
    } else {
        // -------------------------------------------------------------------
        // REPLAYS TAB -- Library / Settings sub-tabs
        // -------------------------------------------------------------------
        double y = y0;
        draw_text(dc, L"Replays", LR(x0, y, 104, 26), app->fonts.heading, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        // Segmented sub-tabs: Library | Settings (default Library).
        {
            const double tabH = 26, tabW = 88, tabGap = 4;
            double tx = x0 + 108;
            const wchar_t* tabNames[2] = {L"Library", L"Settings"};
            int tabActs[2] = {ACT_REPLAYS_SUBTAB_LIBRARY, ACT_REPLAYS_SUBTAB_SETTINGS};
            for (int i = 0; i < 2; ++i) {
                bool sel = app->replaysSubTab == i;
                bool hov = is_hover(tabActs[i], 0);
                bool kfocus = is_kfocus(tabActs[i], 0);
                RECT tr = LR(tx, y + 1, tabW, tabH);
                COLORREF fill = sel ? (hov ? C_ACCENT_TINT_HOVER : C_ACCENT_TINT)
                                    : ((hov || kfocus) ? C_ROW_HOVER : C_ROW);
                COLORREF border = (sel || kfocus) ? C_ACCENT_BORDER : (hov ? C_BTN_BORDER_HOVER : C_CARD_BORDER);
                fill_round(app, dc, tr, sc(8), fill, border, std::max(1, sc(1)));
                if (kfocus) stroke_round(app, dc, tr, sc(8), C_ACCENT, std::max(2, sc(2)));
                draw_text(dc, tabNames[i], tr, sel ? app->fonts.bodyStrong : app->fonts.body,
                          (sel || hov || kfocus) ? C_INK : C_MUTED, DT_CENTER | DT_SINGLELINE | DT_VCENTER);
                add_hit(tabActs[i], 0, tx, y + 1, tabW, tabH, true, true);
                tx += tabW + tabGap;
            }
        }
        y += 26 + 8;
        const bool localBusy = busy && app->jobs.kind_int() == 5;
        const bool captureBusy = busy && app->jobs.kind_int() == 2;
        const bool addBusy = busy && app->jobs.kind_int() == 9;
        const bool srv_running = offline_server_running_cached(app);
        const bool stale_marker = stale_admin_marker_ui(app);

        if (app->replaysSubTab == 0) {
            // ---------------- Library sub-tab (concise) ----------------
            const double topRowH = 28;
            {
                const double addW = 112;
                draw_button(x0 + cw - addW, y, addW, topRowH, addBusy ? L"Adding…" : L"Add Demo…",
                            ACT_REPLAYS_ADD_DEMO, 0, !busy, BTN_PRIMARY);
            }
            y += topRowH + 8;
            const double statusH = 48;
            double statusTop = bottom - statusH;
            double mainTop = y;
            double mainH = std::max(140.0, statusTop - 8 - mainTop);  // reflow down to small logical heights
            double leftW = (cw - 10) * 0.46;
            double rightX = x0 + leftW + 10;
            double rightW = cw - leftW - 10;

        // ---- Left: combined list (library rows + live-only virtual rows)
        RECT listCard = LR(x0, mainTop, leftW, mainH);
        fill_round(app, dc, listCard, sc(10), C_PANEL, C_CARD_BORDER, std::max(1, sc(1)));
        draw_text(dc, L"Replays", LR(x0 + 14, mainTop + 6, 120, 20), app->fonts.heading2, C_INK,
                  DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        {
            std::wstring ct = std::to_wstring(app->rows.size()) +
                              (app->rows.size() == 1 ? L" replay" : L" replays");
            draw_text(dc, ct, LR(x0 + 14, mainTop + 6, leftW - 28, 20), app->fonts.small, C_MUTED,
                      DT_RIGHT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
        }
        RECT listRect = LR(x0 + 8, mainTop + 30, leftW - 16, mainH - 36);
        app->replaysListRect = listRect;
        {
            const double rowH = 30.0, rowGap = 4.0;
            int n = (int)app->rows.size();
            int rowStepDev = sc(rowH + rowGap);
            int contentH = n > 0 ? sc(4.0) + n * rowStepDev : 0;
            int listPxH = listRect.bottom - listRect.top;
            int maxScroll = std::max(0, contentH - listPxH);
            if (app->replaysScroll > maxScroll) app->replaysScroll = maxScroll;
            if (app->replaysScroll < 0) app->replaysScroll = 0;
            int saved = SaveDC(dc);
            HRGN clip = CreateRectRgn(listRect.left, listRect.top, listRect.right, listRect.bottom);
            SelectClipRgn(dc, clip);
            for (int i = 0; i < n; ++i) {
                int rowTopDev = listRect.top + sc(2) + i * rowStepDev - app->replaysScroll;
                int rowBotDev = rowTopDev + sc(rowH);
                if (rowBotDev < listRect.top || rowTopDev > listRect.bottom) continue;
                const ReplayRow& row = app->rows[(size_t)i];
                int act = ACT_REPLAYS_ITEM_BASE + i;
                bool sel = app->exportSel == i;
                bool hov = app->hoverAct == act;
                bool kfocus = is_kfocus(act, 0);
                RECT rr{listRect.left + sc(4), rowTopDev, listRect.right - sc(8), rowBotDev};
                COLORREF rfill = sel ? (hov ? C_ACCENT_TINT_HOVER : C_ACCENT_TINT)
                                     : ((hov || kfocus) ? (kfocus ? C_ACCENT_TINT : C_ROW_HOVER) : C_ROW);
                fill_round(app, dc, rr, sc(8), rfill, (sel || kfocus) ? C_ACCENT_BORDER : C_INVALID,
                           std::max(1, sc((sel || kfocus) ? 2 : 1)));
                if (kfocus) stroke_round(app, dc, rr, sc(8), C_ACCENT, std::max(2, sc(2)));
                if (sel) {
                    RECT bar{rr.left + sc(4), rr.top + sc(9), rr.left + sc(7), rr.bottom - sc(9)};
                    fill_round(app, dc, bar, sc(2), C_ACCENT, C_INVALID, 0);
                }
                // Single-line row: display name + tag pills (LIVE purple, IMPORTED green,
                // LIVE + IMPORTED as two pills, RECORDED amber; PARTIAL / EXPIRED red warnings).
                std::vector<std::wstring> pills;
                if (row.tags.primary == "LIVE + IMPORTED") {
                    pills.push_back(L"LIVE");
                    pills.push_back(L"IMPORTED");
                } else if (!row.tags.primary.empty()) {
                    pills.push_back(utf8_to_wide(row.tags.primary));
                }
                if (row.tags.partial) pills.push_back(L"PARTIAL");
                if (row.tags.expired) pills.push_back(L"EXPIRED");
                struct PD { std::wstring text; COLORREF bg; COLORREF fg; int w; };
                std::vector<PD> pds;
                int pillsTotal = 0;
                int pillH = sc(16);
                for (const auto& pt : pills) {
                    PD pd;
                    pd.text = pt;
                    if (pt == L"LIVE") { pd.bg = C_ACCENT_TINT_HOVER; pd.fg = C_ACCENT; }
                    else if (pt == L"IMPORTED") { pd.bg = C_PILL_OK_BG; pd.fg = C_SUCCESS; }
                    else if (pt == L"RECORDED") { pd.bg = C_PILL_REC_BG; pd.fg = C_PILL_REC_FG; }
                    else if (pt == L"PARTIAL" || pt == L"EXPIRED") { pd.bg = C_PILL_ERR_BG; pd.fg = C_ERROR; }
                    else { pd.bg = C_PILL_NEUTRAL_BG; pd.fg = C_MUTED; }
                    pd.w = text_width(dc, pt, app->fonts.smallStrong) + sc(12);
                    pillsTotal += pd.w + sc(4);
                    pds.push_back(pd);
                }
                int rightEdge = rr.right - sc(8);
                int px = rightEdge - pillsTotal;
                for (const auto& pd : pds) {
                    RECT pr{px, rr.top + sc(7), px + pd.w, rr.top + sc(7) + pillH};
                    fill_round(app, dc, pr, pillH / 2, pd.bg, C_INVALID, 0);
                    draw_text(dc, pd.text, pr, app->fonts.smallStrong, pd.fg, DT_CENTER | DT_SINGLELINE | DT_VCENTER);
                    px += pd.w + sc(4);
                }
                std::wstring title;
                if (row.live_only)
                    title = default_live_or_store_title(row.live.map, row.live.mode, L"Replay ", row.live.match_id);
                else if (row.store_only)
                    title = default_live_or_store_title(decode_map_mode_id(row.store_entry.map),
                                                        decode_map_mode_id(row.store_entry.mode), L"Recording ",
                                                        row.store_entry.match_id);
                else title = row.entry.meta.display_name;
                RECT nr{rr.left + sc(14), rr.top + sc(2), rightEdge - pillsTotal - sc(2), rr.bottom - sc(2)};
                draw_text(dc, title, nr, sel ? app->fonts.bodyStrong : app->fonts.body, C_INK,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                Hit h;
                h.r = rr;
                IntersectRect(&h.r, &rr, &listRect);
                if (!IsRectEmpty(&h.r)) {
                    h.act = act;
                    h.param = 0;
                    h.enabled = true;
                    h.focusable = true;
                    app->hits.push_back(h);
                }
            }
            RestoreDC(dc, saved);
            DeleteObject(clip);
            if (n == 0) {
                int midY = (listRect.top + listRect.bottom) / 2;
                RECT r1{listRect.left + sc(10), midY - sc(20), listRect.right - sc(10), midY - sc(2)};
                RECT r2{listRect.left + sc(10), midY + sc(2), listRect.right - sc(10), midY + sc(22)};
                draw_text(dc, L"No replays in the library yet.", r1,
                          app->fonts.body, C_MUTED, DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                draw_text(dc, L"Add Demo… to get started, or harvest a live replay.",
                          r2, app->fonts.small, C_DIM, DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            } else {
                draw_scrollbar(app, dc, listRect, app->replaysScroll, maxScroll, contentH, sc(1) > 1 ? sc(1) : 1);
            }
        }

        // ---- Right: details pane (concise library info + essential actions)
        RECT dcard = LR(rightX, mainTop, rightW, mainH);
        fill_round(app, dc, dcard, sc(10), C_PANEL, C_CARD_BORDER, std::max(1, sc(1)));
        draw_text(dc, L"Details", LR(rightX + 14, mainTop + 5, 160, 18), app->fonts.heading2, C_INK,
                  DT_LEFT | DT_SINGLELINE | DT_VCENTER);
        const bool hasSel = app->exportSel >= 0 && (size_t)app->exportSel < app->rows.size();
        if (!hasSel) {
            app->nameFieldRect = RECT{0, 0, 0, 0};
            app->dateFieldRect = RECT{0, 0, 0, 0};
            int midY = (int)(mainTop + mainH / 2);
            RECT r1{sc(rightX + 14), midY - sc(22), sc(rightX + rightW - 14), midY - sc(4)};
            RECT r2{sc(rightX + 14), midY, sc(rightX + rightW - 14), midY + sc(18)};
            draw_text(dc, L"Select a replay to view its details.", r1, app->fonts.body, C_MUTED,
                      DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            draw_text(dc, L"Name, date, export and live actions appear here.", r2, app->fonts.small, C_DIM,
                      DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
        } else {
            const ReplayRow& row = app->rows[(size_t)app->exportSel];
            const bool liveOnly = row.live_only;
            const bool storeOnly = row.store_only;
            const bool noLibrary = liveOnly || storeOnly;
            const ReplayMeta* mp = noLibrary ? nullptr : &row.entry.meta;
            const ExportFile* efp = noLibrary ? nullptr : &row.entry.file;
            const bool partial = efp ? efp->partial : false;
            const bool metaBroken = !noLibrary && mp && (mp->meta_invalid || mp->meta_unreadable);
            const bool editable = !noLibrary && !partial && !metaBroken;
            const std::wstring dispName =
                liveOnly ? default_live_or_store_title(row.live.map, row.live.mode, L"Replay ", row.live.match_id)
                         : (storeOnly ? default_live_or_store_title(decode_map_mode_id(row.store_entry.map),
                                                                    decode_map_mode_id(row.store_entry.mode),
                                                                    L"Recording ", row.store_entry.match_id)
                                      : mp->display_name);
            const double dx = rightX + 14;
            const double dw = rightW - 28;
            double dy = mainTop + 29;
            auto draw_field_small = [&](const RECT& fr, const std::wstring& text, const std::wstring& placeholder,
                                        bool focused, bool enabledField, int caret, int selA, int selB) {
                fill_round(app, dc, fr, sc(6),
                           enabledField ? (focused ? hexrgb(0x1b1830) : hexrgb(0x15161a)) : hexrgb(0x1b1c1f),
                           focused ? C_ACCENT : (enabledField ? C_BTN_BORDER : C_DISABLED_BORDER),
                           std::max(1, sc(focused ? 2 : 1)));
                RECT ir{fr.left + sc(8), fr.top, fr.right - sc(8), fr.bottom};
                std::wstring shown = text.empty() && !focused ? placeholder : text;
                COLORREF tc = enabledField ? ((text.empty() && !focused) ? C_DIM : C_INK) : C_MUTED;
                if (focused && enabledField) {
                    int n = (int)text.size();
                    int ca = std::max(0, std::min(n, caret));
                    selA = std::max(0, std::min(n, selA));
                    selB = std::max(0, std::min(n, selB));
                    int prefixToCaret = text_width(dc, text.substr(0, (size_t)ca), app->fonts.body);
                    EditFieldGeometry fg = compute_edit_field_geometry(fr.left, fr.right, (int)app->dpi, prefixToCaret);
                    int savedDC = SaveDC(dc);
                    IntersectClipRect(dc, ir.left, ir.top + sc(2), ir.right, ir.bottom - sc(2));
                    if (selB > selA) {
                        int x1 = fg.text_left + text_width(dc, text.substr(0, (size_t)selA), app->fonts.body);
                        int x2 = fg.text_left + text_width(dc, text.substr(0, (size_t)selB), app->fonts.body);
                        RECT hr{x1, fr.top + sc(4), x2, fr.bottom - sc(4)};
                        fill_round(app, dc, hr, sc(2), hexrgb(0x463a82), C_INVALID, 0);
                    }
                    int fullW = text_width(dc, text, app->fonts.body);
                    RECT tr{fg.text_left, fr.top, fg.text_left + fullW + sc(6), fr.bottom};
                    draw_text(dc, text, tr, app->fonts.body, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
                    int cx = fg.text_left + prefixToCaret;
                    draw_line(app, dc, cx, fr.top + sc(5), cx, fr.bottom - sc(5), C_ACCENT, std::max(1, sc(2)));
                    RestoreDC(dc, savedDC);
                } else {
                    draw_text(dc, shown, ir, app->fonts.body, tc, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                }
            };
            // Name row
            draw_text(dc, L"Name", LR(dx, dy, 40, 22), app->fonts.small, C_MUTED, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            RECT nfr = LR(dx + 42, dy, dw - 42, 22);
            app->nameFieldRect = editable ? nfr : RECT{0, 0, 0, 0};
            {
                bool focus = app->activeEdit == 1 && editable;
                int sa = 0, sb = 0;
                if (focus) edit_sel_bounds(app, sa, sb);
                if (!editable) {
                    std::wstring shownName = liveOnly ? (dispName + L"  (live-only)")
                                                      : (storeOnly ? (dispName + L"  (recorded)") : mp->display_name);
                    draw_field_small(nfr, shownName, L"", false, false, 0, 0, 0);
                } else {
                    draw_field_small(nfr, app->editName, L"Replay name", focus, true, app->editCaret, sa, sb);
                    add_hit(ACT_EDIT_NAME, 0, dx + 42, dy, dw - 42, 22, true, true);
                }
            }
            dy += 25;
            // Date row (local time)
            draw_text(dc, L"Date", LR(dx, dy, 40, 22), app->fonts.small, C_MUTED, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            RECT dfr = LR(dx + 42, dy, dw - 42, 22);
            app->dateFieldRect = editable ? dfr : RECT{0, 0, 0, 0};
            {
                bool focus = app->activeEdit == 2 && editable;
                int sa = 0, sb = 0;
                if (focus) edit_sel_bounds(app, sa, sb);
                if (!editable) {
                    std::wstring shownDate = liveOnly ? std::wstring(L"—")
                                                      : (storeOnly
                                                             ? local_display_from_iso(utf8_to_wide(
                                                                   !row.store_entry.start.empty() ? row.store_entry.start
                                                                                                  : row.store_entry.end))
                                                             : local_display_from_iso(mp->happened_at));
                    draw_field_small(dfr, shownDate, L"", false, false, 0, 0, 0);
                } else {
                    draw_field_small(dfr, app->editDate, L"YYYY-MM-DD HH:MM", focus, true, app->editCaret, sa, sb);
                    add_hit(ACT_EDIT_DATE, 0, dx + 42, dy, dw - 42, 22, true, true);
                }
            }
            dy += 25;
            // Metadata line: source/duration/size/partial for library rows;
            // duration/chunks/size for live-only rows.
            {
                std::wstring meta;
                COLORREF mc = liveOnly ? C_ACCENT : C_MUTED;
                if (liveOnly) {
                    if (row.live.verified) {
                        meta = L"Live-only · " + fmt_mmss(row.live.duration_s) +
                               fmt_w(L" · %zu chunks · ", row.live.chunks) + human_size(row.live.wire_bytes);
                    } else {
                        meta = L"Live-only — not saved to the library yet.";
                    }
                } else if (storeOnly) {
                    double dur = row.store_entry.seconds;
                    if (dur <= 0.0 && row.store_entry.start_epoch > 0 && row.store_entry.end_epoch > row.store_entry.start_epoch)
                        dur = (double)(row.store_entry.end_epoch - row.store_entry.start_epoch);
                    meta = L"Source: recorded";
                    if (dur > 0.0) meta += L" · " + fmt_mmss(dur);
                    else meta += L" · duration unknown";
                    meta += L" · " + human_size(row.store_entry.bytes);
                } else {
                    meta = L"Source: " + utf8_to_wide(mp->source);
                    if (mp->duration_s > 0.0) meta += L" · " + fmt_mmss(mp->duration_s);
                    else meta += L" · duration unknown";
                    meta += L" · " + human_size(efp->size);
                    if (partial) meta += L" · PARTIAL";
                }
                draw_text(dc, meta, LR(dx, dy, dw, 14), app->fonts.tiny, mc,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            }
            dy += 16;
            // Status / editing notice line (fixed slot to keep buttons stable).
            {
                std::wstring info;
                COLORREF ic = C_MUTED;
                if (metaBroken) {
                    info = utf8_to_wide(mp->meta_error) + L" — original preserved; use Repair Metadata.";
                    ic = hexrgb(0xe0bd82);
                } else if (app->activeEdit != 0 && app->detailsStatusKind == 2 && !app->detailsStatus.empty()) {
                    info = app->detailsStatus;
                    ic = C_ERROR;
                } else if (app->activeEdit != 0 && editable) {
                    info = L"Enter or Save Details to commit · Esc cancels.";
                    ic = C_DIM;
                } else if (!app->detailsStatus.empty()) {
                    info = app->detailsStatus;
                    ic = app->detailsStatusKind == 2 ? C_ERROR : (app->detailsStatusKind == 1 ? C_SUCCESS : C_MUTED);
                } else if (liveOnly && !row.live.verified && !row.live.error.empty()) {
                    info = utf8_to_wide(row.live.error);
                    ic = C_DIM;
                } else if (storeOnly) {
                    info = L"Read-only recording — extract to edit and export.";
                    ic = C_DIM;
                } else if (partial) {
                    info = L"Partial capture — editing disabled.";
                    ic = hexrgb(0xe0bd82);
                }
                if (!info.empty()) {
                    draw_text(dc, info, LR(dx, dy, dw, 14), app->fonts.tiny, ic,
                              DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                }
            }
            dy += 16;
            // Save / Delete row (store-only rows get the primary Extract to Library action)
            const double rowBH = 26;
            const double bw2 = (dw - 6) / 2;
            if (storeOnly) {
                draw_button(dx, dy, dw, rowBH, L"Extract to Library", ACT_REPLAYS_EXTRACT_RECORDING, 0,
                            !busy && row.store_healthy, BTN_PRIMARY);
                dy += rowBH + 7;
            } else {
                if (metaBroken) {
                    draw_button(dx, dy, bw2, rowBH, L"Repair Metadata…", ACT_REPAIR_META, 0, !busy, BTN_WARN);
                } else {
                    draw_button(dx, dy, bw2, rowBH, L"Save Details", ACT_SAVE_DETAILS, 0, editable && !busy, BTN_PRIMARY);
                }
                draw_button(dx + bw2 + 6, dy, bw2, rowBH, partial ? L"Delete Partial" : L"Delete Library Copy",
                            ACT_DELETE_REPLAY, 0, !liveOnly && !busy, BTN_DANGER);
                dy += rowBH + 7;
            }
            // Compact library info (plain lines, no cards/badges)
            if (storeOnly) {
                draw_text(dc, L"Library: not extracted — exists only in Play Offline store", LR(dx, dy, dw, 14),
                          app->fonts.tiny, C_MUTED, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                dy += 15;
                draw_text(dc, L"Offline: in Play Offline store", LR(dx, dy, dw, 14), app->fonts.tiny, C_DIM,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                dy += 15;
                draw_text(dc, career_status_text(app->cfg, row.career_visible, row.career_reason), LR(dx, dy, dw, 14),
                          app->fonts.tiny, C_DIM, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                dy += 15;
                if (!row.store_entry.file.empty()) {
                    draw_text(dc, L"Store file: " + utf8_to_wide(row.store_entry.file), LR(dx, dy, dw, 14),
                              app->fonts.tiny, C_DIM, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    dy += 15;
                }
                dy += 4;
            } else if (!liveOnly) {
                // Split the library path across two lines so it is never clipped at min width.
                std::wstring lpath = efp->name;
                size_t bs = lpath.find_last_of(L"\\/");
                std::wstring ldir = bs == std::wstring::npos ? std::wstring() : lpath.substr(0, bs);
                std::wstring lfile = bs == std::wstring::npos ? lpath : lpath.substr(bs + 1);
                COLORREF lc = partial ? hexrgb(0xf0958b) : C_MUTED;
                if (!ldir.empty()) {
                    draw_text(dc, L"Library: " + ldir + L"\\", LR(dx, dy, dw, 14), app->fonts.tiny, lc,
                              DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    dy += 15;
                    draw_text(dc, L"  " + lfile + (partial ? L" · PARTIAL" : L""), LR(dx, dy, dw, 14),
                              app->fonts.tiny, lc, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    dy += 15;
                } else {
                    draw_text(dc, L"Library: " + lpath + (partial ? L" · PARTIAL" : L""), LR(dx, dy, dw, 14),
                              app->fonts.tiny, lc, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    dy += 15;
                }
                std::wstring off;
                if (partial)
                    off = L"Offline: not synced (partial capture)";
                else if (!row.store_index_present)
                    off = L"Offline: not in Play Offline store — syncs on next Play Offline (or Sync Now)";
                else if (!row.store_healthy)
                    off = L"Offline: store copy missing/damaged — sync will repair";
                else
                    off = L"Offline: in Play Offline store";
                draw_text(dc, off, LR(dx, dy, dw, 14), app->fonts.tiny, C_DIM,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                dy += 15;
                if (!partial && row.store_index_present) {
                    draw_text(dc, career_status_text(app->cfg, row.career_visible, row.career_reason),
                              LR(dx, dy, dw, 14), app->fonts.tiny, C_DIM,
                              DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    dy += 15;
                } else if (!partial) {
                    draw_text(dc, L"Career: not listed - not in Play Offline store",
                              LR(dx, dy, dw, 14), app->fonts.tiny, C_DIM,
                              DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    dy += 15;
                }
                dy += 5;
                draw_button(dx, dy, dw, 24, L"Export Bundle…", ACT_REPLAYS_EXPORT_BUNDLE, 0, !partial && !busy,
                            BTN_SECONDARY);
                dy += 24 + 10;
            } else {
                dy += 2;
            }
            // Live origin (compact plain lines + essential live actions)
            const bool localOrigin =
                !liveOnly && !storeOnly && mp && mp->live_origin.present && is_local_offline_root(mp->live_origin.root);
            bool showLive = !localOrigin && (liveOnly || (!storeOnly && mp && mp->live_origin.present));
            if (localOrigin) {
                draw_text(dc, L"Local source · recorded via Play Offline store", LR(dx, dy, dw, 15), app->fonts.tiny,
                          C_DIM, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                dy += 15 + 4;
            } else if (showLive) {
                std::string statusStr, rootStr, midStr, seenStr;
                if (liveOnly) {
                    statusStr = "live";
                    rootStr = row.live.root;
                    midStr = row.live.match_id;
                } else {
                    statusStr = mp->live_origin.status;
                    rootStr = mp->live_origin.root;
                    midStr = mp->live_origin.match_id.empty() ? mp->match_id : mp->live_origin.match_id;
                    seenStr = mp->live_origin.last_seen_utc;
                }
                bool isLive = liveOnly ? row.tags.live : is_live_origin_live(mp->live_origin);
                bool isExp = liveOnly ? row.tags.expired : is_live_origin_expired(mp->live_origin);
                std::wstring st = isLive ? L"LIVE"
                                         : (isExp ? L"EXPIRED"
                                                  : utf8_to_wide(statusStr.empty() ? std::string("unknown") : statusStr));
                std::wstring rootDisp = rootStr.empty() ? std::wstring(L"—") : trim_root_display(utf8_to_wide(rootStr));
                std::wstring line1 = L"Live origin · " + st + L" · " + rootDisp;
                draw_text(dc, line1, LR(dx, dy, dw, 15), app->fonts.tiny,
                          isLive ? C_ACCENT : (isExp ? C_ERROR : C_MUTED),
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                dy += 16;
                std::wstring line2 = L"match " + utf8_to_wide(midStr);
                draw_text(dc, line2, LR(dx, dy, dw, 14), app->fonts.tiny, C_DIM,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                dy += 15;
                std::wstring line3;
                if (!seenStr.empty()) line3 = L"Last seen: " + local_display_from_iso(utf8_to_wide(seenStr));
                else if (liveOnly) line3 = L"Last seen: live scan";
                if (!line3.empty()) {
                    draw_text(dc, line3, LR(dx, dy, dw, 14), app->fonts.tiny, C_DIM,
                              DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    dy += 15;
                }
                dy += 6;
                bool check_en = !busy && !rootStr.empty();
                bool harvest_en = !busy && (liveOnly ? (row.live.verified && !row.live.root.empty()) : !rootStr.empty());
                const double b1 = 88, b2 = 120, gapB = 6;
                draw_button(dx, dy, b1, 24, L"Check Live", ACT_REPLAYS_CHECK_LIVE, 0, check_en, BTN_SECONDARY);
                draw_button(dx + b1 + gapB, dy, b2, 24, L"Harvest Replay", ACT_REPLAYS_HARVEST_SELECTED, 0, harvest_en,
                            liveOnly ? BTN_PRIMARY : BTN_SECONDARY);
                dy += 24 + 4;
            }
        }

        // ---- Bottom status box (Library)
        RECT sb = LR(x0, statusTop, cw, statusH);
        fill_round(app, dc, sb, sc(10), C_PANEL, C_CARD_BORDER, std::max(1, sc(1)));
        {
            double sx = x0 + 14, sy = statusTop + 3.5;
            auto sline = [&](const std::wstring& text, COLORREF c, HFONT f) {
                if (text.empty() || sy > statusTop + statusH - 11) return;
                draw_text(dc, text, LR(sx, sy, cw - 28, 14), f, c, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                sy += 14.5;
            };
            COLORREF hc = (contains_ci(app->statusHarvest, L"failed") || contains_ci(app->statusHarvest, L"fail"))
                              ? C_ERROR
                              : C_MUTED;
            COLORREF cc = C_MUTED;
            if (contains_ci(app->statusCapture, L"failed")) cc = C_ERROR;
            else if (contains_ci(app->statusCapture, L"complete") && !contains_ci(app->statusCapture, L"partial"))
                cc = C_SUCCESS;
            int lines = 0;
            if (!app->metaWarnText.empty()) {
                sline(app->metaWarnText, hexrgb(0xe0bd82), app->fonts.small);
                ++lines;
            }
            if (lines < 2 && !app->statusImport.empty()) {
                sline(app->statusImport, kind_color(app->statusImportKind == 2 ? 2 : (app->statusImportKind == 1 ? 1 : 0)),
                      app->fonts.small);
                ++lines;
                if (lines < 2 && !app->statusHarvest.empty()) {
                    sline(app->statusHarvest, hc, app->fonts.small);
                    ++lines;
                }
            } else if (lines < 2 && !app->statusHarvest.empty()) {
                sline(app->statusHarvest, hc, app->fonts.small);
                ++lines;
            }
            if (lines < 3 && !app->statusCapture.empty() && contains_ci(app->statusCapture, L"failed")) {
                sline(app->statusCapture, cc, app->fonts.small);
                ++lines;
            }
            if (lines < 3) {
                if (stale_marker)
                    sline(L"Stale Play Offline marker detected (OpenWatch not running) — Settings → Clear Stale Marker…",
                          hexrgb(0xe0bd82), app->fonts.small);
                else if (srv_running)
                    sline(L"Play Offline is running — library demos sync on the next Play Offline.", C_DIM, app->fonts.small);
                else
                    sline(L"Tip: drop .prp files/folders onto the window to Add Demo · metadata lives in <match>\\meta.json.",
                          C_DIM, app->fonts.small);
            }
        }
        } else {
            // ---------------- Settings sub-tab (grouped, roomy) ----------------
            app->replaysListRect = RECT{};
            app->nameFieldRect = RECT{0, 0, 0, 0};
            app->dateFieldRect = RECT{0, 0, 0, 0};
            auto card = [&](double cy, double ch, const wchar_t* title) {
                RECT cr = LR(x0, cy, cw, ch);
                fill_round(app, dc, cr, sc(10), C_PANEL, C_CARD_BORDER, std::max(1, sc(1)));
                draw_text(dc, title, LR(x0 + 16, cy + 10, cw - 32, 22), app->fonts.heading2, C_INK,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            };
            // Card 1: Automation & Capture
            double c1y = y, c1h = 138;
            card(c1y, c1h, L"Automation & Capture");
            {
                double bx = x0 + 16;
                double cbw = draw_checkbox(bx, c1y + 49, L"Auto-harvest local replays", app->cfg.harvest_local_auto,
                                           ACT_TOGGLE_AUTO_HARVEST);
                bx += cbw + 18;
                draw_checkbox(bx, c1y + 49, L"Auto-monitor live capture", app->cfg.auto_monitor, ACT_TOGGLE_AUTO_MONITOR);
                draw_text(dc, L"Auto-harvest extracts new state\\local\\replays recordings (existing library copies are never overwritten). Auto-monitor scans read-only.",
                          LR(x0 + 16, c1y + 69, cw - 32, 14), app->fonts.tiny, C_DIM,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                double by = c1y + 92, bh = 32;
                bool capture_ok = app->gameRunning && !busy;
                bx = x0 + 16;
                draw_button(bx, by, 132, bh, captureBusy ? L"Capturing…" : L"Capture Replay", ACT_REPLAYS_CAPTURE, 0,
                            capture_ok, BTN_SECONDARY);
                bx += 132 + 6;
                if (captureBusy) {
                    draw_button(bx, by, 68, bh, L"Cancel", ACT_CANCEL, 0, true, BTN_SECONDARY);
                    bx += 68 + 6;
                } else {
                    bx += 6;
                }
                draw_button(bx, by, 128, bh, localBusy ? L"Harvesting…" : L"Harvest Local", ACT_REPLAYS_HARVEST, 0, !busy,
                            BTN_PRIMARY);
                bx += 128 + 6;
                if (localBusy) {
                    draw_button(bx, by, 68, bh, L"Cancel", ACT_CANCEL, 0, true, BTN_SECONDARY);
                    bx += 68 + 6;
                }
                if (x0 + cw - 16 - bx > 150) {
                    draw_text(dc, L"Capture needs the game running", LR(bx, by, x0 + cw - 16 - bx, bh), app->fonts.tiny,
                              C_DIM, DT_RIGHT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                }
            }
            // Card 2: Play & Tools
            double c2y = c1y + c1h + 10, c2h = stale_marker ? 164 : 126;
            card(c2y, c2h, L"Play & Tools");
            {
                double bx = x0 + 16, by = c2y + 40, bh = 34;
                draw_button(bx, by, 160, bh, L"Open Replays Folder", ACT_OPEN_REPLAYS_FOLDER, 0, true, BTN_SECONDARY);
                bx += 160 + 8;
                bool editor_ok = !busy && !app->cfg.editor_exe.empty() && file_exists(editor_exe_path(app));
                draw_button(bx, by, 132, bh, L"Play in Editor", ACT_REPLAYS_EDITOR, 0, editor_ok, BTN_SECONDARY);
                bx += 132 + 8;
                double syncW = std::min(244.0, x0 + cw - 16 - bx);
                draw_button(bx, by, syncW, bh, L"Sync Library to Offline Game Now", ACT_REPLAYS_SYNC_OFFLINE, 0,
                            !busy && !srv_running, BTN_SECONDARY);
                draw_text(dc, L"Library demos sync automatically into Play Offline → Career → Replays.",
                          LR(x0 + 16, c2y + 81, cw - 32, 14), app->fonts.small, C_MUTED,
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                std::wstring hint2;
                if (stale_marker)
                    hint2 = L"Stale Play Offline marker (state\\local\\admin.json): OpenWatch is not running, but sync/delete are blocked.";
                else if (srv_running)
                    hint2 = L"Sync is disabled while Play Offline/OpenWatch is running — library demos sync on the next Play Offline.";
                else if (!editor_ok)
                    hint2 = L"Play in Editor: select a complete library replay and set editor_exe in config.json.";
                else
                    hint2 = L"Play in Editor opens the selected complete library replay with your configured editor.";
                draw_text(dc, hint2, LR(x0 + 16, c2y + 100, cw - 32, 14), app->fonts.tiny,
                          srv_running ? hexrgb(0xe0bd82) : C_DIM, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                if (stale_marker) {
                    draw_button(x0 + 16, c2y + 122, 190, 30, L"Clear Stale Marker…", ACT_REPLAYS_CLEAR_STALE_MARKER, 0,
                                !busy, BTN_DANGER);
                    draw_text(dc, L"Safe when OpenWatch is not running; moves admin.json aside, then retries sync.",
                              LR(x0 + 16 + 190 + 10, c2y + 122, cw - 32 - 200, 30), app->fonts.tiny, C_MUTED,
                              DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                }
            }
            // Card 3: Status & Log
            double c3y = c2y + c2h + 10;
            double c3h = std::max(92.0, bottom - c3y);
            card(c3y, c3h, L"Status & Log");
            {
                double sy = c3y + 37;
                double lim = c3y + c3h - 10;
                auto sline = [&](const std::wstring& text, COLORREF c, HFONT f) {
                    if (text.empty() || sy > lim - 12) return;
                    draw_text(dc, text, LR(x0 + 16, sy, cw - 32, 15), f, c, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    sy += 16;
                };
                COLORREF hc = (contains_ci(app->statusHarvest, L"failed") || contains_ci(app->statusHarvest, L"fail"))
                                  ? C_ERROR
                                  : C_MUTED;
                COLORREF cc = C_MUTED;
                if (contains_ci(app->statusCapture, L"failed")) cc = C_ERROR;
                else if (contains_ci(app->statusCapture, L"complete") && !contains_ci(app->statusCapture, L"partial"))
                    cc = C_SUCCESS;
                sline(app->statusHarvest, hc, app->fonts.small);
                sline(app->statusCapture, cc, app->fonts.small);
                if (!app->statusImport.empty())
                    sline(app->statusImport, kind_color(app->statusImportKind == 2 ? 2 : (app->statusImportKind == 1 ? 1 : 0)),
                          app->fonts.small);
                sline(stale_marker ? L"Play Offline: stale marker (admin.json) — OpenWatch not running; clear it to unblock sync/delete."
                                   : (srv_running ? L"Play Offline: OpenWatch running — library sync deferred until it is stopped."
                                                  : L"Play Offline: stopped — library sync is active."),
                      stale_marker ? hexrgb(0xe0bd82) : C_DIM, app->fonts.tiny);
                if (!app->overlayLogTail.empty()) sline(L"Overlay log: " + app->overlayLogTail, C_DIM, app->fonts.tiny);
                sline(L"Logs: logs\\library-offline-sync.log · logs\\overlay-inject.log", C_DIM, app->fonts.tiny);
                sline(truncate_text(app->statusFooter, 150), C_MUTED, app->fonts.tiny);
            }
        }
    }
    // -----------------------------------------------------------------------
    // Modal dialogs (drawn last; replace all hit targets so nothing underneath is clickable)
    // -----------------------------------------------------------------------
    if (app->confirmDelete || app->addDemoModal || app->injectModal || app->exportCollisionModal) {
        app->hits.clear();
        if (app->exportCollisionModal) {
            if (app->exportCollisionStage == 0) {
                double mw = 600, mh = 252;
                double mx = std::max(16.0, (lw - mw) / 2), my = std::max(12.0, (lh - mh) / 2);
                RECT sh = LR(mx + 6, my + 8, mw, mh);
                fill_round(app, dc, sh, sc(14), hexrgb(0x08090b), C_INVALID, 0);
                RECT mr = LR(mx, my, mw, mh);
                fill_round(app, dc, mr, sc(14), hexrgb(0x1c1d21), C_ACCENT_BORDER, std::max(1, sc(2)));
                const double dx = mx + 24, dw = mw - 48;
                draw_text(dc, L"Export Bundle — destination already exists", LR(dx, my + 16, dw, 24), app->fonts.heading2,
                          C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
                std::wstring existing = app->exportPendingExisting.empty()
                                            ? join_path(app->exportPendingDest, app->exportPendingSanitized)
                                            : app->exportPendingExisting;
                std::wstring reason = L"A bundle with this sanitized name already exists at the destination.";
                if (app->exportPendingReason == L"existing-folder")
                    reason = L"An existing bundle folder with the same name is already there.";
                else if (app->exportPendingReason == L"existing-file")
                    reason = L"An existing file with the same name already occupies that destination.";
                else if (app->exportPendingReason == L"case-insensitive")
                    reason = L"An existing bundle matches this name case-insensitively.";
                else if (app->exportPendingReason == L"sanitized-identical")
                    reason = L"After filename sanitization this name matches another bundle in this batch.";
                else if (app->exportPendingReason == L"within-batch")
                    reason = L"Another replay in this batch has the same display name.";
                std::wstring line1 = L"\"" + app->exportPendingName + L"\" → " + existing;
                draw_wrapped(dc, line1, sc(dx), sc(my + 46), sc(dw), 2, sc(16), app->fonts.small, C_MUTED);
                draw_text(dc, reason, LR(dx, my + 82, dw, 16), app->fonts.small, hexrgb(0xe0bd82),
                          DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                std::wstring note = L"Keep Both (default) writes a new bundle with a unique suffix, leaving the existing bundle "
                                    L"untouched. Replace asks for confirmation before overwriting.";
                draw_wrapped(dc, note, sc(dx), sc(my + 104), sc(dw), 3, sc(16), app->fonts.tiny, C_MUTED);
                double by = my + mh - 20 - 36;
                draw_button(dx, by, 138, 36, L"Keep Both", ACT_EXPORT_KEEP_BOTH, 0, true, BTN_PRIMARY);
                draw_button(dx + 138 + 8, by, 126, 36, L"Replace…", ACT_EXPORT_REPLACE, 0, true, BTN_DANGER);
                double cancelX = mx + mw - 24 - 94;
                draw_button(cancelX, by, 94, 36, L"Cancel", ACT_EXPORT_CANCEL, 0, true, BTN_SECONDARY);
            } else {
                double mw = 520, mh = 232;
                double mx = std::max(16.0, (lw - mw) / 2), my = std::max(12.0, (lh - mh) / 2);
                RECT sh = LR(mx + 6, my + 8, mw, mh);
                fill_round(app, dc, sh, sc(14), hexrgb(0x08090b), C_INVALID, 0);
                RECT mr = LR(mx, my, mw, mh);
                fill_round(app, dc, mr, sc(14), hexrgb(0x1c1d21), hexrgb(0x8a4038), std::max(1, sc(2)));
                const double dx = mx + 22, dw = mw - 44;
                draw_text(dc, L"Replace existing bundle?", LR(dx, my + 16, dw, 24), app->fonts.heading2,
                          hexrgb(0xf5bd6f), DT_LEFT | DT_SINGLELINE | DT_VCENTER);
                std::wstring existing = app->exportPendingExisting.empty()
                                            ? join_path(app->exportPendingDest, app->exportPendingSanitized)
                                            : app->exportPendingExisting;
                std::wstring body = L"This will overwrite the existing bundle at:\n" + existing +
                                    L"\n\nThe existing .prp and meta.json are replaced only after the new bundle is staged, "
                                    L"validated and swapped via backup. This cannot be undone.";
                draw_wrapped(dc, body, sc(dx), sc(my + 46), sc(dw), 5, sc(17), app->fonts.small, C_MUTED);
                double by = my + mh - 20 - 34;
                const double cancelW = 94, confirmW = 158;
                double confirmX = mx + mw - 22 - confirmW;
                double cancelX = confirmX - 8 - cancelW;
                draw_button(cancelX, by, cancelW, 34, L"Cancel", ACT_EXPORT_REPLACE_CANCEL, 0, true, BTN_SECONDARY);
                draw_button(confirmX, by, confirmW, 34, L"Replace Bundle", ACT_EXPORT_REPLACE_CONFIRM, 0, true,
                            BTN_DANGER);
            }
        } else if (app->injectModal) {
            double mw = 560, mh = 364;
            double mx = std::max(16.0, (lw - mw) / 2), my = std::max(12.0, (lh - mh) / 2);
            RECT sh = LR(mx + 6, my + 8, mw, mh);
            fill_round(app, dc, sh, sc(14), hexrgb(0x08090b), C_INVALID, 0);
            RECT mr = LR(mx, my, mw, mh);
            fill_round(app, dc, mr, sc(14), hexrgb(0x1c1d21), hexrgb(0xa05a34), std::max(1, sc(2)));
            RECT strip = LR(mx + 14, my + 1, mw - 28, 4);
            fill_round(app, dc, strip, sc(2), hexrgb(0xe09a48), C_INVALID, 0);
            const double dx = mx + 24, dw = mw - 48;
            double dy = my + 22;
            {
                int ix = sc(dx), iy = sc(dy + 2), iw = sc(20), ih = sc(18);
                POINT tri[3] = {{ix + iw / 2, iy}, {ix + iw, iy + ih}, {ix, iy + ih}};
                HPEN pn = get_pen(app, hexrgb(0xf5bd6f), std::max(1, sc(1)));
                HBRUSH br = get_brush(app, hexrgb(0xf5bd6f));
                HGDIOBJ op = SelectObject(dc, pn);
                HGDIOBJ ob = SelectObject(dc, br);
                Polygon(dc, tri, 3);
                SelectObject(dc, ob);
                SelectObject(dc, op);
                int ex = ix + iw / 2;
                draw_line(app, dc, ex, iy + sc(6), ex, iy + sc(11), hexrgb(0x1c1d21), std::max(1, sc(2)));
                draw_line(app, dc, ex, iy + sc(13), ex, iy + sc(14), hexrgb(0x1c1d21), std::max(1, sc(2)));
            }
            draw_text(dc, L"LIVE GAME INJECTION — USE AT YOUR OWN RISK", LR(dx + 30, dy, dw - 30, 24),
                      app->fonts.heading2, hexrgb(0xf5bd6f), DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            dy += 30;
            {
                std::wstring target = L"Target: " + (gname.empty() ? std::wstring(L"game") : gname) + L" · PID " +
                                      std::to_wstring(app->gamePid) +
                                      L" · injects overlay\\ow2_overlay.dll (+ MSVC runtime preload)";
                draw_wrapped(dc, target, sc(dx), sc(dy), sc(dw), 2, sc(16), app->fonts.small, C_MUTED);
                dy += 34;
            }
            draw_line(app, dc, sc(dx), sc(dy), sc(dx + dw), sc(dy), C_LINE, std::max(1, sc(1)));
            dy += 8;
            for (const wchar_t* raw : kLiveInjectWarnLines) {
                std::wstring line = std::wstring(L"•  ") + raw;
                std::vector<std::wstring> lines;
                wrap_lines(dc, line, app->fonts.small, sc(dw), 3, lines);
                for (const auto& ln : lines) {
                    draw_text(dc, ln, LR(dx, dy, dw, 16), app->fonts.small, hexrgb(0xf0e8dc),
                              DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
                    dy += 16.5;
                }
                dy += 2.5;
            }
            draw_text(dc, L"You accept full responsibility for any consequences.", LR(dx, dy + 1, dw, 18),
                      app->fonts.bodyStrong, hexrgb(0xf5bd6f), DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            dy += 26;
            draw_checkbox(dx, dy, L"I understand the risks and accept full responsibility", app->injectAck, ACT_INJECT_ACK);
            double by = my + mh - 22 - 36;
            const double confirmW = 150, cancelW = 96;
            double confirmX = mx + mw - 24 - confirmW;
            double cancelX = confirmX - 8 - cancelW;
            if (!app->injectAck && cancelX - dx > 120) {
                draw_text(dc, L"Tick the box to enable injection", LR(dx, by, cancelX - dx - 8, 36), app->fonts.small,
                          C_DIM, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            }
            draw_button(cancelX, by, cancelW, 36, L"Cancel", ACT_INJECT_CANCEL, 0, true, BTN_SECONDARY);
            draw_button(confirmX, by, confirmW, 36, L"Inject Anyway", ACT_INJECT_CONFIRM, 0, app->injectAck, BTN_DANGER);
        } else if (app->addDemoModal) {
            double mw = 540, mh = 224;
            double mx = std::max(16.0, (lw - mw) / 2), my = std::max(12.0, (lh - mh) / 2);
            RECT sh = LR(mx + 6, my + 8, mw, mh);
            fill_round(app, dc, sh, sc(14), hexrgb(0x08090b), C_INVALID, 0);
            RECT mr = LR(mx, my, mw, mh);
            fill_round(app, dc, mr, sc(14), hexrgb(0x1c1d21), C_ACCENT_BORDER, std::max(1, sc(2)));
            const double dx = mx + 22, dw = mw - 44;
            draw_text(dc, L"Add Demo to Library", LR(dx, my + 16, dw, 24), app->fonts.heading2, C_INK,
                      DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            std::wstring body =
                L"Choose one or more .prp files, or a demo folder (replay.prp + meta.json/manifest.json, or "
                L"<Name>.prp + <Name>.meta.json). You can also drag and drop .prp files or folders onto the window. "
                L"Files are validated strictly and copied into the library; sources are never modified.";
            draw_wrapped(dc, body, sc(dx), sc(my + 46), sc(dw), 4, sc(16), app->fonts.small, C_MUTED);
            draw_text(dc, L"Library demos sync automatically into Play Offline when the server is stopped.",
                      LR(dx, my + 120, dw, 15), app->fonts.tiny, C_DIM, DT_LEFT | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS);
            double by = my + mh - 20 - 34;
            const double b1W = 138, b2W = 160, cancelW = 84;
            double bx = dx;
            draw_button(bx, by, b1W, 34, L"Add .prp Files…", ACT_ADD_DEMO_FILES, 0, true, BTN_PRIMARY);
            bx += b1W + 8;
            draw_button(bx, by, b2W, 34, L"Add Demo Folder…", ACT_ADD_DEMO_FOLDER, 0, true, BTN_SECONDARY);
            double cancelX = mx + mw - 22 - cancelW;
            draw_button(cancelX, by, cancelW, 34, L"Cancel", ACT_ADD_DEMO_CANCEL, 0, true, BTN_SECONDARY);
        } else {
            double mw = 440, mh = 190;
            double mx = std::max(16.0, (lw - mw) / 2), my = std::max(12.0, (lh - mh) / 2);
            RECT sh = LR(mx + 6, my + 8, mw, mh);
            fill_round(app, dc, sh, sc(14), hexrgb(0x08090b), C_INVALID, 0);
            RECT mr = LR(mx, my, mw, mh);
            fill_round(app, dc, mr, sc(14), hexrgb(0x1c1d21), hexrgb(0x6a3f3a), std::max(1, sc(2)));
            const double dx = mx + 22, dw = mw - 44;
            // Dialog always shows the identity captured when it opened (never a
            // different row after background selection changes).
            std::wstring name = app->confirmName;
            bool partial = app->confirmPartial;
            draw_text(dc, partial ? L"Delete partial replay?" : L"Delete library copy?", LR(dx, my + 18, dw, 24),
                      app->fonts.heading2, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            std::wstring body = L"Permanently delete \"" + name + L"\" from the library?";
            if (partial)
                body += L" This removes replay.partial.prp, meta.partial.json and manifest.partial.json from the demo "
                        L"folder. The complete export (if any) and its Play Offline copy are kept.";
            else
                body += L" This removes the demo folder (replay.prp, manifest.json, meta.json and optional raw\\) from "
                        L"data\\replays and removes its copy from Play Offline. Other Play Offline entries are kept.";
            draw_wrapped(dc, body, sc(dx), sc(my + 50), sc(dw), 4, sc(17), app->fonts.small, C_MUTED);
            double by = my + mh - 20 - 34;
            const double delW = 150, cancelW = 84;
            double delX = mx + mw - 22 - delW;
            double cancelX = delX - 8 - cancelW;
            draw_button(cancelX, by, cancelW, 34, L"Cancel", ACT_DELETE_CANCEL, 0, true, BTN_SECONDARY);
            draw_button(delX, by, delW, 34, partial ? L"Delete Partial" : L"Delete Library Copy", ACT_DELETE_CONFIRM, 0,
                        true, BTN_DANGER);
        }
    }

    // Compatibility tooltip (drawn on top of page content while hovered).
    if (compatTipShown && app->hoverAct == ACT_COMPAT_TIP && !app->confirmDelete && !app->addDemoModal &&
        !app->injectModal && !app->exportCollisionModal) {
        const std::wstring tip_text =
            L"Play your game at max settings, with the 60 FPS cap on, and 100% or 200% render scale "
            L"for best compatibility.";
        const double tip_w = std::min(380.0, std::max(220.0, lw - 24.0));
        const double tip_hdr_h = 0.0;
        const int line_h = sc(17);
        const int inner_w = sc(tip_w - 24.0);
        std::vector<std::wstring> lines;
        wrap_lines(dc, tip_text, app->fonts.small, inner_w, 6, lines);
        const double tip_h = 16.0 + (double)(lines.size() * line_h) / s + 12.0 + tip_hdr_h;
        double tx = compatTipX;
        double ty = compatTipY + compatTipH + 8.0;
        if (tx + tip_w > lw - 10.0) tx = lw - 10.0 - tip_w;
        if (tx < 10.0) tx = 10.0;
        if (ty + tip_h > lh - 10.0) ty = compatTipY - tip_h - 8.0;
        if (ty < 10.0) ty = 10.0;
        RECT shadow = LR(tx + 3.0, ty + 4.0, tip_w, tip_h);
        fill_round(app, dc, shadow, sc(8), hexrgb(0x08090b), C_INVALID, 0);
        RECT tr = LR(tx, ty, tip_w, tip_h);
        fill_round(app, dc, tr, sc(8), hexrgb(0x17181d), C_ACCENT_BORDER, std::max(1, sc(1)));
        int ty_px = sc(ty + 10.0);
        for (const auto& ln : lines) {
            RECT lr{sc(tx + 12.0), ty_px, sc(tx + tip_w - 12.0), ty_px + line_h};
            draw_text(dc, ln, lr, app->fonts.small, C_INK, DT_LEFT | DT_SINGLELINE | DT_VCENTER);
            ty_px += line_h;
        }
    }

    // Thin outer edge border (non-maximized)
    if (!IsZoomed(app->hwnd)) {
        RECT er{0, 0, w, h};
        HBRUSH fr = get_brush(app, C_BORDER_EDGE);
        FrameRect(dc, &er, fr);
    }
}

// ===========================================================================
// Back buffer & window procedure
// ===========================================================================
void ensure_backbuffer(App* app) {
    if (app->backDC && app->backW == app->clientW && app->backH == app->clientH) return;
    if (app->backDC) {
        if (app->backOld) SelectObject(app->backDC, app->backOld);
        DeleteDC(app->backDC);
        app->backDC = nullptr;
        app->backOld = nullptr;
    }
    if (app->backBmp) {
        DeleteObject(app->backBmp);
        app->backBmp = nullptr;
    }
    HDC screen = GetDC(app->hwnd);
    app->backDC = CreateCompatibleDC(screen);
    app->backBmp = CreateCompatibleBitmap(screen, std::max(1, app->clientW), std::max(1, app->clientH));
    ReleaseDC(app->hwnd, screen);
    app->backOld = (HBITMAP)SelectObject(app->backDC, app->backBmp);
    app->backW = app->clientW;
    app->backH = app->clientH;
}

RECT monitor_work_for_rect(const RECT& rc) {
    HMONITOR mon = MonitorFromRect(&rc, MONITOR_DEFAULTTONEAREST);
    MONITORINFO mi{};
    mi.cbSize = sizeof(mi);
    if (mon && GetMonitorInfoW(mon, &mi)) return mi.rcWork;
    RECT wa{};
    SystemParametersInfoW(SPI_GETWORKAREA, 0, &wa, 0);
    if (wa.right <= wa.left || wa.bottom <= wa.top) {
        wa.left = 0;
        wa.top = 0;
        wa.right = GetSystemMetrics(SM_CXSCREEN);
        wa.bottom = GetSystemMetrics(SM_CYSCREEN);
    }
    return wa;
}

LRESULT CALLBACK wnd_proc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    App* app = (App*)GetWindowLongPtrW(hwnd, GWLP_USERDATA);

    switch (msg) {
        case WM_CREATE: {
            App* a = g_app;
            if (!a) return -1;
            a->hwnd = hwnd;
            SetWindowLongPtrW(hwnd, GWLP_USERDATA, (LONG_PTR)a);
            a->dpi = query_dpi(hwnd);
            a->iconBig = (HICON)LoadImageW(a->inst, MAKEINTRESOURCEW(1), IMAGE_ICON, GetSystemMetrics(SM_CXICON),
                                           GetSystemMetrics(SM_CYICON), LR_DEFAULTCOLOR);
            a->iconSmall = (HICON)LoadImageW(a->inst, MAKEINTRESOURCEW(1), IMAGE_ICON, GetSystemMetrics(SM_CXSMICON),
                                             GetSystemMetrics(SM_CYSMICON), LR_DEFAULTCOLOR);
            if (a->iconBig) SendMessageW(hwnd, WM_SETICON, ICON_BIG, (LPARAM)a->iconBig);
            if (a->iconSmall) SendMessageW(hwnd, WM_SETICON, ICON_SMALL, (LPARAM)a->iconSmall);
            create_fonts(a);
            DragAcceptFiles(hwnd, TRUE);
            if (!a->cfg.harvest_local_auto)
                a->statusHarvest = L"Local replays: auto-harvest off";
            else
                a->statusHarvest = L"Local replays: ready (auto-harvest on)";
            refresh_file_list(a);
            update_live_lines(a);
            update_footer(a);
            compute_prep_state(a);
            read_overlay_log_tail(a);
            SetTimer(hwnd, TIMER_POLL, (UINT)std::max(200, a->cfg.poll_ms), nullptr);
            poll_once_ui(a);
            return 0;
        }
        case WM_DROPFILES: {
            if (!app) break;
            HDROP hd = (HDROP)wp;
            UINT n = DragQueryFileW(hd, 0xFFFFFFFF, nullptr, 0);
            std::vector<std::wstring> paths;
            for (UINT i = 0; i < n; ++i) {
                wchar_t buf[4096];
                UINT len = DragQueryFileW(hd, i, buf, _countof(buf));
                if (len > 0 && len < _countof(buf)) paths.push_back(std::wstring(buf, len));
            }
            DragFinish(hd);
            if (any_modal_open(app)) {
                app->statusImportKind = 2;
                app->statusImport = L"Add Demo blocked: finish or cancel the open dialog first.";
                refresh_ui(app);
                return 0;
            }
            if (!paths.empty()) {
                if (!app->jobs.busy()) on_add_demo_paths(app, paths);
                else {
                    app->statusImportKind = 2;
                    app->statusImport = L"Add Demo: another task is running — wait or cancel first.";
                    refresh_ui(app);
                }
            }
            return 0;
        }
        case WM_ERASEBKGND:
            return 1;
        case WM_PAINT: {
            PAINTSTRUCT ps;
            HDC dc = BeginPaint(hwnd, &ps);
            if (app) {
                RECT rc;
                GetClientRect(hwnd, &rc);
                app->clientW = rc.right;
                app->clientH = rc.bottom;
                if (app->clientW > 0 && app->clientH > 0) {
                    ensure_backbuffer(app);
                    paint_app(app, app->backDC, app->clientW, app->clientH);
                    BitBlt(dc, 0, 0, app->clientW, app->clientH, app->backDC, 0, 0, SRCCOPY);
                }
            }
            EndPaint(hwnd, &ps);
            return 0;
        }
        case WM_SIZE: {
            if (app) {
                app->clientW = LOWORD(lp);
                app->clientH = HIWORD(lp);
                app->trackingMouse = false;
                app->hoverAct = 0;
                app->hoverParam = 0;
                if (app->clientW > 0 && app->clientH > 0) ensure_backbuffer(app);
                InvalidateRect(hwnd, nullptr, FALSE);
            }
            return 0;
        }
        case WM_DPICHANGED: {
            if (app) {
                app->dpi = HIWORD(wp);
                create_fonts(app);
                RECT* suggested = (RECT*)lp;
                if (suggested) {
                    RECT work = monitor_work_for_rect(*suggested);
                    WindowRectPx cl = clamp_window_to_work_area(
                        suggested->left, suggested->top, suggested->right - suggested->left,
                        suggested->bottom - suggested->top, work.left, work.top, work.right, work.bottom, (int)app->dpi, 860,
                        560);
                    SetWindowPos(hwnd, nullptr, cl.x, cl.y, cl.w, cl.h, SWP_NOZORDER | SWP_NOACTIVATE);
                }
                InvalidateRect(hwnd, nullptr, FALSE);
            }
            return 0;
        }
        case WM_DISPLAYCHANGE: {
            if (app && app->hwnd && !IsZoomed(app->hwnd)) {
                RECT wr{};
                if (GetWindowRect(app->hwnd, &wr)) {
                    RECT work = monitor_work_for_rect(wr);
                    UINT dpi = app->dpi ? app->dpi : query_dpi(app->hwnd);
                    WindowRectPx cl = clamp_window_to_work_area(wr.left, wr.top, wr.right - wr.left, wr.bottom - wr.top,
                                                                work.left, work.top, work.right, work.bottom, (int)dpi, 860,
                                                                560);
                    if (cl.x != wr.left || cl.y != wr.top || cl.w != wr.right - wr.left || cl.h != wr.bottom - wr.top)
                        SetWindowPos(app->hwnd, nullptr, cl.x, cl.y, cl.w, cl.h, SWP_NOZORDER | SWP_NOACTIVATE);
                }
            }
            return 0;
        }
        case WM_GETMINMAXINFO: {
            MINMAXINFO* mmi = (MINMAXINFO*)lp;
            UINT dpi = app ? app->dpi : query_dpi(hwnd);
            HMONITOR mon = MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST);
            MONITORINFO mi{sizeof(mi)};
            if (GetMonitorInfoW(mon, &mi)) {
                int minw = 0, minh = 0;
                clamp_min_track_size((int)dpi, mi.rcWork.left, mi.rcWork.top, mi.rcWork.right, mi.rcWork.bottom, 860, 560,
                                     minw, minh);
                mmi->ptMinTrackSize.x = minw;
                mmi->ptMinTrackSize.y = minh;
                mmi->ptMaxPosition.x = mi.rcWork.left - mi.rcMonitor.left;
                mmi->ptMaxPosition.y = mi.rcWork.top - mi.rcMonitor.top;
                mmi->ptMaxSize.x = mi.rcWork.right - mi.rcWork.left;
                mmi->ptMaxSize.y = mi.rcWork.bottom - mi.rcWork.top;
            } else {
                int minw = 0, minh = 0;
                clamp_min_track_size((int)dpi, 0, 0, GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN), 860,
                                     560, minw, minh);
                mmi->ptMinTrackSize.x = minw;
                mmi->ptMinTrackSize.y = minh;
            }
            return 0;
        }
        case WM_NCCALCSIZE:
            if (wp == TRUE) return 0;
            break;
        case WM_NCHITTEST: {
            if (!app) break;
            if (IsZoomed(hwnd)) return HTCLIENT;
            POINT pt{GET_X_LPARAM(lp), GET_Y_LPARAM(lp)};
            ScreenToClient(hwnd, &pt);
            RECT rc;
            GetClientRect(hwnd, &rc);
            int b = MulDiv(6, (int)app->dpi, 96);
            bool left = pt.x < b, right = pt.x >= rc.right - b, top = pt.y < b, bottom = pt.y >= rc.bottom - b;
            if (top && left) return HTTOPLEFT;
            if (top && right) return HTTOPRIGHT;
            if (bottom && left) return HTBOTTOMLEFT;
            if (bottom && right) return HTBOTTOMRIGHT;
            if (left) return HTLEFT;
            if (right) return HTRIGHT;
            if (top) return HTTOP;
            if (bottom) return HTBOTTOM;
            int titleH = MulDiv(36, (int)app->dpi, 96);
            int btnsW = MulDiv(132, (int)app->dpi, 96);
            if (pt.y < titleH && pt.x < rc.right - btnsW) return HTCAPTION;
            return HTCLIENT;
        }
        case WM_NCLBUTTONDBLCLK: {
            if (app && wp == HTCAPTION) {
                ShowWindow(hwnd, IsZoomed(hwnd) ? SW_RESTORE : SW_MAXIMIZE);
                return 0;
            }
            break;
        }
        case WM_MOUSEMOVE: {
            if (!app) break;
            int x = GET_X_LPARAM(lp), y = GET_Y_LPARAM(lp);
            if (!app->trackingMouse) {
                TRACKMOUSEEVENT tme{sizeof(tme), TME_LEAVE, hwnd, 0};
                TrackMouseEvent(&tme);
                app->trackingMouse = true;
            }
            update_hover(app, x, y);
            return 0;
        }
        case WM_MOUSELEAVE: {
            if (app) {
                app->trackingMouse = false;
                if (app->hoverAct != 0) {
                    app->hoverAct = 0;
                    app->hoverParam = 0;
                    InvalidateRect(hwnd, nullptr, FALSE);
                }
            }
            return 0;
        }
        case WM_LBUTTONDOWN: {
            if (!app) break;
            SetFocus(hwnd);
            app->focusVisible = false;  // mouse interaction hides keyboard focus cue
            int x = GET_X_LPARAM(lp), y = GET_Y_LPARAM(lp);
            // Inline metadata editing (Replay Manager): commit/switch fields, block clicks on invalid edits.
            if (!app->confirmDelete && !app->addDemoModal && !app->injectModal && !app->exportCollisionModal &&
                app->activeEdit != 0) {
                int targetField = 0;
                POINT cp{x, y};
                if (PtInRect(&app->nameFieldRect, cp)) targetField = 1;
                else if (PtInRect(&app->dateFieldRect, cp)) targetField = 2;
                if (targetField != 0) {
                    const ReplayRow* erow = selected_row(app);
                    if (!erow || erow->live_only || erow->store_only || erow->entry.file.partial) return 0;
                    if (app->activeEdit != targetField) {
                        if (!commit_edit(app)) {
                            InvalidateRect(hwnd, nullptr, FALSE);
                            return 0;
                        }
                        const ReplayRow* erow2 = selected_row(app);
                        if (!erow2 || erow2->live_only || erow2->store_only || erow2->entry.file.partial) return 0;
                        EditTarget t = edit_target_from_row(*erow2);
                        if (!app->editModel.has_active || !iequals_w(app->editModel.active.key, t.key))
                            app->editModel.begin(t, targetField);
                        else
                            app->editModel.active.field = targetField;
                        edit_apply_active_to_ui(app);
                        app->activeEdit = targetField;
                        InvalidateRect(hwnd, nullptr, FALSE);
                        UpdateWindow(hwnd);
                    }
                    RECT fr = targetField == 1 ? app->nameFieldRect : app->dateFieldRect;
                    const std::wstring& txt = targetField == 1 ? app->editName : app->editDate;
                    app->editCaret = caret_from_x(app, fr, txt, x);
                    app->editAnchor = -1;
                    app->focusAct = targetField == 1 ? ACT_EDIT_NAME : ACT_EDIT_DATE;
                    app->focusParam = 0;
                    edit_stash_from_ui(app);
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                if (!commit_edit(app)) {
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                InvalidateRect(hwnd, nullptr, FALSE);
                UpdateWindow(hwnd);  // rows may have re-sorted after a date edit
            }
            const Hit* h = hit_at(app, x, y, true);
            if (h) {
                int ha = h->act, hp = h->param;
                bool hf = h->focusable;
                if (ha == ACT_EDIT_NAME || ha == ACT_EDIT_DATE) {
                    const ReplayRow* erow = selected_row(app);
                    if (!erow || erow->live_only || erow->store_only || erow->entry.file.partial) return 0;
                    int field = ha == ACT_EDIT_DATE ? 2 : 1;
                    EditTarget t = edit_target_from_row(*erow);
                    if (!app->editModel.has_active || !iequals_w(app->editModel.active.key, t.key)) {
                        app->editModel.begin(t, field);
                        edit_apply_active_to_ui(app);
                        app->hoverAct = 0;
                        app->hoverParam = 0;
                        InvalidateRect(hwnd, nullptr, FALSE);
                        UpdateWindow(hwnd);
                    } else if (app->activeEdit != field) {
                        app->editModel.active.field = field;
                        edit_apply_active_to_ui(app);
                        app->activeEdit = field;
                        app->hoverAct = 0;
                        app->hoverParam = 0;
                        InvalidateRect(hwnd, nullptr, FALSE);
                        UpdateWindow(hwnd);
                    }
                    app->activeEdit = field;
                    RECT fr = field == 1 ? app->nameFieldRect : app->dateFieldRect;
                    const std::wstring& txt = field == 1 ? app->editName : app->editDate;
                    app->editCaret = caret_from_x(app, fr, txt, x);
                    app->editAnchor = -1;
                    app->focusAct = ha;
                    app->focusParam = 0;
                    edit_stash_from_ui(app);
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                app->pressAct = ha;
                app->pressParam = hp;
                if (hf) {
                    app->focusAct = ha;
                    app->focusParam = hp;
                }
                SetCapture(hwnd);
                InvalidateRect(hwnd, nullptr, FALSE);
            }
            return 0;
        }
        case WM_LBUTTONUP: {
            if (!app) break;
            int x = GET_X_LPARAM(lp), y = GET_Y_LPARAM(lp);
            if (app->pressAct != 0) {
                int pa = app->pressAct, pp = app->pressParam;
                app->pressAct = 0;
                app->pressParam = 0;
                if (GetCapture() == hwnd) ReleaseCapture();
                const Hit* h = hit_at(app, x, y, true);
                if (h && h->act == pa && h->param == pp) activate(app, pa, pp);
                InvalidateRect(hwnd, nullptr, FALSE);
            }
            return 0;
        }
        case WM_CAPTURECHANGED:
            if (app && app->pressAct != 0) {
                app->pressAct = 0;
                app->pressParam = 0;
                InvalidateRect(hwnd, nullptr, FALSE);
            }
            return 0;
        case WM_MOUSEWHEEL: {
            if (!app) break;
            if (app->confirmDelete || app->addDemoModal || app->injectModal || app->exportCollisionModal) return 0;
            POINT pt{GET_X_LPARAM(lp), GET_Y_LPARAM(lp)};
            ScreenToClient(hwnd, &pt);
            int delta = GET_WHEEL_DELTA_WPARAM(wp);
            int ptr = PtInRect(&app->liveListRect, pt) ? 1 : (PtInRect(&app->replaysListRect, pt) ? 2 : 0);
            if (ptr == 0) return 0;
            app->wheelAccum += delta;
            int steps = app->wheelAccum / WHEEL_DELTA;
            if (steps != 0) {
                app->wheelAccum -= steps * WHEEL_DELTA;
                int s = std::max(1, (int)std::lround((double)app->dpi / 96.0));
                if (ptr == 1) {
                    app->liveScroll -= steps * 112 * s;
                    if (app->liveScroll < 0) app->liveScroll = 0;
                } else {
                    app->replaysScroll -= steps * 96 * s;
                    if (app->replaysScroll < 0) app->replaysScroll = 0;
                }
                InvalidateRect(hwnd, nullptr, FALSE);
            }
            return 0;
        }
        case WM_SETCURSOR: {
            if (app && LOWORD(lp) == HTCLIENT) {
                static HCURSOR hand = LoadCursorW(nullptr, IDC_HAND);
                static HCURSOR arrow = LoadCursorW(nullptr, IDC_ARROW);
                SetCursor(app->hoverAct != 0 ? hand : arrow);
                return TRUE;
            }
            break;
        }
        case WM_CHAR: {
            if (!app) break;
            if (app->injectModal || app->confirmDelete || app->addDemoModal || app->exportCollisionModal) return 0;
            if (app->activeEdit != 0) {
                wchar_t ch = (wchar_t)wp;
                if (ch >= 32 && ch != 127) {
                    if (app->detailsStatusKind == 2) {
                        app->detailsStatus.clear();
                        app->detailsStatusKind = 0;
                        app->editModel.clear_error();
                    }
                    edit_insert(app, ch);
                    edit_stash_from_ui(app);
                    InvalidateRect(hwnd, nullptr, FALSE);
                }
                return 0;
            }
            break;
        }
        case WM_KEYDOWN: {
            if (!app) break;
            if (app->exportCollisionModal) {
                if (wp == VK_ESCAPE) {
                    if (app->exportCollisionStage == 1) {
                        app->exportCollisionStage = 0;
                        app->focusAct = ACT_EXPORT_REPLACE;
                        app->focusParam = 0;
                        app->focusVisible = true;
                    } else {
                        app->exportCollisionModal = false;
                        app->exportCollisionStage = 0;
                        app->statusImportKind = 0;
                        app->statusImport = L"Bundle export cancelled — existing bundle untouched.";
                        app->detailsStatus = app->statusImport;
                        app->detailsStatusKind = 0;
                        app->focusAct = 0;
                        app->focusParam = 0;
                    }
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                if (wp != VK_TAB && wp != VK_RETURN && wp != VK_SPACE) return 0;
            } else if (app->injectModal) {
                if (wp == VK_ESCAPE) {
                    app->injectModal = false;
                    app->injectAck = false;
                    app->focusAct = 0;
                    app->focusParam = 0;
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                if (wp != VK_TAB && wp != VK_RETURN && wp != VK_SPACE) return 0;
            } else if (app->confirmDelete) {
                if (wp == VK_ESCAPE) {
                    app->confirmDelete = false;
                    app->confirmKey.clear();
                    app->confirmMatchId.clear();
                    app->confirmName.clear();
                    app->confirmPartial = false;
                    app->focusAct = 0;
                    app->focusParam = 0;
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                if (wp != VK_TAB && wp != VK_RETURN && wp != VK_SPACE) return 0;
            } else if (app->addDemoModal) {
                if (wp == VK_ESCAPE) {
                    app->addDemoModal = false;
                    app->focusAct = 0;
                    app->focusParam = 0;
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                if (wp != VK_TAB && wp != VK_RETURN && wp != VK_SPACE) return 0;
            } else if (app->activeEdit != 0) {
                std::wstring& t = active_edit_text(app);
                int n = (int)t.size();
                bool ctrl = (GetKeyState(VK_CONTROL) & 0x8000) != 0;
                bool shift = (GetKeyState(VK_SHIFT) & 0x8000) != 0;
                if (wp == VK_ESCAPE) {
                    app->editModel.revert_active();
                    load_edit_buffers(app, true);
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                if (wp == VK_RETURN) {
                    commit_edit(app);
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                }
                if (wp == VK_TAB) {
                    if (!commit_edit(app)) {
                        InvalidateRect(hwnd, nullptr, FALSE);
                        return 0;
                    }
                    InvalidateRect(hwnd, nullptr, FALSE);
                    UpdateWindow(hwnd);
                    // fall through to global Tab navigation
                } else if (wp == VK_BACK) {
                    int a, b;
                    edit_sel_bounds(app, a, b);
                    if (b > a) {
                        edit_delete_sel(app);
                    } else if (app->editCaret > 0) {
                        t.erase((size_t)(app->editCaret - 1), 1);
                        app->editCaret--;
                        app->editAnchor = -1;
                    }
                    if (app->detailsStatusKind == 2) {
                        app->detailsStatus.clear();
                        app->detailsStatusKind = 0;
                        app->editModel.clear_error();
                    }
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (wp == VK_DELETE) {
                    int a, b;
                    edit_sel_bounds(app, a, b);
                    if (b > a) {
                        edit_delete_sel(app);
                    } else if (app->editCaret < n) {
                        t.erase((size_t)app->editCaret, 1);
                        app->editAnchor = -1;
                    }
                    if (app->detailsStatusKind == 2) {
                        app->detailsStatus.clear();
                        app->detailsStatusKind = 0;
                        app->editModel.clear_error();
                    }
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (wp == VK_LEFT) {
                    if (!shift) app->editAnchor = -1;
                    else if (app->editAnchor < 0) app->editAnchor = app->editCaret;
                    if (app->editCaret > 0) app->editCaret--;
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (wp == VK_RIGHT) {
                    if (!shift) app->editAnchor = -1;
                    else if (app->editAnchor < 0) app->editAnchor = app->editCaret;
                    if (app->editCaret < n) app->editCaret++;
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (wp == VK_HOME) {
                    if (!shift) app->editAnchor = -1;
                    else if (app->editAnchor < 0) app->editAnchor = app->editCaret;
                    app->editCaret = 0;
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (wp == VK_END) {
                    if (!shift) app->editAnchor = -1;
                    else if (app->editAnchor < 0) app->editAnchor = app->editCaret;
                    app->editCaret = n;
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (ctrl && wp == 'A') {
                    app->editAnchor = n > 0 ? 0 : -1;
                    app->editCaret = n;
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (ctrl && wp == 'C') {
                    edit_copy(app, false);
                    return 0;
                } else if (ctrl && wp == 'X') {
                    edit_copy(app, true);
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (ctrl && wp == 'V') {
                    edit_paste(app);
                    InvalidateRect(hwnd, nullptr, FALSE);
                    return 0;
                } else if (wp == VK_SPACE) {
                    return 0;  // inserted via WM_CHAR
                } else {
                    return 0;
                }
            }
            if (wp == VK_ESCAPE) {
                if (app->jobs.busy()) {
                    app->jobs.request_cancel();
                    InvalidateRect(hwnd, nullptr, FALSE);
                }
                return 0;
            }
            if (wp == VK_TAB) {
                app->focusVisible = true;
                std::vector<const Hit*> f;
                for (const auto& h : app->hits)
                    if (h.focusable && h.enabled) f.push_back(&h);
                if (f.empty()) return 0;
                int cur = -1;
                for (int i = 0; i < (int)f.size(); ++i)
                    if (f[i]->act == app->focusAct && f[i]->param == app->focusParam) cur = i;
                bool shift = (GetKeyState(VK_SHIFT) & 0x8000) != 0;
                int next = cur < 0 ? (shift ? (int)f.size() - 1 : 0)
                                   : (cur + (shift ? -1 : 1) + (int)f.size()) % (int)f.size();
                app->focusAct = f[next]->act;
                app->focusParam = f[next]->param;
                InvalidateRect(hwnd, nullptr, FALSE);
                return 0;
            }
            if (wp == VK_RETURN || wp == VK_SPACE) {
                if (app->focusAct != 0) {
                    int a = 0, p = 0;
                    for (const auto& h : app->hits) {
                        if (h.act == app->focusAct && h.param == app->focusParam && h.enabled) {
                            a = h.act;
                            p = h.param;
                            break;
                        }
                    }
                    if (a != 0) activate(app, a, p);
                }
                return 0;
            }
            break;
        }
        case WM_TIMER: {
            if (!app) break;
            if (wp == TIMER_POLL) {
                poll_once_ui(app);
                return 0;
            }
            if (wp == TIMER_ANIM) {
                if (app->jobs.busy()) {
                    InvalidateRect(hwnd, nullptr, FALSE);
                } else {
                    KillTimer(hwnd, TIMER_ANIM);
                    app->animTimer = false;
                }
                return 0;
            }
            break;
        }
        case WM_APP_PROGRESS: {
            if (app && app->jobs.busy()) {
                std::wstring s = app->jobs.progress_text();
                if (!s.empty()) {
                    if (app->jobs.kind_int() == 4) {
                        app->prepProgress = s;
                        app->prepKind = 3;
                        app->prepLine = s;
                    } else if (app->jobs.kind_int() == 5) {
                        app->statusHarvest = L"Local replays: " + s;
                    } else if (app->jobs.kind_int() == 6) {
                        app->liveScanStatus = s;
                        app->liveScanInfo = s;
                        app->liveScanKind = 1;
                    } else if (app->jobs.kind_int() == 7) {
                        if (app->pendingHarvestFromReplays) {
                            app->detailsStatus = s;
                            app->detailsStatusKind = 0;
                        } else {
                            app->liveHarvestText = s;
                            app->liveHarvestKind = 1;
                        }
                    } else {
                        app->statusCapture = L"Capture: " + s;
                    }
                    InvalidateRect(hwnd, nullptr, FALSE);
                }
            }
            return 0;
        }
        case WM_APP_OVERLAY_DONE: {
            if (app) {
                std::wstring msg;
                {
                    std::lock_guard<std::mutex> lk(app->overlayMu);
                    msg = app->overlayMsg;
                }
                if (msg == L"Overlay: cancelled") {
                    // Auto-injector wait cancelled (e.g. by Stop or manual inject): keep current status.
                } else if (!msg.empty()) {
                    app->overlayWorking = false;
                    app->footer_note = msg;
                    if (msg.find(L"FAILED") != std::wstring::npos || msg.find(L"timed out") != std::wstring::npos) {
                        app->overlayStatus = msg;
                        app->overlayKind = 2;
                    } else {
                        app->overlayStatus = msg;
                        app->overlayKind = 1;
                    }
                    read_overlay_log_tail(app);
                }
                refresh_ui(app);
            }
            return 0;
        }
        case WM_APP_WORKER_DONE:
            if (app) on_worker_done(app);
            return 0;
        case WM_CLOSE:
            DestroyWindow(hwnd);
            return 0;
        case WM_DESTROY: {
            if (app) {
                KillTimer(hwnd, TIMER_POLL);
                KillTimer(hwnd, TIMER_ANIM);
                app->animTimer = false;
                app->jobs.request_cancel();
                app->jobs.join();
                app->overlayCancel.store(true);
                if (app->overlayThread.joinable()) app->overlayThread.join();
                // Persist window placement/state + last tab/subtab (durable prefs only).
                {
                    WINDOWPLACEMENT wp{};
                    wp.length = sizeof(wp);
                    if (app->hwnd && GetWindowPlacement(app->hwnd, &wp)) {
                        RECT nr = wp.rcNormalPosition;
                        int wdpi = app->dpi ? (int)app->dpi : 96;
                        app->uiPrefs.have_window = true;
                        app->uiPrefs.window_x = MulDiv(nr.left, 96, wdpi);
                        app->uiPrefs.window_y = MulDiv(nr.top, 96, wdpi);
                        app->uiPrefs.window_w = std::max(860, std::min(10000, MulDiv(nr.right - nr.left, 96, wdpi)));
                        app->uiPrefs.window_h = std::max(560, std::min(10000, MulDiv(nr.bottom - nr.top, 96, wdpi)));
                        app->uiPrefs.maximized = (wp.showCmd == SW_SHOWMAXIMIZED) || IsZoomed(app->hwnd) != 0;
                        app->uiPrefs.last_tab = std::max(0, std::min(2, app->tab));
                        app->uiPrefs.replays_subtab = std::max(0, std::min(1, app->replaysSubTab));
                        save_cfg(app);
                    }
                }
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
                restore_render_scale_now(app, L"launcher exit");
                if (app->pollTargetOpen) {
                    app->pollTarget.close();
                    app->pollTargetOpen = false;
                }
                release_gdi(app);
                destroy_fonts(app);
                if (app->iconBig) {
                    DestroyIcon(app->iconBig);
                    app->iconBig = nullptr;
                }
                if (app->iconSmall) {
                    DestroyIcon(app->iconSmall);
                    app->iconSmall = nullptr;
                }
                app->hwnd = nullptr;
                SetWindowLongPtrW(hwnd, GWLP_USERDATA, 0);
            }
            PostQuitMessage(0);
            return 0;
        }
        default:
            break;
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
    UiPrefs loaded_ui;
    PreferencesInfo pinfo;
    std::string cfg_perr;
    if (!load_preferences(app->base, app->cfg, loaded_ui, pinfo, cfg_perr, &created)) {
        app->cfg = Config{};
        app->cfg.repo_dir = repo_dir();
        app->cfg.export_dir = effective_export_dir(app->base, app->cfg);
        app->cfg_err = cfg_perr;
        app->uiPrefs = default_ui_prefs();
    } else {
        app->uiPrefs = loaded_ui;
        if (!pinfo.warning.empty()) app->cfg_err = pinfo.warning;
    }
    app->tab = std::max(0, std::min(2, app->uiPrefs.last_tab));
    app->replaysSubTab = std::max(0, std::min(1, app->uiPrefs.replays_subtab));
    // library_sort/library_filter are persisted for the v1.5 toolbar; the list
    // stays on the legacy All/Default view until those controls exist so current
    // behavior/screens are unchanged (library_view is still used for row order).
    app->libView = LibraryViewState{};
    if (!app->cfg_err.empty()) {
        log_activity(app, ActivitySeverity::Warning, "config", utf8_to_wide(app->cfg_err), app->base);
    } else {
        log_activity(app, ActivitySeverity::Info, "config",
                     L"Configuration loaded (schema " + std::to_wstring(pinfo.schema_version_out) + L")", app->base);
    }
    if (!game_override.empty()) app->cfg.game_path = game_override;

    // Per-monitor DPI awareness (v2 when available).
    HMODULE u32 = GetModuleHandleW(L"user32.dll");
    if (u32) {
        typedef BOOL(WINAPI * PfnSetCtx)(HANDLE);
        auto set_ctx = (PfnSetCtx)(void*)GetProcAddress(u32, "SetProcessDpiAwarenessContext");
        if (set_ctx)
            set_ctx((HANDLE)-4);
        else
            SetProcessDPIAware();
    }

    WNDCLASSEXW wc{};
    wc.cbSize = sizeof(wc);
    wc.style = 0;
    wc.lpfnWndProc = wnd_proc;
    wc.hInstance = hInst;
    wc.hCursor = LoadCursorW(nullptr, IDC_ARROW);
    wc.hbrBackground = nullptr;
    wc.lpszClassName = L"IrisMainWindow";
    wc.hIcon = (HICON)LoadImageW(hInst, MAKEINTRESOURCEW(1), IMAGE_ICON, 32, 32, LR_DEFAULTCOLOR);
    wc.hIconSm = (HICON)LoadImageW(hInst, MAKEINTRESOURCEW(1), IMAGE_ICON, 16, 16, LR_DEFAULTCOLOR);
    if (!RegisterClassExW(&wc)) {
        g_app = nullptr;
        return 1;
    }
    UINT dpi = query_dpi(nullptr);
    DWORD style = WS_POPUP | WS_THICKFRAME | WS_MINIMIZEBOX | WS_MAXIMIZEBOX;
    RECT wa{};
    SystemParametersInfoW(SPI_GETWORKAREA, 0, &wa, 0);
    if (wa.right <= wa.left || wa.bottom <= wa.top) {
        wa.left = 0;
        wa.top = 0;
        wa.right = GetSystemMetrics(SM_CXSCREEN);
        wa.bottom = GetSystemMetrics(SM_CYSCREEN);
    }
    int lw = 900, lh = 600;
    int dw = logical_to_px(lw, (int)dpi), dh = logical_to_px(lh, (int)dpi);
    int dx = wa.left + ((wa.right - wa.left) - dw) / 2;
    int dy = wa.top + ((wa.bottom - wa.top) - dh) / 2;
    if (app->uiPrefs.have_window) {
        lw = std::max(860, std::min(10000, app->uiPrefs.window_w));
        lh = std::max(560, std::min(10000, app->uiPrefs.window_h));
        dw = logical_to_px(lw, (int)dpi);
        dh = logical_to_px(lh, (int)dpi);
        dx = logical_to_px(app->uiPrefs.window_x, (int)dpi);
        dy = logical_to_px(app->uiPrefs.window_y, (int)dpi);
    }
    RECT want{dx, dy, dx + dw, dy + dh};
    RECT work = app->uiPrefs.have_window ? monitor_work_for_rect(want) : wa;
    WindowRectPx clamped = clamp_window_to_work_area(dx, dy, dw, dh, work.left, work.top, work.right, work.bottom,
                                                     (int)dpi, 860, 560);
    int px = clamped.x, py = clamped.y, ww = clamped.w, wh = clamped.h;
    HWND hwnd = CreateWindowExW(0, wc.lpszClassName, kAppTitle, style, px, py, ww, wh, nullptr, nullptr, hInst, nullptr);
    if (!hwnd) {
        g_app = nullptr;
        return 1;
    }
    // Best-effort dark title/frame + rounded corners on Windows 11.
    HMODULE dwm = LoadLibraryW(L"dwmapi.dll");
    if (dwm) {
        typedef HRESULT(WINAPI * PfnDwmSet)(HWND, DWORD, LPCVOID, DWORD);
        auto fn = (PfnDwmSet)(void*)GetProcAddress(dwm, "DwmSetWindowAttribute");
        if (fn) {
            BOOL dark = TRUE;
            fn(hwnd, 20, &dark, sizeof(dark));
            DWORD corner = 2;  // DWMWCP_ROUND
            fn(hwnd, 33, &corner, sizeof(corner));
        }
    }
    ShowWindow(hwnd, (app->uiPrefs.maximized && nCmdShow != SW_SHOWMINIMIZED) ? SW_SHOWMAXIMIZED
                                                                             : (nCmdShow ? nCmdShow : SW_SHOWNORMAL));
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
