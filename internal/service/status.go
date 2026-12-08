package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	name             = "zju-autologin-go"
	initScript       = "/etc/init.d/" + name
	DefaultHeartbeat = "/tmp/" + name + "/heartbeat"
)

func Status(ctx context.Context, out io.Writer, heartbeat string) error {
	if _, err := os.Stat(initScript); errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(out, "service: unmanaged (no OpenWrt init script)")
	} else if err != nil {
		return err
	} else {
		ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		data, err := exec.CommandContext(ctx, "ubus", "call", "service", "list",
			`{"name":"`+name+`"}`).Output()
		if err != nil {
			return fmt.Errorf("could not query procd: %w", err)
		}
		running, err := serviceRunning(data)
		if err != nil {
			return err
		}
		if running {
			fmt.Fprintln(out, "service: running")
		} else {
			fmt.Fprintln(out, "service: stopped")
		}
		if err := exec.CommandContext(ctx, initScript, "enabled").Run(); err == nil {
			fmt.Fprintln(out, "autostart: enabled")
		} else {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				return fmt.Errorf("could not query autostart: %w", err)
			}
			fmt.Fprintln(out, "autostart: disabled")
		}
	}
	data, err := os.ReadFile(heartbeat)
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(out, "heartbeat: no checks recorded")
		return nil
	}
	if err != nil {
		return err
	}
	stamp, state, err := parseHeartbeat(data)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "last check: %s\nlast portal status: %s\n", stamp.Local().Format(time.RFC3339), state)
	return nil
}

func serviceRunning(data []byte) (bool, error) {
	var services map[string]struct {
		Instances map[string]struct {
			Running bool `json:"running"`
		} `json:"instances"`
	}
	if err := json.Unmarshal(data, &services); err != nil {
		return false, errors.New("invalid procd status")
	}
	for _, instance := range services[name].Instances {
		if instance.Running {
			return true, nil
		}
	}
	return false, nil
}

func parseHeartbeat(data []byte) (time.Time, string, error) {
	fields := strings.Fields(string(data))
	if len(fields) == 2 {
		seconds, err := strconv.ParseInt(fields[0], 10, 64)
		switch fields[1] {
		case "online", "offline", "unknown", "unreachable":
			if err == nil && seconds > 0 {
				return time.Unix(seconds, 0), fields[1], nil
			}
		}
	}
	return time.Time{}, "", errors.New("invalid watch heartbeat")
}
