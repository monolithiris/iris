// editdraft.cpp -- v1.4.1 key-bound Name/Date edit draft model.
#include "editdraft.h"

#include "replaymeta.h"
#include "util.h"

namespace ct {

namespace {
std::wstring trim_ws_copy(const std::wstring& s) {
    size_t a = 0, b = s.size();
    while (a < b && (s[a] == L' ' || s[a] == L'\t' || s[a] == L'\r' || s[a] == L'\n')) ++a;
    while (b > a && (s[b - 1] == L' ' || s[b - 1] == L'\t' || s[b - 1] == L'\r' || s[b - 1] == L'\n')) --b;
    return s.substr(a, b - a);
}
}  // namespace

std::wstring EditDraftModel::normalize_key(const std::wstring& key) { return lower_w(key); }

EditDraft EditDraftModel::fresh_draft(const EditTarget& t, int field) {
    EditDraft d;
    d.present = true;
    d.field = field > 0 ? field : 1;
    d.key = t.key;
    d.match_id = t.match_id;
    d.base_display_name = t.display_name;
    d.base_happened_at = t.happened_at;
    d.base_date_local = t.local_date;
    d.name = t.display_name;
    d.date = t.local_date;
    d.caret = (int)(d.field == 2 ? d.date.size() : d.name.size());
    d.anchor = -1;
    return d;
}

const EditTarget* EditDraftModel::find_target(const std::vector<EditTarget>& targets, const std::wstring& key) {
    if (key.empty()) return nullptr;
    std::wstring want = normalize_key(key);
    for (const auto& t : targets) {
        if (!t.editable) continue;
        if (normalize_key(t.key) == want) return &t;
    }
    return nullptr;
}

void EditDraftModel::stash() {
    if (!has_active) return;
    if (active.key.empty()) return;
    active.present = true;
    drafts[normalize_key(active.key)] = active;
}

std::wstring EditDraftModel::reconcile(const std::vector<EditTarget>& targets, const std::wstring& requested_key,
                                       const std::wstring& current_key) {
    const bool was_editing = has_active;
    std::wstring active_key = was_editing ? normalize_key(active.key) : std::wstring();
    stash();
    conflict_pending = false;
    last_conflict.clear();
    if (was_editing) {
        const EditTarget* at = find_target(targets, active_key);
        if (!at) {
            // Original replay disappeared (deleted/moved outside). Keep the draft
            // attached to its original key; do not rebind it to the new selection.
            has_active = false;
            active = EditDraft{};
            last_conflict =
                L"Your unsaved edit draft was kept, but the original replay is no longer in the library. "
                L"Nothing was written; reselect the replay to restore the draft.";
            conflict_pending = true;
        } else {
            // Keep editing the same key even if a background job asked to select
            // a newly added/harvested row. Detect external meta changes too.
            if (active.match_id != at->match_id || active.base_display_name != at->display_name ||
                active.base_happened_at != at->happened_at) {
                last_conflict =
                    L"This replay changed on disk while you were editing (metadata/identity mismatch). "
                    L"Your draft was kept; saving is blocked until you resolve it.";
                conflict_pending = true;
            }
            active.key = at->key;
            drafts[active_key] = active;
            has_active = true;
            return at->key;
        }
    }
    // Not editing (or original gone): choose requested target, else keep current if still present.
    const EditTarget* sel = nullptr;
    if (!requested_key.empty()) sel = find_target(targets, requested_key);
    if (!sel && !current_key.empty()) sel = find_target(targets, current_key);
    if (sel) return sel->key;
    return std::wstring();
}

bool EditDraftModel::select_target(const EditTarget& t) {
    std::wstring k = normalize_key(t.key);
    auto it = drafts.find(k);
    if (it != drafts.end() && it->second.present) {
        active = it->second;
        active.key = t.key;
        has_active = true;
        return true;
    }
    has_active = false;
    active = EditDraft{};
    return false;
}

void EditDraftModel::begin(const EditTarget& t, int field) {
    std::wstring k = normalize_key(t.key);
    auto it = drafts.find(k);
    if (it != drafts.end() && it->second.present) {
        active = it->second;
        active.key = t.key;
        active.field = field > 0 ? field : active.field;
        has_active = true;
    } else {
        active = fresh_draft(t, field);
        has_active = true;
        drafts[k] = active;
    }
    if (active.field == 2) {
        if (active.caret > (int)active.date.size()) active.caret = (int)active.date.size();
    } else {
        if (active.caret > (int)active.name.size()) active.caret = (int)active.name.size();
    }
    if (active.caret < 0) active.caret = 0;
}

void EditDraftModel::revert_active() {
    if (has_active && !active.key.empty()) drafts.erase(normalize_key(active.key));
    has_active = false;
    active = EditDraft{};
}

void EditDraftModel::set_error(const std::wstring& msg) {
    if (!has_active) return;
    active.error = true;
    active.error_text = msg;
    stash();
}

void EditDraftModel::clear_error() {
    if (!has_active) return;
    active.error = false;
    active.error_text.clear();
    stash();
}

EditSavePlan EditDraftModel::prepare_save(const std::vector<EditTarget>& targets) const {
    EditSavePlan p;
    if (!has_active) {
        p.conflict = true;
        p.error = L"No active edit draft (nothing to save).";
        return p;
    }
    const EditTarget* t = find_target(targets, active.key);
    if (!t) {
        p.conflict = true;
        p.error = L"Cannot save: the original replay is no longer in the library. Your draft was kept; nothing was written.";
        return p;
    }
    if (!active.match_id.empty() && active.match_id != t->match_id) {
        p.conflict = true;
        p.error = L"Cannot save: the replay identity changed (match id mismatch). Your draft was kept; nothing was written.";
        return p;
    }
    if (active.base_display_name != t->display_name || active.base_happened_at != t->happened_at) {
        p.conflict = true;
        p.error = L"Cannot save: this replay's metadata changed on disk since you started editing. Your draft was kept; "
                  L"nothing was written.";
        return p;
    }
    std::wstring name = trim_ws_copy(active.name);
    if (name.empty()) {
        p.validation_error = true;
        p.error = L"Name cannot be empty (not saved).";
        return p;
    }
    std::wstring iso;
    // The date field only displays local minutes. If the user did not change
    // it (Name-only save / explicit Save Details on untouched date), keep the
    // exact original UTC instant including seconds instead of reparsing the
    // shortened display text. Only an edited date is parsed/normalized.
    if (active.date == active.base_date_local && !t->happened_at.empty()) {
        iso = t->happened_at;
    } else {
        std::string derr;
        if (!normalize_local_datetime_input(active.date, iso, derr)) {
            p.validation_error = true;
            p.error = L"Invalid date. Use YYYY-MM-DD [HH:MM]";
            return p;
        }
    }
    p.ok = true;
    p.key = normalize_key(t->key);
    p.raw_key = t->key;
    p.match_id = t->match_id;
    p.name = name;
    p.iso_utc = iso;
    return p;
}

void EditDraftModel::commit_success() {
    if (has_active && !active.key.empty()) drafts.erase(normalize_key(active.key));
    has_active = false;
    active = EditDraft{};
}

std::wstring EditDraftModel::take_conflict() {
    if (!conflict_pending) return std::wstring();
    conflict_pending = false;
    std::wstring s = last_conflict;
    last_conflict.clear();
    return s;
}

}  // namespace ct
