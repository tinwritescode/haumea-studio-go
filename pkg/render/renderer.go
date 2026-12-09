package render

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/tinwritescode/haumea-studio-go/pkg/gta"
	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

// RenderBackendName identifies the pure-Go textured software renderer.
const RenderBackendName = "software_textured"

// CameraPose specifies a perspective camera in GTA Z-up world coordinates.
type CameraPose struct {
	Position [3]float64
	Target   [3]float64
	Up       [3]float64
	FovDeg   float64
}

// RenderSnapshot is an immutable snapshot of scene + game state for off-lock rendering.
type RenderSnapshot struct {
	Objects       []scene.PlacedObject
	Removals      []scene.RemovedBuilding
	Game          *gta.GameMount
	Hour          uint8
	Minute        uint8
	Interior      int32
	AllInteriors  bool
	ShowCollision bool
}

type vertex struct {
	pos    math3d.Vec3
	normal math3d.Vec3
	u, v   float64
	color  [4]float64
	unlit  bool
}

type drawCall struct {
	verts       []vertex
	indices     []uint32
	tex         *gta.DecodedTexture
	translucent bool
}

type assetCache struct {
	mu       sync.Mutex
	epoch    uint64
	dffs     map[int32]*gta.DffModel
	textures map[string]*gta.DecodedTexture
}

var globalCache = &assetCache{
	dffs:     map[int32]*gta.DffModel{},
	textures: map[string]*gta.DecodedTexture{},
}

func (c *assetCache) syncEpoch(gm *gta.GameMount) {
	if gm == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch != gm.MountEpoch() {
		c.epoch = gm.MountEpoch()
		c.dffs = map[int32]*gta.DffModel{}
		c.textures = map[string]*gta.DecodedTexture{}
	}
}

func (c *assetCache) getDff(gm *gta.GameMount, id int32) *gta.DffModel {
	if gm == nil {
		return nil
	}
	c.mu.Lock()
	if m, ok := c.dffs[id]; ok {
		c.mu.Unlock()
		return m
	}
	c.mu.Unlock()
	m, _ := gm.LoadModelMesh(id)
	c.mu.Lock()
	if len(c.dffs) < 1500 {
		c.dffs[id] = m
	}
	c.mu.Unlock()
	return m
}

func (c *assetCache) getTexture(gm *gta.GameMount, txd, tex string) *gta.DecodedTexture {
	if gm == nil || tex == "" {
		return nil
	}
	key := strings.ToLower(txd) + "|" + strings.ToLower(tex)
	c.mu.Lock()
	if t, ok := c.textures[key]; ok {
		c.mu.Unlock()
		return t
	}
	c.mu.Unlock()
	t, _ := gm.LoadTexture(txd, tex)
	c.mu.Lock()
	if len(c.textures) < 2500 {
		c.textures[key] = t
	}
	c.mu.Unlock()
	return t
}

func skyPalette(hour float64, studio bool) (zenith, horizon, fog [3]float64, sunDir math3d.Vec3) {
	sunDir = math3d.Vec3{X: 0.45, Y: 0.35, Z: 0.82}.Normalize()
	if studio {
		return [3]float64{0.10, 0.13, 0.19}, [3]float64{0.18, 0.22, 0.29}, [3]float64{0.14, 0.17, 0.23}, sunDir
	}
	if hour >= 6.0 && hour <= 18.5 {
		if hour < 8.0 || hour > 16.5 {
			return [3]float64{0.25, 0.35, 0.62}, [3]float64{0.85, 0.58, 0.42}, [3]float64{0.72, 0.56, 0.46}, sunDir
		}
		return [3]float64{0.20, 0.48, 0.86}, [3]float64{0.68, 0.82, 0.96}, [3]float64{0.62, 0.76, 0.90}, sunDir
	}
	return [3]float64{0.04, 0.06, 0.13}, [3]float64{0.09, 0.13, 0.24}, [3]float64{0.07, 0.10, 0.18}, sunDir
}

func buildBoxDrawCall(bmin, bmax math3d.Vec3, pos math3d.Vec3, basis math3d.Basis3, col [4]float64, unlit, translucent bool) drawCall {
	corners := [8]math3d.Vec3{
		{X: bmin.X, Y: bmin.Y, Z: bmin.Z}, {X: bmax.X, Y: bmin.Y, Z: bmin.Z},
		{X: bmax.X, Y: bmax.Y, Z: bmin.Z}, {X: bmin.X, Y: bmax.Y, Z: bmin.Z},
		{X: bmin.X, Y: bmin.Y, Z: bmax.Z}, {X: bmax.X, Y: bmin.Y, Z: bmax.Z},
		{X: bmax.X, Y: bmax.Y, Z: bmax.Z}, {X: bmin.X, Y: bmax.Y, Z: bmax.Z},
	}
	faces := [][4]int{
		{0, 1, 2, 3}, {4, 5, 6, 7}, {0, 1, 5, 4}, {2, 3, 7, 6}, {1, 2, 6, 5}, {3, 0, 4, 7},
	}
	norms := []math3d.Vec3{
		{Z: -1}, {Z: 1}, {Y: -1}, {Y: 1}, {X: 1}, {X: -1},
	}
	dc := drawCall{translucent: translucent}
	for fi, f := range faces {
		base := uint32(len(dc.verts))
		wn := basis.LocalToWorld(norms[fi]).Normalize()
		for _, ci := range f {
			wp := pos.Add(basis.LocalToWorld(corners[ci]))
			dc.verts = append(dc.verts, vertex{pos: wp, normal: wn, color: col, unlit: unlit})
		}
		dc.indices = append(dc.indices, base, base+1, base+2, base, base+2, base+3)
	}
	return dc
}

func buildCylinderDrawCall(center math3d.Vec3, radius, height float64, segs int, col [4]float64) drawCall {
	dc := drawCall{translucent: true}
	for i := 0; i < segs; i++ {
		a0 := float64(i) * 2 * math.Pi / float64(segs)
		a1 := float64(i+1) * 2 * math.Pi / float64(segs)
		p00 := center.Add(math3d.Vec3{X: math.Cos(a0) * radius, Y: math.Sin(a0) * radius})
		p10 := center.Add(math3d.Vec3{X: math.Cos(a1) * radius, Y: math.Sin(a1) * radius})
		p01 := p00.Add(math3d.Vec3{Z: height})
		p11 := p10.Add(math3d.Vec3{Z: height})
		n := math3d.Vec3{X: math.Cos((a0 + a1) * 0.5), Y: math.Sin((a0 + a1) * 0.5)}
		b := uint32(len(dc.verts))
		dc.verts = append(dc.verts,
			vertex{pos: p00, normal: n, color: col, unlit: true},
			vertex{pos: p10, normal: n, color: col, unlit: true},
			vertex{pos: p11, normal: n, color: col, unlit: true},
			vertex{pos: p01, normal: n, color: col, unlit: true},
		)
		dc.indices = append(dc.indices, b, b+1, b+2, b, b+2, b+3)
	}
	return dc
}

func buildColOverlay(c *gta.ColModel, pos math3d.Vec3, basis math3d.Basis3, col [4]float64) drawCall {
	dc := drawCall{translucent: true}
	for _, b := range c.Boxes {
		sub := buildBoxDrawCall(b.Min, b.Max, pos, basis, col, true, true)
		off := uint32(len(dc.verts))
		dc.verts = append(dc.verts, sub.verts...)
		for _, idx := range sub.indices {
			dc.indices = append(dc.indices, off+idx)
		}
	}
	for _, f := range c.Faces {
		if f[0] < len(c.Vertices) && f[1] < len(c.Vertices) && f[2] < len(c.Vertices) {
			v0 := pos.Add(basis.LocalToWorld(c.Vertices[f[0]]))
			v1 := pos.Add(basis.LocalToWorld(c.Vertices[f[1]]))
			v2 := pos.Add(basis.LocalToWorld(c.Vertices[f[2]]))
			b := uint32(len(dc.verts))
			dc.verts = append(dc.verts,
				vertex{pos: v0, normal: math3d.Vec3{Z: 1}, color: col, unlit: true},
				vertex{pos: v1, normal: math3d.Vec3{Z: 1}, color: col, unlit: true},
				vertex{pos: v2, normal: math3d.Vec3{Z: 1}, color: col, unlit: true},
			)
			dc.indices = append(dc.indices, b, b+1, b+2)
		}
	}
	return dc
}

func appendGeomsDrawCalls(calls *[]drawCall, geoms []gta.DffGeometry, defaultTxd string, pos math3d.Vec3, basis math3d.Basis3, matOverrides []scene.MaterialOverride, gm *gta.GameMount, unlit bool) {
	ovrBySlot := map[uint32]scene.MaterialOverride{}
	for _, ov := range matOverrides {
		ovrBySlot[uint32(ov.Slot)] = ov
	}
	for _, g := range geoms {
		for _, sm := range g.Submeshes {
			if len(sm.Indices) < 3 {
				continue
			}
			matColor := [4]float64{1, 1, 1, 1}
			var tex *gta.DecodedTexture
			slotUnlit := unlit
			if ov, ok := ovrBySlot[sm.MaterialIndex]; ok {
				if ov.Kind == "text" {
					w, h := 256, 128
					switch ov.MaterialSize {
					case 10, 30, 50, 70, 90, 110, 130, 140:
						h = 256
					}
					rgba := RenderTextRGBA(ov.Text, w, h, ov.FontColorARGB, ov.BackColorARGB, ov.Alignment, ov.Bold, false)
					tex = &gta.DecodedTexture{Name: "mat_text", Width: uint32(w), Height: uint32(h), RGBA: rgba}
					slotUnlit = true
				} else {
					txd := ov.TxdName
					if txd == "" && gm != nil {
						if def, ok := gm.GetModel(ov.SourceModel); ok {
							txd = def.TxdName
						}
					}
					if txd == "" {
						txd = defaultTxd
					}
					tex = globalCache.getTexture(gm, txd, ov.TextureName)
					if ov.ColorARGB != 0 {
						c := argbToRGBA(ov.ColorARGB)
						matColor = [4]float64{float64(c[0]) / 255, float64(c[1]) / 255, float64(c[2]) / 255, float64(c[3]) / 255}
					}
				}
			} else if int(sm.MaterialIndex) < len(g.Materials) {
				m := g.Materials[sm.MaterialIndex]
				matColor = [4]float64{float64(m.Color[0]) / 255, float64(m.Color[1]) / 255, float64(m.Color[2]) / 255, float64(m.Color[3]) / 255}
				if m.TextureName != nil {
					tex = globalCache.getTexture(gm, defaultTxd, *m.TextureName)
				}
			}
			dc := drawCall{tex: tex, translucent: matColor[3] < 0.99}
			dc.verts = make([]vertex, len(g.Positions))
			for i, p := range g.Positions {
				wp := pos.Add(basis.LocalToWorld(math3d.Vec3{X: float64(p[0]), Y: float64(p[1]), Z: float64(p[2])}))
				wn := math3d.Vec3{Z: 1}
				if i < len(g.Normals) {
					n := g.Normals[i]
					wn = basis.LocalToWorld(math3d.Vec3{X: float64(n[0]), Y: float64(n[1]), Z: float64(n[2])}).Normalize()
				}
				var u, v float64
				if i < len(g.UVs) {
					u, v = float64(g.UVs[i][0]), float64(g.UVs[i][1])
				}
				vc := matColor
				if i < len(g.Colors) {
					c := g.Colors[i]
					vc[0] *= math.Max(float64(c[0])/255, 0.32)
					vc[1] *= math.Max(float64(c[1])/255, 0.32)
					vc[2] *= math.Max(float64(c[2])/255, 0.32)
					vc[3] *= float64(c[3]) / 255
				}
				dc.verts[i] = vertex{pos: wp, normal: wn, u: u, v: v, color: vc, unlit: slotUnlit}
			}
			dc.indices = sm.Indices
			*calls = append(*calls, dc)
		}
	}
}

func rasterizeScene(width, height int, cam CameraPose, calls []drawCall, hour float64, studio bool) []byte {
	rgba := make([]byte, width*height*4)
	zbuf := make([]float64, width*height)
	for i := range zbuf {
		zbuf[i] = 1.0
	}
	zen, hor, fogCol, sunDir := skyPalette(hour, studio)
	for y := 0; y < height; y++ {
		t := float64(y) / float64(max(height-1, 1))
		var c [3]float64
		if t < 0.58 {
			k := t / 0.58
			for i := 0; i < 3; i++ {
				c[i] = zen[i]*(1-k) + hor[i]*k
			}
		} else {
			k := (t - 0.58) / 0.42
			for i := 0; i < 3; i++ {
				c[i] = hor[i]*(1-k) + fogCol[i]*0.55*k
			}
		}
		r, g, b := uint8(math3d.Clamp(c[0], 0, 1)*255), uint8(math3d.Clamp(c[1], 0, 1)*255), uint8(math3d.Clamp(c[2], 0, 1)*255)
		rowOff := y * width * 4
		for x := 0; x < width; x++ {
			o := rowOff + x*4
			rgba[o], rgba[o+1], rgba[o+2], rgba[o+3] = r, g, b, 255
		}
	}

	camPos := math3d.Vec3FromArray(cam.Position)
	camTgt := math3d.Vec3FromArray(cam.Target)
	upRef := math3d.Vec3FromArray(cam.Up)
	if upRef.LenSq() < 1e-6 {
		upRef = math3d.Vec3{Z: 1}
	}
	fwd := camTgt.Sub(camPos).Normalize()
	if fwd.LenSq() < 1e-6 {
		fwd = math3d.Vec3{Y: 1}
	}
	right := fwd.Cross(upRef).Normalize()
	if right.LenSq() < 1e-6 {
		right = math3d.Vec3{X: 1}
	}
	up := right.Cross(fwd).Normalize()

	fov := math3d.Clamp(cam.FovDeg, 20, 130)
	if cam.FovDeg == 0 {
		fov = 60
	}
	aspect := float64(width) / float64(height)
	tanHalf := math.Tan(fov * 0.5 * math.Pi / 180.0)
	near, far := 0.25, 2500.0
	fogStart, fogEnd := 90.0, 320.0
	if studio {
		fogStart, fogEnd = 500.0, 2000.0
	}

	type projVert struct {
		sx, sy, ndcZ, invW float64
		u, v               float64
		col                [4]float64
		dist               float64
	}

	project := func(v vertex) (projVert, bool) {
		rel := v.pos.Sub(camPos)
		vz := rel.Dot(fwd)
		if vz < near {
			return projVert{}, false
		}
		vx := rel.Dot(right)
		vy := rel.Dot(up)
		ndcX := vx / (vz * tanHalf * aspect)
		ndcY := vy / (vz * tanHalf)
		ndcZ := (vz - near) / (far - near)
		col := v.color
		if !v.unlit {
			ndl := math.Max(v.normal.Dot(sunDir), 0)
			back := math.Max(-v.normal.Dot(sunDir), 0) * 0.18
			hemi := 0.84 + 0.22*(v.normal.Z*0.5+0.5)
			lit := (0.35 + 0.65*ndl + back) * hemi
			col[0] = math.Min(col[0]*lit, 1)
			col[1] = math.Min(col[1]*lit, 1)
			col[2] = math.Min(col[2]*lit, 1)
		}
		return projVert{
			sx:   (ndcX*0.5 + 0.5) * float64(width),
			sy:   (0.5 - ndcY*0.5) * float64(height),
			ndcZ: ndcZ,
			invW: 1.0 / vz,
			u:    v.u,
			v:    v.v,
			col:  col,
			dist: vz,
		}, true
	}

	edge := func(ax, ay, bx, by, cx, cy float64) float64 {
		return (cx-ax)*(by-ay) - (cy-ay)*(bx-ax)
	}

	drawPass := func(translucent bool) {
		for _, dc := range calls {
			if dc.translucent != translucent {
				continue
			}
			for i := 0; i+2 < len(dc.indices); i += 3 {
				i0, i1, i2 := int(dc.indices[i]), int(dc.indices[i+1]), int(dc.indices[i+2])
				if i0 >= len(dc.verts) || i1 >= len(dc.verts) || i2 >= len(dc.verts) {
					continue
				}
				p0, ok0 := project(dc.verts[i0])
				p1, ok1 := project(dc.verts[i1])
				p2, ok2 := project(dc.verts[i2])
				if !ok0 || !ok1 || !ok2 {
					continue
				}
				area := edge(p0.sx, p0.sy, p1.sx, p1.sy, p2.sx, p2.sy)
				if math.Abs(area) < 1e-5 {
					continue
				}
				invArea := 1.0 / area
				minX := max(int(math.Floor(min(p0.sx, p1.sx, p2.sx))), 0)
				maxX := min(int(math.Ceil(max(p0.sx, p1.sx, p2.sx))), width-1)
				minY := max(int(math.Floor(min(p0.sy, p1.sy, p2.sy))), 0)
				maxY := min(int(math.Ceil(max(p0.sy, p1.sy, p2.sy))), height-1)
				for y := minY; y <= maxY; y++ {
					py := float64(y) + 0.5
					for x := minX; x <= maxX; x++ {
						px := float64(x) + 0.5
						w0 := edge(p1.sx, p1.sy, p2.sx, p2.sy, px, py) * invArea
						w1 := edge(p2.sx, p2.sy, p0.sx, p0.sy, px, py) * invArea
						w2 := 1.0 - w0 - w1
						if w0 < 0 || w1 < 0 || w2 < 0 {
							continue
						}
						z := w0*p0.ndcZ + w1*p1.ndcZ + w2*p2.ndcZ
						idx := y*width + x
						if z < 0 || z > zbuf[idx] {
							continue
						}
						r := w0*p0.col[0] + w1*p1.col[0] + w2*p2.col[0]
						g := w0*p0.col[1] + w1*p1.col[1] + w2*p2.col[1]
						b := w0*p0.col[2] + w1*p1.col[2] + w2*p2.col[2]
						a := w0*p0.col[3] + w1*p1.col[3] + w2*p2.col[3]
						if dc.tex != nil && dc.tex.Width > 0 && dc.tex.Height > 0 {
							invW := w0*p0.invW + w1*p1.invW + w2*p2.invW
							u := (w0*p0.u*p0.invW + w1*p1.u*p1.invW + w2*p2.u*p2.invW) / invW
							v := (w0*p0.v*p0.invW + w1*p1.v*p1.invW + w2*p2.v*p2.invW) / invW
							u = u - math.Floor(u)
							v = v - math.Floor(v)
							tx := min(int(u*float64(dc.tex.Width)), int(dc.tex.Width)-1)
							ty := min(int(v*float64(dc.tex.Height)), int(dc.tex.Height)-1)
							to := (ty*int(dc.tex.Width) + tx) * 4
							r *= float64(dc.tex.RGBA[to]) / 255
							g *= float64(dc.tex.RGBA[to+1]) / 255
							b *= float64(dc.tex.RGBA[to+2]) / 255
							a *= float64(dc.tex.RGBA[to+3]) / 255
						}
						if !translucent && a < 0.14 {
							continue
						}
						dist := w0*p0.dist + w1*p1.dist + w2*p2.dist
						fogT := math3d.Clamp((dist-fogStart)/(fogEnd-fogStart), 0, 0.65)
						r = r*(1-fogT) + fogCol[0]*fogT
						g = g*(1-fogT) + fogCol[1]*fogT
						b = b*(1-fogT) + fogCol[2]*fogT
						o := idx * 4
						if translucent {
							rgba[o] = uint8(math3d.Clamp(r*a+float64(rgba[o])/255*(1-a), 0, 1) * 255)
							rgba[o+1] = uint8(math3d.Clamp(g*a+float64(rgba[o+1])/255*(1-a), 0, 1) * 255)
							rgba[o+2] = uint8(math3d.Clamp(b*a+float64(rgba[o+2])/255*(1-a), 0, 1) * 255)
						} else {
							zbuf[idx] = z
							rgba[o] = uint8(math3d.Clamp(r, 0, 1) * 255)
							rgba[o+1] = uint8(math3d.Clamp(g, 0, 1) * 255)
							rgba[o+2] = uint8(math3d.Clamp(b, 0, 1) * 255)
							rgba[o+3] = 255
						}
					}
				}
			}
		}
	}

	drawPass(false)
	drawPass(true)
	return rgba
}

var (
	maxWorldInstances = 280
	maxWorldVerts     = 260000
)

// RenderSnapshotRGBA renders a 3D RGBA8 view of a RenderSnapshot from cam.
func RenderSnapshotRGBA(snap *RenderSnapshot, cam CameraPose, width, height int) []byte {
	width = max(min(width, 1920), 64)
	height = max(min(height, 1080), 64)
	globalCache.syncEpoch(snap.Game)

	var calls []drawCall
	camPos := math3d.Vec3FromArray(cam.Position)
	camTgt := math3d.Vec3FromArray(cam.Target)
	mid := camPos.Add(camTgt).Scale(0.5)

	if snap.Game != nil {
		cands := snap.Game.WorldInstancesInRadius(mid.X, mid.Y, 175.0)
		type worldCand struct {
			idx    int
			distSq float64
		}
		var filtered []worldCand
		worldInsts := snap.Game.WorldInstances()
		for _, idx := range cands {
			inst := worldInsts[idx]
			if snap.Game.IsLodInstance(inst) || gta.IsWorldInstanceRemoved(inst, snap.Removals) {
				continue
			}
			if !snap.AllInteriors && inst.Interior != snap.Interior {
				continue
			}
			filtered = append(filtered, worldCand{idx: idx, distSq: inst.Position.Sub(camPos).LenSq()})
		}
		sort.Slice(filtered, func(i, j int) bool { return filtered[i].distSq < filtered[j].distSq })
		if len(filtered) > maxWorldInstances {
			filtered = filtered[:maxWorldInstances]
		}
		totalVerts := 0
		for _, fc := range filtered {
			if totalVerts >= maxWorldVerts {
				break
			}
			inst := worldInsts[fc.idx]
			wq := math3d.IPLQuatToWorldQuat(inst.Rotation)
			basis := math3d.RwQuatToBasis(math3d.RwQuat{X: -wq[0], Y: -wq[1], Z: -wq[2], W: wq[3]})
			txdName := ""
			if def, ok := snap.Game.GetModel(inst.ModelID); ok {
				txdName = def.TxdName
			}
			if dff := globalCache.getDff(snap.Game, inst.ModelID); dff != nil {
				geoms := dff.PosedGeometries(nil, 0, true)
				for _, g := range geoms {
					totalVerts += len(g.Positions)
				}
				appendGeomsDrawCalls(&calls, geoms, txdName, inst.Position, basis, nil, snap.Game, false)
			} else if col, ok := snap.Game.GetCollision(inst.ModelID); ok {
				calls = append(calls, buildColOverlay(col, inst.Position, basis, [4]float64{0.6, 0.62, 0.65, 1}))
			}
			if snap.ShowCollision {
				if col, ok := snap.Game.GetCollision(inst.ModelID); ok {
					calls = append(calls, buildColOverlay(col, inst.Position, basis, [4]float64{0.18, 0.92, 0.35, 0.28}))
				}
			}
		}
	}

	// Render placed elements.
	fwd := camTgt.Sub(camPos).Normalize()
	if fwd.LenSq() < 1e-6 {
		fwd = math3d.Vec3{Y: 1}
	}
	bbRight := fwd.Cross(math3d.Vec3{Z: 1}).Normalize()
	if bbRight.LenSq() < 1e-6 {
		bbRight = math3d.Vec3{X: 1}
	}

	for i := range snap.Objects {
		o := &snap.Objects[i]
		basis := math3d.RotationDegreesToBasis(o.Rotation)
		switch o.Kind {
		case scene.KindLabel:
			txt := o.Extra["text"]
			if txt == "" && o.Label != nil {
				txt = *o.Label
			}
			if txt == "" {
				txt = "Label"
			}
			rgba := RenderTextRGBA(txt, 384, 128, 0xFFFFFFFF, 0x99101620, 1, true, true)
			tex := &gta.DecodedTexture{Name: "label", Width: 384, Height: 128, RGBA: rgba}
			c := o.Position.Add(math3d.Vec3{Z: 0.35})
			hw, hh := 1.2, 0.4
			calls = append(calls, drawCall{
				tex: tex, translucent: true,
				verts: []vertex{
					{pos: c.Sub(bbRight.Scale(hw)).Add(math3d.Vec3{Z: hh}), normal: math3d.Vec3{Z: 1}, u: 0, v: 0, color: [4]float64{1, 1, 1, 1}, unlit: true},
					{pos: c.Add(bbRight.Scale(hw)).Add(math3d.Vec3{Z: hh}), normal: math3d.Vec3{Z: 1}, u: 1, v: 0, color: [4]float64{1, 1, 1, 1}, unlit: true},
					{pos: c.Add(bbRight.Scale(hw)).Sub(math3d.Vec3{Z: hh}), normal: math3d.Vec3{Z: 1}, u: 1, v: 1, color: [4]float64{1, 1, 1, 1}, unlit: true},
					{pos: c.Sub(bbRight.Scale(hw)).Sub(math3d.Vec3{Z: hh}), normal: math3d.Vec3{Z: 1}, u: 0, v: 1, color: [4]float64{1, 1, 1, 1}, unlit: true},
				},
				indices: []uint32{0, 1, 2, 0, 2, 3},
			})
		case scene.KindCheckpoint:
			rad := 3.0
			if v, err := strconv.ParseFloat(o.Extra["size"], 64); err == nil {
				rad = math3d.Clamp(v, 0.4, 25.0)
			}
			calls = append(calls, buildCylinderDrawCall(o.Position, rad, 2.6, 24, [4]float64{0.95, 0.18, 0.18, 0.45}))
		case scene.KindGangzone:
			minX := parseF64Fallback(o.Extra["min_x"], o.Position.X-10)
			minY := parseF64Fallback(o.Extra["min_y"], o.Position.Y-10)
			maxX := parseF64Fallback(o.Extra["max_x"], o.Position.X+10)
			maxY := parseF64Fallback(o.Extra["max_y"], o.Position.Y+10)
			calls = append(calls, buildBoxDrawCall(
				math3d.Vec3{X: minX, Y: minY, Z: o.Position.Z - 0.25},
				math3d.Vec3{X: maxX, Y: maxY, Z: o.Position.Z + 1.2},
				math3d.Vec3{}, math3d.Basis3{Right: math3d.Vec3{X: 1}, Up: math3d.Vec3{Y: 1}, At: math3d.Vec3{Z: 1}},
				[4]float64{0.95, 0.35, 0.15, 0.32}, true, true,
			))
		case scene.KindMapicon:
			calls = append(calls, buildBoxDrawCall(
				math3d.Vec3{X: -0.4, Y: -0.4, Z: 0}, math3d.Vec3{X: 0.4, Y: 0.4, Z: 1.1},
				o.Position, basis, [4]float64{1.0, 0.85, 0.15, 1.0}, true, false,
			))
		default:
			isLight := o.Kind == scene.KindObject && ((o.ModelID >= 19281 && o.ModelID <= 19284) || (o.ModelID >= 19295 && o.ModelID <= 19298))
			if dff := globalCache.getDff(snap.Game, o.ModelID); dff != nil {
				var anim *gta.IfpAnimation
				if lib, name := o.Extra["anim_lib"], o.Extra["anim_name"]; lib != "" && name != "" && snap.Game != nil {
					anim, _ = snap.Game.LoadAnimation(lib, name)
				}
				tSec := float32(parseF64Fallback(o.Extra["anim_time"], 0))
				geoms := dff.PosedGeometries(anim, tSec, true)
				txd := ""
				if snap.Game != nil {
					if def, ok := snap.Game.GetModel(o.ModelID); ok {
						txd = def.TxdName
					}
				}
				appendGeomsDrawCalls(&calls, geoms, txd, o.Position, basis, o.Materials, snap.Game, isLight)
			} else {
				bmin, bmax := math3d.Vec3{X: -0.5, Y: -0.5, Z: -0.5}, math3d.Vec3{X: 0.5, Y: 0.5, Z: 0.5}
				if snap.Game != nil {
					if col, ok := snap.Game.GetCollision(o.ModelID); ok {
						bmin, bmax = col.BoundsMin, col.BoundsMax
					}
				}
				calls = append(calls, buildBoxDrawCall(bmin, bmax, o.Position, basis, [4]float64{0.35, 0.65, 0.95, 1.0}, isLight, false))
			}
			if snap.ShowCollision && snap.Game != nil {
				if col, ok := snap.Game.GetCollision(o.ModelID); ok {
					calls = append(calls, buildColOverlay(col, o.Position, basis, [4]float64{0.25, 0.85, 1.0, 0.35}))
				}
			}
		}
	}

	hour := float64(snap.Hour) + float64(snap.Minute)/60.0
	return rasterizeScene(width, height, cam, calls, hour, false)
}

// RenderAssetPreviewRGBA renders a studio turntable preview PNG of a single model.
func RenderAssetPreviewRGBA(gm *gta.GameMount, modelID int32, angleRad float64, size int) []byte {
	size = max(min(size, 1024), 64)
	globalCache.syncEpoch(gm)
	var calls []drawCall
	bmin, bmax := math3d.Vec3{X: -0.6, Y: -0.6, Z: -0.6}, math3d.Vec3{X: 0.6, Y: 0.6, Z: 0.6}
	idBasis := math3d.Basis3{Right: math3d.Vec3{X: 1}, Up: math3d.Vec3{Y: 1}, At: math3d.Vec3{Z: 1}}

	if dff := globalCache.getDff(gm, modelID); dff != nil {
		geoms := dff.PosedGeometries(nil, 0, true)
		hasVert := false
		for _, g := range geoms {
			for _, p := range g.Positions {
				v := math3d.Vec3{X: float64(p[0]), Y: float64(p[1]), Z: float64(p[2])}
				if !hasVert {
					bmin, bmax, hasVert = v, v, true
				} else {
					bmin = math3d.Vec3{X: min(bmin.X, v.X), Y: min(bmin.Y, v.Y), Z: min(bmin.Z, v.Z)}
					bmax = math3d.Vec3{X: max(bmax.X, v.X), Y: max(bmax.Y, v.Y), Z: max(bmax.Z, v.Z)}
				}
			}
		}
		txd := ""
		if def, ok := gm.GetModel(modelID); ok {
			txd = def.TxdName
		}
		appendGeomsDrawCalls(&calls, geoms, txd, math3d.Vec3{}, idBasis, nil, gm, false)
	} else {
		calls = append(calls, buildBoxDrawCall(bmin, bmax, math3d.Vec3{}, idBasis, [4]float64{0.35, 0.65, 0.95, 1.0}, false, false))
	}

	center := bmin.Add(bmax).Scale(0.5)
	radius := max(bmax.Sub(bmin).Len()*0.5, 0.5)
	// Studio floor disc at minZ - 0.01
	floorDC := drawCall{}
	floorZ := bmin.Z - 0.01
	floorR := radius * 1.4
	floorDC.verts = append(floorDC.verts, vertex{pos: math3d.Vec3{X: center.X, Y: center.Y, Z: floorZ}, normal: math3d.Vec3{Z: 1}, color: [4]float64{0.18, 0.21, 0.26, 1}})
	for i := 0; i <= 28; i++ {
		a := float64(i) * 2 * math.Pi / 28.0
		floorDC.verts = append(floorDC.verts, vertex{
			pos:    math3d.Vec3{X: center.X + math.Cos(a)*floorR, Y: center.Y + math.Sin(a)*floorR, Z: floorZ},
			normal: math3d.Vec3{Z: 1}, color: [4]float64{0.12, 0.14, 0.19, 1},
		})
		if i > 0 {
			floorDC.indices = append(floorDC.indices, 0, uint32(i), uint32(i+1))
		}
	}
	calls = append(calls, floorDC)

	dist := max(radius*2.45, 1.2)
	const elev = 0.36
	camPos := math3d.Vec3{
		X: center.X + math.Cos(elev)*math.Cos(angleRad)*dist,
		Y: center.Y + math.Cos(elev)*math.Sin(angleRad)*dist,
		Z: center.Z + math.Sin(elev)*dist,
	}
	return rasterizeScene(size, size, CameraPose{
		Position: camPos.Array(), Target: center.Array(), Up: [3]float64{0, 0, 1}, FovDeg: 45.0,
	}, calls, 12.0, true)
}

func parseF64Fallback(s string, def float64) float64 {
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return def
}
