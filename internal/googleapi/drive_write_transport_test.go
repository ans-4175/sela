package googleapi

import (
	"context"
	"net/http"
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
	if c.writeDriveHTTP.CheckRedirect == nil {
		t.Fatal("write redirects not blocked")
	}
}
