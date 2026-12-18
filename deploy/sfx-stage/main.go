package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func secret(name string) string {
	data, err := os.ReadFile("/run/secrets/" + name)
	v := strings.TrimSpace(string(data))
	if err != nil || len(v) == 0 || len(v) > 4096 || strings.IndexFunc(v, func(c rune) bool { return c < 33 || c > 126 }) != -1 {
		log.Fatal("invalid secret file: ", name)
	}
	return v
}
func main() {
	bucket := os.Getenv("CUT_SFX_STAGE_BUCKET")
	token := secret("stage_token")
	expires, err := strconv.ParseInt(os.Getenv("STAGE_TOKEN_EXPIRES_UNIX"), 10, 64)
	if err != nil || expires <= 0 || !regexp.MustCompile("^[a-zA-Z0-9_-]{43,256}$").MatchString(token) {
		log.Fatal("invalid bearer credential or expiry")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		log.Fatal("ffprobe unavailable")
	}
	store, err := newStore(bucket, secret("tos_ak"), secret("tos_sk"), storageTransport())
	if err != nil {
		log.Fatal("invalid private bucket configuration")
	}
	s := newStage(store, bucket, token, expires)
	if expires <= time.Now().Unix() {
		log.Print("staging token expired, cleanup only")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	s.scan(ctx)
	s.clean(ctx)
	go every(ctx, 30*time.Second, s.scan)
	go every(ctx, time.Second, s.clean)
	server := http.Server{Addr: ":8443", Handler: s, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 80 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		ErrorLog: log.New(io.Discard, "", 0)}
	stopped := make(chan struct{})
	go func() {
		<-ctx.Done()
		drain, done := context.WithTimeout(context.Background(), 65*time.Second)
		defer done()
		_ = server.Shutdown(drain)
		close(stopped)
	}()
	if err = server.ListenAndServeTLS("/run/secrets/stage_cert", "/run/secrets/stage_key"); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("cannot start staging TLS listener")
	}
	<-stopped
}
func every(ctx context.Context, period time.Duration, run func(context.Context)) {
	tick := time.NewTicker(period)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			run(ctx)
		}
	}
}
