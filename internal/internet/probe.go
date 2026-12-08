package internet

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type internetProbe struct {
	url, body string
	status    int
}

var internetProbes = []internetProbe{
	{url: "https://connect.rom.miui.com/generate_204", status: http.StatusNoContent},
	{url: "https://www.msftconnecttest.com/connecttest.txt", body: "Microsoft Connect Test", status: http.StatusOK},
}

func Probe(ctx context.Context) bool {
	dial := &net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{DialContext: dial.DialContext, DisableKeepAlives: true}
	client := &http.Client{
		Transport: transport,
		Timeout:   4 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	for _, probe := range internetProbes {
		if internetProbeMatches(ctx, client, probe) {
			return true
		}
	}
	return false
}

func internetProbeMatches(ctx context.Context, client *http.Client, probe internetProbe) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probe.url, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != probe.status {
		return false
	}
	if probe.body == "" {
		return true
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	return err == nil && strings.TrimSpace(string(body)) == probe.body
}
