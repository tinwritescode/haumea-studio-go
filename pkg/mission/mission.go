package mission

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/mapcheck"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

type FilterscriptRuntime string

const (
	RuntimeOpenMp FilterscriptRuntime = "open_mp"
	RuntimeSamp   FilterscriptRuntime = "samp"
)

type DialogStyle string

const (
	DialogMsgbox   DialogStyle = "msgbox"
	DialogInput    DialogStyle = "input"
	DialogList     DialogStyle = "list"
	DialogPassword DialogStyle = "password"
)

func (d DialogStyle) PawnConst() string {
	switch d {
	case DialogInput:
		return "DIALOG_STYLE_INPUT"
	case DialogList:
		return "DIALOG_STYLE_LIST"
	case DialogPassword:
		return "DIALOG_STYLE_PASSWORD"
	default:
		return "DIALOG_STYLE_MSGBOX"
	}
}

type DiagnosticSeverity string

const (
	DiagError   DiagnosticSeverity = "error"
	DiagWarning DiagnosticSeverity = "warning"
)

type CameraFollow struct {
	Mode      string `json:"mode"` // "player" | "entity"
	Distance  int32  `json:"distance,omitempty"`
	Height    int32  `json:"height,omitempty"`
	EntityKey string `json:"entity_key,omitempty"`
}

type CameraKeyframe struct {
	TimeSec  float64       `json:"time_sec"`
	Position [3]float64    `json:"position"`
	Target   [3]float64    `json:"target"`
	Fov      float64       `json:"fov"`
	Follow   *CameraFollow `json:"follow"`
	Easing   string        `json:"easing"` // "linear" | "smoothstep"
	Caption  *string       `json:"caption"`
}

type CameraShot struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	FPS       uint32           `json:"fps"`
	Keyframes []CameraKeyframe `json:"keyframes"`
}

type MissionEnvironment struct {
	Hour    uint8 `json:"hour"`
	Minute  uint8 `json:"minute"`
	Weather uint8 `json:"weather"`
}

type SceneZone struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Role        string      `json:"role"`
	Center      math3d.Vec3 `json:"center"`
	Radius      float64     `json:"radius"`
	Group       *string     `json:"group"`
	Description string      `json:"description"`
}

type MissionEntitySpec struct {
	Key            string                   `json:"key"`
	Kind           scene.ElementKind        `json:"kind"`
	ModelID        int32                    `json:"model_id"`
	Position       math3d.Vec3              `json:"position"`
	Rotation       math3d.RotationDegrees   `json:"rotation"`
	DrawDistance   float32                  `json:"draw_distance"`
	StreamDistance float32                  `json:"stream_distance"`
	WorldID        int32                    `json:"world_id"`
	InteriorID     int32                    `json:"interior_id"`
	Label          *string                  `json:"label"`
	Group          *string                  `json:"group"`
	Zone           *string                  `json:"zone"`
	SnapToGround   *bool                    `json:"snap_to_ground,omitempty"`
	Materials      []scene.MaterialOverride `json:"materials"`
	Extra          map[string]string        `json:"extra"`
}

func (e *MissionEntitySpec) ShouldSnap() bool {
	return e.SnapToGround == nil || *e.SnapToGround
}

type StageTrigger struct {
	Kind           string       `json:"kind"` // enter_checkpoint | pickup | interact_actor | enter_vehicle | command | dialog_choice | timer
	Position       *math3d.Vec3 `json:"position,omitempty"`
	Radius         float32      `json:"radius,omitempty"`
	Race           bool         `json:"race,omitempty"`
	EntityKey      *string      `json:"entity_key,omitempty"`
	Prompt         string       `json:"prompt,omitempty"`
	ModelID        *int32       `json:"model_id,omitempty"`
	Command        string       `json:"command,omitempty"`
	DialogID       int32        `json:"dialog_id,omitempty"`
	ExpectedButton *uint8       `json:"expected_button,omitempty"`
	ListItem       *int32       `json:"listitem,omitempty"`
	Seconds        float32      `json:"seconds,omitempty"`
}

func (t StageTrigger) ExpectedBtn() uint8 {
	if t.ExpectedButton != nil {
		return *t.ExpectedButton
	}
	return 1
}

type MissionAction struct {
	Kind       string                  `json:"kind"` // send_message | game_text | show_dialog | set_checkpoint | disable_checkpoint | play_actor_anim | move_object | set_weather_time | give_reward | set_camera | restore_camera | complete_mission | fail_mission
	Color      string                  `json:"color,omitempty"`
	Text       string                  `json:"text,omitempty"`
	DurationMs uint32                  `json:"duration_ms,omitempty"`
	Style      any                     `json:"style,omitempty"` // uint8 for game_text, DialogStyle string for show_dialog
	DialogID   int32                   `json:"dialog_id,omitempty"`
	Title      string                  `json:"title,omitempty"`
	Body       string                  `json:"body,omitempty"`
	Button1    string                  `json:"button1,omitempty"`
	Button2    string                  `json:"button2,omitempty"`
	Position   *math3d.Vec3            `json:"position,omitempty"`
	Target     *math3d.Vec3            `json:"target,omitempty"`
	Rotation   *math3d.RotationDegrees `json:"rotation,omitempty"`
	Radius     float32                 `json:"radius,omitempty"`
	EntityKey  string                  `json:"entity_key,omitempty"`
	Library    string                  `json:"library,omitempty"`
	Name       string                  `json:"name,omitempty"`
	Looped     *bool                   `json:"looped,omitempty"`
	Speed      float32                 `json:"speed,omitempty"`
	Hour       uint8                   `json:"hour,omitempty"`
	Weather    uint8                   `json:"weather,omitempty"`
	Money      int32                   `json:"money,omitempty"`
	Score      int32                   `json:"score,omitempty"`
	Message    *string                 `json:"message,omitempty"`
	Summary    *string                 `json:"summary,omitempty"`
	Reason     string                  `json:"reason,omitempty"`
}

func (a MissionAction) DialogStyleVal() DialogStyle {
	if s, ok := a.Style.(string); ok && s != "" {
		return DialogStyle(s)
	}
	return DialogMsgbox
}

func (a MissionAction) GameTextStyleVal() uint8 {
	switch v := a.Style.(type) {
	case float64:
		return uint8(v)
	case int:
		return uint8(v)
	case uint8:
		return v
	default:
		return 4
	}
}

func (a MissionAction) IsLooped() bool { return a.Looped == nil || *a.Looped }

type MissionStage struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Objective  string            `json:"objective"`
	Zone       *string           `json:"zone"`
	Trigger    StageTrigger      `json:"trigger"`
	OnEnter    []MissionAction   `json:"on_enter"`
	OnComplete []MissionAction   `json:"on_complete"`
	NextStage  *string           `json:"next_stage"`
	Branches   map[string]string `json:"branches"`
}

type MissionSpec struct {
	ID              string              `json:"id"`
	Title           string              `json:"title"`
	Description     string              `json:"description"`
	Author          string              `json:"author"`
	Command         string              `json:"command"`
	Format          scene.PawnFormat    `json:"format"`
	TargetRuntime   FilterscriptRuntime `json:"target_runtime"`
	StartPosition   math3d.Vec3         `json:"start_position"`
	StartHeading    float64             `json:"start_heading"`
	PlayerSkin      int32               `json:"player_skin"`
	Environment     *MissionEnvironment `json:"environment"`
	Zones           []SceneZone         `json:"zones"`
	Entities        []MissionEntitySpec `json:"entities"`
	Stages          []MissionStage      `json:"stages"`
	Shots           []CameraShot        `json:"shots"`
	CustomPawnHooks map[string]string   `json:"custom_pawn_hooks"`
	Tags            []string            `json:"tags"`
}

type MissionDiagnostic struct {
	Severity  DiagnosticSeverity `json:"severity"`
	Code      string             `json:"code"`
	Message   string             `json:"message"`
	StageID   *string            `json:"stage_id"`
	EntityKey *string            `json:"entity_key"`
}

func (m *MissionSpec) NormalizedCommand() string {
	c := strings.TrimSpace(m.Command)
	if c == "" {
		return "/startmission"
	}
	if !strings.HasPrefix(c, "/") {
		return "/" + c
	}
	return c
}

func (m *MissionSpec) EntityByKey(key string) *MissionEntitySpec {
	for i := range m.Entities {
		if m.Entities[i].Key == key {
			return &m.Entities[i]
		}
	}
	return nil
}

func (m *MissionSpec) ApplyDefaults() {
	if m.Author == "" {
		m.Author = "Haumea AI Studio"
	}
	if m.Format == "" {
		m.Format = scene.PawnFormatStreamer
	}
	if m.TargetRuntime == "" {
		m.TargetRuntime = RuntimeOpenMp
	}
	if m.Zones == nil {
		m.Zones = []SceneZone{}
	}
	if m.Entities == nil {
		m.Entities = []MissionEntitySpec{}
	}
	if m.Stages == nil {
		m.Stages = []MissionStage{}
	}
	if m.Shots == nil {
		m.Shots = []CameraShot{}
	}
	if m.CustomPawnHooks == nil {
		m.CustomPawnHooks = map[string]string{}
	}
	if m.Tags == nil {
		m.Tags = []string{}
	}
	for i := range m.Zones {
		if m.Zones[i].Role == "" {
			m.Zones[i].Role = "area"
		}
		if m.Zones[i].Radius <= 0 {
			m.Zones[i].Radius = 25.0
		}
	}
	for i := range m.Entities {
		e := &m.Entities[i]
		if e.Kind == "" {
			e.Kind = scene.KindObject
		}
		if e.DrawDistance == 0 {
			e.DrawDistance = 300.0
		}
		if e.StreamDistance == 0 {
			e.StreamDistance = 300.0
		}
		if e.Extra == nil {
			e.Extra = map[string]string{}
		}
		if e.Materials == nil {
			e.Materials = []scene.MaterialOverride{}
		}
	}
	for i := range m.Stages {
		s := &m.Stages[i]
		if s.OnEnter == nil {
			s.OnEnter = []MissionAction{}
		}
		if s.OnComplete == nil {
			s.OnComplete = []MissionAction{}
		}
		if s.Branches == nil {
			s.Branches = map[string]string{}
		}
		if s.Trigger.Kind == "enter_checkpoint" && s.Trigger.Radius == 0 {
			s.Trigger.Radius = 3.5
		}
		if s.Trigger.Kind == "pickup" && s.Trigger.Radius == 0 {
			s.Trigger.Radius = 2.2
		}
		if s.Trigger.Kind == "interact_actor" {
			if s.Trigger.Radius == 0 {
				s.Trigger.Radius = 3.5
			}
			if s.Trigger.Prompt == "" {
				s.Trigger.Prompt = "Press F/E to talk"
			}
		}
	}
	for i := range m.Shots {
		if m.Shots[i].FPS == 0 {
			m.Shots[i].FPS = 24
		}
		for j := range m.Shots[i].Keyframes {
			if m.Shots[i].Keyframes[j].Fov == 0 {
				m.Shots[i].Keyframes[j].Fov = 60.0
			}
			if m.Shots[i].Keyframes[j].Easing == "" {
				m.Shots[i].Keyframes[j].Easing = "smoothstep"
			}
		}
	}
}

func SanitizeMissionID(raw string) string {
	var sb strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case r >= 'A' && r <= 'Z':
			sb.WriteRune(r + 32)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			sb.WriteRune(r)
		default:
			sb.WriteByte('_')
		}
	}
	out := strings.Trim(sb.String(), "_")
	if out == "" {
		return "mission"
	}
	return out
}

func strPtr(s string) *string { return &s }

// ValidateMission checks all structural, referential, and reachability invariants.
func ValidateMission(spec *MissionSpec, doc *scene.MapDocument) []MissionDiagnostic {
	diags := []MissionDiagnostic{}
	if strings.TrimSpace(spec.ID) == "" {
		diags = append(diags, MissionDiagnostic{Severity: DiagError, Code: "empty_id", Message: "Mission id is empty"})
	}
	if strings.TrimSpace(spec.Title) == "" {
		diags = append(diags, MissionDiagnostic{Severity: DiagError, Code: "empty_title", Message: "Mission title is empty"})
	}
	if len(spec.Stages) == 0 {
		diags = append(diags, MissionDiagnostic{Severity: DiagError, Code: "no_stages", Message: "Mission has no stages"})
	}

	entityKeys := map[string]bool{}
	if doc != nil {
		for _, o := range doc.Objects {
			if k := o.Extra["mission_key"]; k != "" {
				entityKeys[k] = true
			}
		}
	}
	seenEnt := map[string]bool{}
	for _, e := range spec.Entities {
		if strings.TrimSpace(e.Key) == "" {
			diags = append(diags, MissionDiagnostic{Severity: DiagError, Code: "empty_entity_key", Message: "Entity key cannot be empty"})
			continue
		}
		if seenEnt[e.Key] {
			diags = append(diags, MissionDiagnostic{Severity: DiagError, Code: "duplicate_entity_key", Message: fmt.Sprintf("Duplicate entity key %q", e.Key), EntityKey: strPtr(e.Key)})
		}
		seenEnt[e.Key] = true
		entityKeys[e.Key] = true
	}

	zoneIDs := map[string]bool{}
	for _, z := range spec.Zones {
		zoneIDs[z.ID] = true
	}

	stageByID := map[string]*MissionStage{}
	for i := range spec.Stages {
		st := &spec.Stages[i]
		if _, dup := stageByID[st.ID]; dup {
			diags = append(diags, MissionDiagnostic{Severity: DiagError, Code: "duplicate_stage_id", Message: fmt.Sprintf("Duplicate stage id %q", st.ID), StageID: strPtr(st.ID)})
		}
		stageByID[st.ID] = st
	}

	checkEnt := func(stageID, key string) {
		if key != "" && !entityKeys[key] {
			diags = append(diags, MissionDiagnostic{
				Severity: DiagError, Code: "missing_entity_ref",
				Message: fmt.Sprintf("Stage %q references missing entity %q", stageID, key),
				StageID: strPtr(stageID), EntityKey: strPtr(key),
			})
		}
	}

	for _, st := range spec.Stages {
		if len(spec.Zones) > 0 && st.Zone != nil && *st.Zone != "" && !zoneIDs[*st.Zone] {
			diags = append(diags, MissionDiagnostic{
				Severity: DiagWarning, Code: "unknown_zone",
				Message: fmt.Sprintf("Stage %q references unknown zone %q", st.ID, *st.Zone),
				StageID: strPtr(st.ID),
			})
		}
		if st.NextStage != nil && *st.NextStage != "" {
			if _, ok := stageByID[*st.NextStage]; !ok {
				diags = append(diags, MissionDiagnostic{
					Severity: DiagError, Code: "broken_next_stage",
					Message: fmt.Sprintf("Stage %q next_stage %q does not exist", st.ID, *st.NextStage),
					StageID: strPtr(st.ID),
				})
			}
		}
		for bk, target := range st.Branches {
			if _, ok := stageByID[target]; !ok {
				diags = append(diags, MissionDiagnostic{
					Severity: DiagError, Code: "broken_branch",
					Message: fmt.Sprintf("Stage %q branch %q targets missing stage %q", st.ID, bk, target),
					StageID: strPtr(st.ID),
				})
			}
		}
		switch st.Trigger.Kind {
		case "interact_actor":
			if st.Trigger.EntityKey != nil {
				checkEnt(st.ID, *st.Trigger.EntityKey)
			}
		case "pickup", "enter_vehicle":
			if st.Trigger.EntityKey != nil {
				checkEnt(st.ID, *st.Trigger.EntityKey)
			}
		case "timer":
			if st.Trigger.Seconds <= 0 {
				diags = append(diags, MissionDiagnostic{
					Severity: DiagWarning, Code: "non_positive_timer",
					Message: fmt.Sprintf("Stage %q timer seconds must be > 0", st.ID),
					StageID: strPtr(st.ID),
				})
			}
		}
		for _, act := range append(append([]MissionAction{}, st.OnEnter...), st.OnComplete...) {
			if act.Kind == "play_actor_anim" || act.Kind == "move_object" {
				checkEnt(st.ID, act.EntityKey)
			}
		}
	}

	if len(spec.Stages) > 0 {
		visited := map[string]bool{}
		var dfs func(id string)
		dfs = func(id string) {
			if visited[id] {
				return
			}
			st, ok := stageByID[id]
			if !ok {
				return
			}
			visited[id] = true
			if st.NextStage != nil && *st.NextStage != "" {
				dfs(*st.NextStage)
			}
			for _, target := range st.Branches {
				dfs(target)
			}
		}
		dfs(spec.Stages[0].ID)
		for _, st := range spec.Stages {
			if !visited[st.ID] {
				diags = append(diags, MissionDiagnostic{
					Severity: DiagWarning, Code: "unreachable_stage",
					Message: fmt.Sprintf("Stage %q is unreachable from initial stage %q", st.ID, spec.Stages[0].ID),
					StageID: strPtr(st.ID),
				})
			}
		}
	}
	return diags
}

// SyncMissionEntitiesToDocument synchronizes MissionSpec entities into doc, optionally snapping Z.
func SyncMissionEntitiesToDocument(spec *MissionSpec, doc *scene.MapDocument, game *gta.GameMount, replaceExisting bool) map[string]uint64 {
	doc.SetFormat(spec.Format)
	if replaceExisting {
		var toDelete []uint64
		for _, o := range doc.Objects {
			if o.Extra["mission_key"] != "" {
				toDelete = append(toDelete, o.ID)
			}
		}
		for _, id := range toDelete {
			_ = doc.DeleteObject(id)
		}
	}
	result := map[string]uint64{}
	for i := range spec.Entities {
		ent := &spec.Entities[i]
		// Remove any existing entity with the same mission_key.
		for _, o := range doc.Objects {
			if o.Extra["mission_key"] == ent.Key {
				_ = doc.DeleteObject(o.ID)
				break
			}
		}
		ext := maps.Clone(ent.Extra)
		if ext == nil {
			ext = map[string]string{}
		}
		ext["mission_key"] = ent.Key
		if ent.Zone != nil && *ent.Zone != "" {
			ext["zone"] = *ent.Zone
		}
		grp := spec.ID
		if ent.Group != nil && *ent.Group != "" {
			grp = *ent.Group
		} else if ent.Zone != nil && *ent.Zone != "" {
			grp = *ent.Zone
		}
		ext["group"] = grp
		lbl := ent.Key
		if ent.Label != nil && *ent.Label != "" {
			lbl = *ent.Label
		}
		ext["name"] = lbl
		ext["world"] = strconv.Itoa(int(ent.WorldID))
		ext["interior"] = strconv.Itoa(int(ent.InteriorID))
		ext["draw_distance"] = fmt.Sprintf("%.2f", ent.DrawDistance)
		ext["stream_distance"] = fmt.Sprintf("%.2f", ent.StreamDistance)

		pos := ent.Position
		if ent.ShouldSnap() && game != nil {
			scope := mapcheck.SupportScope{WorldID: ent.WorldID, InteriorID: ent.InteriorID}
			if sz, ok := mapcheck.SnapZForElement(ent.Kind, ent.ModelID, pos.X, pos.Y, pos.Z, scope, doc.Objects, doc.Removals, game); ok {
				pos.Z = sz
			}
		}
		placed := doc.AddElement(ent.Kind, ent.ModelID, pos, ent.Rotation, ext)
		for _, mat := range ent.Materials {
			_ = doc.SetMaterial(placed.ID, mat)
		}
		result[ent.Key] = placed.ID
	}
	return result
}

// ResolveEntityPosition resolves a mission entity's world position from doc first, falling back to spec.
func ResolveEntityPosition(key string, spec *MissionSpec, doc *scene.MapDocument) (math3d.Vec3, bool) {
	if doc != nil {
		for _, o := range doc.Objects {
			if o.Extra["mission_key"] == key {
				return o.Position, true
			}
		}
	}
	if spec != nil {
		if ent := spec.EntityByKey(key); ent != nil {
			return ent.Position, true
		}
	}
	return math3d.Vec3{}, false
}
