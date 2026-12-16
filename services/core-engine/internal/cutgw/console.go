package cutgw

import (
	_ "embed"
	"net/http"
)

//go:embed console/index.html
var consoleHTML []byte

//go:embed console/channels.html
var channelsHTML []byte

func Console(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.URL.Query().Get("view") == "routes" {
		w.Write(consoleHTML)
		return
	}
	w.Write(channelsHTML)
}
