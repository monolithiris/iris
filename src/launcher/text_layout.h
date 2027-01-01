// text_layout.h -- shared inline edit-field geometry for painting and pointer hit-testing.
#pragma once

#include <functional>

namespace ct {

struct EditFieldGeometry {
    int inset = 0;      // px from field left to text origin before scrolling
    int avail_w = 0;    // visible text width before right padding
    int scroll_x = 0;   // horizontal text scroll in px (>= 0)
    int text_left = 0;  // field_left + inset - scroll_x
};

// Shared layout used by the edit-field painter and caret hit-test:
//   inset = sc(8), right inset = sc(8), avail = field width - 2*inset - sc(2)
//   scroll = max(0, prefix_to_caret - avail), plus sc(6) when scrolled
//   text_left = field_left + inset - scroll
// so clicking a character in a long/end-scrolled field maps to the drawn glyph.
EditFieldGeometry compute_edit_field_geometry(int field_left, int field_right, int dpi, int prefix_to_caret_px);

// Returns the caret index (0..text_len) nearest to click_x given the same
// geometry and a prefix-width measure (measure(0)=0, measure(len)=full width).
int edit_caret_from_click(int click_x, int field_left, int field_right, int dpi, int current_prefix_px, int text_len,
                          const std::function<int(int)>& measure_prefix);

}  // namespace ct
