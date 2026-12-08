package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func Setup(path, acID string, interval int, intervalSet bool, resolve func(*url.URL) (string, error), prompt func() (string, string, error)) error {
	if acID != "" && acID != "auto" && !numericACID.MatchString(acID) {
		return errors.New("ac_id must be numeric or auto")
	}
	if intervalSet && (interval < 10 || interval > 600) {
		return errors.New("interval must be 10–600 seconds")
	}
	cfg := Default()
	fields := make(map[string]json.RawMessage)
	// Never replace a link or special file with a credential file.
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("configuration path must be a regular file")
		}
		data, mode, err := readConfig(path)
		if err != nil {
			return err
		}
		cfg, _, err = decodeConfig(data, mode)
		if err != nil {
			return fmt.Errorf("existing configuration could not be updated: %w", err)
		}
		if err := json.Unmarshal(data, &fields); err != nil {
			return errors.New("invalid existing configuration")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var storedACID string
	_ = json.Unmarshal(fields["ac_id"], &storedACID)
	if acID == "auto" || (acID == "" && !numericACID.MatchString(storedACID)) {
		base, err := cfg.Validate()
		if err != nil {
			return err
		}
		if resolve == nil {
			return errors.New("no ac_id set; run setup with --ac-id")
		}
		acID, err = resolve(base)
		if err != nil {
			return err
		}
		if !numericACID.MatchString(acID) {
			return errors.New("ac_id must be numeric")
		}
	}
	if acID != "" {
		cfg.ACID = acID
	}
	if intervalSet {
		cfg.Interval = interval
	}
	username, password, err := prompt()
	if err != nil {
		return err
	}
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return errors.New("account and password are required")
	}
	cfg.Username = username
	cfg.PasswordB64 = base64.StdEncoding.EncodeToString([]byte(password))
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return err
	}
	fields["password_backend"] = json.RawMessage(`"file"`)
	return writeConfig(path, fields)
}

func writeConfig(path string, fields map[string]json.RawMessage) error {
	data, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > 64<<10 {
		return errors.New("config must be at most 64 KiB")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	// On Windows, restrict inheritance before writing the first credential byte.
	if err := restrictConfigFile(file.Name()); err != nil {
		return fmt.Errorf("could not restrict configuration permissions: %w", err)
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
