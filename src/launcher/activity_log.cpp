// activity_log.cpp -- ActivityLog ring buffer.
#include "activity_log.h"

#include <algorithm>

#include "util.h"

namespace ct {

const char* activity_severity_name(ActivitySeverity sev) {
    switch (sev) {
        case ActivitySeverity::Success: return "success";
        case ActivitySeverity::Warning: return "warning";
        case ActivitySeverity::Error: return "error";
        case ActivitySeverity::Info:
        default: return "info";
    }
}

bool activity_severity_from_name(const std::string& s, ActivitySeverity& out) {
    std::string l = lower_s(s);
    if (l == "info") {
        out = ActivitySeverity::Info;
    } else if (l == "success" || l == "ok") {
        out = ActivitySeverity::Success;
    } else if (l == "warning" || l == "warn") {
        out = ActivitySeverity::Warning;
    } else if (l == "error" || l == "err") {
        out = ActivitySeverity::Error;
    } else {
        return false;
    }
    return true;
}

ActivityLog::ActivityLog(size_t capacity) : capacity_(capacity == 0 ? 1 : capacity) {}

uint64_t ActivityLog::add(ActivitySeverity severity, const std::string& operation, const std::wstring& message,
                          const std::wstring& detail) {
    ActivityEntry e;
    e.unix_time = now_unix();
    e.time_utc = iso_from_unix((int64_t)e.unix_time);
    e.severity = severity;
    e.operation = operation;
    e.message = message;
    e.detail = detail;
    std::lock_guard<std::mutex> lk(mu_);
    e.seq = next_seq_++;
    entries_.push_back(std::move(e));
    while (entries_.size() > capacity_) entries_.pop_front();
    return entries_.back().seq;
}

size_t ActivityLog::size() const {
    std::lock_guard<std::mutex> lk(mu_);
    return entries_.size();
}

size_t ActivityLog::capacity() const { return capacity_; }

bool ActivityLog::empty() const {
    std::lock_guard<std::mutex> lk(mu_);
    return entries_.empty();
}

void ActivityLog::clear() {
    std::lock_guard<std::mutex> lk(mu_);
    entries_.clear();
}

uint64_t ActivityLog::next_seq() const {
    std::lock_guard<std::mutex> lk(mu_);
    return next_seq_;
}

std::vector<ActivityEntry> ActivityLog::entries() const {
    std::lock_guard<std::mutex> lk(mu_);
    return std::vector<ActivityEntry>(entries_.begin(), entries_.end());
}

std::vector<ActivityEntry> ActivityLog::latest(size_t n) const {
    std::lock_guard<std::mutex> lk(mu_);
    std::vector<ActivityEntry> out;
    if (n == 0 || entries_.empty()) return out;
    size_t take = std::min(n, entries_.size());
    out.assign(entries_.end() - (std::ptrdiff_t)take, entries_.end());
    return out;
}

std::vector<ActivityEntry> ActivityLog::find_by_operation(const std::string& operation) const {
    std::lock_guard<std::mutex> lk(mu_);
    std::vector<ActivityEntry> out;
    for (const auto& e : entries_)
        if (e.operation == operation) out.push_back(e);
    return out;
}

bool ActivityLog::last_of_severity(ActivitySeverity severity, ActivityEntry& out) const {
    std::lock_guard<std::mutex> lk(mu_);
    for (auto it = entries_.rbegin(); it != entries_.rend(); ++it) {
        if (it->severity == severity) {
            out = *it;
            return true;
        }
    }
    return false;
}

bool ActivityLog::last_of_operation(const std::string& operation, ActivityEntry& out) const {
    std::lock_guard<std::mutex> lk(mu_);
    for (auto it = entries_.rbegin(); it != entries_.rend(); ++it) {
        if (it->operation == operation) {
            out = *it;
            return true;
        }
    }
    return false;
}

}  // namespace ct
