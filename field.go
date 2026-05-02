package lograft

import (
	"fmt"
	"time"
)

// fieldKind tags the union-typed Field below. Using a small enum here keeps
// fields heap-free for primitive types -- we never have to box an int or a
// bool into an interface.
type fieldKind uint8

const (
	kindSkip fieldKind = iota
	kindString
	kindBool
	kindInt
	kindUint
	kindFloat
	kindTime
	kindDuration
	kindError
	kindAny
)

// Field is a single structured field. Fields are designed to be cheap to
// construct and pass by value; the encoder reads exactly one of the typed
// members based on Kind.
type Field struct {
	Key      string
	Kind     fieldKind
	intVal   int64
	floatVal float64
	strVal   string
	timeVal  time.Time
	any      interface{}
}

// String constructs a string field.
func String(key, value string) Field {
	return Field{Key: key, Kind: kindString, strVal: value}
}

// Bool constructs a bool field. Booleans are stored in intVal (0/1) to keep
// Field a fixed size.
func Bool(key string, value bool) Field {
	var v int64
	if value {
		v = 1
	}
	return Field{Key: key, Kind: kindBool, intVal: v}
}

// Int constructs a signed integer field. All Go integer widths are accepted
// via this single constructor.
func Int(key string, value int) Field {
	return Field{Key: key, Kind: kindInt, intVal: int64(value)}
}

// Int64 constructs a 64-bit signed integer field.
func Int64(key string, value int64) Field {
	return Field{Key: key, Kind: kindInt, intVal: value}
}

// Uint64 constructs a 64-bit unsigned integer field.
func Uint64(key string, value uint64) Field {
	return Field{Key: key, Kind: kindUint, intVal: int64(value)}
}

// Float64 constructs a float field.
func Float64(key string, value float64) Field {
	return Field{Key: key, Kind: kindFloat, floatVal: value}
}

// Time constructs a timestamp field. The encoder formats Time fields as
// RFC3339Nano in UTC.
func Time(key string, value time.Time) Field {
	return Field{Key: key, Kind: kindTime, timeVal: value}
}

// Duration constructs a duration field, encoded as a floating-point number
// of seconds.
func Duration(key string, value time.Duration) Field {
	return Field{Key: key, Kind: kindDuration, intVal: int64(value)}
}

// Err constructs an error field with the conventional key "error". A nil
// error produces a skip field that the encoder will omit.
func Err(err error) Field {
	if err == nil {
		return Field{Kind: kindSkip}
	}
	return Field{Key: "error", Kind: kindError, strVal: err.Error(), any: err}
}

// NamedErr is like Err but with a custom key.
func NamedErr(key string, err error) Field {
	if err == nil {
		return Field{Kind: kindSkip}
	}
	return Field{Key: key, Kind: kindError, strVal: err.Error(), any: err}
}

// Any constructs a field with an arbitrary value. The encoder uses
// fmt.Sprintf("%v", value) for non-primitive types, so this should be
// avoided on hot paths.
func Any(key string, value interface{}) Field {
	switch v := value.(type) {
	case nil:
		return Field{Key: key, Kind: kindAny, strVal: "null"}
	case string:
		return String(key, v)
	case bool:
		return Bool(key, v)
	case int:
		return Int(key, v)
	case int64:
		return Int64(key, v)
	case uint64:
		return Uint64(key, v)
	case float64:
		return Float64(key, v)
	case time.Time:
		return Time(key, v)
	case time.Duration:
		return Duration(key, v)
	case error:
		return NamedErr(key, v)
	}
	return Field{Key: key, Kind: kindAny, strVal: fmt.Sprintf("%v", value)}
}

// mergeFields appends extras to base, returning a single slice with no
// duplicate keys. When the same key appears in both, the value from
// `extras` wins (last-write-wins, matching the With() semantics).
func mergeFields(base, extras []Field) []Field {
	if len(extras) == 0 {
		return base
	}
	out := base
	for _, f := range extras {
		if f.Kind == kindSkip {
			continue
		}
		replaced := false
		for i := range out {
			if out[i].Key == f.Key {
				out[i] = f
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, f)
		}
	}
	return out
}
