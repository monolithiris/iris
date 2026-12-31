"""The machine is shared: read free memory, wait for room, and hold this process tree to a memory cap."""
import sys
import time

if sys.platform != "win32":
    def free_gb():
        with open("/proc/meminfo", encoding="ascii") as fh:
            for line in fh:
                if line.startswith("MemAvailable:"):
                    return int(line.split()[1]) / (1 << 20)
        return 0.0

    def cap_self(limit_gb):
        return False

else:
    import ctypes

    _k32 = ctypes.WinDLL("kernel32", use_last_error=True)
    _k32.CreateJobObjectW.restype = ctypes.c_void_p
    _k32.GetCurrentProcess.restype = ctypes.c_void_p
    _k32.SetInformationJobObject.argtypes = [ctypes.c_void_p, ctypes.c_int, ctypes.c_void_p, ctypes.c_uint32]
    _k32.AssignProcessToJobObject.argtypes = [ctypes.c_void_p, ctypes.c_void_p]

    _JOB_OBJECT_LIMIT_JOB_MEMORY = 0x200
    _JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE = 0x2000
    _EXTENDED_LIMIT_INFORMATION = 9

    class _MemoryStatus(ctypes.Structure):
        _fields_ = [
            ("dwLength", ctypes.c_uint32),
            ("dwMemoryLoad", ctypes.c_uint32),
            ("ullTotalPhys", ctypes.c_uint64),
            ("ullAvailPhys", ctypes.c_uint64),
            ("ullTotalPageFile", ctypes.c_uint64),
            ("ullAvailPageFile", ctypes.c_uint64),
            ("ullTotalVirtual", ctypes.c_uint64),
            ("ullAvailVirtual", ctypes.c_uint64),
            ("ullAvailExtendedVirtual", ctypes.c_uint64),
        ]

    class _BasicLimit(ctypes.Structure):
        _fields_ = [
            ("PerProcessUserTimeLimit", ctypes.c_int64),
            ("PerJobUserTimeLimit", ctypes.c_int64),
            ("LimitFlags", ctypes.c_uint32),
            ("MinimumWorkingSetSize", ctypes.c_size_t),
            ("MaximumWorkingSetSize", ctypes.c_size_t),
            ("ActiveProcessLimit", ctypes.c_uint32),
            ("Affinity", ctypes.c_size_t),
            ("PriorityClass", ctypes.c_uint32),
            ("SchedulingClass", ctypes.c_uint32),
        ]

    class _IoCounters(ctypes.Structure):
        _fields_ = [(n, ctypes.c_uint64) for n in ("Read", "Write", "Other", "ReadBytes", "WriteBytes", "OtherBytes")]

    class _ExtendedLimit(ctypes.Structure):
        _fields_ = [
            ("BasicLimitInformation", _BasicLimit),
            ("IoInfo", _IoCounters),
            ("ProcessMemoryLimit", ctypes.c_size_t),
            ("JobMemoryLimit", ctypes.c_size_t),
            ("PeakProcessMemoryUsed", ctypes.c_size_t),
            ("PeakJobMemoryUsed", ctypes.c_size_t),
        ]

    def free_gb():
        m = _MemoryStatus()
        m.dwLength = ctypes.sizeof(m)
        if not _k32.GlobalMemoryStatusEx(ctypes.byref(m)):
            raise ctypes.WinError(ctypes.get_last_error())
        return m.ullAvailPhys / (1 << 30)

    _job = None

    def cap_self(limit_gb):
        """Put this process, and everything it starts afterwards, in a job held to limit_gb of committed memory.

        The job is closed, and every process in it ended, when this process exits.
        """
        global _job
        job = _k32.CreateJobObjectW(None, None)
        if not job:
            print("memory cap not set: %s" % ctypes.WinError(ctypes.get_last_error()), file=sys.stderr)
            return False
        info = _ExtendedLimit()
        info.BasicLimitInformation.LimitFlags = _JOB_OBJECT_LIMIT_JOB_MEMORY | _JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
        info.JobMemoryLimit = int(limit_gb * (1 << 30))
        ok = _k32.SetInformationJobObject(job, _EXTENDED_LIMIT_INFORMATION, ctypes.byref(info), ctypes.sizeof(info))
        ok = ok and _k32.AssignProcessToJobObject(job, _k32.GetCurrentProcess())
        if not ok:
            print("memory cap not set: %s" % ctypes.WinError(ctypes.get_last_error()), file=sys.stderr)
            return False
        _job = job
        return True


def wait_free(need_gb, label, patience_s=1800):
    """Block until need_gb of physical memory is free; stop the program after patience_s."""
    start = time.monotonic()
    said = False
    while True:
        free = free_gb()
        if free >= need_gb:
            return free
        if time.monotonic() - start > patience_s:
            sys.exit("%s: %.1f GB free after waiting, %.1f GB needed" % (label, free, need_gb))
        if not said:
            print("%s: %.1f GB free, waiting for %.1f GB" % (label, free, need_gb), file=sys.stderr)
            said = True
        time.sleep(15)
