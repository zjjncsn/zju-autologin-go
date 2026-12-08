package portal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
)

// Logout ends only the session seen from this client's current source address.
func (p *Client) Logout(ctx context.Context, acID string) (string, error) {
	current, err := p.currentSession(ctx)
	if err != nil {
		return "", err
	}
	if current.state == Offline {
		return "already offline", nil
	}
	if current.state != Online || current.username == "" || net.ParseIP(current.sourceIP).To4() == nil {
		return "", errors.New("could not identify the current online IPv4 session")
	}

	body, callback, err := p.jsonpBody(ctx, "/cgi-bin/srun_portal", url.Values{
		"action": {"logout"}, "username": {current.username}, "ip": {current.sourceIP}, "ac_id": {acID},
	})
	if err != nil {
		return "", err
	}
	if !bytes.Equal(body, []byte("logout_ok")) {
		reply, err := parseReply(body, callback)
		if err != nil {
			return "", err
		}
		if reply.Error != "ok" && reply.Error != "logout_ok" &&
			reply.Error != "not_online_error" && reply.Success != "logout_ok" {
			return "", errors.New("portal did not accept the logout request")
		}
	}

	state, _, err := p.Status(ctx)
	if err != nil {
		return "logout accepted", fmt.Errorf("could not confirm offline status: %w", err)
	}
	if state != Offline {
		return "logout accepted", fmt.Errorf("offline status not confirmed (portal: %s)", state)
	}
	return "logout confirmed: offline", nil
}
