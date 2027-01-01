// undo_stack.cpp
#include "undo_stack.h"

#include <algorithm>

#include "util.h"

namespace ct {

bool read_meta_bytes(const std::wstring& path, std::string& out, bool* existed) {
    out.clear();
    if (existed) *existed = false;
    if (!file_exists(path)) return true;
    if (existed) *existed = true;
    return read_file(path, out);
}

bool restore_meta_bytes(const std::wstring& path, const std::string& bytes, std::string* err) {
    std::string werr;
    if (!write_file_atomic(path, bytes.data(), bytes.size(), &werr)) {
        if (err) *err = "cannot restore " + wide_to_utf8(path) + ": " + werr;
        return false;
    }
    return true;
}

UndoStack::UndoStack(size_t capacity) : capacity_(capacity == 0 ? 1 : capacity) {}

void UndoStack::push(UndoRecord rec) {
    if (rec.empty()) return;
    redo_.clear();
    undo_.push_back(std::move(rec));
    while (undo_.size() > capacity_) undo_.erase(undo_.begin());
}

std::wstring UndoStack::undo_label() const { return undo_.empty() ? std::wstring() : undo_.back().label; }
std::wstring UndoStack::redo_label() const { return redo_.empty() ? std::wstring() : redo_.back().label; }

void UndoStack::clear() {
    undo_.clear();
    redo_.clear();
}

namespace {
bool apply_record(const UndoRecord& rec, bool undo_dir, std::wstring& err) {
    // Validate every file first (all-or-nothing before writing any).
    for (const auto& f : rec.files) {
        std::string cur;
        if (!read_meta_bytes(f.meta_path, cur, nullptr)) {
            err = L"Cannot read " + f.meta_path;
            return false;
        }
        const std::string& expected = undo_dir ? f.after : f.before;
        if (cur != expected) {
            err = L"File changed outside iris since the edit: " + f.meta_path +
                  L" (undo/redo refused; refresh and retry)";
            return false;
        }
    }
    for (const auto& f : rec.files) {
        const std::string& target = undo_dir ? f.before : f.after;
        if (target.empty() && !file_exists(f.meta_path)) continue;
        std::string werr;
        if (!restore_meta_bytes(f.meta_path, target, &werr)) {
            err = utf8_to_wide(werr);
            return false;
        }
    }
    return true;
}
}  // namespace

bool UndoStack::undo(std::wstring* applied_label, std::wstring* error_out) {
    if (undo_.empty()) return false;
    UndoRecord rec = undo_.back();
    std::wstring err;
    if (!apply_record(rec, true, err)) {
        if (error_out) *error_out = err;
        return false;
    }
    undo_.pop_back();
    redo_.push_back(rec);
    if (applied_label) *applied_label = rec.label;
    return true;
}

bool UndoStack::redo(std::wstring* applied_label, std::wstring* error_out) {
    if (redo_.empty()) return false;
    UndoRecord rec = redo_.back();
    std::wstring err;
    if (!apply_record(rec, false, err)) {
        if (error_out) *error_out = err;
        return false;
    }
    redo_.pop_back();
    undo_.push_back(rec);
    if (applied_label) *applied_label = rec.label;
    return true;
}

}  // namespace ct
