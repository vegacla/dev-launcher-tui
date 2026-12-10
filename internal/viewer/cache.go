package viewer

import (
	"container/list"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/vegacla/dev-launcher-tui/internal/explorer"
)

type cacheKey struct {
	root, relative string
	limit          int
	plain          bool
}

type cached struct {
	key   cacheKey
	doc   *Document
	info  os.FileInfo
	bytes int
}

type Cache struct {
	mu                     sync.Mutex
	order                  list.List
	byKey                  map[cacheKey]*list.Element
	files, maxBytes, bytes int
}

func NewCache(files, maxBytes int) *Cache {
	return &Cache{files: files, maxBytes: maxBytes, byKey: make(map[cacheKey]*list.Element)}
}

func (c *Cache) Load(ctx context.Context, scope explorer.Scope, path string, limit int, plain bool) (*Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit < 1 {
		return nil, fmt.Errorf("viewer byte limit must be positive")
	}
	relative, err := scope.Relative(path)
	if err != nil {
		return nil, err
	}
	file, err := scope.OpenFile(relative)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	key := cacheKey{scope.Dir, relative, limit, plain}
	if doc := c.lookup(key, info); doc != nil {
		return doc, nil
	}
	doc, err := load(ctx, file, info, filepath.Join(scope.Dir, relative), relative, limit, plain)
	if err != nil {
		return nil, err
	}
	// Include backing arrays and fixed bookkeeping in the retained estimate.
	size := len(doc.Source) + cap(doc.lines)*16 + cap(doc.spans)*16 + len(doc.Path) + len(doc.Relative) + 512
	c.store(cached{key, doc, info, size})
	return doc, nil
}

func (c *Cache) lookup(key cacheKey, info os.FileInfo) *Document {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element := c.byKey[key]; element != nil {
		entry := element.Value.(cached)
		if os.SameFile(entry.info, info) && entry.info.Size() == info.Size() && entry.info.ModTime().Equal(info.ModTime()) {
			c.order.MoveToFront(element)
			return entry.doc
		}
		c.remove(element)
	}
	return nil
}

func (c *Cache) store(value cached) {
	if c.files <= 0 || value.bytes > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing := c.byKey[value.key]; existing != nil {
		c.remove(existing)
	}
	c.byKey[value.key] = c.order.PushFront(value)
	c.bytes += value.bytes
	for c.order.Len() > c.files || c.bytes > c.maxBytes {
		c.remove(c.order.Back())
	}
}

func (c *Cache) remove(element *list.Element) {
	entry := element.Value.(cached)
	c.bytes -= entry.bytes
	delete(c.byKey, entry.key)
	c.order.Remove(element)
}

func (c *Cache) Invalidate(scope explorer.Scope, relative string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, element := range c.byKey {
		if key.root == scope.Dir && key.relative == relative {
			c.remove(element)
		}
	}
}
