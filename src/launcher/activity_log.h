// activity_log.h -- bounded in-memory activity/notification log for the launcher.
//
// Ring buffer of timestamped severity/message/detail/operation entries used by
// status-producing operations (config, sync, export, delete, harvest, jobs...).
// Intended as the data source for the v1.5 activity drawer; it never changes
// the existing status strings or UI painting by itself.
#pragma once

#include <cstddef>
#include <cstdint>
#include <deque>
#include <mutex>
#include <string>
#include <vector>

namespace ct {

enum class ActivitySeverity {
    Info = 0,
    Success = 1,
    Warning = 2,
    Error = 3,
};

const char* activity_severity_name(ActivitySeverity sev);
bool activity_severity_from_name(const std::string& s, ActivitySeverity& out);

struct ActivityEntry {
    uint64_t seq = 0;
    uint64_t unix_time = 0;
    std::string time_utc;  // ISO-8601 UTC "YYYY-MM-DDTHH:MM:SSZ"
    ActivitySeverity severity = ActivitySeverity::Info;
    std::string operation;  // "config", "sync", "export", "delete", "add-demo", ...
    std::wstring message;
    std::wstring detail;
};

class ActivityLog {
  public:
    explicit ActivityLog(size_t capacity = 200);
    uint64_t add(ActivitySeverity severity, const std::string& operation, const std::wstring& message,
                 const std::wstring& detail = L"");
    size_t size() const;
    size_t capacity() const;
    bool empty() const;
    void clear();
    uint64_t next_seq() const;

    std::vector<ActivityEntry> entries() const;  // oldest -> newest
    std::vector<ActivityEntry> latest(size_t n) const;
    std::vector<ActivityEntry> find_by_operation(const std::string& operation) const;
    bool last_of_severity(ActivitySeverity severity, ActivityEntry& out) const;
    bool last_of_operation(const std::string& operation, ActivityEntry& out) const;

  private:
    size_t capacity_ = 200;
    mutable std::mutex mu_;
    std::deque<ActivityEntry> entries_;
    uint64_t next_seq_ = 1;
};

}  // namespace ct
