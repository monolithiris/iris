// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// A small test harness for the DLL's native tests: TEST(name) { CHECK(...); }, run by main in main.cpp.
#pragma once

#include <cstdio>
#include <cstring>
#include <string>
#include <vector>

namespace tests {

struct Case {
    const char* name;
    void (*run)();
};

inline std::vector<Case>& Registry() {
    static std::vector<Case> cases;
    return cases;
}

struct Registrar {
    Registrar(const char* name, void (*run)()) { Registry().push_back({name, run}); }
};

inline int& Failures() {
    static int failures = 0;
    return failures;
}

inline int& Checks() {
    static int checks = 0;
    return checks;
}

inline void Report(const char* file, int line, const std::string& what) {
    Failures()++;
    std::printf("  FAIL %s:%d: %s\n", file, line, what.c_str());
}

}  // namespace tests

#define TEST(name)                                          \
    static void name();                                     \
    static tests::Registrar registrar_##name(#name, name);  \
    static void name()

#define CHECK(condition)                                                      \
    do {                                                                      \
        tests::Checks()++;                                                    \
        if (!(condition)) tests::Report(__FILE__, __LINE__, #condition);      \
    } while (0)

// For integers and enums: both sides are compared as long long.
#define CHECK_EQ(expected, actual)                                                                          \
    do {                                                                                                    \
        tests::Checks()++;                                                                                  \
        long long e_ = static_cast<long long>(expected);                                                    \
        long long a_ = static_cast<long long>(actual);                                                      \
        if (e_ != a_) {                                                                                     \
            tests::Report(__FILE__, __LINE__,                                                               \
                          std::string(#actual " is " + std::to_string(a_) + ", expected " + std::to_string(e_))); \
        }                                                                                                   \
    } while (0)
