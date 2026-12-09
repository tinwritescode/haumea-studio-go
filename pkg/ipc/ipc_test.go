package ipc

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
)

func openSyntheticGame(t *testing.T) (string, *gta.GameMount) {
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
	return dir, gm
}

func TestProtocolUnixAndTCPAndHelpers(t *testing.T) {
	// DefaultTransportFromEnv: Unix override, env socket, HOME fallback, TCP env.
	t.Setenv("HAUMEA_ENGINE_TCP_PORT", "")
	t.Setenv("HAUMEA_ENGINE_TOKEN", "")
	t.Setenv("HAUMEA_ENGINE_SOCKET", "")
	if cfg := DefaultTransportFromEnv("/tmp/x.sock"); cfg.IsTCP || cfg.SocketPath != "/tmp/x.sock" || cfg.Name() != TransportUnixName {
		t.Fatalf("override socket failed: %+v", cfg)
	}
	t.Setenv("HAUMEA_ENGINE_SOCKET", "/tmp/env.sock")
	if cfg := DefaultTransportFromEnv(""); cfg.SocketPath != "/tmp/env.sock" {
		t.Fatalf("env socket failed")
	}
	t.Setenv("HAUMEA_ENGINE_SOCKET", "")
	t.Setenv("HOME", "")
	if cfg := DefaultTransportFromEnv(""); !strings.HasPrefix(cfg.SocketPath, "/tmp/") {
		t.Fatalf("empty HOME fallback failed: %s", cfg.SocketPath)
	}
	tok := strings.Repeat("a", 40)
	t.Setenv("HAUMEA_ENGINE_TCP_PORT", "41234")
	t.Setenv("HAUMEA_ENGINE_TOKEN", tok)
	if cfg := DefaultTransportFromEnv(""); !cfg.IsTCP || cfg.TCPPort != 41234 || cfg.Name() != TransportTCPName {
		t.Fatalf("TCP env config failed: %+v", cfg)
	}

	// DecodeAgentText escapes.
	if got := DecodeAgentText(`a\\b\nc\rd\te\x41\xZZ\q`); got != "a\\b\nc\rd\teA\\xZZ\\q" {
		t.Fatalf("DecodeAgentText unexpected: %q", got)
	}

	// LoadWorkspaceConfig.
	cfgDir := t.TempDir()
	t.Setenv("HAUMEA_CONFIG_DIR", cfgDir)
	if cfg := LoadWorkspaceConfig(); cfg.GameDir != "" {
		t.Fatalf("missing config should be empty")
	}
	_ = os.WriteFile(filepath.Join(cfgDir, "workspace.cfg"), []byte("game \"/g\"\nworkspace \"/w\"\n"), 0o600)
	if cfg := LoadWorkspaceConfig(); cfg.GameDir != "/g" || cfg.WorkspaceDir != "/w" {
		t.Fatalf("LoadWorkspaceConfig mismatch: %+v", cfg)
	}
	t.Setenv("HAUMEA_CONFIG_DIR", "")
	_ = LoadWorkspaceConfig()
	if !strings.HasSuffix(defaultConfigDir("linux", "/h"), ".config/Haumea") {
		t.Fatalf("linux defaultConfigDir failed")
	}
	if !strings.HasSuffix(defaultConfigDir("darwin", "/h"), "Library/Application Support/Haumea") {
		t.Fatalf("darwin defaultConfigDir failed")
	}

	// Frame edge cases: oversized response, bad readFrame lengths, write error.
	var fb bytes.Buffer
	if err := writeFrame(&fb, make([]byte, MaxResponseBytes+1)); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(&fb, MaxResponseBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrame(bytes.NewReader([]byte{0, 0}), 100); err == nil {
		t.Fatalf("short header should fail")
	}
	if _, err := readFrame(bytes.NewReader([]byte{0, 0, 0, 0}), 100); err == nil {
		t.Fatalf("zero length should fail")
	}
	if _, err := readFrame(bytes.NewReader([]byte{0, 0, 0, 10, 1, 2}), 100); err == nil {
		t.Fatalf("truncated body should fail")
	}
	if isFinite(math.NaN()) || !isFinite(1.0) {
		t.Fatalf("isFinite mismatch")
	}

	// Start Unix socket server + Client call.
	state := NewEngineState()
	var notified atomic.Bool
	state.OnChange = func() { notified.Store(true) }
	sockDir, err := os.MkdirTemp("/tmp", "hmipc*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "h.sock")
	srv, err := StartServer(state, TransportConfig{SocketPath: sockPath})
	if err != nil {
		t.Fatalf("StartServer unix failed: %v", err)
	}
	defer srv.Close()
	if srv.Addr() == "" {
		t.Fatalf("empty server Addr")
	}
	client := NewClient(TransportConfig{SocketPath: sockPath}, "tester")
	resp, err := client.Call("ping", nil)
	if err != nil || resp["result"] != "pong" {
		t.Fatalf("unix ping failed: %v %+v", err, resp)
	}
	// Trigger onChange via session_begin + place + session_commit.
	if _, err := client.Call("session_begin", []string{"s1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Call("place", []string{"19353", "1", "2", "3", "0", "0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Call("session_commit", nil); err != nil || !notified.Load() {
		t.Fatalf("commit/notify failed: %v %v", err, notified.Load())
	}

	// Raw error envelopes: invalid header, missing cmd, bad frame dropped, error response.
	if _, err := client.Call("unknown_cmd_xyz", nil); err == nil {
		t.Fatalf("expected error on unknown cmd")
	}
	rawConn, err := net.Dial("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = writeFrame(rawConn, []byte("BAD_HEADER\n"))
	_, _ = readFrame(rawConn, MaxResponseBytes)
	_ = rawConn.Close()

	rawConn2, _ := net.Dial("unix", sockPath)
	_ = writeFrame(rawConn2, []byte("HAUMEA_IPC/1\nonly_id\n"))
	_, _ = readFrame(rawConn2, MaxResponseBytes)
	_ = rawConn2.Close()

	// Send zero-length invalid frame (server drops silently).
	rawConn3, _ := net.Dial("unix", sockPath)
	var zeroHdr [4]byte
	_, _ = rawConn3.Write(zeroHdr[:])
	_ = rawConn3.Close()

	// Start TCP authenticated server on random ephemeral port (0).
	tcpCfg := TransportConfig{IsTCP: true, TCPPort: 0, TCPToken: tok}
	tcpSrv, err := StartServer(state, tcpCfg)
	if err != nil {
		t.Fatalf("StartServer tcp failed: %v", err)
	}
	defer tcpSrv.Close()
	port := uint16(tcpSrv.listener.Addr().(*net.TCPAddr).Port)
	tcpClient := NewClient(TransportConfig{IsTCP: true, TCPPort: port, TCPToken: tok}, "tcp_agent")
	if r, err := tcpClient.Call("ping", nil); err != nil || r["result"] != "pong" {
		t.Fatalf("tcp ping failed: %v %+v", err, r)
	}
	// Wrong TCP token fails auth.
	badClient := NewClient(TransportConfig{IsTCP: true, TCPPort: port, TCPToken: strings.Repeat("b", 40)}, "bad")
	if _, err := badClient.Call("ping", nil); err == nil {
		t.Fatalf("expected auth failure")
	}
	// Missing auth header fails auth.
	cNoAuth, _ := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	_ = writeFrame(cNoAuth, []byte("HAUMEA_IPC/1\nr1\nping\n"))
	_, _ = readFrame(cNoAuth, MaxResponseBytes)
	_ = cNoAuth.Close()

	// StartServer error paths (file blocking parent dir, invalid listener).
	blocker := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocker, []byte("x"), 0o600)
	if _, err := StartServer(state, TransportConfig{SocketPath: filepath.Join(blocker, "a.sock")}); err == nil {
		t.Fatalf("expected mkdir error")
	}
	// Client dial error & error response without error message & invalid JSON response.
	deadClient := NewClient(TransportConfig{SocketPath: filepath.Join(t.TempDir(), "nope.sock")}, "")
	if _, err := deadClient.Call("ping", nil); err == nil {
		t.Fatalf("expected dial error")
	}
	// Mock raw server returning invalid JSON and {"ok":false} without error string.
	for _, payload := range [][]byte{[]byte("not-json"), []byte(`{"ok":false}`)} {
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		p := uint16(ln.Addr().(*net.TCPAddr).Port)
		go func(b []byte, l net.Listener) {
			defer l.Close()
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			_, _ = readFrame(c, MaxRequestBytes)
			_ = writeFrame(c, b)
		}(payload, ln)
		mc := NewClient(TransportConfig{IsTCP: true, TCPPort: p, TCPToken: tok}, "")
		if _, err := mc.Call("ping", nil); err == nil {
			t.Fatalf("expected client error for %s", payload)
		}
	}
	// Trigger readFrame EOF deterministically: server reads request frame, then closes without replying.
	lnEOF, _ := net.Listen("tcp", "127.0.0.1:0")
	pEOF := uint16(lnEOF.Addr().(*net.TCPAddr).Port)
	go func() {
		defer lnEOF.Close()
		if c, err := lnEOF.Accept(); err == nil {
			_, _ = readFrame(c, MaxRequestBytes)
			_ = c.Close()
		}
	}()
	eofClient := NewClient(TransportConfig{IsTCP: true, TCPPort: pEOF, TCPToken: tok}, "")
	if _, err := eofClient.Call("ping", nil); err == nil {
		t.Fatalf("expected EOF error")
	}
	// Direct writeFrame error check with failing writer & callConn write error on closed pipe.
	if err := writeFrame(errWriter{}, []byte("abc")); err == nil {
		t.Fatalf("expected write error")
	}
	p1, p2 := net.Pipe()
	_ = p1.Close()
	_ = p2.Close()
	if _, err := client.callConn(p1, "ping", nil); err == nil {
		t.Fatalf("expected callConn writeFrame error on closed pipe")
	}
	// buildEnvelope with errExtra (capture_pose camera revision mismatch over the wire).
	if _, err := client.Call("capture_pose", []string{filepath.Join(t.TempDir(), "x.png"), "l", "0", "0", "10", "0", "1", "10", "0", "0", "1", "60", "9999"}); err == nil {
		t.Fatalf("expected camera revision mismatch error")
	}
	// StartServer listen error (binding same TCP port already in use).
	if _, err := StartServer(state, TransportConfig{IsTCP: true, TCPPort: port, TCPToken: tok}); err == nil {
		t.Fatalf("expected listen address in use error")
	}
	// Cover acceptLoop transient error + inline worker fallback when sem channel is full.
	c1, c2 := net.Pipe()
	go func() {
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], 0)
		_, _ = c2.Write(hdr[:])
		_ = c2.Close()
	}()
	mockLn := &mockListener{conns: []net.Conn{c1}, closed: make(chan struct{}), done: make(chan struct{})}
	mockSrv := &Server{listener: mockLn, state: state, sem: make(chan struct{}, 1), closed: make(chan struct{})}
	mockSrv.sem <- struct{}{} // fill sem to force inline default branch
	mockSrv.wg.Add(1)
	go mockSrv.acceptLoop()
	<-mockLn.done
	close(mockSrv.closed)
	_ = mockLn.Close()
	mockSrv.wg.Wait()

	// Cover CameraState degenerate basis and PushCameraBack > 10 cap.
	degCam := CameraState{Position: [3]float64{0, 0, 10}, Target: [3]float64{0, 0, 10}}
	degCam.Basis()
	degCam2 := CameraState{Position: [3]float64{0, 0, 10}, Target: [3]float64{0, 0, 0}, Up: [3]float64{0, 0, 1}}
	degCam2.Basis()
	for i := 0; i < 12; i++ {
		state.PushCameraBack()
	}
	if len(state.CameraBack) != 10 {
		t.Fatalf("expected camera back capped at 10")
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }

type mockListener struct {
	step   int
	conns  []net.Conn
	closed chan struct{}
	done   chan struct{}
}

func (m *mockListener) Accept() (net.Conn, error) {
	m.step++
	if m.step == 1 {
		return nil, errors.New("transient accept error")
	}
	if m.step == 2 && len(m.conns) > 0 {
		if m.done != nil {
			close(m.done)
		}
		return m.conns[0], nil
	}
	<-m.closed
	return nil, net.ErrClosed
}
func (m *mockListener) Close() error {
	select {
	case <-m.closed:
	default:
		close(m.closed)
	}
	return nil
}
func (m *mockListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestAll99IPCCommands(t *testing.T) {
	gameDir, gm := openSyntheticGame(t)
	state := NewEngineState()
	state.Game = gm
	tmp := t.TempDir()

	call := func(cmd string, fields ...string) map[string]any {
		t.Helper()
		body, _, _, err := HandleCommand(state, TransportUnixName, "agent1", cmd, fields)
		if err != nil {
			t.Fatalf("command %s %v failed: %v", cmd, fields, err)
		}
		return body
	}
	callErr := func(cmd string, fields ...string) {
		t.Helper()
		if _, _, _, err := HandleCommand(state, TransportUnixName, "agent1", cmd, fields); err == nil {
			t.Fatalf("expected command %s %v to fail", cmd, fields)
		}
	}

	// Core / Meta / Map lifecycle.
	call("ping")
	call("capabilities")
	call("editor_info")
	call("multiplayer_status")
	call("map_status")
	callErr("scene_bounds") // empty scene
	callErr("save")         // untitled without path

	// Session gating checks on mutating commands before session_begin.
	for _, gated := range []string{"place", "place_element", "batch", "transform", "transform3d", "properties", "material", "material_text", "material_clear", "delete", "clear", "undo", "redo", "map_merge", "suppress_world_models", "fit_terrain", "textdraw_add", "textdraw_delete"} {
		callErr(gated)
	}
	callErr("pawn_code", "set", "text=")
	callErr("history", "goto", "done=0")
	callErr("clipboard", "cut")
	callErr("clipboard", "paste")
	callErr("maptool", "duplicate")
	callErr("world", "restore", "ids=1")
	callErr("session_commit")
	callErr("session_rollback")

	// Open golden Pawn map + map_new guard.
	hvNative := filepath.Join("..", "..", "tests", "fixtures", "pawn", "maps", "hv_native.pwn")
	call("map_open", hvNative, "1")
	callErr("map_open", filepath.Join(tmp, "missing.pwn"), "1")
	call("export", "", "path="+filepath.Join(tmp, "exp.pwn"))
	callErr("export", "", "path="+filepath.Join(tmp, "no_dir", "sub", "exp.pwn"))
	savePath := filepath.Join(tmp, "saved.pwn")
	call("save", savePath, "streamer", "utf-8")
	call("save") // uses existing Document.Path
	// Save mkdir/write error.
	blocker := filepath.Join(tmp, "blk")
	_ = os.WriteFile(blocker, []byte("x"), 0o600)
	callErr("save", filepath.Join(blocker, "a.pwn"))
	callErr("save", tmp)

	// Begin session -> verify save & map_new rejected while session open -> rollback.
	call("session_begin")
	callErr("session_begin")
	callErr("save", savePath)
	callErr("map_new", "1")
	call("session_status")
	call("scene", "logical.ipl", "physical.ipl")
	call("map_merge", hvNative)
	callErr("map_merge", filepath.Join(tmp, "missing.pwn"))
	call("session_rollback")

	// Dirty map_new & map_open rejection without discard=true.
	state.Document.Dirty = true
	callErr("map_new", "0")
	callErr("map_open", hvNative, "0")
	call("map_new", "1")

	// Start active session for full scene editing test.
	call("session_begin", "edit1")
	p1 := call("place", "4206", "1479.55", "-1639.61", "15", "90", "1")
	id1 := strconv.FormatUint(p1["instance_id"].(uint64), 10)
	// Place all element kinds to cover defaultModelForKind + snap onto PershingPool + unknown model fallback.
	for _, kind := range []string{"vehicle", "pickup", "actor", "checkpoint", "pathpoint", "sound", "label", "invalid_kind"} {
		call("place_element", kind, "", "1479.55", "-1639.61", "15", "0", "1", "name="+kind)
	}
	call("place", "no_such_model_name", "1479.55", "-1639.61", "15", "0", "0")
	call("batch", "PershingPool_LAn\t1479.55\t-1639.61\t15\t0\t1", "short_line")
	call("transform", id1, "1479.55", "-1639.61", "15", "45", "1")
	callErr("transform")
	callErr("transform", "999999")
	call("transform3d", id1, "1479.55", "-1639.61", "14", "1", "2", "3")
	callErr("transform3d", id1, "1")
	callErr("transform3d", "bad", "1", "2", "3", "4", "5", "6")
	callErr("transform3d", id1, "nan", "2", "3", "4", "5", "6")
	callErr("transform3d", "999999", "1", "2", "3", "4", "5", "6")
	call("properties", id1, "group=Plaza", "custom=1")
	callErr("properties")
	callErr("properties", "999999", "group=x")

	call("material", id1, "0", "4206", "pershingsq", "pool", "0xFFFFFFFF")
	callErr("material")
	callErr("material", id1, "99")
	callErr("material", "999999", "0")
	call("material_text", id1, "1", "90", "", "24", "1", "0xFFFFFFFF", "0xFF000000", "1", "OPEN")
	callErr("material_text")
	callErr("material_text", id1, "99")
	callErr("material_text", "999999", "1")
	call("list")
	call("list_page", "0", "2", "1480", "-1639", "50")
	call("list_page", "0", "2", "0", "0", "1") // filtered out
	call("scene_bounds")
	call("inspect_zone", "1479.55", "-1639.61", "100", "2") // truncated=true
	call("inspect_zone", "2063", "-1731", "100", "10")      // skips LOD 3563 in make_game.py
	call("inspect_zone", "9999", "9999", "5", "10")         // empty zone (all == nil)
	call("inspect_zone_page", "1479.55", "-1639.61", "100", "0", "2")
	call("material_clear", id1, "0")
	callErr("material_clear")
	callErr("material_clear", "999999", "0")

	// Selection, clipboard, selection_sets, maptool.
	call("select", id1)
	call("selection")
	call("clipboard", "copy")
	call("clipboard", "paste")
	call("clipboard", "paste_in_place")
	call("clipboard", "cut")
	call("selection_sets", "save", "name=s1", "ids="+id1)
	call("selection_sets", "save", "name=s2")
	call("selection_sets", "apply", "name=s1")
	call("selection_sets", "apply", "name=s1", "add=1")
	call("selection_sets", "list")
	call("selection_sets", "delete", "name=s2")
	// Selection > 256 error.
	state.SelectedIDs = make([]uint64, 257)
	callErr("selection")
	state.SelectedIDs = []uint64{state.Document.Objects[0].ID}

	firstID := strconv.FormatUint(state.Document.Objects[0].ID, 10)
	call("maptool", "duplicates")
	call("maptool", "duplicate", "ids="+firstID, "offset=1,2,3")
	call("maptool", "duplicate", "ids="+firstID) // default offset
	call("maptool", "align", "ids="+firstID)

	// Undo / redo / history / pawn_code.
	call("undo", "1")
	call("redo", "1")
	call("undo", "100") // exhausts stack
	call("redo", "100")
	call("history", "list")
	call("history", "changes")
	call("history", "goto", "done=1")
	call("history", "goto", "done=5")
	pStr := filepath.Join(tmp, "existing.pwn")
	state.Document.Path = &pStr
	call("pawn_code", "get", "offset=0", "max_bytes=40")
	call("pawn_code", "set", "text=CreateObject(4206, 1479.55, -1639.61, 14.0, 0, 0, 0);")
	newFirstID := strconv.FormatUint(state.Document.Objects[0].ID, 10)
	// Duplicate object at exact same position for validate exact_duplicates.
	call("place", "4206", "1479.55", "-1639.61", "14.0", "0", "0")
	call("place", "4206", "1479.55", "-1639.61", "10.0", "0", "0") // buried/embedded

	// Camera, capture, capture_pose, screen_grid, asset_preview.
	call("camera_context")
	call("camera", "1470", "-1650", "22", "1479.55", "-1639.61", "14", "60")
	call("camera_move", "pose", "1471", "-1650", "22", "1479.55", "-1639.61", "14")
	call("camera_move", "frame", "1479.55", "-1639.61", "14", "0", "16")
	call("camera_move", newFirstID, "12")
	state.SelectedIDs = []uint64{state.Document.Objects[0].ID}
	call("camera_move", "selection", "12")
	call("camera_back")
	call("screen_grid", "3", "3")
	capPNG := filepath.Join(tmp, "cap.png")
	call("capture", capPNG, "main", "collision=1")
	call("capture_screen", capPNG)
	callErr("capture")
	callErr("capture", tmp) // WriteRGBAPNG error
	revStr := strconv.FormatUint(uint64(state.CameraRevision), 10)
	call("capture_pose", capPNG, "pose", "1470", "-1650", "22", "1479.55", "-1639.61", "14", "0", "0", "1", "60", revStr)
	callErr("capture_pose", capPNG, "pose", "1470", "-1650", "22", "1479.55", "-1639.61", "14", "0", "0", "1", "60", "9999")
	call("asset_preview", "4206", filepath.Join(tmp, "prev.png"), "0.5", "96")
	callErr("asset_preview", "4206")
	callErr("asset_preview", "4206", tmp)

	// Validation, assets, spatial queries.
	call("map_check")
	call("validate")
	call("validate_zone", "1479.55", "-1639.61", "100", "0", "2")
	call("catalog", "4206", "10", "object")
	call("asset_detail", "4206")
	callErr("asset_detail", "missing_xyz")
	call("asset_probe", "4206")
	call("asset_probe", "missing_xyz")
	call("model_filter", "", "10", "")
	call("model_meta", "4206,19353")
	call("texture_search", "", "5")
	call("favourites", "set", "models=4206,1271", "on=1")
	call("favourites", "set", "models=1271", "on=0")
	call("favourites", "get")
	call("raycast_segment", "1479.55", "-1639.61", "25", "1479.55", "-1639.61", "0", "0.5")
	call("screen_to_world")
	call("surface_grid", "1479.55", "-1639.61", "14", "10", "3")
	call("analyze_placement", newFirstID, "3")
	callErr("analyze_placement")
	callErr("analyze_placement", "999999")
	call("resolve_placement", "4206", "1479.55", "-1639.61", "15", "0", "1")
	call("fit_terrain", newFirstID)
	callErr("fit_terrain")
	callErr("fit_terrain", "999999")

	// Environment, world, suppress, delete world/placed, interiors, pin, workspace, view, textdraws, stubs.
	call("environment", "18", "30", "1", "2", "0.5")
	call("suppress_world_models", "1479.55", "-1639.61", "100", "4206")
	call("suppress_world_models", "1479.55", "-1639.61", "100", "999999") // filter miss
	call("world", "removed")
	remID := strconv.FormatUint(state.Document.Removals[0].ID, 10)
	call("world", "restore", "ids="+remID)
	call("world", "model_instances", "model=4206", "limit=1")
	call("world", "convert")
	call("delete", strconv.FormatUint(WorldInstanceBaseID, 10)) // delete world building
	callErr("delete", strconv.FormatUint(WorldInstanceBaseID+99999, 10))
	callErr("delete")
	callErr("delete", "999999")
	call("delete", newFirstID)
	call("clear")

	call("interiors", "list", "filter=AMMUN", "limit=1")
	call("interiors", "list", "filter=NOMATCH")
	call("interiors", "goto", "index=0")
	callErr("interiors", "goto", "index=99")
	call("interiors", "pawn", "index=0")
	callErr("interiors", "pawn", "index=99")
	call("coordinate_pin", "set", "position=1,2,3", "end=4,5,6")
	call("coordinate_pin", "clear")
	call("workspace", "get")
	call("workspace", "set_workspace", "directory="+tmp)
	call("workspace", "set_game", "directory="+gameDir)
	callErr("workspace", "set_game", "directory="+tmp)
	call("view", "set", "all_hours=0", "all_interiors=1", "interior=1", "collision=1", "radar_art_3d=1")
	call("textdraws")
	call("textdraw_add", "name=td1", "text=Hello", "x=100", "y=200", "player=1", "alignment=2", "color=0xFFFF0000")
	call("textdraw_delete", "0")
	callErr("textdraw_delete", "99")
	for _, stub := range []string{"textdraw_set", "textdraw_new", "textdraw_open", "textdraw_save", "prefab_list", "prefab_place", "prefab_save", "nodes_status", "nodes", "nodes_add", "radar_layers"} {
		call(stub)
	}
	call("session_commit")

	// Nil-game asset_detail/asset_probe + custom model source + parseVec3CSV error + parseU32Color decimal.
	state.Game = nil
	callErr("asset_detail", "4206")
	call("asset_probe", "4206")
	if _, ok := parseVec3CSV("1,bad,3"); ok {
		t.Fatalf("bad vec3 should fail")
	}
	if parseU32Color("123", 0) != 123 || parseU32Color("bad", 9) != 9 {
		t.Fatalf("parseU32Color failed")
	}
	// Restore game and add custom model < 0 to hit model_meta source="custom" + empty model name fallback.
	state.Game = gm
	wsDir := filepath.Join(tmp, "ws")
	_ = os.MkdirAll(filepath.Join(wsDir, "models"), 0o700)
	_ = os.WriteFile(filepath.Join(wsDir, "models", "c.dff"), []byte("x"), 0o600)
	gm.RegisterCustomModel(-2001, filepath.Join(wsDir, "models", "c.dff"), "", false)
	call("model_meta", "-2001,19353")
	// worldInstanceJSON with empty ModelName resolves from game table.
	_ = worldInstanceJSON(0, gta.IplInstance{ModelID: 4206}, gm)
	// analyze_placement with no ground below.
	call("session_begin", "ng")
	ng := call("place", "4206", "8888", "8888", "10", "0", "0")
	ngID := strconv.FormatUint(ng["instance_id"].(uint64), 10)
	call("analyze_placement", ngID)
	call("session_commit")
}

func TestMissionIPCCommands(t *testing.T) {
	state := NewEngineState()
	tmp := t.TempDir()

	call := func(cmd string, payload any) map[string]any {
		t.Helper()
		var fields []string
		if payload != nil {
			b, _ := json.Marshal(payload)
			fields = []string{string(b)}
		}
		body, _, _, err := HandleCommand(state, TransportUnixName, "mcp", cmd, fields)
		if err != nil {
			t.Fatalf("%s failed: %v", cmd, err)
		}
		return body
	}
	callErr := func(cmd string, raw string) {
		t.Helper()
		if _, _, _, err := HandleCommand(state, TransportUnixName, "mcp", cmd, []string{raw}); err == nil {
			t.Fatalf("expected %s(%s) to fail", cmd, raw)
		}
	}

	callErr("mission_get", "{bad json")
	call("mission_get", nil)
	call("filterscript_export", map[string]any{}) // no mission -> exports Pawn map
	callErr("playtest_run", `{}`)                 // no mission published
	callErr("mission_publish", `{"mission":"bad"}`)
	callErr("play_step", `{"action":123}`)
	callErr("playtest_run", `{"script":"bad"}`)
	if _, _, err := handleMissionCommand(state, "unknown_mission_cmd", nil); err == nil {
		t.Fatalf("expected unknown mission command error")
	}

	// Publish mission with write_filterscript_path + save_mission_json_path + compile.
	fsOut := filepath.Join(tmp, "m.pwn")
	jsonOut := filepath.Join(tmp, "m.json")
	missionPayload := map[string]any{
		"mission": map[string]any{
			"id": "m1", "title": "Test Mission", "command": "/go",
			"start_position": map[string]any{"x": 0, "y": 0, "z": 10},
			"environment":    map[string]any{"hour": 14, "minute": 15, "weather": 1},
			"entities": []map[string]any{
				{"key": "box", "kind": "object", "model_id": 1271, "position": map[string]any{"x": 2, "y": 0, "z": 10}},
			},
			"stages": []map[string]any{
				{"id": "s1", "title": "S1", "objective": "Wait", "trigger": map[string]any{"kind": "timer", "seconds": 0.2}},
			},
			"shots": []map[string]any{
				{"id": "intro", "name": "Intro", "fps": 4, "keyframes": []map[string]any{
					{"time_sec": 0, "position": []float64{-4, -4, 12}, "target": []float64{0, 0, 10}, "fov": 60},
					{"time_sec": 0.5, "position": []float64{4, -4, 12}, "target": []float64{0, 0, 10}, "fov": 60},
				}},
			},
		},
		"write_filterscript_path": fsOut,
		"save_mission_json_path":  jsonOut,
		"compile":                 true,
	}
	call("mission_publish", missionPayload)
	call("mission_get", nil)
	call("scene_architecture", nil)

	// File write error paths in mission_publish and filterscript_export/import.
	blocker := filepath.Join(tmp, "blk")
	_ = os.WriteFile(blocker, []byte("x"), 0o600)
	missionPayload["write_filterscript_path"] = filepath.Join(blocker, "x.pwn")
	b1, _ := json.Marshal(missionPayload)
	callErr("mission_publish", string(b1))
	missionPayload["write_filterscript_path"] = tmp
	b2, _ := json.Marshal(missionPayload)
	callErr("mission_publish", string(b2))
	missionPayload["write_filterscript_path"] = fsOut
	missionPayload["save_mission_json_path"] = filepath.Join(blocker, "x.json")
	b3, _ := json.Marshal(missionPayload)
	callErr("mission_publish", string(b3))
	missionPayload["save_mission_json_path"] = tmp
	b4, _ := json.Marshal(missionPayload)
	callErr("mission_publish", string(b4))

	call("filterscript_export", map[string]any{"path": filepath.Join(tmp, "exp.pwn"), "compile": true})
	callErr("filterscript_export", `{"path":"`+filepath.Join(blocker, "e.pwn")+`"}`)
	callErr("filterscript_export", `{"path":"`+tmp+`"}`)
	call("filterscript_import", map[string]any{"path": fsOut, "load_into_scene": true})
	call("filterscript_import", map[string]any{"code": "#define FILTERSCRIPT\n", "load_into_scene": false})
	callErr("filterscript_import", `{"path":"`+filepath.Join(tmp, "nope.pwn")+`"}`)

	// Play mode start/step/state/stop + auto-start on play_step when stopped.
	call("play_start", map[string]any{"auto_start_command": true})
	call("play_state", nil)
	call("play_step", map[string]any{"action": "tick", "dt": 0.5})
	call("play_stop", nil)
	call("play_step", map[string]any{"action": "tick", "dt": 0.1}) // auto-starts play session
	call("record_video", map[string]any{
		"output_path": filepath.Join(tmp, "play_replay.mp4"), "mode": "replay", "width": 160, "height": 90, "fps": 4,
	})
	call("play_stop", nil)

	// Playtest run (with & without record_video_path, including recording error).
	call("playtest_run", map[string]any{
		"script":            map[string]any{"steps": []map[string]any{{"action": "tick", "dt": 0.5}}, "assertions": []map[string]any{{"kind": "mission_completed"}}},
		"record_video_path": filepath.Join(tmp, "pt_replay.mp4"), "width": 160, "height": 90, "fps": 4,
	})
	callErr("playtest_run", `{"script":{"steps":[]},"record_video_path":"`+filepath.Join(tmp, "pt2.mp4")+`","keep_frames_dir":"`+filepath.Join(blocker, "f")+`"}`)

	// Record video: orbit (with center & height), shot by shot_id, shot default, inline shot, replay from last_playtest, error.
	call("record_video", map[string]any{
		"output_path": filepath.Join(tmp, "orbit.mp4"), "center": []float64{0, 0, 10}, "height": 6, "duration_sec": 0.5, "width": 160, "height_px": 90, "fps": 4,
	})
	call("record_video", map[string]any{
		"output_path": filepath.Join(tmp, "shot1.mp4"), "mode": "shot", "shot_id": "intro", "width": 160, "height": 90,
	})
	call("record_video", map[string]any{
		"output_path": filepath.Join(tmp, "shot2.mp4"), "mode": "shot", "width": 160, "height": 90,
	})
	call("record_video", map[string]any{
		"output_path": filepath.Join(tmp, "shot3.mp4"), "mode": "shot",
		"shot": map[string]any{"id": "in", "name": "In", "fps": 4, "keyframes": []map[string]any{{"time_sec": 0, "position": []float64{0, -4, 12}, "target": []float64{0, 0, 10}, "fov": 60}}},
		"width": 160, "height": 90,
	})
	call("record_video", map[string]any{
		"output_path": filepath.Join(tmp, "replay2.mp4"), "mode": "replay", "width": 160, "height": 90, "fps": 4,
	})
	callErr("record_video", `{}`) // missing output_path

	// Clear mission.
	call("mission_clear", nil)
	applyFollowCameraLocked(state) // nil PlaySession no-op
}
