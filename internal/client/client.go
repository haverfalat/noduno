package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"noduno/internal/transport"
)

const Local = "http://127.0.0.1:8787"

var Unauthorized = errors.New("authorization expired or invalid")

type Client struct{ Server, Token string }

var (
	defaultStdTransport = http.DefaultTransport
	pinnedHosts         sync.Map // host (lowercase) -> []string (IPv4/IPv6 strings)

	baseDialer = &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	sharedRoundTripper = &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialWithPinnedFallback,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig:       transport.TLSConfig(),
	}

	activeRoundTripper http.RoundTripper = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if runtime.GOOS == "js" || (http.DefaultTransport != nil && http.DefaultTransport != defaultStdTransport) {
			return http.DefaultTransport.RoundTrip(req)
		}
		return sharedRoundTripper.RoundTrip(req)
	})

	httpClient = &http.Client{
		Timeout:       12 * time.Second,
		Transport:     activeRoundTripper,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	longHTTPClient = &http.Client{
		Timeout:       2 * time.Minute,
		Transport:     activeRoundTripper,
		CheckRedirect: httpClient.CheckRedirect,
	}
)

// PinHostIPs caches resolved IP addresses for host so Noduno can continue
// dialing its control server even if OS-level DNS is blocked during internet lock.
func PinHostIPs(host string, ips []net.IP) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return
	}
	if len(ips) == 0 {
		pinnedHosts.Delete(host)
		return
	}
	strs := make([]string, 0, len(ips))
	for _, ip := range ips {
		if ip != nil {
			strs = append(strs, ip.String())
		}
	}
	if len(strs) > 0 {
		pinnedHosts.Store(host, strs)
	}
}

func dialWithPinnedFallback(ctx context.Context, network, addr string) (net.Conn, error) {
	conn, err := baseDialer.DialContext(ctx, network, addr)
	if err == nil {
		return conn, nil
	}
	host, port, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		return nil, err
	}
	v, ok := pinnedHosts.Load(strings.ToLower(host))
	if !ok {
		return nil, err
	}
	for _, ipStr := range v.([]string) {
		if c, e := baseDialer.DialContext(ctx, network, net.JoinHostPort(ipStr, port)); e == nil {
			return c, nil
		}
	}
	return nil, err
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// baseURL validates and normalizes the server URL.
// Supports http:// and https:// across localhost, LAN IPs/hostnames, and public web domains.
func (c Client) baseURL() (string, error) {
	base := strings.TrimRight(strings.TrimSpace(c.Server), "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("Use a valid http:// or https:// server URL (e.g. " + Local + ")")
	}
	return base, nil
}

func (c Client) Do(method, path string, in, out any) error {
	return c.DoContext(context.Background(), method, path, in, out)
}

func (c Client) DoContext(ctx context.Context, method, path string, in, out any) error {
	base, err := c.baseURL()
	if err != nil {
		return err
	}
	var bodyReader io.Reader
	var rawLen int
	if in != nil {
		body, err := json.Marshal(in)
		if err != nil {
			return err
		}
		rawLen = len(body)
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, bodyReader)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(transport.ProtoHeader, transport.ProtoValue)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	start := time.Now()
	res, err := httpClient.Do(req)
	if err != nil {
		transport.Global.RecordError()
		return err
	}
	defer res.Body.Close()
	transport.Global.RecordRTT(time.Since(start))
	if rawLen > 0 {
		transport.Global.RecordTX(rawLen, rawLen, req.URL.Scheme == "https")
	}
	if res.StatusCode == 401 {
		return Unauthorized
	}
	if res.StatusCode != 200 && res.StatusCode != 202 && res.StatusCode != 204 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 256))
		return errors.New(res.Status + " " + strings.TrimSpace(string(msg)))
	}
	if out != nil {
		data, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
		if err != nil {
			transport.Global.RecordError()
			return err
		}
		transport.Global.RecordRX(len(data))
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c Client) PutBinary(path string, data []byte) error {
	base, err := c.baseURL()
	if err != nil {
		return err
	}
	req, err := http.NewRequest("PUT", base+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set(transport.ProtoHeader, transport.ProtoValue)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	start := time.Now()
	res, err := longHTTPClient.Do(req)
	if err != nil {
		transport.Global.RecordError()
		return err
	}
	defer res.Body.Close()
	transport.Global.RecordRTT(time.Since(start))
	transport.Global.RecordTX(len(data), len(data), req.URL.Scheme == "https")
	if res.StatusCode == 401 {
		return Unauthorized
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 256))
		return errors.New(res.Status + " " + strings.TrimSpace(string(msg)))
	}
	return nil
}

func (c Client) PostRaw(path string, in any) ([]byte, error) {
	base, err := c.baseURL()
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest("POST", base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(transport.ProtoHeader, transport.ProtoValue)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	start := time.Now()
	res, err := longHTTPClient.Do(req)
	if err != nil {
		transport.Global.RecordError()
		return nil, err
	}
	defer res.Body.Close()
	transport.Global.RecordRTT(time.Since(start))
	transport.Global.RecordTX(len(body), len(body), req.URL.Scheme == "https")
	if res.StatusCode == 401 {
		return nil, Unauthorized
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 256))
		return nil, errors.New(res.Status + " " + strings.TrimSpace(string(msg)))
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err == nil {
		transport.Global.RecordRX(len(raw))
	}
	return raw, err
}
