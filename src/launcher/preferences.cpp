// preferences.cpp -- versioned config.json + UI prefs persistence.
#include "preferences.h"

#include <algorithm>
#include <cmath>
#include <cstdio>

#include "library_view.h"
#include "util.h"

namespace ct {

namespace {

void erase_key(JValue& j, const char* key) {
    if (j.type != JValue::Object) return;
    for (auto it = j.obj.begin(); it != j.obj.end();) {
        if (it->first == key)
            it = j.obj.erase(it);
        else
            ++it;
    }
}

std::string strip_bom_copy(const std::string& raw) {
    if (raw.size() >= 3 && (unsigned char)raw[0] == 0xEF && (unsigned char)raw[1] == 0xBB && (unsigned char)raw[2] == 0xBF)
        return raw.substr(3);
    return raw;
}

std::wstring trim_ws_w(const std::wstring& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == L' ' || s[a] == L'\t' || s[a] == L'\r' || s[a] == L'\n')) ++a;
    while (b > a && (s[b - 1] == L' ' || s[b - 1] == L'\t' || s[b - 1] == L'\r' || s[b - 1] == L'\n')) --b;
    return s.substr(a, b - a);
}

void append_config_log(const std::wstring& base, const std::string& line) {
    std::wstring log_dir = runtime_paths(base).logs_dir;
    ensure_dir(log_dir);
    std::wstring path = join_path(log_dir, L"config.log");
    HANDLE h = CreateFileW(path.c_str(), FILE_APPEND_DATA, FILE_SHARE_READ | FILE_SHARE_WRITE, nullptr, OPEN_ALWAYS,
                           FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return;
    std::string out = "[" + now_iso() + "] " + line + "\n";
    DWORD wrote = 0;
    WriteFile(h, out.data(), (DWORD)out.size(), &wrote, nullptr);
    CloseHandle(h);
}

// Copies src -> <dir>\<base_name><unix>[-n] with CopyFileW(..., TRUE).
bool backup_file_unique(const std::wstring& src, const std::wstring& name_prefix, std::wstring& out_path,
                        std::string* err) {
    std::wstring dir = parent_dir(src);
    unsigned long long ts = (unsigned long long)now_unix();
    for (int n = 0; n < 100; ++n) {
        std::wstring name = name_prefix + std::to_wstring(ts);
        if (n > 0) name += L"-" + std::to_wstring(n);
        std::wstring dst = join_path(dir, name);
        if (file_exists(dst) || dir_exists(dst)) continue;
        if (CopyFileW(src.c_str(), dst.c_str(), TRUE)) {
            out_path = dst;
            return true;
        }
        DWORD e = GetLastError();
        if (e == ERROR_FILE_EXISTS || e == ERROR_ALREADY_EXISTS) continue;
        if (err) *err = "CopyFileW error " + std::to_string(e);
        return false;
    }
    if (err) *err = "no unique backup name available";
    return false;
}

void set_config_keys(const Config& cfg, JValue& j) {
    j.set("game_path", JValue::string(wide_to_utf8(cfg.game_path)));
    j.set("account", JValue::string(wide_to_utf8(cfg.account)));
    j.set("replay_root", JValue::string(wide_to_utf8(cfg.replay_root)));
    j.set("export_dir", JValue::string(wide_to_utf8(cfg.export_dir)));
    j.set("repo_dir", JValue::string(wide_to_utf8(cfg.repo_dir.empty() ? repo_dir() : cfg.repo_dir)));
    j.set("editor_exe", JValue::string(wide_to_utf8(cfg.editor_exe)));
    j.set("auto_monitor", JValue::boolean(cfg.auto_monitor));
    j.set("poll_ms", JValue::integer(cfg.poll_ms));
    j.set("http_timeout_s", JValue::integer(cfg.http_timeout_s));
    j.set("http_retries", JValue::integer(cfg.http_retries));
    j.set("http_retry_delay_s", JValue::real(cfg.http_retry_delay_s));
    j.set("live_harvest_timeout_s", JValue::real(cfg.live_harvest_timeout_s));
    j.set("openwatch_exe", JValue::string(wide_to_utf8(cfg.openwatch_exe)));
    j.set("openwatch_dir", JValue::string(wide_to_utf8(cfg.openwatch_dir)));
    JValue ports = JValue::make_object();
    if (const JValue* old = j.get("openwatch_ports"); old && old->type == JValue::Object) ports = *old;
    ports.set("bnet", JValue::integer(cfg.openwatch_ports.bnet));
    ports.set("signon", JValue::integer(cfg.openwatch_ports.signon));
    ports.set("relay", JValue::integer(cfg.openwatch_ports.relay));
    ports.set("lobby", JValue::integer(cfg.openwatch_ports.lobby));
    ports.set("game", JValue::integer(cfg.openwatch_ports.game));
    ports.set("replays", JValue::integer(cfg.openwatch_ports.replays));
    ports.set("ingest", JValue::integer(cfg.openwatch_ports.ingest));
    j.set("openwatch_ports", std::move(ports));
    j.set("log_dir", JValue::string(wide_to_utf8(cfg.log_dir)));
    j.set("harvest_local_auto", JValue::boolean(cfg.harvest_local_auto));
    j.set("overlay_enabled", JValue::boolean(cfg.overlay_enabled));
    j.set("overlay_dll", JValue::string(wide_to_utf8(cfg.overlay_dll)));
    j.set("overlay_wait_ms", JValue::integer(cfg.overlay_wait_ms));
}

JValue build_document(const JValue* existing, const Config& cfg, const UiPrefs& ui) {
    JValue j = (existing && existing->type == JValue::Object) ? *existing : JValue::make_object();
    erase_key(j, "python_exe");
    erase_key(j, "import_script");
    set_config_keys(cfg, j);
    j.set("schema_version", JValue::integer(kConfigSchemaVersion));
    JValue ui_obj = JValue::make_object();
    if (const JValue* old_ui = j.get("ui"); old_ui && old_ui->type == JValue::Object) ui_obj = *old_ui;
    merge_ui_prefs_json(ui_obj, ui);
    j.set("ui", std::move(ui_obj));
    return j;
}

void default_config_for_base(const std::wstring& base, Config& cfg) {
    cfg = Config{};
    cfg.repo_dir = repo_dir();
    cfg.openwatch_exe.clear();
    cfg.openwatch_dir.clear();
    cfg.export_dir = effective_export_dir(base, cfg);
}

}  // namespace

UiPrefs default_ui_prefs() { return UiPrefs{}; }

UiPrefs ui_prefs_from_json(const JValue* ui_obj) {
    UiPrefs ui = default_ui_prefs();
    if (!ui_obj || ui_obj->type != JValue::Object) return ui;
    auto get_int = [&](const JValue* o, const char* key, int def, int lo, int hi) -> int {
        const JValue* v = o ? o->get(key) : nullptr;
        if (!v) return def;
        if (!(v->type == JValue::Int || v->type == JValue::UInt || v->type == JValue::Double)) return def;
        long long n = v->i64_or(def);
        if (n < lo) n = lo;
        if (n > hi) n = hi;
        return (int)n;
    };
    auto get_bool = [&](const JValue* o, const char* key, bool def) -> bool {
        const JValue* v = o ? o->get(key) : nullptr;
        if (!v || v->type != JValue::Bool) return def;
        return v->b;
    };
    const JValue* win = ui_obj->get("window");
    const JValue* wo = (win && win->type == JValue::Object) ? win : nullptr;
    ui.have_window = get_bool(wo, "positioned", false);
    ui.window_x = get_int(wo, "x", 0, -100000, 100000);
    ui.window_y = get_int(wo, "y", 0, -100000, 100000);
    ui.window_w = get_int(wo, "w", 900, 860, 10000);
    ui.window_h = get_int(wo, "h", 600, 560, 10000);
    ui.maximized = get_bool(wo, "maximized", false);
    ui.last_tab = get_int(ui_obj, "last_tab", 0, 0, 2);
    ui.replays_subtab = get_int(ui_obj, "replays_subtab", 0, 0, 1);
    if (const JValue* v = ui_obj->get("library_sort"); v && v->type == JValue::String)
        ui.library_sort = library_sort_key(library_sort_from_string(v->s));
    if (const JValue* v = ui_obj->get("library_filter"); v && v->type == JValue::String)
        ui.library_filter = library_filter_key(library_filter_from_string(v->s));
    if (const JValue* v = ui_obj->get("library_search"); v && v->type == JValue::String)
        ui.library_search = utf8_to_wide(v->s);
    {
        const JValue* v = ui_obj->get("library_split_ratio");
        if (v && (v->type == JValue::Double || v->type == JValue::Int || v->type == JValue::UInt)) {
            double d = v->dbl_or(0.46);
            if (!(d >= 0.20 && d <= 0.75)) d = std::max(0.20, std::min(0.75, d));
            ui.library_split_ratio = d;
        }
    }
    if (const JValue* v = ui_obj->get("library_metadata_line"); v && v->type == JValue::Bool)
        ui.library_metadata_line = v->b;
    if (const JValue* v = ui_obj->get("last_export_dir"); v && v->type == JValue::String)
        ui.last_export_dir = utf8_to_wide(v->s);
    if (const JValue* v = ui_obj->get("last_import_dir"); v && v->type == JValue::String)
        ui.last_import_dir = utf8_to_wide(v->s);
    return ui;
}

void merge_ui_prefs_json(JValue& ui_obj, const UiPrefs& ui) {
    if (ui_obj.type != JValue::Object) ui_obj = JValue::make_object();
    JValue win = JValue::make_object();
    if (const JValue* old = ui_obj.get("window"); old && old->type == JValue::Object) win = *old;
    win.set("positioned", JValue::boolean(ui.have_window));
    win.set("x", JValue::integer(ui.window_x));
    win.set("y", JValue::integer(ui.window_y));
    win.set("w", JValue::integer(std::max(860, std::min(10000, ui.window_w))));
    win.set("h", JValue::integer(std::max(560, std::min(10000, ui.window_h))));
    win.set("maximized", JValue::boolean(ui.maximized));
    ui_obj.set("window", std::move(win));
    ui_obj.set("last_tab", JValue::integer(std::max(0, std::min(2, ui.last_tab))));
    ui_obj.set("replays_subtab", JValue::integer(std::max(0, std::min(1, ui.replays_subtab))));
    ui_obj.set("library_sort", JValue::string(library_sort_key(library_sort_from_string(ui.library_sort))));
    ui_obj.set("library_filter", JValue::string(library_filter_key(library_filter_from_string(ui.library_filter))));
    ui_obj.set("library_search", JValue::string(wide_to_utf8(ui.library_search)));
    double ratio = ui.library_split_ratio;
    if (!(ratio >= 0.20 && ratio <= 0.75)) ratio = std::max(0.20, std::min(0.75, ratio));
    ui_obj.set("library_split_ratio", JValue::real(ratio));
    ui_obj.set("library_metadata_line", JValue::boolean(ui.library_metadata_line));
    ui_obj.set("last_export_dir", JValue::string(wide_to_utf8(ui.last_export_dir)));
    ui_obj.set("last_import_dir", JValue::string(wide_to_utf8(ui.last_import_dir)));
}

JValue config_to_json(const Config& cfg) {
    JValue j = JValue::make_object();
    set_config_keys(cfg, j);
    return j;
}

bool config_from_json_object(const JValue& j, const std::wstring& base, Config& cfg, bool* normalized_changed) {
    if (j.type != JValue::Object) return false;
    Config out;
    default_config_for_base(base, out);
    bool changed = false;

    // String fields (wrong type -> keep default, flag normalization).
    auto str_field = [&](const char* key, std::wstring& dst) {
        const JValue* v = j.get(key);
        if (!v) return;
        if (v->type != JValue::String) {
            changed = true;
            return;
        }
        dst = utf8_to_wide(v->s);
    };
    auto bool_field = [&](const char* key, bool& dst) {
        const JValue* v = j.get(key);
        if (!v) return;
        if (v->type != JValue::Bool) {
            changed = true;
            return;
        }
        dst = v->b;
    };
    auto int_field = [&](const char* key, int& dst, int lo, int hi) {
        const JValue* v = j.get(key);
        if (!v) return;
        if (!(v->type == JValue::Int || v->type == JValue::UInt || v->type == JValue::Double)) {
            changed = true;
            return;
        }
        long long raw = v->i64_or(dst);
        if (v->type == JValue::Double && v->d != (double)raw) changed = true;
        long long clamped = std::max((long long)lo, std::min((long long)hi, raw));
        if (clamped != raw) changed = true;
        dst = (int)clamped;
    };
    auto dbl_field = [&](const char* key, double& dst, double lo, double hi) {
        const JValue* v = j.get(key);
        if (!v) return;
        if (!(v->type == JValue::Int || v->type == JValue::UInt || v->type == JValue::Double)) {
            changed = true;
            return;
        }
        double raw = v->dbl_or(dst);
        if (!std::isfinite(raw)) {
            changed = true;
            raw = dst;
        }
        double clamped = std::max(lo, std::min(hi, raw));
        if (clamped != raw) changed = true;
        dst = clamped;
    };

    // game_path (trim quotes/whitespace like v1.4.1)
    {
        std::wstring raw_gp;
        const JValue* gv = j.get("game_path");
        if (gv) {
            if (gv->type == JValue::String) {
                raw_gp = utf8_to_wide(gv->s);
                std::wstring t = trim_ws_w(raw_gp);
                if (t.size() >= 2 && t.front() == L'"' && t.back() == L'"') t = trim_ws_w(t.substr(1, t.size() - 2));
                if (t != raw_gp) changed = true;
                out.game_path = t;
            } else {
                changed = true;
            }
        }
    }
    std::wstring original_game_path = out.game_path;

    str_field("account", out.account);
    str_field("replay_root", out.replay_root);
    str_field("export_dir", out.export_dir);
    str_field("repo_dir", out.repo_dir);
    str_field("editor_exe", out.editor_exe);
    str_field("openwatch_exe", out.openwatch_exe);
    str_field("openwatch_dir", out.openwatch_dir);
    str_field("log_dir", out.log_dir);
    str_field("overlay_dll", out.overlay_dll);

    if (out.repo_dir.empty()) {
        out.repo_dir = repo_dir();
        if (const JValue* v = j.get("repo_dir"); v && v->type == JValue::String && v->s.empty()) changed = true;
    }
    // Old dev-repo defaults become auto so installed layouts resolve <base>\openwatch.
    {
        std::wstring dev_root = join_path(out.repo_dir, L"vendor\\openwatch");
        std::wstring dev_exe = join_path(dev_root, L"build\\openwatch.exe");
        if (iequals_w(out.openwatch_exe, kDefaultOpenwatchExe) || iequals_w(out.openwatch_exe, dev_exe)) {
            out.openwatch_exe.clear();
            if (const JValue* v = j.get("openwatch_exe"); v && v->type == JValue::String) changed = true;
        }
        if (iequals_w(out.openwatch_dir, kDefaultOpenwatchDir) || iequals_w(out.openwatch_dir, dev_root)) {
            out.openwatch_dir.clear();
            if (const JValue* v = j.get("openwatch_dir"); v && v->type == JValue::String) changed = true;
        }
    }

    // Ports
    {
        const JValue* ports = j.get("openwatch_ports");
        if (ports) {
            if (ports->type != JValue::Object) {
                changed = true;
            } else {
                auto port = [&](const char* key, int& dst) {
                    const JValue* pv = ports->get(key);
                    if (!pv) {
                        changed = true;
                        return;
                    }
                    if (!(pv->type == JValue::Int || pv->type == JValue::UInt || pv->type == JValue::Double)) {
                        changed = true;
                        return;
                    }
                    long long raw = pv->i64_or(dst);
                    if (raw < 1 || raw > 65535) {
                        changed = true;
                        return;
                    }
                    dst = (int)raw;
                };
                port("bnet", out.openwatch_ports.bnet);
                port("signon", out.openwatch_ports.signon);
                port("relay", out.openwatch_ports.relay);
                port("lobby", out.openwatch_ports.lobby);
                port("game", out.openwatch_ports.game);
                port("replays", out.openwatch_ports.replays);
                port("ingest", out.openwatch_ports.ingest);
                if (const JValue* sp = ports->get("signon_port")) {
                    if (sp->type == JValue::Int || sp->type == JValue::UInt || sp->type == JValue::Double) {
                        long long n = sp->i64_or(0);
                        if (n >= 1 && n <= 65535)
                            out.openwatch_ports.signon = (int)n;
                        else
                            changed = true;
                    } else {
                        changed = true;
                    }
                }
            }
        }
    }

    bool_field("auto_monitor", out.auto_monitor);
    int_field("poll_ms", out.poll_ms, 200, 60000);
    int_field("http_timeout_s", out.http_timeout_s, 1, 300);
    int_field("http_retries", out.http_retries, 1, 10);
    dbl_field("http_retry_delay_s", out.http_retry_delay_s, 0.0, 30.0);
    dbl_field("live_harvest_timeout_s", out.live_harvest_timeout_s, 0.0, 3600.0);
    if (out.live_harvest_timeout_s > 0.0 && out.live_harvest_timeout_s < 1.0) {
        out.live_harvest_timeout_s = 1.0;
        changed = true;
    }
    bool_field("harvest_local_auto", out.harvest_local_auto);
    bool_field("overlay_enabled", out.overlay_enabled);
    int_field("overlay_wait_ms", out.overlay_wait_ms, 1000, 600000);

    // Normalize / clamp / safe defaults
    if (out.game_path.empty() || (iequals_w(out.game_path, kDefaultGamePath) && !file_exists(out.game_path))) {
        std::wstring detected = detect_game_exe();
        if (!detected.empty()) out.game_path = detected;
    }
    if (out.game_path != original_game_path) changed = true;
    if (out.account.empty()) {
        out.account = kDefaultAccount;
        if (const JValue* v = j.get("account"); v && v->type == JValue::String) changed = true;
    }
    if (out.replay_root.empty()) {
        out.replay_root = kDefaultReplayRoot;
        if (const JValue* v = j.get("replay_root"); v && v->type == JValue::String) changed = true;
    }
    if (out.log_dir.empty()) {
        out.log_dir = kDefaultLogDir;
        if (const JValue* v = j.get("log_dir"); v && v->type == JValue::String) changed = true;
    }
    if (out.overlay_dll.empty()) {
        out.overlay_dll = L"overlay\\ow2_overlay.dll";
        if (const JValue* v = j.get("overlay_dll"); v && v->type == JValue::String) changed = true;
    }
    std::wstring raw_export = out.export_dir;
    out.export_dir = effective_export_dir(base, out);
    if (out.export_dir != raw_export) changed = true;

    cfg = std::move(out);
    if (normalized_changed) *normalized_changed = changed;
    return true;
}

bool load_preferences(const std::wstring& base, Config& cfg, UiPrefs& ui, PreferencesInfo& info, std::string& err,
                      bool* created) {
    info = PreferencesInfo{};
    if (created) *created = false;
    err.clear();
    ui = default_ui_prefs();
    default_config_for_base(base, cfg);
    std::wstring path = runtime_paths(base).config_path;

    if (!file_exists(path)) {
        cfg.game_path = detect_game_exe();
        JValue doc = build_document(nullptr, cfg, ui);
        std::string out = json_dump(doc, 1) + "\n";
        if (!write_file_atomic(path, out.data(), out.size(), &err)) return false;
        if (created) *created = true;
        info.created = true;
        info.loaded = true;
        info.schema_version_in = kConfigSchemaVersion;
        info.schema_version_out = kConfigSchemaVersion;
        return true;
    }

    std::string raw;
    if (!read_file(path, raw)) {
        err = "cannot read config.json";
        return false;
    }
    JValue j;
    std::string perr;
    bool parsed = json_parse(strip_bom_copy(raw), j, perr) && j.type == JValue::Object;
    if (!parsed) {
        std::wstring backup;
        std::string bkerr;
        if (!backup_file_unique(path, L"config.json.corrupt-", backup, &bkerr)) {
            err = "config.json parse error: " + perr + "; backup failed (" + bkerr + "); original left untouched";
            return false;
        }
        info.corrupt_recovered = true;
        info.corrupt_backup = backup;
        info.schema_version_in = 0;
        append_config_log(base, "config.json corrupt (" + perr + "); original backed up to " + wide_to_utf8(backup) +
                                   "; restoring defaults");
        default_config_for_base(base, cfg);
        cfg.game_path = detect_game_exe();
        ui = default_ui_prefs();
        JValue doc = build_document(nullptr, cfg, ui);
        std::string out = json_dump(doc, 1) + "\n";
        std::string werr;
        bool wrote = write_file_atomic(path, out.data(), out.size(), &werr);
        info.upgraded_in_place = wrote;
        info.loaded = true;
        info.schema_version_out = kConfigSchemaVersion;
        info.warning = "config.json was corrupt (" + perr + "); original backed up to " +
                       wide_to_utf8(file_name(backup)) + ";" + (wrote ? " defaults restored" : " defaults used (rewrite failed)");
        if (!wrote) info.warning += ": " + werr;
        return true;
    }

    int in_ver = 0;
    bool ver_bad = false;
    if (const JValue* sv = j.get("schema_version")) {
        if (sv->type == JValue::Int || sv->type == JValue::UInt || sv->type == JValue::Double) {
            long long n = sv->i64_or(0);
            if (n >= 0 && n <= 1000000)
                in_ver = (int)n;
            else
                ver_bad = true;
        } else {
            ver_bad = true;
        }
    } else {
        ver_bad = true;  // unversioned legacy config
    }
    info.schema_version_in = in_ver;

    Config parsed_cfg;
    bool normalized_changed = false;
    config_from_json_object(j, base, parsed_cfg, &normalized_changed);
    UiPrefs parsed_ui = ui_prefs_from_json(j.get("ui"));
    cfg = std::move(parsed_cfg);
    ui = parsed_ui;

    static const char* kKnownKeys[] = {
        "game_path",       "account",        "replay_root",          "export_dir",          "repo_dir",
        "editor_exe",      "auto_monitor",   "poll_ms",              "http_timeout_s",      "http_retries",
        "http_retry_delay_s", "live_harvest_timeout_s", "openwatch_exe", "openwatch_dir",     "openwatch_ports",
        "log_dir",         "harvest_local_auto", "overlay_enabled",  "overlay_dll",         "overlay_wait_ms",
        "schema_version",  "ui",
    };
    bool missing = false;
    for (const char* k : kKnownKeys) {
        if (!j.get(k)) {
            missing = true;
            break;
        }
    }
    bool legacy = j.get("python_exe") != nullptr || j.get("import_script") != nullptr;
    bool needs_write = in_ver != kConfigSchemaVersion || ver_bad || normalized_changed || legacy || missing ||
                       j.get("ui") == nullptr || j.get("schema_version") == nullptr;

    if (needs_write) {
        bool may_write = true;
        if (in_ver < kConfigSchemaVersion) {
            std::wstring backup;
            std::string bkerr;
            std::wstring label = L"config.json.v" + std::to_wstring(in_ver < 1 ? 1 : in_ver) + L".bak-";
            if (backup_file_unique(path, label, backup, &bkerr)) {
                info.migration_backup = backup;
                info.migrated = true;
                append_config_log(base, "migrated config.json schema " + std::to_string(in_ver) + " -> " +
                                           std::to_string(kConfigSchemaVersion) + " (backup " +
                                           wide_to_utf8(file_name(backup)) + ")");
            } else {
                may_write = false;
                info.warning = "config.json migration backup failed (" + bkerr + "); original left untouched";
            }
        }
        if (may_write) {
            JValue doc = build_document(&j, cfg, ui);
            std::string out = json_dump(doc, 1) + "\n";
            std::string werr;
            if (write_file_atomic(path, out.data(), out.size(), &werr)) {
                info.upgraded_in_place = true;
                info.schema_version_out = kConfigSchemaVersion;
            } else {
                if (!info.warning.empty()) info.warning += "; ";
                info.warning += "cannot write config.json (" + werr + "); using loaded values";
                info.schema_version_out = in_ver;
            }
        } else {
            info.schema_version_out = in_ver;
        }
    } else {
        info.schema_version_out = in_ver;
    }
    info.loaded = true;
    return true;
}

bool save_preferences(const std::wstring& base, const Config& cfg, const UiPrefs& ui, std::string& err) {
    err.clear();
    std::wstring path = runtime_paths(base).config_path;
    JValue existing = JValue::make_object();
    if (file_exists(path)) {
        std::string raw;
        if (!read_file(path, raw)) {
            err = "cannot read existing config.json";
            return false;
        }
        JValue j;
        std::string perr;
        if (json_parse(strip_bom_copy(raw), j, perr) && j.type == JValue::Object) {
            existing = std::move(j);
        } else {
            std::wstring backup;
            std::string bkerr;
            if (!backup_file_unique(path, L"config.json.corrupt-", backup, &bkerr)) {
                err = "existing config.json is corrupt and backup failed (" + bkerr + "); refusing to overwrite";
                return false;
            }
            append_config_log(base, "config.json corrupt before save (" + perr + "); original backed up to " +
                                       wide_to_utf8(backup));
        }
    }
    JValue doc = build_document(&existing, cfg, ui);
    std::string out = json_dump(doc, 1) + "\n";
    return write_file_atomic(path, out.data(), out.size(), &err);
}

bool load_or_create_config(const std::wstring& base, Config& cfg, std::string& err, bool* created) {
    UiPrefs ui;
    PreferencesInfo info;
    std::string lerr;
    if (!load_preferences(base, cfg, ui, info, lerr, created)) {
        err = lerr;
        return false;
    }
    err = info.warning;
    return true;
}

bool save_config(const std::wstring& base, const Config& cfg, std::string& err) {
    UiPrefs ui = default_ui_prefs();
    std::wstring path = runtime_paths(base).config_path;
    if (file_exists(path)) {
        std::string raw;
        JValue j;
        std::string perr;
        if (read_file(path, raw) && json_parse(strip_bom_copy(raw), j, perr) && j.type == JValue::Object) {
            ui = ui_prefs_from_json(j.get("ui"));
        }
    }
    return save_preferences(base, cfg, ui, err);
}

}  // namespace ct
