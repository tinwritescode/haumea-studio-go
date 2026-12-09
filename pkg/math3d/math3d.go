package math3d

import "math"

// Vec3 is a 3D right-handed Z-up world coordinate or direction vector.
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

func (v Vec3) Add(o Vec3) Vec3       { return Vec3{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec3) Sub(o Vec3) Vec3       { return Vec3{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec3) Scale(s float64) Vec3  { return Vec3{v.X * s, v.Y * s, v.Z * s} }
func (v Vec3) Dot(o Vec3) float64    { return v.X*o.X + v.Y*o.Y + v.Z*o.Z }
func (v Vec3) LenSq() float64        { return v.Dot(v) }
func (v Vec3) Len() float64          { return math.Sqrt(v.LenSq()) }
func (v Vec3) Dist2D(o Vec3) float64 { return math.Hypot(v.X-o.X, v.Y-o.Y) }
func (v Vec3) Array() [3]float64     { return [3]float64{v.X, v.Y, v.Z} }

func (v Vec3) Cross(o Vec3) Vec3 {
	return Vec3{
		v.Y*o.Z - v.Z*o.Y,
		v.Z*o.X - v.X*o.Z,
		v.X*o.Y - v.Y*o.X,
	}
}

func (v Vec3) Normalize() Vec3 {
	l := v.Len()
	if l <= 1e-12 {
		return Vec3{}
	}
	return v.Scale(1.0 / l)
}

func Vec3FromArray(a [3]float64) Vec3 { return Vec3{X: a[0], Y: a[1], Z: a[2]} }

// RotationDegrees represents SA-MP Euler angles in degrees with R = Rz * Rx * Ry.
type RotationDegrees struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

func (r RotationDegrees) Array() [3]float64 { return [3]float64{r.X, r.Y, r.Z} }

// RwQuat is a RenderWare conjugated quaternion (x, y, z, w).
type RwQuat struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
	W float64 `json:"w"`
}

func IdentityRwQuat() RwQuat { return RwQuat{W: 1} }

func (q RwQuat) Normalized() RwQuat {
	l := math.Sqrt(q.X*q.X + q.Y*q.Y + q.Z*q.Z + q.W*q.W)
	if l <= 1e-12 {
		return IdentityRwQuat()
	}
	return RwQuat{q.X / l, q.Y / l, q.Z / l, q.W / l}
}

// ToWorldQuat returns the unconjugated world quaternion [-x, -y, -z, w].
func (q RwQuat) ToWorldQuat() [4]float64 {
	n := q.Normalized()
	return [4]float64{-n.X, -n.Y, -n.Z, n.W}
}

// Basis3 stores orthonormal column vectors [right, up, at] in right-handed Z-up space.
type Basis3 struct {
	Right Vec3
	Up    Vec3
	At    Vec3
}

func (b Basis3) WorldToLocal(v Vec3) Vec3 {
	return Vec3{X: v.Dot(b.Right), Y: v.Dot(b.Up), Z: v.Dot(b.At)}
}

func (b Basis3) LocalToWorld(v Vec3) Vec3 {
	return b.Right.Scale(v.X).Add(b.Up.Scale(v.Y)).Add(b.At.Scale(v.Z))
}

const degToRad = math.Pi / 180.0
const radToDeg = 180.0 / math.Pi

// RotationDegreesToBasis computes the exact SA-MP Euler rotation basis R = Rz * Rx * Ry.
func RotationDegreesToBasis(rot RotationDegrees) Basis3 {
	sx, cx := math.Sincos(rot.X * degToRad)
	sy, cy := math.Sincos(rot.Y * degToRad)
	sz, cz := math.Sincos(rot.Z * degToRad)
	return Basis3{
		Right: Vec3{cz*cy - sz*sx*sy, cz*sx*sy + sz*cy, -sy * cx},
		Up:    Vec3{-sz * cx, cz * cx, sx},
		At:    Vec3{sz*sx*cy + cz*sy, sz*sy - cz*sx*cy, cy * cx},
	}
}

// BasisToRwQuat converts a rotation basis into a normalized RenderWare conjugated quaternion.
func BasisToRwQuat(b Basis3) RwQuat {
	m00, m01, m02 := b.Right.X, b.Up.X, b.At.X
	m10, m11, m12 := b.Right.Y, b.Up.Y, b.At.Y
	m20, m21, m22 := b.Right.Z, b.Up.Z, b.At.Z
	trace := m00 + m11 + m22
	var x, y, z, w float64
	switch {
	case trace > 0:
		s := math.Sqrt(trace+1.0) * 2.0
		x, y, z, w = (m21-m12)/s, (m02-m20)/s, (m10-m01)/s, 0.25*s
	case m00 > m11 && m00 > m22:
		s := math.Sqrt(1.0+m00-m11-m22) * 2.0
		x, y, z, w = 0.25*s, (m01+m10)/s, (m02+m20)/s, (m21-m12)/s
	case m11 > m22:
		s := math.Sqrt(1.0+m11-m00-m22) * 2.0
		x, y, z, w = (m01+m10)/s, 0.25*s, (m12+m21)/s, (m02-m20)/s
	default:
		s := math.Sqrt(1.0+m22-m00-m11) * 2.0
		x, y, z, w = (m02+m20)/s, (m12+m21)/s, 0.25*s, (m10-m01)/s
	}
	return RwQuat{X: -x, Y: -y, Z: -z, W: w}.Normalized()
}

// RotationDegreesToRwQuat converts SA-MP Euler degrees directly to a RenderWare quaternion.
func RotationDegreesToRwQuat(rot RotationDegrees) RwQuat {
	return BasisToRwQuat(RotationDegreesToBasis(rot))
}

// RwQuatToBasis converts a RenderWare conjugated quaternion to a world basis.
func RwQuatToBasis(q RwQuat) Basis3 {
	wq := q.ToWorldQuat()
	x, y, z, w := wq[0], wq[1], wq[2], wq[3]
	xx, yy, zz := x*x, y*y, z*z
	xy, xz, yz := x*y, x*z, y*z
	wx, wy, wz := w*x, w*y, w*z
	return Basis3{
		Right: Vec3{1.0 - 2.0*(yy+zz), 2.0 * (xy + wz), 2.0 * (xz - wy)},
		Up:    Vec3{2.0 * (xy - wz), 1.0 - 2.0*(xx+zz), 2.0 * (yz + wx)},
		At:    Vec3{2.0 * (xz + wy), 2.0 * (yz - wx), 1.0 - 2.0*(xx+yy)},
	}
}

// RwQuatToRotationDegrees extracts SA-MP Euler angles (degrees) from a RenderWare quaternion.
func RwQuatToRotationDegrees(q RwQuat) RotationDegrees {
	b := RwQuatToBasis(q)
	sinX := Clamp(b.Up.Z, -1.0, 1.0)
	rx := math.Asin(sinX)
	var ry, rz float64
	if math.Abs(sinX) < 0.99999 {
		ry = math.Atan2(-b.Right.Z, b.At.Z)
		rz = math.Atan2(-b.Up.X, b.Up.Y)
	} else {
		ry = 0.0
		rz = math.Atan2(b.Right.Y, b.Right.X)
	}
	return RotationDegrees{X: rx * radToDeg, Y: ry * radToDeg, Z: rz * radToDeg}
}

// IPLQuatToWorldQuat handles GTA SA's IPL heading-only quaternion quirk.
func IPLQuatToWorldQuat(q RwQuat) [4]float64 {
	if math.Abs(q.X) <= 0.05 && math.Abs(q.Y) <= 0.05 {
		sign := -2.0
		if q.Z < 0.0 {
			sign = 2.0
		}
		heading := math.Acos(Clamp(q.W, -1.0, 1.0)) * sign
		s, c := math.Sincos(heading * 0.5)
		return [4]float64{0, 0, s, c}
	}
	return q.ToWorldQuat()
}

// Clamp restricts v to [lo, hi].
func Clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
