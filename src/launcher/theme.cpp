// theme.cpp
#include "theme.h"

#include <algorithm>
#include <cmath>

namespace ct {
namespace theme {

namespace {
double channel_linear(unsigned c) {
    double s = (double)(c & 0xFFu) / 255.0;
    return s <= 0.04045 ? s / 12.92 : std::pow((s + 0.055) / 1.055, 2.4);
}
double luminance_rgb(unsigned rgb) {
    double r = channel_linear((rgb >> 16) & 0xFFu);
    double g = channel_linear((rgb >> 8) & 0xFFu);
    double b = channel_linear(rgb & 0xFFu);
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
}  // namespace

double contrast_ratio_rgb(unsigned rgb_fg, unsigned rgb_bg) {
    double a = luminance_rgb(rgb_fg), b = luminance_rgb(rgb_bg);
    double hi = std::max(a, b), lo = std::min(a, b);
    return (hi + 0.05) / (lo + 0.05);
}

double min_contrast_on_dark_backgrounds(unsigned rgb_fg) {
    double m = 100.0;
    for (unsigned bg : kDarkBackgrounds) m = std::min(m, contrast_ratio_rgb(rgb_fg, bg));
    return m;
}

}  // namespace theme
}  // namespace ct
