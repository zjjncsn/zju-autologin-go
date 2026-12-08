package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"

	"github.com/zjjncsn/zju-autologin-go/internal/config"
	"github.com/zjjncsn/zju-autologin-go/internal/diagnostics"
	"github.com/zjjncsn/zju-autologin-go/internal/internet"
	"github.com/zjjncsn/zju-autologin-go/internal/portal"
	"github.com/zjjncsn/zju-autologin-go/internal/prompt"
	"github.com/zjjncsn/zju-autologin-go/internal/service"
	"github.com/zjjncsn/zju-autologin-go/internal/watch"
)

func Run(ctx context.Context, args []string) int {
	usage := func() {
		fmt.Fprintln(os.Stderr, "usage: zju-autologin-go setup|check|login|logout|watch|status|diagnose [options]")
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		usage()
		return 0
	}
	action := args[0]
	switch action {
	case "setup", "check", "login", "logout", "watch", "status", "diagnose":
	default:
		usage()
		return 2
	}
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	var path, heartbeat, acID string
	if action != "status" {
		flags.StringVar(&path, "config", "", "configuration path (default: platform config location)")
	}
	var interval int
	var interactive, probeInternet bool
	switch action {
	case "setup":
		flags.StringVar(&acID, "ac-id", "", "set a numeric ID or use auto to detect again (first setup detects by default)")
		flags.IntVar(&interval, "interval", 0, "override the check interval in seconds (10–600)")
	case "watch":
		flags.StringVar(&heartbeat, "heartbeat", "", "optional path for the timestamp and portal state")
	case "status":
		flags.StringVar(&heartbeat, "heartbeat", service.DefaultHeartbeat, "path to the watch heartbeat")
	case "login":
		flags.BoolVar(&interactive, "prompt", false, "ask for one-time credentials if the portal is offline")
		flags.StringVar(&acID, "ac-id", "", "override the numeric portal access controller ID")
	case "check":
		flags.BoolVar(&probeInternet, "internet", false, "also probe external Internet connectivity")
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || flags.NArg() != 0 {
		return 2
	}
	if action == "status" {
		if err := service.Status(ctx, os.Stdout, heartbeat); err != nil {
			log.Print(err)
			return 2
		}
		return 0
	}
	explicitConfig := path != ""
	if !explicitConfig && !interactive {
		resolved, err := config.DefaultPath()
		if err != nil {
			log.Print(err)
			return 2
		}
		path = resolved
	}
	if action == "setup" {
		var intervalSet bool
		flags.Visit(func(f *flag.Flag) { intervalSet = intervalSet || f.Name == "interval" })
		if err := config.Setup(path, acID, interval, intervalSet, func(base *url.URL) (string, error) {
			return resolveACID(ctx, base)
		}, prompt.Credentials); err != nil {
			log.Print(err)
			return 2
		}
		fmt.Printf("configuration saved: %s\n", path)
		return 0
	}
	var cfg config.Config
	var base *url.URL
	var err error
	usingDefaults := false
	if interactive && !explicitConfig {
		cfg = config.Default()
		base, err = cfg.Validate()
	} else {
		cfg, base, err = config.Load(path)
		if (action == "check" || action == "diagnose") && !explicitConfig && errors.Is(err, os.ErrNotExist) {
			cfg = config.Default()
			base, err = cfg.Validate()
			usingDefaults = true
		}
	}
	if acID != "" && err == nil {
		cfg.ACID = acID
		base, err = cfg.Validate()
	}
	if err != nil {
		log.Print(err)
		return 2
	}
	p := portal.New(base)
	defer p.CloseIdleConnections()
	if action == "diagnose" {
		if usingDefaults {
			fmt.Println("configuration: using defaults")
		} else {
			fmt.Println("configuration: valid")
		}
		return diagnostics.Run(ctx, os.Stdout, base, p)
	}
	if action == "logout" {
		fmt.Fprintln(os.Stderr, "If watch is running, it can reconnect on the next check.")
		result, err := p.Logout(ctx, cfg.ACID)
		if result != "" {
			fmt.Println(result)
		}
		if err != nil {
			log.Print(err)
			return 1
		}
		return 0
	}
	if action == "watch" {
		if cfg.AutoLogin && !cfg.HasCredentials() {
			log.Print("account or password is missing")
			return 2
		}
		watch.Run(ctx, p, cfg, path, heartbeat)
		return 0
	}
	state, ip, err := p.Status(ctx)
	if err != nil {
		log.Print(err)
		if !probeInternet {
			return 2
		}
	}
	if probeInternet {
		reachable := internet.Probe(ctx)
		fmt.Printf("portal: %s\n", state)
		if reachable {
			fmt.Println("internet: reachable")
		} else {
			fmt.Println("internet: unreachable")
		}
		if err != nil || state == portal.Unknown {
			return 2
		}
		if state == portal.Online && reachable {
			return 0
		}
		return 1
	}
	if action == "check" || state != portal.Offline {
		fmt.Println(state)
		switch state {
		case portal.Online:
			return 0
		case portal.Offline:
			return 1
		default:
			return 2
		}
	}
	if interactive {
		cfg.Username, cfg.Password, err = prompt.Credentials()
		if err != nil {
			log.Print(err)
			return 2
		}
	}
	if err := p.LoginWithRetry(ctx, cfg, ip); err != nil {
		log.Print(err)
		return 1
	}
	// The login response and the subsequent online status are separate checks.
	fmt.Println("login accepted")
	return 0
}

func resolveACID(ctx context.Context, base *url.URL) (string, error) {
	fmt.Fprintln(os.Stderr, "正在探测校园网 ac_id…")
	client := portal.New(base)
	defer client.CloseIdleConnections()
	result, err := client.DetectACID(ctx)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if result.Verified {
		fmt.Fprintf(os.Stderr, "已检测到 ac_id=%s\n", result.ID)
		return result.ID, nil
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "无法自动确认 ac_id：%v\n", err)
	} else {
		fmt.Fprintf(os.Stderr, "门户候选 ac_id=%s，请确认是否适用于当前接入点。\n", result.ID)
	}
	return prompt.ACID(result.ID)
}
