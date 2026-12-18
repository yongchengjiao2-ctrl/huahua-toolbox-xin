package cutgw

import (
	_ "embed"
	"net/http"
	"net/url"
)

//go:embed console/channels.html
var channelsHTML []byte

func Console(w http.ResponseWriter, r *http.Request) {
	// Keep standalone and ambiguous query strings unframeable. CSP checks
	// the entire ancestor chain, even without Fetch Metadata headers.
	q, err := url.ParseQuery(r.URL.RawQuery)
	embed := err == nil && len(q["embed"]) == 1 && q.Get("embed") == "1"
	ancestors, frames := "'none'", "DENY"
	dest, site := r.Header.Get("Sec-Fetch-Dest"), r.Header.Get("Sec-Fetch-Site")
	foreignFrame := (dest == "iframe" || dest == "frame") && (site == "cross-site" || site == "same-site")
	if embed && !foreignFrame {
		ancestors, frames = "'self'", "SAMEORIGIN"
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-ancestors "+ancestors+"; base-uri 'none'; form-action 'none'")
	w.Header().Set("X-Frame-Options", frames)
	w.Header().Set("Referrer-Policy", "no-referrer")
	if foreignFrame {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(channelsHTML)
}
