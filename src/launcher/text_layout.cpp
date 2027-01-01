// text_layout.cpp
#include "text_layout.h"

#include <algorithm>
#include <cmath>

namespace ct {

namespace {
int sc_px(int logical, int dpi) {
    if (dpi <= 0) dpi = 96;
    return (int)std::lround((double)logical * (double)dpi / 96.0);
}
}  // namespace

EditFieldGeometry compute_edit_field_geometry(int field_left, int field_right, int dpi, int prefix_to_caret_px) {
    EditFieldGeometry g;
    g.inset = sc_px(8, dpi);
    int right_inset = sc_px(8, dpi);
    int pad2 = sc_px(2, dpi);
    g.avail_w = std::max(0, (field_right - right_inset) - (field_left + g.inset) - pad2);
    g.scroll_x = prefix_to_caret_px > g.avail_w ? prefix_to_caret_px - g.avail_w : 0;
    if (g.scroll_x > 0) g.scroll_x += sc_px(6, dpi);
    g.text_left = field_left + g.inset - g.scroll_x;
    return g;
}

int edit_caret_from_click(int click_x, int field_left, int field_right, int dpi, int current_prefix_px, int text_len,
                          const std::function<int(int)>& measure_prefix) {
    if (text_len < 0) text_len = 0;
    EditFieldGeometry g = compute_edit_field_geometry(field_left, field_right, dpi, current_prefix_px);
    int target = click_x - g.text_left;
    int best = 0;
    int bestd = std::abs(target - (measure_prefix ? measure_prefix(0) : 0));
    for (int i = 1; i <= text_len; ++i) {
        int w = measure_prefix ? measure_prefix(i) : 0;
        int d = std::abs(target - w);
        if (d <= bestd) {
            bestd = d;
            best = i;
        }
    }
    return best;
}

}  // namespace ct
