package portal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"github.com/zjjncsn/zju-autologin-go/internal/config"
)

func TestPortalJavaScriptVector(t *testing.T) {
	form, err := loginForm("3230104321", "zju-test-2026", "192.0.2.10", "80", strings.Repeat("a1b2c3d4", 8))
	if err != nil {
		t.Fatal(err)
	}
	// Same known answer as the workspace Python protocol test.
	const want = "{SRBX1}ajKZ5DDxZ6l4dgkehSX4gK+8Y3Tpr4z1H53Djk4LkxDMVj5hdbYZ0d+Ekl7zSZ+swodNHnP4Q0NiHOT7LSaCm1w7I1KJgNoKzr1Zh2i8O7IbaKbhdZ/JtI3U+95pooQQJ4NWrMPkxrbIsn0l"
	if form.Get("info") != want {
		t.Fatalf("protocol vector mismatch: %s", form.Get("info"))
	}
}

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPortalStatus(t *testing.T) {
	for _, tc := range []struct{ body, fallback, want string }{
		{`zjulogin_status({"error":"ok","user_name":"test"})`, "", Online},
		{`zjulogin_status({"error":"not_online_error"})`, "", Offline},
		{`zjulogin_status({"error":"speed_limit_error"})`, "", Unknown},
		{`{"error":"not_online_error"}`, "", Offline},
		{"<html>error</html>", "<html>error</html>", Unknown},
		{"<html>error</html>", "test,1400000000,0,0,0,0,0,0,192.0.2.1,0", Online},
	} {
		base, _ := url.Parse("https://example.test")
		p := New(base)
		p.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
			body := tc.body
			if r.URL.Query().Get("callback") == "" {
				if tc.fallback == "" {
					t.Fatal("unexpected fallback request")
				}
				body = tc.fallback
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		got, _, err := p.Status(context.Background())
		if err != nil || got != tc.want {
			t.Errorf("%q: got %s, %v; want %s", tc.body, got, err, tc.want)
		}
	}
}

func TestLoginRequestAndCredentialRedaction(t *testing.T) {
	base, _ := url.Parse("https://example.test")
	p := New(base)
	calls := 0
	p.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		query := r.URL.Query()
		if query.Get("username") != "test" || query.Get("ip") != "192.0.2.10" {
			t.Fatal("incorrect identity or source address")
		}
		if calls == 1 && r.URL.Path == "/cgi-bin/get_challenge" {
			body := fmt.Sprintf(`%s({"error":"ok","challenge":"test-token"})`, query.Get("callback"))
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		if calls != 2 || r.URL.Path != "/cgi-bin/srun_portal" ||
			query.Get("ac_id") != "79" || !strings.HasPrefix(query.Get("password"), "{MD5}") {
			t.Fatal("incorrect submission")
		}
		return nil, errors.New("simulated network failure")
	})
	err := p.login(context.Background(), config.Config{Username: "test", Password: "private", ACID: "79"}, "192.0.2.10")
	if calls != 2 || err == nil || strings.Contains(err.Error(), "password=") ||
		strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "%7BMD5%7D") {
		t.Fatalf("unexpected login result: calls=%d, error=%v", calls, err)
	}
}

func TestRetryBASOnce(t *testing.T) {
	bas := reject(reply{ErrorMsg: "INFO failed, BAS respond timeout."}, "login")
	for _, tc := range []struct {
		first, second, want error
		calls               int
	}{
		{bas, nil, nil, 2},
		{bas, bas, errBASTimeout, 2},
		{ErrAuthRejected, nil, ErrAuthRejected, 1},
		{nil, nil, nil, 1},
	} {
		calls := 0
		got := retryBAS(context.Background(), 0, func() error {
			calls++
			if calls == 1 {
				return tc.first
			}
			return tc.second
		})
		if !errors.Is(got, tc.want) || calls != tc.calls {
			t.Fatalf("got error %v after %d calls, want %v after %d calls", got, calls, tc.want, tc.calls)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := retryBAS(ctx, time.Hour, func() error {
		calls++
		cancel()
		return bas
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("cancelled retry returned %v after %d calls", err, calls)
	}
}
