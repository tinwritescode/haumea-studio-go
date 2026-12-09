package mission

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/mapcheck"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

const (
	PlayerEyeGroundOffset = 1.0
	WalkSpeedMPS          = 4.6
	SprintSpeedMPS        = 7.4
	VehicleSpeedMPS       = 18.0
	MaxStepUpM            = 1.35
)

type ActiveCheckpoint struct {
	Position math3d.Vec3 `json:"position"`
	Radius   float32     `json:"radius"`
	Race     bool        `json:"race"`
}

type ActiveDialog struct {
	DialogID int32       `json:"dialog_id"`
	Style    DialogStyle `json:"style"`
	Title    string      `json:"title"`
	Body     string      `json:"body"`
	Button1  string      `json:"button1"`
	Button2  string      `json:"button2"`
}

type ChatEntry struct {
	TimeSec float64 `json:"time_sec"`
	Color   string  `json:"color"`
	Text    string  `json:"text"`
}

type PlayEvent struct {
	TimeSec float64 `json:"time_sec"`
	Kind    string  `json:"kind"`
	Detail  string  `json:"detail"`
}

type ReplaySample struct {
	TimeSec        float64         `json:"time_sec"`
	PlayerPos      math3d.Vec3     `json:"player_pos"`
	PlayerHeading  float64         `json:"player_heading"`
	InVehicleID    *uint64         `json:"in_vehicle_id"`
	InVehicleModel *int32          `json:"in_vehicle_model"`
	StageID        *string         `json:"stage_id"`
	Objective      string          `json:"objective"`
	GameText       *string         `json:"game_text"`
	CameraOverride *[2][3]float64  `json:"camera_override"`
}

type PlaySession struct {
	Active              bool              `json:"active"`
	MissionID           *string           `json:"mission_id"`
	PlayerPos           math3d.Vec3       `json:"player_pos"`
	PlayerHeading       float64           `json:"player_heading"`
	PlayerSkin          int32             `json:"player_skin"`
	InVehicleID         *uint64           `json:"in_vehicle_id"`
	InVehicleModel      *int32            `json:"in_vehicle_model"`
	Health              float32           `json:"health"`
	Money               int32             `json:"money"`
	Score               int32             `json:"score"`
	ElapsedSec          float64           `json:"elapsed_sec"`
	CurrentStageID      *string           `json:"current_stage_id"`
	ReachedStages       []string          `json:"reached_stages"`
	Completed           bool              `json:"completed"`
	FailedReason        *string           `json:"failed_reason"`
	ActiveCheckpoint    *ActiveCheckpoint `json:"active_checkpoint"`
	ActiveDialog        *ActiveDialog     `json:"active_dialog"`
	Objective           string            `json:"objective"`
	GameText            *string           `json:"game_text"`
	CameraOverride      *[2][3]float64    `json:"camera_override"`
	ChatLog             []ChatEntry       `json:"chat_log"`
	Events              []PlayEvent       `json:"events"`
	ReplayFrames        []ReplaySample    `json:"replay_frames"`
	Vars                map[string]string `json:"vars"`
	StageTimerRemaining *float64          `json:"stage_timer_remaining"`
	CollisionBlocks     int               `json:"collision_blocks"`
	ShownDialogs        []int32           `json:"shown_dialogs"`
}

type PlayInput struct {
	Action    string       `json:"action"` // move_vector | move_to | teleport | command | interact | enter_vehicle | exit_vehicle | dialog_respond | tick
	DX        float64      `json:"dx,omitempty"`
	DY        float64      `json:"dy,omitempty"`
	Sprint    bool         `json:"sprint,omitempty"`
	DT        float64      `json:"dt,omitempty"`
	Target    *math3d.Vec3 `json:"target,omitempty"`
	Speed     *float64     `json:"speed,omitempty"`
	MaxSec    float64      `json:"max_sec,omitempty"`
	Position  *math3d.Vec3 `json:"position,omitempty"`
	Heading   *float64     `json:"heading,omitempty"`
	Text      string       `json:"text,omitempty"`
	EntityKey *string      `json:"entity_key,omitempty"`
	Button    *uint8       `json:"button,omitempty"`
	ListItem  int32        `json:"listitem,omitempty"`
	InputText string       `json:"input_text,omitempty"`
}

type PlaytestAssertion struct {
	Kind      string `json:"kind"` // stage_reached | current_stage | mission_completed | mission_failed | chat_contains | money_at_least | score_at_least | dialog_shown | in_vehicle | max_collision_blocks
	StageID   string `json:"stage_id,omitempty"`
	Substring string `json:"substring,omitempty"`
	Amount    int32  `json:"amount,omitempty"`
	DialogID  int32  `json:"dialog_id,omitempty"`
	Max       int    `json:"max,omitempty"`
}

type AssertionResult struct {
	Assertion PlaytestAssertion `json:"assertion"`
	Passed    bool              `json:"passed"`
	Detail    string            `json:"detail"`
}

type PlaytestScript struct {
	AutoStartCommand *bool               `json:"auto_start_command,omitempty"`
	Steps            []PlayInput         `json:"steps"`
	Assertions       []PlaytestAssertion `json:"assertions"`
}

type PlaytestReport struct {
	Passed      bool              `json:"passed"`
	DurationSec float64           `json:"duration_sec"`
	Assertions  []AssertionResult `json:"assertions"`
	FinalState  PlaySession       `json:"final_state"`
}

// StartPlaySession initializes a grounded PlaySession for a mission/scene.
func StartPlaySession(spec *MissionSpec, doc *scene.MapDocument, game *gta.GameMount) *PlaySession {
	pos := math3d.Vec3{X: 2495, Y: -1670, Z: 13.34}
	heading := 0.0
	skin := int32(0)
	var mid *string
	if spec != nil {
		pos = spec.StartPosition
		heading = spec.StartHeading
		skin = spec.PlayerSkin
		mid = strPtr(spec.ID)
	} else if len(doc.Objects) > 0 {
		pos = doc.Objects[0].Position
	}
	if game != nil {
		if sz, ok := mapcheck.FindSupportSurfaceZ(pos.X, pos.Y, pos.Z-PlayerEyeGroundOffset, pos.Z, 0, mapcheck.ScopeAny, doc.Objects, doc.Removals, game); ok {
			pos.Z = sz + PlayerEyeGroundOffset
		}
	}
	s := &PlaySession{
		Active:        true,
		MissionID:     mid,
		PlayerPos:     pos,
		PlayerHeading: heading,
		PlayerSkin:    skin,
		Health:        100.0,
		ReachedStages: []string{},
		ChatLog:       []ChatEntry{},
		Events:        []PlayEvent{},
		ReplayFrames:  []ReplaySample{},
		Vars:          map[string]string{},
		ShownDialogs:  []int32{},
	}
	s.recordReplay()
	return s
}

func (s *PlaySession) pushChat(color, text string) {
	if color == "" {
		color = "0x33CCFFAA"
	}
	s.ChatLog = append(s.ChatLog, ChatEntry{TimeSec: s.ElapsedSec, Color: color, Text: text})
	if len(s.ChatLog) > 80 {
		s.ChatLog = s.ChatLog[1:]
	}
}

func (s *PlaySession) pushEvent(kind, detail string) {
	s.Events = append(s.Events, PlayEvent{TimeSec: s.ElapsedSec, Kind: kind, Detail: detail})
}

func (s *PlaySession) recordReplay() {
	s.ReplayFrames = append(s.ReplayFrames, ReplaySample{
		TimeSec: s.ElapsedSec, PlayerPos: s.PlayerPos, PlayerHeading: s.PlayerHeading,
		InVehicleID: s.InVehicleID, InVehicleModel: s.InVehicleModel,
		StageID: s.CurrentStageID, Objective: s.Objective, GameText: s.GameText, CameraOverride: s.CameraOverride,
	})
}

// FollowCamera returns the current camera [position, target] following the player or override.
func (s *PlaySession) FollowCamera() ([3]float64, [3]float64) {
	if s.CameraOverride != nil {
		return s.CameraOverride[0], s.CameraOverride[1]
	}
	rad := s.PlayerHeading * math.Pi / 180.0
	fwd := math3d.Vec3{X: -math.Sin(rad), Y: math.Cos(rad)}
	dist, height := 5.2, 2.1
	if s.InVehicleID != nil {
		dist, height = 8.5, 3.2
	}
	cam := s.PlayerPos.Sub(fwd.Scale(dist)).Add(math3d.Vec3{Z: height})
	tgt := s.PlayerPos.Add(fwd.Scale(2.5)).Add(math3d.Vec3{Z: 0.6})
	return cam.Array(), tgt.Array()
}

func findStage(spec *MissionSpec, id *string) *MissionStage {
	if spec == nil || id == nil {
		return nil
	}
	for i := range spec.Stages {
		if spec.Stages[i].ID == *id {
			return &spec.Stages[i]
		}
	}
	return nil
}

func (s *PlaySession) runActions(actions []MissionAction, spec *MissionSpec, doc *scene.MapDocument) {
	for _, act := range actions {
		switch act.Kind {
		case "send_message":
			s.pushChat(act.Color, act.Text)
		case "game_text":
			s.GameText = strPtr(act.Text)
		case "show_dialog":
			b1 := act.Button1
			if b1 == "" {
				b1 = "OK"
			}
			s.ActiveDialog = &ActiveDialog{
				DialogID: act.DialogID, Style: act.DialogStyleVal(),
				Title: act.Title, Body: act.Body, Button1: b1, Button2: act.Button2,
			}
			s.ShownDialogs = append(s.ShownDialogs, act.DialogID)
		case "set_checkpoint":
			if act.Position != nil {
				r := act.Radius
				if r <= 0 {
					r = 3.5
				}
				s.ActiveCheckpoint = &ActiveCheckpoint{Position: *act.Position, Radius: r}
			}
		case "disable_checkpoint":
			s.ActiveCheckpoint = nil
		case "play_actor_anim":
			for i := range doc.Objects {
				if doc.Objects[i].Extra["mission_key"] == act.EntityKey {
					doc.Objects[i].Extra["anim_lib"] = act.Library
					doc.Objects[i].Extra["anim_name"] = act.Name
				}
			}
		case "move_object":
			if act.Position != nil {
				for i := range doc.Objects {
					if doc.Objects[i].Extra["mission_key"] == act.EntityKey {
						rot := doc.Objects[i].Rotation
						if act.Rotation != nil {
							rot = *act.Rotation
						}
						_ = doc.UpdateTransform(doc.Objects[i].ID, *act.Position, rot)
					}
				}
			}
		case "give_reward":
			s.Money += act.Money
			s.Score += act.Score
			if act.Message != nil && *act.Message != "" {
				s.pushChat("0x33FF66FF", *act.Message)
			}
		case "set_camera":
			if act.Position != nil && act.Target != nil {
				ov := [2][3]float64{act.Position.Array(), act.Target.Array()}
				s.CameraOverride = &ov
			}
		case "restore_camera":
			s.CameraOverride = nil
		case "complete_mission":
			s.Completed = true
			s.CurrentStageID = nil
			s.ActiveCheckpoint = nil
			s.StageTimerRemaining = nil
			s.GameText = strPtr("~g~MISSION PASSED!")
			sum := "Mission Passed"
			if act.Summary != nil && *act.Summary != "" {
				sum = *act.Summary
			}
			s.pushChat("0x33FF66FF", "[Mission] "+sum)
		case "fail_mission":
			s.FailedReason = strPtr(act.Reason)
			s.CurrentStageID = nil
			s.ActiveCheckpoint = nil
			s.StageTimerRemaining = nil
			s.GameText = strPtr("~r~MISSION FAILED!")
			s.pushChat("0xFF4444FF", "[Mission] Failed: "+act.Reason)
		}
	}
}

func (s *PlaySession) enterStage(stageID string, spec *MissionSpec, doc *scene.MapDocument) {
	st := findStage(spec, &stageID)
	if st == nil {
		return
	}
	s.CurrentStageID = strPtr(st.ID)
	if !slices.Contains(s.ReachedStages, st.ID) {
		s.ReachedStages = append(s.ReachedStages, st.ID)
	}
	s.Objective = st.Objective
	s.StageTimerRemaining = nil
	s.pushChat("0xFFCC33FF", fmt.Sprintf("[Mission] %s: %s", st.Title, st.Objective))
	s.pushEvent("stage_enter", st.ID)

	switch st.Trigger.Kind {
	case "enter_checkpoint":
		if st.Trigger.Position != nil {
			r := max(st.Trigger.Radius, float32(1.5))
			s.ActiveCheckpoint = &ActiveCheckpoint{Position: *st.Trigger.Position, Radius: r, Race: st.Trigger.Race}
		}
	case "timer":
		rem := math.Max(float64(st.Trigger.Seconds), 0.05)
		s.StageTimerRemaining = &rem
	case "interact_actor":
		if st.Trigger.Prompt != "" {
			s.GameText = strPtr(st.Trigger.Prompt)
		}
	}
	s.runActions(st.OnEnter, spec, doc)
}

func (s *PlaySession) completeStage(spec *MissionSpec, doc *scene.MapDocument, nextOverride *string) {
	st := findStage(spec, s.CurrentStageID)
	if st == nil {
		return
	}
	s.pushEvent("stage_complete", st.ID)
	if st.Trigger.Kind == "enter_checkpoint" {
		s.ActiveCheckpoint = nil
	}
	s.StageTimerRemaining = nil
	s.runActions(st.OnComplete, spec, doc)
	if s.FailedReason != nil || s.Completed {
		return
	}
	next := st.NextStage
	if nextOverride != nil {
		next = nextOverride
	}
	if next != nil && *next != "" {
		s.enterStage(*next, spec, doc)
	} else {
		s.Completed = true
		s.CurrentStageID = nil
		s.GameText = strPtr("~g~MISSION PASSED!")
		s.pushChat("0x33FF66FF", fmt.Sprintf("[Mission] Completed: %s!", spec.Title))
	}
}

func (s *PlaySession) syncDrivenVehicle(doc *scene.MapDocument) {
	if s.InVehicleID == nil {
		return
	}
	if v, ok := doc.GetObject(*s.InVehicleID); ok {
		pos := s.PlayerPos
		pos.Z -= 0.25
		_ = doc.UpdateTransform(v.ID, pos, math3d.RotationDegrees{Z: s.PlayerHeading})
	}
}

func (s *PlaySession) tryStepTo(nx, ny float64, doc *scene.MapDocument, game *gta.GameMount) bool {
	targetZ := s.PlayerPos.Z
	if game != nil {
		if sz, ok := mapcheck.FindSupportSurfaceZ(nx, ny, s.PlayerPos.Z-PlayerEyeGroundOffset, s.PlayerPos.Z, 0, mapcheck.ScopeAny, doc.Objects, doc.Removals, game); ok {
			candZ := sz + PlayerEyeGroundOffset
			if candZ-s.PlayerPos.Z > MaxStepUpM {
				s.CollisionBlocks++
				return false
			}
			targetZ = candZ
		}
	}
	s.PlayerPos = math3d.Vec3{X: nx, Y: ny, Z: targetZ}
	s.syncDrivenVehicle(doc)
	return true
}

func (s *PlaySession) checkProximityTriggers(spec *MissionSpec, doc *scene.MapDocument) {
	st := findStage(spec, s.CurrentStageID)
	if st == nil {
		return
	}
	switch st.Trigger.Kind {
	case "enter_checkpoint":
		if st.Trigger.Position != nil && s.PlayerPos.Dist2D(*st.Trigger.Position) <= math.Max(float64(st.Trigger.Radius), 1.5) {
			s.completeStage(spec, doc, nil)
		}
	case "pickup":
		var pos math3d.Vec3
		ok := false
		if st.Trigger.EntityKey != nil && *st.Trigger.EntityKey != "" {
			pos, ok = ResolveEntityPosition(*st.Trigger.EntityKey, spec, doc)
		} else if st.Trigger.Position != nil {
			pos, ok = *st.Trigger.Position, true
		}
		if ok && s.PlayerPos.Dist2D(pos) <= math.Max(float64(st.Trigger.Radius), 1.5) {
			s.completeStage(spec, doc, nil)
		}
	}
}

func (s *PlaySession) advanceTimer(dt float64, spec *MissionSpec, doc *scene.MapDocument) {
	s.ElapsedSec += dt
	if s.StageTimerRemaining != nil {
		rem := *s.StageTimerRemaining - dt
		s.StageTimerRemaining = &rem
		if rem <= 0 {
			s.completeStage(spec, doc, nil)
		}
	}
}

func (s *PlaySession) enterVehicle(entityKey *string, spec *MissionSpec, doc *scene.MapDocument) {
	var best *scene.PlacedObject
	bestDist := math.Inf(1)
	for i := range doc.Objects {
		o := &doc.Objects[i]
		if o.Kind != scene.KindVehicle {
			continue
		}
		if entityKey != nil && *entityKey != "" {
			if o.Extra["mission_key"] == *entityKey {
				best = o
				break
			}
			continue
		}
		d := s.PlayerPos.Dist2D(o.Position)
		if d <= 6.0 && d < bestDist {
			best, bestDist = o, d
		}
	}
	if best == nil {
		return
	}
	id := best.ID
	mod := best.ModelID
	s.InVehicleID = &id
	s.InVehicleModel = &mod
	s.PlayerPos = best.Position.Add(math3d.Vec3{Z: 0.25})
	s.PlayerHeading = best.Rotation.Z
	s.pushEvent("enter_vehicle", strconv.FormatUint(id, 10))
	if st := findStage(spec, s.CurrentStageID); st != nil && st.Trigger.Kind == "enter_vehicle" {
		matchKey := st.Trigger.EntityKey == nil || *st.Trigger.EntityKey == "" || best.Extra["mission_key"] == *st.Trigger.EntityKey
		matchModel := st.Trigger.ModelID == nil || *st.Trigger.ModelID == best.ModelID
		if matchKey && matchModel {
			s.completeStage(spec, doc, nil)
		}
	}
}

// Step applies a single PlayInput to the PlaySession.
func (s *PlaySession) Step(in PlayInput, spec *MissionSpec, doc *scene.MapDocument, game *gta.GameMount) {
	switch in.Action {
	case "move_vector":
		dt := math3d.Clamp(in.DT, 0.005, 0.5)
		if in.DT == 0 {
			dt = 0.05
		}
		mag := math.Hypot(in.DX, in.DY)
		if mag > 1e-6 {
			nx, ny := in.DX/mag, in.DY/mag
			h := math.Mod(math.Atan2(-nx, ny)*180.0/math.Pi, 360.0)
			if h < 0 {
				h += 360.0
			}
			s.PlayerHeading = h
			speed := WalkSpeedMPS
			if s.InVehicleID != nil {
				speed = VehicleSpeedMPS
			} else if in.Sprint {
				speed = SprintSpeedMPS
			}
			s.tryStepTo(s.PlayerPos.X+nx*speed*dt, s.PlayerPos.Y+ny*speed*dt, doc, game)
		}
		s.advanceTimer(dt, spec, doc)
		s.checkProximityTriggers(spec, doc)
		s.recordReplay()

	case "move_to":
		if in.Target == nil {
			return
		}
		maxSec := in.MaxSec
		if maxSec <= 0 {
			maxSec = 30.0
		}
		speed := SprintSpeedMPS
		if s.InVehicleID != nil {
			speed = VehicleSpeedMPS
		}
		if in.Speed != nil && *in.Speed > 0 {
			speed = *in.Speed
		}
		const dt = 0.1
		for elapsed := 0.0; elapsed < maxSec; elapsed += dt {
			dist := s.PlayerPos.Dist2D(*in.Target)
			if dist <= 0.6 {
				s.tryStepTo(in.Target.X, in.Target.Y, doc, game)
				s.advanceTimer(dt, spec, doc)
				s.checkProximityTriggers(spec, doc)
				s.recordReplay()
				break
			}
			dx, dy := (in.Target.X-s.PlayerPos.X)/dist, (in.Target.Y-s.PlayerPos.Y)/dist
			h := math.Mod(math.Atan2(-dx, dy)*180.0/math.Pi, 360.0)
			if h < 0 {
				h += 360.0
			}
			s.PlayerHeading = h
			step := math.Min(speed*dt, dist)
			moved := s.tryStepTo(s.PlayerPos.X+dx*step, s.PlayerPos.Y+dy*step, doc, game)
			s.advanceTimer(dt, spec, doc)
			s.checkProximityTriggers(spec, doc)
			s.recordReplay()
			if !moved {
				break
			}
		}

	case "teleport":
		if in.Position != nil {
			s.PlayerPos = *in.Position
		}
		if in.Heading != nil {
			s.PlayerHeading = *in.Heading
		}
		s.syncDrivenVehicle(doc)
		s.checkProximityTriggers(spec, doc)
		s.recordReplay()

	case "command":
		cmd := strings.TrimSpace(in.Text)
		if strings.EqualFold(cmd, "/stopmission") {
			s.CurrentStageID = nil
			s.ActiveCheckpoint = nil
			s.StageTimerRemaining = nil
			s.pushChat("0xFF8844FF", "[Mission] Stopped.")
			s.recordReplay()
			return
		}
		if spec != nil && strings.EqualFold(cmd, spec.NormalizedCommand()) {
			s.Completed = false
			s.FailedReason = nil
			s.ReachedStages = []string{}
			s.ActiveCheckpoint = nil
			s.ActiveDialog = nil
			s.PlayerPos = spec.StartPosition
			s.PlayerHeading = spec.StartHeading
			if game != nil {
				if sz, ok := mapcheck.FindSupportSurfaceZ(s.PlayerPos.X, s.PlayerPos.Y, s.PlayerPos.Z-PlayerEyeGroundOffset, s.PlayerPos.Z, 0, mapcheck.ScopeAny, doc.Objects, doc.Removals, game); ok {
					s.PlayerPos.Z = sz + PlayerEyeGroundOffset
				}
			}
			if len(spec.Stages) > 0 {
				s.enterStage(spec.Stages[0].ID, spec, doc)
			}
			s.recordReplay()
			return
		}
		if st := findStage(spec, s.CurrentStageID); st != nil && st.Trigger.Kind == "command" {
			want := strings.TrimPrefix(strings.TrimSpace(st.Trigger.Command), "/")
			got := strings.TrimPrefix(cmd, "/")
			if strings.EqualFold(want, got) {
				s.completeStage(spec, doc, nil)
			}
		}
		s.recordReplay()

	case "interact":
		if st := findStage(spec, s.CurrentStageID); st != nil && st.Trigger.Kind == "interact_actor" && st.Trigger.EntityKey != nil {
			if pos, ok := ResolveEntityPosition(*st.Trigger.EntityKey, spec, doc); ok && s.PlayerPos.Dist2D(pos) <= float64(st.Trigger.Radius)+0.5 {
				s.completeStage(spec, doc, nil)
				s.recordReplay()
				return
			}
		}
		if s.InVehicleID != nil {
			s.InVehicleID = nil
			s.InVehicleModel = nil
			s.PlayerPos.X += 2.0
		} else {
			s.enterVehicle(nil, spec, doc)
		}
		s.recordReplay()

	case "enter_vehicle":
		s.enterVehicle(in.EntityKey, spec, doc)
		s.recordReplay()

	case "exit_vehicle":
		s.InVehicleID = nil
		s.InVehicleModel = nil
		s.PlayerPos.X += 2.0
		s.recordReplay()

	case "dialog_respond":
		dlg := s.ActiveDialog
		s.ActiveDialog = nil
		btn := uint8(1)
		if in.Button != nil {
			btn = *in.Button
		}
		if dlg != nil {
			if st := findStage(spec, s.CurrentStageID); st != nil && st.Trigger.Kind == "dialog_choice" && st.Trigger.DialogID == dlg.DialogID {
				if btn == 0 {
					if target, ok := st.Branches["cancel"]; ok {
						s.completeStage(spec, doc, &target)
						s.recordReplay()
						return
					}
				} else if target, ok := st.Branches[strconv.Itoa(int(in.ListItem))]; ok {
					s.completeStage(spec, doc, &target)
					s.recordReplay()
					return
				}
				if btn == st.Trigger.ExpectedBtn() && (st.Trigger.ListItem == nil || *st.Trigger.ListItem == in.ListItem) {
					s.completeStage(spec, doc, nil)
				}
			}
		}
		s.recordReplay()

	case "tick":
		dt := in.DT
		if dt == 0 {
			dt = 0.5
		}
		dt = math3d.Clamp(dt, 0.01, 60.0)
		s.advanceTimer(dt, spec, doc)
		s.checkProximityTriggers(spec, doc)
		s.recordReplay()
	}
}

func evaluateAssertion(a PlaytestAssertion, s *PlaySession) AssertionResult {
	switch a.Kind {
	case "stage_reached":
		ok := slices.Contains(s.ReachedStages, a.StageID)
		return AssertionResult{Assertion: a, Passed: ok, Detail: fmt.Sprintf("reached=%v", s.ReachedStages)}
	case "current_stage":
		cur := ""
		if s.CurrentStageID != nil {
			cur = *s.CurrentStageID
		}
		return AssertionResult{Assertion: a, Passed: cur == a.StageID, Detail: fmt.Sprintf("current=%q", cur)}
	case "mission_completed":
		return AssertionResult{Assertion: a, Passed: s.Completed, Detail: fmt.Sprintf("completed=%v", s.Completed)}
	case "mission_failed":
		return AssertionResult{Assertion: a, Passed: s.FailedReason != nil, Detail: fmt.Sprintf("failed=%v", s.FailedReason != nil)}
	case "chat_contains":
		needle := strings.ToLower(a.Substring)
		found := false
		for _, c := range s.ChatLog {
			if strings.Contains(strings.ToLower(c.Text), needle) {
				found = true
				break
			}
		}
		return AssertionResult{Assertion: a, Passed: found, Detail: fmt.Sprintf("chat_entries=%d", len(s.ChatLog))}
	case "money_at_least":
		return AssertionResult{Assertion: a, Passed: s.Money >= a.Amount, Detail: fmt.Sprintf("money=%d", s.Money)}
	case "score_at_least":
		return AssertionResult{Assertion: a, Passed: s.Score >= a.Amount, Detail: fmt.Sprintf("score=%d", s.Score)}
	case "dialog_shown":
		ok := slices.Contains(s.ShownDialogs, a.DialogID)
		return AssertionResult{Assertion: a, Passed: ok, Detail: fmt.Sprintf("dialogs=%v", s.ShownDialogs)}
	case "in_vehicle":
		return AssertionResult{Assertion: a, Passed: s.InVehicleID != nil, Detail: fmt.Sprintf("in_vehicle=%v", s.InVehicleID != nil)}
	case "max_collision_blocks":
		return AssertionResult{Assertion: a, Passed: s.CollisionBlocks <= a.Max, Detail: fmt.Sprintf("collision_blocks=%d", s.CollisionBlocks)}
	default:
		return AssertionResult{Assertion: a, Passed: false, Detail: "unknown assertion kind"}
	}
}

// RunPlaytestScript autonomously executes a scripted walkthrough and evaluates all assertions.
func RunPlaytestScript(spec *MissionSpec, doc *scene.MapDocument, game *gta.GameMount, script PlaytestScript) PlaytestReport {
	simDoc := doc.Clone()
	sess := StartPlaySession(spec, simDoc, game)
	autoStart := script.AutoStartCommand == nil || *script.AutoStartCommand
	if autoStart && spec != nil {
		sess.Step(PlayInput{Action: "command", Text: spec.NormalizedCommand()}, spec, simDoc, game)
	}
	for _, st := range script.Steps {
		sess.Step(st, spec, simDoc, game)
	}
	results := make([]AssertionResult, 0, len(script.Assertions))
	allPass := true
	for _, a := range script.Assertions {
		r := evaluateAssertion(a, sess)
		if !r.Passed {
			allPass = false
		}
		results = append(results, r)
	}
	return PlaytestReport{
		Passed:      allPass,
		DurationSec: sess.ElapsedSec,
		Assertions:  results,
		FinalState:  *sess,
	}
}
