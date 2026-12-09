package render

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/mission"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

func openSyntheticGame(t *testing.T) *gta.GameMount {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "gtasa")
	script := filepath.Join("..", "..", "tests", "fixtures", "fixture", "make_game.py")
	if out, err := exec.Command("python3", script, dir).CombinedOutput(); err != nil {
		t.Fatalf("make_game.py failed: %v\n%s", err, out)
	}
	// Add a second world instance near PershingPool (4206) so multi-instance sorting is exercised.
	_ = os.WriteFile(filepath.Join(dir, "SAMP", "SAMP.ipl"), []byte("inst\n4206, PershingPool_LAn, 0, 1485.0, -1640.0, 13.65, 0, 0, 0, 1, -1\nend\n"), 0o600)
	gm, err := gta.OpenGameMount(dir)
	if err != nil {
		t.Fatal(err)
	}
	return gm
}

func TestBitmapFontAndPNG(t *testing.T) {
	// Vietnamese diacritics, inline color tags, \n, unknown glyph fallback, alignments 0/1/2, bold + shadow.
	txt := "{FF0000}Xin chào đè ì ò ù ỳ\n{00FF00}Line 2~®"
	for _, align := range []uint8{0, 1, 2} {
		rgba := RenderTextRGBA(txt, 128, 64, 0xFFFFFFFF, 0xFF101010, align, true, true)
		if len(rgba) != 128*64*4 {
			t.Fatalf("unexpected RGBA length")
		}
	}
	// Out-of-bounds putPx (small canvas).
	_ = RenderTextRGBA("ABCDE", 8, 8, 0xFFFFFFFF, 0, 1, true, true)
	if got := StripSAMPTags("~g~MISSION~n~PASSED!"); got != "MISSION PASSED!" {
		t.Fatalf("StripSAMPTags got %q", got)
	}

	tmp := t.TempDir()
	outPath := filepath.Join(tmp, "sub", "test.png")
	rgba := RenderTextRGBA("OK", 32, 16, 0xFFFFFFFF, 0xFF000000, 1, false, false)
	if err := WriteRGBAPNG(outPath, 32, 16, rgba); err != nil {
		t.Fatalf("WriteRGBAPNG failed: %v", err)
	}
	// MkdirAll error (file blocking directory) and os.Create error (directory as target file).
	blocker := filepath.Join(tmp, "file")
	_ = os.WriteFile(blocker, []byte("x"), 0o600)
	if err := WriteRGBAPNG(filepath.Join(blocker, "child.png"), 4, 4, make([]byte, 64)); err == nil {
		t.Fatalf("expected MkdirAll error")
	}
	if err := WriteRGBAPNG(tmp, 4, 4, make([]byte, 64)); err == nil {
		t.Fatalf("expected Create error on directory")
	}
}

func TestSceneAndAssetPreviewRendering(t *testing.T) {
	gm := openSyntheticGame(t)
	lblStr := "Billboard"
	snap := &RenderSnapshot{
		Game:          gm,
		Hour:          7, // dawn tint
		Minute:        30,
		Interior:      0,
		AllInteriors:  false,
		ShowCollision: true,
		Objects: []scene.PlacedObject{
			{
				ID: 1, Kind: scene.KindObject, ModelID: 4206,
				Position: math3d.Vec3{X: 1480, Y: -1638, Z: 14},
				Materials: []scene.MaterialOverride{
					{Kind: "text", Slot: 0, Text: "SIGN", MaterialSize: 90, FontColorARGB: 0xFFFFFFFF, BackColorARGB: 0xFF000000},
				},
			},
			{
				ID: 2, Kind: scene.KindObject, ModelID: 754, // has prelit vertex colors
				Position: math3d.Vec3{X: 1481, Y: -1638, Z: 14},
				Materials: []scene.MaterialOverride{
					{Kind: "texture", Slot: 0, SourceModel: 4206, TextureName: "pool", ColorARGB: 0x80FF8800},
				},
			},
			{ID: 3, Kind: scene.KindObject, ModelID: 999999, Position: math3d.Vec3{X: 1482, Y: -1638, Z: 14}}, // fallback box
			{ID: 4, Kind: scene.KindLabel, Position: math3d.Vec3{X: 1480, Y: -1637, Z: 15}, Label: &lblStr},
			{ID: 5, Kind: scene.KindLabel, Position: math3d.Vec3{X: 1481, Y: -1637, Z: 15}}, // default "Label"
			{ID: 6, Kind: scene.KindCheckpoint, Position: math3d.Vec3{X: 1479, Y: -1637, Z: 14}, Extra: map[string]string{"size": "2.5"}},
			{ID: 7, Kind: scene.KindGangzone, Position: math3d.Vec3{X: 1480, Y: -1638, Z: 14}},
			{ID: 8, Kind: scene.KindMapicon, Position: math3d.Vec3{X: 1483, Y: -1637, Z: 14}},
			{ID: 9, Kind: scene.KindActor, ModelID: 105, Position: math3d.Vec3{X: 1482, Y: -1637, Z: 14}, Extra: map[string]string{"anim_lib": "PED", "anim_name": "IDLE", "anim_time": "0.2"}},
		},
	}

	cam := CameraPose{Position: [3]float64{1474, -1646, 18}, Target: [3]float64{1480, -1638, 14}, Up: [3]float64{0, 0, 1}, FovDeg: 60}
	buf := RenderSnapshotRGBA(snap, cam, 160, 90)
	if len(buf) != 160*90*4 {
		t.Fatalf("unexpected frame size")
	}
	// Second render hits assetCache for both DFF & textures; also test night + noon + degenerate camera basis.
	snap.Hour = 12
	_ = RenderSnapshotRGBA(snap, cam, 128, 72)
	snap.Hour = 23
	_ = RenderSnapshotRGBA(snap, CameraPose{Position: [3]float64{1480, -1638, 14}, Target: [3]float64{1480, -1638, 14}}, 64, 64)
	// Vertical look triggers right.LenSq < 1e-6 fallback.
	_ = RenderSnapshotRGBA(&RenderSnapshot{}, CameraPose{Position: [3]float64{0, 0, 10}, Target: [3]float64{0, 0, 0}, Up: [3]float64{0, 0, 1}}, 64, 64)

	// Asset preview turntable: real model (with DFF) + missing model (fallback box) + nil game.
	if len(RenderAssetPreviewRGBA(gm, 4206, 0.78, 96)) != 96*96*4 {
		t.Fatalf("RenderAssetPreviewRGBA real model failed")
	}
	if len(RenderAssetPreviewRGBA(gm, 999999, 0.78, 96)) != 96*96*4 {
		t.Fatalf("RenderAssetPreviewRGBA missing model failed")
	}
	if len(RenderAssetPreviewRGBA(nil, 4206, 0.78, 64)) != 64*64*4 {
		t.Fatalf("RenderAssetPreviewRGBA nil game failed")
	}

	// Cover edge cases in appendGeomsDrawCalls / rasterizeScene / buildColOverlay / world filtering.
	// - empty submesh (<3 indices)
	// - texture override falling back to defaultTxd
	// - out-of-range index & alpha-discard pixel & degenerate triangle
	// - ColModel with faces in buildColOverlay
	var calls []drawCall
	idBasis := math3d.Basis3{Right: math3d.Vec3{X: 1}, Up: math3d.Vec3{Y: 1}, At: math3d.Vec3{Z: 1}}
	appendGeomsDrawCalls(&calls, []gta.DffGeometry{{
		Positions: [][3]float32{{0, 5, 0}, {2, 5, 0}, {1, 5, 2}},
		Submeshes: []gta.DffSubmesh{
			{MaterialIndex: 0, Indices: []uint32{0, 1}},          // <3 skipped
			{MaterialIndex: 0, Indices: []uint32{0, 1, 2, 0, 1, 99}}, // 1 valid + 1 OOB
		},
	}}, "def_txd", math3d.Vec3{}, idBasis, []scene.MaterialOverride{
		{Kind: "texture", Slot: 0, SourceModel: 999999, TextureName: "t", ColorARGB: 0x01FFFFFF}, // alpha < 0.14 discard
	}, gm, false)
	// ColModel with faces.
	colWithFace := &gta.ColModel{
		Vertices: []math3d.Vec3{{X: -1, Y: 5, Z: 0}, {X: 1, Y: 5, Z: 0}, {X: 0, Y: 5, Z: 2}},
		Faces:    [][3]int{{0, 1, 2}},
	}
	calls = append(calls, buildColOverlay(colWithFace, math3d.Vec3{}, idBasis, [4]float64{0, 1, 0, 0.5}))
	// Degenerate zero-area triangle + behind-camera vertex + alpha discard opaque drawcall.
	calls = append(calls, drawCall{
		verts: []vertex{
			{pos: math3d.Vec3{X: 0, Y: 5, Z: 0}, color: [4]float64{1, 1, 1, 0.05}, unlit: true},
			{pos: math3d.Vec3{X: 2, Y: 5, Z: 0}, color: [4]float64{1, 1, 1, 0.05}, unlit: true},
			{pos: math3d.Vec3{X: 1, Y: 5, Z: 2}, color: [4]float64{1, 1, 1, 0.05}, unlit: true},
			{pos: math3d.Vec3{X: 0, Y: -5, Z: 0}, color: [4]float64{1, 1, 1, 1}, unlit: true},
		},
		indices: []uint32{0, 1, 2, 0, 0, 0, 0, 1, 3},
	})
	_ = rasterizeScene(64, 64, CameraPose{Position: [3]float64{0, 0, 1}, Target: [3]float64{0, 5, 1}, Up: [3]float64{0, 0, 1}, FovDeg: 60}, calls, 12, false)
	// Fallback box using COL bounds when DFF missing.
	if col, ok := gm.GetCollision(4206); ok && col != nil {
		// Force DFF cache to nil for 4206 temporarily to hit COL fallback path for both world and placed objects.
		globalCache.mu.Lock()
		globalCache.dffs[4206] = nil
		globalCache.mu.Unlock()
		snap.Interior = 0
		_ = RenderSnapshotRGBA(snap, cam, 64, 64)
		// Interior filter mismatch skips world instance; removal skips world instance; low caps hit sort/cap/break.
		snap.Interior = 5
		_ = RenderSnapshotRGBA(snap, cam, 64, 64)
		snap.Interior = 0
		snap.Removals = []scene.RemovedBuilding{{ID: 1, ModelID: 4206, Position: math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 13.65}, Radius: 10}}
		_ = RenderSnapshotRGBA(snap, cam, 64, 64)
		snap.Removals = nil
		globalCache.mu.Lock()
		delete(globalCache.dffs, 4206)
		globalCache.mu.Unlock()
		origInstCap, origVertCap := maxWorldInstances, maxWorldVerts
		maxWorldInstances, maxWorldVerts = 0, 0
		_ = RenderSnapshotRGBA(snap, cam, 64, 64)
		maxWorldInstances, maxWorldVerts = 280, 0
		_ = RenderSnapshotRGBA(snap, cam, 64, 64)
		maxWorldInstances, maxWorldVerts = origInstCap, origVertCap
		// Also test sort comparator with >=2 instances near camera (3555 & 4206 are in make_game.py, plus globalCache.getTexture empty).
		_ = globalCache.getTexture(nil, "", "")
		wideCam := CameraPose{Position: [3]float64{1700, -1700, 30}, Target: [3]float64{1700, -1680, 14}, Up: [3]float64{0, 0, 1}, FovDeg: 60}
		// Move camera between 3555 and 4206 or check with AllInteriors + world radius.
		_ = RenderSnapshotRGBA(&RenderSnapshot{Game: gm, AllInteriors: true, Hour: 12}, wideCam, 64, 64)
	}
}

func TestRecordVideoAllModesAndFallbacks(t *testing.T) {
	origFF := runFFmpeg
	t.Cleanup(func() { runFFmpeg = origFF })

	tmp := t.TempDir()
	vehID := uint64(42)
	gt := "~y~GO!"
	capStr := "Intro Cap"
	camOv := [2][3]float64{{0, -5, 5}, {0, 0, 1}}
	snap := &RenderSnapshot{
		Hour: 12,
		Objects: []scene.PlacedObject{
			{ID: vehID, Kind: scene.KindVehicle, ModelID: 411, Position: math3d.Vec3{X: 2, Y: 0, Z: 1}, Extra: map[string]string{"mission_key": "hero_car"}},
		},
	}

	// Validation errors.
	if _, err := RecordVideo(snap, RecordRequest{}); err == nil {
		t.Fatalf("expected error on empty output_path")
	}
	if _, err := RecordVideo(snap, RecordRequest{OutputPath: filepath.Join(tmp, "s.mp4"), Mode: "shot"}); err == nil {
		t.Fatalf("expected error on shot with no keyframes")
	}
	if _, err := RecordVideo(snap, RecordRequest{OutputPath: filepath.Join(tmp, "r.mp4"), Mode: "replay"}); err == nil {
		t.Fatalf("expected error on replay with no frames")
	}

	// Stub ffmpeg success for fast deterministic tests (mp4, gif, webm, storyboard, keepFramesDir).
	runFFmpeg = func(args []string) error {
		out := args[len(args)-1]
		return os.WriteFile(out, []byte("fakevideo"), 0o600)
	}

	// 1. Orbit mode + storyboard + MP4.
	resOrbit, err := RecordVideo(snap, RecordRequest{
		OutputPath: filepath.Join(tmp, "orbit.mp4"), Mode: "orbit",
		Center: [3]float64{0, 0, 1}, Radius: 8, OrbitHeight: 4, DurationSec: 0,
		Caption: "Orbit Test", Width: 160, Height: 90, FPS: 4, BurnHUD: true,
		StoryboardPath: filepath.Join(tmp, "orbit_sb.png"),
	})
	if err != nil || resOrbit.Encoder != "ffmpeg_mp4" || resOrbit.StoryboardPath == nil {
		t.Fatalf("orbit record failed: %+v %v", resOrbit, err)
	}

	// 2. Shot mode (entity follow + linear easing + GIF + keepFramesDir).
	shot := &mission.CameraShot{
		ID: "s1", Name: "Hero", FPS: 4,
		Keyframes: []mission.CameraKeyframe{
			{TimeSec: 0, Position: [3]float64{-5, -5, 4}, Target: [3]float64{0, 0, 1}, Fov: 55, Easing: "linear", Follow: &mission.CameraFollow{Mode: "entity", EntityKey: "hero_car"}, Caption: &capStr},
			{TimeSec: 0.5, Position: [3]float64{5, -5, 4}, Target: [3]float64{0, 0, 1}, Fov: 60, Easing: "smoothstep"},
		},
	}
	keepDir := filepath.Join(tmp, "kept")
	resShot, err := RecordVideo(snap, RecordRequest{
		OutputPath: filepath.Join(tmp, "shot.gif"), Mode: "shot", Shot: shot,
		Width: 160, Height: 90, FPS: 4, BurnHUD: true, KeepFramesDir: keepDir,
	})
	if err != nil || resShot.Encoder != "ffmpeg_gif" || resShot.FramesDir == nil {
		t.Fatalf("shot record failed: %+v %v", resShot, err)
	}
	// Shot without caption covers fallback T=%.1fs.
	shot.Keyframes[0].Caption = nil
	shot.Keyframes[0].Easing = "smoothstep"
	_, _ = RecordVideo(snap, RecordRequest{
		OutputPath: filepath.Join(tmp, "shot.webm"), Mode: "shot", Shot: shot,
		Width: 160, Height: 90, FPS: 4, BurnHUD: true,
	})

	// 3. Replay mode (on-foot, in-vehicle, camera override) + ffmpeg failure fallback to png_sequence.
	runFFmpeg = func(args []string) error { return errors.New("no ffmpeg") }
	replayFrames := []mission.ReplaySample{
		{TimeSec: 0.0, PlayerPos: math3d.Vec3{X: 0, Y: 0, Z: 1}, PlayerHeading: 0, Objective: "Walk"},
		{TimeSec: 0.25, PlayerPos: math3d.Vec3{X: 2, Y: 0, Z: 1}, PlayerHeading: 90, InVehicleID: &vehID, GameText: &gt},
		{TimeSec: 0.5, PlayerPos: math3d.Vec3{X: 4, Y: 0, Z: 1}, PlayerHeading: 180, CameraOverride: &camOv, Objective: "Done"},
		{TimeSec: 0.75, PlayerPos: math3d.Vec3{X: 6, Y: 0, Z: 1}, PlayerHeading: 180, CameraOverride: &camOv, Objective: "End"},
	}
	resReplay, err := RecordVideo(snap, RecordRequest{
		OutputPath: filepath.Join(tmp, "replay.mp4"), Mode: "replay",
		ReplayFrames: replayFrames, ReplayTitle: "Heist", PlayerSkin: 105,
		Width: 160, Height: 90, FPS: 8, BurnHUD: true,
	})
	if err != nil || resReplay.Encoder != "png_sequence" || resReplay.FramesDir == nil {
		t.Fatalf("replay png_sequence fallback failed: %+v %v", resReplay, err)
	}

	// Cover empty HUD banner, mkTempDir error, writeFramePNG error, KeepFramesDir mkdir error, storyboard write error.
	compositeBanner(make([]byte, 64), 4, 4, 0, 2, "")
	origMkTemp, origWrite := mkTempDir, writeFramePNG
	mkTempDir = func(string, string) (string, error) { return "", errors.New("temp fail") }
	if _, err := RecordVideo(snap, RecordRequest{OutputPath: filepath.Join(tmp, "x.mp4"), Mode: "orbit", DurationSec: 0.5}); err == nil {
		t.Fatalf("expected mkTempDir error")
	}
	mkTempDir = origMkTemp
	writeFramePNG = func(string, int, int, []byte) error { return errors.New("write fail") }
	if _, err := RecordVideo(snap, RecordRequest{OutputPath: filepath.Join(tmp, "x.mp4"), Mode: "orbit", DurationSec: 0.5}); err == nil {
		t.Fatalf("expected writeFramePNG error")
	}
	writeFramePNG = origWrite
	blocker := filepath.Join(tmp, "blocker")
	_ = os.WriteFile(blocker, []byte("x"), 0o600)
	if _, err := RecordVideo(snap, RecordRequest{
		OutputPath: filepath.Join(tmp, "x.mp4"), Mode: "orbit", DurationSec: 0.5,
		KeepFramesDir: filepath.Join(blocker, "frames"), Width: 160, Height: 90, FPS: 4,
	}); err == nil {
		t.Fatalf("expected KeepFramesDir mkdir error")
	}
	if _, err := RecordVideo(snap, RecordRequest{
		OutputPath: filepath.Join(tmp, "x.mp4"), Mode: "orbit", DurationSec: 0.5,
		StoryboardPath: filepath.Join(blocker, "sb.png"), Width: 160, Height: 90, FPS: 4,
	}); err == nil {
		t.Fatalf("expected StoryboardPath write error")
	}
	// Cover real default runFFmpeg invocation (with invalid args so it returns quickly without hanging).
	if err := origFF([]string{"-version"}); err != nil {
		// Even if ffmpeg were absent in some env, invoking origFF covers the closure line.
		_ = err
	}
}
