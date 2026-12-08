package watch

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"github.com/zjjncsn/zju-autologin-go/internal/config"
	"github.com/zjjncsn/zju-autologin-go/internal/portal"
)

func TestRetryPolicy(t *testing.T) {
	var r retryPolicy
	now := time.Now()
	for _, delay := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute,
		8 * time.Minute, 10 * time.Minute, 10 * time.Minute} {
		r.record(now, errors.New("unavailable"))
		if got := r.next.Sub(now); got != delay {
			t.Fatalf("retry delay %s, want %s", got, delay)
		}
	}
	r.record(now, portal.ErrAuthRejected)
	if r.next.Sub(now) != time.Hour {
		t.Fatal("expected credential failure cooldown")
	}
	r.record(now, nil)
	if !r.next.IsZero() || r.failures != 0 {
		t.Fatal("successful check should reset retry state")
	}
}

func TestReloadPreservesLastValidConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"username":"test","password_b64":"b2xk"}`)
	cfg, base, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	w := watchConfig{Config: cfg, portal: portal.New(base)}
	w.retry.record(time.Now(), portal.ErrAuthRejected)
	oldRetry := w.retry
	write(`{"interval":`)
	if changed, err := w.reload(path); err == nil || changed || w.Config != cfg || w.retry != oldRetry {
		t.Fatal("an invalid edit should preserve the last valid configuration and cooldown")
	}
	write(`{"username":"test","password_b64":"b2xk","interval":90}`)
	if changed, err := w.reload(path); err != nil || !changed || w.Interval != 90 || w.retry != oldRetry {
		t.Fatal("changing the interval should preserve the credential cooldown")
	}
	write(`{"username":"test","password_b64":"bmV3","interval":90}`)
	if changed, err := w.reload(path); err != nil || !changed || w.Password != "new" || !w.retry.next.IsZero() {
		t.Fatal("changing the credential should reset the cooldown")
	}
}
