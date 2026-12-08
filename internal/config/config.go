package config

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

type Config struct {
	BaseURL     string `json:"base_url"`
	ACID        string `json:"ac_id"`
	Interval    int    `json:"interval"`
	AutoLogin   bool   `json:"auto_login"`
	Username    string `json:"username"`
	Domain      string `json:"domain"`
	PasswordB64 string `json:"password_b64"`
	Password    string `json:"-"`
}

var numericACID = regexp.MustCompile(`^[0-9]+$`)

func Default() Config {
	return Config{BaseURL: "https://net.zju.edu.cn", ACID: "80", Interval: 60, AutoLogin: true}
}

func DefaultPath() (string, error) {
	if runtime.GOOS != "windows" {
		return "/etc/zju-autologin/config.json", nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "zju-autologin-go", "config.json"), nil
}

func readConfig(path string) ([]byte, os.FileMode, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	meta, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !meta.Mode().IsRegular() || meta.Size() > 64<<10 {
		return nil, 0, errors.New("config must be a regular file of at most 64 KiB")
	}
	data, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	if err != nil {
		return nil, 0, err
	}
	if len(data) > 64<<10 {
		return nil, 0, errors.New("config must be at most 64 KiB")
	}
	return bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), meta.Mode(), nil
}

func Load(path string) (Config, *url.URL, error) {
	data, mode, err := readConfig(path)
	if err != nil {
		return Config{}, nil, err
	}
	return decodeConfig(data, mode)
}

func decodeConfig(data []byte, mode os.FileMode) (Config, *url.URL, error) {
	cfg := Default()
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) || json.Unmarshal(data, &cfg) != nil {
		return cfg, nil, errors.New("invalid JSON config")
	}
	if cfg.PasswordB64 != "" {
		if runtime.GOOS != "windows" && mode.Perm()&0o077 != 0 {
			return cfg, nil, errors.New("restrict config containing credentials to mode 0600")
		}
		password, err := base64.StdEncoding.DecodeString(cfg.PasswordB64)
		if err != nil {
			return cfg, nil, errors.New("invalid password_b64")
		}
		cfg.Password = string(password)
		cfg.PasswordB64 = ""
	}
	cfg.Username = strings.TrimSpace(cfg.Username)
	base, err := cfg.Validate()
	return cfg, base, err
}

func (cfg Config) Validate() (*url.URL, error) {
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil ||
		(base.Path != "" && base.Path != "/") || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("base_url must be an HTTPS origin")
	}
	if !numericACID.MatchString(cfg.ACID) || cfg.Interval < 10 || cfg.Interval > 600 {
		return nil, errors.New("ac_id must be numeric and interval must be 10–600 seconds")
	}
	return base, nil
}

func (cfg Config) HasCredentials() bool {
	return cfg.Username != "" && cfg.Password != ""
}
