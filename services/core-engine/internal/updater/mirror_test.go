package updater

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPublicMirrorValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("credentials leaked")
		}
		w.Write([]byte("data"))
	}))
	defer srv.Close()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("data")))
	for _, tc := range []struct {
		size int64
		hash string
		ok   bool
	}{{4, digest, true}, {4, "bad", false}, {5, digest, false}} {
		got := tryMirror(context.Background(), srv.Client(), srv.URL, tc.size, tc.hash, func(b []byte) error { return nil })
		if got != tc.ok {
			t.Fatal(tc)
		}
	}
}
