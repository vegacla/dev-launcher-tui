package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Paths struct{ Dir, Endpoint, Config string }
type Endpoint struct{ Address, Token string }

func Locate(config string) (Paths, error) {
	absolute, err := filepath.Abs(config)
	if err != nil {
		return Paths{}, err
	}
	if real, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = real
	}
	identity := absolute
	if runtime.GOOS == "windows" {
		identity = strings.ToLower(identity)
	}
	sum := sha256.Sum256([]byte(identity))
	base, err := os.UserCacheDir()
	if err != nil {
		return Paths{}, err
	}
	dir := filepath.Join(base, "DevLauncher", hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Paths{}, err
	}
	return Paths{dir, filepath.Join(dir, "endpoint.json"), absolute}, nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".session-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	_, writeErr := temp.Write(data)
	closeErr := temp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(name, path)
}

func (p Paths) Connect(ctx context.Context) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	data, err := os.ReadFile(p.Endpoint)
	if err != nil {
		return nil, err
	}
	var endpoint Endpoint
	if err := json.Unmarshal(data, &endpoint); err != nil {
		return nil, err
	}
	c := &Client{paths: p}
	if err := c.ping(ctx, endpoint); err != nil {
		return nil, fmt.Errorf("supervisor unavailable: %w", err)
	}
	return c, nil
}
