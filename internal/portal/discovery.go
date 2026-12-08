package portal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type ACIDDiscovery struct {
	ID       string
	Verified bool
}

const captiveProbeURL = "http://www.msftconnecttest.com/redirect"

var (
	acIDPattern = regexp.MustCompile(`^[0-9]+$`)
	metaURL     = regexp.MustCompile(`(?i);\s*url\s*=\s*(.+)$`)
)

type acIDs map[string]struct{}

func (s acIDs) add(value string) {
	if acIDPattern.MatchString(value) {
		s[value] = struct{}{}
	}
}

func (s acIDs) single() string {
	if len(s) == 1 {
		for id := range s {
			return id
		}
	}
	return ""
}

func sameHTTPSOrigin(base, target *url.URL) bool {
	return target.Scheme == "https" && target.User == nil &&
		strings.EqualFold(base.Hostname(), target.Hostname()) &&
		httpsPort(base) == httpsPort(target)
}

func httpsPort(u *url.URL) string {
	if u.Port() == "" {
		return "443"
	}
	return u.Port()
}

func addLoginURLIDs(target *url.URL, ids acIDs) {
	switch target.Path {
	case "/srun_portal", "/srun_portal_pc", "/srun_portal_phone":
	default:
		return
	}
	query, err := url.ParseQuery(target.RawQuery)
	if err != nil {
		return
	}
	for _, key := range []string{"ac_id", "ac-id"} {
		for _, id := range query[key] {
			ids.add(id)
		}
	}
}

func parsePortalPage(base *url.URL, body io.Reader, fields, hints acIDs) error {
	tokens := html.NewTokenizer(body)
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			if errors.Is(tokens.Err(), io.EOF) {
				return nil
			}
			return tokens.Err()
		case html.StartTagToken, html.SelfClosingTagToken:
			tag := tokens.Token()
			attrs := make(map[string]string, len(tag.Attr))
			for _, attr := range tag.Attr {
				attrs[attr.Key] = attr.Val
			}
			switch tag.Data {
			case "input":
				if field := strings.ToLower(attrs["name"]); field == "ac_id" || field == "ac-id" {
					fields.add(strings.TrimSpace(attrs["value"]))
				}
			case "meta":
				if !strings.EqualFold(attrs["http-equiv"], "refresh") {
					continue
				}
				if match := metaURL.FindStringSubmatch(attrs["content"]); len(match) != 0 {
					addPageLink(base, strings.Trim(strings.TrimSpace(match[1]), `"'`), hints)
				}
			case "a":
				addPageLink(base, attrs["href"], hints)
			}
		}
	}
}

func addPageLink(base *url.URL, href string, hints acIDs) {
	target, err := base.Parse(href)
	if err == nil && sameHTTPSOrigin(base, target) {
		addLoginURLIDs(target, hints)
	}
}

func isRedirect(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	default:
		return false
	}
}

func (p *Client) discoveryGet(ctx context.Context, target *url.URL) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, errors.New("could not prepare portal probe")
	}
	request.Header.Set("User-Agent", "ZJU-AutoLogin-Go")
	return p.http.Do(request)
}

func (p *Client) httpsIDs(ctx context.Context, verified, hints acIDs) error {
	root := *p.base
	root.Path = "/"
	target := &root
	for redirects := 0; redirects < 4; redirects++ {
		response, err := p.discoveryGet(ctx, target)
		if err != nil {
			return errors.New("HTTPS portal could not be reached")
		}
		if isRedirect(response.StatusCode) {
			location := response.Header.Get("Location")
			response.Body.Close()
			next, err := target.Parse(location)
			if location == "" || err != nil || !sameHTTPSOrigin(p.base, next) {
				return errors.New("portal redirected outside its HTTPS origin")
			}
			target = next
			continue
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("HTTPS portal returned HTTP %d", response.StatusCode)
		}
		const limit = 256 << 10
		body := &io.LimitedReader{R: response.Body, N: limit + 1}
		if err := parsePortalPage(target, body, verified, hints); err != nil || body.N == 0 {
			return errors.New("HTTPS portal page could not be read")
		}
		// Only use a query parameter from the login page actually reached over HTTPS.
		addLoginURLIDs(target, verified)
		return nil
	}
	return errors.New("too many HTTPS portal redirects")
}

func (p *Client) addCaptiveHint(ctx context.Context, hints acIDs) {
	probe, _ := url.Parse(captiveProbeURL)
	response, err := p.discoveryGet(ctx, probe)
	if err != nil {
		return
	}
	defer response.Body.Close()
	if !isRedirect(response.StatusCode) {
		return
	}
	// Inspect Location without following it or sending credentials.
	target, err := probe.Parse(response.Header.Get("Location"))
	if err != nil || target.User != nil || !strings.EqualFold(target.Hostname(), p.base.Hostname()) {
		return
	}
	if sameHTTPSOrigin(p.base, target) || (target.Scheme == "http" && (target.Port() == "" || target.Port() == "80")) {
		addLoginURLIDs(target, hints)
	}
}

func (p *Client) DetectACID(ctx context.Context) (ACIDDiscovery, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	httpsCtx, cancelHTTPS := context.WithTimeout(ctx, 6*time.Second)
	verified, hints := make(acIDs), make(acIDs)
	httpsErr := p.httpsIDs(httpsCtx, verified, hints)
	cancelHTTPS()
	if httpsErr == nil && len(verified) != 0 {
		for hint := range hints {
			verified.add(hint)
		}
		if id := verified.single(); id != "" {
			return ACIDDiscovery{ID: id, Verified: true}, nil
		}
		return ACIDDiscovery{}, errors.New("portal advertised conflicting access IDs")
	}
	if httpsErr != nil {
		hints = make(acIDs)
	}
	p.addCaptiveHint(ctx, hints)
	if id := hints.single(); id != "" {
		return ACIDDiscovery{ID: id}, nil
	}
	if len(hints) > 1 {
		return ACIDDiscovery{}, errors.New("portal advertised conflicting access IDs")
	}
	if httpsErr != nil {
		return ACIDDiscovery{}, httpsErr
	}
	return ACIDDiscovery{}, errors.New("portal did not advertise an access ID")
}
