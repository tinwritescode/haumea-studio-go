package math3d

import (
	"math"
	"testing"
)

func almostEq(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

func TestVec3Operations(t *testing.T) {
	a := Vec3{1, 2, 3}
	b := Vec3{4, -1, 2}
	if a.Add(b) != (Vec3{5, 1, 5}) {
		t.Fatalf("unexpected Add: %v", a.Add(b))
	}
	if a.Sub(b) != (Vec3{-3, 3, 1}) {
		t.Fatalf("unexpected Sub: %v", a.Sub(b))
	}
	if a.Scale(2) != (Vec3{2, 4, 6}) {
		t.Fatalf("unexpected Scale: %v", a.Scale(2))
	}
	if a.Dot(b) != 8 {
		t.Fatalf("unexpected Dot: %v", a.Dot(b))
	}
	if a.Cross(b) != (Vec3{7, 10, -9}) {
		t.Fatalf("unexpected Cross: %v", a.Cross(b))
	}
	if !almostEq(Vec3{3, 4, 0}.Len(), 5, 1e-9) {
		t.Fatalf("unexpected Len")
	}
	if !almostEq(Vec3{1, 2, 10}.Dist2D(Vec3{4, 6, -5}), 5, 1e-9) {
		t.Fatalf("unexpected Dist2D")
	}
	if n := (Vec3{0, 3, 4}).Normalize(); !almostEq(n.Len(), 1, 1e-9) {
		t.Fatalf("unexpected Normalize: %v", n)
	}
	if (Vec3{}).Normalize() != (Vec3{}) {
		t.Fatalf("expected zero vector on zero Normalize")
	}
	if arr := a.Array(); Vec3FromArray(arr) != a {
		t.Fatalf("Array roundtrip failed")
	}
}

func TestRotationEulerQuatAndBasis(t *testing.T) {
	// Zero / degenerate quaternion normalization.
	if (RwQuat{}).Normalized() != IdentityRwQuat() {
		t.Fatalf("zero quat should normalize to identity")
	}

	// Yaw 90 degrees: RW conjugated quaternion has z = -sqrt(2)/2, w = sqrt(2)/2.
	yaw90 := RotationDegrees{0, 0, 90}
	if yaw90.Array() != [3]float64{0, 0, 90} {
		t.Fatalf("Array mismatch")
	}
	q := RotationDegreesToRwQuat(yaw90)
	if !almostEq(q.Z, -math.Sqrt2/2, 1e-9) || !almostEq(q.W, math.Sqrt2/2, 1e-9) {
		t.Fatalf("unexpected yaw90 RW quat: %+v", q)
	}

	// Cover all 4 matrix-to-quaternion branches and roundtrip basis equivalence.
	cases := []RotationDegrees{
		{0, 0, 0},       // trace > 0
		{180, 0, 0},     // m00 max
		{0, 180, 0},     // m11 max
		{0, 0, 180},     // m22 max
		{25, -40, 135},  // general
		{89.999992, -45.199764, -89.999961}, // gimbal lock +90
		{-90, 30, 60},                       // gimbal lock -90
		{180, 90, 1.4},
	}
	for _, rot := range cases {
		b1 := RotationDegreesToBasis(rot)
		rq := BasisToRwQuat(b1)
		b2 := RwQuatToBasis(rq)
		if !almostEq(b1.Right.Sub(b2.Right).Len(), 0, 1e-9) ||
			!almostEq(b1.Up.Sub(b2.Up).Len(), 0, 1e-9) ||
			!almostEq(b1.At.Sub(b2.At).Len(), 0, 1e-9) {
			t.Fatalf("basis mismatch for %+v: %+v vs %+v", rot, b1, b2)
		}
		back := RwQuatToRotationDegrees(rq)
		b3 := RotationDegreesToBasis(back)
		if !almostEq(b1.Right.Sub(b3.Right).Len(), 0, 1e-6) ||
			!almostEq(b1.Up.Sub(b3.Up).Len(), 0, 1e-6) ||
			!almostEq(b1.At.Sub(b3.At).Len(), 0, 1e-6) {
			t.Fatalf("Euler roundtrip basis mismatch for %+v -> %+v", rot, back)
		}
		v := Vec3{2, -3, 5}
		if b1.LocalToWorld(b1.WorldToLocal(v)).Sub(v).Len() > 1e-9 {
			t.Fatalf("local/world transform not invertible")
		}
	}
}

func TestIPLQuatQuirkAndClamp(t *testing.T) {
	// Positive z heading-only IPL quat.
	qPos := RwQuat{0, 0, math.Sqrt2 / 2, math.Sqrt2 / 2}
	wqPos := IPLQuatToWorldQuat(qPos)
	if !almostEq(wqPos[2], -math.Sqrt2/2, 1e-9) || !almostEq(wqPos[3], math.Sqrt2/2, 1e-9) {
		t.Fatalf("unexpected positive-z IPL quat: %v", wqPos)
	}
	// Negative z heading-only IPL quat.
	qNeg := RwQuat{0, 0, -math.Sqrt2 / 2, math.Sqrt2 / 2}
	wqNeg := IPLQuatToWorldQuat(qNeg)
	if !almostEq(wqNeg[2], math.Sqrt2/2, 1e-9) || !almostEq(wqNeg[3], math.Sqrt2/2, 1e-9) {
		t.Fatalf("unexpected negative-z IPL quat: %v", wqNeg)
	}
	// Full 3D quaternion falls through to ToWorldQuat.
	q3d := RotationDegreesToRwQuat(RotationDegrees{30, 45, 60})
	if IPLQuatToWorldQuat(q3d) != q3d.ToWorldQuat() {
		t.Fatalf("3D IPL quat should use ToWorldQuat")
	}

	if Clamp(-5, 0, 10) != 0 || Clamp(15, 0, 10) != 10 || Clamp(5, 0, 10) != 5 {
		t.Fatalf("Clamp failed")
	}
}
