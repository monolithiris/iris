// theme.h -- palette constants shared with contrast self-checks.
#pragma once

namespace ct {
namespace theme {

// Informational/dim text colors (RGB hex without alpha).
constexpr unsigned kDimRgb = 0x96979d;    // was 0x77787c (3.91:1 on sidebar) -> >=4.5:1 on all dark UI backgrounds
constexpr unsigned kMutedRgb = 0xb0b0af;

// Dark backgrounds informational text can appear on.
constexpr unsigned kDarkBackgrounds[] = {
    0x141518,  // surface
    0x1a1b1e,  // sidebar
    0x202124,  // panel
    0x15161a,  // edit field
    0x1b1c20,  // row
    0x1b1830,  // focused edit field
    0x1c1d21,  // button bg
    0x292a2f,  // pill neutral
    0x2a2b31,  // row/button hover
    0x27213f,  // accent tint
    0x2c2d33,  // scroll track
};

// WCAG 2.x relative-luminance contrast ratio between two sRGB hex colors.
double contrast_ratio_rgb(unsigned rgb_fg, unsigned rgb_bg);
double min_contrast_on_dark_backgrounds(unsigned rgb_fg);

}  // namespace theme
}  // namespace ct
