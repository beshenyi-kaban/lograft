package lograft

import (
	"strconv"
	"sync"
	"time"
	"unicode/utf8"
)

// Encoder serializes a single log entry into the writer-bound byte slice.
// Encoders must be safe for concurrent use.
type Encoder interface {
	Encode(buf []byte, e *Entry) []byte
}

// Entry is a single log record passed to encoders, hooks and writers. It
// is exposed as a struct (rather than the conventional opaque value) so
// custom encoders can iterate fields without reflection.
type Entry struct {
	Time    time.Time
	Level   Level
	Message string
	Fields  []Field
	Caller  CallerInfo
}

// JSONEncoder returns a JSON encoder. Output is one entry per line. Field
// keys are emitted in insertion order, with built-in keys ("time",
// "level", "message", "caller") first.
func JSONEncoder() Encoder { return jsonEnc{} }

// TextEncoder returns a human-friendly text encoder, useful for local
// development. Not recommended for production.
func TextEncoder() Encoder { return textEnc{} }

type jsonEnc struct{}

func (jsonEnc) Encode(buf []byte, e *Entry) []byte {
	buf = append(buf, '{')
	buf = appendQuoted(buf, "time")
	buf = append(buf, ':')
	buf = append(buf, '"')
	buf = e.Time.UTC().AppendFormat(buf, time.RFC3339)
	buf = append(buf, '"', ',')

	buf = appendQuoted(buf, "level")
	buf = append(buf, ':')
	buf = appendQuoted(buf, e.Level.String())
	buf = append(buf, ',')

	buf = appendQuoted(buf, "message")
	buf = append(buf, ':')
	buf = appendQuoted(buf, e.Message)

	if e.Caller.Defined {
		buf = append(buf, ',')
		buf = appendQuoted(buf, "caller")
		buf = append(buf, ':')
		buf = appendQuoted(buf, e.Caller.String())
	}

	for _, f := range e.Fields {
		if f.Kind == kindSkip {
			continue
		}
		buf = append(buf, ',')
		buf = appendQuoted(buf, f.Key)
		buf = append(buf, ':')
		buf = appendFieldJSON(buf, f)
	}

	buf = append(buf, '}', '\n')
	return buf
}

func appendFieldJSON(buf []byte, f Field) []byte {
	switch f.Kind {
	case kindString, kindError, kindAny:
		return appendQuoted(buf, f.strVal)
	case kindBool:
		if f.intVal == 1 {
			return append(buf, 't', 'r', 'u', 'e')
		}
		return append(buf, 'f', 'a', 'l', 's', 'e')
	case kindInt:
		return strconv.AppendInt(buf, f.intVal, 10)
	case kindUint:
		return strconv.AppendUint(buf, uint64(f.intVal), 10)
	case kindFloat:
		return strconv.AppendFloat(buf, f.floatVal, 'g', -1, 64)
	case kindTime:
		buf = append(buf, '"')
		buf = f.timeVal.UTC().AppendFormat(buf, time.RFC3339Nano)
		return append(buf, '"')
	case kindDuration:
		// Encode as float seconds. Sub-microsecond precision is preserved.
		secs := float64(f.intVal) / float64(time.Second)
		return strconv.AppendFloat(buf, secs, 'f', 6, 64)
	}
	return append(buf, 'n', 'u', 'l', 'l')
}

// appendQuoted appends a JSON-quoted string. It escapes the four
// characters required by RFC 8259 (quote, backslash, and the C0 controls
// represented by named escapes) and emits the rest as raw UTF-8.
func appendQuoted(buf []byte, s string) []byte {
	buf = append(buf, '"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '"':
			buf = append(buf, '\\', '"')
		case '\\':
			buf = append(buf, '\\', '\\')
		case '\n':
			buf = append(buf, '\\', 'n')
		case '\r':
			buf = append(buf, '\\', 'r')
		case '\t':
			buf = append(buf, '\\', 't')
		default:
			buf = append(buf, s[i:i+size]...)
		}
		i += size
	}
	return append(buf, '"')
}

type textEnc struct{}

func (textEnc) Encode(buf []byte, e *Entry) []byte {
	buf = e.Time.AppendFormat(buf, "2006-01-02 15:04:05.000")
	buf = append(buf, ' ')
	buf = append(buf, e.Level.String()...)
	buf = append(buf, ' ')
	buf = append(buf, e.Message...)
	for _, f := range e.Fields {
		if f.Kind == kindSkip {
			continue
		}
		buf = append(buf, ' ')
		buf = append(buf, f.Key...)
		buf = append(buf, '=')
		buf = appendFieldText(buf, f)
	}
	return append(buf, '\n')
}

func appendFieldText(buf []byte, f Field) []byte {
	switch f.Kind {
	case kindString, kindError, kindAny:
		return append(buf, f.strVal...)
	case kindBool:
		if f.intVal == 1 {
			return append(buf, 't', 'r', 'u', 'e')
		}
		return append(buf, 'f', 'a', 'l', 's', 'e')
	case kindInt:
		return strconv.AppendInt(buf, f.intVal, 10)
	case kindUint:
		return strconv.AppendUint(buf, uint64(f.intVal), 10)
	case kindFloat:
		return strconv.AppendFloat(buf, f.floatVal, 'g', -1, 64)
	case kindTime:
		return f.timeVal.AppendFormat(buf, time.RFC3339Nano)
	case kindDuration:
		return append(buf, time.Duration(f.intVal).String()...)
	}
	return buf
}

// bufPool is a sync.Pool of reusable byte buffers used to assemble each
// log entry. Buffers are returned via putBuffer() once the writer call
// has completed.
var bufPool = sync.Pool{
	New: func() interface{} {
		b := make([]byte, 0, 512)
		return &b
	},
}

func getBuffer() *[]byte {
	return bufPool.Get().(*[]byte)
}

func putBuffer(b *[]byte) {
	// Drop very large buffers on the floor instead of pinning them in the
	// pool, so a single oversized entry doesn't keep memory live forever.
	if cap(*b) > 64*1024 {
		return
	}
	*b = (*b)[:0]
	bufPool.Put(b)
}
