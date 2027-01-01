// shortcuts.h -- pure launcher shortcut mapping (respects text-field focus and
// modal traps so Ctrl+A/C/X/V/Z stay local to text fields).
#pragma once

namespace ct {

enum class LauncherShortcut {
    None = 0,
    FocusSearch,
    SelectAllVisible,
    Undo,
    Redo,
    RenameSelected,
    DeleteRequest,
    RefreshLibrary,
    Escape,
    MoveUp,
    MoveDown,
    MoveHome,
    MoveEnd,
    MovePageUp,
    MovePageDown,
};

// vk uses Windows virtual-key codes. Global launcher shortcuts are disabled
// while a text field is focused or a modal dialog is open.
LauncherShortcut resolve_launcher_shortcut(bool ctrl, bool shift, int vk, bool text_field_focus, bool modal_open,
                                           bool library_tab);

}  // namespace ct
