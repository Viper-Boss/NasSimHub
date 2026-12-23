package siphub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type ariChannel struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

type ariEvent struct {
	Type    string     `json:"type"`
	Channel ariChannel `json:"channel"`
	Args    []string   `json:"args"`
	Digit   string     `json:"digit"`
}

type ariClient struct {
	base     *url.URL
	username string
	password string
	http     *http.Client
}

var errChannelGone = errors.New("ARI resource gone")

func newARI(address, username, password string) (*ariClient, error) {
	base, err := url.Parse(address)
	if err != nil || base.Scheme != "http" || base.Hostname() != "127.0.0.1" ||
		base.User != nil || base.Path != "/ari" || base.RawQuery != "" || base.Fragment != "" ||
		username == "" || password == "" {
		return nil, errors.New("ARI must use a credential-protected local IPv4 loopback URL ending in /ari")
	}
	if _, err := net.ResolveTCPAddr("tcp4", base.Host); err != nil {
		return nil, errors.New("invalid ARI bind address")
	}
	return &ariClient{
		base: base, username: username, password: password,
		http: &http.Client{
			Timeout:       5 * time.Second,
			Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (a *ariClient) request(ctx context.Context, method, path string, params url.Values, result any) error {
	target := *a.base
	target.Path += path
	target.RawQuery = params.Encode()
	request, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(nil))
	if err != nil {
		return err
	}
	request.SetBasicAuth(a.username, a.password)
	response, err := a.http.Do(request)
	if err != nil {
		return fmt.Errorf("ARI %s: %w", method, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return errChannelGone
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("ARI %s returned HTTP %d", method, response.StatusCode)
	}
	if result != nil {
		return json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(result)
	}
	_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	return err
}

func (a *ariClient) events(ctx context.Context) (*websocket.Conn, error) {
	target := *a.base
	target.Scheme = "ws"
	target.Path += "/events"
	target.RawQuery = url.Values{"app": {Application}}.Encode()
	headers := http.Header{}
	request := &http.Request{Header: headers}
	request.SetBasicAuth(a.username, a.password)
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, response, err := dialer.DialContext(ctx, target.String(), headers)
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(1 << 20)
	return conn, nil
}

func (a *ariClient) originate(ctx context.Context, channelID, extension, callerID string) error {
	return a.request(ctx, http.MethodPost, "/channels", url.Values{
		"endpoint": {"PJSIP/" + extension},
		"app":      {Application}, "appArgs": {"ring"},
		"channelId": {channelID}, "callerId": {callerID}, "timeout": {"30"},
	}, nil)
}

func (a *ariClient) channelAction(ctx context.Context, id, action string) error {
	return a.request(ctx, http.MethodPost, "/channels/"+url.PathEscape(id)+"/"+action, nil, nil)
}

func (a *ariClient) hangup(ctx context.Context, id string) {
	if id != "" {
		_ = a.request(ctx, http.MethodDelete, "/channels/"+url.PathEscape(id), nil, nil)
	}
}

func (a *ariClient) channel(ctx context.Context, id string) (ariChannel, error) {
	var ch ariChannel
	err := a.request(ctx, http.MethodGet, "/channels/"+url.PathEscape(id), nil, &ch)
	return ch, err
}

func (a *ariClient) bridge(ctx context.Context, id string) error {
	return a.request(ctx, http.MethodPost, "/bridges/"+url.PathEscape(id), url.Values{"type": {"mixing,proxy_media"}}, nil)
}

func (a *ariClient) addToBridge(ctx context.Context, bridge string, channels ...string) error {
	return a.request(ctx, http.MethodPost, "/bridges/"+url.PathEscape(bridge)+"/addChannel", url.Values{"channel": {strings.Join(channels, ",")}}, nil)
}

func (a *ariClient) deleteBridge(ctx context.Context, id string) {
	_ = a.request(ctx, http.MethodDelete, "/bridges/"+url.PathEscape(id), nil, nil)
}

func (a *ariClient) externalMedia(ctx context.Context, id, address string) error {
	return a.request(ctx, http.MethodPost, "/channels/externalMedia", url.Values{
		"app": {Application}, "channelId": {id}, "external_host": {address},
		"format": {"ulaw"}, "transport": {"udp"}, "encapsulation": {"rtp"},
	}, nil)
}

func (a *ariClient) channelVariable(ctx context.Context, id, name string) (string, error) {
	var result struct {
		Value string `json:"value"`
	}
	err := a.request(ctx, http.MethodGet, "/channels/"+url.PathEscape(id)+"/variable", url.Values{"variable": {name}}, &result)
	return result.Value, err
}
