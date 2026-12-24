package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/corrupt952/tbdsh/internal/formats"
	"github.com/corrupt952/tbdsh/internal/table"
)

const (
	defaultMaxHTTPBytes int64 = 64 << 20
	defaultHTTPTimeout        = 10 * time.Second
	maxHTTPRedirects          = 10
)

var httpBuiltins = []builtinSpec{
	{
		name:     "http",
		category: categorySource,
		summary:  "request a URL and parse the JSON response",
		readOnly: func(name string, args []string) string {
			req, err := parseHTTPArgs(args)
			if err != nil || req.method == http.MethodGet {
				return ""
			}
			return name + " " + strings.ToLower(req.method)
		},
		flags:     parsesFlags,
		installed: whenUnsupported(parses(parseHTTPArgs)),
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return s.builtinHTTP(ctx, call.args, call.stdout)
		},
	},
}

type bearerRoundTripper struct {
	base       http.RoundTripper
	token      string
	origScheme string
	origHost   string
}

func (b *bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if strings.EqualFold(req.URL.Scheme, b.origScheme) && strings.EqualFold(req.URL.Host, b.origHost) {
		clone.Header.Set("Authorization", "Bearer "+b.token)
	} else {
		clone.Header.Del("Authorization")
	}
	return b.base.RoundTrip(clone)
}

func (s *Session) getSecret(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.secrets[name]
	return v, ok
}

type httpRequest struct {
	method     string
	url        string
	headers    http.Header
	body       string
	secretName string
	timeout    time.Duration
	maxBytes   int64
	raw        bool
}

func parseHTTPArgs(args []string) (httpRequest, error) {
	req := httpRequest{headers: make(http.Header), timeout: defaultHTTPTimeout, maxBytes: defaultMaxHTTPBytes}
	flags := newFlagSet("http")
	flags.value(func(raw string) error { return addHTTPHeader(req.headers, raw) }, "-H", "--header")
	flags.text(&req.body, "-d", "--data")
	flags.text(&req.secretName, "--secret")
	flags.duration(&req.timeout, 0, "--timeout")
	flags.value(func(raw string) error {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return fmt.Errorf("http: invalid --max-bytes %q", raw)
		}
		req.maxBytes = n
		return nil
	}, "--max-bytes")
	flags.toggle(&req.raw, "--raw")
	operands, err := flags.parse(args)
	if err != nil {
		return req, err
	}
	if len(operands) == 0 {
		return req, errors.New("http: usage: http get|post|put|delete <url> [-H \"Key: Val\"]... [-d <body>] [--secret <name>] [--timeout 10s] [--max-bytes <N>] [--raw]")
	}
	req.method = strings.ToUpper(operands[0])
	switch req.method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete:
	default:
		return req, &unsupportedUsageError{message: fmt.Sprintf("http: unsupported method %q (use get|post|put|delete)", operands[0])}
	}
	switch len(operands) {
	case 1:
		return req, errors.New("http: missing URL")
	case 2:
		req.url = operands[1]
		return req, nil
	default:
		return req, &unsupportedUsageError{message: fmt.Sprintf("http: unexpected argument %q", operands[2])}
	}
}

func addHTTPHeader(h http.Header, raw string) error {
	key, value, ok := strings.Cut(raw, ":")
	key = strings.TrimSpace(key)
	if !ok || key == "" {
		return errors.New("http: invalid header format (expected \"Key: Value\")")
	}
	h.Add(key, strings.TrimSpace(value))
	return nil
}

func (s *Session) builtinHTTP(ctx context.Context, args []string, stdout io.Writer) builtinResult {
	req, err := parseHTTPArgs(args)
	if err != nil {
		return failed(err)
	}
	resp, data, err := s.sendHTTP(ctx, req)
	if err != nil {
		return failed(err)
	}
	if req.raw {
		_, _ = stdout.Write(data)
		return exitStatus(0)
	}
	return tableOrError(httpResponseTable(resp, data), nil)
}

func (s *Session) sendHTTP(ctx context.Context, r httpRequest) (*http.Response, []byte, error) {
	var body io.Reader
	if r.body != "" {
		body = strings.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, body)
	if err != nil {
		return nil, nil, fmt.Errorf("http: %w", err)
	}
	req.Header = r.headers

	client := &http.Client{Timeout: r.timeout, CheckRedirect: keepAuthorizationOnOrigin(req.URL.Scheme, req.URL.Host)}
	if r.secretName != "" {
		token, ok := s.getSecret(r.secretName)
		if !ok {
			return nil, nil, fmt.Errorf("http: secret %q not found", r.secretName)
		}
		client.Transport = &bearerRoundTripper{
			base:       http.DefaultTransport,
			token:      token,
			origScheme: req.URL.Scheme,
			origHost:   req.URL.Host,
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, r.maxBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("http: read body: %w", err)
	}
	if int64(len(data)) > r.maxBytes {
		return nil, nil, fmt.Errorf("http: response body exceeds --max-bytes limit (%d bytes)", r.maxBytes)
	}
	return resp, data, nil
}

func keepAuthorizationOnOrigin(scheme, host string) func(*http.Request, []*http.Request) error {
	return func(r *http.Request, via []*http.Request) error {
		if len(via) >= maxHTTPRedirects {
			return fmt.Errorf("stopped after %d redirects", maxHTTPRedirects)
		}
		if !strings.EqualFold(r.URL.Scheme, scheme) || !strings.EqualFold(r.URL.Host, host) {
			r.Header.Del("Authorization")
		}
		return nil
	}
}

func httpResponseTable(resp *http.Response, data []byte) *table.Table {
	contentType := resp.Header.Get("Content-Type")
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		if tbl, err := formats.ParseFlattenedJSONTable(trimmed); err == nil {
			return tbl
		}
	}
	tbl := table.New()
	tbl.AddCol("status", table.ColI64).PushI64(int64(resp.StatusCode))
	tbl.AddCol("content_type", table.ColStr).PushString(contentType)
	tbl.AddCol("body", table.ColStr).PushString(string(data))
	return tbl
}
