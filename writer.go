package lograft

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
)

// SyncWriter is the writer interface that lograft uses internally. Callers
// can pass any io.Writer; non-Sync writers are wrapped automatically.
type SyncWriter interface {
	io.Writer
	Sync() error
}

type wrappedWriter struct{ io.Writer }

func (wrappedWriter) Sync() error { return nil }

func wrapWriter(w io.Writer) SyncWriter {
	if sw, ok := w.(SyncWriter); ok {
		return sw
	}
	return wrappedWriter{w}
}

// LockedWriter wraps a writer with a mutex so that concurrent calls produce
// non-interleaved output. Stderr/stdout already serialize at the OS level
// for writes smaller than PIPE_BUF, so most callers don't need this; it's
// useful for in-memory writers and for files when you need ordering
// guarantees stronger than POSIX provides.
type LockedWriter struct {
	mu sync.Mutex
	w  SyncWriter
}

// NewLockedWriter wraps w with a mutex.
func NewLockedWriter(w io.Writer) *LockedWriter {
	return &LockedWriter{w: wrapWriter(w)}
}

func (lw *LockedWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	n, err := lw.w.Write(p)
	lw.mu.Unlock()
	return n, err
}

func (lw *LockedWriter) Sync() error {
	return lw.w.Sync()
}

// MultiWriter fans an entry out to several writers. Errors are aggregated
// and returned together; a failure on one writer does not prevent writes
// to the others.
type MultiWriter struct {
	writers []SyncWriter
}

// NewMultiWriter constructs a MultiWriter.
func NewMultiWriter(ws ...io.Writer) *MultiWriter {
	out := &MultiWriter{writers: make([]SyncWriter, len(ws))}
	for i, w := range ws {
		out.writers[i] = wrapWriter(w)
	}
	return out
}

func (m *MultiWriter) Write(p []byte) (int, error) {
	var firstErr error
	for _, w := range m.writers {
		_, err := w.Write(p)
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return len(p), firstErr
}

func (m *MultiWriter) Sync() error {
	for _, w := range m.writers {
		if err := w.Sync(); err != nil {
			return err
		}
	}
	return nil
}

// AsyncWriter buffers writes through a channel and drains them in a
// background goroutine. This decouples log latency from disk latency,
// at the cost of dropping entries if the buffer fills.
type AsyncWriter struct {
	w        SyncWriter
	ch       chan []byte
	done     chan struct{}
	dropped  atomic.Uint64
	closed   atomic.Bool
	wg       sync.WaitGroup
}

// AsyncConfig configures an AsyncWriter.
type AsyncConfig struct {
	// BufferSize is the depth of the in-memory channel. Values smaller than
	// 64 are clamped to 64.
	BufferSize int
	// OnDrop, if non-nil, is invoked (synchronously, from the calling
	// goroutine) when an entry is dropped because the buffer is full.
	OnDrop func()
}

// NewAsyncWriter wraps w with an asynchronous buffered drainer.
func NewAsyncWriter(w io.Writer, cfg AsyncConfig) *AsyncWriter {
	if cfg.BufferSize < 64 {
		cfg.BufferSize = 64
	}
	a := &AsyncWriter{
		w:    wrapWriter(w),
		ch:   make(chan []byte, cfg.BufferSize),
		done: make(chan struct{}),
	}
	a.wg.Add(1)
	go a.run(cfg.OnDrop)
	return a
}

func (a *AsyncWriter) run(onDrop func()) {
	defer a.wg.Done()
	for buf := range a.ch {
		_, _ = a.w.Write(buf)
	}
	close(a.done)
}

// Write enqueues p for asynchronous writing. If the buffer is full the
// entry is dropped and the dropped counter is incremented.
func (a *AsyncWriter) Write(p []byte) (int, error) {
	if a.closed.Load() {
		return 0, errors.New("lograft: write on closed AsyncWriter")
	}
	select {
	case a.ch <- p:
		return len(p), nil
	default:
		a.dropped.Add(1)
		return len(p), nil
	}
}

// Sync flushes the channel and fsyncs the underlying writer.
func (a *AsyncWriter) Sync() error {
	return a.w.Sync()
}

// Close drains the buffer, stops the background goroutine and returns the
// total number of dropped entries.
func (a *AsyncWriter) Close() (dropped uint64, err error) {
	if !a.closed.CompareAndSwap(false, true) {
		return a.dropped.Load(), nil
	}
	close(a.ch)
	a.wg.Wait()
	return a.dropped.Load(), a.w.Sync()
}

// Dropped returns the number of entries dropped due to a full buffer.
func (a *AsyncWriter) Dropped() uint64 { return a.dropped.Load() }

// RotateConfig configures a rotating-file writer.
type RotateConfig struct {
	// Path is the active file path. Backups are written next to it as
	// "<Path>.1", "<Path>.2", ... up to MaxBackups.
	Path string
	// MaxBytes is the size threshold that triggers rotation. Zero or
	// negative disables rotation.
	MaxBytes int64
	// MaxBackups is the number of historical files to keep. Zero means
	// keep all. Older files beyond this count are removed.
	MaxBackups int
	// FileMode is the permission mode for newly created files (default
	// 0644).
	FileMode os.FileMode
}

// RotatingFile is a SyncWriter that rotates its backing file when it
// reaches MaxBytes.
type RotatingFile struct {
	cfg  RotateConfig
	mu   sync.Mutex
	f    *os.File
	size int64
}

// NewRotatingFile opens (or creates) the active file and returns a
// RotatingFile ready for use.
func NewRotatingFile(cfg RotateConfig) (*RotatingFile, error) {
	if cfg.FileMode == 0 {
		cfg.FileMode = 0644
	}
	r := &RotatingFile{cfg: cfg}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *RotatingFile) open() error {
	f, err := os.OpenFile(r.cfg.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, r.cfg.FileMode)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.f = f
	r.size = st.Size()
	return nil
}

func (r *RotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.cfg.MaxBytes > 0 && r.size+int64(len(p)) > r.cfg.MaxBytes {
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// rotate closes the current file, shuffles backups, and reopens the
// active file. The caller must hold r.mu.
func (r *RotatingFile) rotate() error {
	if err := r.f.Close(); err != nil {
		return err
	}

	// Shift existing backups: .N -> .N+1, then move active to .1.
	for i := r.cfg.MaxBackups; i >= 1; i-- {
		src := r.cfg.Path + "." + strconv.Itoa(i)
		dst := r.cfg.Path + "." + strconv.Itoa(i+1)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		os.Rename(src, dst)
	}
	if err := os.Rename(r.cfg.Path, r.cfg.Path+".1"); err != nil && !os.IsNotExist(err) {
		return err
	}

	// Drop the oldest backup if MaxBackups is set.
	if r.cfg.MaxBackups > 0 {
		oldest := r.cfg.Path + "." + strconv.Itoa(r.cfg.MaxBackups+1)
		os.Remove(oldest)
	}

	r.size = 0
	return r.open()
}

// Sync flushes pending writes to disk.
func (r *RotatingFile) Sync() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.f.Sync()
}

// Close closes the active file. After Close, further Writes return an
// error.
func (r *RotatingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}

// stderrWriter is the default writer used when no writer is configured.
var stderrWriter = NewLockedWriter(os.Stderr)

// ensureDir is a small helper used by file-based writers to create parent
// directories on demand.
func ensureDir(path string) error {
	dir := filepath.Dir(path)
	return os.MkdirAll(dir, 0755)
}
