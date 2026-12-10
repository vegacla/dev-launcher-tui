package logs

import (
	"bytes"
	"container/list"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vegacla/dev-launcher-tui/internal/config"
)

type Entry struct {
	Sequence  uint64    `json:"sequence"`
	Timestamp time.Time `json:"timestamp"`
	Stream    string    `json:"stream"`
	Message   string    `json:"message"`
}

type Event struct {
	Key   string
	Entry Entry
}

func (s *Store) Events(after uint64) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var events []Event
	for e := s.all.Back(); e != nil; e = e.Prev() {
		r := e.Value.(*record)
		if r.entry.Sequence <= after {
			break
		}
		events = append(events, Event{r.key, r.entry})
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events
}

type record struct {
	entry  Entry
	key    string
	local  *list.Element
	global *list.Element
	size   int
}

type buffer struct {
	lines list.List
	bytes int
}

type Store struct {
	OnEntry       func(Event)
	RemoteEntries func(string, uint64, int) []Entry
	RemoteClear   func(string)
	mu            sync.Mutex
	buffers       map[string]*buffer
	all           list.List
	cost          int
	limits        config.LogLimits
	budget        int
	sequence      uint64
}

func New(d config.Defaults) *Store {
	return &Store{buffers: make(map[string]*buffer), limits: d.Logs, budget: d.GlobalLogBytes, sequence: uint64(time.Now().UnixNano())}
}

func (s *Store) Add(key, stream, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maxBytes := min(s.limits.MaxLineBytes, s.limits.MaxBytes)
	message = truncate(clean(message), maxBytes)
	b := s.buffers[key]
	if b == nil {
		b = &buffer{}
		s.buffers[key] = b
	}
	s.sequence++
	r := &record{key: key, entry: Entry{s.sequence, time.Now(), stream, message}, size: len(message)}
	r.local = b.lines.PushBack(r)
	r.global = s.all.PushBack(r)
	if s.OnEntry != nil {
		s.OnEntry(Event{key, r.entry})
	}
	b.bytes += r.size
	s.cost += r.size + 192
	s.trim(b)
	for s.cost > s.budget {
		s.remove(s.all.Front().Value.(*record))
	}
}

func (s *Store) trim(b *buffer) {
	for b.lines.Len() > s.limits.MaxLines || b.bytes > s.limits.MaxBytes {
		s.remove(b.lines.Front().Value.(*record))
	}
}

func (s *Store) remove(r *record) {
	b := s.buffers[r.key]
	b.lines.Remove(r.local)
	b.bytes -= r.size
	s.cost -= r.size + 192
	// Entries are removed from either end of retention policy in constant time.
	s.all.Remove(r.global)
	if b.lines.Len() == 0 {
		delete(s.buffers, r.key)
	}
}

func (s *Store) Entries(key string, after uint64, tail int) []Entry {
	if s.RemoteEntries != nil {
		return s.RemoteEntries(key, after, tail)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buffers[key]
	entries := make([]Entry, 0)
	if b == nil {
		return entries
	}
	first := b.lines.Front()
	if tail > 0 && tail < b.lines.Len() {
		first = b.lines.Back()
		for i := 1; i < tail; i++ {
			first = first.Prev()
		}
	}
	for e := first; e != nil; e = e.Next() {
		v := e.Value.(*record).entry
		if v.Sequence > after {
			entries = append(entries, v)
		}
	}
	return entries
}

func (s *Store) Clear(key string) {
	if s.RemoteClear != nil {
		s.RemoteClear(key)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clear(key)
}

func (s *Store) clear(key string) {
	if b := s.buffers[key]; b != nil {
		for b.lines.Len() > 0 {
			s.remove(b.lines.Front().Value.(*record))
		}
	}
}

func (s *Store) Reconfigure(c *config.Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = c.Defaults.Logs
	s.budget = c.Defaults.GlobalLogBytes
	for key, b := range s.buffers {
		if _, ok := c.Services[key]; !ok {
			s.clear(key)
			continue
		}
		for e := b.lines.Front(); e != nil; e = e.Next() {
			r := e.Value.(*record)
			if r.size <= s.limits.MaxLineBytes {
				continue
			}
			r.entry.Message = truncate(r.entry.Message, s.limits.MaxLineBytes)
			delta := r.size - len(r.entry.Message)
			r.size -= delta
			b.bytes -= delta
			s.cost -= delta
		}
		s.trim(b)
	}
	for s.cost > s.budget {
		s.remove(s.all.Front().Value.(*record))
	}
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' {
			return '�'
		}
		return r
	}, s)
}

func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	if limit < 3 {
		return strings.Repeat(".", limit)
	}
	return strings.TrimRightFunc(s[:limit-3], func(r rune) bool { return r == utf8.RuneError }) + "…"
}

// Capture drains the stream even when a single line exceeds the retention limit.
func (s *Store) Capture(key, stream string, r io.Reader, limit int) {
	chunk := make([]byte, 4096)
	line := make([]byte, 0, min(limit, 4096))
	overflow := false
	for {
		n, err := r.Read(chunk)
		part := chunk[:n]
		for len(part) > 0 {
			i := bytes.IndexByte(part, '\n')
			if i < 0 {
				i = len(part)
			}
			keep := min(i, limit-len(line))
			line = append(line, part[:keep]...)
			overflow = overflow || keep < i
			if i == len(part) {
				break
			}
			s.addLine(key, stream, line, overflow, limit)
			line = line[:0]
			overflow = false
			part = part[i+1:]
		}
		if err != nil {
			break
		}
	}
	if len(line) > 0 || overflow {
		s.addLine(key, stream, line, overflow, limit)
	}
}

func (s *Store) addLine(key, stream string, line []byte, overflow bool, limit int) {
	message := strings.TrimSuffix(string(line), "\r")
	if overflow {
		message = truncate(message+"…", limit)
	}
	s.Add(key, stream, message)
}
