package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetryMCPTimeoutAndPermanentError(t *testing.T) {
	attempts := 0
	err := retryMCP(context.Background(), time.Second, true, func(context.Context) error {
		attempts++
		if attempts == 1 {
			return context.DeadlineExceeded
		}
		return nil
	})
	if err != nil || attempts != 2 {
		t.Fatalf("retry: %d %v", attempts, err)
	}
	attempts = 0
	bad := errors.New("unauthorized")
	err = retryMCP(context.Background(), time.Second, true, func(context.Context) error { attempts++; return bad })
	if !errors.Is(err, bad) || attempts != 1 {
		t.Fatalf("permanent: %d %v", attempts, err)
	}
}
