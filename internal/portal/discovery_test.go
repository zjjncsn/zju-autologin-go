package portal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestDetectACID(t *testing.T) {
	const portalRoot = "https://net.zju.edu.cn/"
	const meta = `<meta http-equiv="refresh" content="0;url=/srun_portal_pc?ac_id=80&amp;theme=zju">`
	type step struct {
		url, location, body string
		status              int
	}
	for _, tc := range []struct {
		name  string
		steps []step
		want  ACIDDiscovery
		err   string
	}{
		{"HTTPS redirect and form", []step{
			{portalRoot, "/srun_portal_pc?ac_id=79", "", 302},
			{portalRoot + "srun_portal_pc?ac_id=79", "", `<input value="79" name="ac_id">`, 200},
		}, ACIDDiscovery{"79", true}, ""},
		{"online portal with a meta hint", []step{
			{portalRoot, "/index_1.html", "", 302},
			{portalRoot + "index_1.html", "", meta, 200},
			{captiveProbeURL, "https://www.microsoft.com/", "", 302},
		}, ACIDDiscovery{"80", false}, ""},
		{"offline captive redirect is a hint", []step{
			{portalRoot, "", "", 200},
			{captiveProbeURL, "http://net.zju.edu.cn/srun_portal_pc?ac-id=79", "", 302},
		}, ACIDDiscovery{"79", false}, ""},
		{"conflicting hints", []step{
			{portalRoot, "", meta, 200},
			{captiveProbeURL, "http://net.zju.edu.cn/srun_portal_pc?ac_id=79", "", 302},
		}, ACIDDiscovery{}, "conflicting"},
		{"conflicting trusted IDs", []step{
			{portalRoot, "/srun_portal_pc?ac_id=79&ac-id=80", "", 302},
			{portalRoot + "srun_portal_pc?ac_id=79&ac-id=80", "", `<input name="ac_id" value="79">`, 200},
		}, ACIDDiscovery{}, "conflicting"},
		{"off-origin HTTPS is never followed", []step{
			{portalRoot, "https://net.zju.edu.cn.example.test/srun_portal_pc?ac_id=79", "", 302},
			{captiveProbeURL, "http://external.example/srun_portal_pc?ac_id=79", "", 302},
		}, ACIDDiscovery{}, "outside"},
		{"timeout", []step{
			{portalRoot, "", "", 0},
			{captiveProbeURL, "", "", 0},
		}, ACIDDiscovery{}, "could not be reached"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, _ := url.Parse(portalRoot)
			p := New(base)
			calls := 0
			p.http.Transport = fakeTransport(func(req *http.Request) (*http.Response, error) {
				if calls >= len(tc.steps) || req.URL.String() != tc.steps[calls].url ||
					req.URL.Query().Has("password") || req.URL.Query().Has("username") {
					t.Fatalf("unexpected discovery request: %v", req.URL)
				}
				step := tc.steps[calls]
				calls++
				if step.status == 0 {
					return nil, context.DeadlineExceeded
				}
				return &http.Response{StatusCode: step.status, Header: http.Header{"Location": {step.location}},
					Body: io.NopCloser(strings.NewReader(step.body)), Request: req}, nil
			})
			got, err := p.DetectACID(context.Background())
			if got != tc.want || calls != len(tc.steps) ||
				(tc.err == "" && err != nil) ||
				(tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err))) {
				t.Errorf("result=%+v error=%v calls=%d, want %+v, error %q and %d calls",
					got, err, calls, tc.want, tc.err, len(tc.steps))
			}
		})
	}
}

func TestDiscoveryRespectsCallerCancellation(t *testing.T) {
	base, _ := url.Parse("https://net.zju.edu.cn/")
	p := New(base)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.http.Transport = fakeTransport(func(req *http.Request) (*http.Response, error) {
		if !errors.Is(req.Context().Err(), context.Canceled) {
			t.Fatal("unexpected live probe after cancellation")
		}
		return nil, req.Context().Err()
	})
	got, err := p.DetectACID(ctx)
	if err == nil || got.ID != "" {
		t.Fatalf("cancelled probe returned %+v, %v", got, err)
	}
}
