// Package lograft is a leveled, structured logging library. See the
// README for an overview; this file contains the Logger type and its
// public API.
package lograft

import (
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Config configures a new Logger. The zero value is valid and produces a
// JSON logger writing to stderr at InfoLevel.
type Config struct {
	// Level is the minimum severity that will be emitted. Defaults to
	// InfoLevel.
	Level Level
	// Encoder serializes entries. Defaults to JSONEncoder().
	Encoder Encoder
	// Writer is the destination for serialized entries. Defaults to a
	// LockedWriter wrapping os.Stderr.
	Writer io.Writer
	// Sampler, if non-nil, gates entries before encoding.
	Sampler Sampler
	// Hooks are invoked for every emitted entry.
	Hooks []Hook
	// Redactor masks secret-shaped fields before encoding. Pass
	// DefaultRedactor for the built-in list, or nil to disable.
	Redactor Redactor
	// AddCaller annotates each entry with the source file and line.
	AddCaller bool
	// CallerSkip is added to the default skip count when AddCaller is
	// set, useful when wrapping the Logger in a thin helper.
	CallerSkip int
	// Now is the time source. Defaults to time.Now.
	Now func() time.Time
}

// Logger is the central type. Loggers are immutable after construction;
// the With family of methods returns a derived Logger sharing the same
// underlying writer, encoder, sampler and hooks.
type Logger struct {
	level    *atomic.Int32
	encoder  Encoder
	writer   SyncWriter
	sampler  Sampler
	hooks    *hookChain
	redactor Redactor
	now      func() time.Time

	addCaller  bool
	callerSkip int

	// fields are the contextual fields established by With(). They are
	// merged into every entry emitted through this Logger.
	fields []Field
}

// New constructs a Logger from cfg.
func New(cfg Config) *Logger {
	enc := cfg.Encoder
	if enc == nil {
		enc = JSONEncoder()
	}
	var w SyncWriter
	if cfg.Writer == nil {
		w = stderrWriter
	} else {
		w = wrapWriter(cfg.Writer)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}

	chain := &hookChain{}
	for _, h := range cfg.Hooks {
		chain.add(h)
	}

	lv := new(atomic.Int32)
	lv.Store(int32(cfg.Level))

	return &Logger{
		level:      lv,
		encoder:    enc,
		writer:     w,
		sampler:    cfg.Sampler,
		hooks:      chain,
		redactor:   cfg.Redactor,
		now:        now,
		addCaller:  cfg.AddCaller,
		callerSkip: cfg.CallerSkip,
	}
}

// SetLevel atomically updates the minimum level for this Logger and any
// derived loggers that share the same level pointer.
func (l *Logger) SetLevel(lv Level) {
	l.level.Store(int32(lv))
}

// Level returns the current minimum level.
func (l *Logger) Level() Level {
	return Level(l.level.Load())
}

// With returns a derived Logger that includes the supplied fields on
// every entry. The receiver is not modified.
func (l *Logger) With(fields ...Field) *Logger {
	if len(fields) == 0 {
		return l
	}
	merged := mergeFields(l.fields, fields)
	clone := *l
	clone.fields = merged
	return &clone
}

// WithSampler returns a derived Logger with the given sampler installed.
func (l *Logger) WithSampler(s Sampler) *Logger {
	clone := *l
	clone.sampler = s
	return &clone
}

// WithHook returns a derived Logger that runs hook on every emitted
// entry, in addition to any hooks already configured.
func (l *Logger) WithHook(h Hook) *Logger {
	clone := *l
	clone.hooks = &hookChain{}
	clone.hooks.hooks = append(clone.hooks.hooks, l.hooks.hooks...)
	clone.hooks.add(h)
	return &clone
}

// Trace emits an entry at TraceLevel.
func (l *Logger) Trace(msg string, fields ...Field) { l.log(TraceLevel, msg, fields) }

// Debug emits an entry at DebugLevel.
func (l *Logger) Debug(msg string, fields ...Field) { l.log(DebugLevel, msg, fields) }

// Info emits an entry at InfoLevel.
func (l *Logger) Info(msg string, fields ...Field) { l.log(InfoLevel, msg, fields) }

// Warn emits an entry at WarnLevel.
func (l *Logger) Warn(msg string, fields ...Field) { l.log(WarnLevel, msg, fields) }

// Error emits an entry at ErrorLevel.
func (l *Logger) Error(msg string, fields ...Field) { l.log(ErrorLevel, msg, fields) }

// Fatal emits an entry at FatalLevel and then calls os.Exit(1). The
// underlying writer is synced first so that the entry is persisted
// before the process exits.
func (l *Logger) Fatal(msg string, fields ...Field) {
	l.log(FatalLevel, msg, fields)
	_ = l.writer.Sync()
	os.Exit(1)
}

// log is the core dispatch function. It is called from each of the
// public level methods.
func (l *Logger) log(level Level, msg string, extras []Field) {
	threshold := Level(l.level.Load())
	if !level.Enabled(threshold) {
		return
	}
	if l.sampler != nil && !l.sampler.Sample(level) {
		return
	}

	fields := mergeFields(l.fields, extras)
	if l.redactor != nil {
		fields = applyRedaction(fields, l.redactor)
	}

	entry := Entry{
		Time:    l.now(),
		Level:   level,
		Message: msg,
		Fields:  fields,
	}
	if l.addCaller {
		entry.Caller = captureCaller(2 + l.callerSkip)
	}

	if l.hooks != nil {
		l.hooks.fire(&entry)
	}

	bufp := getBuffer()
	defer putBuffer(bufp)
	*bufp = l.encoder.Encode(*bufp, &entry)
	_, _ = l.writer.Write(*bufp)
}

// ---- package-level default logger -------------------------------------

var (
	defaultLogger atomic.Pointer[Logger]
	defaultOnce   sync.Once
)

// Default returns the package-level default logger. The first call
// initializes it lazily with sensible defaults; subsequent calls return
// the same instance unless SetDefault has been called.
func Default() *Logger {
	defaultOnce.Do(func() {
		defaultLogger.Store(New(Config{
			Level:    InfoLevel,
			Encoder:  JSONEncoder(),
			Redactor: DefaultRedactor,
		}))
	})
	return defaultLogger.Load()
}

// SetDefault replaces the package-level default logger.
func SetDefault(l *Logger) {
	defaultLogger.Store(l)
}

// ---- convenience wrappers ---------------------------------------------

// Info logs at InfoLevel using the default logger.
func Info(msg string, fields ...Field) { Default().Info(msg, fields...) }

// Warn logs at WarnLevel using the default logger.
func Warn(msg string, fields ...Field) { Default().Warn(msg, fields...) }

// Error logs at ErrorLevel using the default logger.
func Error(msg string, fields ...Field) { Default().Error(msg, fields...) }

// Debug logs at DebugLevel using the default logger.
func Debug(msg string, fields ...Field) { Default().Debug(msg, fields...) }
