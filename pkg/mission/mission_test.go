package mission

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

func boolPtr(b bool) *bool    { return &b }
func u8Ptr(v uint8) *uint8    { return &v }
func i32Ptr(v int32) *int32   { return &v }
func f64Ptr(v float64) *float64 { return &v }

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

func makeFullMission() *MissionSpec {
	zMain := "zone_main"
	spec := &MissionSpec{
		ID:            "grove_heist",
		Title:         "Grove Heist",
		Command:       "heist",
		Format:        scene.PawnFormatStreamer,
		TargetRuntime: RuntimeOpenMp,
		StartPosition: math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 14.0},
		StartHeading:  90.0,
		PlayerSkin:    105,
		Environment:   &MissionEnvironment{Hour: 21, Minute: 30, Weather: 1},
		Zones: []SceneZone{
			{ID: zMain, Name: "Plaza", Center: math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 14.0}, Group: strPtr("PlazaGrp")},
		},
		Entities: []MissionEntitySpec{
			{
				Key: "gate", Kind: scene.KindObject, ModelID: 4206,
				Position: math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 15.0}, Zone: &zMain, Group: strPtr("PlazaGrp"), Label: strPtr("MainGate"),
				Materials: []scene.MaterialOverride{
					{Kind: "texture", Slot: 0, SourceModel: 19297, TxdName: "matcolours", TextureName: "white", ColorARGB: 0xFFFF0000},
					{Kind: "text", Slot: 1, Text: "GATE", MaterialSize: 90, FontFace: "Arial", FontSize: 24, Bold: true, FontColorARGB: 0xFFFFFFFF},
				},
			},
			{Key: "getaway", Kind: scene.KindVehicle, ModelID: 411, Position: math3d.Vec3{X: 1484, Y: -1640, Z: 14}, Zone: &zMain, Extra: map[string]string{"plate": "HEIST", "color1": "1"}},
			{Key: "boss", Kind: scene.KindActor, ModelID: 105, Position: math3d.Vec3{X: 1482, Y: -1639, Z: 14}, Zone: &zMain, Extra: map[string]string{"anim_lib": "PED", "anim_name": "IDLE_stance"}},
			{Key: "briefcase", Kind: scene.KindPickup, ModelID: 1210, Position: math3d.Vec3{X: 1486, Y: -1640, Z: 14}, Zone: &zMain},
			{Key: "sign_lbl", Kind: scene.KindLabel, ModelID: 1239, Position: math3d.Vec3{X: 1480, Y: -1638, Z: 15}, Label: strPtr("Welcome")},
			{Key: "icon1", Kind: scene.KindMapicon, ModelID: 6, Position: math3d.Vec3{X: 1480, Y: -1638, Z: 14}},
			{Key: "turf", Kind: scene.KindGangzone, Position: math3d.Vec3{X: 1480, Y: -1638, Z: 14}, Extra: map[string]string{"min_x": "1470.0"}},
		},
		Stages: []MissionStage{
			{
				ID: "talk_boss", Title: "Talk to Boss", Objective: "Speak with the boss", Zone: &zMain,
				Trigger: StageTrigger{Kind: "interact_actor", EntityKey: strPtr("boss")},
				OnEnter: []MissionAction{
					{Kind: "send_message", Text: "Go talk to boss"},
					{Kind: "game_text", Text: "~y~Talk", Style: float64(3)},
					{Kind: "set_weather_time", Hour: 22, Weather: 2},
					{Kind: "set_camera", Position: &math3d.Vec3{X: 1475, Y: -1635, Z: 18}, Target: &math3d.Vec3{X: 1482, Y: -1639, Z: 14}},
					{Kind: "restore_camera"},
				},
				OnComplete: []MissionAction{
					{Kind: "play_actor_anim", EntityKey: "boss", Library: "DEALER", Name: "DEALER_IDLE"},
					{Kind: "move_object", EntityKey: "gate", Position: &math3d.Vec3{X: 1480, Y: -1640, Z: 18}, Rotation: &math3d.RotationDegrees{Z: 90}},
				},
				NextStage: strPtr("choose_plan"),
			},
			{
				ID: "choose_plan", Title: "Choose Plan", Objective: "Pick loud or cancel", Zone: &zMain,
				Trigger: StageTrigger{Kind: "dialog_choice", DialogID: 700, ExpectedButton: u8Ptr(1), ListItem: i32Ptr(0)},
				OnEnter: []MissionAction{
					{Kind: "show_dialog", DialogID: 700, Style: "list", Title: "Plan", Body: "Loud\nStealth", Button2: "Abort"},
				},
				Branches: map[string]string{"0": "grab_case", "cancel": "abort_stage"},
			},
			{
				ID: "grab_case", Title: "Grab Case", Objective: "Collect briefcase", Zone: &zMain,
				Trigger: StageTrigger{Kind: "pickup", EntityKey: strPtr("briefcase")},
				OnEnter: []MissionAction{
					{Kind: "set_checkpoint", Position: &math3d.Vec3{X: 1486, Y: -1640, Z: 14}},
					{Kind: "disable_checkpoint"},
				},
				NextStage: strPtr("enter_car"),
			},
			{
				ID: "enter_car", Title: "Enter Getaway", Objective: "Board vehicle", Zone: &zMain,
				Trigger:   StageTrigger{Kind: "enter_vehicle", EntityKey: strPtr("getaway")},
				NextStage: strPtr("drive_cp"),
			},
			{
				ID: "drive_cp", Title: "Drive CP", Objective: "Reach dropoff", Zone: &zMain,
				Trigger:   StageTrigger{Kind: "enter_checkpoint", Position: &math3d.Vec3{X: 1490, Y: -1640, Z: 14}},
				NextStage: strPtr("radio_cmd"),
			},
			{
				ID: "radio_cmd", Title: "Radio In", Objective: "Use /radio", Zone: &zMain,
				Trigger:   StageTrigger{Kind: "command", Command: "radio"},
				NextStage: strPtr("wait_timer"),
			},
			{
				ID: "wait_timer", Title: "Hold Out", Objective: "Wait 0.5s", Zone: &zMain,
				Trigger: StageTrigger{Kind: "timer", Seconds: 0.5},
				OnComplete: []MissionAction{
					{Kind: "give_reward", Money: 5000, Score: 10, Message: strPtr("Paid!")},
					{Kind: "complete_mission", Summary: strPtr("Heist Done")},
				},
			},
			{
				ID: "abort_stage", Title: "Aborted", Objective: "Aborted", Zone: &zMain,
				Trigger:    StageTrigger{Kind: "timer", Seconds: 0.2},
				OnComplete: []MissionAction{{Kind: "fail_mission", Reason: "Player aborted"}},
			},
		},
		Shots: []CameraShot{
			{ID: "intro", Name: "Intro", Keyframes: []CameraKeyframe{{TimeSec: 0, Position: [3]float64{0, 0, 10}}}},
		},
		CustomPawnHooks: map[string]string{"OnFilterScriptInit": "// custom hook"},
	}
	spec.ApplyDefaults()
	return spec
}

func TestMissionValidationAndSync(t *testing.T) {
	gm := openSyntheticGame(t)
	spec := makeFullMission()
	doc := scene.NewMapDocument("heist", scene.PawnFormatStreamer)
	doc.AddObject(1271, math3d.Vec3{}, math3d.RotationDegrees{}) // non-mission object kept
	ids := SyncMissionEntitiesToDocument(spec, doc, gm, true)
	if len(ids) != len(spec.Entities) {
		t.Fatalf("expected %d synced entities, got %d", len(spec.Entities), len(ids))
	}
	// Sync again with replaceExisting=true and false (hits both delete paths).
	_ = SyncMissionEntitiesToDocument(spec, doc, gm, false)
	_ = SyncMissionEntitiesToDocument(spec, doc, gm, true)

	if diags := ValidateMission(spec, doc); len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid mission, got %+v", diags)
	}
	if _, ok := ResolveEntityPosition("gate", spec, doc); !ok {
		t.Fatalf("ResolveEntityPosition from doc failed")
	}
	if _, ok := ResolveEntityPosition("gate", spec, nil); !ok {
		t.Fatalf("ResolveEntityPosition from spec failed")
	}
	if _, ok := ResolveEntityPosition("missing", spec, doc); ok {
		t.Fatalf("ResolveEntityPosition should miss")
	}

	// Cover helper methods and all validation diagnostics.
	if SanitizeMissionID("  My Mission! #1 ") != "my_mission___1" || SanitizeMissionID("___") != "mission" {
		t.Fatalf("SanitizeMissionID failed")
	}
	empty := &MissionSpec{}
	empty.ApplyDefaults()
	emptyEnt := &MissionSpec{Entities: []MissionEntitySpec{{Key: "k"}}}
	emptyEnt.ApplyDefaults()
	_ = SyncMissionEntitiesToDocument(&MissionSpec{ID: "x", Entities: []MissionEntitySpec{{Key: "nil_ext", Kind: scene.KindObject}}}, scene.NewMapDocument("x", scene.PawnFormatStreamer), nil, false)
	if empty.NormalizedCommand() != "/startmission" {
		t.Fatalf("default NormalizedCommand failed")
	}
	empty.Command = "/go"
	if empty.NormalizedCommand() != "/go" {
		t.Fatalf("slash NormalizedCommand failed")
	}
	for _, st := range []DialogStyle{DialogMsgbox, DialogInput, DialogList, DialogPassword} {
		if st.PawnConst() == "" {
			t.Fatalf("empty PawnConst")
		}
	}
	if (MissionAction{Style: 2}).GameTextStyleVal() != 2 || (MissionAction{Style: uint8(5)}).GameTextStyleVal() != 5 || (MissionAction{}).GameTextStyleVal() != 4 {
		t.Fatalf("GameTextStyleVal failed")
	}
	if (MissionAction{}).DialogStyleVal() != DialogMsgbox {
		t.Fatalf("default DialogStyleVal failed")
	}
	if (StageTrigger{}).ExpectedBtn() != 1 {
		t.Fatalf("default ExpectedBtn failed")
	}

	// Trigger every single diagnostic code.
	bad := &MissionSpec{
		Zones: []SceneZone{{ID: "z1", Name: "Z1"}},
		Entities: []MissionEntitySpec{
			{Key: ""},
			{Key: "dup"},
			{Key: "dup"},
		},
		Stages: []MissionStage{
			{
				ID: "s1", Zone: strPtr("bad_zone"),
				Trigger:   StageTrigger{Kind: "interact_actor", EntityKey: strPtr("missing_actor")},
				OnEnter:   []MissionAction{{Kind: "move_object", EntityKey: "missing_obj"}},
				NextStage: strPtr("s2"),
				Branches:  map[string]string{"0": "missing_branch", "1": "s1"},
			},
			{
				ID:        "s2",
				NextStage: strPtr("s1"), // cycle triggers visited[id] return
				Trigger:   StageTrigger{Kind: "pickup", EntityKey: strPtr("missing_p")},
			},
			{
				ID:        "s3_dup",
				NextStage: strPtr("missing_next"),
				Trigger:   StageTrigger{Kind: "pickup", EntityKey: strPtr("missing_p")},
			},
			{
				ID:      "s3_dup", // duplicate stage id
				Trigger: StageTrigger{Kind: "timer", Seconds: 0},
			},
			{
				ID: "unreachable",
				Trigger: StageTrigger{Kind: "timer", Seconds: 0},
			},
		},
	}
	badDiags := ValidateMission(bad, doc)
	if len(badDiags) < 9 {
		t.Fatalf("expected many diagnostics, got %d: %+v", len(badDiags), badDiags)
	}
	noStageDiags := ValidateMission(&MissionSpec{}, nil)
	if len(noStageDiags) != 3 {
		t.Fatalf("expected 3 empty mission diagnostics, got %+v", noStageDiags)
	}
}

func TestFilterscriptGenAnalysisAndCompile(t *testing.T) {
	spec := makeFullMission()
	doc := scene.NewMapDocument("fs", scene.PawnFormatStreamer)
	doc.AddRemoval(3563, math3d.Vec3{X: 1, Y: 2, Z: 3}, 0.5)
	SyncMissionEntitiesToDocument(spec, doc, nil, true)

	// Open.mp + Streamer generation.
	codeStreamer := GenerateFilterscript(spec, doc)
	if !strings.Contains(codeStreamer, "#include <open.mp>") || !strings.Contains(codeStreamer, "#include <streamer>") {
		t.Fatalf("missing streamer/open.mp headers")
	}
	_, analysis := AnalyzeFilterscript("fs", codeStreamer)
	if !analysis.IsFilterscript || !analysis.UsesStreamer || len(analysis.Diagnostics) != 0 || len(analysis.Callbacks) < 5 || len(analysis.Dialogs) == 0 || len(analysis.Timers) == 0 || len(analysis.Commands) < 2 {
		t.Fatalf("unexpected filterscript analysis: %+v", analysis)
	}

	// Native + a_samp generation (including model_id vehicle trigger, default prompts, unlabeled label, non-listitem dialog).
	specNative := makeFullMission()
	specNative.Format = scene.PawnFormatNative
	specNative.TargetRuntime = RuntimeSamp
	specNative.Stages[0].Trigger.Prompt = ""
	specNative.Stages[1].Trigger.ListItem = nil
	specNative.Stages[1].Branches["bad"] = "nonexistent"
	specNative.Stages[3].Trigger = StageTrigger{Kind: "enter_vehicle", ModelID: i32Ptr(411)}
	specNative.Entities[4].Label = nil // triggers default "Label"
	specNative.Entities[4].Extra = map[string]string{}
	docNat := scene.NewMapDocument("fs_nat", scene.PawnFormatNative)
	SyncMissionEntitiesToDocument(specNative, docNat, nil, true)
	// Add a label with empty Extra["text"] and nil Label to hit default "Label".
	docNat.AddElement(scene.KindLabel, 1239, math3d.Vec3{X: 1, Y: 2, Z: 3}, math3d.RotationDegrees{}, nil)
	codeNative := GenerateFilterscript(specNative, docNat)
	if !strings.Contains(codeNative, "#include <a_samp>") || !strings.Contains(codeNative, "OnPlayerPickUpPickup") {
		t.Fatalf("missing native/a_samp symbols")
	}
	// Default empty runtime falls back to open_mp; pawnIdent edge cases.
	specNative.TargetRuntime = ""
	_ = GenerateFilterscript(specNative, docNat)
	if pawnIdent("123-abc!") != "ENT_123_ABC_" || pawnIdent("") != "ENT_" {
		t.Fatalf("pawnIdent failed")
	}
	if pawnBool(true, RuntimeSamp) != "1" || pawnBool(false, RuntimeSamp) != "0" {
		t.Fatalf("pawnBool samp failed")
	}

	// AnalyzeFilterscript diagnostics: missing FILTERSCRIPT, unbalanced braces, missing OnFilterScriptExit, CMD: syntax, string escapes.
	brokenSrc := `
// comment
#include <a_samp>
CMD:mycmd(playerid, params[]) {
	CreateObject(1271, 0, 0, 0, 0, 0, 0);
	SendClientMessage(playerid, -1, "quote\"\\{ignored}");
`
	_, brokenAn := AnalyzeFilterscript("broken", brokenSrc)
	if len(brokenAn.Diagnostics) != 3 || len(brokenAn.Commands) != 1 || brokenAn.Commands[0] != "/mycmd" {
		t.Fatalf("expected 3 diagnostics + /mycmd, got %+v", brokenAn)
	}

	// TryCompilePawncc: unavailable, success, failed (using tiny shell scripts).
	t.Setenv("PAWNCC_PATH", "")
	t.Setenv("PATH", t.TempDir()) // ensure no pawncc in PATH
	if res := TryCompilePawncc("/tmp/x.pwn", t.TempDir()); res.Status != "unavailable" {
		t.Fatalf("expected unavailable, got %+v", res)
	}
	ws := t.TempDir()
	_ = os.MkdirAll(filepath.Join(ws, "qawno", "include"), 0o700)
	fakeBin := filepath.Join(ws, "qawno", "pawncc")
	_ = os.WriteFile(fakeBin, []byte("#!/bin/sh\necho ok\nexit 0\n"), 0o700)
	pwnPath := filepath.Join(ws, "test.pwn")
	_ = os.WriteFile(pwnPath, []byte(codeStreamer), 0o600)
	if res := TryCompilePawncc(pwnPath, ws); res.Status != "success" {
		t.Fatalf("expected success, got %+v", res)
	}
	// Failing compiler via PAWNCC_PATH + PATH lookup.
	failBin := filepath.Join(ws, "pawncc")
	_ = os.WriteFile(failBin, []byte("#!/bin/sh\necho err >&2\nexit 2\n"), 0o700)
	t.Setenv("PATH", ws)
	t.Setenv("PAWNCC_PATH", failBin)
	if res := TryCompilePawncc(pwnPath, ""); res.Status != "failed" || res.ExitCode == nil || *res.ExitCode != 2 {
		t.Fatalf("expected failed exit 2, got %+v", res)
	}
}

func TestSceneArchitectureAndMermaid(t *testing.T) {
	gm := openSyntheticGame(t)
	spec := makeFullMission()
	spec.Zones = append(spec.Zones, SceneZone{ID: "empty_z", Name: "Empty", Center: math3d.Vec3{X: 9999, Y: 9999, Z: 10}, Radius: 5})
	doc := scene.NewMapDocument("arch", scene.PawnFormatNative)
	SyncMissionEntitiesToDocument(spec, doc, gm, true)
	doc.SetFormat(scene.PawnFormatNative) // SyncMissionEntitiesToDocument switches to spec.Format (streamer)
	// Add extra objects outside explicit zone to trigger auto-clustering + all grounding states.
	doc.AddElement(scene.KindObject, 4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 30}, math3d.RotationDegrees{}, map[string]string{"zone": "extra_z"})
	doc.AddElement(scene.KindObject, 4206, math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 10}, math3d.RotationDegrees{}, map[string]string{"group": "grp_buried"})
	doc.AddObject(4206, math3d.Vec3{X: 8888, Y: 8888, Z: 10}, math3d.RotationDegrees{}) // no ground, scene_root
	doc.AddObject(19281, math3d.Vec3{X: 8888, Y: 8888, Z: 10}, math3d.RotationDegrees{})

	arch := AnalyzeSceneArchitecture(doc, spec, gm)
	if arch.Summary.MissionID == nil || len(arch.Zones) < 2 || len(arch.FlowNodes) < 8 || len(arch.FlowEdges) < 8 || !strings.Contains(arch.Mermaid, "flowchart TD") {
		t.Fatalf("unexpected SceneArchitecture: %+v", arch.Summary)
	}
	// Cover triggerLabel default + architecture with no mission and warnings.
	if triggerLabel(StageTrigger{Kind: "custom"}) != "custom" {
		t.Fatalf("triggerLabel default failed")
	}
	specWithIssue := makeFullMission()
	specWithIssue.Stages[0].NextStage = strPtr("missing")
	arch2 := AnalyzeSceneArchitecture(doc, specWithIssue, gm)
	if len(arch2.Issues) < 2 {
		t.Fatalf("expected mission + grounding issues, got %+v", arch2.Issues)
	}
	archNoMission := AnalyzeSceneArchitecture(doc, nil, nil)
	if archNoMission.Summary.MissionID != nil || len(archNoMission.FlowNodes) != 0 {
		t.Fatalf("expected empty flow without mission")
	}
}

func TestPlaytestFullWalkthroughAndEdgeCases(t *testing.T) {
	gm := openSyntheticGame(t)
	spec := makeFullMission()
	doc := scene.NewMapDocument("play", scene.PawnFormatStreamer)
	SyncMissionEntitiesToDocument(spec, doc, gm, true)

	// Happy path walkthrough hitting every stage, trigger, action, and assertion.
	script := PlaytestScript{
		Steps: []PlayInput{
			{Action: "move_to", Target: &math3d.Vec3{X: 1482, Y: -1639, Z: 14}, Speed: f64Ptr(10)},
			{Action: "interact"}, // talk_boss -> choose_plan (shows dialog 700)
			{Action: "dialog_respond", Button: u8Ptr(1), ListItem: 0}, // branch "0" -> grab_case
			{Action: "move_to", Target: &math3d.Vec3{X: 1486, Y: -1640, Z: 14}}, // pickup briefcase -> enter_car
			{Action: "enter_vehicle", EntityKey: strPtr("getaway")}, // -> drive_cp
			{Action: "move_vector", DX: 1, DY: 0, Sprint: true, DT: 0.2},
			{Action: "move_to", Target: &math3d.Vec3{X: 1490, Y: -1640, Z: 14}}, // drive to CP -> radio_cmd
			{Action: "exit_vehicle"},
			{Action: "command", Text: "/radio"}, // -> wait_timer
			{Action: "tick", DT: 1.0},           // completes mission!
		},
		Assertions: []PlaytestAssertion{
			{Kind: "stage_reached", StageID: "talk_boss"},
			{Kind: "current_stage", StageID: ""},
			{Kind: "mission_completed"},
			{Kind: "chat_contains", Substring: "paid"},
			{Kind: "money_at_least", Amount: 5000},
			{Kind: "score_at_least", Amount: 10},
			{Kind: "dialog_shown", DialogID: 700},
			{Kind: "max_collision_blocks", Max: 10},
		},
	}
	rep := RunPlaytestScript(spec, doc, gm, script)
	if !rep.Passed {
		t.Fatalf("expected happy-path playtest to pass: %+v", rep.Assertions)
	}

	// Cancel branch -> abort_stage -> fail_mission + failed assertion checks.
	failScript := PlaytestScript{
		Steps: []PlayInput{
			{Action: "teleport", Position: &math3d.Vec3{X: 1482, Y: -1639, Z: 14}, Heading: f64Ptr(180)},
			{Action: "interact"},
			{Action: "dialog_respond", Button: u8Ptr(0)}, // cancel -> abort_stage
			{Action: "tick"},                             // default dt=0.5 -> fail_mission
		},
		Assertions: []PlaytestAssertion{
			{Kind: "mission_failed"},
			{Kind: "in_vehicle"}, // intentionally fails to test allPass=false
			{Kind: "unknown_kind"},
		},
	}
	failRep := RunPlaytestScript(spec, doc, gm, failScript)
	if failRep.Passed || !failRep.Assertions[0].Passed {
		t.Fatalf("expected mission_failed passed & overall false: %+v", failRep.Assertions)
	}

	// Cover remaining edge cases: StartPlaySession without mission (with/without objects),
	// FollowCamera (on-foot, in-vehicle, camera_override), chat > 80 FIFO, interact enter/exit vehicle,
	// default dialog fallback (no branch), pickup by Position, collision block (> MaxStepUpM),
	// /stopmission, move_to nil target, move_vector zero/default DT, non-existent stage, normal mission completion without CompleteMission action.
	docNoMission := scene.NewMapDocument("free", scene.PawnFormatStreamer)
	s0 := StartPlaySession(nil, docNoMission, nil)
	if _, _ = s0.FollowCamera(); len(s0.ReplayFrames) != 1 {
		t.Fatalf("empty StartPlaySession failed")
	}
	docNoMission.AddObject(1271, math3d.Vec3{X: 10, Y: 20, Z: 5}, math3d.RotationDegrees{})
	docNoMission.AddElement(scene.KindVehicle, 411, math3d.Vec3{X: 11, Y: 20, Z: 5}, math3d.RotationDegrees{}, map[string]string{"mission_key": "other_car"})
	s1 := StartPlaySession(nil, docNoMission, nil)
	// Chat FIFO > 80.
	for i := 0; i < 85; i++ {
		s1.pushChat("", "msg")
	}
	if len(s1.ChatLog) != 80 {
		t.Fatalf("chat log should cap at 80")
	}
	// Interact enters nearest vehicle, FollowCamera in vehicle, interact again exits.
	s1.Step(PlayInput{Action: "interact"}, nil, docNoMission, nil)
	if s1.InVehicleID == nil {
		t.Fatalf("expected interact to enter nearby vehicle")
	}
	_, _ = s1.FollowCamera()
	s1.Step(PlayInput{Action: "move_vector", DX: 0, DY: 0}, nil, docNoMission, nil) // default dt=0.05
	s1.Step(PlayInput{Action: "move_vector", DX: -1, DY: -1, Sprint: true}, nil, docNoMission, nil)
	s1.Step(PlayInput{Action: "interact"}, nil, docNoMission, nil) // exit vehicle
	s1.Step(PlayInput{Action: "enter_vehicle", EntityKey: strPtr("missing_car")}, nil, docNoMission, nil)
	s1.Step(PlayInput{Action: "move_to"}, nil, docNoMission, nil) // nil target
	s1.Step(PlayInput{Action: "command", Text: "/stopmission"}, nil, docNoMission, nil)
	// Camera override.
	ov := [2][3]float64{{1, 2, 3}, {4, 5, 6}}
	s1.CameraOverride = &ov
	_, _ = s1.FollowCamera()

	// Normal stage completion without CompleteMission action + pickup by Position + dialog without branch + CurrentStage assertion.
	simpleSpec := &MissionSpec{
		ID: "simple", Title: "Simple", Command: "/s", StartPosition: math3d.Vec3{X: 0, Y: 0, Z: 10},
		Stages: []MissionStage{
			{
				ID: "dlg", Title: "Dlg", Objective: "Click OK",
				Trigger:   StageTrigger{Kind: "dialog_choice", DialogID: 1},
				OnEnter:   []MissionAction{{Kind: "show_dialog", DialogID: 1, Title: "T", Body: "B"}},
				NextStage: strPtr("pick_pos"),
			},
			{
				ID: "pick_pos", Title: "Pick", Objective: "Reach pos",
				Trigger: StageTrigger{Kind: "pickup", Position: &math3d.Vec3{X: 2, Y: 0, Z: 10}},
			},
		},
	}
	simpleSpec.ApplyDefaults()
	s2 := StartPlaySession(simpleSpec, docNoMission, nil)
	s2.enterStage("missing_stage", simpleSpec, docNoMission) // no-op
	s2.completeStage(simpleSpec, docNoMission, nil)          // nil current stage no-op
	s2.Step(PlayInput{Action: "command", Text: "/s"}, simpleSpec, docNoMission, nil)
	if !evaluateAssertion(PlaytestAssertion{Kind: "current_stage", StageID: "dlg"}, s2).Passed {
		t.Fatalf("current_stage assertion should pass")
	}
	s2.Step(PlayInput{Action: "dialog_respond"}, simpleSpec, docNoMission, nil) // default btn=1, no branch -> pick_pos
	s2.Step(PlayInput{Action: "move_to", Target: &math3d.Vec3{X: 2, Y: 0, Z: 10}}, simpleSpec, docNoMission, nil)
	if !s2.Completed {
		t.Fatalf("expected simple mission completed")
	}

	// Collision block (> MaxStepUpM): start low below PershingPool top and move onto it, plus grounded step onto PershingPool + sprint on foot.
	sBlock := StartPlaySession(spec, docNoMission, gm)
	sBlock.Step(PlayInput{Action: "move_vector", DX: 1, DY: 0, Sprint: true, DT: 0.01}, nil, docNoMission, gm) // grounded step + SprintSpeedMPS on foot
	sBlock.PlayerPos = math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 10.0}
	sBlock.Step(PlayInput{Action: "move_to", Target: &math3d.Vec3{X: 1479.55, Y: -1638.0, Z: 10.0}}, nil, doc, gm)
	if sBlock.CollisionBlocks == 0 {
		t.Fatalf("expected collision block when stepping up > MaxStepUpM")
	}
	// MoveVector with negative atan2 angle branch.
	sBlock.Step(PlayInput{Action: "move_vector", DX: 1, DY: 1, Sprint: false, DT: 0.1}, nil, docNoMission, nil)
}
