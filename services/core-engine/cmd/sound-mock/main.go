// sound-mock 是声音设计的联调服务：真实的任务库和流程，模拟的供应商和积分。
// 只监听 127.0.0.1，不连外网，不打进安装包。用法见 README.md。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"huahua-toolbox/core-engine/internal/soundgw"
	"huahua-toolbox/core-engine/internal/soundgw/soundmock"
)

func main() {
	port := flag.Int("port", 8799, "端口，0 表示随机")
	dir := flag.String("data", "", "数据目录；不填用临时目录，退出后删除")
	gen := flag.Duration("generate", 8*time.Second, "生成用时")
	split := flag.Duration("split", 5*time.Second, "拆分用时")
	genMode := flag.String("generate-result", "ok", "ok / reject / uncertain")
	splitMode := flag.String("split-result", "ok", "ok / reject / reject-once / uncertain")
	silent := flag.String("silent", "", "拆出来全静音的类，逗号分隔，例如 voice")
	balance := flag.Float64("balance", 1280, "每个账号的初始积分")
	discount := flag.Int64("discount-ppm", 1_000_000, "会员折扣，900000 表示九折")
	closed := flag.String("closed", "", "没开放的类，逗号分隔，例如 music,voice")
	flag.Parse()

	data := *dir
	if data == "" {
		tmp, err := os.MkdirTemp("", "sound-mock-")
		if err != nil {
			log.Fatal(err)
		}
		defer os.RemoveAll(tmp)
		data = tmp
	} else if err := os.MkdirAll(data, 0o700); err != nil {
		log.Fatal(err)
	}
	if err := serve(*port, soundmock.Options{Dir: data, Balance: int64(*balance * 1e6), DiscountPpm: *discount, ClosedKinds: kindList(*closed),
		Faults: soundmock.Faults{GenerateMs: gen.Milliseconds(), SplitMs: split.Milliseconds(), Generate: *genMode, Split: *splitMode, Silent: kindList(*silent)}}); err != nil {
		log.Print(err)
	}
}

func kindList(s string) (out []soundgw.Kind) {
	for _, k := range strings.Split(s, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, soundgw.Kind(k))
		}
	}
	return out
}

func serve(port int, o soundmock.Options) error {
	s, err := soundmock.New(o)
	if err != nil {
		return err
	}
	defer s.Close()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	fmt.Printf("声音设计联调服务：http://%s  数据目录：%s\n", ln.Addr(), o.Dir)
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		<-ctx.Done()
		stop, done := context.WithTimeout(context.Background(), 2*time.Second)
		defer done()
		_ = srv.Shutdown(stop)
	}()
	if err = srv.Serve(ln); errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
