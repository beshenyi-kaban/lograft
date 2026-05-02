// Package main is a small runnable example demonstrating the basic
// lograft API: leveled logging, contextual fields, and redaction.
package main

import (
	"context"
	"errors"
	"time"

	"github.com/lograft/lograft"
)

func main() {
	log := lograft.New(lograft.Config{
		Level:     lograft.InfoLevel,
		Encoder:   lograft.JSONEncoder(),
		Redactor:  lograft.DefaultRedactor,
		AddCaller: true,
	})
	lograft.SetDefault(log)

	log.Info("service starting",
		lograft.String("service", "billing"),
		lograft.Int("port", 8080),
	)

	reqLog := log.With(
		lograft.String("request_id", "req-1234"),
		lograft.String("user_id", "u-42"),
	)

	ctx := lograft.WithContext(context.Background(), reqLog)
	handle(ctx)

	log.Info("login attempt",
		lograft.String("user", "alice"),
		lograft.String("password", "hunter2"), // redacted by default
	)

	if err := workThatFails(); err != nil {
		log.Error("work failed",
			lograft.Err(err),
			lograft.Duration("elapsed", 850*time.Millisecond),
		)
	}
}

func handle(ctx context.Context) {
	log := lograft.FromContext(ctx)
	log.Info("handling request")
	log.Warn("slow downstream", lograft.Duration("latency", 1200*time.Millisecond))
}

func workThatFails() error { return errors.New("upstream timed out") }
