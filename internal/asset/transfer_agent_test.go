package asset_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gachal/InfiniteChance/internal/asset"
)

// 98 号票:Agent 面自由任务(canvas_id=0 且 ip_id=0)的产物落 agent/ 前缀,
// 字节纪律与画布/IP 两档同一份(就地解 data: URI、写前算哈希)。
func TestTransferAgentArchivesUnderAgentPrefix(t *testing.T) {
	s := newTransferStore(t)
	got, err := asset.TransferAgent(context.Background(), s, http.DefaultClient, "ct_free1", asset.KindImage,
		"data:image/png;base64,cG5n")
	if err != nil {
		t.Fatalf("TransferAgent: %v", err)
	}
	wantKey := "agent/ct_free1/image.png"
	if got.Key != wantKey {
		t.Errorf("key = %q, want %q", got.Key, wantKey)
	}
	if body := readObject(t, s, got.Key); body != "png" {
		t.Errorf("object body = %q, want the decoded bytes", body)
	}
	if got.ContentHash == "" || got.SizeBytes != int64(len("png")) {
		t.Errorf("stored facts incomplete: %+v", got)
	}
}

func TestAgentObjectKeyShape(t *testing.T) {
	if got := asset.AgentObjectKey("ct_x", asset.KindVideo, "video/mp4"); got != "agent/ct_x/video.mp4" {
		t.Errorf("AgentObjectKey = %q", got)
	}
	// 三档键前缀互不相同:自由任务的产物不会与画布/IP 任务撞目录。
	if asset.AgentObjectKey("ct_x", "image", "image/png") == asset.ObjectKey(0, "ct_x", "image", "image/png") {
		t.Error("agent/ 键不得与 canvases/0/… 相同")
	}
}
