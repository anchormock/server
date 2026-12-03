// Package sep1 serves the SEP-1 stellar.toml that advertises the mock anchor's
// endpoints and signing key, so a wallet can discover everything else from the
// home domain just as it would with a real anchor.
package sep1

import (
	"fmt"
	"net/http"
	"strings"
)

// Config holds the values rendered into the stellar.toml.
type Config struct {
	Network             string
	SigningKey          string
	WebAuthEndpoint     string
	TransferServerSEP24 string
	KYCServer           string
	DirectPaymentServer string
	AssetCode           string
	AssetIssuer         string
}

// Handler renders the stellar.toml document on each request. It is rebuilt per
// request so it always reflects the live config, which is cheap at mock scale.
func Handler(c Config) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = fmt.Fprint(w, render(c))
	}
}

func render(c Config) string {
	var b strings.Builder
	fmt.Fprintf(&b, "VERSION=\"2.0.0\"\n")
	fmt.Fprintf(&b, "NETWORK_PASSPHRASE=%q\n", c.Network)
	fmt.Fprintf(&b, "SIGNING_KEY=%q\n", c.SigningKey)
	fmt.Fprintf(&b, "WEB_AUTH_ENDPOINT=%q\n", c.WebAuthEndpoint)
	fmt.Fprintf(&b, "TRANSFER_SERVER_SEP0024=%q\n", c.TransferServerSEP24)
	fmt.Fprintf(&b, "KYC_SERVER=%q\n", c.KYCServer)
	if c.DirectPaymentServer != "" {
		fmt.Fprintf(&b, "DIRECT_PAYMENT_SERVER=%q\n", c.DirectPaymentServer)
	}
	fmt.Fprintf(&b, "\n[[CURRENCIES]]\n")
	fmt.Fprintf(&b, "code=%q\n", c.AssetCode)
	fmt.Fprintf(&b, "issuer=%q\n", c.AssetIssuer)
	fmt.Fprintf(&b, "is_asset_anchored=true\n")
	fmt.Fprintf(&b, "status=\"test\"\n")
	return b.String()
}
