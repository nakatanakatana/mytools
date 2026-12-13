package ptysupervisor

import "sync"

// RingBuffer stores the most recent N bytes of PTY output for WebSocket replay.
type RingBuffer struct {
	mu   sync.Mutex
	buf  []byte
	head int
	full bool
}

// NewRingBuffer creates a RingBuffer with capacity size.
func NewRingBuffer(size int) *RingBuffer {
	if size <= 0 {
		size = 64 * 1024
	}
	return &RingBuffer{buf: make([]byte, size)}
}

// Write appends p to the ring buffer, overwriting oldest bytes on wrap.
func (r *RingBuffer) Write(p []byte) {
	if len(p) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(p) >= len(r.buf) {
		copy(r.buf, p[len(p)-len(r.buf):])
		r.head = 0
		r.full = true
		return
	}
	n := copy(r.buf[r.head:], p)
	if n < len(p) {
		rem := copy(r.buf, p[n:])
		r.head = rem
		r.full = true
		return
	}
	r.head += n
	if r.head >= len(r.buf) {
		r.head = 0
		r.full = true
	}
}

// Bytes returns a copy of all buffered bytes in chronological order.
func (r *RingBuffer) Bytes() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.full {
		out := make([]byte, r.head)
		copy(out, r.buf[:r.head])
		return out
	}
	out := make([]byte, len(r.buf))
	n := copy(out, r.buf[r.head:])
	copy(out[n:], r.buf[:r.head])
	return out
}
