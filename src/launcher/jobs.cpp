// jobs.cpp -- JobRunner implementation.
#include "jobs.h"

#include <chrono>
#include <exception>

namespace ct {

const char* job_kind_name(JobKind kind) {
    switch (kind) {
        case JobKind::ControllerScan: return "controller-scan";
        case JobKind::Capture: return "capture";
        case JobKind::Prep: return "play-prep";
        case JobKind::LocalHarvest: return "local-harvest";
        case JobKind::LiveScan: return "live-scan";
        case JobKind::StrictHarvest: return "strict-harvest";
        case JobKind::CheckLive: return "check-live";
        case JobKind::AddDemo: return "add-demo";
        default: return "none";
    }
}

JobContext::JobContext(JobRunner* runner, uint64_t job_id, JobKind kind)
    : runner_(runner), job_id_(job_id), kind_(kind) {}

bool JobContext::cancelled() const { return runner_ ? runner_->cancel_requested() : false; }

void JobContext::report_progress(const std::wstring& text) {
    if (runner_) runner_->set_progress(text);
}

void JobContext::add_item(const JobItemOutcome& item) {
    if (runner_) runner_->push_item(job_id_, item);
}

void JobContext::add_item(const std::string& id, const std::wstring& label, bool ok, const std::wstring& message,
                          bool skipped) {
    JobItemOutcome it;
    it.id = id;
    it.label = label;
    it.ok = ok;
    it.skipped = skipped;
    it.message = message;
    add_item(it);
}

void JobContext::set_summary(const std::wstring& s) {
    if (runner_) runner_->set_summary_for(job_id_, s);
}

JobRunner::JobRunner(bool hold_busy_until_ack) : hold_busy_(hold_busy_until_ack) {}

JobRunner::~JobRunner() {
    request_cancel();
    if (thread_.joinable()) thread_.join();
}

bool JobRunner::submit(JobKind kind, Task task) {
    if (!task) return false;
    if (busy_.exchange(true)) return false;
    if (thread_.joinable()) thread_.join();
    uint64_t job_id = 0;
    {
        std::lock_guard<std::mutex> lk(mu_);
        job_id = next_job_id_++;
        active_job_id_ = job_id;
        progress_.clear();
        progress_seq_ = 0;
        summary_.clear();
        items_.clear();
        task_done_ = false;
    }
    cancel_.store(false);
    kind_.store((int)kind);
    JobContext ctx(this, job_id, kind);
    thread_ = std::thread([this, job_id, kind, task = std::move(task), ctx]() mutable {
        bool ok = true;
        std::string err;
        try {
            task(ctx);
        } catch (const std::exception& e) {
            ok = false;
            err = e.what();
        } catch (...) {
            ok = false;
            err = "unknown exception";
        }
        bool cancelled = cancel_.load();
        finish_job(job_id, kind, ok, cancelled, err);
    });
    return true;
}

void JobRunner::push_item(uint64_t job_id, const JobItemOutcome& item) {
    std::lock_guard<std::mutex> lk(mu_);
    if (job_id != active_job_id_) return;
    items_.push_back(item);
}

void JobRunner::set_summary_for(uint64_t job_id, const std::wstring& s) {
    std::lock_guard<std::mutex> lk(mu_);
    if (job_id != active_job_id_) return;
    summary_ = s;
}

void JobRunner::finish_job(uint64_t job_id, JobKind kind, bool ok, bool cancelled, const std::string& error) {
    bool release_busy = false;
    {
        std::lock_guard<std::mutex> lk(mu_);
        JobCompletionNotice n;
        n.job_id = job_id;
        n.kind = kind;
        n.ok = ok;
        n.cancelled = cancelled;
        n.error = error;
        n.summary = summary_;
        n.items = items_;
        n.progress_seq = progress_seq_;
        notices_.push_back(std::move(n));
        summary_.clear();
        items_.clear();
        task_done_ = true;
        release_busy = !hold_busy_;
    }
    if (release_busy) busy_.store(false);
}

void JobRunner::set_progress(const std::wstring& s) {
    std::lock_guard<std::mutex> lk(mu_);
    progress_ = s;
    ++progress_seq_;
}

std::wstring JobRunner::progress_text() const {
    std::lock_guard<std::mutex> lk(mu_);
    return progress_;
}

void JobRunner::clear_progress() {
    std::lock_guard<std::mutex> lk(mu_);
    progress_.clear();
}

uint64_t JobRunner::progress_seq() const {
    std::lock_guard<std::mutex> lk(mu_);
    return progress_seq_;
}

std::vector<JobCompletionNotice> JobRunner::drain_notifications() {
    std::lock_guard<std::mutex> lk(mu_);
    std::vector<JobCompletionNotice> out;
    out.swap(notices_);
    return out;
}

size_t JobRunner::pending_notifications() const {
    std::lock_guard<std::mutex> lk(mu_);
    return notices_.size();
}

void JobRunner::join() {
    if (thread_.joinable()) thread_.join();
}

void JobRunner::acknowledge() {
    busy_.store(false);
    std::lock_guard<std::mutex> lk(mu_);
    progress_.clear();
    active_job_id_ = 0;
}

void JobRunner::wait_idle() {
    join();
    while (busy_.load()) std::this_thread::sleep_for(std::chrono::milliseconds(1));
    bool done = false;
    {
        std::lock_guard<std::mutex> lk(mu_);
        done = task_done_;
    }
    if (!done) std::this_thread::sleep_for(std::chrono::milliseconds(1));
}

}  // namespace ct
