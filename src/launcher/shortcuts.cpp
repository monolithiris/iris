// shortcuts.cpp
#include "shortcuts.h"

#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

namespace ct {

LauncherShortcut resolve_launcher_shortcut(bool ctrl, bool shift, int vk, bool text_field_focus, bool modal_open,
                                           bool library_tab) {
    if (text_field_focus || modal_open) return LauncherShortcut::None;
    if (vk == VK_F5) return LauncherShortcut::RefreshLibrary;
    if (!library_tab) return LauncherShortcut::None;
    if (ctrl && !shift && vk == 'F') return LauncherShortcut::FocusSearch;
    if (ctrl && !shift && vk == 'A') return LauncherShortcut::SelectAllVisible;
    if (ctrl && vk == 'Z') return shift ? LauncherShortcut::Redo : LauncherShortcut::Undo;
    if (ctrl && vk == 'Y') return LauncherShortcut::Redo;
    if (!ctrl && vk == VK_F2) return LauncherShortcut::RenameSelected;
    if (!ctrl && vk == VK_DELETE) return LauncherShortcut::DeleteRequest;
    if (!ctrl && vk == VK_ESCAPE) return LauncherShortcut::Escape;
    if (vk == VK_UP) return LauncherShortcut::MoveUp;
    if (vk == VK_DOWN) return LauncherShortcut::MoveDown;
    if (vk == VK_HOME) return LauncherShortcut::MoveHome;
    if (vk == VK_END) return LauncherShortcut::MoveEnd;
    if (vk == VK_PRIOR) return LauncherShortcut::MovePageUp;
    if (vk == VK_NEXT) return LauncherShortcut::MovePageDown;
    return LauncherShortcut::None;
}

}  // namespace ct
