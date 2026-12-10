package process

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

func Usage(pid int) (Metrics, error) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return Metrics{}, err
	}
	defer windows.CloseHandle(handle)
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return Metrics{}, err
	}
	var counters struct {
		Size, PageFaultCount                                         uint32
		PeakWorkingSetSize, WorkingSetSize                           uintptr
		QuotaPeakPaged, QuotaPaged, QuotaPeakNonPaged, QuotaNonPaged uintptr
		PagefileUsage, PeakPagefileUsage                             uintptr
	}
	counters.Size = uint32(unsafe.Sizeof(counters))
	success, _, callErr := getProcessMemoryInfo.Call(uintptr(handle), uintptr(unsafe.Pointer(&counters)), uintptr(counters.Size))
	if success == 0 {
		return Metrics{}, callErr
	}
	elapsed := time.Since(time.Unix(0, creation.Nanoseconds()))
	cpu := float64(0)
	if elapsed > 0 {
		ticks := func(value windows.Filetime) uint64 { return uint64(value.HighDateTime)<<32 | uint64(value.LowDateTime) }
		cpu = 100 * float64(ticks(kernel)+ticks(user)) * 100 / float64(elapsed)
	}
	return Metrics{CPUPercent: cpu, ResidentBytes: uint64(counters.WorkingSetSize)}, nil
}
