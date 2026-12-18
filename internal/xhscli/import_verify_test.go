package xhscli

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWaitForXhsImportLoginRetriesTransientState(t *testing.T) {
	var calls atomic.Int32
	err := waitForImportLogin(context.Background(), 200*time.Millisecond, time.Millisecond, func(context.Context) (bool, error) {
		n := calls.Add(1)
		if n == 1 {
			return false, errors.New("execution context destroyed")
		}
		if n == 2 {
			return false, nil
		}
		return true, nil
	})
	if err != nil {
		t.Fatalf("waitForImportLogin: %v", err)
	}
	if calls.Load() < 3 {
		t.Fatalf("attempts = %d, want at least 3", calls.Load())
	}
}

func TestWaitForXhsImportLoginTimesOut(t *testing.T) {
	err := waitForImportLogin(context.Background(), 20*time.Millisecond, time.Millisecond, func(context.Context) (bool, error) {
		return false, nil
	})
	if !errors.Is(err, errImportVerifyPending) {
		t.Fatalf("waitForImportLogin error = %v, want errImportVerifyPending", err)
	}
}

func TestWaitForXhsImportLoginConnectionErrorIsImmediate(t *testing.T) {
	var calls atomic.Int32
	err := waitForImportLogin(context.Background(), time.Second, time.Millisecond, func(context.Context) (bool, error) {
		calls.Add(1)
		return false, errors.New("CDP connection closed")
	})
	if err == nil || !strings.Contains(err.Error(), "CDP connection closed") {
		t.Fatalf("waitForImportLogin error = %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("attempts = %d, want immediate connection failure", calls.Load())
	}
}
