// editdraft.h -- v1.4.1 headless model for key-bound Name/Date edit drafts.
// Drafts are bound to a stable replay key (library relative path / match id),
// never to a row index. Background refreshes keep drafts attached to their
// original key; identity is rechecked before save and conflicts do not write.
#pragma once

#include <map>
#include <string>
#include <vector>

namespace ct {

struct EditTarget {
    std::wstring key;          // stable row key (e.g. "<match>\\replay.prp")
    std::string match_id;
    std::wstring display_name;  // meta at refresh time
    std::wstring happened_at;   // ISO UTC meta at refresh time
    std::wstring local_date;    // "YYYY-MM-DD HH:MM" local display
    bool editable = true;
};

struct EditDraft {
    bool present = false;
    int field = 1;  // 1 = name, 2 = date
    std::wstring key;  // raw stable key
    std::string match_id;
    std::wstring base_display_name;
    std::wstring base_happened_at;
    std::wstring base_date_local;
    std::wstring name;
    std::wstring date;
    int caret = 0;
    int anchor = -1;
    bool error = false;
    std::wstring error_text;
};

struct EditSavePlan {
    bool ok = false;
    bool conflict = false;
    bool validation_error = false;
    std::wstring error;
    std::wstring key;      // normalized key
    std::wstring raw_key;  // target raw key
    std::string match_id;
    std::wstring name;
    std::wstring iso_utc;
};

class EditDraftModel {
public:
    std::map<std::wstring, EditDraft> drafts;  // key = normalize_key(stable key)
    EditDraft active;
    bool has_active = false;
    // Set on background refresh when the active replay disappeared or its meta changed.
    std::wstring last_conflict;
    bool conflict_pending = false;

    static std::wstring normalize_key(const std::wstring& key);
    static EditDraft fresh_draft(const EditTarget& t, int field);
    static const EditTarget* find_target(const std::vector<EditTarget>& targets, const std::wstring& key);

    // Persist current active working buffer (text/caret/anchor/error) into drafts map.
    void stash();

    // Reconcile a refresh (sorting/import/background harvest/add). Keeps editing on
    // the original key when it still exists (even if requested_key points elsewhere).
    // If the original disappeared, the draft stays in drafts map and a conflict
    // message is queued; nothing is rebound to another key or written. Returns the
    // selected key (raw target key) or empty when no requested/current target exists.
    std::wstring reconcile(const std::vector<EditTarget>& targets, const std::wstring& requested_key,
                           const std::wstring& current_key);

    // Selection changed to target: restore its stored draft (returns true and sets
    // has_active/active) or detach active editing (returns false, active cleared).
    bool select_target(const EditTarget& t);

    // Begin editing a field on target (restores any stored draft for that key).
    void begin(const EditTarget& t, int field);

    // Esc: discard the active draft for its key.
    void revert_active();

    void set_error(const std::wstring& msg);
    void clear_error();

    // Validate + recheck identity against fresh target list. Does not write.
    EditSavePlan prepare_save(const std::vector<EditTarget>& targets) const;

    // Call after the caller successfully wrote meta for plan.key.
    void commit_success();

    // Consume a queued conflict message (returns empty when none).
    std::wstring take_conflict();
};

}  // namespace ct
