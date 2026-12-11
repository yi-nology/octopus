// Package main 是 demo 的本地接收终端：模拟一个 IM 平台 webhook，
// 打印 octopus 投递过来的每一条消息。
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
)

var mu sync.Mutex
var count int

func main() {
	addr := os.Getenv("DEMO_RECV_ADDR")
	if addr == "" {
		addr = ":19990"
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		mu.Lock()
		count++
		n := count
		mu.Unlock()
		fmt.Printf("── #%d %s %s\n%s\n", n, r.Method, r.URL.Path, string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	log.Printf("demo receiver listening on %s", addr)
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatal(err)
	}
}
