// http.cpp
#include "http.h"

#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>
#include <winhttp.h>

#include <algorithm>
#include <cstdio>
#include <vector>

#include "util.h"

namespace ct {

std::wstring normalize_root(const std::wstring& root, const std::wstring& def) {
    std::wstring r = root;
    // trim ASCII whitespace
    while (!r.empty() && (r.front() == L' ' || r.front() == L'\t' || r.front() == L'\r' || r.front() == L'\n'))
        r.erase(r.begin());
    while (!r.empty() && (r.back() == L' ' || r.back() == L'\t' || r.back() == L'\r' || r.back() == L'\n'))
        r.pop_back();
    if (r.empty()) r = def;
    std::wstring lower = lower_w(r);
    if (lower.rfind(L"http://", 0) != 0 && lower.rfind(L"https://", 0) != 0) r = L"http://" + r;
    if (r.empty() || r.back() != L'/') r += L'/';
    return r;
}

static std::string winhttp_error(const char* what, DWORD e) {
    char b[128];
    _snprintf_s(b, sizeof(b), _TRUNCATE, "%s failed (WinHTTP/Win32 error %lu)", what, (unsigned long)e);
    return std::string(b);
}

HttpResult http_get(const std::wstring& url, int timeout_ms) {
    HttpResult res;
    URL_COMPONENTS uc{};
    uc.dwStructSize = sizeof(uc);
    wchar_t host[256] = {0};
    wchar_t path[4096] = {0};
    wchar_t extra[4096] = {0};
    wchar_t scheme[32] = {0};
    uc.lpszHostName = host;
    uc.dwHostNameLength = _countof(host);
    uc.lpszUrlPath = path;
    uc.dwUrlPathLength = _countof(path);
    uc.lpszExtraInfo = extra;
    uc.dwExtraInfoLength = _countof(extra);
    uc.lpszScheme = scheme;
    uc.dwSchemeLength = _countof(scheme);
    if (!WinHttpCrackUrl(url.c_str(), (DWORD)url.size(), 0, &uc)) {
        res.error = winhttp_error("WinHttpCrackUrl", GetLastError());
        return res;
    }
    bool secure = uc.nScheme == INTERNET_SCHEME_HTTPS;
    if (uc.nScheme != INTERNET_SCHEME_HTTP && !secure) {
        res.error = "unsupported URL scheme (only http/https)";
        return res;
    }
    std::wstring full_path = path;
    full_path += extra;
    if (full_path.empty() || full_path[0] != L'/') full_path = L"/" + full_path;

    HINTERNET hs = WinHttpOpen(L"iris/1.0.1", WINHTTP_ACCESS_TYPE_NO_PROXY, WINHTTP_NO_PROXY_NAME,
                               WINHTTP_NO_PROXY_BYPASS, 0);
    if (!hs) {
        res.error = winhttp_error("WinHttpOpen", GetLastError());
        return res;
    }
    int to = timeout_ms > 0 ? timeout_ms : 15000;
    WinHttpSetTimeouts(hs, to, to, to, to);
    HINTERNET hc = WinHttpConnect(hs, host, uc.nPort, 0);
    if (!hc) {
        res.error = winhttp_error("WinHttpConnect", GetLastError());
        WinHttpCloseHandle(hs);
        return res;
    }
    HINTERNET hr = WinHttpOpenRequest(hc, L"GET", full_path.c_str(), nullptr, WINHTTP_NO_REFERER,
                                      WINHTTP_DEFAULT_ACCEPT_TYPES, secure ? WINHTTP_FLAG_SECURE : 0);
    if (!hr) {
        res.error = winhttp_error("WinHttpOpenRequest", GetLastError());
        WinHttpCloseHandle(hc);
        WinHttpCloseHandle(hs);
        return res;
    }
    const wchar_t* accept = L"Accept: */*\r\n";
    BOOL ok = WinHttpAddRequestHeaders(hr, accept, (DWORD)-1L, WINHTTP_ADDREQ_FLAG_ADD | WINHTTP_ADDREQ_FLAG_REPLACE);
    if (ok) ok = WinHttpSendRequest(hr, WINHTTP_NO_ADDITIONAL_HEADERS, 0, WINHTTP_NO_REQUEST_DATA, 0, 0, 0);
    if (ok) ok = WinHttpReceiveResponse(hr, nullptr);
    if (!ok) {
        res.error = winhttp_error("HTTP request", GetLastError());
        WinHttpCloseHandle(hr);
        WinHttpCloseHandle(hc);
        WinHttpCloseHandle(hs);
        return res;
    }
    DWORD status = 0;
    DWORD slen = sizeof(status);
    if (!WinHttpQueryHeaders(hr, WINHTTP_QUERY_STATUS_CODE | WINHTTP_QUERY_FLAG_NUMBER, WINHTTP_HEADER_NAME_BY_INDEX,
                             &status, &slen, WINHTTP_NO_HEADER_INDEX)) {
        res.error = winhttp_error("WinHttpQueryHeaders", GetLastError());
        WinHttpCloseHandle(hr);
        WinHttpCloseHandle(hc);
        WinHttpCloseHandle(hs);
        return res;
    }
    res.status = status;
    const size_t kMaxBody = 256u * 1024 * 1024;
    std::vector<char> buf(64 * 1024);
    for (;;) {
        DWORD avail = 0;
        if (!WinHttpQueryDataAvailable(hr, &avail)) {
            res.error = winhttp_error("WinHttpQueryDataAvailable", GetLastError());
            res.body.clear();
            WinHttpCloseHandle(hr);
            WinHttpCloseHandle(hc);
            WinHttpCloseHandle(hs);
            return res;
        }
        if (avail == 0) break;
        bool eof = false;
        while (avail > 0) {
            DWORD want = std::min<DWORD>(avail, (DWORD)buf.size());
            DWORD got = 0;
            if (!WinHttpReadData(hr, buf.data(), want, &got)) {
                res.error = winhttp_error("WinHttpReadData", GetLastError());
                res.body.clear();
                WinHttpCloseHandle(hr);
                WinHttpCloseHandle(hc);
                WinHttpCloseHandle(hs);
                return res;
            }
            if (got == 0) {
                eof = true;
                break;
            }
            if (res.body.size() + got > kMaxBody) {
                res.error = "HTTP response body too large";
                res.body.clear();
                WinHttpCloseHandle(hr);
                WinHttpCloseHandle(hc);
                WinHttpCloseHandle(hs);
                return res;
            }
            res.body.append(buf.data(), got);
            avail -= got;
        }
        if (eof) break;
    }
    WinHttpCloseHandle(hr);
    WinHttpCloseHandle(hc);
    WinHttpCloseHandle(hs);
    if (status >= 200 && status < 300) {
        res.ok = true;
    } else {
        char b[96];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "HTTP %lu", (unsigned long)status);
        res.error = b;
    }
    return res;
}

HttpResult http_get_retry(const std::wstring& url, int timeout_ms, int retries, double retry_delay_s, bool retry_404,
                          int* attempts_out) {
    int max_attempts = retries < 1 ? 1 : retries;
    HttpResult last;
    int attempts = 0;
    for (int attempt = 1; attempt <= max_attempts; ++attempt) {
        attempts = attempt;
        HttpResult r = http_get(url, timeout_ms);
        if (r.ok) {
            if (attempts_out) *attempts_out = attempts;
            return r;
        }
        last = std::move(r);
        if (last.status == 404 && !retry_404) break;
        if (attempt < max_attempts) {
            double delay = retry_delay_s < 0 ? 0 : retry_delay_s;
            for (int k = 1; k < attempt; ++k) delay *= 2.0;
            if (delay > 30.0) delay = 30.0;
            Sleep((DWORD)(delay * 1000.0));
        }
    }
    if (attempts_out) *attempts_out = attempts;
    return last;
}

}  // namespace ct
