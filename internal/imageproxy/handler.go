package imageproxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"
)

const (
	maxImageSize = 10 * 1024 * 1024
	imageTimeout = 15 * time.Second
)

type Handler struct {
	client *http.Client
	slots  chan struct{}
}

func NewHandler() *Handler {
	// The configured outbound proxy is trusted to resolve CDN hostnames. For
	// direct connections, resolve and check the address before dialing it.
	proxied := http.DefaultTransport.(*http.Transport).Clone()
	direct := proxied.Clone()
	direct.Proxy = nil
	direct.DialContext = dialPublic

	client := &http.Client{
		Transport:     outboundTransport{direct: direct, proxied: proxied},
		CheckRedirect: checkRedirect,
	}

	return &Handler{client: client, slots: make(chan struct{}, 8)}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 3 || !allowedSource(req.URL) {
		return fmt.Errorf("image redirect denied")
	}
	req.Header.Del("Referer")
	return nil
}

type outboundTransport struct {
	direct  *http.Transport
	proxied *http.Transport
}

func (t outboundTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	proxy, err := http.ProxyFromEnvironment(req)
	if err != nil {
		return nil, err
	}
	if proxy != nil {
		return t.proxied.RoundTrip(req)
	}
	return t.direct.RoundTrip(req)
}

var reservedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var globalIPv6 = netip.MustParsePrefix("2000::/3")

func isPublic(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !globalIPv6.Contains(ip)) {
		return false
	}
	for _, network := range reservedNetworks {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

func dialPublic(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}

	dialer := net.Dialer{Timeout: 4 * time.Second}
	lastErr := fmt.Errorf("image host has no public address")
	for _, ip := range addrs {
		ip = ip.Unmap()
		if !isPublic(ip) {
			continue
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	source, err := parseSource(r.URL.Query().Get("url"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		http.Error(w, "Image proxy is busy", http.StatusServiceUnavailable)
		return
	}

	// HEAD uses the same validation as GET, including the image bytes.
	ctx, cancel := context.WithTimeout(r.Context(), imageTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.String(), nil)
	if err != nil {
		http.Error(w, "Invalid image URL", http.StatusBadRequest)
		return
	}

	image, status := h.fetch(req)
	if status != http.StatusOK {
		http.Error(w, http.StatusText(status), status)
		return
	}

	w.Header().Set("Content-Type", http.DetectContentType(image))
	w.Header().Set("Content-Length", strconv.Itoa(len(image)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodHead {
		_, _ = w.Write(image)
	}
}

func (h *Handler) fetch(req *http.Request) ([]byte, int) {
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, upstreamError(req.Context(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return nil, http.StatusNotFound
	}
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxImageSize {
		return nil, http.StatusBadGateway
	}

	image, err := io.ReadAll(io.LimitReader(resp.Body, maxImageSize+1))
	if err != nil {
		return nil, upstreamError(req.Context(), err)
	}
	if len(image) > maxImageSize {
		return nil, http.StatusBadGateway
	}

	switch http.DetectContentType(image) {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return image, http.StatusOK
	default:
		return nil, http.StatusBadGateway
	}
}

func upstreamError(ctx context.Context, err error) int {
	var netErr net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return http.StatusGatewayTimeout
	}
	return http.StatusBadGateway
}
