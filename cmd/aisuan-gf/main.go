// aisuan-gf 是基于 GoFrame (gogf/gf/v2) 的 AISUAN 交付服务端演示入口。
//
// 它复用 internal/server 的 SQLite 持久层，用 ghttp 重写 HTTP API，并内嵌一套
// 重设计的后台管理前端。用法：
//
//	aisuan-gf --listen :8080 --data-dir /tmp/aisuan-demo --seed
package main

import (
	"flag"
	"log"

	"aisuan/internal/gfserver"
	"aisuan/internal/server"
)

func main() {
	listen := flag.String("listen", ":8080", "HTTP 监听地址")
	dataDir := flag.String("data-dir", "/var/lib/aisuan-server", "数据目录（SQLite）")
	seed := flag.Bool("seed", false, "库为空时写入演示种子数据（仅用于界面展示）")
	flag.Parse()

	store, err := server.OpenStore(*dataDir)
	if err != nil {
		log.Fatalf("打开存储失败: %v", err)
	}
	defer store.Close()

	s := gfserver.New(store, gfserver.Config{
		Listen:  *listen,
		DataDir: *dataDir,
	}, *seed)

	if err := s.Run(); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}
