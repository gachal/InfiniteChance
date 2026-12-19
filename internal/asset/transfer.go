package asset

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gachal/InfiniteChance/internal/objectstore"
)

// Transfer bounds one artifact's trip into storage: 产物普遍几 MB 到十几 MB
// (视频分钟级生成物也在此量级),上限与超时都按宽裕取。超限的产物按转存
// 失败处理 —— 让任务行给出原因,而不是把截断的字节当产物入库。
const (
	maxTransferBytes = 256 << 20 // 256 MiB
	transferTimeout  = 5 * time.Minute
)

// Stored is one artifact's settled place in storage. ContentHash 是字节的
// SHA-256 十六进制(48 号票):调用方随素材行落列,纯内部指纹不出管理 API。
type Stored struct {
	Key         string
	ContentType string
	SizeBytes   int64
	ContentHash string
}

// Transfer archives one generated artifact into object storage: a data: URI
// is decoded in place, an http(s) URL is downloaded. The key files the
// object under its canvas and task (图片/视频按画布/任务归档); the content
// type is sanitized to bare mediatype. Callers finalize the task with the
// returned facts, so 素材落库与任务终态仍同事务。字节全量在手,Put 前算
// 哈希随行返回(48 号票;产物与厂商转存字节唯一性极高,只落列不复用)。
func Transfer(ctx context.Context, st objectstore.Store, hc *http.Client,
	canvasID int64, taskID, kind, url string,
) (Stored, error) {
	return transfer(ctx, st, hc, taskID, kind, url, func(contentType string) string {
		return ObjectKey(canvasID, taskID, kind, contentType)
	})
}

// TransferIP archives one IP-level generated artifact (70 号票 ADR 0007
// 四分归档):无画布任务的产物按 ip/{id}/任务 归档 —— 与 Transfer 同一
// 字节纪律(data: URI 就地解、http(s) 下载、写前算哈希、只落列不复用),
// 只是目录形状落到 ips/ 档。
func TransferIP(ctx context.Context, st objectstore.Store, hc *http.Client,
	ipID int64, taskID, kind, url string,
) (Stored, error) {
	return transfer(ctx, st, hc, taskID, kind, url, func(contentType string) string {
		return IPObjectKey(ipID, taskID, kind, contentType)
	})
}

// TransferAgent archives one canvas-free, IP-free generated artifact
// (98 号票 Agent 面的自由任务,五分归档):产物按 agent/{taskID} 归档 ——
// 字节纪律与前两档同一份,只是这类任务没有画布也没有 IP 可挂。
func TransferAgent(ctx context.Context, st objectstore.Store, hc *http.Client,
	taskID, kind, url string,
) (Stored, error) {
	return transfer(ctx, st, hc, taskID, kind, url, func(contentType string) string {
		return AgentObjectKey(taskID, kind, contentType)
	})
}

// transfer is the shared body of Transfer 与 TransferIP:data: URI 解在
// 原地、http(s) 下载、octet-stream 按产物种类回退默认类型、写前算哈希
// (48 号票)、只落列不复用。目录形状由 keyFn 定 —— 两入口薄壳只挑键
// 路径,字节纪律与失败语义共用这一份。
func transfer(ctx context.Context, st objectstore.Store, hc *http.Client,
	taskID, kind, url string, keyFn func(contentType string) string,
) (Stored, error) {
	if st == nil {
		return Stored{}, errors.New("asset: object storage not configured")
	}
	if hc == nil {
		hc = transferClient // handler.go 的共享下载 client,复用连接池
	}

	var payload []byte
	var contentType string
	if data, ct, ok := splitDataURI(url); ok {
		payload, contentType = data, ct
	} else {
		body, ct, err := fetchArtifact(ctx, hc, url)
		if err != nil {
			return Stored{}, err
		}
		payload, contentType = body, ct
	}

	// 厂商偶尔给 application/octet-stream:没有信息量,按产物种类回退
	// 默认类型,预览与扩展名都不至于落到 .bin。
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = defaultContentType(kind)
	}
	contentHash := hashBytes(payload) // 写前算:字节全量在手,先定指纹再落对象
	key := keyFn(contentType)
	if err := st.Put(ctx, key, bytes.NewReader(payload), int64(len(payload)), contentType); err != nil {
		return Stored{}, fmt.Errorf("产物转存失败: %w", err)
	}
	return Stored{Key: key, ContentType: contentType, SizeBytes: int64(len(payload)), ContentHash: contentHash}, nil
}

// TransferRelay archives one relay-delivered artifact (23 号票 relay_persist)
// —— 直连 /v1/images 的产物按天归档,与画布产物(canvases/…)和用户上传
// (uploads/…)三分归档语义。kind 恒为 image(视频直连任务转存另立票),
// 厂商 Content-Type 缺失时按图回退。调用方负责 asset 行落库与失败回收。
func TransferRelay(ctx context.Context, st objectstore.Store, hc *http.Client, url string) (Stored, error) {
	if st == nil {
		return Stored{}, errors.New("asset: object storage not configured")
	}
	if hc == nil {
		hc = transferClient
	}
	payload, contentType, err := fetchArtifact(ctx, hc, url)
	if err != nil {
		return Stored{}, err
	}
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = defaultContentType(KindImage)
	}
	contentHash := hashBytes(payload) // 写前算:同 Transfer
	key := relayKey(time.Now(), contentType)
	if err := st.Put(ctx, key, bytes.NewReader(payload), int64(len(payload)), contentType); err != nil {
		return Stored{}, fmt.Errorf("产物转存失败: %w", err)
	}
	return Stored{Key: key, ContentType: contentType, SizeBytes: int64(len(payload)), ContentHash: contentHash}, nil
}

// fetchArtifact downloads one http(s) artifact within the transfer bounds.
// 转存双入口(画布任务、直连 relay)共用的下载与限额纪律。
func fetchArtifact(ctx context.Context, hc *http.Client, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("产物地址无效: %w", err)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("产物下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("产物下载失败: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTransferBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("产物下载失败: %w", err)
	}
	if int64(len(body)) > maxTransferBytes {
		return nil, "", fmt.Errorf("产物超过转存上限(%d MiB)", maxTransferBytes>>20)
	}
	return body, mediatype(resp.Header.Get("Content-Type")), nil
}

// relayKey lays one relay-delivered object under its delivery date:
// relay/{yyyymmdd}/{uuid}.{ext} — 与 uploads 键同款按天归档(日期取 UTC,
// 与用量日志按天汇总同一约定),uuid 防碰撞与猜测。
func relayKey(now time.Time, contentType string) string {
	return fmt.Sprintf("relay/%s/%s%s", now.UTC().Format("20060102"), uuid.NewString(), extensionOf(contentType))
}

// ObjectKey builds the archival key for one artifact:
// canvases/{canvasID}/{taskID}/{kind}.{ext} — 按画布/任务归档的目录形状
// 直接落在卷上。
func ObjectKey(canvasID int64, taskID, kind, contentType string) string {
	ext := extensionOf(contentType)
	return fmt.Sprintf("canvases/%d/%s/%s%s", canvasID, taskID, kind, ext)
}

// IPObjectKey builds the archival key for one IP-level generated artifact
// (70 号票,四分归档):ips/{ipID}/{taskID}/{kind}.{ext} — 新前缀语义 =
// IP 级库生成产物;48 号票跨前缀复用与按 object_key 计数删除防护语义不变
// (ips/ 写入照 canvases/ 先例只落哈希不复用)。
func IPObjectKey(ipID int64, taskID, kind, contentType string) string {
	ext := extensionOf(contentType)
	return fmt.Sprintf("ips/%d/%s/%s%s", ipID, taskID, kind, ext)
}

// AgentObjectKey builds the archival key for one canvas-free, IP-free
// generated artifact (98 号票,五分归档):agent/{taskID}/{kind}.{ext} —
// Agent 面自由任务的产物既不挂画布也不挂 IP,按任务归档;写入照 canvases/、
// ips/ 先例只落哈希不复用。
func AgentObjectKey(taskID, kind, contentType string) string {
	ext := extensionOf(contentType)
	return fmt.Sprintf("agent/%s/%s%s", taskID, kind, ext)
}

// mediatype strips parameters, keeping "image/png" from
// "image/png; charset=binary". Empty or unparseable input stays empty.
func mediatype(v string) string {
	if v == "" {
		return ""
	}
	ct, _, err := mime.ParseMediaType(v)
	if err != nil {
		return ""
	}
	return ct
}

// extensionOf maps the mediatypes generated media actually arrives in to a
// stable extension; unknown types file as .bin (预览不依赖扩展名,Content
// 路由回给的是 content_type)。audio/mp4 是例外:子类型 "mp4" 会落 .mp4,
// 但音频惯例是 .m4a,按全类型先判。
func extensionOf(contentType string) string {
	if contentType == "audio/mp4" {
		return ".m4a"
	}
	sub := contentType
	if i := strings.Index(sub, "/"); i >= 0 {
		sub = sub[i+1:]
	}
	switch sub {
	case "png", "jpeg", "webp", "gif", "mp4", "webm", "mov", "flac", "ogg":
		return "." + sub
	case "jpg":
		return ".jpeg"
	case "quicktime":
		return ".mov"
	case "x-msvideo":
		return ".avi"
	case "mpeg":
		return ".mp3"
	case "wav", "x-wav":
		return ".wav"
	default:
		return ".bin"
	}
}

// ExtensionOf is the exported thin wrapper over extensionOf(92 号票桌宠
// 形象上传落桶键的扩展名与生成媒体同一张映射表 —— 单一事实源)。
func ExtensionOf(contentType string) string {
	return extensionOf(contentType)
}

func defaultContentType(kind string) string {
	switch kind {
	case KindVideo:
		return "video/mp4"
	case KindAudio:
		return "audio/mpeg"
	default:
		return "image/png"
	}
}

// splitDataURI decodes `data:<mime>;base64,<payload>` into its parts.
// (Content 路由与转存共用一个解析。)
func splitDataURI(url string) ([]byte, string, bool) {
	rest := strings.TrimPrefix(url, "data:")
	comma := strings.Index(rest, ",")
	if comma < 0 {
		return nil, "", false
	}
	meta, encoded := rest[:comma], rest[comma+1:]
	if !strings.HasSuffix(meta, ";base64") {
		return nil, "", false
	}
	mimeType := strings.TrimSuffix(meta, ";base64")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	payload, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, "", false
	}
	return payload, mimeType, true
}
