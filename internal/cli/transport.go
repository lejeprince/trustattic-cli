package cli

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewAPIClient builds a typed API client pointed at the resolved base URL,
// injecting the resolved service-account token as X-Auth-Token on every
// request.
func NewAPIClient(cfg Config) (*client.ClientWithResponses, error) {
	token, err := ResolveToken(cfg)
	if err != nil {
		return nil, err
	}
	baseURL := ResolveAPIURL()

	httpClient := &http.Client{Timeout: 30 * time.Second, Transport: refuseChanges{next: retryReads{next: http.DefaultTransport}}}

	return client.NewClientWithResponses(
		baseURL,
		client.WithHTTPClient(httpClient),
		client.WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
			req.Header.Set("X-Auth-Token", token)
			return nil
		}),
	)
}

// refuseChanges stops every request that is not a read before it is sent, while read-only mode is on.
type refuseChanges struct {
	next http.RoundTripper
}

func (t refuseChanges) RoundTrip(req *http.Request) (*http.Response, error) {
	if ReadOnly() && req.Method != http.MethodGet && req.Method != http.MethodHead {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, ErrReadOnly
	}
	return t.next.RoundTrip(req)
}

// retryReads sends a GET again, twice at most, after a network error or a 502,
// 503 or 504. Other methods are sent once: a repeated run, restore or copy would cost money.
type retryReads struct {
	next http.RoundTripper
}

func (t retryReads) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet {
		return t.next.RoundTrip(req)
	}
	for attempt := 1; ; attempt++ {
		resp, err := t.next.RoundTrip(req)
		if attempt > 2 || (err == nil && !slices.Contains([]int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout}, resp.StatusCode)) {
			return resp, err
		}
		if err == nil {
			resp.Body.Close()
		}
		select {
		case <-time.After(time.Duration(attempt) * 100 * time.Millisecond):
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
}
