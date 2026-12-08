package diagnostics

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/url"
	"time"

	"github.com/zjjncsn/zju-autologin-go/internal/internet"
	"github.com/zjjncsn/zju-autologin-go/internal/portal"
)

func Run(ctx context.Context, out io.Writer, base *url.URL, client *portal.Client) int {
	dnsCtx, cancelDNS := context.WithTimeout(ctx, 4*time.Second)
	addresses, err := net.DefaultResolver.LookupIP(dnsCtx, "ip4", base.Hostname())
	cancelDNS()
	if err != nil || len(addresses) == 0 {
		fmt.Fprintln(out, "portal DNS (IPv4): failed")
		return report(ctx, out, portal.Unknown, true)
	}
	fmt.Fprintf(out, "portal DNS (IPv4): ok (%d address(es))\n", len(addresses))

	tlsCtx, cancelTLS := context.WithTimeout(ctx, 5*time.Second)
	port := base.Port()
	if port == "" {
		port = "443"
	}
	dialer := &tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{ServerName: base.Hostname()}}
	conn, err := dialer.DialContext(tlsCtx, "tcp4", net.JoinHostPort(base.Hostname(), port))
	cancelTLS()
	if err != nil {
		fmt.Fprintf(out, "portal IPv4/TLS: failed (%v)\n", err)
		return report(ctx, out, portal.Unknown, true)
	}
	conn.Close()
	fmt.Fprintln(out, "portal IPv4/TLS: ok")
	state, _, err := client.Status(ctx)
	if err != nil {
		fmt.Fprintf(out, "portal status query: failed (%v)\n", err)
	}
	return report(ctx, out, state, err != nil)
}

func report(ctx context.Context, out io.Writer, state string, failed bool) int {
	fmt.Fprintf(out, "portal: %s\n", state)
	reachable := internet.Probe(ctx)
	if reachable {
		fmt.Fprintln(out, "internet: reachable")
	} else {
		fmt.Fprintln(out, "internet: unreachable")
	}
	return exitCode(state, reachable, failed)
}

func exitCode(state string, reachable, failed bool) int {
	if failed || state == portal.Unknown {
		return 2
	}
	if state == portal.Online && reachable {
		return 0
	}
	return 1
}
