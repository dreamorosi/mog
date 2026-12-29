package graphapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TokenSource supplies the access token sent with each Graph request.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// TokenSourceFunc adapts a function to TokenSource.
type TokenSourceFunc func(ctx context.Context) (string, error)

// Token returns f(ctx).
func (f TokenSourceFunc) Token(ctx context.Context) (string, error) { return f(ctx) }

const graphBaseURL = "https://" + defaultGraphAPIHost + "/v1.0"

// The retry policy follows the Graph SDK defaults it replaces: up to three
// retries of a throttled or unavailable response, waiting for Retry-After when
// Graph sends one and backing off exponentially otherwise.
const (
	maxRetries     = 3
	retryBaseDelay = 3 * time.Second
	maxRetryDelay  = 180 * time.Second
)

// maxResponseBody bounds how much of a successful JSON response is read.
const maxResponseBody = 64 << 20

// restClient sends requests to Microsoft Graph over plain HTTP.
type restClient struct {
	http    *http.Client
	baseURL string
	sleep   func(context.Context, time.Duration) error
}

// newRESTClient returns a client whose requests to Graph carry a bearer token
// from tokens. base is the transport underneath; nil means
// http.DefaultTransport. A non-nil verbose logs each exchange to it.
func newRESTClient(tokens TokenSource, base http.RoundTripper, verbose io.Writer) *restClient {
	if base == nil {
		base = http.DefaultTransport
	}
	if verbose != nil {
		base = &loggingMiddleware{out: verbose, next: base}
	}
	return &restClient{
		http:    &http.Client{Transport: &authTransport{tokens: tokens, next: base}},
		baseURL: graphBaseURL,
		sleep:   sleepContext,
	}
}

// authTransport adds the bearer token to HTTPS requests for Graph only, so a
// redirect or a pre-authenticated download URL never receives it.
type authTransport struct {
	tokens TokenSource
	next   http.RoundTripper
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.EqualFold(req.URL.Scheme, "https") || !graphHost(req.URL) {
		return t.next.RoundTrip(req)
	}
	token, err := t.tokens.Token(req.Context())
	if err != nil {
		return nil, err
	}
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+token)
	return t.next.RoundTrip(req)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// apiRequest describes one Graph call.
type apiRequest struct {
	method string
	// path is relative to the v1.0 root and starts with "/", or is an
	// absolute https URL such as a validated continuation link.
	path   string
	query  url.Values
	header http.Header
	// body is encoded as JSON when non-nil. raw, when non-nil, is sent as is
	// instead.
	body any
	raw  *rawBody
}

// rawBody is a request body that is not JSON-encoded, such as file content.
type rawBody struct {
	data        []byte
	contentType string
}

// do sends req and decodes a successful JSON response into out, which may be
// nil. A 204 or an empty body leaves out untouched. A non-2xx response returns
// a *GraphError.
func (r *restClient) do(ctx context.Context, req apiRequest, out any) error {
	_, err := r.doLimited(ctx, req, maxResponseBody, out)
	return err
}

// doLimited is do for responses that may be larger than maxResponseBody, such
// as base64 attachment content, or whose headers the caller needs.
func (r *restClient) doLimited(ctx context.Context, req apiRequest, limit int64, out any) (http.Header, error) {
	resp, err := r.send(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, limit))
		return resp.Header, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading Graph response: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("graph response exceeds %d bytes", limit)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return resp.Header, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("decoding Graph response: %w", err)
	}
	return resp.Header, nil
}

// send performs req with retries and returns a 2xx response whose body the
// caller must close. A non-2xx response returns a *GraphError.
func (r *restClient) send(ctx context.Context, req apiRequest) (*http.Response, error) {
	target, err := r.resolve(req.path, req.query)
	if err != nil {
		return nil, err
	}
	payload, contentType, err := encodeBody(req)
	if err != nil {
		return nil, err
	}

	for attempt := 0; ; attempt++ {
		var body io.Reader = http.NoBody
		if payload != nil {
			body = bytes.NewReader(payload)
		}
		httpReq, err := http.NewRequestWithContext(ctx, req.method, target, body)
		if err != nil {
			return nil, err
		}
		for k, vs := range req.header {
			for _, v := range vs {
				httpReq.Header.Add(k, v)
			}
		}
		if contentType != "" {
			httpReq.Header.Set("Content-Type", contentType)
		}
		if httpReq.Header.Get("Accept") == "" {
			httpReq.Header.Set("Accept", "application/json")
		}
		httpReq.Header.Set("User-Agent", "mog")

		resp, err := r.http.Do(httpReq)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}
		if attempt < maxRetries && retryable(resp.StatusCode) {
			delay := retryDelay(resp.Header.Get("Retry-After"), attempt, time.Now())
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
			resp.Body.Close()
			if err := r.sleep(ctx, delay); err != nil {
				return nil, err
			}
			continue
		}
		gerr := readGraphError(resp)
		resp.Body.Close()
		return nil, gerr
	}
}

// resolve turns a request path into an absolute URL, appending query encoded
// by encodeQuery.
func (r *restClient) resolve(path string, query url.Values) (string, error) {
	target := path
	if !strings.HasPrefix(path, "https://") {
		if !strings.HasPrefix(path, "/") {
			return "", fmt.Errorf("graph request path %q must start with /", path)
		}
		target = r.baseURL + path
	}
	if len(query) == 0 {
		return target, nil
	}
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	return target + sep + encodeQuery(query), nil
}

func encodeBody(req apiRequest) (payload []byte, contentType string, err error) {
	if req.raw != nil {
		return req.raw.data, req.raw.contentType, nil
	}
	if req.body == nil {
		return nil, "", nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(req.body); err != nil {
		return nil, "", fmt.Errorf("encoding Graph request: %w", err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), "application/json", nil
}

// encodeQuery encodes query in key order. Spaces become %20 and the "$" of
// OData system query options and the commas of $select lists stay literal.
// Graph decodes these the same as the %24 and %2C the Graph SDK sometimes
// sent.
func encodeQuery(query url.Values) string {
	encoded := query.Encode()
	pairs := strings.Split(encoded, "&")
	for i, pair := range pairs {
		name, value, _ := strings.Cut(pair, "=")
		name = strings.ReplaceAll(name, "%24", "$")
		value = strings.ReplaceAll(value, "+", "%20")
		value = strings.ReplaceAll(value, "%2C", ",")
		pairs[i] = name + "=" + value
	}
	return strings.Join(pairs, "&")
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests ||
		status == http.StatusServiceUnavailable ||
		status == http.StatusGatewayTimeout
}

// retryDelay returns how long to wait before retry number attempt+1. A
// Retry-After of seconds or an HTTP date wins; otherwise the delay doubles from
// retryBaseDelay. Either way it is capped at maxRetryDelay.
func retryDelay(retryAfter string, attempt int, now time.Time) time.Duration {
	delay := retryBaseDelay << attempt
	if v := strings.TrimSpace(retryAfter); v != "" {
		if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
			delay = time.Duration(secs) * time.Second
		} else if at, err := http.ParseTime(v); err == nil {
			delay = max(at.Sub(now), 0)
		}
	}
	return min(delay, maxRetryDelay)
}

// GraphError is an error response from Microsoft Graph.
type GraphError struct {
	StatusCode int
	Code       string
	Message    string
	Details    []GraphErrorDetail
}

// GraphErrorDetail is one entry of a Graph error's details array.
type GraphErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Target  string `json:"target"`
}

// Error returns Graph's message, which is what the SDK's ODataError returned.
func (e *GraphError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return e.Code
	}
	return fmt.Sprintf("graph returned HTTP %d", e.StatusCode)
}

func readGraphError(resp *http.Response) *GraphError {
	gerr := &GraphError{StatusCode: resp.StatusCode}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var envelope struct {
		Error struct {
			Code    string             `json:"code"`
			Message string             `json:"message"`
			Details []GraphErrorDetail `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &envelope) == nil && (envelope.Error.Code != "" || envelope.Error.Message != "") {
		gerr.Code = envelope.Error.Code
		gerr.Message = envelope.Error.Message
		gerr.Details = envelope.Error.Details
		return gerr
	}
	gerr.Message = fmt.Sprintf("the server returned an unexpected status code: %d", resp.StatusCode)
	return gerr
}

// pathSegment escapes one URL path segment as the Graph SDK's URI templates
// did: every byte outside RFC 3986's unreserved set is percent-encoded.
func pathSegment(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9') ||
			c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0f])
	}
	return b.String()
}

// userPath returns the path under the target mailbox's user, or under /me when
// target is empty. Each segment is escaped with pathSegment.
func userPath(target string, segments ...string) string {
	var b strings.Builder
	if target == "" {
		b.WriteString("/me")
	} else {
		b.WriteString("/users/")
		b.WriteString(pathSegment(target))
	}
	for _, s := range segments {
		b.WriteByte('/')
		b.WriteString(pathSegment(s))
	}
	return b.String()
}

// collectionPage is one page of a Graph collection.
type collectionPage[T any] struct {
	Value     []T    `json:"value"`
	NextLink  string `json:"@odata.nextLink"`
	DeltaLink string `json:"@odata.deltaLink"`
}
