package process

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/vegacla/dev-launcher-tui/internal/config"
)

// PROC_THREAD_ATTRIBUTE_JOB_LIST assigns the process before any user code runs.
const procThreadAttributeJobList = 0x0002000d

type tree struct {
	job       windows.Handle
	root      windows.Handle
	processID uint32
}

func startTree(path string, s config.Service, out, stderr *os.File) (*tree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	child, err := createInJob(job, path, s, out, stderr)
	if err != nil {
		windows.CloseHandle(job)
	}
	return child, err
}

func createInJob(job windows.Handle, path string, s config.Service, out, stderr *os.File) (*tree, error) {
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return nil, err
	}
	input, err := os.Open(os.DevNull)
	if err != nil {
		return nil, err
	}
	defer input.Close()

	var handles [3]windows.Handle
	for i, file := range []*os.File{input, out, stderr} {
		current := windows.CurrentProcess()
		err = windows.DuplicateHandle(current, windows.Handle(file.Fd()), current, &handles[i], 0, true, windows.DUPLICATE_SAME_ACCESS)
		if err != nil {
			return nil, err
		}
		defer windows.CloseHandle(handles[i])
	}
	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return nil, err
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(handles)); err != nil {
		return nil, err
	}
	if err := attrs.Update(procThreadAttributeJobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return nil, fmt.Errorf("set atomic Windows job assignment: %w", err)
	}

	path, line, env, err := commandLine(path, s)
	if err != nil {
		return nil, err
	}
	app, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	argv, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return nil, err
	}
	dir, err := windows.UTF16PtrFromString(s.Dir)
	if err != nil {
		return nil, err
	}
	sort.Slice(env, func(i, j int) bool { return strings.ToUpper(env[i]) < strings.ToUpper(env[j]) })
	block := utf16.Encode([]rune(strings.Join(env, "\x00") + "\x00\x00"))
	info := windows.StartupInfoEx{
		StartupInfo:             windows.StartupInfo{Flags: windows.STARTF_USESTDHANDLES, StdInput: handles[0], StdOutput: handles[1], StdErr: handles[2]},
		ProcThreadAttributeList: attrs.List(),
	}
	info.Cb = uint32(unsafe.Sizeof(info))
	var result windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NEW_PROCESS_GROUP)
	if err := windows.CreateProcess(app, argv, nil, nil, true, flags, &block[0], dir, &info.StartupInfo, &result); err != nil {
		return nil, fmt.Errorf("create process in Windows job: %w", err)
	}
	windows.CloseHandle(result.Thread)
	return &tree{job: job, root: result.Process, processID: result.ProcessId}, nil
}

func commandLine(path string, s config.Service) (string, string, []string, error) {
	env := environment(s.Dir, s.Env)
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".bat" && ext != ".cmd" {
		return path, windows.ComposeCommandLine(append([]string{path}, s.Args...)), (&exec.Cmd{Dir: s.Dir, Env: env}).Environ(), nil
	}

	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", "", nil, err
	}
	cmd := filepath.Join(dir, "cmd.exe")
	// Expand each argument once inside quotes. Delayed expansion is disabled.
	var args []string
	for i, arg := range append([]string{path}, s.Args...) {
		if strings.ContainsAny(arg, "\"\r\n") {
			return "", "", nil, fmt.Errorf("Windows batch argument %d contains a quote or newline", i)
		}
		name := "DEVLAUNCHER_BATCH_ARG_" + strconv.Itoa(i)
		env = append(env, name+"="+arg)
		args = append(args, `"%`+name+`%"`)
	}
	line := windows.ComposeCommandLine([]string{cmd, "/d", "/v:off", "/s", "/c"}) + ` "` + strings.Join(args, " ") + `"`
	return cmd, line, (&exec.Cmd{Dir: s.Dir, Env: env}).Environ(), nil
}

func (t *tree) pid() int { return int(t.processID) }
func (t *tree) wait() (int, error) {
	defer windows.CloseHandle(t.root)
	if _, err := windows.WaitForSingleObject(t.root, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	err := windows.GetExitCodeProcess(t.root, &code)
	return int(code), err
}

func (t *tree) alive() (bool, error) {
	var accounting struct {
		TotalUser, TotalKernel, PeriodUser, PeriodKernel                 int64
		PageFaults, TotalProcesses, ActiveProcesses, TerminatedProcesses uint32
	}
	err := windows.QueryInformationJobObject(t.job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
	return accounting.ActiveProcesses > 0, err
}

func (t *tree) signal() error {
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, t.processID)
}
func (t *tree) kill() error { return windows.TerminateJobObject(t.job, 1) }
func (t *tree) close()      { _ = windows.CloseHandle(t.job) }
