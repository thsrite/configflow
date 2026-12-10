// Package filecache reuses a parsed active configuration while its file signature matches.
package filecache

import (
	"io"
	"os"
	"sync"
)

// Cache holds the most recent parsed value, including a content-dependent parse error.
type Cache[T any] struct {
	mu    sync.Mutex
	info  os.FileInfo
	key   string
	value T
	err   error
}

// Load reads and parses only when the underlying file or parser inputs have changed.
func (c *Cache[T]) Load(path, key string, read func(io.Reader) ([]byte, error), parse func([]byte) (T, error)) (T, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero T
	f, err := os.Open(path)
	if err != nil {
		return zero, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return zero, err
	}
	if c.info != nil && c.key == key && os.SameFile(c.info, info) && c.info.ModTime() == info.ModTime() && c.info.Size() == info.Size() {
		return c.value, c.err
	}
	data, err := read(f)
	if err != nil {
		return zero, err
	}
	c.value, c.err = parse(data)
	c.info, c.key = info, key
	return c.value, c.err
}
