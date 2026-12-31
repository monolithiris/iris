// gui.h -- iris Win32 window.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <string>

namespace ct {

int run_gui(HINSTANCE hInst, int nCmdShow, const std::wstring& game_override = L"");

}  // namespace ct
