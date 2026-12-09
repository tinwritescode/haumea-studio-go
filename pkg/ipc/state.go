package ipc

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/mission"
	"github.com/tinwritescode/haumea-studio-go/pkg/render"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

type CameraState struct {
	Position [3]float64 `json:"position"`
	Target   [3]float64 `json:"target"`
	Up       [3]float64 `json:"up"`
	Fov      float64    `json:"fov"`
	Viewport [2]int     `json:"viewport"`
}

func DefaultCamera() CameraState {
	return CameraState{
		Position: [3]float64{2495.0, -1690.0, 24.0},
		Target:   [3]float64{2495.0, -1670.0, 14.0},
		Up:       [3]float64{0, 0, 1},
		Fov:      60.0,
		Viewport: [2]int{960, 540},
	}
}

func (c CameraState) Basis() (fwd, right, up math3d.Vec3) {
	pos := math3d.Vec3FromArray(c.Position)
	tgt := math3d.Vec3FromArray(c.Target)
	upRef := math3d.Vec3FromArray(c.Up)
	if upRef.LenSq() < 1e-6 {
		upRef = math3d.Vec3{Z: 1}
	}
	fwd = tgt.Sub(pos).Normalize()
	if fwd.LenSq() < 1e-6 {
		fwd = math3d.Vec3{Y: 1}
	}
	right = fwd.Cross(upRef).Normalize()
	if right.LenSq() < 1e-6 {
		right = math3d.Vec3{X: 1}
	}
	up = right.Cross(fwd).Normalize()
	return fwd, right, up
}

func (c CameraState) ToJSON(rev uint32) map[string]any {
	fwd, right, up := c.Basis()
	aspect := float64(max(c.Viewport[0], 1)) / float64(max(c.Viewport[1], 1))
	return map[string]any{
		"position":        c.Position,
		"target":          c.Target,
		"forward":         fwd.Array(),
		"right":           right.Array(),
		"up":              up.Array(),
		"fov":             c.Fov,
		"aspect_ratio":    aspect,
		"viewport":        c.Viewport,
		"near_plane":      0.1,
		"far_plane":       4000.0,
		"projection":      "perspective",
		"camera_revision": rev,
	}
}

type EnvironmentState struct {
	Hour     uint8   `json:"hour"`
	Minute   uint8   `json:"minute"`
	WeatherA uint8   `json:"weather_a"`
	WeatherB uint8   `json:"weather_b"`
	Blend    float64 `json:"blend"`
}

type ViewSettings struct {
	AllHours     bool  `json:"all_hours"`
	AllInteriors bool  `json:"all_interiors"`
	Interior     int32 `json:"interior"`
	Collision    bool  `json:"collision"`
	RadarArt3D   bool  `json:"radar_art_3d"`
}

// EngineState holds the live editor/headless state shared by IPC, MCP, and Desktop.
type EngineState struct {
	Mu sync.Mutex

	Document       *scene.MapDocument
	Game           *gta.GameMount
	WorkspaceDir   string
	ExecutablePath string
	DataDir        string
	SocketPath     string

	SceneRevision   uint32
	CameraRevision  uint32
	MissionRevision uint32

	Camera      CameraState
	CameraBack  []CameraState
	Environment EnvironmentState
	View        ViewSettings

	AgentScope   string
	LogicalPath  string
	PhysicalPath string

	SelectedIDs   []uint64
	Clipboard     []scene.PlacedObject
	SelectionSets map[string][]uint64
	Favourites    map[int32]bool
	Pin           *[3]float64
	RulerEnd      *[3]float64

	Mission       *mission.MissionSpec
	Filterscript  string
	PlaySession   *mission.PlaySession
	LastPlaytest  *mission.PlaytestReport
	PrePlayDoc    *scene.MapDocument
	PrePlayCamera *CameraState

	OnChange func()
}

func NewEngineState() *EngineState {
	exe, _ := os.Executable()
	return &EngineState{
		Document:      scene.NewMapDocument("untitled", scene.PawnFormatStreamer),
		ExecutablePath: exe,
		Camera:        DefaultCamera(),
		Environment:   EnvironmentState{Hour: 12, Minute: 0, WeatherA: 0, WeatherB: 0, Blend: 0},
		View:          ViewSettings{AllHours: true, AllInteriors: false, Interior: 0},
		AgentScope:    "live",
		SelectionSets: map[string][]uint64{},
		Favourites:    map[int32]bool{},
	}
}

func (s *EngineState) BumpScene() { s.SceneRevision++ }

func (s *EngineState) PushCameraBack() {
	s.CameraBack = append(s.CameraBack, s.Camera)
	if len(s.CameraBack) > 10 {
		s.CameraBack = s.CameraBack[1:]
	}
}

func (s *EngineState) RenderSnapshot(showCollision bool) render.RenderSnapshot {
	return render.RenderSnapshot{
		Objects:       s.Document.Clone().Objects,
		Removals:      slices.Clone(s.Document.Removals),
		Game:          s.Game,
		Hour:          s.Environment.Hour,
		Minute:        s.Environment.Minute,
		Interior:      s.View.Interior,
		AllInteriors:  s.View.AllInteriors,
		ShowCollision: showCollision || s.View.Collision,
	}
}

func (s *EngineState) NotifyChange() {
	s.Mu.Lock()
	cb := s.OnChange
	s.Mu.Unlock()
	if cb != nil {
		cb()
	}
}

// WorkspaceConfig holds game/workspace paths loaded from Haumea's workspace.cfg.
type WorkspaceConfig struct {
	GameDir      string
	WorkspaceDir string
}

func defaultConfigDir(goos, home string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Haumea")
	}
	return filepath.Join(home, ".config", "Haumea")
}

// LoadWorkspaceConfig reads game/workspace directives from Haumea's workspace.cfg if present.
func LoadWorkspaceConfig() WorkspaceConfig {
	cfgDir := os.Getenv("HAUMEA_CONFIG_DIR")
	if cfgDir == "" {
		home, _ := os.UserHomeDir()
		cfgDir = defaultConfigDir(runtime.GOOS, home)
	}
	b, err := os.ReadFile(filepath.Join(cfgDir, "workspace.cfg"))
	if err != nil {
		return WorkspaceConfig{}
	}
	var cfg WorkspaceConfig
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "game ") {
			cfg.GameDir = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "game ")), `"`)
		} else if strings.HasPrefix(line, "workspace ") {
			cfg.WorkspaceDir = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "workspace ")), `"`)
		}
	}
	return cfg
}

func isFinite(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
