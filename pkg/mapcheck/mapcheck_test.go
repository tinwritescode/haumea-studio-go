package mapcheck

import (
	"math"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

func openSyntheticGame(t *testing.T) *gta.GameMount {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "gtasa")
	script := filepath.Join("..", "..", "tests", "fixtures", "fixture", "make_game.py")
	if out, err := exec.Command("python3", script, dir).CombinedOutput(); err != nil {
		t.Fatalf("make_game.py failed: %v\n%s", err, out)
	}
	gm, err := gta.OpenGameMount(dir)
	if err != nil {
		t.Fatal(err)
	}
	return gm
}

func TestGroundingAndMapCheck(t *testing.T) {
	gm := openSyntheticGame(t)

	// KindGroundOffset branches (with and without game).
	if KindGroundOffset(scene.KindActor, 0, gm) != 1.0 {
		t.Fatalf("actor offset should be 1.0")
	}
	if KindGroundOffset(scene.KindVehicle, 411, nil) != 0.75 {
		t.Fatalf("vehicle default offset should be 0.75")
	}
	if KindGroundOffset(scene.KindVehicle, 4206, gm) <= 0.05 {
		t.Fatalf("vehicle with col offset failed")
	}
	if KindGroundOffset(scene.KindLabel, 0, gm) != 1.6 || KindGroundOffset(scene.KindCheckpoint, 0, gm) != 0 {
		t.Fatalf("label/checkpoint offsets failed")
	}
	if KindGroundOffset(scene.KindObject, 4206, nil) != 0 {
		t.Fatalf("object nil game offset should be 0")
	}

	// Ground exemption checks.
	if !IsExplicitlyFloating(&scene.PlacedObject{Extra: map[string]string{"allow_floating": "yes"}}) {
		t.Fatalf("allow_floating failed")
	}
	if !IsExplicitlyFloating(&scene.PlacedObject{Extra: map[string]string{"grounded": "false"}}) {
		t.Fatalf("grounded=false failed")
	}
	if !IsGroundExempt(&scene.PlacedObject{Kind: scene.KindObject, Extra: map[string]string{"allow_floating": "1"}}) {
		t.Fatalf("explicitly floating should be exempt")
	}
	if !IsGroundExempt(&scene.PlacedObject{Kind: scene.KindObject, ModelID: 19282}) {
		t.Fatalf("light model should be exempt")
	}
	if !IsGroundExempt(&scene.PlacedObject{Kind: scene.KindLabel}) {
		t.Fatalf("label should be exempt")
	}
	if severityRank(SeverityNote) != 2 {
		t.Fatalf("SeverityNote rank should be 2")
	}

	// Grounding on PershingPool (4206 at 1479.55, -1639.61, 13.65) + placed object support + SnapZForElement.
	doc := scene.NewMapDocument("check", scene.PawnFormatNative)
	base := doc.AddObject(4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 13.65}, math3d.RotationDegrees{})
	// Snap onto placed object / world.
	snappedZ, ok := SnapZForElement(scene.KindObject, 4206, 1479.55, -1639.61, 20.0, ScopeAny, doc.Objects, nil, gm)
	if !ok {
		t.Fatalf("SnapZForElement failed")
	}
	if _, ok := SnapZForElement(scene.KindObject, 4206, 9999, 9999, 10, ScopeAny, doc.Objects, nil, gm); ok {
		t.Fatalf("SnapZForElement over ocean should miss")
	}
	// Placed object with different interior/world/far/no-col/non-object skipped in FindSupportSurfaceZ.
	doc.AddElement(scene.KindVehicle, 411, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 14.0}, math3d.RotationDegrees{}, nil)
	doc.AddElement(scene.KindObject, 4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: snappedZ}, math3d.RotationDegrees{}, map[string]string{"interior": "2"})
	doc.AddObject(4206, math3d.Vec3{X: 1600, Y: -1639.61, Z: 13.65}, math3d.RotationDegrees{})
	doc.AddObject(999999, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 13.65}, math3d.RotationDegrees{}) // no col, undefined model
	// Floating object, buried object, no-ground object, exempt object, non-finite, out-of-bounds.
	doc.AddObject(4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: snappedZ + 5.0}, math3d.RotationDegrees{}) // floating
	doc.AddObject(4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: snappedZ - 2.0}, math3d.RotationDegrees{}) // buried
	doc.AddObject(4206, math3d.Vec3{X: 8888, Y: 8888, Z: 10.0}, math3d.RotationDegrees{})                 // no ground
	doc.AddObject(19281, math3d.Vec3{X: 8888, Y: 8888, Z: 10.0}, math3d.RotationDegrees{})                // exempt light
	doc.AddObject(4206, math3d.Vec3{X: math.NaN()}, math3d.RotationDegrees{})                             // non-finite
	doc.AddObject(4206, math3d.Vec3{X: 25000, Y: 0, Z: 10}, math3d.RotationDegrees{})                     // out of bounds
	doc.AddElement(scene.KindCheckpoint, 1317, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 14}, math3d.RotationDegrees{}, nil)

	// Wide fallback path + incompatible interior scope skip.
	if _, ok := FindSupportSurfaceZ(1479.55, -1639.61, 150.0, 40.0, base.ID, SupportScope{WorldID: 0, InteriorID: 0}, doc.Objects, nil, gm); !ok {
		t.Fatalf("expected wide GroundZAt fallback hit")
	}

	rep := RunMapCheck(doc, gm)
	if rep.Errors < 2 || rep.Warnings < 4 {
		t.Fatalf("unexpected report counts: %+v", rep)
	}

	// Test all global limit errors without game (fast).
	limDoc := scene.NewMapDocument("limits", scene.PawnFormatNative)
	for i := 0; i <= MaxNativeObjects; i++ {
		limDoc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindObject, ModelID: 1271})
	}
	for i := 0; i <= MaxVehicles; i++ {
		limDoc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindVehicle, ModelID: 411})
	}
	for i := 0; i <= MaxPickups; i++ {
		limDoc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindPickup, ModelID: 1240})
	}
	for i := 0; i <= MaxGangzones; i++ {
		limDoc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindGangzone})
	}
	for i := 0; i <= MaxMapicons; i++ {
		limDoc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindMapicon, ModelID: 6})
	}
	limRep := RunMapCheck(limDoc, nil)
	if limRep.Errors != 4 || limRep.Warnings != 1 {
		t.Fatalf("expected 4 limit errors + 1 warning, got %+v", limRep)
	}
}
