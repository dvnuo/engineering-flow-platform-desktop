package lorica

import "sync"

// tail keeps the end of what a program printed.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) add(p []byte) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - 256<<10; extra > 0 {
		t.buf = t.buf[extra:]
	}
	t.mu.Unlock()
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
