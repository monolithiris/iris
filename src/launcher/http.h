// http.h -- WinHTTP GET with retry (read-only, GET only). Async WinHTTP engine so a
// request can be cancelled or bounded by an absolute deadline.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <atomic>
#include <string>

namespace ct {

struct HttpResult {
    bool ok = false;
    unsigned long status = 0;  // HTTP status, 0 on network error
    std::string body;
    std::string error;
};

struct HttpGetOptions {
    int timeout_ms = 10000;            // idle/connect/stall timeout
    ULONGLONG hard_deadline_tick = 0;  // absolute GetTickCount64 deadline (0 = none)
    const std::atomic<bool>* cancel = nullptr;
};

std::wstring normalize_root(const std::wstring& root, const std::wstring& def);
// Cancel-aware / deadline-aware GET.
HttpResult http_get_ex(const std::wstring& url, const HttpGetOptions& opt);
HttpResult http_get(const std::wstring& url, int timeout_ms);
HttpResult http_get_retry(const std::wstring& url, int timeout_ms, int retries, double retry_delay_s,
                          bool retry_404 = false, int* attempts_out = nullptr);

}  // namespace ct
