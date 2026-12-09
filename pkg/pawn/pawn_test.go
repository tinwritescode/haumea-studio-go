package pawn

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

func TestGoldenPawnRoundtrips(t *testing.T) {
	fixtures := []string{"hv_rotation.pwn", "hv_native.pwn", "hv_streamer.pwn", "hv_removals.pwn"}
	for _, name := range fixtures {
		p := filepath.Join("..", "..", "tests", "fixtures", "pawn", "maps", name)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		doc1, rep1 := ParseMapFile(p, string(raw))
		out1 := ExportPawn(doc1)
		doc2, _ := ParsePawn(doc1.MapName, out1)
		out2 := ExportPawn(doc2)
		if out1 != out2 {
			t.Fatalf("roundtrip not idempotent for %s:\n--- out1 ---\n%s\n--- out2 ---\n%s", name, out1, out2)
		}
		switch name {
		case "hv_rotation.pwn":
			if len(doc1.Objects) != 8 || !strings.Contains(out1, "89.999992, -45.199764, -89.999961") {
				t.Fatalf("hv_rotation failed: objs=%d", len(doc1.Objects))
			}
		case "hv_native.pwn":
			if doc1.Format != scene.PawnFormatNative || len(doc1.Objects) < 18 || rep1.MaterialsImported != 2 || rep1.RemovalsImported != 1 {
				t.Fatalf("hv_native mismatch: format=%s objs=%d rep=%+v", doc1.Format, len(doc1.Objects), rep1)
			}
			if doc1.Objects[1].Group == nil || *doc1.Objects[1].Group != "Shop" {
				t.Fatalf("hv_native group mismatch: %+v", doc1.Objects[1].Group)
			}
		case "hv_streamer.pwn":
			if doc1.Format != scene.PawnFormatStreamer || len(doc1.Objects) < 20 || rep1.MaterialsImported != 2 {
				t.Fatalf("hv_streamer mismatch: format=%s objs=%d rep=%+v", doc1.Format, len(doc1.Objects), rep1)
			}
			wantLine := `CreateDynamic3DTextLabel("Welcome", 0xFFFF00FF, 1602.000000, -1900.000000, 14.000000, 25.00, INVALID_PLAYER_ID, INVALID_VEHICLE_ID, 1, 0, -1, -1, 200.00);`
			if !strings.Contains(out1, wantLine) {
				t.Fatalf("hv_streamer missing expected label line:\n%s", out1)
			}
		case "hv_removals.pwn":
			if len(doc1.Removals) != 2 || len(doc1.Objects) != 1 {
				t.Fatalf("hv_removals mismatch")
			}
		}
	}
}

func TestMTAAndIPLAndAllPawnBranches(t *testing.T) {
	// MTA .map import + malformed lines.
	mtaSrc := `
<map>
  <object id="obj1" model="1271" posX="1" posY="2" posZ="3" rotX="10" rotY="20" rotZ="30" interior="1" dimension="2" />
  <object model="1271" posX="1" posY="2" posZ="3" />
  <object model="1271" />
  <object model="bad" posX="1" posY="2" posZ="3" />
  <vehicle id="veh1" model="411" posX="4" posY="5" posZ="6" rotZ="90" />
  <vehicle model="411" />
  <vehicle model="bad" posX="4" posY="5" posZ="6" />
  <removeWorldObject model="3563" posX="1" posY="2" posZ="3" radius="5.0" />
  <removeWorldObject model="3563" />
  <removeWorldObject model="bad" posX="1" posY="2" posZ="3" radius="5.0" />
</map>
`
	mtaDoc, mtaRep := ParseMapFile("/tmp/test.map", mtaSrc)
	if mtaRep.ObjectsImported != 3 || mtaRep.RemovalsImported != 1 || mtaDoc.Path == nil {
		t.Fatalf("MTA import failed: %+v", mtaRep)
	}
	if _, ok := xmlAttr(`foo="unterminated`, "foo"); ok {
		t.Fatalf("unterminated attr should fail")
	}

	// IPL import + empty stem fallback.
	iplDoc, iplRep := ParseMapFile(".ipl", "inst\n100, crate, 0, 1, 2, 3, 0, 0, 0, 1, -1\nend\n")
	if iplRep.ObjectsImported != 1 || iplDoc.MapName != "imported_map" {
		t.Fatalf("IPL import failed: %s %+v", iplDoc.MapName, iplRep)
	}

	// Comprehensive Pawn parse covering CreatePlayerObject, CreateDynamicObjectEx,
	// SetPlayerObjectMaterial/Text, SetVehicleVirtualWorld/NumberPlate, SetActorVirtualWorld,
	// GangZoneShowForAll, CreateDynamicSphere/Circle, STREAMER_* constants, @float, escapes, etc.
	src := `
new o1 = CreatePlayerObject(playerid, 19353, 1.0, 2.0, 3.0, 0.0, 0.0, 0.0, 150.0); // lbl @float
SetPlayerObjectMaterial(playerid, o1, 1, 19297, "txd", "tex", 0xFF112233);
SetPlayerObjectMaterial(playerid, o1, 0, 19297, "txd", "tex0", 0xFF112233);
SetPlayerObjectMaterial(playerid, o1, 0, 19297, "txd", "tex0_rep");
SetPlayerObjectMaterialText(playerid, o1, "hi\n\r\t\"\\\q", 2, 90, "Arial", 24, 0, -1, 0, 1);
new rcp = CreateDynamicRaceCP(0, 1, 2, 3, 4, 5, 6, 8.0);
new o2 = CreateDynamicObjectEx(1271, 2.0, 3.0, 4.0, 0.0, 0.0, 0.0, STREAMER_OBJECT_SD, STREAMER_OBJECT_DD);
new o3 = CreateObject(1271, 3.0, 4.0, 5.0, 0.0, 0.0, 0.0, STREAMER_UNKNOWN_CONST);
new v = CreateVehicle(411, 1, 2, 3, 90, 0, 0, 60);
SetVehicleVirtualWorld(v, 5);
SetVehicleNumberPlate(v, "VLC-01");
new a = CreateActor(105, 1, 2, 3, 90);
SetActorVirtualWorld(a, 2);
new gz = GangZoneCreate(0, 0, 10, 10);
GangZoneShowForAll(gz, 0xFF0000FF);
new s = CreateDynamicSphere(1, 2, 3, 5.0);
new c = CreateDynamicCircle(1, 2, 5.0);
new n = NPC_Create("Ghost"); // @float
NPC_SetVirtualWorld(n, 3);
NPC_SetInterior(n, 1);
CreateUnknownThing(1, (2, 3), "a\"b\\c");
not_a_call;
`
	doc, rep := ParsePawn("99-test!", src)
	if len(rep.SkippedCalls) != 1 || rep.SkippedCalls[0] != "CreateUnknownThing" {
		t.Fatalf("expected CreateUnknownThing skipped, got %v", rep.SkippedCalls)
	}
	// Cover missing object ID in applyImportedMaterial & non-string parsePawnString.
	applyImportedMaterial(doc, 999999, scene.MaterialOverride{Slot: 0})
	if _, ok := parsePawnString("notquoted"); ok {
		t.Fatalf("unquoted string should fail")
	}
	if _, ok := parseU32("0xFF"); !ok {
		t.Fatalf("hex parseU32 failed")
	}
	if _, ok := parseI32("0x10"); !ok {
		t.Fatalf("hex parseI32 failed")
	}
	if EscapePawnString("a\\b\"c\nd\re\tf") != `a\\b\"c\nd\re\tf` {
		t.Fatalf("EscapePawnString mismatch")
	}

	// Export both Streamer and Native covering every branch (empty defaults, plain actor, plain gangzone, area native, zero distances, empty NPC name).
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindActor, ModelID: 10})
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindGangzone, Position: math3d.Vec3{X: 5, Y: 5}})
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindPickup, ModelID: 1240})
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindLabel})
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindMapicon, ModelID: 5})
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindCheckpoint, ModelID: 1317})
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindNpc, ModelID: 7})
	nLbl := "LabeledBot"
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindNpc, ModelID: 8, Label: &nLbl})
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindSound})
	doc.InsertImportedObject(scene.PlacedObject{Kind: scene.KindPathpoint})

	outStreamer := ExportPawn(doc)
	doc.SetFormat(scene.PawnFormatNative)
	outNative := ExportPawn(doc)
	if !strings.Contains(outStreamer, "CreateDynamicSphere") || !strings.Contains(outNative, "// Area at") {
		t.Fatalf("export missing expected area lines")
	}
	if absDiff(2, 5) != 3 || absDiff(5, 2) != 3 {
		t.Fatalf("absDiff failed")
	}
}
