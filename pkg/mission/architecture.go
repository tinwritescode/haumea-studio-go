package mission

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/mapcheck"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

type BudgetMetric struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	Limit *int   `json:"limit"`
}

type GroundingSummary struct {
	Grounded int `json:"grounded"`
	Floating int `json:"floating"`
	Buried   int `json:"buried"`
	NoGround int `json:"no_ground"`
	Exempt   int `json:"exempt"`
}

type ArchitectureSummary struct {
	MapName       string           `json:"map_name"`
	Format        scene.PawnFormat `json:"format"`
	TotalElements int              `json:"total_elements"`
	TotalRemovals int              `json:"total_removals"`
	BoundsMin     *[3]float64      `json:"bounds_min"`
	BoundsMax     *[3]float64      `json:"bounds_max"`
	Budgets       []BudgetMetric   `json:"budgets"`
	Grounding     GroundingSummary `json:"grounding"`
	MissionID     *string          `json:"mission_id"`
	MissionTitle  *string          `json:"mission_title"`
	StageCount    int              `json:"stage_count"`
	ShotCount     int              `json:"shot_count"`
}

type ArchitectureGroup struct {
	Name         string         `json:"name"`
	ElementIDs   []uint64       `json:"element_ids"`
	CountsByKind map[string]int `json:"counts_by_kind"`
}

type ArchitectureZone struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Role         string              `json:"role"`
	Description  string              `json:"description"`
	Center       [3]float64          `json:"center"`
	Radius       float64             `json:"radius"`
	ElementIDs   []uint64            `json:"element_ids"`
	Groups       []ArchitectureGroup `json:"groups"`
	WarningCount int                 `json:"warning_count"`
}

type FlowNode struct {
	ID       string      `json:"id"`
	Kind     string      `json:"kind"`
	Label    string      `json:"label"`
	Subtitle string      `json:"subtitle"`
	Zone     *string     `json:"zone"`
	Position *[3]float64 `json:"position"`
	Layer    int         `json:"layer"`
	Lane     int         `json:"lane"`
}

type FlowEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

type ArchitectureIssue struct {
	Severity DiagnosticSeverity `json:"severity"`
	Code     string             `json:"code"`
	Message  string             `json:"message"`
}

type SceneArchitecture struct {
	Summary   ArchitectureSummary `json:"summary"`
	Zones     []ArchitectureZone  `json:"zones"`
	FlowNodes []FlowNode          `json:"flow_nodes"`
	FlowEdges []FlowEdge          `json:"flow_edges"`
	Issues    []ArchitectureIssue `json:"issues"`
	Mermaid   string              `json:"mermaid"`
}

func intPtr(v int) *int { return &v }

func triggerLabel(t StageTrigger) string {
	switch t.Kind {
	case "enter_checkpoint":
		return "checkpoint"
	case "pickup":
		return "pickup"
	case "interact_actor":
		return "interact_actor"
	case "enter_vehicle":
		return "enter_vehicle"
	case "command":
		return "cmd " + t.Command
	case "dialog_choice":
		return fmt.Sprintf("dialog #%d", t.DialogID)
	case "timer":
		return fmt.Sprintf("timer %.1fs", t.Seconds)
	default:
		return t.Kind
	}
}

// AnalyzeSceneArchitecture builds hierarchical Zones -> Groups -> Entities, Mission DAG, budgets, and Mermaid diagram.
func AnalyzeSceneArchitecture(doc *scene.MapDocument, m *MissionSpec, game *gta.GameMount) SceneArchitecture {
	counts := map[scene.ElementKind]int{}
	var bMin, bMax *[3]float64
	grounding := GroundingSummary{}
	warnIDs := map[uint64]bool{}

	for i := range doc.Objects {
		o := &doc.Objects[i]
		counts[o.Kind]++
		if bMin == nil {
			a := o.Position.Array()
			b := o.Position.Array()
			bMin, bMax = &a, &b
		} else {
			bMin[0] = min(bMin[0], o.Position.X)
			bMin[1] = min(bMin[1], o.Position.Y)
			bMin[2] = min(bMin[2], o.Position.Z)
			bMax[0] = max(bMax[0], o.Position.X)
			bMax[1] = max(bMax[1], o.Position.Y)
			bMax[2] = max(bMax[2], o.Position.Z)
		}
		if game != nil {
			ev := mapcheck.EvaluateGroundSupport(o, doc.Objects, doc.Removals, game)
			switch ev.Status {
			case mapcheck.GroundGrounded:
				grounding.Grounded++
			case mapcheck.GroundFloating:
				grounding.Floating++
				warnIDs[o.ID] = true
			case mapcheck.GroundBuried:
				grounding.Buried++
				warnIDs[o.ID] = true
			case mapcheck.GroundNoGroundBelow:
				grounding.NoGround++
				warnIDs[o.ID] = true
			case mapcheck.GroundExempt:
				grounding.Exempt++
			}
		}
	}

	var objLimit *int
	if doc.Format == scene.PawnFormatNative {
		objLimit = intPtr(1000)
	}
	budgets := []BudgetMetric{
		{Kind: "object", Count: counts[scene.KindObject], Limit: objLimit},
		{Kind: "vehicle", Count: counts[scene.KindVehicle], Limit: intPtr(2000)},
		{Kind: "actor", Count: counts[scene.KindActor] + counts[scene.KindNpc], Limit: intPtr(1000)},
		{Kind: "pickup", Count: counts[scene.KindPickup], Limit: intPtr(4096)},
		{Kind: "label", Count: counts[scene.KindLabel], Limit: intPtr(1024)},
		{Kind: "checkpoint", Count: counts[scene.KindCheckpoint], Limit: nil},
		{Kind: "mapicon", Count: counts[scene.KindMapicon], Limit: intPtr(100)},
		{Kind: "gangzone", Count: counts[scene.KindGangzone], Limit: intPtr(1024)},
	}

	zones := []ArchitectureZone{}
	assigned := map[uint64]bool{}
	buildGroups := func(objs []*scene.PlacedObject, defName string) ([]ArchitectureGroup, int) {
		byGroup := map[string][]*scene.PlacedObject{}
		warns := 0
		for _, o := range objs {
			if warnIDs[o.ID] {
				warns++
			}
			gn := defName
			if o.Group != nil && *o.Group != "" {
				gn = *o.Group
			}
			byGroup[gn] = append(byGroup[gn], o)
		}
		names := make([]string, 0, len(byGroup))
		for k := range byGroup {
			names = append(names, k)
		}
		sort.Strings(names)
		groups := make([]ArchitectureGroup, 0, len(names))
		for _, gn := range names {
			g := ArchitectureGroup{Name: gn, ElementIDs: []uint64{}, CountsByKind: map[string]int{}}
			for _, o := range byGroup[gn] {
				g.ElementIDs = append(g.ElementIDs, o.ID)
				g.CountsByKind[string(o.Kind)]++
			}
			groups = append(groups, g)
		}
		return groups, warns
	}

	if m != nil {
		for _, z := range m.Zones {
			var members []*scene.PlacedObject
			var ids []uint64
			for i := range doc.Objects {
				o := &doc.Objects[i]
				if assigned[o.ID] {
					continue
				}
				match := o.Extra["zone"] == z.ID ||
					(z.Group != nil && o.Group != nil && *o.Group == *z.Group) ||
					o.Position.Dist2D(z.Center) <= z.Radius
				if match {
					assigned[o.ID] = true
					members = append(members, o)
					ids = append(ids, o.ID)
				}
			}
			groups, warns := buildGroups(members, "ungrouped")
			if ids == nil {
				ids = []uint64{}
			}
			zones = append(zones, ArchitectureZone{
				ID: z.ID, Name: z.Name, Role: z.Role, Description: z.Description,
				Center: z.Center.Array(), Radius: z.Radius, ElementIDs: ids, Groups: groups, WarningCount: warns,
			})
		}
	}

	// Auto-cluster remaining unassigned objects.
	clusters := map[string][]*scene.PlacedObject{}
	for i := range doc.Objects {
		o := &doc.Objects[i]
		if assigned[o.ID] {
			continue
		}
		key := "scene_root"
		if z := o.Extra["zone"]; z != "" {
			key = z
		} else if o.Group != nil && *o.Group != "" {
			key = *o.Group
		}
		clusters[key] = append(clusters[key], o)
	}
	clusterKeys := make([]string, 0, len(clusters))
	for k := range clusters {
		clusterKeys = append(clusterKeys, k)
	}
	sort.Strings(clusterKeys)
	for _, ck := range clusterKeys {
		members := clusters[ck]
		var sum math3d.Vec3
		ids := make([]uint64, 0, len(members))
		for _, o := range members {
			sum = sum.Add(o.Position)
			ids = append(ids, o.ID)
		}
		center := sum.Scale(1.0 / float64(len(members)))
		rad := 10.0
		for _, o := range members {
			rad = max(rad, o.Position.Dist2D(center))
		}
		groups, warns := buildGroups(members, "default")
		zones = append(zones, ArchitectureZone{
			ID: "zone_" + strings.ReplaceAll(strings.ToLower(ck), " ", "_"), Name: ck,
			Role: "cluster", Description: "Auto-clustered from scene groups",
			Center: center.Array(), Radius: math.Round(rad*100) / 100,
			ElementIDs: ids, Groups: groups, WarningCount: warns,
		})
	}

	flowNodes := []FlowNode{}
	flowEdges := []FlowEdge{}
	issues := []ArchitectureIssue{}

	summary := ArchitectureSummary{
		MapName: doc.MapName, Format: doc.Format, TotalElements: len(doc.Objects), TotalRemovals: len(doc.Removals),
		BoundsMin: bMin, BoundsMax: bMax, Budgets: budgets, Grounding: grounding,
	}

	if m != nil {
		summary.MissionID = strPtr(m.ID)
		summary.MissionTitle = strPtr(m.Title)
		summary.StageCount = len(m.Stages)
		summary.ShotCount = len(m.Shots)
		for _, d := range ValidateMission(m, doc) {
			issues = append(issues, ArchitectureIssue{Severity: d.Severity, Code: d.Code, Message: d.Message})
		}

		var firstZone *string
		if len(m.Zones) > 0 {
			firstZone = strPtr(m.Zones[0].ID)
		}
		startPos := m.StartPosition.Array()
		flowNodes = append(flowNodes, FlowNode{
			ID: "mission_start", Kind: "start", Label: m.NormalizedCommand(), Subtitle: m.Title,
			Zone: firstZone, Position: &startPos, Layer: 0, Lane: 0,
		})
		if len(m.Stages) > 0 {
			flowEdges = append(flowEdges, FlowEdge{From: "mission_start", To: "stage:" + m.Stages[0].ID, Label: "start", Kind: "transition"})
		}

		entityNodeAdded := map[string]bool{}
		addEntityLink := func(stageNodeID, entKey, edgeLabel, subtitle string, layer int) {
			enID := "entity:" + entKey
			if !entityNodeAdded[enID] {
				entityNodeAdded[enID] = true
				var pos *[3]float64
				if p, ok := ResolveEntityPosition(entKey, m, doc); ok {
					arr := p.Array()
					pos = &arr
				}
				flowNodes = append(flowNodes, FlowNode{
					ID: enID, Kind: "entity", Label: entKey, Subtitle: subtitle, Position: pos, Layer: layer, Lane: 1,
				})
			}
			flowEdges = append(flowEdges, FlowEdge{From: stageNodeID, To: enID, Label: edgeLabel, Kind: "uses_entity"})
		}

		for idx, st := range m.Stages {
			snID := "stage:" + st.ID
			tLbl := triggerLabel(st.Trigger)
			var stPos *[3]float64
			if st.Trigger.Position != nil {
				arr := st.Trigger.Position.Array()
				stPos = &arr
			}
			flowNodes = append(flowNodes, FlowNode{
				ID: snID, Kind: "stage", Label: st.Title, Subtitle: tLbl + " — " + st.Objective,
				Zone: st.Zone, Position: stPos, Layer: idx + 1, Lane: 0,
			})
			if st.Trigger.EntityKey != nil && *st.Trigger.EntityKey != "" {
				addEntityLink(snID, *st.Trigger.EntityKey, tLbl, "Linked mission entity", idx+1)
			}
			for _, act := range append(append([]MissionAction{}, st.OnEnter...), st.OnComplete...) {
				if (act.Kind == "move_object" || act.Kind == "play_actor_anim") && act.EntityKey != "" {
					addEntityLink(snID, act.EntityKey, "act", "Action target", idx+1)
				}
			}
			if st.NextStage != nil && *st.NextStage != "" {
				flowEdges = append(flowEdges, FlowEdge{From: snID, To: "stage:" + *st.NextStage, Label: tLbl, Kind: "transition"})
			} else if len(st.Branches) == 0 {
				flowEdges = append(flowEdges, FlowEdge{From: snID, To: "mission_complete", Label: "complete", Kind: "transition"})
			}
			bKeys := make([]string, 0, len(st.Branches))
			for k := range st.Branches {
				bKeys = append(bKeys, k)
			}
			sort.Strings(bKeys)
			for _, bk := range bKeys {
				flowEdges = append(flowEdges, FlowEdge{From: snID, To: "stage:" + st.Branches[bk], Label: "choice:" + bk, Kind: "branch"})
			}
		}

		flowNodes = append(flowNodes, FlowNode{
			ID: "mission_complete", Kind: "complete", Label: "Mission Passed", Subtitle: m.Title,
			Layer: len(m.Stages) + 1, Lane: 0,
		})
	}

	if grounding.Floating+grounding.Buried+grounding.NoGround > 0 {
		issues = append(issues, ArchitectureIssue{
			Severity: DiagWarning, Code: "grounding_warnings",
			Message: fmt.Sprintf("Scene has grounding warnings (%d floating, %d buried, %d no ground)", grounding.Floating, grounding.Buried, grounding.NoGround),
		})
	}

	return SceneArchitecture{
		Summary:   summary,
		Zones:     zones,
		FlowNodes: flowNodes,
		FlowEdges: flowEdges,
		Issues:    issues,
		Mermaid:   renderMermaid(zones, flowNodes, flowEdges),
	}
}

func mermaidID(raw string) string {
	var sb strings.Builder
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	return sb.String()
}

func mermaidLabel(raw string) string {
	return strings.ReplaceAll(strings.ReplaceAll(raw, `"`, `'`), "\n", " ")
}

func renderMermaid(zones []ArchitectureZone, nodes []FlowNode, edges []FlowEdge) string {
	var sb strings.Builder
	sb.WriteString("flowchart TD\n")
	for _, z := range zones {
		zid := mermaidID(z.ID)
		fmt.Fprintf(&sb, "  subgraph %s[\"Zone: %s (%d items)\"]\n", zid, mermaidLabel(z.Name), len(z.ElementIDs))
		for _, g := range z.Groups {
			gid := mermaidID(z.ID + "_" + g.Name)
			fmt.Fprintf(&sb, "    %s[\"%s (%d)\"]\n", gid, mermaidLabel(g.Name), len(g.ElementIDs))
		}
		sb.WriteString("  end\n")
	}
	for _, n := range nodes {
		fmt.Fprintf(&sb, "  %s[\"%s: %s\"]\n", mermaidID(n.ID), n.Kind, mermaidLabel(n.Label))
	}
	for _, e := range edges {
		arrow := "-->"
		if e.Kind == "uses_entity" {
			arrow = "-.->"
		}
		fmt.Fprintf(&sb, "  %s %s|\"%s\"| %s\n", mermaidID(e.From), arrow, mermaidLabel(e.Label), mermaidID(e.To))
	}
	return sb.String()
}
