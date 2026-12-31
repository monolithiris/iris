// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Runs every registered test, or those whose name contains the first argument. Exit code: the number of failed tests.
#include <winsock2.h>

#include <cstdio>
#include <cstring>

#include "harness.h"

int main(int argc, char** argv) {
    WSADATA wsa;
    if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) {
        std::printf("WSAStartup failed\n");
        return 1;
    }
    const char* filter = argc > 1 ? argv[1] : nullptr;
    int ran = 0, failed = 0;
    for (const tests::Case& test : tests::Registry()) {
        if (filter && !std::strstr(test.name, filter)) continue;
        int before = tests::Failures();
        std::printf("RUN  %s\n", test.name);
        std::fflush(stdout);
        test.run();
        ran++;
        if (tests::Failures() != before) {
            failed++;
            std::printf("FAIL %s\n", test.name);
        }
    }
    std::printf("dll tests: %d run, %d failed, %d checks\n", ran, failed, tests::Checks());
    return failed;
}
