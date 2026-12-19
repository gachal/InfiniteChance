package canvastask_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gachal/InfiniteChance/internal/canvastask"
)

// 98 号票调用方付费:WithKey 的克隆带调用方 key 上送,原 client 不受影响,
// 两者共用同一个 HTTP client。
func TestClientWithKeyCallsAsTheCaller(t *testing.T) {
	var saw [2]string
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saw[n.Add(1)-1] = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"created":1,"data":[{"url":"https://vendor.example/x.png"}]}`))
	}))
	defer srv.Close()

	service := canvastask.NewClient(srv.URL, "sk-service")
	caller := service.WithKey("sk-caller")
	if service.Key != "sk-service" {
		t.Fatalf("WithKey 不得改动原 client, Key = %q", service.Key)
	}
	if caller.HTTP != service.HTTP || caller.BaseURL != service.BaseURL {
		t.Fatal("WithKey 应共用 HTTP client 与 BaseURL")
	}
	req := canvastask.ImageRequest{Model: "m", Prompt: "p"}
	if _, err := caller.GenerateImage(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GenerateImage(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if saw[0] != "Bearer sk-caller" || saw[1] != "Bearer sk-service" {
		t.Fatalf("Authorization 序列 = %v, want [Bearer sk-caller, Bearer sk-service]", saw)
	}
}
