// window_layout.h -- pure DPI/work-area window clamping helpers (testable headlessly).
#pragma once

namespace ct {

struct WindowRectPx {
    int x = 0;
    int y = 0;
    int w = 0;
    int h = 0;
};

// Clamps a desired physical-pixel window rectangle into the monitor work area
// (left/top/right/bottom, e.g. rcWork), respecting the logical minimum size
// scaled by dpi but never exceeding the available work area. The resulting
// window rectangle is always fully inside the work area.
WindowRectPx clamp_window_to_work_area(int desired_x, int desired_y, int desired_w, int desired_h, int work_left,
                                       int work_top, int work_right, int work_bottom, int dpi, int min_logical_w = 860,
                                       int min_logical_h = 560);

// Computes WM_GETMINMAXINFO ptMinTrackSize in physical pixels for the given
// monitor work area: logical minimum scaled by dpi, clamped to the work area
// (so high-DPI small monitors never force a minimum larger than the screen).
void clamp_min_track_size(int dpi, int work_left, int work_top, int work_right, int work_bottom, int min_logical_w,
                          int min_logical_h, int& out_w, int& out_h);

// Logical <-> physical conversion helpers (96 DPI baseline).
int logical_to_px(int logical, int dpi);
int px_to_logical(int px, int dpi);

}  // namespace ct
