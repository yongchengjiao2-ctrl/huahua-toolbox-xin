package chatarchive

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func TestAppendQueryDedupeMoveClear(t *testing.T) {
	data := t.TempDir()
	s := New(data)
	n, err := s.Append("usr_a", []json.RawMessage{
		raw(`{"id":"m1","channelId":"dm:a|b","seqId":1,"text":"你好"}`),
		raw(`{"id":"m2","channelId":"dm:a|b","seqId":2,"text":"在吗"}`),
		raw(`{"id":"m1","channelId":"dm:a|b","seqId":1,"text":"你好"}`),
	}, nil)
	if err != nil || n != 2 {
		t.Fatalf("append n=%d err=%v", n, err)
	}
	if n, _ := s.Append("usr_a", []json.RawMessage{raw(`{"id":"m2","channelId":"dm:a|b","seqId":2}`)}, nil); n != 0 {
		t.Fatalf("dedupe failed: %d", n)
	}
	got, _, _ := s.Query("usr_a", "dm:a|b", 0, 10)
	if len(got) != 2 {
		t.Fatalf("query %d", len(got))
	}
	older, _, _ := s.Query("usr_a", "dm:a|b", 2, 10)
	if len(older) != 1 {
		t.Fatalf("beforeSeq %d", len(older))
	}
	if err := s.Recall("usr_a", raw(`{"id":"m2","channelId":"dm:a|b","seqId":2,"recalled":true,"text":""}`)); err != nil {
		t.Fatal(err)
	}
	got, _, _ = s.Query("usr_a", "dm:a|b", 0, 10)
	var last map[string]any
	_ = json.Unmarshal(got[1], &last)
	if last["recalled"] != true {
		t.Fatalf("recall not applied: %v", last)
	}

	// 搬到用户自选位置：放进专用子文件夹，旧位置清空，新实例能读到
	pick := t.TempDir()
	keep := filepath.Join(pick, "用户自己的文件.txt")
	_ = os.WriteFile(keep, []byte("x"), 0o600)
	info, err := s.SetDir(pick)
	if err != nil {
		t.Fatal(err)
	}
	if info.Dir != filepath.Join(pick, FolderName) || info.MessageCount != 2 {
		t.Fatalf("info %+v", info)
	}
	if _, err := os.Stat(filepath.Join(data, "chat_archive", "usr_a")); !os.IsNotExist(err) {
		t.Fatalf("old location not moved")
	}
	s2 := New(data)
	if s2.Dir() != info.Dir {
		t.Fatalf("dir not persisted: %s", s2.Dir())
	}
	if got, _, _ := s2.Query("usr_a", "dm:a|b", 0, 10); len(got) != 2 {
		t.Fatalf("moved query %d", len(got))
	}

	// 清除：记录没了，用户自己的文件还在
	if err := s2.Clear(""); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s2.Query("usr_a", "dm:a|b", 0, 10); len(got) != 0 {
		t.Fatalf("clear left %d", len(got))
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("clear touched user files: %v", err)
	}
}

func TestMediaIsCopiedLocally(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte("PNGDATA"))
	}))
	defer srv.Close()
	s := New(t.TempDir())
	_, err := s.Append("usr_a", []json.RawMessage{raw(`{"id":"m1","channelId":"group:x","seqId":1,"mediaUrl":"/api/v1/chat/media/med_abc123.png"}`)}, &MediaSource{Base: srv.URL, Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if p := s.MediaPath("usr_a", "med_abc123.png"); p != "" {
			b, _ := os.ReadFile(p)
			if string(b) == "PNGDATA" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("media not copied")
}
