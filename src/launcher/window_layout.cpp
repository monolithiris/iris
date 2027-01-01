// window_layout.cpp
#include "window_layout.h"

#include <algorithm>

namespace ct {

int logical_to_px(int logical, int dpi) {
    if (dpi <= 0) dpi = 96;
    return (int)(((long long)logical * dpi + 48) / 96);
}

int px_to_logical(int px, int dpi) {
    if (dpi <= 0) dpi = 96;
    return (int)(((long long)px * 96 + dpi / 2) / dpi);
}

void clamp_min_track_size(int dpi, int work_left, int work_top, int work_right, int work_bottom, int min_logical_w,
                          int min_logical_h, int& out_w, int& out_h) {
    int workW = std::max(1, work_right - work_left);
    int workH = std::max(1, work_bottom - work_top);
    int minW = logical_to_px(std::max(1, min_logical_w), dpi);
    int minH = logical_to_px(std::max(1, min_logical_h), dpi);
    out_w = std::max(1, std::min(minW, workW));
    out_h = std::max(1, std::min(minH, workH));
}

WindowRectPx clamp_window_to_work_area(int desired_x, int desired_y, int desired_w, int desired_h, int work_left,
                                       int work_top, int work_right, int work_bottom, int dpi, int min_logical_w,
                                       int min_logical_h) {
    WindowRectPx r;
    int workW = std::max(1, work_right - work_left);
    int workH = std::max(1, work_bottom - work_top);
    int minW = 0, minH = 0;
    clamp_min_track_size(dpi, work_left, work_top, work_right, work_bottom, min_logical_w, min_logical_h, minW, minH);
    r.w = std::max(minW, std::min(desired_w > 0 ? desired_w : minW, workW));
    r.h = std::max(minH, std::min(desired_h > 0 ? desired_h : minH, workH));
    r.x = desired_x;
    r.y = desired_y;
    if (r.x + r.w > work_right) r.x = work_right - r.w;
    if (r.x < work_left) r.x = work_left;
    if (r.y + r.h > work_bottom) r.y = work_bottom - r.h;
    if (r.y < work_top) r.y = work_top;
    return r;
}

}  // namespace ct
