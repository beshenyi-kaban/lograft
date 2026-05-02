# lograft

Zero-allocation*, leveled, structured logging for Go services.

`lograft` is a small, opinionated logging library focused on the things most
production services actually need: structured JSON output, contextual fields,
sampled / rate-limited loggers, file rotation, redaction of sensitive values,
and clean integration with `context.Context`.

It is intentionally minimal: ~2k lines of code, no third-party dependencies,
no reflection on the hot path, and no global state beyond a configurable
default logger.

> *"Zero-allocation" applies to the encoding fast path for primitive fields.
> Heap allocations may still occur for `interface{}` values, large strings,
> and during file rotation.

## Features

- Leveled logging (`TRACE`, `DEBUG`, `INFO`, `WARN`, `ERROR`, `FATAL`).
- Structured fields (`String`, `Int`, `Float`, `Bool`, `Time`, `Duration`,
  `Err`, `Any`).
- JSON and text encoders.
- Contextual loggers with inherited fields.
- `context.Context` integration via `lograft.FromContext` /
  `lograft.WithContext`.
- Pluggable writers: stderr (default), files with size-based rotation,
  async / buffered writers, `io.MultiWriter`-style fan-out.
- Sampling: every-N, token bucket, and per-level rate limits.
- Redaction of well-known secret-shaped fields.
- Hooks for cross-cutting concerns (metrics, error reporting, audit).

## Quick start

```go
package main

import (
    "errors"
    "github.com/lograft/lograft"
)

func main() {
    log := lograft.New(lograft.Config{
        Level:   lograft.InfoLevel,
        Encoder: lograft.JSONEncoder(),
    })

    log.Info("service starting",
        lograft.String("service", "billing"),
        lograft.Int("port", 8080),
    )

    if err := doWork(); err != nil {
        log.Error("work failed", lograft.Err(err))
    }
}

func doWork() error { return errors.New("boom") }
```

## Contextual logging

```go
reqLog := log.With(
    lograft.String("request_id", reqID),
    lograft.String("user_id", userID),
)

reqLog.Info("handling request")
// ... pass reqLog down the call stack, or attach to context:
ctx = lograft.WithContext(ctx, reqLog)
```

Downstream code retrieves the logger via `lograft.FromContext(ctx)`.

## File rotation

```go
w, err := lograft.NewRotatingFile(lograft.RotateConfig{
    Path:       "/var/log/billing.log",
    MaxBytes:   100 << 20, // 100 MiB
    MaxBackups: 5,
})
if err != nil { panic(err) }

log := lograft.New(lograft.Config{
    Writer:  w,
    Encoder: lograft.JSONEncoder(),
})
```

## Sampling

```go
sampler := lograft.NewEveryN(100)            // 1 of every 100
log := log.WithSampler(sampler)

bucket := lograft.NewTokenBucket(50, 10)     // 50 burst, 10/sec refill
log = log.WithSampler(bucket)
```

## Redaction

By default, fields with keys matching `password`, `secret`, `token`,
`authorization`, or `api_key` are masked as `***` before encoding. Customize
with `Config.Redactor`.

## Compatibility

Go 1.21+. Tested on Linux, macOS, and Windows.

## License

MIT
