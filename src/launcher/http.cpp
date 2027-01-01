// http.cpp -- async WinHTTP GET (GET only, no proxy, no cookies/auth) with cancel + deadline.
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

namespace {

std::string winhttp_error(const char* what, DWORD e) {
    char b[160];
    _snprintf_s(b, sizeof(b), _TRUNCATE, "%s failed (WinHTTP/Win32 error %lu)", what, (unsigned long)e);
    return std::string(b);
}

std::string winhttp_status_error(DWORD e) {
    switch (e) {
        case ERROR_WINHTTP_TIMEOUT: return "HTTP timeout";
        case ERROR_WINHTTP_NAME_NOT_RESOLVED: return "host not resolved";
        case ERROR_WINHTTP_CANNOT_CONNECT: return "cannot connect";
        case ERROR_WINHTTP_CONNECTION_ERROR: return "connection aborted";
        case ERROR_WINHTTP_INVALID_SERVER_RESPONSE: return "invalid server response";
        case ERROR_WINHTTP_SECURE_FAILURE: return "TLS failure";
        case ERROR_WINHTTP_INVALID_URL: return "invalid URL";
        case ERROR_WINHTTP_UNRECOGNIZED_SCHEME: return "unsupported URL scheme";
        default: {
            char b[96];
            _snprintf_s(b, sizeof(b), _TRUNCATE, "HTTP request failed (WinHTTP error %lu)", (unsigned long)e);
            return std::string(b);
        }
    }
}

struct AsyncGet {
    HANDLE done = nullptr;
    HINTERNET hs = nullptr, hc = nullptr, hr = nullptr;
    std::atomic<bool> aborted{false};
    std::string body;
    std::vector<char> read_buf;
    DWORD status = 0;
    bool headers_done = false;
    bool completed = false;
    bool failed = false;
    DWORD fail_code = 0;
    ULONGLONG last_activity = 0;
};

// Appends at most `kMaxBody` bytes; returns false if the limit would be exceeded.
bool append_body(AsyncGet* c, const char* p, size_t n) {
    const size_t kMaxBody = 256u * 1024 * 1024;
    if (c->body.size() + n > kMaxBody) {
        c->failed = true;
        c->fail_code = ERROR_NOT_ENOUGH_MEMORY;
        return false;
    }
    c->body.append(p, n);
    return true;
}

void CALLBACK async_cb(HINTERNET, DWORD_PTR ctx_ptr, DWORD status, LPVOID info, DWORD info_len) {
    AsyncGet* c = (AsyncGet*)ctx_ptr;
    if (!c || c->aborted.load()) return;
    switch (status) {
        case WINHTTP_CALLBACK_STATUS_SENDREQUEST_COMPLETE:
            c->last_activity = GetTickCount64();
            if (!WinHttpReceiveResponse(c->hr, nullptr)) {
                c->failed = true;
                c->fail_code = GetLastError();
                SetEvent(c->done);
            }
            break;
        case WINHTTP_CALLBACK_STATUS_HEADERS_AVAILABLE: {
            c->last_activity = GetTickCount64();
            DWORD st = 0, slen = sizeof(st);
            if (!WinHttpQueryHeaders(c->hr, WINHTTP_QUERY_STATUS_CODE | WINHTTP_QUERY_FLAG_NUMBER,
                                     WINHTTP_HEADER_NAME_BY_INDEX, &st, &slen, WINHTTP_NO_HEADER_INDEX)) {
                c->failed = true;
                c->fail_code = GetLastError();
                SetEvent(c->done);
                break;
            }
            c->status = st;
            c->headers_done = true;
            if (st < 200 || st >= 300) {
                c->completed = true;
                SetEvent(c->done);
                break;
            }
            if (!WinHttpQueryDataAvailable(c->hr, nullptr)) {
                c->failed = true;
                c->fail_code = GetLastError();
                SetEvent(c->done);
            }
            break;
        }
        case WINHTTP_CALLBACK_STATUS_DATA_AVAILABLE: {
            c->last_activity = GetTickCount64();
            DWORD avail = info && info_len >= sizeof(DWORD) ? *(const DWORD*)info : 0;
            if (avail == 0) {
                c->completed = true;
                SetEvent(c->done);
                break;
            }
            if (avail > 16u * 1024 * 1024) avail = 16u * 1024 * 1024;
            c->read_buf.resize(avail);
            if (!WinHttpReadData(c->hr, c->read_buf.data(), avail, nullptr)) {
                c->failed = true;
                c->fail_code = GetLastError();
                SetEvent(c->done);
            }
            break;
        }
        case WINHTTP_CALLBACK_STATUS_READ_COMPLETE: {
            c->last_activity = GetTickCount64();
            if (info_len == 0) {
                c->completed = true;
                SetEvent(c->done);
                break;
            }
            const char* p = info ? (const char*)info : c->read_buf.data();
            if (!append_body(c, p, info_len)) {
                SetEvent(c->done);
                break;
            }
            if (!WinHttpQueryDataAvailable(c->hr, nullptr)) {
                c->failed = true;
                c->fail_code = GetLastError();
                SetEvent(c->done);
            }
            break;
        }
        case WINHTTP_CALLBACK_STATUS_REQUEST_ERROR: {
            c->last_activity = GetTickCount64();
            DWORD code = ERROR_WINHTTP_CONNECTION_ERROR;
            if (info && info_len >= sizeof(WINHTTP_ASYNC_RESULT)) {
                const WINHTTP_ASYNC_RESULT* ar = (const WINHTTP_ASYNC_RESULT*)info;
                code = ar->dwError;
            }
            c->failed = true;
            c->fail_code = code;
            SetEvent(c->done);
            break;
        }
        default:
            break;
    }
}

void close_async(AsyncGet& c) {
    c.aborted.store(true);
    if (c.hr) {
        WinHttpCloseHandle(c.hr);
        c.hr = nullptr;
    }
    if (c.hc) {
        WinHttpCloseHandle(c.hc);
        c.hc = nullptr;
    }
    if (c.hs) {
        WinHttpCloseHandle(c.hs);
        c.hs = nullptr;
    }
}

}  // namespace

HttpResult http_get_ex(const std::wstring& url, const HttpGetOptions& opt) {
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

    AsyncGet c;
    c.done = CreateEventW(nullptr, TRUE, FALSE, nullptr);
    if (!c.done) {
        res.error = winhttp_error("CreateEvent", GetLastError());
        return res;
    }
    c.hs = WinHttpOpen(L"iris/1.1.0", WINHTTP_ACCESS_TYPE_NO_PROXY, WINHTTP_NO_PROXY_NAME,
                       WINHTTP_NO_PROXY_BYPASS, WINHTTP_FLAG_ASYNC);
    if (!c.hs) {
        res.error = winhttp_error("WinHttpOpen", GetLastError());
        CloseHandle(c.done);
        return res;
    }
    const int idle_ms = opt.timeout_ms > 0 ? opt.timeout_ms : 15000;
    WinHttpSetTimeouts(c.hs, idle_ms, idle_ms, idle_ms, idle_ms);
    c.hc = WinHttpConnect(c.hs, host, uc.nPort, 0);
    if (!c.hc) {
        res.error = winhttp_error("WinHttpConnect", GetLastError());
        close_async(c);
        CloseHandle(c.done);
        return res;
    }
    c.hr = WinHttpOpenRequest(c.hc, L"GET", full_path.c_str(), nullptr, WINHTTP_NO_REFERER,
                              WINHTTP_DEFAULT_ACCEPT_TYPES, secure ? WINHTTP_FLAG_SECURE : 0);
    if (!c.hr) {
        res.error = winhttp_error("WinHttpOpenRequest", GetLastError());
        close_async(c);
        CloseHandle(c.done);
        return res;
    }
    DWORD_PTR ctx = (DWORD_PTR)&c;
    DWORD cb_flags = WINHTTP_CALLBACK_FLAG_SENDREQUEST_COMPLETE | WINHTTP_CALLBACK_FLAG_HEADERS_AVAILABLE |
                     WINHTTP_CALLBACK_FLAG_DATA_AVAILABLE | WINHTTP_CALLBACK_FLAG_READ_COMPLETE |
                     WINHTTP_CALLBACK_FLAG_REQUEST_ERROR;
    if (WinHttpSetStatusCallback(c.hr, async_cb, cb_flags, 0) == WINHTTP_INVALID_STATUS_CALLBACK) {
        res.error = winhttp_error("WinHttpSetStatusCallback", GetLastError());
        close_async(c);
        CloseHandle(c.done);
        return res;
    }
    const wchar_t* accept = L"Accept: */*\r\n";
    WinHttpAddRequestHeaders(c.hr, accept, (DWORD)-1L, WINHTTP_ADDREQ_FLAG_ADD | WINHTTP_ADDREQ_FLAG_REPLACE);
    c.last_activity = GetTickCount64();
    ULONGLONG start = c.last_activity;
    BOOL sent = WinHttpSendRequest(c.hr, WINHTTP_NO_ADDITIONAL_HEADERS, 0, WINHTTP_NO_REQUEST_DATA, 0, 0, ctx);
    std::string abort_error;
    if (!sent) {
        abort_error = winhttp_status_error(GetLastError());
    } else {
        for (;;) {
            if (opt.cancel && opt.cancel->load()) {
                abort_error = "cancelled";
                break;
            }
            ULONGLONG now = GetTickCount64();
            if (opt.hard_deadline_tick && now >= opt.hard_deadline_tick) {
                abort_error = "deadline exceeded";
                break;
            }
            ULONGLONG idle_deadline = (c.last_activity ? c.last_activity : start) + (ULONGLONG)idle_ms;
            ULONGLONG wait_until = idle_deadline;
            if (opt.hard_deadline_tick && opt.hard_deadline_tick < wait_until) wait_until = opt.hard_deadline_tick;
            ULONGLONG wait = wait_until > now ? wait_until - now : 0;
            if (wait > 100) wait = 100;
            DWORD w = WaitForSingleObject(c.done, (DWORD)wait);
            if (w == WAIT_OBJECT_0) break;
            now = GetTickCount64();
            if (now - (c.last_activity ? c.last_activity : start) >= (ULONGLONG)idle_ms) {
                abort_error = "HTTP timeout";
                break;
            }
            if (opt.hard_deadline_tick && now >= opt.hard_deadline_tick) {
                abort_error = "deadline exceeded";
                break;
            }
        }
    }
    res.status = c.status;
    if (!abort_error.empty()) {
        res.error = abort_error;
        res.body.clear();
        close_async(c);
        CloseHandle(c.done);
        return res;
    }
    if (c.failed) {
        res.error = winhttp_status_error(c.fail_code);
        res.body.clear();
        close_async(c);
        CloseHandle(c.done);
        return res;
    }
    if (!c.completed) {
        res.error = "HTTP request incomplete";
        res.body.clear();
        close_async(c);
        CloseHandle(c.done);
        return res;
    }
    res.body = std::move(c.body);
    close_async(c);
    CloseHandle(c.done);
    if (c.status >= 200 && c.status < 300) {
        res.ok = true;
    } else {
        char b[96];
        _snprintf_s(b, sizeof(b), _TRUNCATE, "HTTP %lu", (unsigned long)c.status);
        res.error = b;
        res.body.clear();
    }
    return res;
}

HttpResult http_get(const std::wstring& url, int timeout_ms) {
    HttpGetOptions opt;
    opt.timeout_ms = timeout_ms > 0 ? timeout_ms : 15000;
    return http_get_ex(url, opt);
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
