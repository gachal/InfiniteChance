package apierr_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/gachal/InfiniteChance/internal/apierr"
)

// 服务函数带回的 *Error 与同名 gin 助手必须逐字节同响应 —— 两个传输面
// (JWT 面直接写、Agent 面经服务函数转手)对同一失败不能有两种形状。
func TestRespondMatchesGinHelpers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name string
		err  error
		want func(c *gin.Context)
	}{
		{"bad request", apierr.BadRequest("prompt 不能为空"), func(c *gin.Context) {
			apierr.InvalidRequest(c, "prompt 不能为空")
		}},
		{"not found", apierr.NotFoundErr("画布不存在"), func(c *gin.Context) {
			apierr.NotFound(c, "画布不存在")
		}},
		{"conflict", apierr.ConflictErr("task_not_retryable", "只有失败的任务可以重试"), func(c *gin.Context) {
			apierr.Conflict(c, "task_not_retryable", "只有失败的任务可以重试")
		}},
		{"unavailable", apierr.Unavailable("gateway_unconfigured", "未配置"), func(c *gin.Context) {
			apierr.Write(c, http.StatusServiceUnavailable, "gateway_unconfigured", "未配置")
		}},
		{"wrapped", fmt.Errorf("submit: %w", apierr.BadRequest("x")), func(c *gin.Context) {
			apierr.InvalidRequest(c, "x")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := serve(t, func(c *gin.Context) {
				if !apierr.Respond(c, tc.err) {
					t.Fatal("Respond 报告未写响应")
				}
			})
			want := serve(t, tc.want)
			if got.Code != want.Code || got.Body != want.Body {
				t.Fatalf("Respond = %d %s, helper = %d %s", got.Code, got.Body, want.Code, want.Body)
			}
		})
	}
}

func TestRespondUnknownErrorIsInternal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := serve(t, func(c *gin.Context) {
		apierr.Respond(c, errors.New("disk on fire"))
	})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(rec.Body), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "internal_error" {
		t.Fatalf("code = %q, want internal_error", body.Error.Code)
	}
}

func TestRespondNilWritesNothing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	if apierr.Respond(c, nil) {
		t.Fatal("nil 错误不应写响应")
	}
	if w.Body.Len() != 0 {
		t.Fatalf("nil 错误写了响应: %s", w.Body.String())
	}
}

type recorded struct {
	Code int
	Body string
}

func serve(t *testing.T, fn func(*gin.Context)) recorded {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	fn(c)
	return recorded{Code: w.Code, Body: w.Body.String()}
}

// RespondHTTP(gin 之外的 handler,如 Agent 面的 MCP)与 Respond 对同一个
// 错误必须写出同一个状态码与响应体 —— 两个传输面不能有两种错误形状。
func TestRespondHTTPMatchesRespond(t *testing.T) {
	errs := []error{
		apierr.BadRequest("prompt 不能为空"),
		fmt.Errorf("wrapped: %w", apierr.Unavailable("gateway_unconfigured", "未配置")),
		errors.New("plain"),
	}
	for _, err := range errs {
		got := serve(t, func(c *gin.Context) { apierr.Respond(c, err) })
		w := httptest.NewRecorder()
		if !apierr.RespondHTTP(w, err) {
			t.Fatalf("RespondHTTP(%v) 报告未写响应", err)
		}
		if w.Code != got.Code || w.Body.String() != got.Body {
			t.Errorf("RespondHTTP(%v) = %d %s,Respond = %d %s", err, w.Code, w.Body.String(), got.Code, got.Body)
		}
		if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("Content-Type = %q", ct)
		}
	}
	w := httptest.NewRecorder()
	if apierr.RespondHTTP(w, nil) || w.Body.Len() != 0 {
		t.Fatal("nil 错误不应写响应")
	}
}
