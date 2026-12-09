package ipc

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/mission"
	"github.com/tinwritescode/haumea-studio-go/pkg/pawn"
	"github.com/tinwritescode/haumea-studio-go/pkg/render"
)

func parseJSONFields(fields []string) (map[string]any, []byte, error) {
	raw := strings.TrimSpace(strings.Join(fields, "\n"))
	if raw == "" {
		raw = "{}"
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return nil, nil, fmt.Errorf("invalid JSON payload: %w", err)
	}
	return obj, []byte(raw), nil
}

func jsonString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func jsonBool(m map[string]any, key string, def bool) bool {
	if b, ok := m[key].(bool); ok {
		return b
	}
	return def
}

func jsonInt(m map[string]any, key string, def int) int {
	if f, ok := m[key].(float64); ok {
		return int(f)
	}
	return def
}

func jsonFloat(m map[string]any, key string, def float64) float64 {
	if f, ok := m[key].(float64); ok {
		return f
	}
	return def
}

func restorePrePlayLocked(state *EngineState) {
	if state.PrePlayDoc != nil {
		state.Document = state.PrePlayDoc
		state.PrePlayDoc = nil
	}
	if state.PrePlayCamera != nil {
		state.Camera = *state.PrePlayCamera
		state.PrePlayCamera = nil
		state.CameraRevision++
	}
	state.PlaySession = nil
}

func applyFollowCameraLocked(state *EngineState) {
	if state.PlaySession == nil {
		return
	}
	pos, tgt := state.PlaySession.FollowCamera()
	state.Camera.Position = pos
	state.Camera.Target = tgt
	state.CameraRevision++
}

func handleMissionCommand(state *EngineState, cmd string, fields []string) (map[string]any, bool, error) {
	payload, rawBytes, err := parseJSONFields(fields)
	if err != nil {
		return nil, false, err
	}

	switch cmd {
	case "mission_publish":
		missionBytes := rawBytes
		if nested, ok := payload["mission"]; ok {
			missionBytes, _ = json.Marshal(nested)
		}
		var spec mission.MissionSpec
		if err := json.Unmarshal(missionBytes, &spec); err != nil {
			return nil, false, fmt.Errorf("invalid mission spec: %w", err)
		}
		spec.ApplyDefaults()
		syncEnts := jsonBool(payload, "sync_entities", true)
		replaceEnts := jsonBool(payload, "replace_entities", true)
		writeFS := jsonString(payload, "write_filterscript_path")
		saveJSON := jsonString(payload, "save_mission_json_path")
		doCompile := jsonBool(payload, "compile", false)

		state.Mu.Lock()
		restorePrePlayLocked(state)
		entIDs := map[string]uint64{}
		if syncEnts {
			entIDs = mission.SyncMissionEntitiesToDocument(&spec, state.Document, state.Game, replaceEnts)
		}
		if spec.Environment != nil {
			state.Environment.Hour = spec.Environment.Hour
			state.Environment.Minute = spec.Environment.Minute
			state.Environment.WeatherA = spec.Environment.Weather
		}
		state.Camera.Target = spec.StartPosition.Array()
		state.Camera.Position = [3]float64{spec.StartPosition.X - 14, spec.StartPosition.Y - 14, spec.StartPosition.Z + 10}
		state.CameraRevision++

		diags := mission.ValidateMission(&spec, state.Document)
		pwnCode := mission.GenerateFilterscript(&spec, state.Document)
		state.Mission = &spec
		state.Filterscript = pwnCode
		state.MissionRevision++
		state.BumpScene()
		arch := mission.AnalyzeSceneArchitecture(state.Document, state.Mission, state.Game)
		wsDir := state.WorkspaceDir
		state.Mu.Unlock()

		var writtenPath *string
		var compileRes *mission.PawnCompileResult
		if writeFS != "" {
			if err := os.MkdirAll(filepath.Dir(writeFS), 0o755); err != nil {
				return nil, true, err
			}
			if err := os.WriteFile(writeFS, []byte(pwnCode), 0o644); err != nil {
				return nil, true, err
			}
			writtenPath = &writeFS
			if doCompile {
				cr := mission.TryCompilePawncc(writeFS, wsDir)
				compileRes = &cr
			}
		}
		if saveJSON != "" {
			if err := os.MkdirAll(filepath.Dir(saveJSON), 0o755); err != nil {
				return nil, true, err
			}
			pretty, _ := json.MarshalIndent(&spec, "", "  ")
			if err := os.WriteFile(saveJSON, pretty, 0o644); err != nil {
				return nil, true, err
			}
		}
		return map[string]any{
			"mission_id":                spec.ID,
			"title":                     spec.Title,
			"command":                   spec.NormalizedCommand(),
			"entity_ids":                entIDs,
			"stage_count":               len(spec.Stages),
			"shot_count":                len(spec.Shots),
			"diagnostics":               diags,
			"written_filterscript_path": writtenPath,
			"compile_result":            compileRes,
			"filterscript_pwn":          pwnCode,
			"architecture_summary":      arch.Summary,
		}, true, nil

	case "mission_get":
		state.Mu.Lock()
		defer state.Mu.Unlock()
		var pwnPtr *string
		diags := []mission.MissionDiagnostic{}
		if state.Mission != nil {
			diags = mission.ValidateMission(state.Mission, state.Document)
			if state.Filterscript != "" {
				s := state.Filterscript
				pwnPtr = &s
			}
		}
		return map[string]any{
			"mission":          state.Mission,
			"filterscript_pwn": pwnPtr,
			"diagnostics":      diags,
		}, false, nil

	case "mission_clear":
		state.Mu.Lock()
		restorePrePlayLocked(state)
		state.Mission = nil
		state.Filterscript = ""
		state.MissionRevision++
		state.BumpScene()
		state.Mu.Unlock()
		return map[string]any{"cleared": true}, true, nil

	case "filterscript_export":
		outPath := jsonString(payload, "path")
		doCompile := jsonBool(payload, "compile", true)
		state.Mu.Lock()
		var code string
		if state.Mission != nil {
			code = mission.GenerateFilterscript(state.Mission, state.Document)
		} else {
			code = pawn.ExportPawn(state.Document)
		}
		mapName := state.Document.MapName
		wsDir := state.WorkspaceDir
		state.Mu.Unlock()

		_, analysis := mission.AnalyzeFilterscript(mapName, code)
		var pathPtr *string
		var compRes *mission.PawnCompileResult
		if outPath != "" {
			if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
				return nil, false, err
			}
			if err := os.WriteFile(outPath, []byte(code), 0o644); err != nil {
				return nil, false, err
			}
			pathPtr = &outPath
			if doCompile {
				cr := mission.TryCompilePawncc(outPath, wsDir)
				compRes = &cr
			}
		}
		return map[string]any{
			"path":           pathPtr,
			"code":           code,
			"analysis":       analysis,
			"compile_result": compRes,
		}, false, nil

	case "filterscript_import":
		inPath := jsonString(payload, "path")
		code := jsonString(payload, "code")
		name := jsonString(payload, "name")
		loadIntoScene := jsonBool(payload, "load_into_scene", true)
		if inPath != "" {
			b, err := os.ReadFile(inPath)
			if err != nil {
				return nil, false, err
			}
			code = string(b)
			if name == "" {
				name = strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
			}
		}
		if name == "" {
			name = "imported_filterscript"
		}
		doc, analysis := mission.AnalyzeFilterscript(name, code)
		if loadIntoScene {
			state.Mu.Lock()
			state.Document = doc
			state.BumpScene()
			state.Mu.Unlock()
		}
		return map[string]any{
			"loaded_into_scene": loadIntoScene,
			"analysis":          analysis,
		}, loadIntoScene, nil

	case "scene_architecture":
		state.Mu.Lock()
		arch := mission.AnalyzeSceneArchitecture(state.Document, state.Mission, state.Game)
		state.Mu.Unlock()
		var out map[string]any
		b, _ := json.Marshal(arch)
		_ = json.Unmarshal(b, &out)
		return out, false, nil

	case "play_start":
		autoStart := jsonBool(payload, "auto_start_command", true)
		state.Mu.Lock()
		if state.PrePlayDoc == nil {
			state.PrePlayDoc = state.Document.Clone()
			camCopy := state.Camera
			state.PrePlayCamera = &camCopy
		}
		sess := mission.StartPlaySession(state.Mission, state.Document, state.Game)
		if autoStart && state.Mission != nil {
			sess.Step(mission.PlayInput{Action: "command", Text: state.Mission.NormalizedCommand()}, state.Mission, state.Document, state.Game)
		}
		state.PlaySession = sess
		applyFollowCameraLocked(state)
		state.BumpScene()
		state.Mu.Unlock()
		return map[string]any{"play_session": sess}, true, nil

	case "play_stop":
		state.Mu.Lock()
		restorePrePlayLocked(state)
		state.BumpScene()
		state.Mu.Unlock()
		return map[string]any{"active": false}, true, nil

	case "play_step":
		var in mission.PlayInput
		if err := json.Unmarshal(rawBytes, &in); err != nil {
			return nil, false, fmt.Errorf("invalid play_step input: %w", err)
		}
		state.Mu.Lock()
		if state.PlaySession == nil {
			state.PrePlayDoc = state.Document.Clone()
			camCopy := state.Camera
			state.PrePlayCamera = &camCopy
			state.PlaySession = mission.StartPlaySession(state.Mission, state.Document, state.Game)
		}
		state.PlaySession.Step(in, state.Mission, state.Document, state.Game)
		applyFollowCameraLocked(state)
		sess := *state.PlaySession
		state.BumpScene()
		state.Mu.Unlock()
		return map[string]any{"play_session": sess}, true, nil

	case "play_state":
		state.Mu.Lock()
		defer state.Mu.Unlock()
		return map[string]any{
			"play_session":  state.PlaySession,
			"last_playtest": state.LastPlaytest,
		}, false, nil

	case "playtest_run":
		scriptBytes := rawBytes
		if nested, ok := payload["script"]; ok {
			scriptBytes, _ = json.Marshal(nested)
		}
		var script mission.PlaytestScript
		if err := json.Unmarshal(scriptBytes, &script); err != nil {
			return nil, false, fmt.Errorf("invalid playtest script: %w", err)
		}
		state.Mu.Lock()
		if state.Mission == nil {
			state.Mu.Unlock()
			return nil, false, errors.New("publish a mission before running playtest_run")
		}
		rep := mission.RunPlaytestScript(state.Mission, state.Document, state.Game, script)
		state.LastPlaytest = &rep
		state.BumpScene()
		snap := state.RenderSnapshot(false)
		title := state.Mission.Title
		skin := state.Mission.PlayerSkin
		state.Mu.Unlock()

		// Record replay video off-lock when requested.
		var recRes *render.RecordResult
		if recPath := jsonString(payload, "record_video_path"); recPath != "" {
			h := jsonInt(payload, "height_px", jsonInt(payload, "height", 360))
			rr, err := render.RecordVideo(&snap, render.RecordRequest{
				OutputPath:     recPath,
				Mode:           "replay",
				ReplayFrames:   rep.FinalState.ReplayFrames,
				ReplayTitle:    title,
				PlayerSkin:     skin,
				Width:          jsonInt(payload, "width", 640),
				Height:         h,
				FPS:            jsonInt(payload, "fps", 12),
				BurnHUD:        jsonBool(payload, "burn_hud", true),
				StoryboardPath: jsonString(payload, "storyboard_path"),
				KeepFramesDir:  jsonString(payload, "keep_frames_dir"),
			})
			if err != nil {
				return nil, true, err
			}
			recRes = &rr
		}
		return map[string]any{"report": rep, "recording": recRes}, true, nil

	case "record_video":
		outPath := jsonString(payload, "output_path")
		mode := jsonString(payload, "mode")
		if mode == "" {
			mode = "orbit"
		}
		showCol := jsonBool(payload, "show_collision", false)

		state.Mu.Lock()
		snap := state.RenderSnapshot(showCol)
		center := state.Camera.Target
		if arr, ok := payload["center"].([]any); ok && len(arr) >= 3 {
			for i := 0; i < 3; i++ {
				if f, ok := arr[i].(float64); ok {
					center[i] = f
				}
			}
		}
		var shot *mission.CameraShot
		if nested, ok := payload["shot"]; ok && nested != nil {
			b, _ := json.Marshal(nested)
			var s mission.CameraShot
			if json.Unmarshal(b, &s) == nil {
				shot = &s
			}
		} else if shotID := jsonString(payload, "shot_id"); shotID != "" && state.Mission != nil {
			for i := range state.Mission.Shots {
				if state.Mission.Shots[i].ID == shotID {
					s := state.Mission.Shots[i]
					shot = &s
					break
				}
			}
		} else if mode == "shot" && state.Mission != nil && len(state.Mission.Shots) > 0 {
			s := state.Mission.Shots[0]
			shot = &s
		}

		var replayFrames []mission.ReplaySample
		replayTitle := state.Document.MapName
		var playerSkin int32
		if state.Mission != nil {
			replayTitle = state.Mission.Title
			playerSkin = state.Mission.PlayerSkin
		}
		if state.PlaySession != nil && len(state.PlaySession.ReplayFrames) > 0 {
			replayFrames = state.PlaySession.ReplayFrames
		} else if state.LastPlaytest != nil {
			replayFrames = state.LastPlaytest.FinalState.ReplayFrames
		}
		state.Mu.Unlock()

		defFPS := 12
		if shot != nil && shot.FPS > 0 {
			defFPS = int(shot.FPS)
		}
		hPx := jsonInt(payload, "height_px", 360)
		orbitH := jsonFloat(payload, "orbit_height", 10.0)
		if _, hasH := payload["height"]; hasH {
			if mode == "orbit" {
				orbitH = jsonFloat(payload, "height", orbitH)
			} else {
				hPx = jsonInt(payload, "height", hPx)
			}
		}
		rr, err := render.RecordVideo(&snap, render.RecordRequest{
			OutputPath:     outPath,
			Mode:           mode,
			Center:         center,
			Radius:         jsonFloat(payload, "radius", 24.0),
			OrbitHeight:    orbitH,
			DurationSec:    jsonFloat(payload, "duration_sec", 3.0),
			Caption:        jsonString(payload, "caption"),
			Shot:           shot,
			ReplayFrames:   replayFrames,
			ReplayTitle:    replayTitle,
			PlayerSkin:     playerSkin,
			Width:          jsonInt(payload, "width", 640),
			Height:         hPx,
			FPS:            jsonInt(payload, "fps", defFPS),
			BurnHUD:        jsonBool(payload, "burn_hud", true),
			StoryboardPath: jsonString(payload, "storyboard_path"),
			KeepFramesDir:  jsonString(payload, "keep_frames_dir"),
		})
		if err != nil {
			return nil, false, err
		}
		var out map[string]any
		b, _ := json.Marshal(rr)
		_ = json.Unmarshal(b, &out)
		return out, false, nil
	}
	return nil, false, fmt.Errorf("unknown mission command: %s", cmd)
}
