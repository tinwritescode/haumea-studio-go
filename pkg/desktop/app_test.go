package desktop

import (
	"encoding/binary"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/ipc"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/mission"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

type stubDialogs struct {
	dirPath  string
	openPath string
	savePath string
	err      error
}

func (d *stubDialogs) OpenDirectory(string) (string, error) { return d.dirPath, d.err }
func (d *stubDialogs) OpenFile(string, []FileFilter) (string, error) {
	return d.openPath, d.err
}
func (d *stubDialogs) SaveFile(string, string, []FileFilter) (string, error) {
	return d.savePath, d.err
}

func makeSyntheticGameDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "gtasa")
	script := filepath.Join("..", "..", "tests", "fixtures", "fixture", "make_game.py")
	if out, err := exec.Command("python3", script, dir).CombinedOutput(); err != nil {
		t.Fatalf("make_game.py failed: %v\n%s", err, out)
	}
	_ = os.WriteFile(filepath.Join(dir, "SAMP", "SAMP.ipl"), []byte("inst\n4206, PershingPool_LAn, 0, 1485.0, -1640.0, 13.65, 0, 0, 0, 1, -1\nend\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "anim"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "anim", "ped.ifp"), []byte("ANP3"), 0o600)
	// Add binary _stream.ipl with empty ModelName near PershingPool.
	bnry := make([]byte, 72)
	copy(bnry[:4], "bnry")
	binary.LittleEndian.PutUint32(bnry[4:8], 1)
	binary.LittleEndian.PutUint32(bnry[0x1C:0x20], 32)
	binary.LittleEndian.PutUint32(bnry[32:36], math.Float32bits(1482))
	binary.LittleEndian.PutUint32(bnry[36:40], math.Float32bits(-1640))
	binary.LittleEndian.PutUint32(bnry[40:44], math.Float32bits(13.65))
	binary.LittleEndian.PutUint32(bnry[56:60], math.Float32bits(1))
	binary.LittleEndian.PutUint32(bnry[60:64], 4206)
	img := make([]byte, 4096)
	copy(img[:4], "VER2")
	binary.LittleEndian.PutUint32(img[4:8], 1)
	binary.LittleEndian.PutUint32(img[8:12], 1)
	binary.LittleEndian.PutUint16(img[12:14], 1)
	copy(img[16:40], "s_stream0.ipl")
	copy(img[2048:], bnry)
	_ = os.WriteFile(filepath.Join(dir, "SAMP", "custom.img"), img, 0o600)
	return dir
}

func TestDesktopAppAllCommandsAndBinaryHandler(t *testing.T) {
	st := ipc.NewEngineState()
	tmp := t.TempDir()
	st.WorkspaceDir = tmp
	dlg := &stubDialogs{}
	app := NewApp(st, nil)

	// Nil game + nil dialogs paths.
	if app.GetGameSummary() != nil {
		t.Fatalf("expected nil game summary")
	}
	if len(app.SearchModels("", "", 0)) != 0 || len(app.SearchTextures("", 0)) != 0 ||
		len(app.ListInteriors("", 0)) != 0 || len(app.ListAnimLibraries()) != 0 ||
		len(app.GetWorldInstancesNear(0, 0, 100, 0, nil, nil)) != 0 {
		t.Fatalf("nil game queries should return empty slices")
	}
	if anims, err := app.ListAnimsInLibrary("PED"); err != nil || len(anims) != 0 {
		t.Fatalf("nil game ListAnimsInLibrary failed")
	}
	if _, err := app.PickAndMountGameDir(); err == nil {
		t.Fatalf("nil dialogs should error")
	}
	if _, err := app.PickAndImportPawnFile(); err == nil {
		t.Fatalf("nil dialogs should error")
	}
	if _, err := app.PickAndSavePawnFile("x"); err == nil {
		t.Fatalf("nil dialogs should error")
	}
	if _, err := app.PickAndSaveFilterscriptFile(""); err == nil {
		t.Fatalf("nil dialogs should error")
	}
	if _, err := app.PickAndRecordSceneVideo("orbit", "", 0, 0, 0, true); err == nil {
		t.Fatalf("nil dialogs should error")
	}

	// Binary handler with nil game + 404 route.
	h := app.BinaryHandler()
	for _, path := range []string{
		"/api/binary/model-mesh?modelId=4206",
		"/api/binary/model-multimaterial?modelId=4206",
		"/api/binary/posed-mesh?modelId=4206",
		"/api/binary/model-texture?modelId=4206",
		"/api/binary/texture-rgba?txdName=pershingsq&textureName=pool",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || rec.Body.Len() != 0 {
			t.Fatalf("nil game %s got %d len=%d", path, rec.Code, rec.Body.Len())
		}
	}
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/unknown", nil))
	if rec404.Code != 404 {
		t.Fatalf("expected 404")
	}

	// Mount game via dialogs (cancel, bad dir, valid dir).
	app.Dialogs = dlg
	if sum, err := app.PickAndMountGameDir(); err != nil || sum != nil {
		t.Fatalf("cancelled dialog should return nil, nil")
	}
	dlg.dirPath = tmp
	if _, err := app.PickAndMountGameDir(); err == nil {
		t.Fatalf("invalid game dir should fail")
	}
	gameDir := makeSyntheticGameDir(t)
	dlg.dirPath = gameDir
	sum, err := app.PickAndMountGameDir()
	if err != nil || sum == nil || app.GetGameSummary() == nil {
		t.Fatalf("PickAndMountGameDir failed: %v", err)
	}

	// Asset discovery with mounted game.
	if len(app.SearchModels("4206", "object", 0)) == 0 {
		t.Fatalf("SearchModels failed")
	}
	if len(app.SearchModels("zz_nomatch", "", 10)) != 0 {
		t.Fatalf("SearchModels empty mismatch failed")
	}
	if len(app.SearchTextures("", 0)) == 0 || len(app.SearchTextures("zz_nomatch", 5)) != 0 {
		t.Fatalf("SearchTextures failed")
	}
	if len(app.ListInteriors("AMMUN", 0)) == 0 || len(app.ListInteriors("NOMATCH", 1)) != 0 {
		t.Fatalf("ListInteriors failed")
	}
	_ = app.ListInteriors("", 1) // limit break
	_ = app.ListAnimLibraries()
	_, _ = app.ListAnimsInLibrary("PED")
	int0, allFalse := int32(0), false
	int5 := int32(5)
	if len(app.GetWorldInstancesNear(1479.55, -1639.61, 100, 1, &int0, &allFalse)) != 1 {
		t.Fatalf("GetWorldInstancesNear limit=1 failed")
	}
	if len(app.GetWorldInstancesNear(1479.55, -1639.61, 100, 10, &int0, &allFalse)) < 3 {
		t.Fatalf("GetWorldInstancesNear should include binary stream instance")
	}
	_ = app.GetWorldInstancesNear(1479.55, -1639.61, 100, 0, &int5, &allFalse) // interior mismatch
	_ = app.GetWorldInstancesNear(2063, -1731, 100, 10, nil, nil)              // skips LOD

	texs := app.SearchTextures("pershingsq", 1)
	if len(texs) == 0 {
		t.Fatalf("expected pershingsq texture")
	}
	texName := texs[0].Texture
	// Binary endpoints with mounted game (success + miss cases).
	for _, tc := range []struct {
		url   string
		magic string
	}{
		{"/api/binary/model-mesh?modelId=4206", "HM3D"},
		{"/api/binary/model-multimaterial?modelId=4206", "HM3M"},
		{"/api/binary/posed-mesh?modelId=4206&timeSec=0&looped=true", "HM3M"},
		{"/api/binary/model-texture?modelId=4206", "HMTX"},
		{"/api/binary/texture-rgba?sourceModelId=4206&textureName=" + texName, "HMTX"},
		{"/api/binary/capture-preview?width=160&height=90", "HMTX"},
		{"/api/binary/capture-preview", "HMTX"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.url, nil))
		if !strings.HasPrefix(rec.Body.String(), tc.magic) {
			t.Fatalf("%s expected magic %s, got len=%d", tc.url, tc.magic, rec.Body.Len())
		}
	}
	for _, miss := range []string{
		"/api/binary/model-mesh?modelId=999999",
		"/api/binary/model-multimaterial?modelId=999999",
		"/api/binary/posed-mesh?modelId=999999",
		"/api/binary/model-texture?modelId=999999",
		"/api/binary/model-texture?modelId=754", // check missing texture/model path
		"/api/binary/texture-rgba?txdName=nope&textureName=nope",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, miss, nil))
		if rec.Code != 200 {
			t.Fatalf("miss %s status %d", miss, rec.Code)
		}
	}
	// Model with real DFF (copied from 4206) but missing TXD hits LoadTexture error in model-texture.
	dffRaw, err := os.ReadFile(filepath.Join(gameDir, "models", "gta3.img"))
	_ = err
	_ = dffRaw
	st.Game.RegisterCustomModel(-5555, filepath.Join(tmp, "gone.dff"), "", false)
	recMT := httptest.NewRecorder()
	h.ServeHTTP(recMT, httptest.NewRequest(http.MethodGet, "/api/binary/model-texture?modelId=-5555", nil))
	if recMT.Body.Len() != 0 {
		t.Fatalf("expected empty body for missing custom dff")
	}
	// Copy valid 4206 DFF from gta3.img into a custom model with NO txd so LoadTexture fails.
	if arch, err := gta.OpenImgArchive(filepath.Join(gameDir, "models", "gta3.img")); err == nil {
		if b, err := arch.Get("PershingPool_LAn.dff"); err == nil && len(b) > 0 {
			noTxdDff := filepath.Join(tmp, "notxd.dff")
			_ = os.WriteFile(noTxdDff, b, 0o600)
			st.Game.RegisterCustomModel(-5556, noTxdDff, "", false)
			recMT2 := httptest.NewRecorder()
			h.ServeHTTP(recMT2, httptest.NewRequest(http.MethodGet, "/api/binary/model-texture?modelId=-5556", nil))
			if recMT2.Body.Len() != 0 {
				t.Fatalf("expected empty body when LoadTexture fails")
			}
		}
	}

	// Camera, Environment, View.
	fov := 70.0
	vp := [2]int{800, 600}
	app.GetCamera()
	app.SetCamera([3]float64{1, 2, 3}, [3]float64{4, 5, 6}, &fov, &vp, true)
	wA := uint8(3)
	app.GetEnvironment()
	app.SetEnvironment(15, 30, &wA)
	bTrue := true
	app.GetViewSettings()
	app.SetViewSettings(&int0, &bTrue, &bTrue)

	// Scene, Pawn import/export/save, editing, undo/redo.
	app.GetScene()
	app.CheckMap()
	app.NewMap("demo", scene.PawnFormatNative)
	app.SetMapFormat(scene.PawnFormatStreamer)
	app.ImportPawn("inline", "CreateObject(4206, 1479.55, -1639.61, 14, 0, 0, 0);")
	_ = app.ExportPawnCode()
	_ = app.ExportFilterscriptCode() // no mission -> ExportPawn

	// Dialog cancel + error + success for import & save pawn.
	if r, err := app.PickAndImportPawnFile(); err != nil || r != nil {
		t.Fatalf("cancelled import should return nil")
	}
	dlg.openPath = filepath.Join(tmp, "missing.pwn")
	if _, err := app.PickAndImportPawnFile(); err == nil {
		t.Fatalf("missing import should fail")
	}
	hvRot := filepath.Join("..", "..", "tests", "fixtures", "pawn", "maps", "hv_rotation.pwn")
	dlg.openPath = hvRot
	if r, err := app.PickAndImportPawnFile(); err != nil || r == nil {
		t.Fatalf("PickAndImportPawnFile failed: %v", err)
	}
	if r, err := app.PickAndSavePawnFile("demo"); err != nil || r != nil {
		t.Fatalf("cancelled save should return nil")
	}
	dlg.savePath = tmp // directory write error
	if _, err := app.PickAndSavePawnFile("demo"); err == nil {
		t.Fatalf("save to dir should fail")
	}
	dlg.savePath = filepath.Join(tmp, "out.pwn")
	if r, err := app.PickAndSavePawnFile("demo"); err != nil || r == nil {
		t.Fatalf("PickAndSavePawnFile failed: %v", err)
	}
	// Active IPC session blocks SavePawnFile.
	_, _ = st.Document.BeginSession("a", "s")
	if _, err := app.SavePawnFile(filepath.Join(tmp, "blocked.pwn")); err == nil {
		t.Fatalf("expected session block error")
	}
	_, _, _ = st.Document.RollbackSession("a")

	// Element CRUD + errors.
	s1 := app.AddObject(4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 15}, math3d.RotationDegrees{})
	objID := s1.Objects[len(s1.Objects)-1].ID
	app.AddElement(scene.KindObject, 4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 15}, math3d.RotationDegrees{}, nil, true)
	if _, err := app.UpdateElementProperties(objID, map[string]string{"group": "G"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateElementProperties(999999, nil); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := app.SnapElementToGround(objID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SnapElementToGround(999999); err == nil {
		t.Fatalf("expected error")
	}
	remSnap := app.RemoveWorldBuilding(4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 13.65}, 0.1)
	remID := remSnap.Removals[len(remSnap.Removals)-1].ID
	if _, err := app.RestoreWorldBuilding(remID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.RestoreWorldBuilding(999999); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := app.UpdateObjectTransform(objID, math3d.Vec3{X: 1, Y: 2, Z: 3}, math3d.RotationDegrees{Z: 90}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateObjectTransform(999999, math3d.Vec3{}, math3d.RotationDegrees{}); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := app.SetObjectMaterial(objID, scene.MaterialOverride{Kind: "texture", Slot: 0, TextureName: "w"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SetObjectMaterial(999999, scene.MaterialOverride{Kind: "texture", Slot: 0}); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := app.ClearObjectMaterial(objID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ClearObjectMaterial(999999, 0); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := app.DuplicateObject(objID, math3d.Vec3{X: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DuplicateObject(999999, math3d.Vec3{}); err == nil {
		t.Fatalf("expected error")
	}
	if _, err := app.DeleteObject(objID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DeleteObject(999999); err == nil {
		t.Fatalf("expected error")
	}
	app.UndoScene()
	app.RedoScene()

	// Mission, architecture, filterscript, play mode, video recording.
	app.GetMissionState()
	if _, err := app.PublishMission(map[string]any{
		"id": "m1", "title": "M1", "command": "/m1",
		"start_position": map[string]any{"x": 1479.55, "y": -1639.61, "z": 14},
		"stages":         []map[string]any{{"id": "s1", "title": "S1", "objective": "Wait", "trigger": map[string]any{"kind": "timer", "seconds": 0.2}}},
	}, true, true); err != nil {
		t.Fatal(err)
	}
	// PublishMission error path (invalid mission field type).
	if _, err := app.PublishMission(map[string]any{"id": 123}, true, true); err == nil {
		t.Fatalf("expected publish error on invalid mission")
	}
	app.GetMissionState()
	app.GetSceneArchitecture()
	_ = app.ExportFilterscriptCode()

	dlg.savePath = ""
	if p, err := app.PickAndSaveFilterscriptFile(""); err != nil || p != nil {
		t.Fatalf("cancelled fs save should return nil")
	}
	dlg.savePath = tmp
	if _, err := app.PickAndSaveFilterscriptFile("m.pwn"); err == nil {
		t.Fatalf("fs save to dir should fail")
	}
	dlg.savePath = filepath.Join(tmp, "fs.pwn")
	if p, err := app.PickAndSaveFilterscriptFile("m.pwn"); err != nil || p == nil {
		t.Fatalf("PickAndSaveFilterscriptFile failed: %v", err)
	}

	_ = app.PlayStart(true)
	_ = app.PlayStep(mission.PlayInput{Action: "tick", DT: 0.5})
	app.PlayStop()

	// RecordSceneVideo + PickAndRecordSceneVideo (cancel, mp4, non-mp4, error).
	dlg.savePath = ""
	if r, err := app.PickAndRecordSceneVideo("orbit", "", 0, 0, 0, true); err != nil || r != nil {
		t.Fatalf("cancelled record should return nil")
	}
	dlg.savePath = filepath.Join(tmp, "rec.mp4")
	if r, err := app.PickAndRecordSceneVideo("orbit", "", 160, 90, 4, true); err != nil || r == nil {
		t.Fatalf("PickAndRecordSceneVideo mp4 failed: %v", err)
	}
	dlg.savePath = filepath.Join(tmp, "rec.webm")
	if _, err := app.PickAndRecordSceneVideo("shot", "", 0, 0, 0, false); err == nil {
		t.Fatalf("shot with no shots should fail")
	}
	if CleanDefaultPath("/a/b/c.pwn") != "c.pwn" {
		t.Fatalf("CleanDefaultPath failed")
	}

	// Dialog provider returning error.
	dlg.err = errors.New("dialog err")
	if _, err := app.PickAndMountGameDir(); err == nil {
		t.Fatalf("expected dialog error")
	}
}
