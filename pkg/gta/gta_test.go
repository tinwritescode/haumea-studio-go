package gta

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

func putChunk(kind uint32, ver uint32, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, kind)
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(payload)))
	_ = binary.Write(&b, binary.LittleEndian, ver)
	b.Write(payload)
	return b.Bytes()
}

func makeVer2Img(files map[string][]byte) []byte {
	type item struct {
		name string
		data []byte
		off  uint32
		sz   uint16
	}
	var items []item
	// Header fits in 1 sector when count <= 63
	curSec := uint32(1)
	for name, data := range files {
		secs := uint16((len(data) + SectorSize - 1) / SectorSize)
		if secs == 0 {
			secs = 1
		}
		items = append(items, item{name: name, data: data, off: curSec, sz: secs})
		curSec += uint32(secs)
	}
	total := make([]byte, int(curSec)*SectorSize)
	copy(total[0:4], "VER2")
	binary.LittleEndian.PutUint32(total[4:8], uint32(len(items)))
	for i, it := range items {
		o := 8 + i*32
		binary.LittleEndian.PutUint32(total[o:o+4], it.off)
		binary.LittleEndian.PutUint16(total[o+4:o+6], it.sz)
		copy(total[o+8:o+32], it.name)
		copy(total[int(it.off)*SectorSize:], it.data)
	}
	return total
}

func TestIMGFormatsAndErrors(t *testing.T) {
	// Invalid header & OOM count guard.
	if _, err := ParseImgBytes([]byte("BAD")); err != ErrInvalidImgHeader {
		t.Fatalf("expected ErrInvalidImgHeader, got %v", err)
	}
	oom := make([]byte, 8)
	copy(oom[:4], "VER2")
	binary.LittleEndian.PutUint32(oom[4:8], 0xFFFFFFFF)
	if _, err := ParseImgBytes(oom); err != ErrImgOutOfBounds {
		t.Fatalf("expected ErrImgOutOfBounds, got %v", err)
	}

	// VER2 with archive_size fallback, out-of-bounds entry, miniLZO entry, and normal entry.
	buf := make([]byte, SectorSize*3)
	copy(buf[:4], "VER2")
	binary.LittleEndian.PutUint32(buf[4:8], 3)
	// entry 0: normal using archive_size (stream_size == 0)
	binary.LittleEndian.PutUint32(buf[8:12], 1)
	binary.LittleEndian.PutUint16(buf[12:14], 0)
	binary.LittleEndian.PutUint16(buf[14:16], 1)
	copy(buf[16:40], "ok.txt")
	copy(buf[SectorSize:], "hello")
	// entry 1: miniLZO compressed
	binary.LittleEndian.PutUint32(buf[40:44], 2)
	binary.LittleEndian.PutUint16(buf[44:46], 1)
	copy(buf[48:72], "comp.dff")
	binary.LittleEndian.PutUint32(buf[SectorSize*2:], miniLZOMagic)
	// entry 2: out of bounds + full 24-byte non-null name
	binary.LittleEndian.PutUint32(buf[72:76], 99)
	binary.LittleEndian.PutUint16(buf[76:78], 1)
	copy(buf[80:104], "123456789012345678901234")

	arch, err := ParseImgBytes(buf)
	if err != nil || len(arch.Entries()) != 3 {
		t.Fatalf("ParseImgBytes failed: %v", err)
	}
	if b, err := arch.Get("OK.TXT"); err != nil || string(b[:5]) != "hello" {
		t.Fatalf("Get ok.txt failed: %v", err)
	}
	if b, err := arch.Get("missing.txt"); err != nil || b != nil {
		t.Fatalf("Get missing should return nil, nil")
	}
	if _, err := arch.Get("comp.dff"); err != ErrUnsupportedCompression {
		t.Fatalf("expected ErrUnsupportedCompression, got %v", err)
	}
	if _, err := arch.Get("123456789012345678901234"); err != ErrImgOutOfBounds {
		t.Fatalf("expected ErrImgOutOfBounds, got %v", err)
	}

	// OpenImgArchive: missing file, VER2 file, v1 + .dir, and v1 missing .dir.
	tmp := t.TempDir()
	if _, err := OpenImgArchive(filepath.Join(tmp, "nope.img")); err == nil {
		t.Fatalf("expected error on missing file")
	}
	v2Path := filepath.Join(tmp, "v2.img")
	_ = os.WriteFile(v2Path, buf, 0o600)
	if _, err := OpenImgArchive(v2Path); err != nil {
		t.Fatalf("OpenImgArchive v2 failed: %v", err)
	}
	v1Img := filepath.Join(tmp, "v1.img")
	_ = os.WriteFile(v1Img, make([]byte, SectorSize), 0o600)
	if _, err := OpenImgArchive(v1Img); err == nil {
		t.Fatalf("expected error when .dir missing")
	}
	dirBytes := make([]byte, 32)
	binary.LittleEndian.PutUint32(dirBytes[0:4], 0)
	binary.LittleEndian.PutUint32(dirBytes[4:8], 1)
	copy(dirBytes[8:32], "entry.dat")
	_ = os.WriteFile(filepath.Join(tmp, "v1.dir"), dirBytes, 0o600)
	v1Arch, err := OpenImgArchive(v1Img)
	if err != nil {
		t.Fatalf("OpenImgArchive v1 failed: %v", err)
	}
	if b, err := v1Arch.Get("entry.dat"); err != nil || len(b) != SectorSize {
		t.Fatalf("v1 Get failed: %v", err)
	}
}

func TestIDEAndIPLParsers(t *testing.T) {
	ideSrc := `
# comment
objs
100, crate, crate_txd, 300.0, 0
101, multi, multi_txd, 2, 150.0, 200.0, 128
bad, id, txd, 100, 0
short, line
end
tobj
102, lamp, lamp_txd, 100.0, 4, 20, 6
end
anim
103, flag, flag_txd, flag_anim, 80.0, 1
end
cars
411, infernus, infernus
end
peds
105, fam1, fam1
end
txdp
child_txd, parent_txd
end
2dfx
ignored, line
end
`
	ide := ParseIDE(ideSrc)
	if len(ide.Models) != 6 || len(ide.TxdParents) != 1 {
		t.Fatalf("unexpected IDE parse: %+v", ide)
	}
	for _, m := range ide.Models {
		if _, err := json.Marshal(m); err != nil {
			t.Fatal(err)
		}
	}
	// Cover default float/uint fallback.
	if parseFloat32Or("bad", 99) != 99 || parseUint32Or("bad", 7) != 7 {
		t.Fatalf("fallback helpers failed")
	}

	iplSrc := `
# header
other
ignored
end
inst
100, crate, 0, 1.0, 2.0, 3.0, 0.0, 0.0, 0.0, 1.0, 5
101, bad, x, 1, 2, 3, 0, 0, 0, 1
short, line
end
enex
1, 2, 3, 0, 1, 1, 1, 10.0, 20.0, 30.0, 90.0, 1, 0, "AMMUN1", 0
bad, 2, 3, 0, 1, 1, 1, x, 20, 30, 90, 1, 0, "BAD"
short
end
`
	insts := ParseTextIPL(iplSrc)
	if len(insts) != 1 || insts[0].LodIndex != 5 {
		t.Fatalf("ParseTextIPL failed: %+v", insts)
	}
	enex := ParseIPLEnex(iplSrc, 3)
	if len(enex) != 1 || enex[0].Index != 3 || enex[0].Key != "AMMUN1" {
		t.Fatalf("ParseIPLEnex failed: %+v", enex)
	}

	// Binary IPL valid + invalid cases.
	if _, err := ParseBinaryIPL([]byte("nope")); err != ErrInvalidBinaryIPL {
		t.Fatalf("expected ErrInvalidBinaryIPL")
	}
	badBnry := make([]byte, 32)
	copy(badBnry[:4], "bnry")
	binary.LittleEndian.PutUint32(badBnry[4:8], 10)
	binary.LittleEndian.PutUint32(badBnry[0x1C:0x20], 32)
	if _, err := ParseBinaryIPL(badBnry); err != ErrInvalidBinaryIPL {
		t.Fatalf("expected ErrInvalidBinaryIPL on truncated")
	}
	okBnry := make([]byte, 72)
	copy(okBnry[:4], "bnry")
	binary.LittleEndian.PutUint32(okBnry[4:8], 1)
	binary.LittleEndian.PutUint32(okBnry[0x1C:0x20], 32)
	binary.LittleEndian.PutUint32(okBnry[32:36], math.Float32bits(10))
	binary.LittleEndian.PutUint32(okBnry[56:60], math.Float32bits(1))
	binary.LittleEndian.PutUint32(okBnry[60:64], 4206)
	binary.LittleEndian.PutUint32(okBnry[64:68], 0)
	binary.LittleEndian.PutUint32(okBnry[68:72], 0xFFFFFFFF)
	binInsts, err := ParseBinaryIPL(okBnry)
	if err != nil || len(binInsts) != 1 || binInsts[0].ModelID != 4206 || binInsts[0].LodIndex != -1 {
		t.Fatalf("ParseBinaryIPL failed: %+v %v", binInsts, err)
	}
}

func makeCol1Record(name string, modelID uint16, withLines bool) []byte {
	var body bytes.Buffer
	var nameBuf [22]byte
	copy(nameBuf[:], name)
	body.Write(nameBuf[:])
	_ = binary.Write(&body, binary.LittleEndian, modelID)
	_ = binary.Write(&body, binary.LittleEndian, float32(5))                           // radius
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{0, 0, 0})                  // center
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{-2, -2, -2})               // min
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{2, 2, 2})                  // max
	_ = binary.Write(&body, binary.LittleEndian, uint32(1))                            // 1 sphere
	_ = binary.Write(&body, binary.LittleEndian, float32(0.5))                         // r
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{1, 0, 0})                  // center
	_ = binary.Write(&body, binary.LittleEndian, uint32(0))                            // surf
	if withLines {
		_ = binary.Write(&body, binary.LittleEndian, uint32(1))
		body.Write(make([]byte, 24))
	} else {
		_ = binary.Write(&body, binary.LittleEndian, uint32(0))
	}
	_ = binary.Write(&body, binary.LittleEndian, uint32(1))              // 1 box
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{-1, -1, -1}) // min
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{1, 1, 1})    // max
	_ = binary.Write(&body, binary.LittleEndian, uint32(0))              // surf
	_ = binary.Write(&body, binary.LittleEndian, uint32(3))              // 3 verts
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{-1, -1, 1.5})
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{1, -1, 1.5})
	_ = binary.Write(&body, binary.LittleEndian, [3]float32{0, 1, 1.5})
	_ = binary.Write(&body, binary.LittleEndian, uint32(2)) // 2 faces (1 valid, 1 out-of-bounds idx)
	_ = binary.Write(&body, binary.LittleEndian, [4]uint32{0, 1, 2, 0})
	_ = binary.Write(&body, binary.LittleEndian, [4]uint32{0, 1, 99, 0})

	var out bytes.Buffer
	out.WriteString("COLL")
	_ = binary.Write(&out, binary.LittleEndian, uint32(body.Len()))
	out.Write(body.Bytes())
	return out.Bytes()
}

func makeCol3Record(name string, modelID uint16) []byte {
	body := make([]byte, 100)
	copy(body[0:22], name)
	binary.LittleEndian.PutUint16(body[22:24], modelID)
	putVec := func(off int, v [3]float32) {
		binary.LittleEndian.PutUint32(body[off:], math.Float32bits(v[0]))
		binary.LittleEndian.PutUint32(body[off+4:], math.Float32bits(v[1]))
		binary.LittleEndian.PutUint32(body[off+8:], math.Float32bits(v[2]))
	}
	putVec(24, [3]float32{-2, -2, -1})
	putVec(36, [3]float32{2, 2, 2})
	putVec(48, [3]float32{0, 0, 0.5})
	binary.LittleEndian.PutUint32(body[60:64], math.Float32bits(3))
	binary.LittleEndian.PutUint16(body[64:66], 1) // spheres
	binary.LittleEndian.PutUint16(body[66:68], 1) // boxes
	binary.LittleEndian.PutUint16(body[68:70], 1) // faces
	// Offsets (+4 relative to size field)
	sphOff := uint32(100)
	boxOff := sphOff + 20
	vrtOff := boxOff + 28
	facOff := vrtOff + 18
	binary.LittleEndian.PutUint32(body[76:80], sphOff+4)
	binary.LittleEndian.PutUint32(body[80:84], boxOff+4)
	binary.LittleEndian.PutUint32(body[88:92], vrtOff+4)
	binary.LittleEndian.PutUint32(body[92:96], facOff+4)

	var extra bytes.Buffer
	// 1 sphere (center then radius)
	_ = binary.Write(&extra, binary.LittleEndian, [3]float32{0, 0, 0})
	_ = binary.Write(&extra, binary.LittleEndian, float32(0.5))
	_ = binary.Write(&extra, binary.LittleEndian, uint32(0))
	// 1 box
	_ = binary.Write(&extra, binary.LittleEndian, [3]float32{-1, -1, -1})
	_ = binary.Write(&extra, binary.LittleEndian, [3]float32{1, 1, 1})
	_ = binary.Write(&extra, binary.LittleEndian, uint32(0))
	// 3 vertices (i16 * 128)
	_ = binary.Write(&extra, binary.LittleEndian, [3]int16{-128, -128, 128})
	_ = binary.Write(&extra, binary.LittleEndian, [3]int16{128, -128, 128})
	_ = binary.Write(&extra, binary.LittleEndian, [3]int16{0, 128, 128})
	// 1 face
	_ = binary.Write(&extra, binary.LittleEndian, [4]uint16{0, 1, 2, 0})

	body = append(body, extra.Bytes()...)
	var out bytes.Buffer
	out.WriteString("COL3")
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(body)))
	out.Write(body)
	return out.Bytes()
}

func TestCOLParsingAndRaycast(t *testing.T) {
	col1 := makeCol1Record("box1", 100, true)
	col3 := makeCol3Record("box3", 200)
	archive := append(append(col1, col3...), make([]byte, 8)...) // zero terminator
	cols, err := ParseColArchive(archive)
	if err != nil || len(cols) != 2 {
		t.Fatalf("ParseColArchive failed: %v len=%d", err, len(cols))
	}
	if cols[0].GroundOffset() != 2.0 || cols[1].GroundOffset() != 1.0 {
		t.Fatalf("unexpected GroundOffset")
	}

	// Raycast hits face at z=1.5, sphere, and box; also miss cases.
	if h, ok := cols[0].RaycastLocal(math3d.Vec3{X: 0, Y: 0, Z: 5}, math3d.Vec3{Z: -1}, 10); !ok || math.Abs(h.Point.Z-1.5) > 1e-6 {
		t.Fatalf("expected face hit at z=1.5, got %+v %v", h, ok)
	}
	// Hit sphere from +X side.
	if _, ok := cols[0].RaycastLocal(math3d.Vec3{X: 2, Y: 0, Z: 0}, math3d.Vec3{X: -1}, 10); !ok {
		t.Fatalf("expected sphere/box hit")
	}
	// Ray inside sphere hits exit point (t >= 0 second root).
	if _, ok := raySphere(math3d.Vec3{X: 1, Y: 0, Z: 0}, math3d.Vec3{X: 1}, ColSphere{Center: math3d.Vec3{X: 1}, Radius: 0.5}, 10); !ok {
		t.Fatalf("expected sphere exit hit")
	}
	// Sphere behind ray / beyond maxT / miss.
	if _, ok := raySphere(math3d.Vec3{X: 10}, math3d.Vec3{X: 1}, ColSphere{Radius: 0.5}, 5); ok {
		t.Fatalf("sphere behind ray should miss")
	}
	if _, ok := raySphere(math3d.Vec3{X: 0, Y: 5}, math3d.Vec3{X: 1}, ColSphere{Radius: 0.5}, 5); ok {
		t.Fatalf("off-axis sphere should miss")
	}
	// Triangle edge cases: parallel, u<0, v<0, t>maxT.
	v0, v1, v2 := math3d.Vec3{X: 0, Y: 0, Z: 0}, math3d.Vec3{X: 1, Y: 0, Z: 0}, math3d.Vec3{X: 0, Y: 1, Z: 0}
	if _, ok := rayTriangle(math3d.Vec3{Z: 1}, math3d.Vec3{X: 1}, v0, v1, v2, 10); ok {
		t.Fatalf("parallel ray should miss")
	}
	if _, ok := rayTriangle(math3d.Vec3{X: -1, Z: 1}, math3d.Vec3{Z: -1}, v0, v1, v2, 10); ok {
		t.Fatalf("u<0 should miss")
	}
	if _, ok := rayTriangle(math3d.Vec3{X: 0.5, Y: -0.5, Z: 1}, math3d.Vec3{Z: -1}, v0, v1, v2, 10); ok {
		t.Fatalf("v<0 should miss")
	}
	if _, ok := rayTriangle(math3d.Vec3{X: 0.1, Y: 0.1, Z: 5}, math3d.Vec3{Z: -1}, v0, v1, v2, 1); ok {
		t.Fatalf("t>maxT should miss")
	}
	// RayAABB edge cases: origin inside box (tMin=0), parallel outside, tMax<tMin.
	if h, ok := RayAABB(math3d.Vec3{}, math3d.Vec3{Z: -1}, math3d.Vec3{X: -1, Y: -1, Z: -1}, math3d.Vec3{X: 1, Y: 1, Z: 1}, 5); !ok || h.T != 0 {
		t.Fatalf("inside AABB should hit at t=0")
	}
	if _, ok := RayAABB(math3d.Vec3{X: 5}, math3d.Vec3{Z: -1}, math3d.Vec3{X: -1, Y: -1, Z: -1}, math3d.Vec3{X: 1, Y: 1, Z: 1}, 5); ok {
		t.Fatalf("parallel outside AABB should miss")
	}
	if _, ok := RayAABB(math3d.Vec3{X: 5, Y: 5, Z: 5}, math3d.Vec3{X: -1, Y: 1, Z: -1}, math3d.Vec3{X: -1, Y: -1, Z: -1}, math3d.Vec3{X: 1, Y: 1, Z: 1}, 5); ok {
		t.Fatalf("skew miss AABB")
	}
	// Empty COL never blocks rays; miss outer AABB.
	empty := ColModel{BoundsMin: math3d.Vec3{X: -1, Y: -1, Z: -1}, BoundsMax: math3d.Vec3{X: 1, Y: 1, Z: 1}}
	if _, ok := empty.RaycastLocal(math3d.Vec3{Z: 5}, math3d.Vec3{Z: -1}, 10); ok {
		t.Fatalf("empty COL must not block rays")
	}
	if _, ok := cols[0].RaycastLocal(math3d.Vec3{X: 50, Z: 5}, math3d.Vec3{Z: -1}, 10); ok {
		t.Fatalf("ray missing outer AABB should miss")
	}
	// Errors: bad magic, truncated COLL, truncated COL3.
	if _, err := ParseColArchive([]byte("BAD!\x00\x00\x00\x00")); err == nil {
		t.Fatalf("expected invalid magic error")
	}
	if _, err := ParseColArchive([]byte("COLL\x04\x00\x00\x001234")); err != ErrColEOF {
		t.Fatalf("expected ErrColEOF for short COLL")
	}
	if _, err := ParseColArchive([]byte("COL3\x04\x00\x00\x001234")); err != ErrColEOF {
		t.Fatalf("expected ErrColEOF for short COL3")
	}
	// Short COLL body with valid 64B header and no counts (hits readCount false).
	shortCol1 := make([]byte, 8+64)
	copy(shortCol1[:4], "COLL")
	binary.LittleEndian.PutUint32(shortCol1[4:8], 64)
	if cs, err := ParseColArchive(shortCol1); err != nil || len(cs) != 1 {
		t.Fatalf("minimal COLL should parse: %v", err)
	}
}

func makeANP3Bytes() []byte {
	var b bytes.Buffer
	b.WriteString("ANP3")
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	var libName [24]byte
	copy(libName[:], "PED")
	b.Write(libName[:])
	_ = binary.Write(&b, binary.LittleEndian, uint32(1)) // 1 anim

	var animName [24]byte
	copy(animName[:], "TEST_ANIM")
	b.Write(animName[:])
	_ = binary.Write(&b, binary.LittleEndian, uint32(2)) // 2 bones
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))

	// Bone 0: frameType=4 (rot + trans), 2 frames: 0s identity, 1s 90deg Z + (+1,0,0)
	var b0 [24]byte
	copy(b0[:], "Root")
	b.Write(b0[:])
	_ = binary.Write(&b, binary.LittleEndian, int32(4))
	_ = binary.Write(&b, binary.LittleEndian, int32(2))
	_ = binary.Write(&b, binary.LittleEndian, int32(1))
	// Frame 0: t=0, q=(0,0,0,1), trans=(0,0,0)
	_ = binary.Write(&b, binary.LittleEndian, [8]int16{0, 0, 0, 4096, 0, 0, 0, 0})
	// Frame 1: t=1.0 (60), q=(0,0,sin45,cos45), trans=(1,0,0)
	s45 := int16(math.Round(math.Sqrt2 / 2 * 4096))
	_ = binary.Write(&b, binary.LittleEndian, [8]int16{0, 0, s45, s45, 60, 1024, 0, 0})

	// Bone 1: frameType=3 (rot only), 1 frame
	var b1 [24]byte
	copy(b1[:], "Spine")
	b.Write(b1[:])
	_ = binary.Write(&b, binary.LittleEndian, int32(3))
	_ = binary.Write(&b, binary.LittleEndian, int32(1))
	_ = binary.Write(&b, binary.LittleEndian, int32(2))
	_ = binary.Write(&b, binary.LittleEndian, [5]int16{0, 0, 0, 4096, 0})

	return b.Bytes()
}

func putANPKChunk(tag string, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteString(tag)
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(payload)))
	b.Write(payload)
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
	return b.Bytes()
}

func TestIFPParsersAndSampling(t *testing.T) {
	if _, err := ParseIFP([]byte("NO")); err != ErrIfpEOF {
		t.Fatalf("expected ErrIfpEOF")
	}
	if _, err := ParseIFP([]byte("XXXX")); err != ErrIfpMagic {
		t.Fatalf("expected ErrIfpMagic")
	}
	if _, err := ParseIFP([]byte("ANP3short")); err != ErrIfpEOF {
		t.Fatalf("expected ErrIfpEOF on short ANP3")
	}
	if _, err := ParseIFP([]byte("ANPK")); err != ErrIfpEOF {
		t.Fatalf("expected ErrIfpEOF on short ANPK")
	}

	lib, err := ParseIFP(makeANP3Bytes())
	if err != nil || lib.Name != "PED" || lib.Find("test_anim") == nil || lib.Find("missing") != nil {
		t.Fatalf("ANP3 parse failed: %+v %v", lib, err)
	}
	anim := lib.Find("TEST_ANIM")
	id1 := int32(1)
	if _, ok := anim.SampleBonePose(&id1, "", -0.25, true); !ok {
		t.Fatalf("negative looped sample failed")
	}
	if _, ok := anim.SampleBonePose(&id1, "", 0.0, false); !ok {
		t.Fatalf("t=0 sample failed")
	}
	if _, ok := anim.SampleBonePose(&id1, "", 2.0, false); !ok {
		t.Fatalf("t>=last sample failed")
	}
	if _, ok := anim.SampleBonePose(&id1, "", 0.5, false); !ok {
		t.Fatalf("mid sample failed")
	}
	if _, ok := anim.SampleBonePose(nil, "spine", 0.5, true); !ok {
		t.Fatalf("name lookup single-frame failed")
	}
	if _, ok := anim.SampleBonePose(nil, "unknown", 0.5, true); ok {
		t.Fatalf("unknown bone should fail")
	}
	// Test binary search + single-sided translation interpolation + slerp opposite hemisphere + near-identical.
	tr := [3]float32{1, 2, 3}
	multi := IfpAnimation{
		Name: "M", Duration: 3.0,
		Bones: []IfpBoneTrack{{
			Name: "B", BoneID: 9,
			Frames: []IfpKeyframe{
				{Time: 0.5, Rotation: [4]float32{0, 0, 0, 1}, Translation: &tr},
				{Time: 1.5, Rotation: [4]float32{0, 0, 0, -1}}, // opposite hemisphere & nil trans
				{Time: 2.5, Rotation: [4]float32{0, 0, 0.7071, 0.7071}, Translation: &tr},
			},
		}},
	}
	if _, ok := multi.SampleBonePose(nil, "B", 0.1, false); !ok {
		t.Fatalf("before first frame failed")
	}
	if _, ok := multi.SampleBonePose(nil, "B", 1.0, false); !ok {
		t.Fatalf("interval 0..1 failed")
	}
	if _, ok := multi.SampleBonePose(nil, "B", 2.0, false); !ok {
		t.Fatalf("interval 1..2 failed")
	}
	if NormalizeQuat([4]float32{}) != [4]float32{0, 0, 0, 1} {
		t.Fatalf("zero quat normalize failed")
	}

	// ANPK with KR00, KRT0, KRTS + trailing truncated chunk bytes.
	var animPayload [44]byte
	copy(animPayload[:28], "Pelvis")
	binary.LittleEndian.PutUint32(animPayload[40:44], 5)
	var kr00 bytes.Buffer
	_ = binary.Write(&kr00, binary.LittleEndian, [5]float32{0, 0, 0, 1, 0.2})
	var krt0 bytes.Buffer
	_ = binary.Write(&krt0, binary.LittleEndian, [8]float32{0, 0, 0, 1, 1, 2, 3, 0.5})
	var krts bytes.Buffer
	_ = binary.Write(&krts, binary.LittleEndian, [11]float32{0, 0, 0, 1, 1, 2, 3, 1, 1, 1, 1.0})

	cpanBody := append(putANPKChunk("ANIM", animPayload[:]), putANPKChunk("KR00", kr00.Bytes())...)
	cpanBody = append(cpanBody, putANPKChunk("KRT0", krt0.Bytes())...)
	cpanBody = append(cpanBody, putANPKChunk("KRTS", krts.Bytes())...)
	cpanBody = append(cpanBody, 1, 2) // trailing <8B hits readANPKChunk break
	dganBody := append(putANPKChunk("CPAN", cpanBody), 1, 2)
	infoBody := append([]byte{0, 0, 0, 0}, []byte("VC_LIB\x00")...)
	anpkBody := append(putANPKChunk("INFO", infoBody), putANPKChunk("NAME", []byte("WALK\x00"))...)
	anpkBody = append(anpkBody, putANPKChunk("DGAN", dganBody)...)
	anpkBody = append(anpkBody, 1, 2)
	anpk := putANPKChunk("ANPK", anpkBody)

	vcLib, err := ParseIFP(anpk)
	if err != nil || vcLib.Name != "VC_LIB" || len(vcLib.Animations) != 1 || vcLib.Animations[0].Duration != 1.0 {
		t.Fatalf("ANPK parse failed: %+v %v", vcLib, err)
	}
}

func makeSyntheticTextureNative(plat, rasterFmt, d3dOrAlpha uint32, w, h uint16, depth, comp uint8, palette, pix []byte, name string) []byte {
	var st bytes.Buffer
	_ = binary.Write(&st, binary.LittleEndian, plat)
	_ = binary.Write(&st, binary.LittleEndian, uint32(0))
	var nBuf [32]byte
	copy(nBuf[:], name)
	st.Write(nBuf[:])
	st.Write(make([]byte, 32)) // mask
	_ = binary.Write(&st, binary.LittleEndian, rasterFmt)
	_ = binary.Write(&st, binary.LittleEndian, d3dOrAlpha)
	_ = binary.Write(&st, binary.LittleEndian, w)
	_ = binary.Write(&st, binary.LittleEndian, h)
	st.WriteByte(depth)
	st.WriteByte(1)
	st.WriteByte(4)
	st.WriteByte(comp)
	if palette != nil {
		st.Write(palette)
	}
	_ = binary.Write(&st, binary.LittleEndian, uint32(len(pix)))
	st.Write(pix)
	return putChunk(rwTextureNative, 0x1803FFFF, putChunk(rwStruct, 0x1803FFFF, st.Bytes()))
}

func TestRWParseTXDAllFormatsAndDFFSkinAndWheels(t *testing.T) {
	// RW errors & version unpack.
	if _, err := ParseTXD([]byte("short")); err != ErrRwEOF {
		t.Fatalf("expected ErrRwEOF")
	}
	if _, err := ParseTXD(putChunk(rwClump, 0x310, nil)); err == nil {
		t.Fatalf("expected wrong chunk error")
	}
	if unpackRwVersion(0x0310) != 0x31000 {
		t.Fatalf("old RW version unpack failed")
	}

	// Build TXD containing PAL8, DXT1 (transparent + opaque), DXT3, DXT5 (both alpha branches), 32-bit BGRA+opaque, 24-bit BGR, 16-bit (1555/4444/565), plus invalid/truncated entries.
	var txdPayload bytes.Buffer
	pal := make([]byte, 1024)
	pal[0], pal[1], pal[2], pal[3] = 10, 20, 30, 255
	txdPayload.Write(makeSyntheticTextureNative(9, 0x2500, 0, 2, 2, 8, 0, pal, []byte{0, 0, 0, 0}, "pal8"))

	dxt1 := make([]byte, 8)
	binary.LittleEndian.PutUint16(dxt1[0:2], 0xF800) // red > blue
	binary.LittleEndian.PutUint16(dxt1[2:4], 0x001F)
	binary.LittleEndian.PutUint32(dxt1[4:8], 0xE4E4E4E4)
	txdPayload.Write(makeSyntheticTextureNative(9, 0, binary.LittleEndian.Uint32([]byte("DXT1")), 4, 4, 16, 1, nil, dxt1, "dxt1_op"))

	dxt1t := make([]byte, 8)
	binary.LittleEndian.PutUint16(dxt1t[0:2], 0x001F) // c0 <= c1 -> 1-bit transparent
	binary.LittleEndian.PutUint16(dxt1t[2:4], 0xF800)
	binary.LittleEndian.PutUint32(dxt1t[4:8], 0xFFFFFFFF)
	txdPayload.Write(makeSyntheticTextureNative(8, 0, 0, 4, 4, 16, 1, nil, dxt1t, "dxt1_tr"))

	dxt3 := make([]byte, 16)
	binary.LittleEndian.PutUint64(dxt3[0:8], 0xFFFFFFFFFFFFFFFF)
	copy(dxt3[8:16], dxt1)
	txdPayload.Write(makeSyntheticTextureNative(9, 0, binary.LittleEndian.Uint32([]byte("DXT3")), 4, 4, 16, 3, nil, dxt3, "dxt3"))

	dxt5a := make([]byte, 16)
	dxt5a[0], dxt5a[1] = 200, 50 // a0 > a1
	copy(dxt5a[8:16], dxt1)
	txdPayload.Write(makeSyntheticTextureNative(9, 0, binary.LittleEndian.Uint32([]byte("DXT5")), 4, 4, 16, 5, nil, dxt5a, "dxt5a"))

	dxt5b := make([]byte, 16)
	dxt5b[0], dxt5b[1] = 50, 200 // a0 <= a1
	copy(dxt5b[8:16], dxt1)
	txdPayload.Write(makeSyntheticTextureNative(8, 0, 0, 4, 4, 16, 5, nil, dxt5b, "dxt5b"))

	txdPayload.Write(makeSyntheticTextureNative(9, 0x0600, 22, 1, 1, 32, 0, nil, []byte{10, 20, 30, 0}, "bgra32"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0, 0, 1, 1, 24, 0, nil, []byte{10, 20, 30}, "bgr24"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0x0100, 0, 1, 1, 16, 0, nil, []byte{0xFF, 0xFF}, "argb1555"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0x0300, 0, 1, 1, 16, 0, nil, []byte{0xFF, 0xFF}, "argb4444"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0x0200, 0, 1, 1, 16, 0, nil, []byte{0xFF, 0xFF}, "rgb565"))
	// Invalid entries skipped cleanly by ParseTXD
	txdPayload.Write(makeSyntheticTextureNative(7, 0, 0, 1, 1, 32, 0, nil, []byte{0, 0, 0, 0}, "badplat"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0, 0, 0, 0, 32, 0, nil, nil, "zerodim"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0, 0, 1, 1, 8, 0, nil, []byte{0}, "baddepth"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0x2500, 0, 2, 2, 8, 0, pal, []byte{0}, "shortpal"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0, 0, 2, 2, 32, 0, nil, []byte{0}, "short32"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0, 0, 2, 2, 24, 0, nil, []byte{0}, "short24"))
	txdPayload.Write(makeSyntheticTextureNative(9, 0, 0, 2, 2, 16, 0, nil, []byte{0}, "short16"))
	txdPayload.Write(putChunk(rwTextureNative, 0x1803FFFF, putChunk(rwStruct, 0x1803FFFF, make([]byte, 10))))
	// Truncated palette & truncated data_size & truncated data payload
	shortPalStruct := make([]byte, 92)
	binary.LittleEndian.PutUint32(shortPalStruct[0:4], 9)
	binary.LittleEndian.PutUint32(shortPalStruct[72:76], 0x2500)
	binary.LittleEndian.PutUint16(shortPalStruct[80:82], 1)
	binary.LittleEndian.PutUint16(shortPalStruct[82:84], 1)
	txdPayload.Write(putChunk(rwTextureNative, 0x1803FFFF, putChunk(rwStruct, 0x1803FFFF, shortPalStruct)))
	noSizeStruct := make([]byte, 88+1024)
	binary.LittleEndian.PutUint32(noSizeStruct[0:4], 9)
	binary.LittleEndian.PutUint32(noSizeStruct[72:76], 0x2500)
	binary.LittleEndian.PutUint16(noSizeStruct[80:82], 1)
	binary.LittleEndian.PutUint16(noSizeStruct[82:84], 1)
	txdPayload.Write(putChunk(rwTextureNative, 0x1803FFFF, putChunk(rwStruct, 0x1803FFFF, noSizeStruct)))
	overSizeStruct := make([]byte, 92)
	binary.LittleEndian.PutUint32(overSizeStruct[0:4], 9)
	binary.LittleEndian.PutUint16(overSizeStruct[80:82], 1)
	binary.LittleEndian.PutUint16(overSizeStruct[82:84], 1)
	binary.LittleEndian.PutUint32(overSizeStruct[88:92], 999)
	txdPayload.Write(putChunk(rwTextureNative, 0x1803FFFF, putChunk(rwStruct, 0x1803FFFF, overSizeStruct)))

	txdBytes := putChunk(rwTextureDict, 0x1803FFFF, append(txdPayload.Bytes(), 0, 1))
	txd, err := ParseTXD(txdBytes)
	if err != nil || len(txd.Textures) != 11 {
		t.Fatalf("ParseTXD got %d textures, err=%v", len(txd.Textures), err)
	}
	if txd.Find("BGRA32") == nil || txd.Find("BGRA32").RGBA[3] != 255 || txd.Find("nope") != nil {
		t.Fatalf("Find BGRA32 failed")
	}
	names := ParseTXDTextureNames(txdBytes)
	if len(names) < 11 || ParseTXDTextureNames([]byte("bad")) != nil {
		t.Fatalf("ParseTXDTextureNames failed: %v", names)
	}
	// Short DXT inputs hit bounds-skip continue cleanly.
	_ = DecodeDXT1(nil, 4, 4)
	_ = DecodeDXT3(nil, 4, 4)
	_ = DecodeDXT5(nil, 4, 4)

	// Build a skinned DFF with HAnim + Skin PLG + BinMesh strip + Embedded COL3 + pre-3.4 geometry.
	dffBytes := buildSkinnedDFF(true)
	dff, err := ParseDFF(dffBytes)
	if err != nil || !dff.IsSkinned() || dff.EmbeddedCol == nil {
		t.Fatalf("ParseDFF skinned failed: %v", err)
	}
	animLib, _ := ParseIFP(makeANP3Bytes())
	posed := dff.PosedGeometries(animLib.Find("TEST_ANIM"), 1.0, false)
	// Vertex (1,0,0) rotated +90 deg around Z and translated (+1,0,0) -> (1,1,0)
	if len(posed) != 1 || math.Abs(float64(posed[0].Positions[0][0]-1.0)) > 1e-2 || math.Abs(float64(posed[0].Positions[0][1]-1.0)) > 1e-2 {
		t.Fatalf("CPU skinning result unexpected: %+v", posed[0].Positions)
	}
	// Encode HM3D / HM3M / HMTX (both empty and populated).
	if len(EncodeMeshBinary(&DffModel{})) != 32 || len(EncodeMultimaterialMeshBinaryFromGeoms(nil)) != 40 {
		t.Fatalf("empty binary headers wrong size")
	}
	hm3d := EncodeMeshBinary(dff)
	hm3m := EncodeMultimaterialMeshBinary(dff)
	hmtx := EncodeHMTX(1, 1, []byte{1, 2, 3, 255})
	if string(hm3d[:4]) != "HM3D" || string(hm3m[:4]) != "HM3M" || string(hmtx[:4]) != "HMTX" {
		t.Fatalf("binary magics mismatch")
	}

	// Rigid multi-atomic vehicle with wheel instancing & _dam skip & fallback tris & default normals/uvs/colors.
	veh := &DffModel{
		Frames: []DffFrame{
			{Name: "chassis", Rotation: [3][3]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, Parent: -1},
			{Name: "chassis_dam", Rotation: [3][3]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, Parent: 0},
			{Name: "wheel_rf_dummy", Rotation: [3][3]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, Position: [3]float32{1, 1, 0}, Parent: 0},
			{Name: "wheel", Rotation: [3][3]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, Parent: 2},
			{Name: "wheel_lf_dummy", Rotation: [3][3]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, Position: [3]float32{-1, 1, 0}, Parent: 0},
		},
		Atomics: []DffAtomic{
			{FrameIndex: 0, GeometryIndex: 0},
			{FrameIndex: 1, GeometryIndex: 0},
			{FrameIndex: 3, GeometryIndex: 1},
			{FrameIndex: 99, GeometryIndex: 0},
		},
		Geometries: []DffGeometry{
			{Positions: [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}, Submeshes: []DffSubmesh{{MaterialIndex: 0, Indices: []uint32{0, 1, 2}}}},
			{Positions: [][3]float32{{0.2, 0, 0}, {0.2, 0.2, 0}, {0.2, 0, 0.2}}, Normals: [][3]float32{{1, 0, 0}, {1, 0, 0}, {1, 0, 0}}, Submeshes: []DffSubmesh{{MaterialIndex: 0, Indices: []uint32{0, 1, 2}}}},
		},
	}
	vehGeoms := veh.PosedGeometries(nil, 0, true)
	if len(vehGeoms) != 3 { // chassis + wheel + mirrored wheel_lf_dummy
		t.Fatalf("expected 3 rigid posed geometries, got %d", len(vehGeoms))
	}
	// Static geometry fallback & HM3D/HM3M with missing normals/uvs/colors & no materials.
	staticDff := &DffModel{Geometries: []DffGeometry{veh.Geometries[0]}}
	if len(staticDff.PosedGeometries(nil, 0, true)) != 1 {
		t.Fatalf("static PosedGeometries failed")
	}
	_ = EncodeMeshBinary(staticDff)
	_ = EncodeMultimaterialMeshBinary(staticDff)

	// Cover ParseDFF error paths & fallback tris & parseBinMesh/parseSkinPLG short paths.
	if _, err := ParseDFF([]byte("no")); err != ErrRwEOF {
		t.Fatalf("expected ErrRwEOF")
	}
	if _, err := ParseDFF(putChunk(rwTextureDict, 0x1803FFFF, nil)); err == nil {
		t.Fatalf("expected wrong chunk error")
	}
	if _, ok := parseGeometry(putChunk(rwStruct, 0x1803FFFF, []byte{1, 2})); ok {
		t.Fatalf("short geometry struct should fail")
	}
	if parseBinMesh([]byte{1, 2}) != nil {
		t.Fatalf("short binmesh should return nil")
	}
	// Truncated binmesh split & short skin PLG branches.
	truncBM := make([]byte, 20)
	binary.LittleEndian.PutUint32(truncBM[4:8], 1)
	binary.LittleEndian.PutUint32(truncBM[12:16], 100)
	_ = parseBinMesh(truncBM)
	if parseSkinPLG([]byte{1}, 1) != nil {
		t.Fatalf("short skin header should return nil")
	}
	if parseSkinPLG([]byte{1, 0, 4, 0}, 5) != nil {
		t.Fatalf("short skin verts should return nil")
	}
	shortMatSkin := make([]byte, 4+4+16+10)
	shortMatSkin[0] = 1
	shortMatSkin[2] = 0 // maxWeights==0 skips 4B
	if parseSkinPLG(shortMatSkin, 1) != nil {
		t.Fatalf("short skin matrices should return nil")
	}
	// Truncated RW chunk header declaring size beyond buffer.
	truncChunk := make([]byte, 12)
	binary.LittleEndian.PutUint32(truncChunk[0:4], rwClump)
	binary.LittleEndian.PutUint32(truncChunk[4:8], 9999)
	if _, err := ParseDFF(truncChunk); err != ErrRwEOF {
		t.Fatalf("expected ErrRwEOF on truncated chunk payload")
	}
	// Skinned geometry where Skin.BoneIndices has fewer entries than Positions.
	shortSkinDff := &DffModel{
		Frames: []DffFrame{{Name: "Root", Rotation: [3][3]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, Parent: -1}},
		Geometries: []DffGeometry{{
			Positions: [][3]float32{{1, 0, 0}, {2, 0, 0}},
			Skin:      &DffSkin{NumBones: 1, BoneIndices: [][4]uint8{{0}}, BoneWeights: [][4]float32{{1}}, InvBindMatrices: [][4][4]float32{mat4Identity()}},
		}},
	}
	_ = shortSkinDff.PosedGeometries(nil, 0, true)
	// ParseDFF with fallback triangles, uvSets=2 (format&0x80), pre-3.4 libVer, and trailing short bytes.
	_ = buildFallbackDFF()
}

func buildSkinnedDFF(withCol bool) []byte {
	ver := uint32(0x1803FFFF)
	// Frame list: 2 frames (root + bone1)
	var flStruct bytes.Buffer
	_ = binary.Write(&flStruct, binary.LittleEndian, uint32(2))
	// Frame 0: identity, parent -1
	_ = binary.Write(&flStruct, binary.LittleEndian, [9]float32{1, 0, 0, 0, 1, 0, 0, 0, 1})
	_ = binary.Write(&flStruct, binary.LittleEndian, [3]float32{0, 0, 0})
	_ = binary.Write(&flStruct, binary.LittleEndian, int32(-1))
	_ = binary.Write(&flStruct, binary.LittleEndian, uint32(0))
	// Frame 1: rotated, parent 0
	_ = binary.Write(&flStruct, binary.LittleEndian, [9]float32{1, 0, 0, 0, 1, 0, 0, 0, 1})
	_ = binary.Write(&flStruct, binary.LittleEndian, [3]float32{0, 0, 0})
	_ = binary.Write(&flStruct, binary.LittleEndian, int32(0))
	_ = binary.Write(&flStruct, binary.LittleEndian, uint32(0))

	var hanim bytes.Buffer
	_ = binary.Write(&hanim, binary.LittleEndian, uint32(0x100))
	_ = binary.Write(&hanim, binary.LittleEndian, int32(1)) // node_id=1
	_ = binary.Write(&hanim, binary.LittleEndian, uint32(2)) // 2 bones
	_ = binary.Write(&hanim, binary.LittleEndian, uint32(0)) // flags
	_ = binary.Write(&hanim, binary.LittleEndian, uint32(36))
	_ = binary.Write(&hanim, binary.LittleEndian, [3]uint32{1, 0, 0}) // bone 0 -> node_id 1
	_ = binary.Write(&hanim, binary.LittleEndian, [3]uint32{2, 99, 0}) // bone 1 fallback by slice idx

	ext0 := putChunk(rwExtension, ver, append(putChunk(rwRockstarNodeName, ver, []byte("Root\x00")), putChunk(rwHAnimPLG, ver, hanim.Bytes())...))
	var hanim1 bytes.Buffer
	_ = binary.Write(&hanim1, binary.LittleEndian, [3]uint32{0x100, 2, 0})
	ext1 := putChunk(rwExtension, ver, append(putChunk(rwRockstarNodeName, ver, []byte("Spine\x00")), putChunk(rwHAnimPLG, ver, hanim1.Bytes())...))
	frameList := putChunk(rwFrameList, ver, append(append(putChunk(rwStruct, ver, flStruct.Bytes()), ext0...), ext1...))

	// Geometry with colors, uvs, normals, material+texture+mask, binmesh strip, skin PLG.
	var gs bytes.Buffer
	_ = binary.Write(&gs, binary.LittleEndian, uint32(0x04|0x08)) // uv + colors
	_ = binary.Write(&gs, binary.LittleEndian, uint32(1))         // 1 tri
	_ = binary.Write(&gs, binary.LittleEndian, uint32(4))         // 4 verts
	_ = binary.Write(&gs, binary.LittleEndian, uint32(1))         // 1 morph
	for i := 0; i < 4; i++ {
		gs.Write([]byte{255, 255, 255, 255})
	}
	for i := 0; i < 4; i++ {
		_ = binary.Write(&gs, binary.LittleEndian, [2]float32{0, 0})
	}
	_ = binary.Write(&gs, binary.LittleEndian, [4]uint16{1, 0, 0, 2}) // tri
	_ = binary.Write(&gs, binary.LittleEndian, [4]float32{0, 0, 0, 2})
	_ = binary.Write(&gs, binary.LittleEndian, uint32(1)) // has verts
	_ = binary.Write(&gs, binary.LittleEndian, uint32(1)) // has normals
	_ = binary.Write(&gs, binary.LittleEndian, [3]float32{1, 0, 0})
	_ = binary.Write(&gs, binary.LittleEndian, [3]float32{0, 1, 0})
	_ = binary.Write(&gs, binary.LittleEndian, [3]float32{0, 0, 1})
	_ = binary.Write(&gs, binary.LittleEndian, [3]float32{1, 1, 1})
	for i := 0; i < 4; i++ {
		_ = binary.Write(&gs, binary.LittleEndian, [3]float32{1, 0, 0})
	}

	matStruct := make([]byte, 8)
	copy(matStruct[4:8], []byte{200, 150, 100, 255})
	texChunk := putChunk(rwTexture, ver, append(putChunk(rwString, ver, []byte("skin_tex\x00")), putChunk(rwString, ver, []byte("skin_mask\x00"))...))
	matChunk := putChunk(rwMaterial, ver, append(putChunk(rwStruct, ver, matStruct), texChunk...))
	matList := putChunk(rwMaterialList, ver, matChunk)

	// BinMesh strip (4 indices -> 2 triangles, even and odd)
	var bm bytes.Buffer
	_ = binary.Write(&bm, binary.LittleEndian, [3]uint32{1, 1, 4})
	_ = binary.Write(&bm, binary.LittleEndian, [2]uint32{4, 0})
	_ = binary.Write(&bm, binary.LittleEndian, [4]uint32{0, 1, 2, 3})

	// Skin PLG: 3 bones (covers nodeIndex hit, slice fallback hit, and fi=b+1 fallback), maxWeights=0
	var sk bytes.Buffer
	sk.Write([]byte{3, 0, 0, 0})
	sk.Write([]byte{0, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0})
	_ = binary.Write(&sk, binary.LittleEndian, [4]float32{1, 0, 0, 0})
	_ = binary.Write(&sk, binary.LittleEndian, [4]float32{1, 0, 0, 0})
	_ = binary.Write(&sk, binary.LittleEndian, [4]float32{1, 0, 0, 0})
	_ = binary.Write(&sk, binary.LittleEndian, [4]float32{0, 0, 0, 0}) // zero weight vertex
	idMat := [16]float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
	for i := 0; i < 3; i++ {
		_ = binary.Write(&sk, binary.LittleEndian, uint32(0)) // marker when maxWeights==0
		_ = binary.Write(&sk, binary.LittleEndian, idMat)
	}

	gExt := putChunk(rwExtension, ver, append(putChunk(rwBinMesh, ver, bm.Bytes()), putChunk(rwSkinPLG, ver, sk.Bytes())...))
	geom := putChunk(rwGeometry, ver, append(append(putChunk(rwStruct, ver, gs.Bytes()), matList...), gExt...))
	geomList := putChunk(rwGeometryList, ver, geom)
	atomic := putChunk(rwAtomic, ver, putChunk(rwStruct, ver, []byte{0, 0, 0, 0, 0, 0, 0, 0}))

	var clumpBody bytes.Buffer
	clumpBody.Write(frameList)
	clumpBody.Write(geomList)
	clumpBody.Write(atomic)
	if withCol {
		clumpBody.Write(putChunk(rwExtension, ver, putChunk(rwRockstarColModel, ver, makeCol3Record("", 0))))
	}
	return putChunk(rwClump, ver, clumpBody.Bytes())
}

func buildFallbackDFF() *DffModel {
	ver := uint32(0x00000310) // < 0x34000
	var gs bytes.Buffer
	_ = binary.Write(&gs, binary.LittleEndian, uint32(0x80)) // 2 UV sets
	_ = binary.Write(&gs, binary.LittleEndian, uint32(1))    // 1 tri
	_ = binary.Write(&gs, binary.LittleEndian, uint32(3))    // 3 verts
	_ = binary.Write(&gs, binary.LittleEndian, uint32(1))    // 1 morph
	_ = binary.Write(&gs, binary.LittleEndian, [3]float32{1, 1, 1})
	_ = binary.Write(&gs, binary.LittleEndian, make([]float32, 2*3*2))
	_ = binary.Write(&gs, binary.LittleEndian, [4]uint16{1, 0, 0, 2})
	_ = binary.Write(&gs, binary.LittleEndian, [4]float32{0, 0, 0, 1})
	_ = binary.Write(&gs, binary.LittleEndian, uint32(1))
	_ = binary.Write(&gs, binary.LittleEndian, uint32(0))
	_ = binary.Write(&gs, binary.LittleEndian, [9]float32{0, 0, 0, 1, 0, 0, 0, 1, 0})

	geom := putChunk(rwGeometry, ver, append(putChunk(rwStruct, ver, gs.Bytes()), 0, 1))
	geomList := putChunk(rwGeometryList, ver, append(geom, 0, 1))
	fl := putChunk(rwFrameList, ver, append(putChunk(rwStruct, ver, []byte{0, 0, 0, 0}), 0, 1))
	clumpExt := putChunk(rwExtension, ver, []byte{0, 1})
	matList := putChunk(rwMaterialList, ver, append(putChunk(rwMaterial, ver, append(putChunk(rwTexture, ver, []byte{0, 1}), 0, 1)), 0, 1))
	gExt := putChunk(rwExtension, ver, []byte{0, 1})
	g2 := putChunk(rwGeometry, ver, append(append(putChunk(rwStruct, ver, gs.Bytes()), matList...), gExt...))
	body := append(fl, geomList...)
	body = append(body, putChunk(rwGeometryList, ver, g2)...)
	body = append(body, putChunk(rwFrameList, ver, putChunk(rwExtension, ver, []byte{0, 1}))...)
	body = append(body, clumpExt...)
	body = append(body, 0, 1)
	dff, _ := ParseDFF(putChunk(rwClump, ver, body))
	return dff
}

func TestGameMountSyntheticAndWorkspace(t *testing.T) {
	// Invalid dir fails cleanly.
	if _, err := OpenGameMount(t.TempDir()); err == nil {
		t.Fatalf("expected ErrInvalidGameDir")
	}

	// Non-UTF8 ReadTextLossy & ResolveCaseInsensitive error branches.
	tmp := t.TempDir()
	latPath := filepath.Join(tmp, "latin.txt")
	_ = os.WriteFile(latPath, []byte{0xC9, 'a'}, 0o600)
	if s, err := ReadTextLossy(latPath); err != nil || s != "Éa" {
		t.Fatalf("ReadTextLossy failed: %q %v", s, err)
	}
	if _, err := ReadTextLossy(filepath.Join(tmp, "missing")); err == nil {
		t.Fatalf("expected read error")
	}
	if _, ok := ResolveCaseInsensitive(filepath.Join(tmp, "nonexistent"), "a/b"); ok {
		t.Fatalf("expected false on nonexistent root")
	}
	if _, ok := ResolveCaseInsensitive(tmp, "./missing/x"); ok {
		t.Fatalf("expected false on missing segment")
	}

	// Generate synthetic GTA SA tree using repo fixture script.
	gameDir := filepath.Join(tmp, "gtasa")
	script := filepath.Join("..", "..", "tests", "fixtures", "fixture", "make_game.py")
	if out, err := exec.Command("python3", script, gameDir).CombinedOutput(); err != nil {
		t.Fatalf("make_game.py failed: %v\n%s", err, out)
	}

	// Augment synthetic game with SAMP.col, SAMP.ipl, binary _stream.ipl + .col in IMG, anim/ped.ifp, anim/anim.img, txdp, loose vehicle.txd.
	_ = os.WriteFile(filepath.Join(gameDir, "SAMP", "SAMP.col"), makeCol3Record("samp_col", 19353), 0o600)
	_ = os.WriteFile(filepath.Join(gameDir, "SAMP", "SAMP.ipl"), []byte("inst\n19353, wall, 0, 100.0, 100.0, 10.0, 0, 0, 0, 1, -1\nend\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(gameDir, "models", "generic"), 0o700)
	fallbackTxd := putChunk(rwTextureDict, 0x1803FFFF, makeSyntheticTextureNative(9, 0x0600, 22, 1, 1, 32, 0, nil, []byte{1, 2, 3, 255}, "veh_paint"))
	_ = os.WriteFile(filepath.Join(gameDir, "models", "generic", "vehicle.txd"), fallbackTxd, 0o600)
	_ = os.MkdirAll(filepath.Join(gameDir, "anim"), 0o700)
	_ = os.WriteFile(filepath.Join(gameDir, "anim", "ped.ifp"), makeANP3Bytes(), 0o600)
	_ = os.WriteFile(filepath.Join(gameDir, "anim", "anim.img"), makeVer2Img(map[string][]byte{"DANCING.ifp": makeANP3Bytes()}), 0o600)

	// Add binary _stream.ipl & col inside custom.img + CDIMAGE directive in gta.dat
	binIpl := make([]byte, 72)
	copy(binIpl[:4], "bnry")
	binary.LittleEndian.PutUint32(binIpl[4:8], 1)
	binary.LittleEndian.PutUint32(binIpl[0x1C:0x20], 32)
	binary.LittleEndian.PutUint32(binIpl[32:36], math.Float32bits(500))
	binary.LittleEndian.PutUint32(binIpl[56:60], math.Float32bits(1))
	binary.LittleEndian.PutUint32(binIpl[60:64], 4206)
	_ = os.WriteFile(filepath.Join(gameDir, "SAMP", "custom.img"), makeVer2Img(map[string][]byte{
		"zone_stream0.ipl": binIpl,
		"extra.col":        makeCol1Record("extra_col", 9999, false),
	}), 0o600)
	extraImg := filepath.Join(gameDir, "models", "extra.img")
	_ = os.WriteFile(extraImg, makeVer2Img(map[string][]byte{"dummy.txt": []byte("x")}), 0o600)
	gtaDatPath := filepath.Join(gameDir, "data", "gta.dat")
	origDat, _ := os.ReadFile(gtaDatPath)
	_ = os.WriteFile(gtaDatPath, append(origDat, []byte("\n# extra comment\nIMG models\\extra.img\n")...), 0o600)
	// Add a txdp entry in SAMP.ide so mergeIDE covers TxdParents.
	sampIdePath := filepath.Join(gameDir, "SAMP", "SAMP.ide")
	origSampIde, _ := os.ReadFile(sampIdePath)
	_ = os.WriteFile(sampIdePath, append(origSampIde, []byte("\ntxdp\nchild_samp, vehicle\nend\n")...), 0o600)

	gm, err := OpenGameMount(gameDir)
	if err != nil {
		t.Fatalf("OpenGameMount failed: %v", err)
	}
	sum := gm.Summary()
	if sum.ModelCount == 0 || !sum.HasSampAssets || sum.MountEpoch == 0 || sum.AnimLibraryCount < 2 || sum.InteriorCount == 0 || gm.GameDir() != gameDir || gm.MountEpoch() != sum.MountEpoch {
		t.Fatalf("unexpected GameSummary: %+v", sum)
	}
	if len(gm.AnimLibraries()) < 2 || len(gm.Interiors()) == 0 || len(gm.WorldInstances()) == 0 {
		t.Fatalf("getters empty")
	}

	// Model search & lookup (all categories).
	if _, ok := gm.ResolveModelQuery("4206"); !ok {
		t.Fatalf("ResolveModelQuery by ID failed")
	}
	if _, ok := gm.ResolveModelQuery("PershingPool_LAn"); !ok {
		t.Fatalf("ResolveModelQuery by name failed")
	}
	if _, ok := gm.ResolveModelQuery("nonexistent_model"); ok {
		t.Fatalf("ResolveModelQuery should miss")
	}
	for _, cat := range []string{"", "object", "vehicle", "ped", "samp", "custom"} {
		_ = gm.SearchModelsFiltered("", cat, 5)
	}
	if len(gm.SearchModels("4206", 5)) == 0 {
		t.Fatalf("SearchModels failed")
	}
	if len(gm.SearchTextures("", 5)) == 0 {
		t.Fatalf("SearchTextures failed")
	}
	if len(gm.SearchTextures("zz_nomatch_zz", 5)) != 0 {
		t.Fatalf("SearchTextures mismatch filter failed")
	}
	// Collision fallback by ID (extra_col 9999 not in IDE) & miss.
	if _, ok := gm.GetCollision(9999); !ok {
		t.Fatalf("GetCollision by ID failed")
	}
	if _, ok := gm.GetCollision(888888); ok {
		t.Fatalf("GetCollision should miss")
	}

	// Mesh, animation & texture loading.
	if _, err := gm.LoadModelMesh(4206); err != nil {
		t.Fatalf("LoadModelMesh 4206 failed: %v", err)
	}
	if _, err := gm.LoadModelMesh(888888); err == nil {
		t.Fatalf("expected error on unknown model")
	}
	gm.models[7778] = ModelDef{ID: 7778, ModelName: "no_such_dff_model"}
	if _, err := gm.LoadModelMesh(7778); err == nil {
		t.Fatalf("expected error on missing DFF")
	}
	if _, err := gm.LoadPosedModelMesh(4206, "PED", "TEST_ANIM", 0.5, true); err != nil {
		t.Fatalf("LoadPosedModelMesh failed: %v", err)
	}
	if _, err := gm.LoadPosedModelMesh(888888, "", "", 0, true); err == nil {
		t.Fatalf("expected error on unknown posed model")
	}
	if anims, err := gm.ListAnimsInLibrary("PED"); err != nil || len(anims) != 1 {
		t.Fatalf("ListAnimsInLibrary PED failed: %v", err)
	}
	if _, err := gm.ListAnimsInLibrary("DANCING"); err != nil {
		t.Fatalf("ListAnimsInLibrary DANCING failed: %v", err)
	}
	if _, err := gm.ListAnimsInLibrary("MISSING"); err == nil {
		t.Fatalf("expected error on missing anim library")
	}
	if _, err := gm.LoadAnimation("PED", "NOPE"); err == nil {
		t.Fatalf("expected error on missing animation")
	}
	if _, err := gm.LoadAnimation("MISSING", "NOPE"); err == nil {
		t.Fatalf("expected error on missing lib in LoadAnimation")
	}
	// Broken ped.ifp path error branch.
	origPed := gm.pedIfpPath
	gm.pedIfpPath = filepath.Join(tmp, "gone.ifp")
	if _, err := gm.LoadAnimLibrary("PED"); err == nil {
		t.Fatalf("expected error on missing ped.ifp")
	}
	gm.pedIfpPath = origPed

	if tex, err := gm.LoadTexture("vehicle", "veh_paint"); err != nil || tex == nil {
		t.Fatalf("LoadTexture direct hit failed: %v", err)
	}
	if tex, err := gm.LoadTexture("nope_txd", "veh_paint"); err != nil || tex == nil {
		t.Fatalf("LoadTexture fallback vehicle.txd failed: %v", err)
	}
	if _, err := gm.LoadTexture("nope_txd", "missing_tex"); err == nil {
		t.Fatalf("expected error on missing texture")
	}

	// World raycast, ground probe, interior filter, and RemovedBuilding suppression.
	// PershingPool (4206) is placed at (1479.55, -1639.61, 13.65) in make_game.py.
	if _, _, ok := gm.GroundZAt(1479.55, -1639.61, 14.0); !ok {
		t.Fatalf("GroundZAt PershingPool failed")
	}
	// Wide sweep fallback (refZ far above +1.5).
	if _, _, ok := gm.GroundZAt(1479.55, -1639.61, 50.0); !ok {
		t.Fatalf("GroundZAt wide sweep failed")
	}
	if _, _, ok := gm.GroundZAt(9999, 9999, 10.0); ok {
		t.Fatalf("GroundZAt empty ocean should miss")
	}
	if _, ok := gm.RaycastWorld(math3d.Vec3{X: 1, Y: 1, Z: 1}, math3d.Vec3{X: 1, Y: 1, Z: 1}); ok {
		t.Fatalf("zero-length ray should miss")
	}
	// Interior mismatch skips world instance.
	int9 := int32(9)
	if _, _, ok := gm.GroundZAtFilteredInInterior(1479.55, -1639.61, 14.0, nil, &int9); ok {
		t.Fatalf("mismatched interior should miss")
	}
	// RemovedBuilding suppresses 4206.
	removals := []scene.RemovedBuilding{
		{ID: 1, ModelID: 9999, Position: math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 13.65}, Radius: 5.0},
		{ID: 2, ModelID: 4206, Position: math3d.Vec3{X: 1479.55, Y: -1639.61, Z: 13.65}, Radius: 5.0},
	}
	if _, _, ok := gm.GroundZAtFiltered(1479.55, -1639.61, 14.0, removals); ok {
		t.Fatalf("removed building should not hit")
	}
	// LOD detection by inst.ModelName, by model table, and unknown model returning false.
	if !gm.IsLodInstance(IplInstance{ModelName: "LOD_direct"}) {
		t.Fatalf("IsLodInstance by inst.ModelName failed")
	}
	if gm.IsLodInstance(IplInstance{ModelID: 999999, ModelName: "normal"}) {
		t.Fatalf("unknown non-lod should return false")
	}
	gm.models[7777] = ModelDef{ID: 7777, ModelName: "LOD_test"}
	if !gm.IsLodInstance(IplInstance{ModelID: 7777}) {
		t.Fatalf("IsLodInstance by model table failed")
	}
	// World instance without collision skipped cleanly in RaycastWorld.
	gm.worldInstances = append(gm.worldInstances, IplInstance{ModelID: 7778, Position: math3d.Vec3{X: 800, Y: 0, Z: 0}, Rotation: math3d.IdentityRwQuat()})
	gm.rebuildIndices()
	if _, ok := gm.RaycastWorld(math3d.Vec3{X: 800, Y: 0, Z: 5}, math3d.Vec3{X: 800, Y: 0, Z: -5}); ok {
		t.Fatalf("instance without collision should not hit")
	}
	if _, ok := gm.RaycastWorld(math3d.Vec3{X: 500, Y: 0, Z: 5}, math3d.Vec3{X: 500, Y: 0, Z: -5}); !ok {
		t.Fatalf("binary IPL raycast (empty inst.ModelName) failed")
	}

	// Workspace custom 0.3.DL mounting: artconfig.txt + Server/models + loose .dff + embedded COL3.
	ws := filepath.Join(tmp, "ws")
	modelsDir := filepath.Join(ws, "Server", "models")
	_ = os.MkdirAll(modelsDir, 0o700)
	_ = os.WriteFile(filepath.Join(ws, "root_only.txd"), fallbackTxd, 0o600)
	_ = os.WriteFile(filepath.Join(modelsDir, "farm_prop.dff"), buildSkinnedDFF(true), 0o600)
	_ = os.WriteFile(filepath.Join(modelsDir, "farm_prop.txd"), fallbackTxd, 0o600)
	_ = os.WriteFile(filepath.Join(modelsDir, "skin_char.dff"), buildSkinnedDFF(false), 0o600)
	_ = os.WriteFile(filepath.Join(modelsDir, "farm_loose.dff"), buildSkinnedDFF(false), 0o600)
	_ = os.WriteFile(filepath.Join(modelsDir, "other_loose.dff"), buildSkinnedDFF(false), 0o600)
	_ = os.MkdirAll(filepath.Join(modelsDir, "subdir"), 0o700)
	art := `
// comment
# hash
invalid line without parens
AddSimpleModel(-1, 19379, -2101, "farm_prop.dff", "farm_prop.txd");
AddCharModel(1, -2102, "skin_char.dff", "root_only.txd");
AddSimpleModel(-1, 19379, -2103, "missing.dff", "missing.txd");
UnknownCall(1, 2);
`
	_ = os.WriteFile(filepath.Join(modelsDir, "artconfig.txt"), []byte(art), 0o600)
	// Pre-occupy -10000 to cover autoID collision loop.
	gm.models[-10000] = ModelDef{ID: -10000, ModelName: "taken"}
	reg := gm.MountWorkspaceModels(ws)
	if reg != 4 {
		t.Fatalf("expected 4 workspace custom models registered, got %d", reg)
	}
	if _, err := gm.LoadModelMesh(-2101); err != nil {
		t.Fatalf("LoadModelMesh custom -2101 failed: %v", err)
	}
	if _, ok := gm.GetCollision(-2101); !ok {
		t.Fatalf("embedded COL3 for custom -2101 missing")
	}
	// Custom DFF missing file error branch.
	gm.customDffPaths[-2101] = filepath.Join(tmp, "deleted.dff")
	if _, err := gm.LoadModelMesh(-2101); err == nil {
		t.Fatalf("expected error on deleted custom DFF")
	}
	// Empty workspace fallback path + processDatFile error branch + indexLooseTxds error branch + addColsFromBytes error branch.
	_ = gm.MountWorkspaceModels(filepath.Join(tmp, "empty_ws"))
	gm.processDatFile(filepath.Join(tmp, "missing.dat"))
	gm.indexLooseTxds(filepath.Join(tmp, "missing_dir"))
	gm.addColsFromBytes([]byte("BAD!\x00\x00\x00\x00"))
	// Model with empty TxdName skipped in SearchTextures.
	gm.models[-9999] = ModelDef{ID: -9999, ModelName: "notxd"}
	_ = gm.SearchTextures("", 100)
}
