package googleapi

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/oauth2"
)

func TestDriveProductionWriteTransportDisablesReuseAndHTTP2(t *testing.T) {
	c, err := New(context.Background(), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "SYNTHETIC"}))
	if err != nil {
		t.Fatal(err)
	}
	bounded, ok := c.writeDriveHTTP.Transport.(boundedReadTransport)
	if !ok {
		t.Fatal("write response is not bounded")
	}
	auth, ok := bounded.base.(*oauth2.Transport)
	if !ok {
		t.Fatal("write transport has no guarded token source")
	}
	base, ok := auth.Base.(*http.Transport)
	if !ok || !base.DisableKeepAlives || base.ForceAttemptHTTP2 || base.TLSNextProto == nil || len(base.TLSNextProto) != 0 || base.Protocols == nil || !base.Protocols.HTTP1() || base.Protocols.HTTP2() || base.Protocols.UnencryptedHTTP2() {
		t.Fatal("write transport can reuse connections or negotiate HTTP/2")
	}
	if base.TLSClientConfig == nil || len(base.TLSClientConfig.NextProtos) != 1 || base.TLSClientConfig.NextProtos[0] != "http/1.1" {
		t.Fatal("write TLS ALPN not restricted to HTTP/1.1")
	}
	if c.writeDriveHTTP.CheckRedirect == nil {
		t.Fatal("write redirects not blocked")
	}
}

func TestDriveWriteTLSNegotiatesHTTP1OnFreshConnections(t *testing.T) {
	var connections, requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); fmt.Fprintf(w, "%s", r.Proto) }))
	server.EnableHTTP2 = true
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.StartTLS()
	defer server.Close()
	original := http.DefaultTransport
	base := server.Client().Transport.(*http.Transport).Clone()
	base.TLSClientConfig.NextProtos = []string{"h2", "http/1.1"}
	http.DefaultTransport = base
	t.Cleanup(func() { http.DefaultTransport = original })
	c, err := New(context.Background(), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "synthetic-token"}))
	if err != nil {
		t.Fatal(err)
	}
	if base.TLSClientConfig.NextProtos[0] != "h2" {
		t.Fatal("mutated original TLS configuration")
	}
	for i := 0; i < 2; i++ {
		req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("synthetic"))
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.writeDriveHTTP.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.Proto != "HTTP/1.1" || string(body) != "HTTP/1.1" {
			t.Fatalf("unexpected TLS protocol: %s %q %v", res.Proto, body, err)
		}
	}
	if requests.Load() != 2 || connections.Load() != 2 {
		t.Fatalf("expected two fresh connections, got %d requests, %d connections", requests.Load(), connections.Load())
	}
}
