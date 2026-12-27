package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// 第一次请求直接断开连接，之后正常返回。
func dropFirst(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{"code":200,"data":{}}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGetRetriesDroppedConnectionOnce(t *testing.T) {
	var hits atomic.Int32
	c := New(dropFirst(t, &hits).URL, "", InvocationPipe)
	if err := c.do(context.Background(), http.MethodGet, "/x", nil, nil, nil); err != nil {
		t.Fatalf("读取请求应重试成功: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("请求次数 = %d，应为 2", hits.Load())
	}
}

func TestPostDoesNotRetry(t *testing.T) {
	var hits atomic.Int32
	c := New(dropFirst(t, &hits).URL, "", InvocationPipe)
	if err := c.do(context.Background(), http.MethodPost, "/x", nil, map[string]string{"a": "b"}, nil); err == nil {
		t.Fatal("写入请求不应重试")
	}
	if hits.Load() != 1 {
		t.Fatalf("请求次数 = %d，应为 1", hits.Load())
	}
}

func TestCanceledRequestDoesNotRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if retryable(ctx, context.Canceled) {
		t.Fatal("已取消的请求不应重试")
	}
	if retryable(context.Background(), context.DeadlineExceeded) {
		t.Fatal("超时不应重试")
	}
}
