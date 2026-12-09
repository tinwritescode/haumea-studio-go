package gta

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
)

var (
	ErrColEOF   = errors.New("unexpected EOF in COL data")
	ErrColMagic = errors.New("invalid COL magic")
)

type ColSphere struct {
	Center math3d.Vec3 `json:"center"`
	Radius float64     `json:"radius"`
}

type ColBox struct {
	Min math3d.Vec3 `json:"min"`
	Max math3d.Vec3 `json:"max"`
}

type ColModel struct {
	Name         string        `json:"name"`
	ModelID      int32         `json:"model_id"`
	BoundsMin    math3d.Vec3   `json:"bounds_min"`
	BoundsMax    math3d.Vec3   `json:"bounds_max"`
	BoundsCenter math3d.Vec3   `json:"bounds_center"`
	BoundsRadius float64       `json:"bounds_radius"`
	Spheres      []ColSphere   `json:"spheres"`
	Boxes        []ColBox      `json:"boxes"`
	Vertices     []math3d.Vec3 `json:"vertices"`
	Faces        [][3]int      `json:"faces"`
}

type RayHit struct {
	T      float64
	Point  math3d.Vec3
	Normal math3d.Vec3
}

func (c *ColModel) GroundOffset() float64 { return -c.BoundsMin.Z }

// ParseColArchive parses one or more concatenated COLL/COL2/COL3/COL4 records.
func ParseColArchive(b []byte) ([]ColModel, error) {
	var out []ColModel
	pos := 0
	for pos+8 <= len(b) {
		magic := string(b[pos : pos+4])
		if magic == "\x00\x00\x00\x00" {
			break
		}
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		bodyStart := pos + 8
		bodyEnd := min(bodyStart+size, len(b))
		body := b[bodyStart:bodyEnd]
		pos = bodyEnd
		var (
			m   ColModel
			err error
		)
		switch magic {
		case "COLL":
			m, err = parseCol1(body)
		case "COL2", "COL3", "COL4":
			m, err = parseCol234(body)
		default:
			return nil, fmt.Errorf("%w: %q", ErrColMagic, magic)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func readF32(b []byte, off int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[off : off+4])))
}

func readVec3F32(b []byte, off int) math3d.Vec3 {
	return math3d.Vec3{X: readF32(b, off), Y: readF32(b, off+4), Z: readF32(b, off+8)}
}

func parseCol1(b []byte) (ColModel, error) {
	if len(b) < 64 {
		return ColModel{}, ErrColEOF
	}
	m := ColModel{
		Name:         readCStr(b[0:22]),
		ModelID:      int32(binary.LittleEndian.Uint16(b[22:24])),
		BoundsRadius: readF32(b, 24),
		BoundsCenter: readVec3F32(b, 28),
		BoundsMin:    readVec3F32(b, 40),
		BoundsMax:    readVec3F32(b, 52),
	}
	cur := 64
	readCount := func() (int, bool) {
		if cur+4 > len(b) {
			return 0, false
		}
		n := int(binary.LittleEndian.Uint32(b[cur : cur+4]))
		cur += 4
		return n, true
	}

	if n, ok := readCount(); ok && n > 0 {
		avail := min(n, (len(b)-cur)/20)
		m.Spheres = make([]ColSphere, 0, avail)
		for i := 0; i < avail; i++ {
			m.Spheres = append(m.Spheres, ColSphere{Radius: readF32(b, cur), Center: readVec3F32(b, cur+4)})
			cur += 20
		}
	}
	if n, ok := readCount(); ok && n > 0 {
		cur += min(n*24, len(b)-cur)
	}
	if n, ok := readCount(); ok && n > 0 {
		avail := min(n, (len(b)-cur)/28)
		m.Boxes = make([]ColBox, 0, avail)
		for i := 0; i < avail; i++ {
			m.Boxes = append(m.Boxes, ColBox{Min: readVec3F32(b, cur), Max: readVec3F32(b, cur+12)})
			cur += 28
		}
	}
	if n, ok := readCount(); ok && n > 0 {
		avail := min(n, (len(b)-cur)/12)
		m.Vertices = make([]math3d.Vec3, 0, avail)
		for i := 0; i < avail; i++ {
			m.Vertices = append(m.Vertices, readVec3F32(b, cur))
			cur += 12
		}
	}
	if n, ok := readCount(); ok && n > 0 {
		avail := min(n, (len(b)-cur)/16)
		m.Faces = make([][3]int, 0, avail)
		for i := 0; i < avail; i++ {
			a := int(binary.LittleEndian.Uint32(b[cur : cur+4]))
			bIdx := int(binary.LittleEndian.Uint32(b[cur+4 : cur+8]))
			c := int(binary.LittleEndian.Uint32(b[cur+8 : cur+12]))
			m.Faces = append(m.Faces, [3]int{a, bIdx, c})
			cur += 16
		}
	}
	return m, nil
}

func parseCol234(b []byte) (ColModel, error) {
	if len(b) < 100 {
		return ColModel{}, ErrColEOF
	}
	m := ColModel{
		Name:         readCStr(b[0:22]),
		ModelID:      int32(binary.LittleEndian.Uint16(b[22:24])),
		BoundsMin:    readVec3F32(b, 24),
		BoundsMax:    readVec3F32(b, 36),
		BoundsCenter: readVec3F32(b, 48),
		BoundsRadius: readF32(b, 60),
	}
	numSpheres := int(binary.LittleEndian.Uint16(b[64:66]))
	numBoxes := int(binary.LittleEndian.Uint16(b[66:68]))
	numFaces := int(binary.LittleEndian.Uint16(b[68:70]))
	sphOff := int(binary.LittleEndian.Uint32(b[76:80])) - 4
	boxOff := int(binary.LittleEndian.Uint32(b[80:84])) - 4
	vrtOff := int(binary.LittleEndian.Uint32(b[88:92])) - 4
	facOff := int(binary.LittleEndian.Uint32(b[92:96])) - 4

	if numSpheres > 0 && sphOff >= 0 && sphOff < len(b) {
		cnt := min(numSpheres, (len(b)-sphOff)/20)
		m.Spheres = make([]ColSphere, 0, cnt)
		for i := 0; i < cnt; i++ {
			o := sphOff + i*20
			m.Spheres = append(m.Spheres, ColSphere{Center: readVec3F32(b, o), Radius: readF32(b, o+12)})
		}
	}
	if numBoxes > 0 && boxOff >= 0 && boxOff < len(b) {
		cnt := min(numBoxes, (len(b)-boxOff)/28)
		m.Boxes = make([]ColBox, 0, cnt)
		for i := 0; i < cnt; i++ {
			o := boxOff + i*28
			m.Boxes = append(m.Boxes, ColBox{Min: readVec3F32(b, o), Max: readVec3F32(b, o+12)})
		}
	}
	maxVertIdx := -1
	if numFaces > 0 && facOff >= 0 && facOff < len(b) {
		cnt := min(numFaces, (len(b)-facOff)/8)
		m.Faces = make([][3]int, 0, cnt)
		for i := 0; i < cnt; i++ {
			o := facOff + i*8
			f := [3]int{
				int(binary.LittleEndian.Uint16(b[o : o+2])),
				int(binary.LittleEndian.Uint16(b[o+2 : o+4])),
				int(binary.LittleEndian.Uint16(b[o+4 : o+6])),
			}
			maxVertIdx = max(maxVertIdx, f[0], f[1], f[2])
			m.Faces = append(m.Faces, f)
		}
	}
	if maxVertIdx >= 0 && vrtOff >= 0 && vrtOff < len(b) {
		cnt := min(maxVertIdx+1, (len(b)-vrtOff)/6)
		m.Vertices = make([]math3d.Vec3, 0, cnt)
		for i := 0; i < cnt; i++ {
			o := vrtOff + i*6
			m.Vertices = append(m.Vertices, math3d.Vec3{
				X: float64(int16(binary.LittleEndian.Uint16(b[o:o+2]))) / 128.0,
				Y: float64(int16(binary.LittleEndian.Uint16(b[o+2:o+4]))) / 128.0,
				Z: float64(int16(binary.LittleEndian.Uint16(b[o+4:o+6]))) / 128.0,
			})
		}
	}
	return m, nil
}

// RayAABB intersects a ray with an axis-aligned bounding box within [0, maxT].
func RayAABB(origin, dir, bmin, bmax math3d.Vec3, maxT float64) (RayHit, bool) {
	tMin, tMax := 0.0, maxT
	var hitNormal math3d.Vec3
	orig := origin.Array()
	d := dir.Array()
	mn := bmin.Array()
	mx := bmax.Array()
	for axis := 0; axis < 3; axis++ {
		if math.Abs(d[axis]) < 1e-12 {
			if orig[axis] < mn[axis] || orig[axis] > mx[axis] {
				return RayHit{}, false
			}
			continue
		}
		inv := 1.0 / d[axis]
		t0 := (mn[axis] - orig[axis]) * inv
		t1 := (mx[axis] - orig[axis]) * inv
		nSign := -1.0
		if t0 > t1 {
			t0, t1 = t1, t0
			nSign = 1.0
		}
		if t0 > tMin {
			tMin = t0
			var n [3]float64
			n[axis] = nSign
			hitNormal = math3d.Vec3FromArray(n)
		}
		if t1 < tMax {
			tMax = t1
		}
		if tMax < tMin {
			return RayHit{}, false
		}
	}
	if hitNormal == (math3d.Vec3{}) {
		hitNormal = dir.Scale(-1).Normalize()
	}
	return RayHit{T: tMin, Point: origin.Add(dir.Scale(tMin)), Normal: hitNormal}, true
}

func raySphere(origin, dir math3d.Vec3, s ColSphere, maxT float64) (RayHit, bool) {
	oc := origin.Sub(s.Center)
	a := dir.Dot(dir)
	halfB := oc.Dot(dir)
	c := oc.Dot(oc) - s.Radius*s.Radius
	disc := halfB*halfB - a*c
	if disc < 0 {
		return RayHit{}, false
	}
	sq := math.Sqrt(disc)
	t := (-halfB - sq) / a
	if t < 0 {
		t = (-halfB + sq) / a
	}
	if t < 0 || t > maxT {
		return RayHit{}, false
	}
	pt := origin.Add(dir.Scale(t))
	return RayHit{T: t, Point: pt, Normal: pt.Sub(s.Center).Normalize()}, true
}

func rayTriangle(origin, dir, v0, v1, v2 math3d.Vec3, maxT float64) (RayHit, bool) {
	e1 := v1.Sub(v0)
	e2 := v2.Sub(v0)
	pvec := dir.Cross(e2)
	det := e1.Dot(pvec)
	if math.Abs(det) < 1e-9 {
		return RayHit{}, false
	}
	invDet := 1.0 / det
	tvec := origin.Sub(v0)
	u := tvec.Dot(pvec) * invDet
	if u < 0 || u > 1 {
		return RayHit{}, false
	}
	qvec := tvec.Cross(e1)
	v := dir.Dot(qvec) * invDet
	if v < 0 || u+v > 1 {
		return RayHit{}, false
	}
	t := e2.Dot(qvec) * invDet
	if t < 0 || t > maxT {
		return RayHit{}, false
	}
	return RayHit{T: t, Point: origin.Add(dir.Scale(t)), Normal: e1.Cross(e2).Normalize()}, true
}

// RaycastLocal tests a ray in model-local coordinates against all COL primitives.
func (c *ColModel) RaycastLocal(origin, dir math3d.Vec3, maxT float64) (RayHit, bool) {
	if len(c.Boxes) == 0 && len(c.Spheres) == 0 && len(c.Faces) == 0 {
		return RayHit{}, false
	}
	if _, ok := RayAABB(origin, dir, c.BoundsMin, c.BoundsMax, maxT); !ok {
		return RayHit{}, false
	}
	limit := maxT
	var best RayHit
	found := false
	for _, box := range c.Boxes {
		if h, ok := RayAABB(origin, dir, box.Min, box.Max, limit); ok {
			best, limit, found = h, h.T, true
		}
	}
	for _, sph := range c.Spheres {
		if h, ok := raySphere(origin, dir, sph, limit); ok {
			best, limit, found = h, h.T, true
		}
	}
	for _, f := range c.Faces {
		if f[0] >= len(c.Vertices) || f[1] >= len(c.Vertices) || f[2] >= len(c.Vertices) {
			continue
		}
		if h, ok := rayTriangle(origin, dir, c.Vertices[f[0]], c.Vertices[f[1]], c.Vertices[f[2]], limit); ok {
			best, limit, found = h, h.T, true
		}
	}
	return best, found
}
