package lograft

import "context"

// ctxKey is the (unexported) type used as the context key for embedded
// loggers. Using a private type prevents collisions with other packages
// that might use a string key with the same value.
type ctxKey struct{}

const loggerKey = "lograft.logger"

// WithContext returns a new context.Context carrying the supplied logger.
// Calls to FromContext on a derived context will retrieve this logger.
func WithContext(ctx context.Context, l *Logger) context.Context {
	if l == nil {
		return ctx
	}
	return context.WithValue(ctx, loggerKey, l)
}

// FromContext returns the logger stored in ctx by WithContext, or the
// package-level default logger if none is present. It never returns nil.
func FromContext(ctx context.Context) *Logger {
	if ctx == nil {
		return Default()
	}
	if l, ok := ctx.Value(loggerKey).(*Logger); ok && l != nil {
		return l
	}
	return Default()
}
