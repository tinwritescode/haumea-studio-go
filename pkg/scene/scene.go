package scene

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
)

const (
	MaxUndoSteps     = 128
	MaxMaterialSlots = 16
)

var (
	ErrObjectNotFound      = errors.New("object not found")
	ErrRemovalNotFound     = errors.New("world removal not found")
	ErrInvalidMaterialSlot = errors.New("material slot out of range (0..15)")
	ErrNoActiveSession     = errors.New("no active edit session for agent")
)

// PawnFormat controls whether Pawn code uses native SA-MP or streamer plugin calls.
type PawnFormat string

const (
	PawnFormatNative   PawnFormat = "native"
	PawnFormatStreamer PawnFormat = "streamer"
)

// ElementKind enumerates all map element types supported by Haumea Studio.
type ElementKind string

const (
	KindObject     ElementKind = "object"
	KindVehicle    ElementKind = "vehicle"
	KindPickup     ElementKind = "pickup"
	KindLabel      ElementKind = "label"
	KindActor      ElementKind = "actor"
	KindClass      ElementKind = "class"
	KindGangzone   ElementKind = "gangzone"
	KindMapicon    ElementKind = "mapicon"
	KindNpc        ElementKind = "npc"
	KindPathpoint  ElementKind = "pathpoint"
	KindSound      ElementKind = "sound"
	KindCheckpoint ElementKind = "checkpoint"
	KindArea       ElementKind = "area"
)

// ParseElementKind parses a case-insensitive element kind string.
func ParseElementKind(s string) (ElementKind, bool) {
	switch ElementKind(strings.ToLower(strings.TrimSpace(s))) {
	case KindObject:
		return KindObject, true
	case KindVehicle:
		return KindVehicle, true
	case KindPickup:
		return KindPickup, true
	case KindLabel:
		return KindLabel, true
	case KindActor:
		return KindActor, true
	case KindClass:
		return KindClass, true
	case KindGangzone:
		return KindGangzone, true
	case KindMapicon:
		return KindMapicon, true
	case KindNpc:
		return KindNpc, true
	case KindPathpoint:
		return KindPathpoint, true
	case KindSound:
		return KindSound, true
	case KindCheckpoint:
		return KindCheckpoint, true
	case KindArea:
		return KindArea, true
	default:
		return "", false
	}
}

// MaterialOverride represents either a Texture or Text material override on an object slot.
type MaterialOverride struct {
	Kind string `json:"kind"` // "texture" or "text"
	Slot uint8  `json:"slot"`

	// Texture override fields
	SourceModel int32  `json:"source_model,omitempty"`
	TxdName     string `json:"txd_name,omitempty"`
	TextureName string `json:"texture_name,omitempty"`
	ColorARGB   uint32 `json:"color_argb,omitempty"`

	// Text override fields
	Text          string `json:"text,omitempty"`
	MaterialSize  uint8  `json:"material_size,omitempty"`
	FontFace      string `json:"font_face,omitempty"`
	FontSize      uint8  `json:"font_size,omitempty"`
	Bold          bool   `json:"bold,omitempty"`
	FontColorARGB uint32 `json:"font_color_argb,omitempty"`
	BackColorARGB uint32 `json:"back_color_argb,omitempty"`
	Alignment     uint8  `json:"alignment,omitempty"`
}

// MarshalJSON preserves exact Rust serde tagged enum JSON fields (including zero values).
func (m MaterialOverride) MarshalJSON() ([]byte, error) {
	if m.Kind == "text" {
		return json.Marshal(struct {
			Kind          string `json:"kind"`
			Slot          uint8  `json:"slot"`
			Text          string `json:"text"`
			MaterialSize  uint8  `json:"material_size"`
			FontFace      string `json:"font_face"`
			FontSize      uint8  `json:"font_size"`
			Bold          bool   `json:"bold"`
			FontColorARGB uint32 `json:"font_color_argb"`
			BackColorARGB uint32 `json:"back_color_argb"`
			Alignment     uint8  `json:"alignment"`
		}{
			Kind: "text", Slot: m.Slot, Text: m.Text, MaterialSize: m.MaterialSize,
			FontFace: m.FontFace, FontSize: m.FontSize, Bold: m.Bold,
			FontColorARGB: m.FontColorARGB, BackColorARGB: m.BackColorARGB, Alignment: m.Alignment,
		})
	}
	return json.Marshal(struct {
		Kind        string `json:"kind"`
		Slot        uint8  `json:"slot"`
		SourceModel int32  `json:"source_model"`
		TxdName     string `json:"txd_name"`
		TextureName string `json:"texture_name"`
		ColorARGB   uint32 `json:"color_argb"`
	}{
		Kind: "texture", Slot: m.Slot, SourceModel: m.SourceModel,
		TxdName: m.TxdName, TextureName: m.TextureName, ColorARGB: m.ColorARGB,
	})
}

// PlacedObject represents any placed map element in a MapDocument.
type PlacedObject struct {
	ID             uint64                 `json:"id"`
	Kind           ElementKind            `json:"kind"`
	ModelID        int32                  `json:"model_id"`
	Position       math3d.Vec3            `json:"position"`
	Rotation       math3d.RotationDegrees `json:"rotation"`
	SourceDegrees  *[3]float64            `json:"source_degrees"`
	DrawDistance   float32                `json:"draw_distance"`
	StreamDistance float32                `json:"stream_distance"`
	WorldID        int32                  `json:"world_id"`
	InteriorID     int32                  `json:"interior_id"`
	Label          *string                `json:"label"`
	Group          *string                `json:"group"`
	Materials      []MaterialOverride     `json:"materials"`
	Extra          map[string]string      `json:"extra"`
}

func (o PlacedObject) Clone() PlacedObject {
	c := o
	if o.SourceDegrees != nil {
		sd := *o.SourceDegrees
		c.SourceDegrees = &sd
	}
	if o.Label != nil {
		s := *o.Label
		c.Label = &s
	}
	if o.Group != nil {
		s := *o.Group
		c.Group = &s
	}
	c.Materials = slices.Clone(o.Materials)
	if c.Materials == nil {
		c.Materials = []MaterialOverride{}
	}
	c.Extra = maps.Clone(o.Extra)
	if c.Extra == nil {
		c.Extra = map[string]string{}
	}
	return c
}

// RemovedBuilding represents a RemoveBuildingForPlayer world suppression sphere.
type RemovedBuilding struct {
	ID       uint64      `json:"id"`
	ModelID  int32       `json:"model_id"`
	Position math3d.Vec3 `json:"position"`
	Radius   float32     `json:"radius"`
}

// TextDrawItem stores an editor textdraw entry.
type TextDrawItem struct {
	Name      string  `json:"name"`
	Text      string  `json:"text"`
	X         float32 `json:"x"`
	Y         float32 `json:"y"`
	Player    bool    `json:"player"`
	Alignment uint8   `json:"alignment"`
	Color     uint32  `json:"color"`
}

// SceneSnapshot is the JSON snapshot sent to the desktop UI.
type SceneSnapshot struct {
	MapName  string            `json:"map_name"`
	Path     *string           `json:"path"`
	Format   PawnFormat        `json:"format"`
	Objects  []PlacedObject    `json:"objects"`
	Removals []RemovedBuilding `json:"removals"`
	CanUndo  bool              `json:"can_undo"`
	CanRedo  bool              `json:"can_redo"`
	Dirty    bool              `json:"dirty"`
}

type undoKind string

const (
	undoAddObject      undoKind = "add"
	undoDeleteObject   undoKind = "delete"
	undoTransform      undoKind = "transform"
	undoMaterial       undoKind = "material"
	undoProperties     undoKind = "properties"
	undoAddRemoval     undoKind = "remove_building"
	undoDeleteRemoval  undoKind = "restore_building"
)

type undoEntry struct {
	kind           undoKind
	index          int
	object         PlacedObject
	beforeObject   PlacedObject
	removal        RemovedBuilding
}

type scratchSession struct {
	sessionID      string
	objects        []PlacedObject
	removals       []RemovedBuilding
	snapshotNextID uint64
	dirty          bool
}

// MapDocument holds the full editable map state, undo/redo history, and IPC scratch sessions.
type MapDocument struct {
	MapName      string
	Path         *string
	Format       PawnFormat
	TextEncoding string
	Objects      []PlacedObject
	Removals     []RemovedBuilding
	TextDraws    []TextDrawItem
	NextID       uint64
	Dirty        bool

	undoStack []undoEntry
	redoStack []undoEntry
	sessions  map[string]scratchSession
}

// NewMapDocument creates a clean map document with 1-based ID allocation.
func NewMapDocument(mapName string, format PawnFormat) *MapDocument {
	if format == "" {
		format = PawnFormatStreamer
	}
	return &MapDocument{
		MapName:      mapName,
		Format:       format,
		TextEncoding: "windows-1252",
		Objects:      []PlacedObject{},
		Removals:     []RemovedBuilding{},
		TextDraws:    []TextDrawItem{},
		NextID:       1,
		sessions:     map[string]scratchSession{},
	}
}

// Clone produces an independent deep copy of the document's live data (without undo/sessions).
func (d *MapDocument) Clone() *MapDocument {
	c := NewMapDocument(d.MapName, d.Format)
	c.TextEncoding = d.TextEncoding
	c.NextID = d.NextID
	c.Dirty = d.Dirty
	if d.Path != nil {
		p := *d.Path
		c.Path = &p
	}
	c.Objects = cloneObjects(d.Objects)
	c.Removals = slices.Clone(d.Removals)
	c.TextDraws = slices.Clone(d.TextDraws)
	return c
}

func cloneObjects(src []PlacedObject) []PlacedObject {
	out := make([]PlacedObject, len(src))
	for i, o := range src {
		out[i] = o.Clone()
	}
	return out
}

func (d *MapDocument) AllocID() uint64 {
	id := d.NextID
	d.NextID++
	return id
}

func (d *MapDocument) SetFormat(f PawnFormat) {
	if d.Format != f {
		d.Format = f
		d.Dirty = true
	}
}

func (d *MapDocument) MarkClean() { d.Dirty = false }

func (d *MapDocument) CanUndo() bool { return len(d.undoStack) > 0 }
func (d *MapDocument) CanRedo() bool { return len(d.redoStack) > 0 }

func (d *MapDocument) HistorySummary() []string {
	out := make([]string, len(d.undoStack))
	for i, e := range d.undoStack {
		out[i] = string(e.kind)
	}
	return out
}

func (d *MapDocument) Snapshot() SceneSnapshot {
	return SceneSnapshot{
		MapName:  d.MapName,
		Path:     d.Path,
		Format:   d.Format,
		Objects:  cloneObjects(d.Objects),
		Removals: slices.Clone(d.Removals),
		CanUndo:  d.CanUndo(),
		CanRedo:  d.CanRedo(),
		Dirty:    d.Dirty,
	}
}

func (d *MapDocument) findObjectIndex(id uint64) int {
	for i := range d.Objects {
		if d.Objects[i].ID == id {
			return i
		}
	}
	return -1
}

func (d *MapDocument) GetObject(id uint64) (*PlacedObject, bool) {
	idx := d.findObjectIndex(id)
	if idx < 0 {
		return nil, false
	}
	return &d.Objects[idx], true
}

func (d *MapDocument) pushUndo(e undoEntry) {
	d.undoStack = append(d.undoStack, e)
	if len(d.undoStack) > MaxUndoSteps {
		d.undoStack = d.undoStack[1:]
	}
	d.redoStack = nil
	d.Dirty = true
}

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

// AddElement appends a new placed element, consuming well-known metadata keys from extra.
func (d *MapDocument) AddElement(kind ElementKind, modelID int32, pos math3d.Vec3, rot math3d.RotationDegrees, extra map[string]string) PlacedObject {
	ext := maps.Clone(extra)
	if ext == nil {
		ext = map[string]string{}
	}
	obj := PlacedObject{
		ID:             d.AllocID(),
		Kind:           kind,
		ModelID:        modelID,
		Position:       pos,
		Rotation:       rot,
		DrawDistance:   300.0,
		StreamDistance: 300.0,
		WorldID:        -1,
		InteriorID:     -1,
		Materials:      []MaterialOverride{},
		Extra:          ext,
	}
	if v, ok := ext["name"]; ok {
		obj.Label = strPtrOrNil(v)
		delete(ext, "name")
	}
	if v, ok := ext["group"]; ok {
		obj.Group = strPtrOrNil(v)
		delete(ext, "group")
	}
	if v, ok := ext["world"]; ok {
		if n, err := strconv.ParseInt(v, 10, 32); err == nil {
			obj.WorldID = int32(n)
		}
		delete(ext, "world")
	}
	if v, ok := ext["interior"]; ok {
		if n, err := strconv.ParseInt(v, 10, 32); err == nil {
			obj.InteriorID = int32(n)
		}
		delete(ext, "interior")
	}
	if v, ok := ext["draw_distance"]; ok {
		if f, err := strconv.ParseFloat(v, 32); err == nil {
			obj.DrawDistance = float32(f)
		}
		delete(ext, "draw_distance")
	}
	if v, ok := ext["stream_distance"]; ok {
		if f, err := strconv.ParseFloat(v, 32); err == nil {
			obj.StreamDistance = float32(f)
		}
		delete(ext, "stream_distance")
	}
	d.Objects = append(d.Objects, obj)
	d.pushUndo(undoEntry{kind: undoAddObject, object: obj.Clone()})
	return obj.Clone()
}

// AddObject adds a standard object element.
func (d *MapDocument) AddObject(modelID int32, pos math3d.Vec3, rot math3d.RotationDegrees) PlacedObject {
	return d.AddElement(KindObject, modelID, pos, rot, nil)
}

// AddClonedObject clones a template object at +offset with a new ID and undo entry.
func (d *MapDocument) AddClonedObject(template PlacedObject, offset math3d.Vec3) PlacedObject {
	obj := template.Clone()
	obj.ID = d.AllocID()
	obj.Position = obj.Position.Add(offset)
	d.Objects = append(d.Objects, obj)
	d.pushUndo(undoEntry{kind: undoAddObject, object: obj.Clone()})
	return obj.Clone()
}

// DuplicateObject duplicates an existing object by ID shifted by offset.
func (d *MapDocument) DuplicateObject(id uint64, offset math3d.Vec3) (PlacedObject, error) {
	idx := d.findObjectIndex(id)
	if idx < 0 {
		return PlacedObject{}, ErrObjectNotFound
	}
	return d.AddClonedObject(d.Objects[idx], offset), nil
}

// InsertImportedObject adds an imported object without pushing undo or setting Dirty.
func (d *MapDocument) InsertImportedObject(obj PlacedObject) uint64 {
	c := obj.Clone()
	c.ID = d.AllocID()
	d.Objects = append(d.Objects, c)
	return c.ID
}

// InsertImportedRemoval adds an imported world removal without pushing undo or setting Dirty.
func (d *MapDocument) InsertImportedRemoval(modelID int32, pos math3d.Vec3, radius float32) uint64 {
	r := RemovedBuilding{ID: d.AllocID(), ModelID: modelID, Position: pos, Radius: radius}
	d.Removals = append(d.Removals, r)
	return r.ID
}

// AddRemoval adds a world removal with undo tracking.
func (d *MapDocument) AddRemoval(modelID int32, pos math3d.Vec3, radius float32) RemovedBuilding {
	r := RemovedBuilding{ID: d.AllocID(), ModelID: modelID, Position: pos, Radius: radius}
	d.Removals = append(d.Removals, r)
	d.pushUndo(undoEntry{kind: undoAddRemoval, removal: r})
	return r
}

// RemoveRemoval deletes a world removal by ID with undo tracking.
func (d *MapDocument) RemoveRemoval(id uint64) error {
	for i, r := range d.Removals {
		if r.ID == id {
			d.Removals = slices.Delete(d.Removals, i, i+1)
			d.pushUndo(undoEntry{kind: undoDeleteRemoval, index: i, removal: r})
			return nil
		}
	}
	return ErrRemovalNotFound
}

// UpdateTransform updates position and rotation, preserving SourceDegrees when rotation is unchanged.
func (d *MapDocument) UpdateTransform(id uint64, pos math3d.Vec3, rot math3d.RotationDegrees) error {
	idx := d.findObjectIndex(id)
	if idx < 0 {
		return ErrObjectNotFound
	}
	before := d.Objects[idx].Clone()
	d.Objects[idx].Position = pos
	if rot != before.Rotation {
		d.Objects[idx].Rotation = rot
		d.Objects[idx].SourceDegrees = nil
	}
	d.pushUndo(undoEntry{kind: undoTransform, beforeObject: before, object: d.Objects[idx].Clone()})
	return nil
}

// UpdateProperties applies property edits to an existing placed element.
func (d *MapDocument) UpdateProperties(id uint64, props map[string]string) error {
	idx := d.findObjectIndex(id)
	if idx < 0 {
		return ErrObjectNotFound
	}
	before := d.Objects[idx].Clone()
	obj := &d.Objects[idx]
	for k, v := range props {
		switch k {
		case "model", "model_id", "skin":
			if n, err := strconv.ParseInt(v, 10, 32); err == nil {
				obj.ModelID = int32(n)
			}
		case "name":
			obj.Label = strPtrOrNil(v)
		case "group":
			obj.Group = strPtrOrNil(v)
		case "world":
			if n, err := strconv.ParseInt(v, 10, 32); err == nil {
				obj.WorldID = int32(n)
			}
		case "interior":
			if n, err := strconv.ParseInt(v, 10, 32); err == nil {
				obj.InteriorID = int32(n)
			}
		case "draw_distance":
			if f, err := strconv.ParseFloat(v, 32); err == nil {
				obj.DrawDistance = float32(f)
			}
		case "stream_distance":
			if f, err := strconv.ParseFloat(v, 32); err == nil {
				obj.StreamDistance = float32(f)
			}
		default:
			if v == "" {
				delete(obj.Extra, k)
			} else {
				obj.Extra[k] = v
			}
		}
	}
	d.pushUndo(undoEntry{kind: undoProperties, beforeObject: before, object: obj.Clone()})
	return nil
}

// SetMaterial replaces or inserts a material override on slot 0..15, keeping slots sorted ascending.
func (d *MapDocument) SetMaterial(id uint64, mat MaterialOverride) error {
	if mat.Slot >= MaxMaterialSlots {
		return ErrInvalidMaterialSlot
	}
	idx := d.findObjectIndex(id)
	if idx < 0 {
		return ErrObjectNotFound
	}
	before := d.Objects[idx].Clone()
	mats := slices.DeleteFunc(slices.Clone(d.Objects[idx].Materials), func(m MaterialOverride) bool {
		return m.Slot == mat.Slot
	})
	mats = append(mats, mat)
	sort.Slice(mats, func(i, j int) bool { return mats[i].Slot < mats[j].Slot })
	d.Objects[idx].Materials = mats
	d.pushUndo(undoEntry{kind: undoMaterial, beforeObject: before, object: d.Objects[idx].Clone()})
	return nil
}

// ClearMaterial clears slot (or all slots when slot < 0).
func (d *MapDocument) ClearMaterial(id uint64, slot int) error {
	idx := d.findObjectIndex(id)
	if idx < 0 {
		return ErrObjectNotFound
	}
	before := d.Objects[idx].Clone()
	if slot < 0 {
		d.Objects[idx].Materials = []MaterialOverride{}
	} else {
		d.Objects[idx].Materials = slices.DeleteFunc(slices.Clone(d.Objects[idx].Materials), func(m MaterialOverride) bool {
			return int(m.Slot) == slot
		})
	}
	d.pushUndo(undoEntry{kind: undoMaterial, beforeObject: before, object: d.Objects[idx].Clone()})
	return nil
}

// DeleteObject removes an object by ID with undo tracking.
func (d *MapDocument) DeleteObject(id uint64) error {
	idx := d.findObjectIndex(id)
	if idx < 0 {
		return ErrObjectNotFound
	}
	removed := d.Objects[idx].Clone()
	d.Objects = slices.Delete(d.Objects, idx, idx+1)
	d.pushUndo(undoEntry{kind: undoDeleteObject, index: idx, object: removed})
	return nil
}

// ClearAll clears all objects and removals without pushing undo and returns the old object count.
func (d *MapDocument) ClearAll() int {
	n := len(d.Objects)
	d.Objects = []PlacedObject{}
	d.Removals = []RemovedBuilding{}
	d.Dirty = true
	return n
}

func (d *MapDocument) applyEntry(e undoEntry, reverse bool) {
	switch e.kind {
	case undoAddObject:
		if reverse {
			if idx := d.findObjectIndex(e.object.ID); idx >= 0 {
				d.Objects = slices.Delete(d.Objects, idx, idx+1)
			}
		} else {
			d.Objects = append(d.Objects, e.object.Clone())
		}
	case undoDeleteObject:
		if reverse {
			idx := min(e.index, len(d.Objects))
			d.Objects = slices.Insert(d.Objects, idx, e.object.Clone())
		} else {
			if idx := d.findObjectIndex(e.object.ID); idx >= 0 {
				d.Objects = slices.Delete(d.Objects, idx, idx+1)
			}
		}
	case undoTransform, undoMaterial, undoProperties:
		target := e.object
		if reverse {
			target = e.beforeObject
		}
		if idx := d.findObjectIndex(target.ID); idx >= 0 {
			d.Objects[idx] = target.Clone()
		}
	case undoAddRemoval:
		if reverse {
			d.Removals = slices.DeleteFunc(d.Removals, func(r RemovedBuilding) bool { return r.ID == e.removal.ID })
		} else {
			d.Removals = append(d.Removals, e.removal)
		}
	case undoDeleteRemoval:
		if reverse {
			idx := min(e.index, len(d.Removals))
			d.Removals = slices.Insert(d.Removals, idx, e.removal)
		} else {
			d.Removals = slices.DeleteFunc(d.Removals, func(r RemovedBuilding) bool { return r.ID == e.removal.ID })
		}
	}
}

func (d *MapDocument) Undo() bool {
	if len(d.undoStack) == 0 {
		return false
	}
	e := d.undoStack[len(d.undoStack)-1]
	d.undoStack = d.undoStack[:len(d.undoStack)-1]
	d.applyEntry(e, true)
	d.redoStack = append(d.redoStack, e)
	d.Dirty = true
	return true
}

func (d *MapDocument) Redo() bool {
	if len(d.redoStack) == 0 {
		return false
	}
	e := d.redoStack[len(d.redoStack)-1]
	d.redoStack = d.redoStack[:len(d.redoStack)-1]
	d.applyEntry(e, false)
	d.undoStack = append(d.undoStack, e)
	d.Dirty = true
	return true
}

// BeginSession starts an exclusive scratch session for agent.
func (d *MapDocument) BeginSession(agent, sessionID string) (int, error) {
	if _, exists := d.sessions[agent]; exists {
		return 0, errors.New("an edit session is already active for this agent")
	}
	for other := range d.sessions {
		return 0, fmt.Errorf("another edit session is already active for agent '%s'", other)
	}
	d.sessions[agent] = scratchSession{
		sessionID:      sessionID,
		objects:        cloneObjects(d.Objects),
		removals:       slices.Clone(d.Removals),
		snapshotNextID: d.NextID,
		dirty:          d.Dirty,
	}
	return len(d.Objects), nil
}

func (d *MapDocument) HasSession(agent string) (string, bool) {
	s, ok := d.sessions[agent]
	return s.sessionID, ok
}

func (d *MapDocument) HasAnySession() bool { return len(d.sessions) > 0 }

func (d *MapDocument) CommitSession(agent string) (string, int, error) {
	s, ok := d.sessions[agent]
	if !ok {
		return "", 0, ErrNoActiveSession
	}
	delete(d.sessions, agent)
	return s.sessionID, len(d.Objects), nil
}

func (d *MapDocument) RollbackSession(agent string) (string, int, error) {
	s, ok := d.sessions[agent]
	if !ok {
		return "", 0, ErrNoActiveSession
	}
	delete(d.sessions, agent)
	d.Objects = cloneObjects(s.objects)
	d.Removals = slices.Clone(s.removals)
	d.Dirty = s.dirty
	if s.snapshotNextID > d.NextID {
		d.NextID = s.snapshotNextID
	}
	d.undoStack = nil
	d.redoStack = nil
	return s.sessionID, len(d.Objects), nil
}
