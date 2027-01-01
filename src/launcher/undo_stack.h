// undo_stack.h -- session-scoped undo/redo for reversible launcher metadata
// actions (inline Name/Date, batch rename/date, tags/notes/rating/collection).
// Each record stores exact meta.json bytes before/after for affected files and
// restores atomically only when current bytes match the expected state.
#pragma once

#include <cstddef>
#include <string>
#include <vector>

namespace ct {

struct UndoFileChange {
    std::wstring meta_path;
    std::string before;
    std::string after;
};

struct UndoRecord {
    std::wstring label;
    std::vector<UndoFileChange> files;
    bool empty() const { return files.empty(); }
};

class UndoStack {
  public:
    explicit UndoStack(size_t capacity = 50);

    void push(UndoRecord rec);  // clears redo history
    bool can_undo() const { return !undo_.empty(); }
    bool can_redo() const { return !redo_.empty(); }
    size_t undo_size() const { return undo_.size(); }
    size_t redo_size() const { return redo_.size(); }
    std::wstring undo_label() const;
    std::wstring redo_label() const;
    void clear();

    // Restores before/after bytes atomically; fails without writing if any file's
    // current bytes differ from the expected state (external change conflict).
    bool undo(std::wstring* applied_label = nullptr, std::wstring* error = nullptr);
    bool redo(std::wstring* applied_label = nullptr, std::wstring* error = nullptr);

  private:
    size_t capacity_ = 50;
    std::vector<UndoRecord> undo_;
    std::vector<UndoRecord> redo_;
};

bool read_meta_bytes(const std::wstring& path, std::string& out, bool* existed = nullptr);
bool restore_meta_bytes(const std::wstring& path, const std::string& bytes, std::string* err);

}  // namespace ct
