package scene

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
)

func TestParseElementKind(t *testing.T) {
	all := []ElementKind{
		KindObject, KindVehicle, KindPickup, KindLabel, KindActor, KindClass,
		KindGangzone, KindMapicon, KindNpc, KindPathpoint, KindSound, KindCheckpoint, KindArea,
	}
	for _, k := range all {
		got, ok := ParseElementKind("  " + strings.ToUpper(string(k)) + " ")
		if !ok || got != k {
			t.Fatalf("ParseElementKind(%q) = (%q, %v)", k, got, ok)
		}
	}
	if _, ok := ParseElementKind("unknown"); ok {
		t.Fatalf("expected false for unknown element kind")
	}
}

func TestMaterialOverrideJSON(t *testing.T) {
	tex := MaterialOverride{
		Kind: "texture", Slot: 0, SourceModel: 19297, TxdName: "matcolours", TextureName: "white", ColorARGB: 0xFFFF0000,
	}
	b, err := json.Marshal(tex)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["kind"] != "texture" || m["txd_name"] != "matcolours" {
		t.Fatalf("unexpected texture JSON: %s", b)
	}

	txt := MaterialOverride{
		Kind: "text", Slot: 1, Text: "OPEN", MaterialSize: 90, FontFace: "Arial", FontSize: 24, Bold: true,
		FontColorARGB: 0xFFFFFFFF, BackColorARGB: 0xFF000000, Alignment: 1,
	}
	b2, err := json.Marshal(txt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b2), `"material_size":90`) || !strings.Contains(string(b2), `"kind":"text"`) {
		t.Fatalf("unexpected text JSON: %s", b2)
	}
}

func TestMapDocumentLifecycleAndUndoRedo(t *testing.T) {
	doc := NewMapDocument("test", "")
	if doc.Format != PawnFormatStreamer {
		t.Fatalf("default format should be streamer")
	}
	doc.SetFormat(PawnFormatNative)
	if !doc.Dirty || doc.Format != PawnFormatNative {
		t.Fatalf("SetFormat should mark dirty")
	}
	doc.MarkClean()
	if doc.Dirty {
		t.Fatalf("MarkClean failed")
	}

	// AddElement consumes metadata keys.
	o1 := doc.AddElement(KindObject, 19353, math3d.Vec3{X: 1, Y: 2, Z: 3}, math3d.RotationDegrees{Z: 90}, map[string]string{
		"name":            "Wall",
		"group":           "Shop",
		"world":           "2",
		"interior":        "1",
		"draw_distance":   "150",
		"stream_distance": "200",
		"custom":          "val",
	})
	if o1.Label == nil || *o1.Label != "Wall" || o1.Group == nil || *o1.Group != "Shop" || o1.WorldID != 2 || o1.InteriorID != 1 || o1.DrawDistance != 150 || o1.StreamDistance != 200 || o1.Extra["custom"] != "val" {
		t.Fatalf("AddElement metadata mismatch: %+v", o1)
	}
	if _, ok := doc.GetObject(o1.ID); !ok {
		t.Fatalf("GetObject failed")
	}
	if _, ok := doc.GetObject(99999); ok {
		t.Fatalf("GetObject should miss")
	}

	// AddObject + DuplicateObject + Clone with nil slices/maps.
	o2 := doc.AddObject(1271, math3d.Vec3{X: 10}, math3d.RotationDegrees{})
	sd := [3]float64{1, 2, 3}
	doc.Objects[1].SourceDegrees = &sd
	doc.Objects[1].Materials = nil
	doc.Objects[1].Extra = nil
	dup, err := doc.DuplicateObject(o2.ID, math3d.Vec3{X: 5})
	if err != nil || dup.Position.X != 15 || dup.SourceDegrees == nil {
		t.Fatalf("DuplicateObject failed: %+v %v", dup, err)
	}
	if _, err := doc.DuplicateObject(99999, math3d.Vec3{}); err != ErrObjectNotFound {
		t.Fatalf("expected ErrObjectNotFound")
	}

	// UpdateTransform: same rotation preserves SourceDegrees; changed rotation clears it.
	if err := doc.UpdateTransform(dup.ID, math3d.Vec3{X: 20}, dup.Rotation); err != nil {
		t.Fatal(err)
	}
	gotDup, _ := doc.GetObject(dup.ID)
	if gotDup.SourceDegrees == nil {
		t.Fatalf("same rotation should preserve SourceDegrees")
	}
	if err := doc.UpdateTransform(dup.ID, math3d.Vec3{X: 21}, math3d.RotationDegrees{Z: 45}); err != nil {
		t.Fatal(err)
	}
	gotDup, _ = doc.GetObject(dup.ID)
	if gotDup.SourceDegrees != nil {
		t.Fatalf("changed rotation should clear SourceDegrees")
	}
	if err := doc.UpdateTransform(99999, math3d.Vec3{}, math3d.RotationDegrees{}); err != ErrObjectNotFound {
		t.Fatalf("expected ErrObjectNotFound")
	}

	// UpdateProperties.
	if err := doc.UpdateProperties(o1.ID, map[string]string{
		"model": "1234", "name": "Renamed", "group": "", "world": "5", "interior": "3",
		"draw_distance": "250", "stream_distance": "260", "custom": "", "extra_k": "extra_v",
	}); err != nil {
		t.Fatal(err)
	}
	gotO1, _ := doc.GetObject(o1.ID)
	if gotO1.ModelID != 1234 || *gotO1.Label != "Renamed" || gotO1.Group != nil || gotO1.Extra["extra_k"] != "extra_v" {
		t.Fatalf("UpdateProperties failed: %+v", gotO1)
	}
	if err := doc.UpdateProperties(99999, map[string]string{"name": "x"}); err != ErrObjectNotFound {
		t.Fatalf("expected ErrObjectNotFound")
	}

	// Materials: SetMaterial sorting & replacement + ClearMaterial single & all.
	if err := doc.SetMaterial(o1.ID, MaterialOverride{Kind: "texture", Slot: 16}); err != ErrInvalidMaterialSlot {
		t.Fatalf("expected ErrInvalidMaterialSlot")
	}
	if err := doc.SetMaterial(99999, MaterialOverride{Kind: "texture", Slot: 0}); err != ErrObjectNotFound {
		t.Fatalf("expected ErrObjectNotFound")
	}
	if err := doc.SetMaterial(o1.ID, MaterialOverride{Kind: "texture", Slot: 2, TextureName: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := doc.SetMaterial(o1.ID, MaterialOverride{Kind: "texture", Slot: 0, TextureName: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := doc.SetMaterial(o1.ID, MaterialOverride{Kind: "texture", Slot: 2, TextureName: "b2"}); err != nil {
		t.Fatal(err)
	}
	gotO1, _ = doc.GetObject(o1.ID)
	if len(gotO1.Materials) != 2 || gotO1.Materials[0].Slot != 0 || gotO1.Materials[1].TextureName != "b2" {
		t.Fatalf("materials mismatch: %+v", gotO1.Materials)
	}
	if err := doc.ClearMaterial(99999, 0); err != ErrObjectNotFound {
		t.Fatalf("expected ErrObjectNotFound")
	}
	if err := doc.ClearMaterial(o1.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := doc.ClearMaterial(o1.ID, -1); err != nil {
		t.Fatal(err)
	}

	// DeleteObject & Removals.
	if err := doc.DeleteObject(99999); err != ErrObjectNotFound {
		t.Fatalf("expected ErrObjectNotFound")
	}
	if err := doc.DeleteObject(dup.ID); err != nil {
		t.Fatal(err)
	}
	rem := doc.AddRemoval(3563, math3d.Vec3{X: 1, Y: 2, Z: 3}, 0.5)
	if err := doc.RemoveRemoval(99999); err != ErrRemovalNotFound {
		t.Fatalf("expected ErrRemovalNotFound")
	}
	if err := doc.RemoveRemoval(rem.ID); err != nil {
		t.Fatal(err)
	}

	// History summary & full undo + redo cycle.
	summary := doc.HistorySummary()
	if len(summary) == 0 {
		t.Fatalf("expected undo history")
	}
	snap := doc.Snapshot()
	if !snap.CanUndo || snap.CanRedo {
		t.Fatalf("unexpected snapshot undo/redo flags")
	}
	for doc.Undo() {
	}
	if doc.Undo() {
		t.Fatalf("undo on empty stack should return false")
	}
	for doc.Redo() {
	}
	if doc.Redo() {
		t.Fatalf("redo on empty stack should return false")
	}

	// Clone with Path set & InsertImported* + ClearAll.
	p := "/tmp/map.pwn"
	doc.Path = &p
	cloned := doc.Clone()
	if cloned.Path == nil || *cloned.Path != p {
		t.Fatalf("Clone did not copy Path")
	}
	doc.InsertImportedObject(PlacedObject{Kind: KindObject, ModelID: 100})
	doc.InsertImportedRemoval(200, math3d.Vec3{}, 1.0)
	if n := doc.ClearAll(); n == 0 || len(doc.Objects) != 0 || len(doc.Removals) != 0 {
		t.Fatalf("ClearAll failed")
	}

	// Undo cap (> MaxUndoSteps).
	for i := 0; i < MaxUndoSteps+5; i++ {
		doc.AddObject(int32(i), math3d.Vec3{}, math3d.RotationDegrees{})
	}
	if len(doc.undoStack) != MaxUndoSteps {
		t.Fatalf("expected undo stack capped at %d, got %d", MaxUndoSteps, len(doc.undoStack))
	}
}

func TestScratchSessions(t *testing.T) {
	doc := NewMapDocument("sess", PawnFormatStreamer)
	doc.AddObject(100, math3d.Vec3{}, math3d.RotationDegrees{})

	if _, _, err := doc.CommitSession("a"); err != ErrNoActiveSession {
		t.Fatalf("expected ErrNoActiveSession")
	}
	if _, _, err := doc.RollbackSession("a"); err != ErrNoActiveSession {
		t.Fatalf("expected ErrNoActiveSession")
	}

	n, err := doc.BeginSession("agent1", "s1")
	if err != nil || n != 1 || !doc.HasAnySession() {
		t.Fatalf("BeginSession failed: %d %v", n, err)
	}
	if sid, ok := doc.HasSession("agent1"); !ok || sid != "s1" {
		t.Fatalf("HasSession mismatch")
	}
	if _, err := doc.BeginSession("agent1", "s2"); err == nil {
		t.Fatalf("same agent double session should fail")
	}
	if _, err := doc.BeginSession("agent2", "s2"); err == nil {
		t.Fatalf("other agent session should fail")
	}

	doc.AddObject(200, math3d.Vec3{}, math3d.RotationDegrees{})
	// Force snapshotNextID > NextID branch on rollback to ensure non-rewinding guard.
	doc.NextID = 1
	sid, count, err := doc.RollbackSession("agent1")
	if err != nil || sid != "s1" || count != 1 || doc.HasAnySession() || doc.NextID < 2 {
		t.Fatalf("RollbackSession failed: sid=%q count=%d nextID=%d err=%v", sid, count, doc.NextID, err)
	}

	if _, err := doc.BeginSession("agent1", "s3"); err != nil {
		t.Fatal(err)
	}
	doc.AddObject(300, math3d.Vec3{}, math3d.RotationDegrees{})
	sid, count, err = doc.CommitSession("agent1")
	if err != nil || sid != "s3" || count != 2 || doc.HasAnySession() {
		t.Fatalf("CommitSession failed: %q %d %v", sid, count, err)
	}
}
