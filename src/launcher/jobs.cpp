// jobs.cpp -- JobRunner implementation.
#include "jobs.h"

#include <algorithm>
#include <chrono>
#include <exception>

#include "util.h"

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

// ===========================================================================
// LauncherJobQueue
// ===========================================================================
LauncherJobContext::LauncherJobContext(LauncherJobQueue* queue, uint64_t job_id)
    : queue_(queue), job_id_(job_id) {}

bool LauncherJobContext::cancelled() const { return queue_ ? queue_->cancel_flag_load() : false; }

void LauncherJobContext::set_progress(const std::wstring& text) {
    if (!queue_) return;
    JobProgressInfo p;
    p.text = text;
    p.determinate = false;
    queue_->set_progress_for(job_id_, p);
}

void LauncherJobContext::set_progress(const std::wstring& text, int current, int total) {
    if (!queue_) return;
    JobProgressInfo p;
    p.text = text;
    p.determinate = total > 0;
    p.current = current;
    p.total = total;
    queue_->set_progress_for(job_id_, p);
}

void LauncherJobContext::set_summary(const std::wstring& s) {
    if (queue_) queue_->set_summary_for(job_id_, s);
}

void LauncherJobContext::set_payload(std::shared_ptr<void> payload) {
    if (queue_) queue_->set_payload_for(job_id_, std::move(payload));
}

LauncherJobQueue::LauncherJobQueue() { thread_ = std::thread([this]() { worker_loop(); }); }

LauncherJobQueue::~LauncherJobQueue() { shutdown(); }

void LauncherJobQueue::shutdown() {
    {
        std::lock_guard<std::mutex> lk(mu_);
        if (stopping_) {
            // still join below
        }
        stopping_ = true;
        cancel_.store(true);
        queue_.clear();
    }
    cv_.notify_all();
    if (thread_.joinable()) thread_.join();
}

uint64_t LauncherJobQueue::submit(LauncherJobSpec spec) {
    std::lock_guard<std::mutex> lk(mu_);
    uint64_t id = next_id_++;
    spec.job_id = id;
    if (spec.label.empty()) spec.label = utf8_to_wide(spec.kind);
    queue_.push_back(std::move(spec));
    cv_.notify_one();
    return id;
}

bool LauncherJobQueue::busy() const {
    std::lock_guard<std::mutex> lk(mu_);
    return active_job_ || !queue_.empty();
}

size_t LauncherJobQueue::pending() const {
    std::lock_guard<std::mutex> lk(mu_);
    return queue_.size() + (active_job_ ? 1u : 0u);
}

std::wstring LauncherJobQueue::current_label() const {
    std::lock_guard<std::mutex> lk(mu_);
    return active_job_ ? progress_.text : std::wstring();
}

JobProgressInfo LauncherJobQueue::progress() const {
    std::lock_guard<std::mutex> lk(mu_);
    return progress_;
}

void LauncherJobQueue::request_cancel() { cancel_.store(true); }

void LauncherJobQueue::cancel_all() {
    cancel_.store(true);
    std::lock_guard<std::mutex> lk(mu_);
    queue_.clear();
}

void LauncherJobQueue::cancel_flag_store(bool v) { cancel_.store(v); }
bool LauncherJobQueue::cancel_flag_load() const { return cancel_.load(); }

void LauncherJobQueue::set_notify_callback(std::function<void()> cb) {
    std::lock_guard<std::mutex> lk(mu_);
    notify_ = std::move(cb);
}

void LauncherJobQueue::set_progress_for(uint64_t job_id, const JobProgressInfo& p) {
    std::function<void()> cb;
    {
        std::lock_guard<std::mutex> lk(mu_);
        if (job_id != active_id_) return;
        progress_ = p;
        cb = notify_;
    }
    if (cb) cb();
}

void LauncherJobQueue::set_summary_for(uint64_t job_id, const std::wstring& s) {
    std::lock_guard<std::mutex> lk(mu_);
    if (job_id == active_id_) summary_ = s;
}

void LauncherJobQueue::set_payload_for(uint64_t job_id, std::shared_ptr<void> payload) {
    std::lock_guard<std::mutex> lk(mu_);
    if (job_id == active_id_) payload_ = std::move(payload);
}

std::vector<LauncherJobResult> LauncherJobQueue::drain_completions() {
    std::lock_guard<std::mutex> lk(mu_);
    std::vector<LauncherJobResult> out;
    out.swap(completions_);
    return out;
}

uint64_t LauncherJobQueue::last_result_job_id() const {
    std::lock_guard<std::mutex> lk(mu_);
    return have_last_ ? last_result_.job_id : 0;
}

bool LauncherJobQueue::has_retryable_failure() const {
    std::lock_guard<std::mutex> lk(mu_);
    return have_retry_;
}

bool LauncherJobQueue::retry_last_failed(uint64_t* new_job_id) {
    LauncherJobSpec spec;
    {
        std::lock_guard<std::mutex> lk(mu_);
        if (!have_retry_ || !retry_spec_.retryable) return false;
        spec = retry_spec_;
        if (spec.run_item) {
            std::vector<LauncherJobItem> failed;
            for (const auto& it : retry_result_.items) {
                if (it.ok || it.skipped) continue;
                LauncherJobItem item;
                item.id = it.id;
                item.label = it.label;
                failed.push_back(std::move(item));
            }
            if (failed.empty()) return false;
            spec.items = std::move(failed);
        } else if (retry_result_.ok) {
            return false;
        }
        // A retry is itself a user-initiated attempt: its outcome replaces the
        // pending retry state (success clears it, failure stores the new subset).
        spec.keep_retry_state = false;
    }
    uint64_t id = submit(std::move(spec));
    if (new_job_id) *new_job_id = id;
    return true;
}

void LauncherJobQueue::wait_idle() {
    std::unique_lock<std::mutex> lk(mu_);
    idle_cv_.wait(lk, [&]() { return !active_job_ && queue_.empty(); });
}

void LauncherJobQueue::worker_loop() {
    for (;;) {
        LauncherJobSpec spec;
        uint64_t id = 0;
        {
            std::unique_lock<std::mutex> lk(mu_);
            cv_.wait(lk, [&]() { return stopping_ || !queue_.empty(); });
            if (stopping_ && queue_.empty()) return;
            spec = std::move(queue_.front());
            queue_.pop_front();
            id = spec.job_id;
            active_id_ = id;
            active_job_ = true;
            cancel_.store(false);
            progress_ = JobProgressInfo{};
            progress_.text = spec.label;
            summary_.clear();
            payload_ = spec.payload;
        }
        LauncherJobContext ctx(this, id);
        LauncherJobResult res;
        res.job_id = id;
        res.kind = spec.kind;
        res.label = spec.label;
        bool cancelled = false;
        bool any_fail = false;
        try {
            if (spec.run_item) {
                int total = (int)spec.items.size();
                ctx.set_progress(spec.label, 0, total);
                for (size_t i = 0; i < spec.items.size(); ++i) {
                    const LauncherJobItem& item = spec.items[i];
                    JobItemOutcome out;
                    out.id = item.id;
                    out.label = item.label;
                    if (cancel_.load()) {
                        out.ok = false;
                        out.cancelled = true;
                        out.message = L"Cancelled";
                        cancelled = true;
                        res.items.push_back(std::move(out));
                        continue;
                    }
                    ctx.set_progress(spec.label, (int)i, total);
                    try {
                        out = spec.run_item(ctx, item);
                    } catch (const std::exception& e) {
                        out.id = item.id;
                        out.label = item.label;
                        out.ok = false;
                        out.message = utf8_to_wide(e.what());
                    } catch (...) {
                        out.id = item.id;
                        out.label = item.label;
                        out.ok = false;
                        out.message = L"Unknown job error";
                    }
                    if (out.id.empty()) out.id = item.id;
                    if (out.label.empty()) out.label = item.label;
                    if (!out.ok && !out.skipped) any_fail = true;
                    if (out.cancelled) cancelled = true;
                    res.items.push_back(std::move(out));
                    ctx.set_progress(spec.label, (int)i + 1, total);
                }
                if (cancel_.load()) cancelled = true;
                res.ok = !any_fail && !cancelled;
                res.cancelled = cancelled;
            } else if (spec.task) {
                ctx.set_progress(spec.label);
                try {
                    spec.task(ctx);
                } catch (const std::exception& e) {
                    res.ok = false;
                    res.error = e.what();
                } catch (...) {
                    res.ok = false;
                    res.error = "Unknown job error";
                }
                cancelled = cancel_.load();
                if (cancelled) {
                    res.cancelled = true;
                    res.ok = false;
                }
            }
        } catch (const std::exception& e) {
            res.ok = false;
            res.error = e.what();
        } catch (...) {
            res.ok = false;
            res.error = "Unknown job error";
        }
        std::function<void()> cb;
        {
            std::lock_guard<std::mutex> lk(mu_);
            res.summary = summary_;
            res.payload = payload_;
            last_spec_ = spec;
            last_result_ = res;
            have_last_ = true;
            // Pending retry tracking: a user-initiated job replaces prior retry
            // state; automatic follow-ups (keep_retry_state) preserve an existing
            // pending failure and only record their own failure when none exists.
            if (!spec.keep_retry_state) {
                have_retry_ = false;
                retry_spec_ = LauncherJobSpec{};
                retry_result_ = LauncherJobResult{};
            }
            bool res_failed = false;
            if (spec.retryable) {
                if (spec.run_item) {
                    for (const auto& it : res.items) {
                        if (!it.ok && !it.skipped) {
                            res_failed = true;
                            break;
                        }
                    }
                } else {
                    res_failed = !res.ok;
                }
            }
            if (res_failed && (!spec.keep_retry_state || !have_retry_)) {
                retry_spec_ = spec;
                retry_result_ = res;
                have_retry_ = true;
            }
            completions_.push_back(res);
            active_job_ = false;
            active_id_ = 0;
            progress_ = JobProgressInfo{};
            cancel_.store(false);
            idle_cv_.notify_all();
            cb = notify_;
        }
        if (cb) cb();
    }
}

}  // namespace ct
