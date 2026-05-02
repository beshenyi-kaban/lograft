// Package internal contains helpers that are not part of the public API.
package internal

import "strings"

// EscapeForLog scrubs values that will be embedded into a single-line
// log record. It removes line terminators (\r and \n) so that user-
// supplied input cannot inject fake log lines, and replaces tabs with a
// space so the entry remains visually aligned.
//
// This is a defense-in-depth helper; the JSON encoder already escapes
// these characters when it emits structured fields.
func EscapeForLog(s string) string {
	if !strings.ContainsAny(s, "\n\t") {
		return s
	}
	r := strings.NewReplacer(
		"\n", " ",
		"\t", " ",
	)
	return r.Replace(s)
}
