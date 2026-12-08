package watch

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"
	"github.com/zjjncsn/zju-autologin-go/internal/config"
	"github.com/zjjncsn/zju-autologin-go/internal/portal"
)

type retryPolicy struct {
	failures int
	next     time.Time
}

func (r *retryPolicy) record(now time.Time, err error) {
	if err == nil {
		*r = retryPolicy{}
		return
	}
	if errors.Is(err, portal.ErrAuthRejected) {
		r.failures = 0
		r.next = now.Add(time.Hour)
		return
	}
	delay := min(time.Minute<<r.failures, 10*time.Minute)
	r.failures = min(r.failures+1, 4)
	r.next = now.Add(delay)
}

type watchConfig struct {
	config.Config
	portal *portal.Client
	retry  retryPolicy
}

func (w *watchConfig) reload(path string) (bool, error) {
	next, base, err := config.Load(path)
	if err != nil {
		return false, err
	}
	if next.AutoLogin && !next.HasCredentials() {
		return false, errors.New("account or password is missing")
	}
	if next == w.Config {
		return false, nil
	}
	if next.BaseURL != w.BaseURL {
		w.portal.CloseIdleConnections()
		w.portal = portal.New(base)
	}
	if next.BaseURL != w.BaseURL || next.ACID != w.ACID || next.Username != w.Username ||
		next.Domain != w.Domain || next.Password != w.Password {
		w.retry = retryPolicy{}
	}
	w.Config = next
	return true, nil
}

func Run(ctx context.Context, p *portal.Client, cfg config.Config, path, heartbeat string) {
	w := watchConfig{Config: cfg, portal: p}
	log.Printf("watching every %d seconds", w.Interval)
	var previous, configError string
	for ctx.Err() == nil {
		changed, err := w.reload(path)
		if err != nil {
			if err.Error() != configError {
				log.Printf("config reload failed; automatic login paused: %v", err)
				configError = err.Error()
			}
		} else {
			if changed || configError != "" {
				log.Printf("config loaded; checking every %d seconds", w.Interval)
			}
			configError = ""
		}
		state, ip, err := w.portal.Status(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			state = "unreachable"
		}
		if state != previous {
			if err != nil {
				log.Printf("portal %s: %v", state, err)
			} else {
				log.Printf("portal %s", state)
			}
			previous = state
		}
		switch {
		case state == portal.Online:
			w.retry.record(time.Now(), nil)
		case state == portal.Offline && configError == "" && w.AutoLogin && !time.Now().Before(w.retry.next):
			err := w.portal.LoginWithRetry(ctx, w.Config, ip)
			w.retry.record(time.Now(), err)
			if err == nil {
				log.Print("login accepted")
			} else {
				log.Printf("login failed: %v (next attempt no earlier than %s)", err, w.retry.next.Format(time.RFC3339))
			}
		}
		if heartbeat != "" {
			// Include the result so an advancing heartbeat also verifies healthy checks.
			value := fmt.Sprintf("%d %s\n", time.Now().Unix(), state)
			if err := os.WriteFile(heartbeat, []byte(value), 0o600); err != nil {
				log.Printf("could not write heartbeat: %v", err)
			}
		}
		timer := time.NewTimer(time.Duration(w.Interval) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
