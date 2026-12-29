package cut

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFix17Balance(t *testing.T) {
	for _, v := range []struct {
		body string
		want float64
	}{
		{`{"micros":100000000,"points":0,"userId":"one"}`, 100}, {`{"points":0}`, 0}, {`{"points":0.000001}`, 0.000001}, {`{}`, -1}, {`{"points":null}`, -1}, {`{"points":-1}`, -1}, {`{"points":99,"userId":"two"}`, -1}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, v.body) }))
		h := &AIHub{e: &Engine{cloudFixture: true, Hub: NewHub(), DataDir: t.TempDir()}, CloudURL: srv.URL, CloudTok: "fixture", cloudUser: &CloudUser{ID: "one"}, cloudClient: srv.Client()}
		st := h.CloudStatus(context.Background())
		if v.want < 0 && st.Balance != nil || v.want >= 0 && (st.Balance == nil || *st.Balance != v.want) {
			t.Fatal(v, st)
		}
		srv.Close()
		st = h.CloudStatus(context.Background())
		if st.Balance != nil || st.Error == "" {
			t.Fatal("offline", st)
		}
	}
}
