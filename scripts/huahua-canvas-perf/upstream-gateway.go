// 上游原版的本机网关：托管 web/dist 静态产物，并把 /api 转发给上游后端。
// 作用等同上游 nginx.conf（静态资源强缓存、SPA 回退、反代），写法与 core-engine 托管花花画布的方式一致，
// 避免"网关不同"影响两边对比。只供 HC-25 性能对照使用。
package main

import (
	"flag"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18891", "")
	backend := flag.String("backend", "http://127.0.0.1:18890", "")
	root := flag.String("root", "", "上游 web/dist")
	flag.Parse()
	target, err := url.Parse(*backend)
	if err != nil {
		log.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = 50 * time.Millisecond
	http.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Forwarded-Host", r.Host)
		proxy.ServeHTTP(w, r)
	})
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/")
		if rel != "" && !strings.Contains(rel, "..") {
			file := filepath.Join(*root, filepath.FromSlash(rel))
			if info, err := os.Stat(file); err == nil && !info.IsDir() {
				if strings.HasPrefix(rel, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFile(w, r, file)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(*root, "index.html"))
	})
	log.Fatal(http.ListenAndServe(*addr, nil))
}
