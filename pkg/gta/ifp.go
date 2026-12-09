package gta

import (
	"encoding/binary"
	"errors"
	"math"
	"strings"
)

var (
	ErrIfpEOF   = errors.New("unexpected EOF in IFP archive")
	ErrIfpMagic = errors.New("invalid IFP magic")
)

type IfpKeyframe struct {
	Time        float32     `json:"time"`
	Rotation    [4]float32  `json:"rotation"`
	Translation *[3]float32 `json:"translation"`
}

type IfpBoneTrack struct {
	Name      string        `json:"name"`
	BoneID    int32         `json:"bone_id"`
	FrameType int32         `json:"frame_type"`
	Frames    []IfpKeyframe `json:"frames"`
}

type IfpAnimation struct {
	Name     string         `json:"name"`
	Duration float32        `json:"duration"`
	Bones    []IfpBoneTrack `json:"bones"`
}

type IfpLibrary struct {
	Name       string         `json:"name"`
	Animations []IfpAnimation `json:"animations"`
}

type SampledBonePose struct {
	Rotation    [4]float32
	Translation *[3]float32
}

type AnimSummary struct {
	Library   string  `json:"library"`
	Name      string  `json:"name"`
	Duration  float32 `json:"duration"`
	BoneCount int     `json:"bone_count"`
}

func (l *IfpLibrary) Find(name string) *IfpAnimation {
	for i := range l.Animations {
		if strings.EqualFold(l.Animations[i].Name, name) {
			return &l.Animations[i]
		}
	}
	return nil
}

// ParseIFP parses GTA SA (ANP3) or GTA III/VC (ANPK) animation archives.
func ParseIFP(b []byte) (*IfpLibrary, error) {
	if len(b) < 4 {
		return nil, ErrIfpEOF
	}
	switch string(b[:4]) {
	case "ANP3":
		return parseANP3(b)
	case "ANPK":
		return parseANPK(b)
	default:
		return nil, ErrIfpMagic
	}
}

func parseANP3(b []byte) (*IfpLibrary, error) {
	if len(b) < 36 {
		return nil, ErrIfpEOF
	}
	lib := &IfpLibrary{Name: readCStr(b[8:32])}
	numAnims := int(binary.LittleEndian.Uint32(b[32:36]))
	cur := 36
	for a := 0; a < numAnims && cur+36 <= len(b); a++ {
		animName := readCStr(b[cur : cur+24])
		numObjs := int(binary.LittleEndian.Uint32(b[cur+24 : cur+28]))
		cur += 36
		anim := IfpAnimation{Name: animName}
		for o := 0; o < numObjs && cur+36 <= len(b); o++ {
			boneName := readCStr(b[cur : cur+24])
			frameType := int32(binary.LittleEndian.Uint32(b[cur+24 : cur+28]))
			numFrames := max(int(int32(binary.LittleEndian.Uint32(b[cur+28:cur+32]))), 0)
			boneID := int32(binary.LittleEndian.Uint32(b[cur+32 : cur+36]))
			cur += 36
			stride := 10
			if frameType == 4 {
				stride = 16
			}
			track := IfpBoneTrack{Name: boneName, BoneID: boneID, FrameType: frameType}
			for f := 0; f < numFrames && cur+stride <= len(b); f++ {
				qx := float32(int16(binary.LittleEndian.Uint16(b[cur:cur+2]))) / 4096.0
				qy := float32(int16(binary.LittleEndian.Uint16(b[cur+2:cur+4]))) / 4096.0
				qz := float32(int16(binary.LittleEndian.Uint16(b[cur+4:cur+6]))) / 4096.0
				qw := float32(int16(binary.LittleEndian.Uint16(b[cur+6:cur+8]))) / 4096.0
				t := max(float32(int16(binary.LittleEndian.Uint16(b[cur+8:cur+10])))/60.0, float32(0))
				var trans *[3]float32
				if frameType == 4 {
					v := [3]float32{
						float32(int16(binary.LittleEndian.Uint16(b[cur+10:cur+12]))) / 1024.0,
						float32(int16(binary.LittleEndian.Uint16(b[cur+12:cur+14]))) / 1024.0,
						float32(int16(binary.LittleEndian.Uint16(b[cur+14:cur+16]))) / 1024.0,
					}
					trans = &v
				}
				cur += stride
				if t > anim.Duration {
					anim.Duration = t
				}
				track.Frames = append(track.Frames, IfpKeyframe{
					Time: t, Rotation: NormalizeQuat([4]float32{qx, qy, qz, qw}), Translation: trans,
				})
			}
			anim.Bones = append(anim.Bones, track)
		}
		lib.Animations = append(lib.Animations, anim)
	}
	return lib, nil
}

func readANPKChunk(b []byte, cur int) (tag string, payload []byte, next int, ok bool) {
	if cur+8 > len(b) {
		return "", nil, len(b), false
	}
	tag = string(b[cur : cur+4])
	sz := int(binary.LittleEndian.Uint32(b[cur+4 : cur+8]))
	pStart := cur + 8
	pEnd := min(pStart+sz, len(b))
	padded := (sz + 3) &^ 3
	return tag, b[pStart:pEnd], min(pStart+padded, len(b)), true
}

func parseANPK(b []byte) (*IfpLibrary, error) {
	_, body, _, ok := readANPKChunk(b, 0)
	if !ok {
		return nil, ErrIfpEOF
	}
	lib := &IfpLibrary{}
	cur := 0
	pendingName := ""
	for cur < len(body) {
		tag, payload, next, ok := readANPKChunk(body, cur)
		if !ok {
			break
		}
		cur = next
		switch tag {
		case "INFO":
			if len(payload) > 4 {
				lib.Name = readCStr(payload[4:])
			}
		case "NAME":
			pendingName = readCStr(payload)
		case "DGAN":
			anim := parseDGAN(pendingName, payload)
			lib.Animations = append(lib.Animations, anim)
		}
	}
	return lib, nil
}

func parseDGAN(name string, body []byte) IfpAnimation {
	anim := IfpAnimation{Name: name}
	cur := 0
	for cur < len(body) {
		tag, payload, next, ok := readANPKChunk(body, cur)
		if !ok {
			break
		}
		cur = next
		if tag == "CPAN" {
			track, dur := parseCPAN(payload)
			if dur > anim.Duration {
				anim.Duration = dur
			}
			anim.Bones = append(anim.Bones, track)
		}
	}
	return anim
}

func parseCPAN(body []byte) (IfpBoneTrack, float32) {
	track := IfpBoneTrack{BoneID: -1}
	var maxT float32
	cur := 0
	for cur < len(body) {
		tag, payload, next, ok := readANPKChunk(body, cur)
		if !ok {
			break
		}
		cur = next
		switch tag {
		case "ANIM":
			if len(payload) >= 28 {
				track.Name = readCStr(payload[:28])
			}
			if len(payload) >= 44 {
				track.BoneID = int32(binary.LittleEndian.Uint32(payload[40:44]))
			}
		case "KR00", "KRT0", "KRTS":
			stride, hasTrans, timeOff := 20, false, 16
			track.FrameType = 3
			if tag == "KRT0" {
				stride, hasTrans, timeOff, track.FrameType = 32, true, 28, 4
			} else if tag == "KRTS" {
				stride, hasTrans, timeOff, track.FrameType = 44, true, 40, 4
			}
			for off := 0; off+stride <= len(payload); off += stride {
				rf := func(i int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(payload[off+i : off+i+4])) }
				rot := NormalizeQuat([4]float32{rf(0), rf(4), rf(8), rf(12)})
				var trans *[3]float32
				if hasTrans {
					v := [3]float32{rf(16), rf(20), rf(24)}
					trans = &v
				}
				t := max(rf(timeOff), float32(0))
				if t > maxT {
					maxT = t
				}
				track.Frames = append(track.Frames, IfpKeyframe{Time: t, Rotation: rot, Translation: trans})
			}
		}
	}
	return track, maxT
}

func NormalizeQuat(q [4]float32) [4]float32 {
	l := float32(math.Sqrt(float64(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])))
	if l <= 1e-6 {
		return [4]float32{0, 0, 0, 1}
	}
	return [4]float32{q[0] / l, q[1] / l, q[2] / l, q[3] / l}
}

func SlerpQuat(a, b [4]float32, alpha float32) [4]float32 {
	dot := a[0]*b[0] + a[1]*b[1] + a[2]*b[2] + a[3]*b[3]
	if dot < 0 {
		dot = -dot
		b = [4]float32{-b[0], -b[1], -b[2], -b[3]}
	}
	if dot > 0.9995 {
		return NormalizeQuat([4]float32{
			a[0] + (b[0]-a[0])*alpha,
			a[1] + (b[1]-a[1])*alpha,
			a[2] + (b[2]-a[2])*alpha,
			a[3] + (b[3]-a[3])*alpha,
		})
	}
	theta0 := math.Acos(float64(dot))
	theta := theta0 * float64(alpha)
	s0 := float32(math.Sin(theta0-theta) / math.Sin(theta0))
	s1 := float32(math.Sin(theta) / math.Sin(theta0))
	return NormalizeQuat([4]float32{
		s0*a[0] + s1*b[0], s0*a[1] + s1*b[1], s0*a[2] + s1*b[2], s0*a[3] + s1*b[3],
	})
}

func (a *IfpAnimation) SampleBonePose(boneID *int32, boneName string, timeSec float32, looped bool) (SampledBonePose, bool) {
	var track *IfpBoneTrack
	if boneID != nil {
		for i := range a.Bones {
			if a.Bones[i].BoneID == *boneID {
				track = &a.Bones[i]
				break
			}
		}
	}
	if track == nil {
		trimmed := strings.TrimSpace(boneName)
		for i := range a.Bones {
			if strings.EqualFold(strings.TrimSpace(a.Bones[i].Name), trimmed) {
				track = &a.Bones[i]
				break
			}
		}
	}
	if track == nil || len(track.Frames) == 0 {
		return SampledBonePose{}, false
	}
	if len(track.Frames) == 1 || a.Duration <= 1e-6 {
		f := track.Frames[0]
		return SampledBonePose{Rotation: f.Rotation, Translation: f.Translation}, true
	}
	t := timeSec
	if looped {
		t = float32(math.Mod(float64(t), float64(a.Duration)))
		if t < 0 {
			t += a.Duration
		}
	} else {
		t = max(min(t, a.Duration), float32(0))
	}
	if t <= track.Frames[0].Time {
		f := track.Frames[0]
		return SampledBonePose{Rotation: f.Rotation, Translation: f.Translation}, true
	}
	last := track.Frames[len(track.Frames)-1]
	if t >= last.Time {
		return SampledBonePose{Rotation: last.Rotation, Translation: last.Translation}, true
	}
	lo, hi := 0, len(track.Frames)-1
	for lo+1 < hi {
		mid := (lo + hi) / 2
		if track.Frames[mid].Time <= t {
			lo = mid
		} else {
			hi = mid
		}
	}
	f0, f1 := track.Frames[lo], track.Frames[hi]
	span := max(f1.Time-f0.Time, float32(1e-6))
	alpha := max(min((t-f0.Time)/span, float32(1)), float32(0))
	var trans *[3]float32
	if f0.Translation != nil && f1.Translation != nil {
		v := [3]float32{
			f0.Translation[0] + (f1.Translation[0]-f0.Translation[0])*alpha,
			f0.Translation[1] + (f1.Translation[1]-f0.Translation[1])*alpha,
			f0.Translation[2] + (f1.Translation[2]-f0.Translation[2])*alpha,
		}
		trans = &v
	} else if f0.Translation != nil {
		trans = f0.Translation
	} else if f1.Translation != nil {
		trans = f1.Translation
	}
	return SampledBonePose{Rotation: SlerpQuat(f0.Rotation, f1.Rotation, alpha), Translation: trans}, true
}
