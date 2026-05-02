package lograft

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestLogger(buf *bytes.Buffer, lvl Level) *Logger {
	return New(Config{
		Level:   lvl,
		Encoder: JSONEncoder(),
		Writer:  buf,
		Now: func() time.Time {
			return time.Date(2025, 1, 2, 15, 4, 5, 0, time.UTC)
		},
	})
}

func TestLevelString(t *testing.T) {
	cases := map[Level]string{
		TraceLevel: "TRACE",
		DebugLevel: "DEBUG",
		InfoLevel:  "INFO",
		WarnLevel:  "WARN",
		ErrorLevel: "ERROR",
		FatalLevel: "FATAL",
	}
	for lv, want := range cases {
		if got := lv.String(); got != want {
			t.Errorf("Level(%d).String() = %q, want %q", lv, got, want)
		}
	}
}

func TestParseLevel(t *testing.T) {
	for _, in := range []string{"info", "INFO", "  Info  ", "information"} {
		l, err := ParseLevel(in)
		if err != nil {
			t.Fatalf("ParseLevel(%q): %v", in, err)
		}
		if l != InfoLevel {
			t.Errorf("ParseLevel(%q) = %v, want InfoLevel", in, l)
		}
	}
	if _, err := ParseLevel("nope"); err == nil {
		t.Error("expected error for unknown level")
	}
}

func TestJSONEncoder_PrimitiveFields(t *testing.T) {
	var buf bytes.Buffer
	log := newTestLogger(&buf, DebugLevel)
	log.Info("hello",
		String("svc", "billing"),
		Int("port", 8080),
		Bool("ok", true),
		Float64("rate", 0.5),
	)
	out := buf.String()
	for _, want := range []string{
		`"level":"INFO"`,
		`"message":"hello"`,
		`"svc":"billing"`,
		`"port":8080`,
		`"ok":true`,
		`"rate":0.5`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestWith_AddsContextualFields(t *testing.T) {
	var buf bytes.Buffer
	log := newTestLogger(&buf, DebugLevel).With(String("request_id", "abc"))
	log.Info("hi")
	if !strings.Contains(buf.String(), `"request_id":"abc"`) {
		t.Errorf("missing request_id field: %s", buf.String())
	}
}

func TestRedaction(t *testing.T) {
	var buf bytes.Buffer
	log := New(Config{
		Level:    DebugLevel,
		Encoder:  JSONEncoder(),
		Writer:   &buf,
		Redactor: DefaultRedactor,
		Now:      func() time.Time { return time.Unix(0, 0).UTC() },
	})
	log.Info("login",
		String("user", "alice"),
		String("password", "hunter2"),
	)
	out := buf.String()
	if strings.Contains(out, "hunter2") {
		t.Errorf("password leaked in %s", out)
	}
	if !strings.Contains(out, `"password":"***"`) {
		t.Errorf("expected masked password, got %s", out)
	}
}

func TestAsyncWriter_DropsWhenFull(t *testing.T) {
	slow := &slowWriter{}
	a := NewAsyncWriter(slow, AsyncConfig{BufferSize: 64})
	for i := 0; i < 10000; i++ {
		_, _ = a.Write([]byte("entry\n"))
	}
	dropped, err := a.Close()
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if dropped == 0 {
		t.Error("expected at least one dropped entry under contention")
	}
}

type slowWriter struct {
	n atomic.Uint64
}

func (s *slowWriter) Write(p []byte) (int, error) {
	time.Sleep(50 * time.Microsecond)
	s.n.Add(1)
	return len(p), nil
}

func TestEveryN(t *testing.T) {
	s := NewEveryN(10)
	emitted := 0
	for i := 0; i < 100; i++ {
		if s.Sample(InfoLevel) {
			emitted++
		}
	}
	if emitted != 10 {
		t.Errorf("EveryN(10) emitted %d/100, want 10", emitted)
	}
}

func TestErrField(t *testing.T) {
	var buf bytes.Buffer
	log := newTestLogger(&buf, DebugLevel)
	log.Error("oops", Err(errors.New("disk on fire")))
	if !strings.Contains(buf.String(), `"error":"disk on fire"`) {
		t.Errorf("error field missing: %s", buf.String())
	}
}

// TestConcurrentLogging makes sure simultaneous writers don't interleave
// at the byte level.
func TestConcurrentLogging(t *testing.T) {
	var buf bytes.Buffer
	lw := NewLockedWriter(&buf)
	log := New(Config{Level: DebugLevel, Encoder: JSONEncoder(), Writer: lw})

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				log.Info("tick", Int("g", id), Int("i", i))
			}
		}(g)
	}
	wg.Wait()

	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 800 {
		t.Errorf("got %d lines, want 800", len(lines))
	}
}
