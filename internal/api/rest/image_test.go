package rest

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nDmitry/tgfeed/internal/imageproxy"
)

func TestImageRouteIPFilter(t *testing.T) {
	images, err := imageproxy.NewConfig("https://feeds.example.org", "false")
	if err != nil {
		t.Fatal(err)
	}
	filter, err := NewFirewall("192.0.2.1", false)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(nil, nil, nil, filter, "8080", false, images)
	handler := IPFilterMiddleware(filter, false)(server.mux)
	for _, tc := range []struct {
		addr string
		want int
	}{
		{"192.0.2.2:45678", http.StatusForbidden},
		{"192.0.2.1:45678", http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodHead, imageproxy.Route, nil)
		req.RemoteAddr = tc.addr
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Errorf("address %s returned %d, want %d", tc.addr, res.Code, tc.want)
		}
	}
}
