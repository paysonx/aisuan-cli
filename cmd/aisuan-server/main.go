// aisuan-server 是 AISUAN 交付工具链的内网 Web 服务端（基础版）：
// 接收被测机心跳上报与证据包，提供机器列表/详情页面、网页 SSH 终端、远程执行、
// SFTP 文件管理与报告归档下载。服务端不做自动判定，只负责交付过程的数据与通道。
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
	"syscall"
	"time"

	"aisuan/internal/server"
)

func main() {
	fs := flag.NewFlagSet("aisuan-server", flag.ExitOnError)
	listen := fs.String("listen", ":8080", "HTTP 监听地址（默认 :8080）")
	dataDir := fs.String("data-dir", "/var/lib/aisuan-server", "数据目录，存放 SQLite 数据库与报告归档（默认 /var/lib/aisuan-server）")
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintln(out, "aisuan-server — AISUAN 交付服务端（内网基础版）")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "用法：")
		fmt.Fprintln(out, "  aisuan-server [--listen :8080] [--data-dir /var/lib/aisuan-server]")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "选项：")
		fs.PrintDefaults()
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "示例：")
		fmt.Fprintln(out, "  aisuan-server --listen :8080 --data-dir ./data")
		fmt.Fprintln(out, "  curl -X POST http://127.0.0.1:8080/api/v1/beacon -H 'Content-Type: application/json' -d '{...}'")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "安全提示：本服务无鉴权，仅用于可信内网；SSH 凭据保存在数据目录的 SQLite 中（目录权限 0700）。")
	}
	fs.Parse(os.Args[1:])

	if err := run(*listen, *dataDir); err != nil {
		log.Printf("aisuan-server 退出：%v", err)
		os.Exit(1)
	}
}

func run(listen, dataDir string) error {
	store, err := server.OpenStore(dataDir)
	if err != nil {
		return fmt.Errorf("初始化数据目录失败: %w", err)
	}
	defer store.Close()

	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("监听 %s 失败: %w", listen, err)
	}

	httpSrv := &http.Server{
		Handler:           server.New(store, nil).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// 不设置 WriteTimeout：WebSocket 长连接、文件上传下载与证据包推送可能持续很久。
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()

	log.Printf("aisuan-server 启动：监听 %s，数据目录 %s", ln.Addr().String(), dataDir)
	log.Printf("Web 界面：http://%s/ （无鉴权，仅限可信内网使用）", displayAddr(ln.Addr()))

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("HTTP 服务异常退出: %w", err)
		}
		return nil
	case <-ctx.Done():
		stop()
		log.Printf("收到退出信号，正在优雅关闭（最多等待 10 秒）…")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Printf("优雅关闭超时，强制关闭: %v", err)
			_ = httpSrv.Close()
		}
		<-serveErr
		log.Printf("aisuan-server 已退出")
		return nil
	}
}

// displayAddr 将监听地址转换为方便访问的主机形式（0.0.0.0/:port → 127.0.0.1:port）。
func displayAddr(addr net.Addr) string {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	if host == "" || host == "::" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}
