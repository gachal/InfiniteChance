package agentapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gachal/InfiniteChance/internal/apierr"
)

func TestRawForwardCarriesCallerKeyAndReturnsVerbatim(t *testing.T) {
	var hits atomic.Int32
	var gotMethod, gotPath, gotAuth, gotSource, gotType string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotMethod, gotPath = r.Method, r.URL.Path
		gotAuth, gotSource, gotType = r.Header.Get("Authorization"),
			r.Header.Get("X-InfiniteChance-Source"), r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired) // 网关的错误体原样带回
		w.Write([]byte(`{"error":{"message":"余额不足","type":"insufficient_quota","code":"insufficient_quota"}}`))
	}))
	defer srv.Close()

	p := newRawProxy(srv.URL + "/")
	resp, err := p.forward(context.Background(), "sk-caller", http.MethodPost, "images/generations",
		"agent=7 via=raw", []byte(`{"model":"m","prompt":"p"}`), "application/json")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusPaymentRequired || string(resp.Body) != `{"error":{"message":"余额不足","type":"insufficient_quota","code":"insufficient_quota"}}` {
		t.Fatalf("应答被改写: %d %s", resp.Status, resp.Body)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/images/generations" {
		t.Fatalf("method/path = %s %s", gotMethod, gotPath)
	}
	if gotAuth != "Bearer sk-caller" || gotSource != "agent=7 via=raw" || gotType != "application/json" {
		t.Fatalf("headers = %q %q %q", gotAuth, gotSource, gotType)
	}
	if string(gotBody) != `{"model":"m","prompt":"p"}` {
		t.Fatalf("body 被改写: %s", gotBody)
	}
	if hits.Load() != 1 {
		t.Fatalf("透传不得重试,hits = %d", hits.Load())
	}
}

func TestRawForwardSurfacesTransportFailureWithoutRetrying(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	p := newRawProxy(srv.URL)
	srv.Close() // 立刻关掉:下面的请求是连接失败,透传只报一次 502,不重试。
	_, err := p.forward(context.Background(), "sk-caller", http.MethodGet, "videos/tasks/vt_x", "", nil, "")
	var e *apierr.Error
	if !errors.As(err, &e) || e.Status != http.StatusBadGateway || e.Code != "gateway_unreachable" {
		t.Fatalf("err = %v, want 502 gateway_unreachable", err)
	}
}

func TestRawForwardWithoutGatewayIsUnconfigured(t *testing.T) {
	var p *rawProxy
	if _, err := p.forward(context.Background(), "sk", http.MethodGet, "models", "", nil, ""); err != ErrGatewayUnconfigured {
		t.Fatalf("err = %v, want ErrGatewayUnconfigured", err)
	}
	if _, err := newRawProxy("").forward(context.Background(), "sk", http.MethodGet, "models", "", nil, ""); err != ErrGatewayUnconfigured {
		t.Fatalf("空 BaseURL err = %v, want ErrGatewayUnconfigured", err)
	}
}
