// cut-engine 是花花剪辑（HuahuaCut）的本机引擎进程。
//
//	cut-engine [--data DIR] [--addr 127.0.0.1:18688] [--ui DIR] [--watch-stdin]   启动引擎
//	cut-engine mcp-stdio                                                       stdio MCP 桥接（给编程工具用）
//	cut-engine speech ...                                                      本机语音识别：安装、做离线包、查看状态
//	cut-engine mcp-config                                                      打印各编程工具的 MCP 配置
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"huahua-toolbox/core-engine/internal/cut"
)

var version = "6.9.34"

func defaultDataDir() string {
	if v := os.Getenv("HUAHUA_CUT_DATA"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			return filepath.Join(la, "HuahuaCut")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".huahua-cut")
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mcp-stdio":
			os.Exit(runStdio(defaultDataDir()))
		case "speech":
			os.Exit(runSpeech(os.Args[2:]))
		case "mcp-config":
			printConfig(defaultDataDir())
			return
		}
	}
	dataDir := flag.String("data", defaultDataDir(), "数据目录")
	addr := flag.String("addr", "127.0.0.1:18688", "监听地址（端口被占用时自动换随机端口）")
	uiDir := flag.String("ui", "", "界面静态文件目录（apps/huahua-cut-ui/dist）")
	watchStdin := flag.Bool("watch-stdin", false, "标准输入关闭时退出（宿主进程退出时不留孤儿进程）")
	flag.Parse()

	if err := os.MkdirAll(*dataDir, 0o755); err != nil {
		log.Fatalf("数据目录不可写: %v", err)
	}
	token := loadToken(*dataDir)
	eng, err := cut.NewEngine(*dataDir, version)
	if err != nil {
		log.Fatalf("引擎初始化失败: %v", err)
	}
	eng.DisableLinkage()
	eng.RegisterLocalServices()
	eng.AutoAnalyze = true
	if *uiDir != "" {
		eng.ExpectUI(6 * time.Second)
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		host, _, _ := net.SplitHostPort(*addr)
		if host == "" {
			host = "127.0.0.1"
		}
		ln, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
		if err != nil {
			log.Fatalf("监听失败: %v", err)
		}
	}
	url := "http://" + ln.Addr().String()
	srv := cut.NewServer(eng, token, *uiDir)
	srv.URL = url
	lanes := openLanes(srv)
	info := cut.EngineInfo{URL: url, Token: token, PID: os.Getpid()}
	b, _ := json.MarshalIndent(info, "", "  ")
	infoPath := filepath.Join(*dataDir, "engine.json")
	_ = os.WriteFile(infoPath, b, 0o600)
	// 宿主从标准输出读取这一行得到地址
	fmt.Printf("HUAHUA_CUT_READY %s\n", url)
	log.Printf("花花剪辑引擎 %s 已启动：%s（MCP: %s/mcp）", version, url, url)

	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	stop := make(chan struct{}, 1)
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		stop <- struct{}{}
	}()
	if *watchStdin {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop <- struct{}{}
		}()
	}
	go func() {
		<-stop
		eng.StopQuiet()
		eng.StopPlayJobs("")
		for _, l := range lanes {
			_ = l.Close()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = os.Remove(infoPath)
		_ = hs.Shutdown(ctx)
	}()
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// openLanes 多开几个只读素材的端口。开不了不影响使用，界面会退回主端口。
func openLanes(srv *cut.Server) []*http.Server {
	var out []*http.Server
	for range 4 { // 三个给视频和声音，一个给首页封面
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			break
		}
		hs := &http.Server{Handler: srv.LaneHandler(), ReadHeaderTimeout: 10 * time.Second}
		out = append(out, hs)
		srv.Lanes = append(srv.Lanes, "http://"+ln.Addr().String())
		go func() { _ = hs.Serve(ln) }()
	}
	return out
}

func loadToken(dataDir string) string {
	p := filepath.Join(dataDir, "mcp-token")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b))
	}
	var r [24]byte
	_, _ = rand.Read(r[:])
	t := hex.EncodeToString(r[:])
	_ = os.WriteFile(p, []byte(t), 0o600)
	return t
}

func readInfo(dataDir string) (*cut.EngineInfo, error) {
	b, err := os.ReadFile(filepath.Join(dataDir, "engine.json"))
	if err != nil {
		return nil, cut.ErrNoEngine
	}
	var i cut.EngineInfo
	if err := json.Unmarshal(b, &i); err != nil || i.URL == "" {
		return nil, cut.ErrNoEngine
	}
	return &i, nil
}

// runStdio：把 stdin 上逐行的 JSON-RPC 转发到正在运行的引擎，响应写回 stdout。
// 编程工具这样配置即可：command = cut-engine.exe，args = ["mcp-stdio"]。
// 连着发来的几个修改按先后送进引擎的队列，不等前一个演示完，互不影响的由几个光标一起做；
// 其他请求（如读时间线）仍等前面的都返回以后再送，看到的才是改完的样子。
func runStdio(dataDir string) int { return bridgeStdio(dataDir, os.Stdin, os.Stdout) }

func bridgeStdio(dataDir string, stdin io.Reader, stdout io.Writer) int {
	in := bufio.NewReaderSize(stdin, 1<<20)
	client := &http.Client{Timeout: 10 * time.Minute}
	session := ""
	var out sync.Mutex
	write := func(b []byte) {
		out.Lock()
		defer out.Unlock()
		_, _ = stdout.Write(append(bytes.TrimSpace(b), '\n'))
	}
	var pending sync.WaitGroup
	var open sync.Map // 请求 id → 取消
	for {
		line, err := in.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var probe struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params struct {
					Name      string          `json:"name"`
					RequestID json.RawMessage `json:"requestId"`
				} `json:"params"`
			}
			_ = json.Unmarshal(line, &probe)
			if probe.Method == "notifications/cancelled" {
				if stop, ok := open.Load(string(probe.Params.RequestID)); ok {
					stop.(context.CancelFunc)()
				}
			}
			if probe.Method != "tools/call" || !cut.MCPConcurrent(probe.Params.Name) {
				if probe.Method != "ping" && probe.Method != "notifications/cancelled" {
					pending.Wait()
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			id := string(probe.ID)
			open.Store(id, cancel)
			body, ferr := forward(ctx, client, dataDir, &session, line) // 收到响应头就返回
			pending.Add(1)
			answer := func() {
				defer pending.Done()
				defer cancel()
				defer open.Delete(id)
				var resp []byte
				if ferr == nil {
					resp, ferr = body()
				}
				if ctx.Err() != nil {
					return // 客户端已经取消，不用再回
				}
				if ferr != nil {
					if len(probe.ID) > 0 {
						eb, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": probe.ID, "error": map[string]any{"code": -32000, "message": ferr.Error()}})
						write(eb)
					}
				} else if len(bytes.TrimSpace(resp)) > 0 {
					write(resp)
				}
			}
			go answer()
		}
		if err != nil {
			pending.Wait()
			return 0
		}
	}
}

func forward(ctx context.Context, client *http.Client, dataDir string, session *string, body []byte) (func() ([]byte, error), error) {
	info, err := readInfo(dataDir)
	if err != nil {
		return nil, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, info.MCPURL(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+info.Token)
	req.Header.Set(cut.BridgeHeader, "1")
	if *session != "" {
		req.Header.Set("Mcp-Session-Id", *session)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, cut.ErrNoEngine
	}
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		*session = sid
	}
	return func() ([]byte, error) {
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		switch {
		case resp.StatusCode == http.StatusAccepted:
			return nil, nil
		case resp.StatusCode != 200:
			return nil, fmt.Errorf("花花剪辑返回 %d", resp.StatusCode)
		case err != nil || len(bytes.TrimSpace(b)) == 0:
			return nil, errors.New("花花剪辑中途断开了，请重新打开后用 get_project 核对时间线")
		}
		return b, nil
	}, nil
}

func printConfig(dataDir string) {
	exe, _ := os.Executable()
	info, err := readInfo(dataDir)
	url, token := "http://127.0.0.1:18688/mcp", "<先打开花花剪辑>"
	if err == nil {
		url, token = info.MCPURL(), info.Token
	}
	cfg := map[string]any{
		"stdio":      map[string]any{"mcpServers": map[string]any{"huahua-cut": map[string]any{"command": exe, "args": []string{"mcp-stdio"}}}},
		"http":       map[string]any{"mcpServers": map[string]any{"huahua-cut": map[string]any{"type": "http", "url": url, "headers": map[string]string{"Authorization": "Bearer " + token}}}},
		"claudeCode": fmt.Sprintf("claude mcp add huahua-cut -- \"%s\" mcp-stdio", exe),
		"codex":      fmt.Sprintf("[mcp_servers.huahua-cut]\ncommand = %q\nargs = [\"mcp-stdio\"]", exe),
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	fmt.Println(string(b))
}
