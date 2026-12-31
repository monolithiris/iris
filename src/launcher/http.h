// http.h -- WinHTTP GET with retry (read-only, GET only).
#pragma once
#include <string>

namespace ct {

struct HttpResult {
    bool ok = false;
    unsigned long status = 0;  // HTTP status, 0 on network error
    std::string body;
    std::string error;
};

std::wstring normalize_root(const std::wstring& root, const std::wstring& def);
HttpResult http_get(const std::wstring& url, int timeout_ms);
HttpResult http_get_retry(const std::wstring& url, int timeout_ms, int retries, double retry_delay_s,
                          bool retry_404 = false, int* attempts_out = nullptr);

}  // namespace ct
