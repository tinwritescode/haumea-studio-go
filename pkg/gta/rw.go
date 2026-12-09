package gta

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	rwStruct           uint32 = 0x0001
	rwString           uint32 = 0x0002
	rwExtension        uint32 = 0x0003
	rwTexture          uint32 = 0x0006
	rwMaterial         uint32 = 0x0007
	rwMaterialList     uint32 = 0x0008
	rwFrameList        uint32 = 0x000E
	rwGeometry         uint32 = 0x000F
	rwClump            uint32 = 0x0010
	rwAtomic           uint32 = 0x0014
	rwTextureNative    uint32 = 0x0015
	rwTextureDict      uint32 = 0x0016
	rwGeometryList     uint32 = 0x001A
	rwSkinPLG          uint32 = 0x0116
	rwHAnimPLG         uint32 = 0x011E
	rwBinMesh          uint32 = 0x050E
	rwRockstarColModel uint32 = 0x0253F2FA
	rwRockstarNodeName uint32 = 0x0253F2FE
)

var (
	ErrRwEOF         = errors.New("unexpected EOF in RenderWare stream")
	ErrRwChunk       = errors.New("invalid RenderWare chunk")
	ErrRwUnsupported = errors.New("unsupported RenderWare texture format")
)

type DffMaterial struct {
	Color       [4]uint8 `json:"color"`
	TextureName *string  `json:"texture_name"`
	MaskName    *string  `json:"mask_name"`
}

type DffSubmesh struct {
	MaterialIndex uint32   `json:"material_index"`
	Indices       []uint32 `json:"indices"`
}

type DffFrame struct {
	Name        string       `json:"name"`
	Rotation    [3][3]float32 `json:"rotation"`
	Position    [3]float32   `json:"position"`
	Parent      int32        `json:"parent"`
	HAnimNodeID *int32       `json:"hanim_node_id"`
}

type HAnimBone struct {
	NodeID    int32  `json:"node_id"`
	NodeIndex uint32 `json:"node_index"`
	Flags     uint32 `json:"flags"`
}

type DffAtomic struct {
	FrameIndex    uint32 `json:"frame_index"`
	GeometryIndex uint32 `json:"geometry_index"`
}

type DffSkin struct {
	NumBones        uint8           `json:"num_bones"`
	BoneIndices     [][4]uint8      `json:"bone_indices"`
	BoneWeights     [][4]float32    `json:"bone_weights"`
	InvBindMatrices [][4][4]float32 `json:"inv_bind_matrices"`
}

type DffGeometry struct {
	Positions      [][3]float32  `json:"positions"`
	Normals        [][3]float32  `json:"normals"`
	UVs            [][2]float32  `json:"uvs"`
	Colors         [][4]uint8    `json:"colors"`
	Materials      []DffMaterial `json:"materials"`
	Submeshes      []DffSubmesh  `json:"submeshes"`
	BoundingSphere [4]float32    `json:"bounding_sphere"`
	Skin           *DffSkin      `json:"skin"`
}

type DffModel struct {
	FrameNames  []string      `json:"frame_names"`
	Frames      []DffFrame    `json:"frames"`
	HAnimBones  []HAnimBone   `json:"hanim_bones"`
	Atomics     []DffAtomic   `json:"atomics"`
	Geometries  []DffGeometry `json:"geometries"`
	EmbeddedCol *ColModel     `json:"-"`
}

type DecodedTexture struct {
	Name   string
	Width  uint32
	Height uint32
	RGBA   []byte
}

type TxdArchive struct {
	Textures []DecodedTexture
}

func (t *TxdArchive) Find(name string) *DecodedTexture {
	for i := range t.Textures {
		if strings.EqualFold(t.Textures[i].Name, name) {
			return &t.Textures[i]
		}
	}
	return nil
}

type rwHeader struct {
	kind    uint32
	size    uint32
	libVer  uint32
	payload []byte
	next    int
}

func unpackRwVersion(stamp uint32) uint32 {
	if (stamp & 0xFFFF0000) != 0 {
		return (((stamp >> 14) & 0x3FF00) + 0x30000) | ((stamp >> 16) & 0x3F)
	}
	return stamp << 8
}

func readRwChunk(b []byte, cur int) (rwHeader, bool) {
	if cur+12 > len(b) {
		return rwHeader{}, false
	}
	kind := binary.LittleEndian.Uint32(b[cur : cur+4])
	size := binary.LittleEndian.Uint32(b[cur+4 : cur+8])
	stamp := binary.LittleEndian.Uint32(b[cur+8 : cur+12])
	pStart := cur + 12
	pEnd := pStart + int(size)
	if pEnd > len(b) {
		return rwHeader{}, false
	}
	return rwHeader{kind: kind, size: size, libVer: unpackRwVersion(stamp), payload: b[pStart:pEnd], next: pEnd}, true
}

func f32LE(b []byte, off int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(b[off : off+4]))
}

// ParseDFF parses a RenderWare Clump (.dff) binary buffer.
func ParseDFF(b []byte) (*DffModel, error) {
	clump, ok := readRwChunk(b, 0)
	if !ok {
		return nil, ErrRwEOF
	}
	if clump.kind != rwClump {
		return nil, fmt.Errorf("%w: expected CLUMP, got 0x%X", ErrRwChunk, clump.kind)
	}
	m := &DffModel{}
	cur := 0
	for cur < len(clump.payload) {
		ch, ok := readRwChunk(clump.payload, cur)
		if !ok {
			break
		}
		cur = ch.next
		switch ch.kind {
		case rwFrameList:
			parseFrameList(ch.payload, m)
		case rwGeometryList:
			parseGeometryList(ch.payload, m)
		case rwAtomic:
			if sub, ok := readRwChunk(ch.payload, 0); ok && sub.kind == rwStruct && len(sub.payload) >= 8 {
				m.Atomics = append(m.Atomics, DffAtomic{
					FrameIndex:    binary.LittleEndian.Uint32(sub.payload[0:4]),
					GeometryIndex: binary.LittleEndian.Uint32(sub.payload[4:8]),
				})
			}
		case rwExtension:
			ecur := 0
			for ecur < len(ch.payload) {
				ech, ok := readRwChunk(ch.payload, ecur)
				if !ok {
					break
				}
				ecur = ech.next
				if ech.kind == rwRockstarColModel {
					if cols, err := ParseColArchive(ech.payload); err == nil && len(cols) > 0 {
						c := cols[0]
						m.EmbeddedCol = &c
					}
				}
			}
		}
	}
	return m, nil
}

func parseFrameList(b []byte, m *DffModel) {
	cur := 0
	extIdx := 0
	for cur < len(b) {
		ch, ok := readRwChunk(b, cur)
		if !ok {
			break
		}
		cur = ch.next
		if ch.kind == rwStruct && len(ch.payload) >= 4 {
			cnt := int(binary.LittleEndian.Uint32(ch.payload[0:4]))
			avail := min(cnt, (len(ch.payload)-4)/56)
			m.Frames = make([]DffFrame, 0, avail)
			m.FrameNames = make([]string, avail)
			for i := 0; i < avail; i++ {
				o := 4 + i*56
				m.Frames = append(m.Frames, DffFrame{
					Rotation: [3][3]float32{
						{f32LE(ch.payload, o), f32LE(ch.payload, o+4), f32LE(ch.payload, o+8)},
						{f32LE(ch.payload, o+12), f32LE(ch.payload, o+16), f32LE(ch.payload, o+20)},
						{f32LE(ch.payload, o+24), f32LE(ch.payload, o+28), f32LE(ch.payload, o+32)},
					},
					Position: [3]float32{f32LE(ch.payload, o+36), f32LE(ch.payload, o+40), f32LE(ch.payload, o+44)},
					Parent:   int32(binary.LittleEndian.Uint32(ch.payload[o+48 : o+52])),
				})
			}
		} else if ch.kind == rwExtension {
			ecur := 0
			for ecur < len(ch.payload) {
				ech, ok := readRwChunk(ch.payload, ecur)
				if !ok {
					break
				}
				ecur = ech.next
				if ech.kind == rwRockstarNodeName && extIdx < len(m.Frames) {
					name := readCStr(ech.payload)
					m.Frames[extIdx].Name = name
					m.FrameNames[extIdx] = name
				} else if ech.kind == rwHAnimPLG && len(ech.payload) >= 12 && extIdx < len(m.Frames) {
					nodeID := int32(binary.LittleEndian.Uint32(ech.payload[4:8]))
					numNodes := int(binary.LittleEndian.Uint32(ech.payload[8:12]))
					m.Frames[extIdx].HAnimNodeID = &nodeID
					if numNodes > 0 && len(m.HAnimBones) == 0 && len(ech.payload) >= 20+numNodes*12 {
						for j := 0; j < numNodes; j++ {
							o := 20 + j*12
							m.HAnimBones = append(m.HAnimBones, HAnimBone{
								NodeID:    int32(binary.LittleEndian.Uint32(ech.payload[o : o+4])),
								NodeIndex: binary.LittleEndian.Uint32(ech.payload[o+4 : o+8]),
								Flags:     binary.LittleEndian.Uint32(ech.payload[o+8 : o+12]),
							})
						}
					}
				}
			}
			extIdx++
		}
	}
}

func parseGeometryList(b []byte, m *DffModel) {
	cur := 0
	for cur < len(b) {
		ch, ok := readRwChunk(b, cur)
		if !ok {
			break
		}
		cur = ch.next
		if ch.kind == rwGeometry {
			if g, ok := parseGeometry(ch.payload); ok {
				m.Geometries = append(m.Geometries, g)
			}
		}
	}
}

type fallbackTri struct {
	matID uint16
	idx   [3]uint32
}

func parseGeometry(b []byte) (DffGeometry, bool) {
	var g DffGeometry
	var fallback []fallbackTri
	cur := 0
	for cur < len(b) {
		ch, ok := readRwChunk(b, cur)
		if !ok {
			break
		}
		cur = ch.next
		switch ch.kind {
		case rwStruct:
			if len(ch.payload) < 16 {
				return DffGeometry{}, false
			}
			format := binary.LittleEndian.Uint32(ch.payload[0:4])
			numTris := int(binary.LittleEndian.Uint32(ch.payload[4:8]))
			numVerts := int(binary.LittleEndian.Uint32(ch.payload[8:12]))
			p := 16
			if ch.libVer < 0x34000 {
				p += 12
			}
			if (format & 0x01000000) == 0 {
				if (format&0x08) != 0 && p+numVerts*4 <= len(ch.payload) {
					g.Colors = make([][4]uint8, numVerts)
					for i := 0; i < numVerts; i++ {
						copy(g.Colors[i][:], ch.payload[p+i*4:p+i*4+4])
					}
					p += numVerts * 4
				}
				uvSets := int((format >> 16) & 0xFF)
				if uvSets == 0 {
					if (format & 0x80) != 0 {
						uvSets = 2
					} else if (format & 0x04) != 0 {
						uvSets = 1
					}
				}
				if uvSets > 0 && p+uvSets*numVerts*8 <= len(ch.payload) {
					g.UVs = make([][2]float32, numVerts)
					for i := 0; i < numVerts; i++ {
						g.UVs[i] = [2]float32{f32LE(ch.payload, p+i*8), f32LE(ch.payload, p+i*8+4)}
					}
					p += uvSets * numVerts * 8
				}
				if p+numTris*8 <= len(ch.payload) {
					fallback = make([]fallbackTri, numTris)
					for i := 0; i < numTris; i++ {
						v2 := uint32(binary.LittleEndian.Uint16(ch.payload[p : p+2]))
						v1 := uint32(binary.LittleEndian.Uint16(ch.payload[p+2 : p+4]))
						mat := binary.LittleEndian.Uint16(ch.payload[p+4 : p+6])
						v3 := uint32(binary.LittleEndian.Uint16(ch.payload[p+6 : p+8]))
						fallback[i] = fallbackTri{matID: mat, idx: [3]uint32{v1, v2, v3}}
						p += 8
					}
				}
			}
			if p+24 <= len(ch.payload) {
				g.BoundingSphere = [4]float32{f32LE(ch.payload, p), f32LE(ch.payload, p+4), f32LE(ch.payload, p+8), f32LE(ch.payload, p+12)}
				hasVerts := binary.LittleEndian.Uint32(ch.payload[p+16:p+20]) != 0
				hasNorms := binary.LittleEndian.Uint32(ch.payload[p+20:p+24]) != 0
				p += 24
				if hasVerts && p+numVerts*12 <= len(ch.payload) {
					g.Positions = make([][3]float32, numVerts)
					for i := 0; i < numVerts; i++ {
						g.Positions[i] = [3]float32{f32LE(ch.payload, p), f32LE(ch.payload, p+4), f32LE(ch.payload, p+8)}
						p += 12
					}
				}
				if hasNorms && p+numVerts*12 <= len(ch.payload) {
					g.Normals = make([][3]float32, numVerts)
					for i := 0; i < numVerts; i++ {
						g.Normals[i] = [3]float32{f32LE(ch.payload, p), f32LE(ch.payload, p+4), f32LE(ch.payload, p+8)}
						p += 12
					}
				}
			}
		case rwMaterialList:
			mcur := 0
			for mcur < len(ch.payload) {
				mch, ok := readRwChunk(ch.payload, mcur)
				if !ok {
					break
				}
				mcur = mch.next
				if mch.kind == rwMaterial {
					g.Materials = append(g.Materials, parseMaterial(mch.payload))
				}
			}
		case rwExtension:
			ecur := 0
			for ecur < len(ch.payload) {
				ech, ok := readRwChunk(ch.payload, ecur)
				if !ok {
					break
				}
				ecur = ech.next
				if ech.kind == rwBinMesh {
					g.Submeshes = parseBinMesh(ech.payload)
				} else if ech.kind == rwSkinPLG {
					g.Skin = parseSkinPLG(ech.payload, len(g.Positions))
				}
			}
		}
	}
	if len(g.Submeshes) == 0 && len(fallback) > 0 {
		byMat := map[uint16][]uint32{}
		for _, t := range fallback {
			byMat[t.matID] = append(byMat[t.matID], t.idx[0], t.idx[1], t.idx[2])
		}
		keys := make([]int, 0, len(byMat))
		for k := range byMat {
			keys = append(keys, int(k))
		}
		sort.Ints(keys)
		for _, k := range keys {
			g.Submeshes = append(g.Submeshes, DffSubmesh{MaterialIndex: uint32(k), Indices: byMat[uint16(k)]})
		}
	}
	return g, true
}

func parseMaterial(b []byte) DffMaterial {
	mat := DffMaterial{Color: [4]uint8{255, 255, 255, 255}}
	cur := 0
	for cur < len(b) {
		ch, ok := readRwChunk(b, cur)
		if !ok {
			break
		}
		cur = ch.next
		if ch.kind == rwStruct && len(ch.payload) >= 8 {
			copy(mat.Color[:], ch.payload[4:8])
		} else if ch.kind == rwTexture {
			tcur, strIdx := 0, 0
			for tcur < len(ch.payload) {
				tch, ok := readRwChunk(ch.payload, tcur)
				if !ok {
					break
				}
				tcur = tch.next
				if tch.kind == rwString {
					s := readCStr(tch.payload)
					if strIdx == 0 && s != "" {
						mat.TextureName = &s
					} else if strIdx == 1 && s != "" {
						mat.MaskName = &s
					}
					strIdx++
				}
			}
		}
	}
	return mat
}

func parseBinMesh(b []byte) []DffSubmesh {
	if len(b) < 12 {
		return nil
	}
	isStrip := (binary.LittleEndian.Uint32(b[0:4]) & 1) != 0
	numSplits := int(binary.LittleEndian.Uint32(b[4:8]))
	p := 12
	out := make([]DffSubmesh, 0, numSplits)
	for s := 0; s < numSplits && p+8 <= len(b); s++ {
		cnt := int(binary.LittleEndian.Uint32(b[p : p+4]))
		matIdx := binary.LittleEndian.Uint32(b[p+4 : p+8])
		p += 8
		if p+cnt*4 > len(b) {
			break
		}
		raw := make([]uint32, cnt)
		for i := 0; i < cnt; i++ {
			raw[i] = binary.LittleEndian.Uint32(b[p+i*4 : p+i*4+4])
		}
		p += cnt * 4
		indices := raw
		if isStrip {
			indices = nil
			for i := 0; i+2 < len(raw); i++ {
				a, bIdx, c := raw[i], raw[i+1], raw[i+2]
				if i%2 == 1 {
					bIdx, c = c, bIdx
				}
				if a != bIdx && bIdx != c && a != c {
					indices = append(indices, a, bIdx, c)
				}
			}
		}
		out = append(out, DffSubmesh{MaterialIndex: matIdx, Indices: indices})
	}
	return out
}

func parseSkinPLG(b []byte, numVerts int) *DffSkin {
	if len(b) < 4 {
		return nil
	}
	numBones, numUsed, maxWeights := b[0], int(b[1]), b[2]
	p := 4 + numUsed
	if p+numVerts*4+numVerts*16 > len(b) {
		return nil
	}
	skin := &DffSkin{
		NumBones:    numBones,
		BoneIndices: make([][4]uint8, numVerts),
		BoneWeights: make([][4]float32, numVerts),
	}
	for i := 0; i < numVerts; i++ {
		copy(skin.BoneIndices[i][:], b[p+i*4:p+i*4+4])
	}
	p += numVerts * 4
	for i := 0; i < numVerts; i++ {
		o := p + i*16
		skin.BoneWeights[i] = [4]float32{f32LE(b, o), f32LE(b, o+4), f32LE(b, o+8), f32LE(b, o+12)}
	}
	p += numVerts * 16
	skin.InvBindMatrices = make([][4][4]float32, 0, numBones)
	for i := 0; i < int(numBones); i++ {
		if maxWeights == 0 && p+4 <= len(b) {
			p += 4
		}
		if p+64 > len(b) {
			return nil
		}
		var mat [4][4]float32
		for r := 0; r < 4; r++ {
			for c := 0; c < 4; c++ {
				mat[r][c] = f32LE(b, p+(r*4+c)*4)
			}
		}
		mat[0][3], mat[1][3], mat[2][3], mat[3][3] = 0, 0, 0, 1
		skin.InvBindMatrices = append(skin.InvBindMatrices, mat)
		p += 64
	}
	return skin
}

// ParseTXD parses a RenderWare Texture Dictionary (.txd) into RGBA8 textures.
func ParseTXD(b []byte) (*TxdArchive, error) {
	dict, ok := readRwChunk(b, 0)
	if !ok {
		return nil, ErrRwEOF
	}
	if dict.kind != rwTextureDict {
		return nil, fmt.Errorf("%w: expected TEXTURE_DICT, got 0x%X", ErrRwChunk, dict.kind)
	}
	arch := &TxdArchive{}
	cur := 0
	for cur < len(dict.payload) {
		ch, ok := readRwChunk(dict.payload, cur)
		if !ok {
			break
		}
		cur = ch.next
		if ch.kind == rwTextureNative {
			if tex, err := parseTextureNative(ch.payload); err == nil {
				arch.Textures = append(arch.Textures, tex)
			}
		}
	}
	return arch, nil
}

// ParseTXDTextureNames performs a fast header-only scan of texture names in a TXD.
func ParseTXDTextureNames(b []byte) []string {
	dict, ok := readRwChunk(b, 0)
	if !ok || dict.kind != rwTextureDict {
		return nil
	}
	var names []string
	cur := 0
	for cur < len(dict.payload) {
		ch, ok := readRwChunk(dict.payload, cur)
		if !ok {
			break
		}
		cur = ch.next
		if ch.kind == rwTextureNative {
			if sub, ok := readRwChunk(ch.payload, 0); ok && sub.kind == rwStruct && len(sub.payload) >= 40 {
				plat := binary.LittleEndian.Uint32(sub.payload[0:4])
				if plat == 8 || plat == 9 {
					if name := readCStr(sub.payload[8:40]); name != "" {
						names = append(names, name)
					}
				}
			}
		}
	}
	return names
}

func parseTextureNative(b []byte) (DecodedTexture, error) {
	sub, ok := readRwChunk(b, 0)
	if !ok || sub.kind != rwStruct || len(sub.payload) < 92 {
		return DecodedTexture{}, ErrRwEOF
	}
	p := sub.payload
	plat := binary.LittleEndian.Uint32(p[0:4])
	if plat != 8 && plat != 9 {
		return DecodedTexture{}, ErrRwUnsupported
	}
	name := readCStr(p[8:40])
	rasterFmt := binary.LittleEndian.Uint32(p[72:76])
	d3dOrAlpha := binary.LittleEndian.Uint32(p[76:80])
	w := uint32(binary.LittleEndian.Uint16(p[80:82]))
	h := uint32(binary.LittleEndian.Uint16(p[82:84]))
	depth := p[84]
	flagsOrComp := p[87]
	if w == 0 || h == 0 || w > 4096 || h > 4096 {
		return DecodedTexture{}, ErrRwUnsupported
	}
	off := 88
	var palette []byte
	if (rasterFmt & 0x2000) != 0 {
		if off+1024 > len(p) {
			return DecodedTexture{}, ErrRwEOF
		}
		palette = p[off : off+1024]
		off += 1024
	}
	if off+4 > len(p) {
		return DecodedTexture{}, ErrRwEOF
	}
	dataSize := int(binary.LittleEndian.Uint32(p[off : off+4]))
	off += 4
	if off+dataSize > len(p) {
		return DecodedTexture{}, ErrRwEOF
	}
	rgba, err := decodePCRaster(plat, rasterFmt, d3dOrAlpha, depth, flagsOrComp, w, h, palette, p[off:off+dataSize])
	if err != nil {
		return DecodedTexture{}, err
	}
	return DecodedTexture{Name: name, Width: w, Height: h, RGBA: rgba}, nil
}

func decodePCRaster(plat, rasterFmt, d3dOrAlpha uint32, depth, comp uint8, w, h uint32, palette, pix []byte) ([]byte, error) {
	nPix := int(w * h)
	if palette != nil {
		if len(pix) < nPix {
			return nil, ErrRwEOF
		}
		out := make([]byte, nPix*4)
		for i := 0; i < nPix; i++ {
			pi := int(pix[i]) * 4
			copy(out[i*4:i*4+4], palette[pi:pi+4])
		}
		return out, nil
	}
	fourcc := string([]byte{byte(d3dOrAlpha), byte(d3dOrAlpha >> 8), byte(d3dOrAlpha >> 16), byte(d3dOrAlpha >> 24)})
	switch {
	case (plat == 9 && fourcc == "DXT1") || (plat == 8 && comp == 1):
		return DecodeDXT1(pix, w, h), nil
	case (plat == 9 && fourcc == "DXT3") || (plat == 8 && comp == 3):
		return DecodeDXT3(pix, w, h), nil
	case (plat == 9 && fourcc == "DXT5") || (plat == 8 && comp == 5):
		return DecodeDXT5(pix, w, h), nil
	}
	fmtBits := rasterFmt & 0x0F00
	out := make([]byte, nPix*4)
	switch depth {
	case 32:
		if len(pix) < nPix*4 {
			return nil, ErrRwEOF
		}
		forceOpaque := fmtBits == 0x0600 || (plat == 9 && d3dOrAlpha == 22)
		for i := 0; i < nPix; i++ {
			out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = pix[i*4+2], pix[i*4+1], pix[i*4], pix[i*4+3]
			if forceOpaque {
				out[i*4+3] = 255
			}
		}
		return out, nil
	case 24:
		if len(pix) < nPix*3 {
			return nil, ErrRwEOF
		}
		for i := 0; i < nPix; i++ {
			out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = pix[i*3+2], pix[i*3+1], pix[i*3], 255
		}
		return out, nil
	case 16:
		if len(pix) < nPix*2 {
			return nil, ErrRwEOF
		}
		for i := 0; i < nPix; i++ {
			v := binary.LittleEndian.Uint16(pix[i*2 : i*2+2])
			switch fmtBits {
			case 0x0100: // ARGB1555
				a := uint8(0)
				if (v & 0x8000) != 0 {
					a = 255
				}
				out[i*4] = uint8(((v >> 10) & 31) * 255 / 31)
				out[i*4+1] = uint8(((v >> 5) & 31) * 255 / 31)
				out[i*4+2] = uint8((v & 31) * 255 / 31)
				out[i*4+3] = a
			case 0x0300: // ARGB4444
				out[i*4] = uint8(((v >> 8) & 15) * 17)
				out[i*4+1] = uint8(((v >> 4) & 15) * 17)
				out[i*4+2] = uint8((v & 15) * 17)
				out[i*4+3] = uint8(((v >> 12) & 15) * 17)
			default: // RGB565
				r, g, b := unpackRGB565(v)
				out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = r, g, b, 255
			}
		}
		return out, nil
	default:
		return nil, ErrRwUnsupported
	}
}

func unpackRGB565(v uint16) (uint8, uint8, uint8) {
	return uint8(((v >> 11) & 31) * 255 / 31),
		uint8(((v >> 5) & 63) * 255 / 63),
		uint8((v & 31) * 255 / 31)
}

func decodeDXTColorBlock(blk []byte, allowTransparent bool) [4][4]uint8 {
	c0 := binary.LittleEndian.Uint16(blk[0:2])
	c1 := binary.LittleEndian.Uint16(blk[2:4])
	r0, g0, b0 := unpackRGB565(c0)
	r1, g1, b1 := unpackRGB565(c1)
	var pal [4][4]uint8
	pal[0] = [4]uint8{r0, g0, b0, 255}
	pal[1] = [4]uint8{r1, g1, b1, 255}
	if !allowTransparent || c0 > c1 {
		pal[2] = [4]uint8{uint8((2*int(r0) + int(r1)) / 3), uint8((2*int(g0) + int(g1)) / 3), uint8((2*int(b0) + int(b1)) / 3), 255}
		pal[3] = [4]uint8{uint8((int(r0) + 2*int(r1)) / 3), uint8((int(g0) + 2*int(g1)) / 3), uint8((int(b0) + 2*int(b1)) / 3), 255}
	} else {
		pal[2] = [4]uint8{uint8((int(r0) + int(r1)) / 2), uint8((int(g0) + int(g1)) / 2), uint8((int(b0) + int(b1)) / 2), 255}
		pal[3] = [4]uint8{0, 0, 0, 0}
	}
	return pal
}

func DecodeDXT1(src []byte, w, h uint32) []byte {
	out := make([]byte, w*h*4)
	bw, bh := (w+3)/4, (h+3)/4
	for by := uint32(0); by < bh; by++ {
		for bx := uint32(0); bx < bw; bx++ {
			off := int(by*bw+bx) * 8
			if off+8 > len(src) {
				continue
			}
			pal := decodeDXTColorBlock(src[off:off+8], true)
			bits := binary.LittleEndian.Uint32(src[off+4 : off+8])
			for py := uint32(0); py < 4; py++ {
				for px := uint32(0); px < 4; px++ {
					x, y := bx*4+px, by*4+py
					if x < w && y < h {
						c := pal[(bits>>(2*(py*4+px)))&3]
						copy(out[(y*w+x)*4:], c[:])
					}
				}
			}
		}
	}
	return out
}

func DecodeDXT3(src []byte, w, h uint32) []byte {
	out := make([]byte, w*h*4)
	bw, bh := (w+3)/4, (h+3)/4
	for by := uint32(0); by < bh; by++ {
		for bx := uint32(0); bx < bw; bx++ {
			off := int(by*bw+bx) * 16
			if off+16 > len(src) {
				continue
			}
			alphaBits := binary.LittleEndian.Uint64(src[off : off+8])
			pal := decodeDXTColorBlock(src[off+8:off+16], false)
			bits := binary.LittleEndian.Uint32(src[off+12 : off+16])
			for py := uint32(0); py < 4; py++ {
				for px := uint32(0); px < 4; px++ {
					x, y := bx*4+px, by*4+py
					if x < w && y < h {
						idx := py*4 + px
						c := pal[(bits>>(2*idx))&3]
						c[3] = uint8(((alphaBits >> (4 * idx)) & 0xF) * 17)
						copy(out[(y*w+x)*4:], c[:])
					}
				}
			}
		}
	}
	return out
}

func DecodeDXT5(src []byte, w, h uint32) []byte {
	out := make([]byte, w*h*4)
	bw, bh := (w+3)/4, (h+3)/4
	for by := uint32(0); by < bh; by++ {
		for bx := uint32(0); bx < bw; bx++ {
			off := int(by*bw+bx) * 16
			if off+16 > len(src) {
				continue
			}
			a0, a1 := int(src[off]), int(src[off+1])
			var lut [8]uint8
			lut[0], lut[1] = uint8(a0), uint8(a1)
			if a0 > a1 {
				for i := 1; i <= 6; i++ {
					lut[i+1] = uint8(((7-i)*a0 + i*a1) / 7)
				}
			} else {
				for i := 1; i <= 4; i++ {
					lut[i+1] = uint8(((5-i)*a0 + i*a1) / 5)
				}
				lut[6], lut[7] = 0, 255
			}
			var aBits uint64
			for i := 0; i < 6; i++ {
				aBits |= uint64(src[off+2+i]) << (8 * i)
			}
			pal := decodeDXTColorBlock(src[off+8:off+16], false)
			bits := binary.LittleEndian.Uint32(src[off+12 : off+16])
			for py := uint32(0); py < 4; py++ {
				for px := uint32(0); px < 4; px++ {
					x, y := bx*4+px, by*4+py
					if x < w && y < h {
						idx := py*4 + px
						c := pal[(bits>>(2*idx))&3]
						c[3] = lut[(aBits>>(3*idx))&7]
						copy(out[(y*w+x)*4:], c[:])
					}
				}
			}
		}
	}
	return out
}

func (m *DffModel) IsSkinned() bool {
	for i := range m.Geometries {
		if m.Geometries[i].Skin != nil {
			return true
		}
	}
	return false
}

func mat4Identity() [4][4]float32 {
	return [4][4]float32{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}
}

func mat4FromRwFrame(r [3][3]float32, p [3]float32) [4][4]float32 {
	return [4][4]float32{
		{r[0][0], r[0][1], r[0][2], 0},
		{r[1][0], r[1][1], r[1][2], 0},
		{r[2][0], r[2][1], r[2][2], 0},
		{p[0], p[1], p[2], 1},
	}
}

func mat4Mul(a, b [4][4]float32) [4][4]float32 {
	var out [4][4]float32
	for r := 0; r < 4; r++ {
		for c := 0; c < 4; c++ {
			out[r][c] = a[r][0]*b[0][c] + a[r][1]*b[1][c] + a[r][2]*b[2][c] + a[r][3]*b[3][c]
		}
	}
	return out
}

func mat4TransformPoint(m [4][4]float32, p [3]float32) [3]float32 {
	return [3]float32{
		p[0]*m[0][0] + p[1]*m[1][0] + p[2]*m[2][0] + m[3][0],
		p[0]*m[0][1] + p[1]*m[1][1] + p[2]*m[2][1] + m[3][1],
		p[0]*m[0][2] + p[1]*m[1][2] + p[2]*m[2][2] + m[3][2],
	}
}

func mat4TransformDir(m [4][4]float32, d [3]float32) [3]float32 {
	return [3]float32{
		d[0]*m[0][0] + d[1]*m[1][0] + d[2]*m[2][0],
		d[0]*m[0][1] + d[1]*m[1][1] + d[2]*m[2][1],
		d[0]*m[0][2] + d[1]*m[1][2] + d[2]*m[2][2],
	}
}

func quatToRwMat3(q [4]float32) [3][3]float32 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	xx, yy, zz := x*x, y*y, z*z
	xy, xz, yz := x*y, x*z, y*z
	wx, wy, wz := w*x, w*y, w*z
	return [3][3]float32{
		{1 - 2*(yy+zz), 2 * (xy + wz), 2 * (xz - wy)},
		{2 * (xy - wz), 1 - 2*(xx+zz), 2 * (yz + wx)},
		{2 * (xz + wy), 2 * (yz - wx), 1 - 2*(xx+yy)},
	}
}

func (m *DffModel) computeFrameWorldMatrices(anim *IfpAnimation, timeSec float32, looped bool) [][4][4]float32 {
	n := len(m.Frames)
	locals := make([][4][4]float32, n)
	var rootNodeID *int32
	if m.IsSkinned() && len(m.HAnimBones) > 0 {
		id := m.HAnimBones[0].NodeID
		rootNodeID = &id
	}
	for i, f := range m.Frames {
		rot := f.Rotation
		pos := f.Position
		if rootNodeID != nil && f.HAnimNodeID != nil && *f.HAnimNodeID == *rootNodeID {
			rot = [3][3]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
		}
		if anim != nil {
			if pose, ok := anim.SampleBonePose(f.HAnimNodeID, f.Name, timeSec, looped); ok {
				rot = quatToRwMat3(pose.Rotation)
				if pose.Translation != nil {
					pos = [3]float32{pos[0] + pose.Translation[0], pos[1] + pose.Translation[1], pos[2] + pose.Translation[2]}
				}
			}
		}
		locals[i] = mat4FromRwFrame(rot, pos)
	}
	worlds := make([][4][4]float32, n)
	done := make([]bool, n)
	var resolve func(idx, depth int) [4][4]float32
	resolve = func(idx, depth int) [4][4]float32 {
		if done[idx] {
			return worlds[idx]
		}
		p := int(m.Frames[idx].Parent)
		if p >= 0 && p < n && p != idx && depth < 64 {
			worlds[idx] = mat4Mul(locals[idx], resolve(p, depth+1))
		} else {
			worlds[idx] = locals[idx]
		}
		done[idx] = true
		return worlds[idx]
	}
	for i := 0; i < n; i++ {
		resolve(i, 0)
	}
	return worlds
}

func cloneGeom(g DffGeometry) DffGeometry {
	out := g
	out.Positions = append([][3]float32(nil), g.Positions...)
	out.Normals = append([][3]float32(nil), g.Normals...)
	out.UVs = append([][2]float32(nil), g.UVs...)
	out.Colors = append([][4]uint8(nil), g.Colors...)
	out.Materials = append([]DffMaterial(nil), g.Materials...)
	out.Submeshes = make([]DffSubmesh, len(g.Submeshes))
	for i, sm := range g.Submeshes {
		out.Submeshes[i] = DffSubmesh{MaterialIndex: sm.MaterialIndex, Indices: append([]uint32(nil), sm.Indices...)}
	}
	return out
}

func transformGeom(g DffGeometry, mat [4][4]float32, mirrorX bool) DffGeometry {
	out := cloneGeom(g)
	for i, p := range out.Positions {
		if mirrorX {
			p[0] = -p[0]
		}
		out.Positions[i] = mat4TransformPoint(mat, p)
	}
	for i, n := range out.Normals {
		if mirrorX {
			n[0] = -n[0]
		}
		tn := mat4TransformDir(mat, n)
		l := float32(math.Sqrt(float64(tn[0]*tn[0] + tn[1]*tn[1] + tn[2]*tn[2])))
		if l > 1e-6 {
			tn[0] /= l
			tn[1] /= l
			tn[2] /= l
		}
		out.Normals[i] = tn
	}
	if mirrorX {
		for s := range out.Submeshes {
			idx := out.Submeshes[s].Indices
			for i := 0; i+2 < len(idx); i += 3 {
				idx[i+1], idx[i+2] = idx[i+2], idx[i+1]
			}
		}
	}
	return out
}

// PosedGeometries evaluates CPU skinning or rigid multi-atomic/wheel instancing.
func (m *DffModel) PosedGeometries(anim *IfpAnimation, timeSec float32, looped bool) []DffGeometry {
	if m.IsSkinned() && len(m.Frames) > 0 {
		worlds := m.computeFrameWorldMatrices(anim, timeSec, looped)
		nodeToFrame := map[int32]int{}
		for i, f := range m.Frames {
			if f.HAnimNodeID != nil {
				nodeToFrame[*f.HAnimNodeID] = i
			}
		}
		out := make([]DffGeometry, 0, len(m.Geometries))
		for _, g := range m.Geometries {
			cg := cloneGeom(g)
			if g.Skin != nil {
				nb := len(g.Skin.InvBindMatrices)
				skinMats := make([][4][4]float32, nb)
				for b := 0; b < nb; b++ {
					fi := -1
					for _, hb := range m.HAnimBones {
						if int(hb.NodeIndex) == b {
							if idx, ok := nodeToFrame[hb.NodeID]; ok {
								fi = idx
							}
							break
						}
					}
					if fi < 0 && b < len(m.HAnimBones) {
						if idx, ok := nodeToFrame[m.HAnimBones[b].NodeID]; ok {
							fi = idx
						}
					}
					if fi < 0 {
						fi = b + 1
					}
					wMat := mat4Identity()
					if fi >= 0 && fi < len(worlds) {
						wMat = worlds[fi]
					}
					skinMats[b] = mat4Mul(g.Skin.InvBindMatrices[b], wMat)
				}
				for v := range g.Positions {
					if v >= len(g.Skin.BoneIndices) || v >= len(g.Skin.BoneWeights) {
						continue
					}
					var accP, accN [3]float32
					var wSum float32
					for slot := 0; slot < 4; slot++ {
						wt := g.Skin.BoneWeights[v][slot]
						bi := int(g.Skin.BoneIndices[v][slot])
						if wt <= 1e-6 || bi >= len(skinMats) {
							continue
						}
						tp := mat4TransformPoint(skinMats[bi], g.Positions[v])
						accP[0] += tp[0] * wt
						accP[1] += tp[1] * wt
						accP[2] += tp[2] * wt
						if v < len(g.Normals) {
							tn := mat4TransformDir(skinMats[bi], g.Normals[v])
							accN[0] += tn[0] * wt
							accN[1] += tn[1] * wt
							accN[2] += tn[2] * wt
						}
						wSum += wt
					}
					if wSum > 1e-5 {
						cg.Positions[v] = [3]float32{accP[0] / wSum, accP[1] / wSum, accP[2] / wSum}
						if v < len(cg.Normals) {
							l := float32(math.Sqrt(float64(accN[0]*accN[0] + accN[1]*accN[1] + accN[2]*accN[2])))
							if l > 1e-6 {
								cg.Normals[v] = [3]float32{accN[0] / l, accN[1] / l, accN[2] / l}
							}
						}
					}
				}
			}
			out = append(out, cg)
		}
		return out
	}

	if len(m.Atomics) > 0 && len(m.Frames) > 0 && len(m.Geometries) > 1 {
		worlds := m.computeFrameWorldMatrices(anim, timeSec, looped)
		var out []DffGeometry
		var wheelGeom *DffGeometry
		wheelSrcFrame := -1
		for _, a := range m.Atomics {
			fi, gi := int(a.FrameIndex), int(a.GeometryIndex)
			if fi >= len(m.Frames) || gi >= len(m.Geometries) {
				continue
			}
			lower := strings.ToLower(m.Frames[fi].Name)
			if strings.HasSuffix(lower, "_dam") || strings.HasSuffix(lower, "_vlo") || strings.HasSuffix(lower, "_lo") || strings.Contains(lower, "chassis_vlo") {
				continue
			}
			if lower == "wheel" || strings.HasPrefix(lower, "wheel_") {
				gCopy := cloneGeom(m.Geometries[gi])
				wheelGeom = &gCopy
				wheelSrcFrame = fi
			}
			out = append(out, transformGeom(m.Geometries[gi], worlds[fi], false))
		}
		if wheelGeom != nil {
			srcParent := int(m.Frames[wheelSrcFrame].Parent)
			for fi, f := range m.Frames {
				if fi == wheelSrcFrame || fi == srcParent {
					continue
				}
				lower := strings.ToLower(f.Name)
				if strings.HasPrefix(lower, "wheel_") && strings.HasSuffix(lower, "_dummy") {
					out = append(out, transformGeom(*wheelGeom, worlds[fi], strings.Contains(lower, "_l")))
				}
			}
		}
		return out
	}

	out := make([]DffGeometry, len(m.Geometries))
	for i, g := range m.Geometries {
		out[i] = cloneGeom(g)
	}
	return out
}

// EncodeMeshBinary encodes the primary geometry of a DffModel into HM3D binary format.
func EncodeMeshBinary(m *DffModel) []byte {
	if len(m.Geometries) == 0 {
		out := make([]byte, 32)
		copy(out[:4], "HM3D")
		return out
	}
	g := m.Geometries[0]
	var indices []uint32
	for _, sm := range g.Submeshes {
		indices = append(indices, sm.Indices...)
	}
	vCount, iCount := len(g.Positions), len(indices)
	var flags uint32
	if len(g.Colors) > 0 {
		flags |= 1
	}
	if len(g.UVs) > 0 {
		flags |= 2
	}
	if len(g.Normals) > 0 {
		flags |= 4
	}
	buf := make([]byte, 0, 32+36*vCount+4*iCount)
	buf = append(buf, "HM3D"...)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(vCount))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(iCount))
	buf = binary.LittleEndian.AppendUint32(buf, flags)
	for _, s := range g.BoundingSphere {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(s))
	}
	for _, p := range g.Positions {
		buf = appendF32(buf, p[0], p[1], p[2])
	}
	for i := 0; i < vCount; i++ {
		if i < len(g.Normals) {
			buf = appendF32(buf, g.Normals[i][0], g.Normals[i][1], g.Normals[i][2])
		} else {
			buf = appendF32(buf, 0, 0, 1)
		}
	}
	for i := 0; i < vCount; i++ {
		if i < len(g.UVs) {
			buf = appendF32(buf, g.UVs[i][0], g.UVs[i][1])
		} else {
			buf = appendF32(buf, 0, 0)
		}
	}
	for i := 0; i < vCount; i++ {
		if i < len(g.Colors) {
			buf = append(buf, g.Colors[i][0], g.Colors[i][1], g.Colors[i][2], g.Colors[i][3])
		} else {
			buf = append(buf, 255, 255, 255, 255)
		}
	}
	for _, idx := range indices {
		buf = binary.LittleEndian.AppendUint32(buf, idx)
	}
	return buf
}

// EncodeMultimaterialMeshBinary poses a DffModel at bind pose and encodes HM3M.
func EncodeMultimaterialMeshBinary(m *DffModel) []byte {
	return EncodeMultimaterialMeshBinaryFromGeoms(m.PosedGeometries(nil, 0, true))
}

// EncodeMultimaterialMeshBinaryFromGeoms encodes a list of geometries into HM3M binary format.
func EncodeMultimaterialMeshBinaryFromGeoms(geoms []DffGeometry) []byte {
	if len(geoms) == 0 {
		out := make([]byte, 40)
		copy(out[:4], "HM3M")
		return out
	}
	type hmGroup struct{ start, count, matIdx uint32 }
	var (
		positions [][3]float32
		normals   [][3]float32
		uvs       [][2]float32
		colors    [][4]uint8
		indices   []uint32
		groups    []hmGroup
		materials []DffMaterial
		flags     uint32
	)
	for _, g := range geoms {
		vBase := uint32(len(positions))
		mBase := uint32(len(materials))
		if len(g.Colors) > 0 {
			flags |= 1
		}
		if len(g.UVs) > 0 {
			flags |= 2
		}
		if len(g.Normals) > 0 {
			flags |= 4
		}
		for i, p := range g.Positions {
			positions = append(positions, p)
			if i < len(g.Normals) {
				normals = append(normals, g.Normals[i])
			} else {
				normals = append(normals, [3]float32{0, 0, 1})
			}
			if i < len(g.UVs) {
				uvs = append(uvs, g.UVs[i])
			} else {
				uvs = append(uvs, [2]float32{0, 0})
			}
			if i < len(g.Colors) {
				colors = append(colors, g.Colors[i])
			} else {
				colors = append(colors, [4]uint8{255, 255, 255, 255})
			}
		}
		matCountLocal := uint32(len(g.Materials))
		if matCountLocal == 0 {
			materials = append(materials, DffMaterial{Color: [4]uint8{255, 255, 255, 255}})
			matCountLocal = 1
		} else {
			materials = append(materials, g.Materials...)
		}
		vLimit := uint32(len(g.Positions))
		for _, sm := range g.Submeshes {
			start := uint32(len(indices))
			for i := 0; i+2 < len(sm.Indices); i += 3 {
				a, b, c := sm.Indices[i], sm.Indices[i+1], sm.Indices[i+2]
				if a < vLimit && b < vLimit && c < vLimit {
					indices = append(indices, vBase+a, vBase+b, vBase+c)
				}
			}
			cnt := uint32(len(indices)) - start
			if cnt > 0 {
				mi := mBase + min(sm.MaterialIndex, matCountLocal-1)
				groups = append(groups, hmGroup{start: start, count: cnt, matIdx: mi})
			}
		}
	}
	buf := make([]byte, 0, 40+36*len(positions)+4*len(indices)+12*len(groups)+16*len(materials))
	buf = append(buf, "HM3M"...)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(positions)))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(indices)))
	buf = binary.LittleEndian.AppendUint32(buf, flags)
	for _, s := range geoms[0].BoundingSphere {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(s))
	}
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(groups)))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(materials)))
	for _, p := range positions {
		buf = appendF32(buf, p[0], p[1], p[2])
	}
	for _, n := range normals {
		buf = appendF32(buf, n[0], n[1], n[2])
	}
	for _, uv := range uvs {
		buf = appendF32(buf, uv[0], uv[1])
	}
	for _, c := range colors {
		buf = append(buf, c[0], c[1], c[2], c[3])
	}
	for _, idx := range indices {
		buf = binary.LittleEndian.AppendUint32(buf, idx)
	}
	for _, gr := range groups {
		buf = binary.LittleEndian.AppendUint32(buf, gr.start)
		buf = binary.LittleEndian.AppendUint32(buf, gr.count)
		buf = binary.LittleEndian.AppendUint32(buf, gr.matIdx)
	}
	for _, mat := range materials {
		buf = append(buf, mat.Color[0], mat.Color[1], mat.Color[2], mat.Color[3])
		name := ""
		if mat.TextureName != nil {
			name = *mat.TextureName
		}
		buf = binary.LittleEndian.AppendUint16(buf, uint16(len(name)))
		buf = append(buf, name...)
	}
	return buf
}

// EncodeHMTX encodes an RGBA8 texture/frame into HMTX binary format.
func EncodeHMTX(width, height uint32, rgba []byte) []byte {
	buf := make([]byte, 0, 12+len(rgba))
	buf = append(buf, "HMTX"...)
	buf = binary.LittleEndian.AppendUint32(buf, width)
	buf = binary.LittleEndian.AppendUint32(buf, height)
	buf = append(buf, rgba...)
	return buf
}

func appendF32(buf []byte, vals ...float32) []byte {
	for _, v := range vals {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(v))
	}
	return buf
}
