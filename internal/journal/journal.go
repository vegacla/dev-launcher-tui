package journal

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const limit = 4 << 20

type Writer struct {
	path    string
	file    *os.File
	size    int64
	queue   chan []byte
	done    chan struct{}
	dropped atomic.Uint64
	mu      sync.Mutex
	err     error
}

func Open(path string) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	w := &Writer{path: path, file: file, size: info.Size(), queue: make(chan []byte, 512), done: make(chan struct{})}
	go w.run()
	return w, nil
}

func (w *Writer) WriteEvent(kind string, value any) {
	data, err := json.Marshal(struct {
		Time  time.Time `json:"time"`
		Kind  string    `json:"kind"`
		Value any       `json:"value"`
	}{time.Now(), kind, value})
	if err != nil {
		return
	}
	select {
	case w.queue <- append(data, '\n'):
	default:
		w.dropped.Add(1)
	}
}

func (w *Writer) Write(data []byte) (int, error) {
	length := len(data)
	// Bound diagnostic writes even if a child emits a very large stack.
	for len(data) > 0 {
		n := min(len(data), 8192)
		w.WriteEvent("stderr", string(data[:n]))
		data = data[n:]
	}
	return length, nil
}

func (w *Writer) Error() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

func (w *Writer) run() {
	defer close(w.done)
	defer func() {
		if w.file != nil {
			_ = w.file.Sync()
			_ = w.file.Close()
		}
	}()
	for data := range w.queue {
		if dropped := w.dropped.Swap(0); dropped > 0 {
			w.write([]byte(fmt.Sprintf("{\"kind\":\"dropped\",\"lines\":%d}\n", dropped)))
		}
		w.write(data)
	}
}

func (w *Writer) write(data []byte) {
	if w.Error() != nil {
		return
	}
	if w.size+int64(len(data)) > limit {
		_ = w.file.Close()
		w.file = nil
		_ = os.Remove(w.path + ".1")
		if err := os.Rename(w.path, w.path+".1"); err != nil {
			w.fail(err)
			return
		}
		file, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			w.fail(err)
			return
		}
		w.file, w.size = file, 0
	}
	n, err := w.file.Write(data)
	w.size += int64(n)
	if err != nil {
		w.fail(err)
	}
}

func (w *Writer) fail(err error) { w.mu.Lock(); w.err = err; w.mu.Unlock() }
func (w *Writer) Close()         { close(w.queue); <-w.done }
