package internet

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestInternetProbeResponse(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   bool
	}{
		{200, "Microsoft Connect Test\n", true},
		{200, "<html>campus login</html>", false},
		{302, "Microsoft Connect Test", false},
	} {
		client := &http.Client{Transport: fakeTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		probe := internetProbe{"https://example.test", "Microsoft Connect Test", http.StatusOK}
		if internetProbeMatches(context.Background(), client, probe) != tc.want {
			t.Errorf("unexpected result for response status %d, body %q", tc.status, tc.body)
		}
	}
}
