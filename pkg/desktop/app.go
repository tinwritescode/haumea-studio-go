package desktop

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/ipc"
	"github.com/tinwritescode/haumea-studio-go/pkg/mapcheck"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/mission"
	"github.com/tinwritescode/haumea-studio-go/pkg/pawn"
	"github.com/tinwritescode/haumea-studio-go/pkg/render"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

// FileFilter mirrors Wails runtime.FileFilter without importing Wails/CGo.
type FileFilter struct {
	DisplayName string
	Pattern     string
}

// DialogProvider abstracts native OS file dialogs (implemented via Wails runtime in cmd/haumea-desktop).
type DialogProvider interface {
	OpenDirectory(title string) (string, error)
	OpenFile(title string, filters []FileFilter) (string, error)
	SaveFile(title, defaultFilename string, filters []FileFilter) (string, error)
}

type SceneWithRevision struct {
	SceneRevision uint32                  `json:"scene_revision"`
	MapName       string                  `json:"map_name"`
	Path          *string                 `json:"path"`
	Format        scene.PawnFormat        `json:"format"`
	Objects       []scene.PlacedObject    `json:"objects"`
	Removals      []scene.RemovedBuilding `json:"removals"`
	CanUndo       bool                    `json:"can_undo"`
	CanRedo       bool                    `json:"can_redo"`
	Dirty         bool                    `json:"dirty"`
}

type CameraWithRevision struct {
	CameraRevision uint32     `json:"camera_revision"`
	Position       [3]float64 `json:"position"`
	Target         [3]float64 `json:"target"`
	Up             [3]float64 `json:"up"`
	Fov            float64    `json:"fov"`
	Viewport       [2]int     `json:"viewport"`
}

type WorldInstance struct {
	WorldIndex int           `json:"world_index"`
	ModelID    int32         `json:"model_id"`
	ModelName  string        `json:"model_name"`
	Interior   int32         `json:"interior"`
	Position   math3d.Vec3   `json:"position"`
	Rotation   math3d.RwQuat `json:"rotation"`
}

type ImportPawnResponse struct {
	Scene  SceneWithRevision     `json:"scene"`
	Report pawn.PawnImportReport `json:"report"`
}

type MissionStateResponse struct {
	MissionRevision uint32                      `json:"mission_revision"`
	Mission         *mission.MissionSpec        `json:"mission"`
	FilterscriptPwn *string                     `json:"filterscript_pwn"`
	Diagnostics     []mission.MissionDiagnostic `json:"diagnostics"`
	PlaySession     *mission.PlaySession        `json:"play_session"`
	LastPlaytest    *mission.PlaytestReport     `json:"last_playtest"`
	MCPSocketPath   string                      `json:"mcp_socket_path"`
}

// App is the Wails-bound Go backend exposing all Haumea Studio Desktop commands.
type App struct {
	State   *ipc.EngineState
	Dialogs DialogProvider
}

func NewApp(state *ipc.EngineState, dialogs DialogProvider) *App {
	return &App{State: state, Dialogs: dialogs}
}

func (a *App) sceneSnapshotLocked() SceneWithRevision {
	snap := a.State.Document.Snapshot()
	return SceneWithRevision{
		SceneRevision: a.State.SceneRevision,
		MapName:       snap.MapName,
		Path:          snap.Path,
		Format:        snap.Format,
		Objects:       snap.Objects,
		Removals:      snap.Removals,
		CanUndo:       snap.CanUndo,
		CanRedo:       snap.CanRedo,
		Dirty:         snap.Dirty,
	}
}

func (a *App) cameraLocked() CameraWithRevision {
	c := a.State.Camera
	return CameraWithRevision{
		CameraRevision: a.State.CameraRevision,
		Position:       c.Position,
		Target:         c.Target,
		Up:             c.Up,
		Fov:            c.Fov,
		Viewport:       c.Viewport,
	}
}

// --- Game & Asset Discovery ---

func (a *App) MountGame(path string) (gta.GameSummary, error) {
	gm, err := gta.OpenGameMount(path)
	if err != nil {
		return gta.GameSummary{}, err
	}
	a.State.Mu.Lock()
	if a.State.WorkspaceDir != "" {
		gm.MountWorkspaceModels(a.State.WorkspaceDir)
	}
	a.State.Game = gm
	sum := gm.Summary()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return sum, nil
}

func (a *App) PickAndMountGameDir() (*gta.GameSummary, error) {
	if a.Dialogs == nil {
		return nil, errors.New("dialog provider not configured")
	}
	selected, err := a.Dialogs.OpenDirectory("Select GTA San Andreas Directory")
	if err != nil || selected == "" {
		return nil, err
	}
	sum, err := a.MountGame(selected)
	if err != nil {
		return nil, err
	}
	return &sum, nil
}

func (a *App) GetGameSummary() *gta.GameSummary {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	if a.State.Game == nil {
		return nil
	}
	s := a.State.Game.Summary()
	return &s
}

func (a *App) SearchModels(query string, category string, limit int) []gta.ModelDef {
	a.State.Mu.Lock()
	gm := a.State.Game
	a.State.Mu.Unlock()
	if gm == nil {
		return []gta.ModelDef{}
	}
	if limit <= 0 {
		limit = 80
	}
	res := gm.SearchModelsFiltered(query, category, min(limit, 200))
	if res == nil {
		return []gta.ModelDef{}
	}
	return res
}

func (a *App) SearchTextures(query string, limit int) []gta.TextureCatalogEntry {
	a.State.Mu.Lock()
	gm := a.State.Game
	a.State.Mu.Unlock()
	if gm == nil {
		return []gta.TextureCatalogEntry{}
	}
	if limit <= 0 {
		limit = 60
	}
	res := gm.SearchTextures(query, min(limit, 120))
	if res == nil {
		return []gta.TextureCatalogEntry{}
	}
	return res
}

func (a *App) ListInteriors(filter string, limit int) []gta.InteriorEntry {
	a.State.Mu.Lock()
	gm := a.State.Game
	a.State.Mu.Unlock()
	if gm == nil {
		return []gta.InteriorEntry{}
	}
	if limit <= 0 {
		limit = 120
	}
	limit = min(limit, 500)
	f := strings.ToLower(strings.TrimSpace(filter))
	out := []gta.InteriorEntry{}
	for _, in := range gm.Interiors() {
		if f != "" && !strings.Contains(strings.ToLower(in.Name), f) && !strings.Contains(strings.ToLower(in.Key), f) {
			continue
		}
		out = append(out, in)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (a *App) ListAnimLibraries() []string {
	a.State.Mu.Lock()
	gm := a.State.Game
	a.State.Mu.Unlock()
	if gm == nil {
		return []string{}
	}
	return append([]string{}, gm.AnimLibraries()...)
}

func (a *App) ListAnimsInLibrary(library string) ([]gta.AnimSummary, error) {
	a.State.Mu.Lock()
	gm := a.State.Game
	a.State.Mu.Unlock()
	if gm == nil {
		return []gta.AnimSummary{}, nil
	}
	return gm.ListAnimsInLibrary(library)
}

func (a *App) GetWorldInstancesNear(x, y, radius float64, limit int, interior *int32, allInteriors *bool) []WorldInstance {
	a.State.Mu.Lock()
	gm := a.State.Game
	removals := a.State.Document.Removals
	viewInt := a.State.View.Interior
	viewAll := a.State.View.AllInteriors
	a.State.Mu.Unlock()
	if gm == nil {
		return []WorldInstance{}
	}
	rad := math3d.Clamp(radius, 10, 450)
	if limit <= 0 {
		limit = 220
	}
	limit = min(limit, 500)
	filterInt := viewInt
	if interior != nil {
		filterInt = *interior
	}
	showAll := viewAll
	if allInteriors != nil {
		showAll = *allInteriors
	}
	type cand struct {
		idx    int
		distSq float64
	}
	worldInsts := gm.WorldInstances()
	var cands []cand
	for _, idx := range gm.WorldInstancesInRadius(x, y, rad) {
		wi := worldInsts[idx]
		if gm.IsLodInstance(wi) || gta.IsWorldInstanceRemoved(wi, removals) {
			continue
		}
		if !showAll && wi.Interior != filterInt {
			continue
		}
		dx, dy := wi.Position.X-x, wi.Position.Y-y
		cands = append(cands, cand{idx: idx, distSq: dx*dx + dy*dy})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].distSq < cands[j].distSq })
	if len(cands) > limit {
		cands = cands[:limit]
	}
	out := make([]WorldInstance, 0, len(cands))
	for _, c := range cands {
		wi := worldInsts[c.idx]
		name := wi.ModelName
		if name == "" {
			if m, ok := gm.GetModel(wi.ModelID); ok {
				name = m.ModelName
			}
		}
		out = append(out, WorldInstance{
			WorldIndex: c.idx, ModelID: wi.ModelID, ModelName: name,
			Interior: wi.Interior, Position: wi.Position, Rotation: wi.Rotation,
		})
	}
	return out
}

// --- Camera, Environment & View ---

func (a *App) GetCamera() CameraWithRevision {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	return a.cameraLocked()
}

func (a *App) SetCamera(position, target [3]float64, fov *float64, viewport *[2]int, bumpRevision bool) CameraWithRevision {
	a.State.Mu.Lock()
	a.State.Camera.Position = position
	a.State.Camera.Target = target
	if fov != nil {
		a.State.Camera.Fov = math3d.Clamp(*fov, 20, 120)
	}
	if viewport != nil {
		a.State.Camera.Viewport = [2]int{max(viewport[0], 1), max(viewport[1], 1)}
	}
	if bumpRevision {
		a.State.CameraRevision++
	}
	res := a.cameraLocked()
	a.State.Mu.Unlock()
	return res
}

func (a *App) GetEnvironment() ipc.EnvironmentState {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	return a.State.Environment
}

func (a *App) SetEnvironment(hour, minute uint8, weatherA *uint8) ipc.EnvironmentState {
	a.State.Mu.Lock()
	a.State.Environment.Hour = hour % 24
	a.State.Environment.Minute = minute % 60
	if weatherA != nil {
		a.State.Environment.WeatherA = *weatherA
	}
	env := a.State.Environment
	a.State.Mu.Unlock()
	return env
}

func (a *App) GetViewSettings() ipc.ViewSettings {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	return a.State.View
}

func (a *App) SetViewSettings(interior *int32, allInteriors, collision *bool) ipc.ViewSettings {
	a.State.Mu.Lock()
	if interior != nil {
		a.State.View.Interior = *interior
	}
	if allInteriors != nil {
		a.State.View.AllInteriors = *allInteriors
	}
	if collision != nil {
		a.State.View.Collision = *collision
	}
	v := a.State.View
	a.State.Mu.Unlock()
	return v
}

// --- Scene & Pawn Maps ---

func (a *App) GetScene() SceneWithRevision {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	return a.sceneSnapshotLocked()
}

func (a *App) CheckMap() mapcheck.MapCheckReport {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	return mapcheck.RunMapCheck(a.State.Document, a.State.Game)
}

func (a *App) NewMap(mapName string, format scene.PawnFormat) SceneWithRevision {
	a.State.Mu.Lock()
	a.State.Document = scene.NewMapDocument(mapName, format)
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap
}

func (a *App) SetMapFormat(format scene.PawnFormat) SceneWithRevision {
	a.State.Mu.Lock()
	a.State.Document.SetFormat(format)
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap
}

func (a *App) ImportPawn(mapName, source string) ImportPawnResponse {
	doc, rep := pawn.ParsePawn(mapName, source)
	a.State.Mu.Lock()
	a.State.Document = doc
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return ImportPawnResponse{Scene: snap, Report: rep}
}

func (a *App) ImportPawnFile(path string) (ImportPawnResponse, error) {
	src, err := gta.ReadTextLossy(path)
	if err != nil {
		return ImportPawnResponse{}, err
	}
	doc, rep := pawn.ParseMapFile(path, src)
	doc.MarkClean()
	a.State.Mu.Lock()
	a.State.Document = doc
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return ImportPawnResponse{Scene: snap, Report: rep}, nil
}

func (a *App) PickAndImportPawnFile() (*ImportPawnResponse, error) {
	if a.Dialogs == nil {
		return nil, errors.New("dialog provider not configured")
	}
	selected, err := a.Dialogs.OpenFile("Open Pawn / MTA / IPL Map", []FileFilter{{DisplayName: "Map Files", Pattern: "*.pwn;*.inc;*.map;*.ipl"}})
	if err != nil || selected == "" {
		return nil, err
	}
	res, err := a.ImportPawnFile(selected)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

func (a *App) ExportPawnCode() string {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	return pawn.ExportPawn(a.State.Document)
}

func (a *App) SavePawnFile(path string) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	if a.State.Document.HasAnySession() {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, errors.New("finish active IPC edit session before saving")
	}
	code := pawn.ExportPawn(a.State.Document)
	a.State.Mu.Unlock()
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		return SceneWithRevision{}, err
	}
	a.State.Mu.Lock()
	p := path
	a.State.Document.Path = &p
	a.State.Document.MarkClean()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	return snap, nil
}

func (a *App) PickAndSavePawnFile(defaultName string) (*SceneWithRevision, error) {
	if a.Dialogs == nil {
		return nil, errors.New("dialog provider not configured")
	}
	target, err := a.Dialogs.SaveFile("Save Pawn Map", defaultName+".pwn", []FileFilter{{DisplayName: "Pawn Maps", Pattern: "*.pwn;*.inc"}})
	if err != nil || target == "" {
		return nil, err
	}
	snap, err := a.SavePawnFile(target)
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

func (a *App) AddObject(modelID int32, pos math3d.Vec3, rot math3d.RotationDegrees) SceneWithRevision {
	a.State.Mu.Lock()
	a.State.Document.AddObject(modelID, pos, rot)
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap
}

func (a *App) AddElement(kind scene.ElementKind, modelID int32, pos math3d.Vec3, rot math3d.RotationDegrees, extra map[string]string, snapGround bool) SceneWithRevision {
	a.State.Mu.Lock()
	if snapGround && a.State.Game != nil {
		if sz, ok := mapcheck.SnapZForElement(kind, modelID, pos.X, pos.Y, pos.Z, mapcheck.ScopeAny, a.State.Document.Objects, a.State.Document.Removals, a.State.Game); ok {
			pos.Z = sz
		}
	}
	a.State.Document.AddElement(kind, modelID, pos, rot, extra)
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap
}

func (a *App) UpdateElementProperties(id uint64, props map[string]string) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	if err := a.State.Document.UpdateProperties(id, props); err != nil {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, err
	}
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap, nil
}

func (a *App) SnapElementToGround(id uint64) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	o, ok := a.State.Document.GetObject(id)
	if !ok {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, scene.ErrObjectNotFound
	}
	pos := o.Position
	if a.State.Game != nil {
		if sz, ok := mapcheck.SnapZForElement(o.Kind, o.ModelID, pos.X, pos.Y, pos.Z, mapcheck.ScopeAny, a.State.Document.Objects, a.State.Document.Removals, a.State.Game); ok {
			pos.Z = sz
		}
	}
	_ = a.State.Document.UpdateTransform(id, pos, o.Rotation)
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap, nil
}

func (a *App) RemoveWorldBuilding(modelID int32, pos math3d.Vec3, radius float32) SceneWithRevision {
	a.State.Mu.Lock()
	a.State.Document.AddRemoval(modelID, pos, max(radius, float32(0.25)))
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap
}

func (a *App) RestoreWorldBuilding(id uint64) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	if err := a.State.Document.RemoveRemoval(id); err != nil {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, err
	}
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap, nil
}

func (a *App) UpdateObjectTransform(id uint64, pos math3d.Vec3, rot math3d.RotationDegrees) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	if err := a.State.Document.UpdateTransform(id, pos, rot); err != nil {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, err
	}
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap, nil
}

func (a *App) SetObjectMaterial(id uint64, mat scene.MaterialOverride) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	if err := a.State.Document.SetMaterial(id, mat); err != nil {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, err
	}
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap, nil
}

func (a *App) ClearObjectMaterial(id uint64, slot int) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	if err := a.State.Document.ClearMaterial(id, slot); err != nil {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, err
	}
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap, nil
}

func (a *App) DuplicateObject(id uint64, offset math3d.Vec3) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	if _, err := a.State.Document.DuplicateObject(id, offset); err != nil {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, err
	}
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap, nil
}

func (a *App) DeleteObject(id uint64) (SceneWithRevision, error) {
	a.State.Mu.Lock()
	if err := a.State.Document.DeleteObject(id); err != nil {
		a.State.Mu.Unlock()
		return SceneWithRevision{}, err
	}
	a.State.BumpScene()
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap, nil
}

func (a *App) UndoScene() SceneWithRevision {
	a.State.Mu.Lock()
	if a.State.Document.Undo() {
		a.State.BumpScene()
	}
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap
}

func (a *App) RedoScene() SceneWithRevision {
	a.State.Mu.Lock()
	if a.State.Document.Redo() {
		a.State.BumpScene()
	}
	snap := a.sceneSnapshotLocked()
	a.State.Mu.Unlock()
	a.State.NotifyChange()
	return snap
}

// --- Mission, Architecture, Filterscript, Play Mode & Video ---

func (a *App) GetMissionState() MissionStateResponse {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	diags := []mission.MissionDiagnostic{}
	var fsPtr *string
	if a.State.Mission != nil {
		diags = mission.ValidateMission(a.State.Mission, a.State.Document)
		if a.State.Filterscript != "" {
			s := a.State.Filterscript
			fsPtr = &s
		}
	}
	return MissionStateResponse{
		MissionRevision: a.State.MissionRevision,
		Mission:         a.State.Mission,
		FilterscriptPwn: fsPtr,
		Diagnostics:     diags,
		PlaySession:     a.State.PlaySession,
		LastPlaytest:    a.State.LastPlaytest,
		MCPSocketPath:   a.State.SocketPath,
	}
}

func (a *App) PublishMission(rawMission map[string]any, syncEntities, replaceEntities bool) (MissionStateResponse, error) {
	b, _ := json.Marshal(map[string]any{
		"mission": rawMission, "sync_entities": syncEntities, "replace_entities": replaceEntities,
	})
	if _, _, _, err := ipc.HandleCommand(a.State, "wails", "desktop", "mission_publish", []string{string(b)}); err != nil {
		return MissionStateResponse{}, err
	}
	a.State.NotifyChange()
	return a.GetMissionState(), nil
}

func (a *App) GetSceneArchitecture() mission.SceneArchitecture {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	return mission.AnalyzeSceneArchitecture(a.State.Document, a.State.Mission, a.State.Game)
}

func (a *App) ExportFilterscriptCode() string {
	a.State.Mu.Lock()
	defer a.State.Mu.Unlock()
	if a.State.Mission != nil {
		return mission.GenerateFilterscript(a.State.Mission, a.State.Document)
	}
	return pawn.ExportPawn(a.State.Document)
}

func (a *App) SaveFilterscriptFile(path string) (string, error) {
	code := a.ExportFilterscriptCode()
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func (a *App) PickAndSaveFilterscriptFile(defaultName string) (*string, error) {
	if a.Dialogs == nil {
		return nil, errors.New("dialog provider not configured")
	}
	if defaultName == "" {
		defaultName = "mission.pwn"
	}
	target, err := a.Dialogs.SaveFile("Save SA-MP Filterscript", defaultName, []FileFilter{{DisplayName: "SA-MP Filterscript", Pattern: "*.pwn"}})
	if err != nil || target == "" {
		return nil, err
	}
	saved, err := a.SaveFilterscriptFile(target)
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (a *App) PlayStart(autoStartCommand bool) mission.PlaySession {
	b, _ := json.Marshal(map[string]any{"auto_start_command": autoStartCommand})
	body, _, _, _ := ipc.HandleCommand(a.State, "wails", "desktop", "play_start", []string{string(b)})
	a.State.NotifyChange()
	return *body["play_session"].(*mission.PlaySession)
}

func (a *App) PlayStop() {
	_, _, _, _ = ipc.HandleCommand(a.State, "wails", "desktop", "play_stop", nil)
	a.State.NotifyChange()
}

func (a *App) PlayStep(in mission.PlayInput) mission.PlaySession {
	b, _ := json.Marshal(in)
	body, _, _, _ := ipc.HandleCommand(a.State, "wails", "desktop", "play_step", []string{string(b)})
	a.State.NotifyChange()
	return body["play_session"].(mission.PlaySession)
}

var videoExtRE = regexp.MustCompile(`(?i)\.(mp4|gif)$`)

func (a *App) RecordSceneVideo(mode, outputPath, shotID string, width, height, fps int, burnHud bool, storyboardPath string) (render.RecordResult, error) {
	payload := map[string]any{
		"mode": mode, "output_path": outputPath, "shot_id": shotID,
		"width": width, "height_px": height, "fps": fps, "burn_hud": burnHud, "storyboard_path": storyboardPath,
	}
	b, _ := json.Marshal(payload)
	body, _, _, err := ipc.HandleCommand(a.State, "wails", "desktop", "record_video", []string{string(b)})
	if err != nil {
		return render.RecordResult{}, err
	}
	outBytes, _ := json.Marshal(body)
	var rr render.RecordResult
	_ = json.Unmarshal(outBytes, &rr)
	return rr, nil
}

func (a *App) PickAndRecordSceneVideo(mode, shotID string, width, height, fps int, burnHud bool) (*render.RecordResult, error) {
	if a.Dialogs == nil {
		return nil, errors.New("dialog provider not configured")
	}
	target, err := a.Dialogs.SaveFile("Record Scene Video", "haumea_"+mode+".mp4", []FileFilter{
		{DisplayName: "MP4 Video", Pattern: "*.mp4"},
		{DisplayName: "Animated GIF", Pattern: "*.gif"},
	})
	if err != nil || target == "" {
		return nil, err
	}
	storyPath := target + "_storyboard.png"
	if videoExtRE.MatchString(target) {
		storyPath = videoExtRE.ReplaceAllString(target, "_storyboard.png")
	}
	if width <= 0 {
		width = 640
	}
	if height <= 0 {
		height = 360
	}
	if fps <= 0 {
		fps = 12
	}
	rr, err := a.RecordSceneVideo(mode, target, shotID, width, height, fps, burnHud, storyPath)
	if err != nil {
		return nil, err
	}
	return &rr, nil
}

// --- Binary Asset HTTP Middleware (for Wails AssetServer.Handler) ---

func (a *App) BinaryHandler() http.Handler {
	mux := http.NewServeMux()
	writeBin := func(w http.ResponseWriter, b []byte) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(b)
	}
	mux.HandleFunc("/api/binary/model-mesh", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.URL.Query().Get("modelId"), 10, 32)
		a.State.Mu.Lock()
		gm := a.State.Game
		a.State.Mu.Unlock()
		if gm == nil {
			writeBin(w, nil)
			return
		}
		dff, err := gm.LoadModelMesh(int32(id))
		if err != nil {
			writeBin(w, nil)
			return
		}
		writeBin(w, gta.EncodeMeshBinary(dff))
	})
	mux.HandleFunc("/api/binary/model-multimaterial", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.URL.Query().Get("modelId"), 10, 32)
		a.State.Mu.Lock()
		gm := a.State.Game
		a.State.Mu.Unlock()
		if gm == nil {
			writeBin(w, nil)
			return
		}
		dff, err := gm.LoadModelMesh(int32(id))
		if err != nil {
			writeBin(w, nil)
			return
		}
		writeBin(w, gta.EncodeMultimaterialMeshBinary(dff))
	})
	mux.HandleFunc("/api/binary/posed-mesh", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, _ := strconv.ParseInt(q.Get("modelId"), 10, 32)
		tSec, _ := strconv.ParseFloat(q.Get("timeSec"), 32)
		looped := q.Get("looped") != "false"
		a.State.Mu.Lock()
		gm := a.State.Game
		a.State.Mu.Unlock()
		if gm == nil {
			writeBin(w, nil)
			return
		}
		geoms, err := gm.LoadPosedModelMesh(int32(id), q.Get("animLib"), q.Get("animName"), float32(tSec), looped)
		if err != nil {
			writeBin(w, nil)
			return
		}
		writeBin(w, gta.EncodeMultimaterialMeshBinaryFromGeoms(geoms))
	})
	mux.HandleFunc("/api/binary/model-texture", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.URL.Query().Get("modelId"), 10, 32)
		a.State.Mu.Lock()
		gm := a.State.Game
		a.State.Mu.Unlock()
		if gm == nil {
			writeBin(w, nil)
			return
		}
		def, ok := gm.GetModel(int32(id))
		if !ok {
			writeBin(w, nil)
			return
		}
		dff, err := gm.LoadModelMesh(int32(id))
		if err != nil || len(dff.Geometries) == 0 || len(dff.Geometries[0].Materials) == 0 || dff.Geometries[0].Materials[0].TextureName == nil {
			writeBin(w, nil)
			return
		}
		tex, err := gm.LoadTexture(def.TxdName, *dff.Geometries[0].Materials[0].TextureName)
		if err != nil {
			writeBin(w, nil)
			return
		}
		writeBin(w, gta.EncodeHMTX(tex.Width, tex.Height, tex.RGBA))
	})
	mux.HandleFunc("/api/binary/texture-rgba", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		txdName := q.Get("txdName")
		texName := q.Get("textureName")
		a.State.Mu.Lock()
		gm := a.State.Game
		a.State.Mu.Unlock()
		if gm == nil {
			writeBin(w, nil)
			return
		}
		if txdName == "" {
			if srcID, err := strconv.ParseInt(q.Get("sourceModelId"), 10, 32); err == nil {
				if def, ok := gm.GetModel(int32(srcID)); ok {
					txdName = def.TxdName
				}
			}
		}
		tex, err := gm.LoadTexture(txdName, texName)
		if err != nil {
			writeBin(w, nil)
			return
		}
		writeBin(w, gta.EncodeHMTX(tex.Width, tex.Height, tex.RGBA))
	})
	mux.HandleFunc("/api/binary/capture-preview", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		wPx, _ := strconv.Atoi(q.Get("width"))
		hPx, _ := strconv.Atoi(q.Get("height"))
		if wPx <= 0 {
			wPx = 960
		}
		if hPx <= 0 {
			hPx = 540
		}
		wPx = max(min(wPx, 1280), 160)
		hPx = max(min(hPx, 720), 90)
		a.State.Mu.Lock()
		snap := a.State.RenderSnapshot(false)
		cam := a.State.Camera
		a.State.Mu.Unlock()
		rgba := render.RenderSnapshotRGBA(&snap, render.CameraPose{
			Position: cam.Position, Target: cam.Target, Up: cam.Up, FovDeg: cam.Fov,
		}, wPx, hPx)
		writeBin(w, gta.EncodeHMTX(uint32(wPx), uint32(hPx), rgba))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/binary/") {
			mux.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

// CleanDefaultPath trims path separators for safe default filenames.
func CleanDefaultPath(name string) string { return filepath.Base(name) }
