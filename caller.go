package lograft

import (
	"runtime"
	"strconv"
	"strings"
)

// CallerInfo identifies a source location.
type CallerInfo struct {
	File     string
	Line     int
	Function string
	Defined  bool
}

// String returns a "<file>:<line>" representation. The file is shortened
// to "<package>/<basename>" -- enough to identify the call site without
// leaking absolute paths from the build host.
func (c CallerInfo) String() string {
	if !c.Defined {
		return ""
	}
	return shortenFile(c.File) + ":" + strconv.Itoa(c.Line)
}

// shortenFile keeps only the last two path components of an absolute
// path.
func shortenFile(path string) string {
	idx := strings.LastIndex(path, "/")
	if idx < 0 {
		return path
	}
	prev := strings.LastIndex(path[:idx], "/")
	if prev < 0 {
		return path[idx+1:]
	}
	return path[prev+1:]
}

// captureCaller walks the stack to find the call site outside the
// lograft package. The skip argument is the number of frames between the
// public Logger method and the captureCaller call itself.
func captureCaller(skip int) CallerInfo {
	pc, file, line, ok := runtime.Caller(skip + 1)
	if !ok {
		return CallerInfo{}
	}
	fn := runtime.FuncForPC(pc)
	name := ""
	if fn != nil {
		name = fn.Name()
	}
	return CallerInfo{
		File:     file,
		Line:     line,
		Function: name,
		Defined:  true,
	}
}
