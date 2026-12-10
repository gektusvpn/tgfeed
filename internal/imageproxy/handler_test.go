package imageproxy

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cdnImage = "https://cdn4.cdn-telegram.org/file/photo.jpg?token=a%2Fb&size=regular"

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestImageHandler(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xdb}
	for _, tc := range []struct {
		name, method, source string
		upstreamStatus       int
		body                 []byte
		want                 int
	}{
		{"get", http.MethodGet, cdnImage, 200, jpeg, 200},
		{"head", http.MethodHead, cdnImage, 200, jpeg, 200},
		{"telesco.pe", http.MethodGet, "https://cdn4.telesco.pe/file/photo.jpg", 200, jpeg, 200},
		{"telesco.pe lookalike", http.MethodGet, "https://cdn4.telesco.pe.example.com/file/photo.jpg", 0, nil, 400},
		{"external host", http.MethodGet, "https://cdn-telegram.org.example.com/file/photo.jpg", 0, nil, 400},
		{"path traversal", http.MethodGet, "https://cdn-telegram.org/file/%2e%2e/photo.jpg", 0, nil, 400},
		{"missing", http.MethodGet, cdnImage, 404, nil, 404},
		{"HTML", http.MethodGet, cdnImage, 200, []byte("<html>"), 502},
		{"oversized without content length", http.MethodGet, cdnImage, 200, make([]byte, maxImageSize+1), 502},
		{"upstream timeout", http.MethodGet, cdnImage, 0, nil, 504},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewHandler()
			handler.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				require.NotEqual(t, http.StatusBadRequest, tc.want, "invalid source reached the transport")
				assert.Equal(t, tc.source, r.URL.String())
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Empty(t, r.Header.Get("Cookie"))
				if tc.want == http.StatusGatewayTimeout {
					return nil, context.DeadlineExceeded
				}
				return &http.Response{
					StatusCode: tc.upstreamStatus, ContentLength: -1,
					Body: io.NopCloser(bytes.NewReader(tc.body)),
				}, nil
			})

			req := httptest.NewRequest(tc.method, Route+"?url="+url.QueryEscape(tc.source), nil)
			req.Header.Set("Cookie", "session=test")
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)

			require.Equal(t, tc.want, res.Code)
			if res.Code != http.StatusOK {
				assert.Equal(t, "no-store", res.Header().Get("Cache-Control"))
				return
			}
			assert.Equal(t, "image/jpeg", res.Header().Get("Content-Type"))
			assert.Equal(t, "private, max-age=3600", res.Header().Get("Cache-Control"))
			assert.Equal(t, "4", res.Header().Get("Content-Length"))
			if tc.method == http.MethodHead {
				assert.Empty(t, res.Body.Bytes())
			} else {
				assert.Equal(t, jpeg, res.Body.Bytes())
			}
		})
	}
}

func TestRedirectChecks(t *testing.T) {
	for _, location := range []string{
		"https://cdn-telegram.org.evil.example/file/test.jpg",
		"http://cdn-telegram.org/file/test.jpg",
		"https://cdn-telegram.org:8443/file/test.jpg",
		"https://cdn-telegram.org/private",
	} {
		req := httptest.NewRequest(http.MethodGet, location, nil)
		if checkRedirect(req, nil) == nil {
			t.Errorf("allowed redirect to %s", location)
		}
	}

	req := httptest.NewRequest(http.MethodGet, cdnImage, nil)
	req.Header.Set("Referer", cdnImage)
	if checkRedirect(req, make([]*http.Request, 3)) != nil || req.Header.Get("Referer") != "" {
		t.Fatal("expected third redirect to be allowed with no referer")
	}
	if checkRedirect(req, make([]*http.Request, 4)) == nil {
		t.Fatal("allowed fourth redirect")
	}
}

func TestPublicIP(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "169.254.169.254", "::1", "fc00::1", "::ffff:192.168.0.1", "64:ff9b::a00:1"} {
		if isPublic(netip.MustParseAddr(raw).Unmap()) {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "2606:4700::1"} {
		if !isPublic(netip.MustParseAddr(raw)) {
			t.Errorf("rejected %s", raw)
		}
	}
}

func TestProxyConfigAndRewrite(t *testing.T) {
	_, err := NewConfig("", "true")
	require.Error(t, err)

	config, err := NewConfig("https://feeds.example.org/tgfeed/", "true")
	require.NoError(t, err)
	endpoint, err := config.Endpoint(nil)
	require.NoError(t, err)
	assert.Equal(t, "https://feeds.example.org/tgfeed/telegram/image", endpoint)

	disabled, err := config.Endpoint([]string{"0"})
	require.NoError(t, err)
	assert.Empty(t, disabled)
	_, err = config.Endpoint([]string{"maybe"})
	require.Error(t, err)

	proxyURL, err := url.Parse(Rewrite(endpoint, cdnImage))
	require.NoError(t, err)
	assert.Equal(t, cdnImage, proxyURL.Query().Get("url"))
	external := strings.Replace(cdnImage, "cdn4.cdn-telegram.org", "example.org", 1)
	assert.Equal(t, external, Rewrite(endpoint, external))
}

func TestBusyImageHandler(t *testing.T) {
	handler := NewHandler()
	for range cap(handler.slots) {
		handler.slots <- struct{}{}
	}
	req := httptest.NewRequest(http.MethodGet, Route+"?url="+url.QueryEscape(cdnImage), nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", res.Code)
	}
}
