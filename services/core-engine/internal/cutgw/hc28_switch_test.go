package cutgw

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"testing"
	"time"
)

// HC-28：上游还在处理时站长切换收费。开始时免费的不补扣；开始时收费、后来关掉的，不多扣。
func TestHC28ToggleDuringTranscription(t *testing.T) {
	for _, billing := range []bool{false, true} {
		e := newEnv(t)
		e.mem.SetFirstMonthFreeNoPoints(!billing)
		e.wait = make(chan struct{})
		start := e.balance()
		done := make(chan int, 1)
		go func() {
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			fw, _ := mw.CreateFormFile("file", "a.wav")
			_, _ = fw.Write([]byte("RIFFfake"))
			_ = mw.WriteField("model", "asr.pro")
			_ = mw.WriteField("duration", "30") // 实际 150 秒，结算时会走补扣
			_ = mw.Close()
			req, _ := http.NewRequest("POST", e.srv.URL+Prefix+"/v1/audio/transcriptions", &buf)
			req.Header.Set("Authorization", "Bearer alice")
			req.Header.Set("Content-Type", mw.FormDataContentType())
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				done <- 0
				return
			}
			_ = resp.Body.Close()
			done <- resp.StatusCode
		}()
		reserved := func() bool {
			_, _, ledgers, _ := e.mem.GetState("alice")
			for _, l := range ledgers {
				if l.Type == "reserve" {
					return true
				}
			}
			return false
		}
		for deadline := time.Now().Add(5 * time.Second); !reserved(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("没有等到冻结")
			}
		}
		e.mem.SetFirstMonthFreeNoPoints(billing)
		close(e.wait)
		if code := <-done; code != 200 {
			t.Fatalf("HTTP %d", code)
		}
		charged := start - e.balance()
		if !billing && charged != 0 {
			t.Fatalf("开始时免费，不应补扣，实扣 %v", charged)
		}
		if billing && (charged <= 0 || charged > 0.9+1e-6) {
			t.Fatalf("开始时收费，应扣冻结部分且不超过全价，实扣 %v", charged)
		}
		if st, _, _, _ := e.mem.GetState("alice"); st.ReservedMicros != 0 {
			t.Fatalf("留有冻结 %d", st.ReservedMicros)
		}
	}
}
