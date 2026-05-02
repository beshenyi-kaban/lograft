package lograft

import "strings"

// Redactor decides whether a field value should be replaced with a mask
// before encoding. It is invoked once per field per entry, on the hot
// path; implementations should be cheap.
type Redactor interface {
	Redact(key string) (mask string, ok bool)
}

// DefaultRedactor masks the values of fields whose keys are in a small
// built-in list of secret-shaped names. Matching is case-insensitive.
var DefaultRedactor Redactor = builtinRedactor{
	keys: []string{
		"password",
		"passwd",
		"secret",
		"token",
		"authorization",
		"api_key",
		"apikey",
	},
	mask: "***",
}

type builtinRedactor struct {
	keys []string
	mask string
}

func (b builtinRedactor) Redact(key string) (string, bool) {
	for _, k := range b.keys {
		if strings.Contains(key, k) {
			return b.mask, true
		}
	}
	return "", false
}

// KeyListRedactor builds a Redactor from an explicit list of keys to
// redact. Matching is case-insensitive and exact (no substring).
func KeyListRedactor(mask string, keys ...string) Redactor {
	lc := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		lc[strings.ToLower(k)] = struct{}{}
	}
	return keyMapRedactor{keys: lc, mask: mask}
}

type keyMapRedactor struct {
	keys map[string]struct{}
	mask string
}

func (r keyMapRedactor) Redact(key string) (string, bool) {
	if _, ok := r.keys[key]; ok {
		return r.mask, true
	}
	return "", false
}

// applyRedaction returns a copy of fields with secret-shaped values
// replaced. If the redactor is nil, fields is returned as-is.
func applyRedaction(fields []Field, r Redactor) []Field {
	if r == nil {
		return fields
	}
	for i := range fields {
		if mask, ok := r.Redact(fields[i].Key); ok {
			fields[i].strVal = mask
			fields[i].Kind = kindString
		}
	}
	return fields
}
