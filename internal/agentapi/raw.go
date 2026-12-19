package agentapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gachal/InfiniteChance/internal/apierr"
)

// rawMaxBody 是原始透传的应答上限,与网关请求体上限同值(relay 的 32 MiB):
// 生图接口的 base64 应答有几 MB,留足余量;超限按错误收尾而不是截断。
const rawMaxBody = 32 << 20

// rawProxy 把「原始透传」请求带到网关 /v1(98 号票):调用方给什么体就送
// 什么体,带调用方自己的 Authorization —— 计费、调度、熔断、错误形状全是
// 网关本来的那一套,这里不重试、不改写、不解释(硬性约束 8:不在调用处
// 自创重试逻辑)。
type rawProxy struct {
	BaseURL string
	HTTP    *http.Client
}

func newRawProxy(baseURL string) *rawProxy {
	return &rawProxy{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{}}
}

// rawResponse 是一次透传的原样应答:状态码与字节都不动,由调用它的工具
// 决定怎么包(网关的错误体本身就是 OpenAI error object,原样带回最有用)。
type rawResponse struct {
	Status int
	Body   []byte
}

// ErrGatewayUnconfigured 是网关未装配(CANVAS_SERVICE_KEY 未配)时透传的
// 拒绝哨兵;调用面把它映射成 503 gateway_unconfigured。
var ErrGatewayUnconfigured = errors.New("agentapi: gateway not configured")

// forward 送出一个网关 /v1 之下的请求。path 是 /v1 之后的相对路径(由
// 调用它的工具按白名单给,不收调用方自由拼写);source 是用量审计的来源
// 标记,空串不落线。
func (p *rawProxy) forward(ctx context.Context, secret, method, path, source string, body []byte, contentType string) (rawResponse, error) {
	if p == nil || p.BaseURL == "" {
		return rawResponse{}, ErrGatewayUnconfigured
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.BaseURL+"/v1/"+path, reader)
	if err != nil {
		return rawResponse{}, apierr.BadRequest("透传请求无法构造: " + err.Error())
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if source != "" {
		req.Header.Set("X-InfiniteChance-Source", source)
	}
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return rawResponse{}, apierr.New(http.StatusBadGateway, "gateway_unreachable",
			"网关不可达: "+err.Error())
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, rawMaxBody+1))
	if err != nil {
		return rawResponse{}, apierr.New(http.StatusBadGateway, "gateway_unreachable",
			"网关应答读取失败: "+err.Error())
	}
	if len(payload) > rawMaxBody {
		return rawResponse{}, apierr.New(http.StatusBadGateway, "gateway_response_too_large",
			fmt.Sprintf("网关应答超过 %d MiB", rawMaxBody>>20))
	}
	return rawResponse{Status: resp.StatusCode, Body: payload}, nil
}
