package config

import (
	"bytes"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSetupCreatesAndUpdatesCompatibleConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings", "config.json")
	prompt := func() (string, string, error) { return "  local-test  ", "secret one", nil }
	if err := Setup(path, "79", 0, false, nil, prompt); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil || cfg.Username != "local-test" || cfg.Password != "secret one" ||
		cfg.ACID != "79" || cfg.Interval != 60 || !cfg.AutoLogin {
		t.Fatal("created configuration does not match supplied values and defaults")
	}
	body, mode, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && mode.Perm() != 0o600 {
		t.Fatalf("unexpected mode: %v", mode)
	}
	if bytes.Contains(body, []byte("secret one")) || !bytes.Contains(body, []byte(`"password_backend": "file"`)) {
		t.Fatal("configuration should use the compatible file credential backend")
	}
	if err := os.WriteFile(path, []byte(`{"password_backend":"keyring","ac_id":"79","auto_login":false,"custom":{"keep":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prompt = func() (string, string, error) { return "local-test", "secret two", nil }
	if err := Setup(path, "", 90, true, nil, prompt); err != nil {
		t.Fatal(err)
	}
	cfg, _, err = Load(path)
	if err != nil || cfg.ACID != "79" || cfg.Interval != 90 || cfg.Password != "secret two" || cfg.AutoLogin {
		t.Fatal("update should replace credentials and selected options, and preserve existing preferences")
	}
	body, _, err = readConfig(path)
	if err != nil || !bytes.Contains(body, []byte(`"keep": true`)) ||
		!bytes.Contains(body, []byte(`"password_backend": "file"`)) {
		t.Fatal("expected unknown settings to be preserved and backend to be updated")
	}
	if leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".config-*.tmp")); err != nil || len(leftovers) != 0 {
		t.Fatal("setup left a temporary file")
	}
}

func TestSetupDoesNotOverwriteInvalidConfigOrWriteOnCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	invalid := []byte(`{"invalid":`)
	if err := os.WriteFile(path, invalid, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Setup(path, "", 0, false, nil, func() (string, string, error) { return "test", "secret", nil }); err == nil {
		t.Fatal("setup should fail on an invalid existing file")
	}
	body, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(body, invalid) {
		t.Fatal("existing config changed")
	}
	cancelled := filepath.Join(t.TempDir(), "new", "config.json")
	errCancel := errors.New("cancelled")
	if err := Setup(cancelled, "79", 0, false, nil, func() (string, string, error) {
		return "", "", errCancel
	}); !errors.Is(err, errCancel) {
		t.Fatalf("unexpected setup error: %v", err)
	}
	if _, err := os.Lstat(filepath.Dir(cancelled)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled setup changed destination: %v", err)
	}
}

func TestSetupACIDDiscovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	called := false
	resolve := func(base *url.URL) (string, error) {
		called = true
		if base.Scheme != "https" || base.Hostname() != "net.zju.edu.cn" {
			t.Fatalf("unexpected portal origin: %v", base)
		}
		return "79", nil
	}
	prompt := func() (string, string, error) {
		if !called {
			t.Fatal("credentials were requested before discovery")
		}
		return "test", "secret", nil
	}
	if err := Setup(path, "", 0, false, resolve, prompt); err != nil {
		t.Fatal(err)
	}
	original, _, err := readConfig(path)
	if err != nil || !bytes.Contains(original, []byte(`"ac_id": "79"`)) {
		t.Fatal("setup did not persist the numeric candidate")
	}
	cancelled := errors.New("cancelled discovery")
	if err := Setup(path, "auto", 0, false, func(*url.URL) (string, error) {
		return "", cancelled
	}, func() (string, string, error) {
		t.Fatal("credentials were requested after cancelled discovery")
		return "", "", nil
	}); !errors.Is(err, cancelled) {
		t.Fatalf("unexpected error: %v", err)
	}
	got, _, err := readConfig(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatal("cancelled rediscovery changed the existing file")
	}
	if err := Setup(path, "auto", 0, false, func(*url.URL) (string, error) {
		return "80", nil
	}, prompt); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil || cfg.ACID != "80" {
		t.Fatal("forced rediscovery did not update the ID")
	}
}
