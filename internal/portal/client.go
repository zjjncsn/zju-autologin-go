package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zjjncsn/zju-autologin-go/internal/config"
)

const (
	Online     = "online"
	Offline    = "offline"
	Unknown    = "unknown"
	statusPath = "/cgi-bin/rad_user_info"
)

type Client struct {
	base *url.URL
	http *http.Client
}

type reply struct {
	Error     string          `json:"error"`
	ErrorMsg  string          `json:"error_msg"`
	Success   string          `json:"suc_msg"`
	User      string          `json:"user_name"`
	Domain    json.RawMessage `json:"domain"`
	Challenge string          `json:"challenge"`
}

type session struct {
	state, sourceIP, username string
}

func New(base *url.URL) *Client {
	// The campus gateway authenticates the WAN IPv4 session.
	dial := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			return dial.DialContext(ctx, "tcp4", address)
		},
		TLSHandshakeTimeout: 5 * time.Second,
		IdleConnTimeout:     15 * time.Second,
		MaxIdleConns:        1,
	}
	return &Client{base, &http.Client{
		Transport: transport,
		Timeout:   8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func (p *Client) get(ctx context.Context, path string, query url.Values) ([]byte, string, error) {
	target := *p.base
	target.Path = path
	target.RawQuery = query.Encode()
	var ip string
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		if addr, ok := info.Conn.LocalAddr().(*net.TCPAddr); ok && addr.IP.To4() != nil {
			ip = addr.IP.String()
		}
	}}
	request, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, "", errors.New("could not prepare portal request")
	}
	request.Header.Set("User-Agent", "ZJU-AutoLogin-Go")
	response, err := p.http.Do(request)
	if err != nil {
		// net/http errors can include the request URL and its authentication query.
		var requestError *url.Error
		if errors.As(err, &requestError) {
			err = requestError.Err
		}
		return nil, "", fmt.Errorf("portal communication failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("portal returned HTTP %d", response.StatusCode)
	}
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) > limit {
		return nil, "", errors.New("could not read portal response")
	}
	return bytes.TrimSpace(body), ip, nil
}

func parseReply(body []byte, callback string) (reply, error) {
	body = bytes.TrimSpace(body)
	if remainder, ok := bytes.CutPrefix(body, []byte(callback+"(")); ok {
		remainder = bytes.TrimSpace(bytes.TrimSuffix(remainder, []byte(";")))
		if !bytes.HasSuffix(remainder, []byte(")")) {
			return reply{}, errors.New("invalid JSONP wrapper")
		}
		body = remainder[:len(remainder)-1]
	}
	var result reply
	if len(body) == 0 || body[0] != '{' || json.Unmarshal(body, &result) != nil {
		return reply{}, errors.New("invalid portal response")
	}
	return result, nil
}

func textSession(body []byte, ip string) session {
	if bytes.Equal(body, []byte("not_online")) || bytes.Equal(body, []byte("not_online_error")) {
		return session{state: Offline, sourceIP: ip}
	}
	fields := strings.SplitN(string(body), ",", 10)
	if len(fields) == 10 && strings.TrimSpace(fields[0]) != "" &&
		net.ParseIP(strings.TrimSpace(fields[8])).To4() != nil {
		if timestamp, err := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64); err == nil && timestamp > 0 {
			return session{state: Online, sourceIP: ip, username: strings.TrimSpace(fields[0])}
		}
	}
	return session{state: Unknown, sourceIP: ip}
}

func (p *Client) Status(ctx context.Context) (string, string, error) {
	s, err := p.currentSession(ctx)
	return s.state, s.sourceIP, err
}

func (p *Client) currentSession(ctx context.Context) (session, error) {
	const callback = "zjulogin_status"
	body, ip, err := p.get(ctx, statusPath, url.Values{"callback": {callback}})
	if err != nil {
		return session{state: Unknown}, err
	}
	if result, err := parseReply(body, callback); err == nil {
		switch {
		case result.Error == "ok" && result.User != "":
			username := strings.TrimSpace(result.User)
			var domain string
			if json.Unmarshal(result.Domain, &domain) == nil && strings.HasPrefix(domain, "@") && !strings.Contains(username, "@") {
				username += domain
			}
			return session{state: Online, sourceIP: ip, username: username}, nil
		case result.Error == "not_online_error", result.Error == "login_error",
			strings.Contains(result.ErrorMsg, "not_online"):
			return session{state: Offline, sourceIP: ip}, nil
		default:
			return session{state: Unknown, sourceIP: ip}, nil
		}
	}
	if s := textSession(body, ip); s.state != Unknown {
		return s, nil
	}
	body, ip, err = p.get(ctx, statusPath, nil)
	return textSession(body, ip), err
}

var authRejected = regexp.MustCompile(`(?i)\b(password_error|username_error|E1002|access_denied|user_must_modify_password|E2901)\b|密码错误|账号错误|账号或密码|ldap_bind`)

var (
	ErrAuthRejected = errors.New("portal rejected the credentials")
	errBASTimeout   = errors.New("portal reported a BAS response timeout")
)

func reject(result reply, stage string) error {
	if authRejected.MatchString(result.Error + " " + result.ErrorMsg) {
		return ErrAuthRejected
	}
	if strings.Contains(strings.ToLower(result.Error+" "+result.ErrorMsg), "bas respond timeout") {
		return errBASTimeout
	}
	// Never print a response body because a gateway could echo login data.
	return fmt.Errorf("portal did not accept %s", stage)
}

func retryBAS(ctx context.Context, delay time.Duration, attempt func() error) error {
	err := attempt()
	if !errors.Is(err, errBASTimeout) {
		return err
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		if err := ctx.Err(); err != nil {
			return err
		}
		return attempt()
	}
}

func (p *Client) jsonp(ctx context.Context, path string, form url.Values) (reply, error) {
	body, callback, err := p.jsonpBody(ctx, path, form)
	if err != nil {
		return reply{}, err
	}
	return parseReply(body, callback)
}

func (p *Client) jsonpBody(ctx context.Context, path string, form url.Values) ([]byte, string, error) {
	callback := "zjulogin" + strconv.FormatInt(time.Now().UnixNano(), 10)
	form.Set("callback", callback)
	body, _, err := p.get(ctx, path, form)
	return body, callback, err
}

func (p *Client) login(ctx context.Context, cfg config.Config, ip string) error {
	if !cfg.HasCredentials() {
		return errors.New("account or password is missing")
	}
	if net.ParseIP(ip).To4() == nil {
		return errors.New("could not identify the WAN IPv4 address")
	}
	username := strings.TrimSpace(cfg.Username + cfg.Domain)
	challenge, err := p.jsonp(ctx, "/cgi-bin/get_challenge", url.Values{"username": {username}, "ip": {ip}})
	if err != nil {
		return err
	}
	if challenge.Error != "ok" || challenge.Challenge == "" {
		return reject(challenge, "the challenge request")
	}
	form, err := loginForm(username, cfg.Password, ip, cfg.ACID, challenge.Challenge)
	if err != nil {
		return err
	}
	result, err := p.jsonp(ctx, "/cgi-bin/srun_portal", form)
	if err != nil {
		return err
	}
	if result.Error == "ok" || result.Error == "ip_already_online_error" ||
		result.Success == "ip_already_online_error" {
		return nil
	}
	return reject(result, "the login request")
}

func (p *Client) CloseIdleConnections() {
	p.http.CloseIdleConnections()
}

func (p *Client) LoginWithRetry(ctx context.Context, cfg config.Config, ip string) error {
	return retryBAS(ctx, 2*time.Second, func() error { return p.login(ctx, cfg, ip) })
}
