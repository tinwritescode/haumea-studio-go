package mcp

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/ipc"
)

func openSyntheticGameDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "gtasa")
	script := filepath.Join("..", "..", "tests", "fixtures", "fixture", "make_game.py")
	if out, err := exec.Command("python3", script, dir).CombinedOutput(); err != nil {
		t.Fatalf("make_game.py failed: %v\n%s", err, out)
	}
	return dir
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write err") }

func TestMCPProtocolAll14ToolsResourcesPrompts(t *testing.T) {
	gameDir := openSyntheticGameDir(t)
	wsDir := t.TempDir()
	tmp := t.TempDir()
	t.Setenv("HAUMEA_ENGINE_TCP_PORT", "")
	t.Setenv("HAUMEA_ENGINE_TOKEN", "")
	t.Setenv("HAUMEA_GAME_DIR", "")
	t.Setenv("HAUMEA_WORKSPACE_DIR", "")
	t.Setenv("HAUMEA_CONFIG_DIR", tmp)

	srv := NewServer(Options{Mode: EmbeddedOnly, GameDir: gameDir, WorkspaceDir: wsDir})

	callRPC := func(method string, params map[string]any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		raw := srv.HandleLine(string(b))
		var resp map[string]any
		if err := json.Unmarshal(raw, &resp); err != nil {
			t.Fatalf("invalid json response %s: %v", raw, err)
		}
		return resp
	}

	// Blank line & notification -> nil.
	if srv.HandleLine("   ") != nil {
		t.Fatalf("blank line should return nil")
	}
	if srv.HandleLine(`{"jsonrpc":"2.0","method":"notifications/initialized"}`) != nil {
		t.Fatalf("notification should return nil")
	}
	// Parse error & unknown method.
	if r := srv.HandleLine("{bad"); !strings.Contains(string(r), "-32700") {
		t.Fatalf("expected parse error -32700, got %s", r)
	}
	if r := callRPC("unknown/method", nil); r["error"] == nil {
		t.Fatalf("expected -32601")
	}

	// Initialize, ping, tools/list, resources/list, prompts/list.
	initResp := callRPC("initialize", map[string]any{"protocolVersion": "2025-03-26"})
	if initResp["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
		t.Fatalf("initialize protocolVersion mismatch")
	}
	callRPC("ping", nil)
	tl := callRPC("tools/list", nil)["result"].(map[string]any)["tools"].([]any)
	if len(tl) != 14 {
		t.Fatalf("expected 14 tools, got %d", len(tl))
	}
	rl := callRPC("resources/list", nil)["result"].(map[string]any)["resources"].([]any)
	if len(rl) != 4 {
		t.Fatalf("expected 4 resources, got %d", len(rl))
	}
	pl := callRPC("prompts/list", nil)["result"].(map[string]any)["prompts"].([]any)
	if len(pl) != 2 {
		t.Fatalf("expected 2 prompts, got %d", len(pl))
	}

	// Prompts get (valid & unknown).
	callRPC("prompts/get", map[string]any{"name": "create_mission_filterscript", "arguments": map[string]any{"theme": "Heist"}})
	callRPC("prompts/get", map[string]any{"name": "audit_filterscript", "arguments": map[string]any{"path": "/tmp/a.pwn"}})
	if callRPC("prompts/get", map[string]any{"name": "nope"})["error"] == nil {
		t.Fatalf("expected error on unknown prompt")
	}

	callTool := func(name string, args map[string]any) map[string]any {
		t.Helper()
		r := callRPC("tools/call", map[string]any{"name": name, "arguments": args})
		res := r["result"].(map[string]any)
		if res["isError"].(bool) {
			t.Fatalf("tool %s returned error: %+v", name, res)
		}
		return res
	}
	callToolErr := func(name string, args map[string]any) {
		t.Helper()
		r := callRPC("tools/call", map[string]any{"name": name, "arguments": args})
		res := r["result"].(map[string]any)
		if !res["isError"].(bool) {
			t.Fatalf("expected tool %s to return isError=true", name)
		}
	}

	// 1-14: Exercise ALL 14 tools.
	callTool("haumea_status", nil)
	callTool("haumea_survey_area", map[string]any{
		"x": 1479.55, "y": -1639.61, "z": 14, "radius": 30, "grid": 3,
		"capture_path": filepath.Join(tmp, "survey.png"),
	})
	callToolErr("haumea_survey_area", map[string]any{"x": 0, "y": 0, "capture_path": tmp}) // capture write error
	callTool("haumea_search_assets", map[string]any{"query": "4206", "kind": "model"})
	callTool("haumea_search_assets", map[string]any{"query": "", "kind": "texture"})
	callTool("haumea_search_assets", map[string]any{"query": "AMMUN", "kind": "interior"})

	// Scene batch: place, move, delete, clear + error rollback cases.
	bRes := callTool("haumea_scene_batch", map[string]any{
		"operations": []any{
			map[string]any{"op": "place", "model_id": 4206, "x": 1480, "y": -1640, "z": 14, "rz": 90, "snap": true, "name": "box1", "group": "G", "extra": map[string]any{"tag": "v"}},
			map[string]any{"op": "place", "kind": "vehicle", "model_id": 411, "x": 1482, "y": -1640, "z": 14, "snap": false},
		},
	})
	firstID := bRes["structuredContent"].(map[string]any)["results"].([]any)[0].(map[string]any)["instance_id"].(float64)
	callTool("haumea_scene_batch", map[string]any{
		"operations": []any{
			map[string]any{"op": "move", "instance_id": firstID, "x": 1481, "y": -1640, "z": 14, "rx": 0, "ry": 0, "rz": 45},
			map[string]any{"op": "delete", "instance_id": firstID},
			map[string]any{"op": "clear"},
		},
	})
	callToolErr("haumea_scene_batch", map[string]any{})
	callToolErr("haumea_scene_batch", map[string]any{"operations": []any{"not-an-obj"}})
	callToolErr("haumea_scene_batch", map[string]any{"operations": []any{map[string]any{"op": "bad_op"}}})
	callToolErr("haumea_scene_batch", map[string]any{"operations": []any{map[string]any{"op": "delete", "instance_id": 999999}}})

	// Mission publish, get, architecture, filterscript export/import, play_step, playtest_run, record_video, capture_view, environment.
	callTool("haumea_publish_mission", map[string]any{
		"mission": map[string]any{
			"id": "m1", "title": "M1", "command": "/go",
			"start_position": map[string]any{"x": 1479.55, "y": -1639.61, "z": 14},
			"stages":         []map[string]any{{"id": "s1", "title": "S1", "objective": "Wait", "trigger": map[string]any{"kind": "timer", "seconds": 0.2}}},
		},
	})
	callTool("haumea_get_mission", nil)
	callTool("haumea_scene_architecture", nil)
	callTool("haumea_export_filterscript", map[string]any{"compile": false})
	callTool("haumea_import_filterscript", map[string]any{"code": "#define FILTERSCRIPT\n", "load_into_scene": false})
	callTool("haumea_play_step", map[string]any{"action": "start"})
	callTool("haumea_play_step", map[string]any{"action": "state"})
	callTool("haumea_play_step", map[string]any{"action": "tick", "dt": 0.5})
	callTool("haumea_play_step", map[string]any{"action": "stop"})
	callTool("haumea_playtest_run", map[string]any{"script": map[string]any{"steps": []any{map[string]any{"action": "tick", "dt": 0.5}}}})
	callTool("haumea_record_video", map[string]any{"output_path": filepath.Join(tmp, "orb.mp4"), "mode": "orbit", "duration_sec": 0.5, "width": 160, "height_px": 90, "fps": 4})
	callTool("haumea_capture_view", map[string]any{"output_path": filepath.Join(tmp, "c1.png"), "show_collision": true})
	callTool("haumea_capture_view", map[string]any{"output_path": filepath.Join(tmp, "c2.png"), "position": []any{0.0, -5.0, 10.0}, "target": []any{0.0, 0.0, 10.0}})
	callToolErr("haumea_capture_view", map[string]any{})
	callTool("haumea_environment", map[string]any{"hour": 19, "minute": 30, "weather": 2, "camera_position": []any{1.0, 2.0, 3.0}, "camera_target": []any{4.0, 5.0, 6.0}})
	callToolErr("haumea_unknown_tool", nil)

	// Resources read (all 4 + unknown).
	for _, uri := range []string{"haumea://scene/architecture", "haumea://mission/current", "haumea://mission/filterscript.pwn", "haumea://playtest/state"} {
		if callRPC("resources/read", map[string]any{"uri": uri})["error"] != nil {
			t.Fatalf("resource read %s failed", uri)
		}
	}
	if callRPC("resources/read", map[string]any{"uri": "haumea://bad"})["error"] == nil {
		t.Fatalf("expected error on unknown resource")
	}

	// RunStdio success + writer error + argVec3 non-float.
	var out bytes.Buffer
	if err := srv.RunStdio(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n\n"), &out); err != nil || !strings.Contains(out.String(), `"result"`) {
		t.Fatalf("RunStdio failed: %v %s", err, out.String())
	}
	if err := srv.RunStdio(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), errWriter{}); err == nil {
		t.Fatalf("expected RunStdio write error")
	}
	if _, ok := argVec3(map[string]any{"p": []any{"bad", 1.0, 2.0}}, "p"); ok {
		t.Fatalf("non-float argVec3 should fail")
	}
}

func TestMCPLiveIPCAndAutoFallback(t *testing.T) {
	// Start a real live IPC server on short /tmp socket.
	sockDir, err := os.MkdirTemp("/tmp", "hmmcp*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "live.sock")
	t.Setenv("HAUMEA_ENGINE_TCP_PORT", "")
	t.Setenv("HAUMEA_ENGINE_TOKEN", "")

	st := ipc.NewEngineState()
	gm, err := gta.OpenGameMount(openSyntheticGameDir(t))
	if err != nil {
		t.Fatal(err)
	}
	st.Game = gm
	ipcSrv, err := ipc.StartServer(st, ipc.TransportConfig{SocketPath: sockPath})
	if err != nil {
		t.Fatal(err)
	}
	defer ipcSrv.Close()

	// Live IPC connected (AutoLiveOrEmbedded uses live IPC; application error does NOT fall back).
	liveSrv := NewServer(Options{Mode: AutoLiveOrEmbedded, SocketPath: sockPath})
	res, err := liveSrv.callTool("haumea_status", map[string]any{})
	if err != nil || res.(map[string]any)["backend_mode"] != "live_ipc" {
		t.Fatalf("expected live_ipc mode, got %+v %v", res, err)
	}
	// Application error over live IPC (delete nonexistent inside session or playtest_run without mission) stays live_ipc error.
	if _, err := liveSrv.callTool("haumea_playtest_run", map[string]any{"script": map[string]any{}}); err == nil {
		t.Fatalf("expected live IPC app error")
	}
	// Commit failure when session_begin fails on already-open session (different agent).
	_, _ = st.Document.BeginSession("other_agent", "s1")
	if _, err := liveSrv.callTool("haumea_scene_batch", map[string]any{"operations": []any{}}); err == nil {
		t.Fatalf("expected session_begin error")
	}
	_, _, _ = st.Document.RollbackSession("other_agent")

	// Auto fallback to embedded when socket is unreachable + WorkspaceConfig loading.
	deadSock := filepath.Join(sockDir, "dead.sock")
	autoSrv := NewServer(Options{Mode: AutoLiveOrEmbedded, SocketPath: deadSock})
	res2, err := autoSrv.callTool("haumea_status", map[string]any{})
	if err != nil || res2.(map[string]any)["backend_mode"] != "embedded" {
		t.Fatalf("expected embedded fallback, got %+v %v", res2, err)
	}

	// LiveIpcOnly returns error when unreachable across tools & resources.
	strictSrv := NewServer(Options{Mode: LiveIpcOnly, SocketPath: deadSock})
	if _, err := strictSrv.callTool("haumea_status", map[string]any{}); err == nil {
		t.Fatalf("expected LiveIpcOnly status error")
	}
	if _, err := strictSrv.callTool("haumea_survey_area", map[string]any{"x": 0.0, "y": 0.0}); err == nil {
		t.Fatalf("expected LiveIpcOnly survey error")
	}
	if _, err := strictSrv.callTool("haumea_environment", map[string]any{"hour": 12.0}); err == nil {
		t.Fatalf("expected LiveIpcOnly env error")
	}
	if _, err := strictSrv.callTool("haumea_environment", map[string]any{"camera_position": []any{0.0, 0.0, 1.0}, "camera_target": []any{0.0, 1.0, 1.0}}); err == nil {
		t.Fatalf("expected LiveIpcOnly cam error")
	}
	for _, uri := range []string{"haumea://scene/architecture", "haumea://mission/current", "haumea://mission/filterscript.pwn", "haumea://playtest/state"} {
		if _, err := strictSrv.readResource(uri); err == nil {
			t.Fatalf("expected LiveIpcOnly resource error for %s", uri)
		}
	}

	// Simulate commit failure over live IPC in haumea_scene_batch.
	failSock := filepath.Join(sockDir, "failcommit.sock")
	ln, err := net.Listen("unix", failSock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for i := 0; i < 2; i++ {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			var hdr [4]byte
			_, _ = io.ReadFull(c, hdr[:])
			sz := binary.BigEndian.Uint32(hdr[:])
			_, _ = io.ReadFull(c, make([]byte, sz))
			reply := []byte(`{"protocol_version":1,"scene_revision":0,"request_id":"r","ok":true}` + "\n")
			if i == 1 {
				reply = []byte(`{"protocol_version":1,"scene_revision":0,"request_id":"r","ok":false,"error":"commit failed"}` + "\n")
			}
			binary.BigEndian.PutUint32(hdr[:], uint32(len(reply)))
			_, _ = c.Write(hdr[:])
			_, _ = c.Write(reply)
			_ = c.Close()
		}
	}()
	fcSrv := NewServer(Options{Mode: LiveIpcOnly, SocketPath: failSock})
	if _, err := fcSrv.callTool("haumea_scene_batch", map[string]any{"operations": []any{}}); err == nil {
		t.Fatalf("expected session_commit error")
	}
}
