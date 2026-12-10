package explorer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type Scope struct {
	Dir            string
	FollowSymlinks bool
}

type Options struct {
	ShowHidden       bool
	DirectoriesFirst bool
	Alphabetical     bool
	Exclude          []string
}

type Entry struct {
	Name      string
	Relative  string
	Directory bool
	Link      bool
}

func (s Scope) Relative(path string) (string, error) {
	original := path
	if filepath.IsAbs(path) {
		var err error
		path, err = filepath.Rel(s.Dir, path)
		if err != nil {
			return "", err
		}
	}
	path = filepath.Clean(path)
	if !filepath.IsLocal(path) || (runtime.GOOS == "windows" && strings.Contains(path, ":")) {
		return "", fmt.Errorf("path outside explorer root: %q", original)
	}
	return path, nil
}

func (s Scope) OpenFile(path string) (*os.File, error) {
	return s.open(path, false)
}

func (s Scope) open(path string, directory bool) (*os.File, error) {
	rel, err := s.Relative(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	info, err := inspect(root, rel, s.FollowSymlinks)
	if err != nil {
		return nil, err
	}
	if err = checkType(info, directory); err != nil {
		return nil, err
	}

	file, err := root.OpenFile(rel, readFlags, 0)
	if err != nil {
		return nil, err
	}
	actual, err := file.Stat()
	if err == nil {
		err = checkType(actual, directory)
	}
	if err == nil && !os.SameFile(info, actual) {
		err = fmt.Errorf("path changed while opening %q", path)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func link(mode fs.FileMode) bool {
	return mode&fs.ModeSymlink != 0 || (runtime.GOOS == "windows" && mode&fs.ModeIrregular != 0)
}

func inspect(root *os.Root, rel string, follow bool) (fs.FileInfo, error) {
	if follow {
		return root.Stat(rel)
	}
	part := "."
	var info fs.FileInfo
	for name := range strings.SplitSeq(rel, string(filepath.Separator)) {
		part = filepath.Join(part, name)
		var err error
		info, err = root.Lstat(part)
		if err != nil {
			return nil, err
		}
		if link(info.Mode()) {
			return nil, fmt.Errorf("symbolic links and junctions are disabled: %q", part)
		}
	}
	return info, nil
}

func checkType(info fs.FileInfo, directory bool) error {
	if directory && !info.IsDir() {
		return fmt.Errorf("%q is not a directory", info.Name())
	}
	if !directory && !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", info.Name())
	}
	return nil
}

func (s Scope) List(ctx context.Context, path string, options Options) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rel, err := s.Relative(path)
	if err != nil {
		return nil, err
	}
	f, err := s.open(rel, true)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if s.FollowSymlinks && rel != "." {
		info, err := f.Stat()
		if err != nil {
			return nil, err
		}
		for parent := filepath.Dir(rel); ; parent = filepath.Dir(parent) {
			ancestor, err := s.directoryIdentity(parent)
			if err != nil {
				return nil, err
			}
			if os.SameFile(info, ancestor) {
				return nil, fmt.Errorf("directory cycle at %q", rel)
			}
			if parent == "." {
				break
			}
		}
	}
	var children []Entry
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entries, readErr := f.ReadDir(128)
		for _, e := range entries {
			name := e.Name()
			if !options.ShowHidden && hidden(e) {
				continue
			}
			linked := link(e.Type())
			child := Entry{Name: name, Relative: filepath.Join(rel, name), Directory: e.IsDir(), Link: linked}
			if linked && s.FollowSymlinks {
				// OpenRoot confines the probe even when an entry redirects.
				handle, err := s.open(child.Relative, true)
				if err == nil {
					child.Directory = true
					_ = handle.Close()
				}
			}
			if child.Directory && excluded(options.Exclude, name) {
				continue
			}
			children = append(children, child)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	slices.SortStableFunc(children, func(a, b Entry) int {
		if options.DirectoriesFirst && a.Directory != b.Directory {
			if a.Directory {
				return -1
			}
			return 1
		}
		if options.Alphabetical {
			if order := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); order != 0 {
				return order
			}
		}
		return strings.Compare(a.Name, b.Name)
	})
	return children, nil
}

func excluded(names []string, name string) bool {
	return slices.ContainsFunc(names, func(exclusion string) bool {
		if runtime.GOOS == "windows" {
			return strings.EqualFold(name, exclusion)
		}
		return name == exclusion
	})
}

func (s Scope) directoryIdentity(relative string) (fs.FileInfo, error) {
	handle, err := s.open(relative, true)
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	return handle.Stat()
}
