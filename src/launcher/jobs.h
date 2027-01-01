// jobs.h -- lightweight background job abstraction for the iris launcher.
//
// Owns the single worker thread slot (one active job at a time), cancellation
// flag, progress text/sequence, per-item outcomes and a completion-notification
// queue. Pure C++/Win32-free so it is unit-testable headlessly; the GUI routes
// its existing worker orchestration through JobRunner while keeping its own
// WorkerOutcome payload and WM_APP messages unchanged.
#pragma once

#include <atomic>
#include <cstdint>
#include <functional>
#include <mutex>
#include <string>
#include <thread>
#include <vector>

namespace ct {

enum class JobKind : int {
    None = 0,
    ControllerScan = 1,
    Capture = 2,
    Prep = 4,
    LocalHarvest = 5,
    LiveScan = 6,
    StrictHarvest = 7,
    CheckLive = 8,
    AddDemo = 9,
};

// Stable identifier for logs/activity entries (e.g. "add-demo").
const char* job_kind_name(JobKind kind);

struct JobItemOutcome {
    std::string id;        // stable key (source path, match id, ...)
    std::wstring label;    // user-visible item name
    bool ok = false;
    bool skipped = false;
    bool cancelled = false;
    std::wstring message;  // error / detail text
};

struct JobCompletionNotice {
    uint64_t job_id = 0;
    JobKind kind = JobKind::None;
    bool ok = true;
    bool cancelled = false;
    std::string error;     // task exception text (normally empty)
    std::wstring summary;  // optional task summary
    std::vector<JobItemOutcome> items;
    uint64_t progress_seq = 0;
};

class JobRunner;

// Per-job handle passed to the task function. All methods are thread-safe.
class JobContext {
  public:
    JobContext(JobRunner* runner, uint64_t job_id, JobKind kind);
    bool cancelled() const;
    void report_progress(const std::wstring& text);
    void add_item(const JobItemOutcome& item);
    void add_item(const std::string& id, const std::wstring& label, bool ok, const std::wstring& message = L"",
                  bool skipped = false);
    void set_summary(const std::wstring& s);

  private:
    JobRunner* runner_ = nullptr;
    uint64_t job_id_ = 0;
    JobKind kind_ = JobKind::None;
};

class JobRunner {
  public:
    // hold_busy_until_ack=false: busy() becomes false when the task returns
    // (generic/test usage). true: busy() stays true until acknowledge() is
    // called by the owner after it has consumed the completion on its UI
    // thread (preserves the launcher's WM_APP_WORKER_DONE handshake).
    explicit JobRunner(bool hold_busy_until_ack = false);
    ~JobRunner();
    JobRunner(const JobRunner&) = delete;
    JobRunner& operator=(const JobRunner&) = delete;

    using Task = std::function<void(JobContext&)>;

    // Starts a task if idle. Returns false (and does nothing) when busy.
    bool submit(JobKind kind, Task task);
    bool busy() const { return busy_.load(); }
    JobKind kind() const { return (JobKind)kind_.load(); }
    int kind_int() const { return kind_.load(); }
    bool hold_busy_until_ack() const { return hold_busy_; }

    void request_cancel() { cancel_.store(true); }
    void reset_cancel() { cancel_.store(false); }
    bool cancel_requested() const { return cancel_.load(); }
    std::atomic<bool>* cancel_flag() { return &cancel_; }

    // Progress (latest text + monotonically increasing sequence per report).
    void set_progress(const std::wstring& s);
    std::wstring progress_text() const;
    void clear_progress();
    uint64_t progress_seq() const;

    // Completion notification queue (drained by the owner / tests).
    std::vector<JobCompletionNotice> drain_notifications();
    size_t pending_notifications() const;

    // Joins the worker thread (does not change busy()).
    void join();
    // Clears the busy slot + progress after the owner handled completion.
    void acknowledge();
    // Joins and spins until busy() is false (non-hold mode / tests).
    void wait_idle();

  private:
    friend class JobContext;
    void push_item(uint64_t job_id, const JobItemOutcome& item);
    void set_summary_for(uint64_t job_id, const std::wstring& s);
    void finish_job(uint64_t job_id, JobKind kind, bool ok, bool cancelled, const std::string& error);

    bool hold_busy_ = false;
    std::thread thread_;
    std::atomic<bool> busy_{false};
    std::atomic<bool> cancel_{false};
    std::atomic<int> kind_{0};
    mutable std::mutex mu_;
    std::wstring progress_;
    uint64_t progress_seq_ = 0;
    std::wstring summary_;
    std::vector<JobItemOutcome> items_;
    std::vector<JobCompletionNotice> notices_;
    uint64_t next_job_id_ = 1;
    uint64_t active_job_id_ = 0;
    bool task_done_ = false;
};

}  // namespace ct
