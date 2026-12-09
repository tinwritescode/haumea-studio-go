package mapcheck

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

const (
	SAMPWorldBound     = 20000.0
	MaxNativeObjects   = 1000
	MaxVehicles        = 2000
	MaxPickups         = 4096
	MaxGangzones       = 1024
	MaxMapicons        = 100
	FloatingThresholdM = 0.22
	BuriedThresholdM   = -0.35
)

type CheckSeverity string

const (
	SeverityError   CheckSeverity = "error"
	SeverityWarning CheckSeverity = "warning"
	SeverityNote    CheckSeverity = "note"
)

type MapCheckItem struct {
	Severity    CheckSeverity `json:"severity"`
	Category    string        `json:"category"`
	Text        string        `json:"text"`
	InstanceIDs []uint64      `json:"instance_ids"`
}

type MapCheckReport struct {
	Format   scene.PawnFormat `json:"format"`
	Errors   int              `json:"errors"`
	Warnings int              `json:"warnings"`
	Items    []MapCheckItem   `json:"items"`
}

type GroundStatus string

const (
	GroundGrounded      GroundStatus = "grounded"
	GroundFloating      GroundStatus = "floating"
	GroundBuried        GroundStatus = "buried"
	GroundNoGroundBelow GroundStatus = "no_ground_below"
	GroundExempt        GroundStatus = "exempt"
)

type GroundSupportEval struct {
	Status             GroundStatus `json:"status"`
	Clearance          float64      `json:"clearance"`
	SupportZ           *float64     `json:"support_z"`
	SuggestedZ         *float64     `json:"suggested_z"`
	ExplicitlyFloating bool         `json:"explicitly_floating"`
}

type SupportScope struct {
	WorldID    int32
	InteriorID int32
}

var ScopeAny = SupportScope{WorldID: -1, InteriorID: -1}

func scopeCompatible(a, b int32) bool { return a < 0 || b < 0 || a == b }

func IsExplicitlyFloating(obj *scene.PlacedObject) bool {
	if v, ok := obj.Extra["allow_floating"]; ok {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	if v, ok := obj.Extra["grounded"]; ok {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "0", "false", "no", "off":
			return true
		}
	}
	return false
}

func IsGroundExempt(obj *scene.PlacedObject) bool {
	if IsExplicitlyFloating(obj) {
		return true
	}
	switch obj.Kind {
	case scene.KindLabel, scene.KindMapicon, scene.KindSound, scene.KindArea, scene.KindPathpoint, scene.KindGangzone:
		return true
	case scene.KindObject:
		if (obj.ModelID >= 19281 && obj.ModelID <= 19284) || (obj.ModelID >= 19295 && obj.ModelID <= 19298) {
			return true
		}
	}
	return false
}

func KindGroundOffset(kind scene.ElementKind, modelID int32, game *gta.GameMount) float64 {
	switch kind {
	case scene.KindActor, scene.KindNpc, scene.KindClass:
		return 1.0
	case scene.KindVehicle:
		if game != nil {
			if c, ok := game.GetCollision(modelID); ok && c.GroundOffset() > 0.05 {
				return c.GroundOffset()
			}
		}
		return 0.75
	case scene.KindLabel:
		return 1.6
	case scene.KindCheckpoint, scene.KindGangzone:
		return 0.0
	default:
		if game != nil {
			if c, ok := game.GetCollision(modelID); ok {
				return c.GroundOffset()
			}
		}
		return 0.0
	}
}

func FindSupportSurfaceZ(
	x, y, bottomZ, refZ float64,
	excludeID uint64,
	scope SupportScope,
	allObjects []scene.PlacedObject,
	removals []scene.RemovedBuilding,
	game *gta.GameMount,
) (float64, bool) {
	probeTop := bottomZ + 1.5
	probeBottom := bottomZ - 120.0
	bestZ := math.Inf(-1)
	found := false

	if game != nil {
		var worldInt *int32
		if scope.InteriorID >= 0 {
			v := scope.InteriorID
			worldInt = &v
		}
		if h, ok := game.RaycastWorldFiltered(math3d.Vec3{X: x, Y: y, Z: probeTop}, math3d.Vec3{X: x, Y: y, Z: probeBottom}, removals, worldInt); ok {
			bestZ = h.Hit.Point.Z
			found = true
		} else if gz, _, ok := game.GroundZAtFilteredInInterior(x, y, refZ, removals, worldInt); ok {
			bestZ = gz
			found = true
		}
		for i := range allObjects {
			other := &allObjects[i]
			if other.ID == excludeID || other.Kind != scene.KindObject {
				continue
			}
			if !scopeCompatible(scope.WorldID, other.WorldID) || !scopeCompatible(scope.InteriorID, other.InteriorID) {
				continue
			}
			if math.Abs(other.Position.X-x) > 35.0 || math.Abs(other.Position.Y-y) > 35.0 {
				continue
			}
			col, ok := game.GetCollision(other.ModelID)
			if !ok {
				continue
			}
			basis := math3d.RotationDegreesToBasis(other.Rotation)
			orig := basis.WorldToLocal(math3d.Vec3{X: x, Y: y, Z: probeTop}.Sub(other.Position))
			dir := basis.WorldToLocal(math3d.Vec3{Z: -1})
			if h, ok := col.RaycastLocal(orig, dir, probeTop-probeBottom); ok {
				hitZ := probeTop - h.T
				if !found || hitZ > bestZ {
					bestZ = hitZ
					found = true
				}
			}
		}
	}
	return bestZ, found
}

func SnapZForElement(kind scene.ElementKind, modelID int32, x, y, refZ float64, scope SupportScope, allObjects []scene.PlacedObject, removals []scene.RemovedBuilding, game *gta.GameMount) (float64, bool) {
	offset := KindGroundOffset(kind, modelID, game)
	sz, ok := FindSupportSurfaceZ(x, y, refZ-offset, refZ, 0, scope, allObjects, removals, game)
	if !ok {
		return refZ, false
	}
	return sz + offset, true
}

func EvaluateGroundSupport(obj *scene.PlacedObject, allObjects []scene.PlacedObject, removals []scene.RemovedBuilding, game *gta.GameMount) GroundSupportEval {
	explicit := IsExplicitlyFloating(obj)
	if IsGroundExempt(obj) {
		return GroundSupportEval{Status: GroundExempt, ExplicitlyFloating: explicit}
	}
	offset := KindGroundOffset(obj.Kind, obj.ModelID, game)
	bottomZ := obj.Position.Z - offset
	scope := SupportScope{WorldID: obj.WorldID, InteriorID: obj.InteriorID}
	sz, ok := FindSupportSurfaceZ(obj.Position.X, obj.Position.Y, bottomZ, obj.Position.Z, obj.ID, scope, allObjects, removals, game)
	if !ok {
		return GroundSupportEval{Status: GroundNoGroundBelow}
	}
	clearance := bottomZ - sz
	sugg := sz + offset
	status := GroundGrounded
	if clearance > FloatingThresholdM {
		status = GroundFloating
	} else if clearance < BuriedThresholdM {
		status = GroundBuried
	}
	return GroundSupportEval{
		Status:     status,
		Clearance:  clearance,
		SupportZ:   &sz,
		SuggestedZ: &sugg,
	}
}

func severityRank(s CheckSeverity) int {
	switch s {
	case SeverityError:
		return 0
	case SeverityWarning:
		return 1
	default:
		return 2
	}
}

func firstN(ids []uint64, n int) []uint64 {
	if len(ids) > n {
		return append([]uint64(nil), ids[:n]...)
	}
	return append([]uint64(nil), ids...)
}

// RunMapCheck validates SA-MP/open.mp limits, positions, model definitions, and grounding.
func RunMapCheck(doc *scene.MapDocument, game *gta.GameMount) MapCheckReport {
	items := []MapCheckItem{}
	var objIDs, vehIDs, pickupIDs, gzIDs, mapIconIDs, cpIDs []uint64

	for i := range doc.Objects {
		o := &doc.Objects[i]
		switch o.Kind {
		case scene.KindObject:
			objIDs = append(objIDs, o.ID)
		case scene.KindVehicle:
			vehIDs = append(vehIDs, o.ID)
		case scene.KindPickup:
			pickupIDs = append(pickupIDs, o.ID)
		case scene.KindGangzone:
			gzIDs = append(gzIDs, o.ID)
		case scene.KindMapicon:
			mapIconIDs = append(mapIconIDs, o.ID)
		case scene.KindCheckpoint:
			cpIDs = append(cpIDs, o.ID)
		}

		if math.IsNaN(o.Position.X) || math.IsInf(o.Position.X, 0) ||
			math.IsNaN(o.Position.Y) || math.IsInf(o.Position.Y, 0) ||
			math.IsNaN(o.Position.Z) || math.IsInf(o.Position.Z, 0) {
			items = append(items, MapCheckItem{
				Severity: SeverityError, Category: "position",
				Text:        fmt.Sprintf("Element #%d has non-finite coordinates", o.ID),
				InstanceIDs: []uint64{o.ID},
			})
			continue
		}
		if math.Abs(o.Position.X) > SAMPWorldBound || math.Abs(o.Position.Y) > SAMPWorldBound {
			items = append(items, MapCheckItem{
				Severity: SeverityWarning, Category: "position",
				Text:        fmt.Sprintf("Element #%d is outside SA-MP world bounds (±20000)", o.ID),
				InstanceIDs: []uint64{o.ID},
			})
		}
		if game != nil {
			if (o.Kind == scene.KindObject || o.Kind == scene.KindVehicle) && o.ModelID >= 0 {
				if _, ok := game.GetModel(o.ModelID); !ok {
					items = append(items, MapCheckItem{
						Severity: SeverityWarning, Category: "model",
						Text:        fmt.Sprintf("Element #%d references undefined model %d", o.ID, o.ModelID),
						InstanceIDs: []uint64{o.ID},
					})
				}
			}
			ev := EvaluateGroundSupport(o, doc.Objects, doc.Removals, game)
			switch ev.Status {
			case GroundFloating:
				items = append(items, MapCheckItem{
					Severity: SeverityWarning, Category: "grounding",
					Text:        fmt.Sprintf("Element #%d is floating %.2fm above support", o.ID, ev.Clearance),
					InstanceIDs: []uint64{o.ID},
				})
			case GroundBuried:
				items = append(items, MapCheckItem{
					Severity: SeverityWarning, Category: "grounding",
					Text:        fmt.Sprintf("Element #%d is buried %.2fm below support", o.ID, -ev.Clearance),
					InstanceIDs: []uint64{o.ID},
				})
			case GroundNoGroundBelow:
				items = append(items, MapCheckItem{
					Severity: SeverityWarning, Category: "grounding",
					Text:        fmt.Sprintf("Element #%d has no ground support below", o.ID),
					InstanceIDs: []uint64{o.ID},
				})
			}
		}
	}

	if doc.Format == scene.PawnFormatNative && len(objIDs) > MaxNativeObjects {
		items = append(items, MapCheckItem{
			Severity: SeverityError, Category: "limits",
			Text:        fmt.Sprintf("Native object limit exceeded (%d/%d)", len(objIDs), MaxNativeObjects),
			InstanceIDs: firstN(objIDs, 16),
		})
	}
	if len(vehIDs) > MaxVehicles {
		items = append(items, MapCheckItem{
			Severity: SeverityError, Category: "limits",
			Text:        fmt.Sprintf("Vehicle limit exceeded (%d/%d)", len(vehIDs), MaxVehicles),
			InstanceIDs: firstN(vehIDs, 16),
		})
	}
	if len(pickupIDs) > MaxPickups {
		items = append(items, MapCheckItem{
			Severity: SeverityError, Category: "limits",
			Text:        fmt.Sprintf("Pickup limit exceeded (%d/%d)", len(pickupIDs), MaxPickups),
			InstanceIDs: firstN(pickupIDs, 16),
		})
	}
	if len(gzIDs) > MaxGangzones {
		items = append(items, MapCheckItem{
			Severity: SeverityError, Category: "limits",
			Text:        fmt.Sprintf("GangZone limit exceeded (%d/%d)", len(gzIDs), MaxGangzones),
			InstanceIDs: firstN(gzIDs, 16),
		})
	}
	if doc.Format == scene.PawnFormatNative && len(mapIconIDs) > MaxMapicons {
		items = append(items, MapCheckItem{
			Severity: SeverityWarning, Category: "limits",
			Text:        fmt.Sprintf("Native MapIcon limit exceeded (%d/%d)", len(mapIconIDs), MaxMapicons),
			InstanceIDs: firstN(mapIconIDs, 16),
		})
	}
	if doc.Format == scene.PawnFormatNative && len(cpIDs) > 0 {
		items = append(items, MapCheckItem{
			Severity: SeverityError, Category: "checkpoints",
			Text:        fmt.Sprintf("Native Pawn format does not support %d dynamic checkpoints", len(cpIDs)),
			InstanceIDs: firstN(cpIDs, len(cpIDs)),
		})
	}

	sort.SliceStable(items, func(i, j int) bool {
		return severityRank(items[i].Severity) < severityRank(items[j].Severity)
	})
	errs, warns := 0, 0
	for _, it := range items {
		if it.Severity == SeverityError {
			errs++
		} else if it.Severity == SeverityWarning {
			warns++
		}
	}
	return MapCheckReport{Format: doc.Format, Errors: errs, Warnings: warns, Items: items}
}
