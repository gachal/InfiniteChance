package agentapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gachal/InfiniteChance/internal/asset"
	"github.com/gachal/InfiniteChance/internal/canvas"
	"github.com/gachal/InfiniteChance/internal/channel"
	"github.com/gachal/InfiniteChance/internal/character"
	"github.com/gachal/InfiniteChance/internal/pricing"
	"github.com/gachal/InfiniteChance/internal/prompttemplate"
	"github.com/gachal/InfiniteChance/internal/prop"
	"github.com/gachal/InfiniteChance/internal/scene"
	"github.com/gachal/InfiniteChance/internal/voice"
)

// seedCatalogs 铺一张「四类模型各一个」的计价表 + 一条全能力渠道。
func seedCatalogs(t *testing.T, env *testEnv) {
	t.Helper()
	ctx := context.Background()
	if _, err := env.channels.Create(ctx, channel.Channel{Name: "c", Type: "openai", Enabled: true,
		ModelMap:     map[string]string{"img-model": "u", "pano-model": "u", "vid-model": "u", "chat-model": "u"},
		Capabilities: []channel.Capability{channel.CapChat, channel.CapImages, channel.CapVideos}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []pricing.Price{
		{PublicModel: "img-model", Unit: pricing.UnitCall, Capabilities: []string{string(pricing.CapImages)},
			Call: &pricing.CallPrice{CNYPerCallMicros: 100_000}},
		{PublicModel: "pano-model", Unit: pricing.UnitCall, Capabilities: []string{string(pricing.CapPanorama)},
			Call: &pricing.CallPrice{CNYPerCallMicros: 200_000}},
		{PublicModel: "vid-model", Unit: pricing.UnitSecond, Capabilities: []string{string(pricing.CapVideos)},
			Call: &pricing.CallPrice{CNYPerCallMicros: 300_000}},
		{PublicModel: "chat-model", Unit: pricing.UnitToken, Capabilities: []string{string(pricing.CapChat)},
			Token: &pricing.TokenPrice{InputMicrosPerMTokens: 1_000_000, OutputMicrosPerMTokens: 1_000_000, RatioMicros: 1_000_000}},
	} {
		if _, err := env.prices.Upsert(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.templates.Create(ctx, prompttemplate.Template{Name: "导演写作", Description: "d",
		Template: "写 {topic}", Target: "any", Enabled: true}); err != nil {
		t.Fatal(err)
	}
}

func TestCapabilitiesAggregatesEveryCatalog(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	env.gw.set(http.MethodGet, "/v1/audio/models", 200, `{"models":["speech-model"],"prices":{"speech-model":{"cny_per_call":1}}}`)
	env.gw.set(http.MethodGet, "/v1/audio/music-models", 200, `{"models":["music-model"],"prices":{}}`)
	env.gw.set(http.MethodGet, "/v1/audio/sfx-models", 200, `{"models":["sfx-model"],"prices":{}}`)

	caps, err := env.svc.Capabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := caps.Image.Models; len(got) != 1 || got[0] != "img-model" {
		t.Fatalf("image models = %v", got)
	}
	if got := caps.Panorama.Models; len(got) != 1 || got[0] != "pano-model" {
		t.Fatalf("panorama models = %v", got)
	}
	if got := caps.Video.Models; len(got) != 1 || got[0] != "vid-model" {
		t.Fatalf("video models = %v", got)
	}
	if got := caps.Prompt.Models; len(got) != 1 || got[0] != "chat-model" {
		t.Fatalf("prompt models = %v", got)
	}
	if caps.Speech.Models[0] != "speech-model" || caps.Voice.Models[0] != "speech-model" ||
		caps.Music.Models[0] != "music-model" || caps.Sfx.Models[0] != "sfx-model" {
		t.Fatalf("audio groups = %v %v %v %v", caps.Speech.Models, caps.Voice.Models, caps.Music.Models, caps.Sfx.Models)
	}
	if len(caps.Templates) != 1 || caps.Templates[0].Name != "导演写作" {
		t.Fatalf("templates = %+v", caps.Templates)
	}
	if caps.SheetTypes[0] != "三视图" || len(caps.SheetTypes) < 6 {
		t.Fatalf("sheet types = %v", caps.SheetTypes)
	}
	if caps.Limits.ImageRefs != 9 || caps.Limits.WaitSecondsMax != 300 {
		t.Fatalf("limits = %+v", caps.Limits)
	}
	raw := mustJSON(t, caps)
	for _, key := range []string{`"image":{"models":["img-model"]`, `"notes":[`, `"sheet_types":["三视图"`, `"wait_seconds_max":300`} {
		if !strings.Contains(raw, key) {
			t.Fatalf("capabilities JSON 缺 %s", key)
		}
	}
}

func TestCapabilitiesDegradesWhenGatewayCatalogFails(t *testing.T) {
	env := newTestEnv(t)
	seedCatalogs(t, env)
	for _, path := range []string{"/v1/audio/models", "/v1/audio/music-models", "/v1/audio/sfx-models"} {
		env.gw.set(http.MethodGet, path, http.StatusInternalServerError, `{"error":{"code":"upstream_error"}}`)
	}
	caps, err := env.svc.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("网关目录取不到不该拖垮整个清单: %v", err)
	}
	if len(caps.Image.Models) != 1 || len(caps.Speech.Models) != 0 || caps.Speech.Models == nil {
		t.Fatalf("本地目录照常、网关目录降级为空: image=%v speech=%v", caps.Image.Models, caps.Speech.Models)
	}
	if !strings.Contains(strings.Join(caps.Notes, "\n"), "音频类目录") {
		t.Fatalf("降级时应在 notes 里说明: %v", caps.Notes)
	}
}

func TestListCanvasesAndReadCanvas(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	ip, err := env.ips.CreateIP(ctx, "山海", "desc", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.canvases.Create(ctx, ip.ID, "第一集", []byte(`{"nodes":[{"id":"a","type":"image","position":{"x":0,"y":0},"data":{"prompt":"p"}},{"id":"b","type":"video","position":{"x":0,"y":0},"data":{}}],"edges":[]}`), "story"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.canvases.Create(ctx, 0, "空的", []byte(`{}`), "free"); err != nil {
		t.Fatal(err)
	}
	list, err := env.svc.ListCanvases(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("canvases = %d", len(list))
	}
	var story, free CanvasSummary
	for _, c := range list {
		if c.Name == "第一集" {
			story = c
		} else {
			free = c
		}
	}
	if story.IPID != ip.ID || story.IPName != "山海" || story.Type != "story" || story.Version != 1 {
		t.Fatalf("story summary = %+v", story)
	}
	if free.IPName != "" || free.ID == story.ID {
		t.Fatalf("free summary = %+v", free)
	}

	ov, err := env.svc.ReadCanvas(ctx, story.ID)
	if err != nil || ov.NodeCount != 2 || ov.Nodes[0].Prompt != "p" {
		t.Fatalf("ReadCanvas = %+v %v", ov, err)
	}
	if _, err := env.svc.ReadCanvas(ctx, 999); err == nil {
		t.Fatal("不存在的画布应 404")
	} else {
		wantErr(t, err, http.StatusNotFound, "not_found")
	}
}

func TestListIPAssetsWithVariantsAndFilter(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	ip, err := env.ips.CreateIP(ctx, "山海", "一个世界", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.ips.UpdateIP(ctx, ip.ID, &canvas.IPUpdate{Style: strPtr("水墨画风")}); err != nil {
		t.Fatal(err)
	}
	ch, err := env.characters.CreateCharacter(ctx, ip.ID, character.CharacterInput{Name: "阿青", Alias: "青", Description: "主角", Detail: "黑发"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Variants) != 1 {
		t.Fatalf("新建角色应带默认造型: %+v", ch.Variants)
	}
	if _, err := env.scenes.CreateScene(ctx, ip.ID, scene.SceneInput{Name: "城门", Description: "外景"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.props.CreateProp(ctx, ip.ID, prop.PropInput{Name: "长剑", Description: "道具"}); err != nil {
		t.Fatal(err)
	}
	other, err := env.ips.CreateIP(ctx, "别的", "", 0)
	if err != nil {
		t.Fatal(err)
	}

	all, err := env.svc.ListIPAssets(ctx, 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("ListIPAssets(0) = %+v %v", all, err)
	}
	one, err := env.svc.ListIPAssets(ctx, ip.ID)
	if err != nil || len(one) != 1 {
		t.Fatalf("ListIPAssets(ip) = %+v %v", one, err)
	}
	row := one[0]
	if row.Style != "水墨画风" || row.Name != "山海" {
		t.Fatalf("ip row = %+v", row)
	}
	if len(row.Characters) != 1 || row.Characters[0].Name != "阿青" || len(row.Characters[0].Variants) != 1 ||
		row.Characters[0].Variants[0].ID != ch.Variants[0].ID {
		t.Fatalf("characters = %+v", row.Characters)
	}
	if len(row.Scenes) != 1 || row.Scenes[0].Name != "城门" || len(row.Props) != 1 || row.Props[0].Name != "长剑" {
		t.Fatalf("scenes/props = %+v %+v", row.Scenes, row.Props)
	}
	if _, err := env.svc.ListIPAssets(ctx, 999); err == nil {
		t.Fatal("不存在的 IP 应 404")
	} else {
		wantErr(t, err, http.StatusNotFound, "not_found")
	}
	// 空 IP 的列表字段是 [] 不是 null(调用方不必判空)。
	empty, _ := env.svc.ListIPAssets(ctx, other.ID)
	if raw := mustJSON(t, empty[0]); !strings.Contains(raw, `"characters":[]`) || !strings.Contains(raw, `"scenes":[]`) {
		t.Fatalf("空集合应序列化成 []: %s", raw)
	}
}

func strPtr(s string) *string { return &s }

func TestListVoicesAndAssets(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	preview, err := env.assets.Create(ctx, asset.Asset{Kind: asset.KindAudio, URL: "https://vendor/preview.mp3"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.voices.Create(ctx, voice.CreateInput{VoiceID: "v1", ChannelID: 3, TargetModel: "speech-model",
		Name: "旁白", SourceMode: "design", SourcePrompt: "低沉", PreviewAssetID: preview.ID, Status: "OK"}); err != nil {
		t.Fatal(err)
	}
	voices, err := env.svc.ListVoices(ctx)
	if err != nil || len(voices) != 1 {
		t.Fatalf("ListVoices = %+v %v", voices, err)
	}
	v := voices[0]
	if v.Name != "旁白" || v.Mode != "design" || v.Status != "OK" || v.TargetModel != "speech-model" || v.Prompt != "低沉" {
		t.Fatalf("voice row = %+v", v)
	}
	if v.Preview == nil || v.Preview.Ref != assetRef(preview.ID) || v.Preview.Ref != "/api/assets/1/content" && v.Preview.ID != preview.ID || v.Preview.URL != "https://vendor/preview.mp3" {
		t.Fatalf("preview = %+v", v.Preview)
	}

	img, err := env.assets.Create(ctx, asset.Asset{Kind: asset.KindImage, URL: "https://vendor/x.png", Model: "img-model", Prompt: "猫"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.assets.Create(ctx, asset.Asset{Kind: asset.KindVideo, URL: ""}); err != nil {
		t.Fatal(err)
	}
	rows, err := env.svc.ListAssets(ctx, AssetFilter{Kind: asset.KindImage})
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListAssets(image) = %+v %v", rows, err)
	}
	if rows[0].ID != img.ID || rows[0].Ref != assetRef(img.ID) || rows[0].URL != "https://vendor/x.png" ||
		rows[0].Model != "img-model" || rows[0].Prompt != "猫" {
		t.Fatalf("asset row = %+v", rows[0])
	}
	all, err := env.svc.ListAssets(ctx, AssetFilter{})
	if err != nil || len(all) != 3 {
		t.Fatalf("ListAssets(all) = %d %v", len(all), err)
	}
	// 没有 URL 也没有公网地址的素材:URL 留空,Ref 仍可用。
	var plain *AssetRow
	for i := range all {
		if all[i].ID != img.ID && all[i].ID != preview.ID {
			plain = &all[i]
		}
	}
	if plain == nil || plain.URL != "" {
		t.Fatalf("无地址素材 = %+v", plain)
	}
	var shape map[string]json.RawMessage
	json.Unmarshal([]byte(mustJSON(t, rows[0])), &shape)
	for _, key := range []string{"id", "kind", "ref", "url", "canvas_id", "model", "prompt", "created_at"} {
		if _, ok := shape[key]; !ok {
			t.Fatalf("asset row 缺字段 %s: %v", key, shape)
		}
	}
}
