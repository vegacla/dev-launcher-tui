package session

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"time"
)

func CaptureCrashes(p Paths, role string) (func(), error) {
	files, _ := filepath.Glob(filepath.Join(p.Dir, role+"-crash-*.log"))
	slices.Sort(files)
	for len(files) > 4 {
		_ = os.Remove(files[0])
		files = files[1:]
	}
	path := filepath.Join(p.Dir, fmt.Sprintf("%s-crash-%s-%d.log", role, time.Now().Format("20060102T150405.000000000"), os.Getpid()))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	if err := debug.SetCrashOutput(file, debug.CrashOptions{}); err != nil {
		file.Close()
		return nil, err
	}
	_, _ = fmt.Fprintf(file, "Started %s PID %d at %s\n", role, os.Getpid(), time.Now().Format(time.RFC3339))
	file.Close()
	return func() { _ = debug.SetCrashOutput(nil, debug.CrashOptions{}) }, nil
}
