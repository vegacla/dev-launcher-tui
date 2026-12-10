package diagnostics

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/vegacla/dev-launcher-tui/internal/explorer"
)

type Candidate struct {
	Scope          explorer.Scope
	Path, Relative string
}

func Resolve(ctx context.Context, path, serviceDir, projectDir string, follow bool) ([]Candidate, error) {
	var paths []string
	if filepath.IsAbs(path) {
		paths = append(paths, path)
	} else {
		for _, base := range []string{serviceDir, projectDir} {
			if base != "" {
				paths = append(paths, filepath.Join(base, path))
			}
		}
	}
	var result []Candidate
	var identities []os.FileInfo
	for _, target := range paths {
		for _, base := range []string{projectDir, serviceDir} {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if base == "" {
				continue
			}
			scope := explorer.Scope{Dir: base, FollowSymlinks: follow}
			relative, err := scope.Relative(target)
			if err != nil {
				continue
			}
			file, err := scope.OpenFile(relative)
			if err != nil {
				continue
			}
			info, err := file.Stat()
			file.Close()
			if err != nil {
				continue
			}
			if !slices.ContainsFunc(identities, func(existing os.FileInfo) bool { return os.SameFile(existing, info) }) {
				identities = append(identities, info)
				result = append(result, Candidate{scope, filepath.Join(base, relative), relative})
			}
			break
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("source file %q is missing, inaccessible or outside the project and service roots", path)
	}
	return result, nil
}
