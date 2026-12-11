package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMihomoConnectionsReuse(t *testing.T) {
	for _, size := range []int{32, 512} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			addresses := make(chan string, 2)
			core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				addresses <- r.RemoteAddr
				fmt.Fprintf(w, "%*s\n", size, "{}")
			}))
			defer core.Close()
			controller := &mihomoController{BaseURL: core.URL}
			for range 2 {
				if err := fetchMihomoConnections(context.Background(), core.Client(), controller, mihomoConnSnapshot{}, &mihomoConnSnapshot{}); err != nil {
					t.Fatal(err)
				}
			}
			first := <-addresses
			if first != <-addresses {
				t.Fatalf("两次请求使用了不同连接，正文 %d 字节", size)
			}
			for range 2 {
				recorder := httptest.NewRecorder()
				newMihomoFlowSampler().serve(context.Background(), recorder, core.Client(), controller)
				if recorder.Code != http.StatusOK || first != <-addresses {
					t.Fatal("流量采样没有复用连接")
				}
			}
		})
	}
}
