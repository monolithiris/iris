// selftest.h -- offline selftest (embedded vectors + ReplayArchive fixture + in-process loopback HTTP).
#pragma once
#include <string>

namespace ct {

int run_selftest(const std::wstring& fixture_dir);

}  // namespace ct
