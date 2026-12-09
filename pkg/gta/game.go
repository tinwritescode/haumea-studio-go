package gta

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

var (
	ErrInvalidGameDir = errors.New("invalid GTA San Andreas directory (missing data/gta.dat)")
	nextMountEpoch    atomic.Uint64
)

type GameSummary struct {
	GameDir            string `json:"game_dir"`
	ModelCount         int    `json:"model_count"`
	WorldInstanceCount int    `json:"world_instance_count"`
	ImgArchiveCount    int    `json:"img_archive_count"`
	ColCount           int    `json:"col_count"`
	InteriorCount      int    `json:"interior_count"`
	HasSampAssets      bool   `json:"has_samp_assets"`
	CustomModelCount   int    `json:"custom_model_count"`
	AnimLibraryCount   int    `json:"anim_library_count"`
	MountEpoch         uint64 `json:"mount_epoch"`
}

type TextureCatalogEntry struct {
	Model        int32  `json:"model"`
	Txd          string `json:"txd"`
	Texture      string `json:"texture"`
	Samp         bool   `json:"samp"`
	Custom       bool   `json:"custom"`
	TstudioIndex uint32 `json:"tstudio_index"`
}

type WorldRayHit struct {
	Hit        RayHit
	WorldIndex int
	ModelID    int32
	ModelName  string
}

const (
	gridDim     = 240
	worldExtent = 20000.0
)

type GameMount struct {
	gameDir          string
	mountEpoch       uint64
	hasSampAssets    bool
	customModelCount int

	models           map[int32]ModelDef
	modelNameToID    map[string]int32
	txdParents       map[string]string
	worldInstances   []IplInstance
	interiors        []InteriorEntry
	archives         []*ImgArchive
	collisionsByID   map[int32]ColModel
	collisionsByName map[string]ColModel
	looseTxdPaths    map[string]string
	customDffPaths   map[int32]string

	animImg       *ImgArchive
	pedIfpPath    string
	animLibraries []string

	sectorGrid map[int][]int
}

// ReadTextLossy reads a file as UTF-8, falling back to Latin-1/CP1252 rune widening.
func ReadTextLossy(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if utf8.Valid(b) {
		return string(b), nil
	}
	var sb strings.Builder
	sb.Grow(len(b))
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return sb.String(), nil
}

// ResolveCaseInsensitive resolves a relative slash-separated path inside root case-insensitively.
func ResolveCaseInsensitive(root, rel string) (string, bool) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	cur := root
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." {
			continue
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return "", false
		}
		matched := ""
		for _, e := range entries {
			if strings.EqualFold(e.Name(), seg) {
				matched = filepath.Join(cur, e.Name())
				break
			}
		}
		if matched == "" {
			return "", false
		}
		cur = matched
	}
	return cur, true
}

// OpenGameMount mounts a GTA San Andreas directory (plus optional SA-MP assets).
func OpenGameMount(gameDir string) (*GameMount, error) {
	gtaDat, ok := ResolveCaseInsensitive(gameDir, "data/gta.dat")
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrInvalidGameDir, gameDir)
	}
	gm := &GameMount{
		gameDir:          gameDir,
		mountEpoch:       nextMountEpoch.Add(1),
		models:           map[int32]ModelDef{},
		modelNameToID:    map[string]int32{},
		txdParents:       map[string]string{},
		collisionsByID:   map[int32]ColModel{},
		collisionsByName: map[string]ColModel{},
		looseTxdPaths:    map[string]string{},
		customDffPaths:   map[int32]string{},
		sectorGrid:       map[int][]int{},
	}

	for _, imgRel := range []string{"models/gta3.img", "models/gta_int.img"} {
		if p, ok := ResolveCaseInsensitive(gameDir, imgRel); ok {
			if arch, err := OpenImgArchive(p); err == nil {
				gm.archives = append(gm.archives, arch)
			}
		}
	}

	if defDat, ok := ResolveCaseInsensitive(gameDir, "data/default.dat"); ok {
		gm.processDatFile(defDat)
	}
	gm.processDatFile(gtaDat)

	for _, arch := range gm.archives {
		gm.scanArchive(arch)
	}

	// Optional SA-MP assets (higher priority because appended after base archives).
	for _, rel := range []string{"SAMP/SAMP.img", "SAMP/SAMPCOL.img", "SAMP/custom.img"} {
		if p, ok := ResolveCaseInsensitive(gameDir, rel); ok {
			if arch, err := OpenImgArchive(p); err == nil {
				gm.hasSampAssets = true
				gm.archives = append(gm.archives, arch)
				gm.scanArchive(arch)
			}
		}
	}
	if p, ok := ResolveCaseInsensitive(gameDir, "SAMP/SAMP.ide"); ok {
		if src, err := ReadTextLossy(p); err == nil {
			gm.hasSampAssets = true
			gm.mergeIDE(ParseIDE(src))
		}
	}
	if p, ok := ResolveCaseInsensitive(gameDir, "SAMP/SAMP.col"); ok {
		if b, err := os.ReadFile(p); err == nil {
			gm.hasSampAssets = true
			gm.addColsFromBytes(b)
		}
	}
	if p, ok := ResolveCaseInsensitive(gameDir, "SAMP/SAMP.ipl"); ok {
		if src, err := ReadTextLossy(p); err == nil {
			gm.hasSampAssets = true
			gm.worldInstances = append(gm.worldInstances, ParseTextIPL(src)...)
		}
	}

	for _, dirRel := range []string{"SAMP", "models/txd", "models/generic"} {
		if d, ok := ResolveCaseInsensitive(gameDir, dirRel); ok {
			gm.indexLooseTxds(d)
		}
	}

	animSet := map[string]string{}
	if p, ok := ResolveCaseInsensitive(gameDir, "anim/ped.ifp"); ok {
		gm.pedIfpPath = p
		animSet["ped"] = "PED"
	}
	if p, ok := ResolveCaseInsensitive(gameDir, "anim/anim.img"); ok {
		if arch, err := OpenImgArchive(p); err == nil {
			gm.animImg = arch
			for _, e := range arch.Entries() {
				if strings.HasSuffix(strings.ToLower(e.Name), ".ifp") {
					stem := strings.TrimSuffix(e.Name, filepath.Ext(e.Name))
					animSet[strings.ToLower(stem)] = strings.ToUpper(stem)
				}
			}
		}
	}
	for _, name := range animSet {
		gm.animLibraries = append(gm.animLibraries, name)
	}
	sort.Strings(gm.animLibraries)

	gm.rebuildIndices()
	return gm, nil
}

func (gm *GameMount) processDatFile(datPath string) {
	src, err := ReadTextLossy(datPath)
	if err != nil {
		return
	}
	for _, raw := range strings.Split(src, "\n") {
		if idx := strings.IndexByte(raw, '#'); idx >= 0 {
			raw = raw[:idx]
		}
		fields := strings.Fields(raw)
		if len(fields) < 2 {
			continue
		}
		kw := strings.ToUpper(fields[0])
		rel := strings.ReplaceAll(fields[1], "\\", "/")
		switch kw {
		case "IDE":
			if p, ok := ResolveCaseInsensitive(gm.gameDir, rel); ok {
				if s, err := ReadTextLossy(p); err == nil {
					gm.mergeIDE(ParseIDE(s))
				}
			}
		case "IPL":
			if p, ok := ResolveCaseInsensitive(gm.gameDir, rel); ok {
				if s, err := ReadTextLossy(p); err == nil {
					gm.worldInstances = append(gm.worldInstances, ParseTextIPL(s)...)
					gm.interiors = append(gm.interiors, ParseIPLEnex(s, len(gm.interiors))...)
				}
			}
		case "COLFILE":
			if len(fields) >= 3 {
				cRel := strings.ReplaceAll(fields[2], "\\", "/")
				if p, ok := ResolveCaseInsensitive(gm.gameDir, cRel); ok {
					if b, err := os.ReadFile(p); err == nil {
						gm.addColsFromBytes(b)
					}
				}
			}
		case "IMG", "CDIMAGE":
			if p, ok := ResolveCaseInsensitive(gm.gameDir, rel); ok {
				if arch, err := OpenImgArchive(p); err == nil {
					gm.archives = append(gm.archives, arch)
				}
			}
		}
	}
}

func (gm *GameMount) mergeIDE(ide IdeFile) {
	for _, m := range ide.Models {
		gm.models[m.ID] = m
	}
	for _, tp := range ide.TxdParents {
		gm.txdParents[strings.ToLower(tp.Child)] = strings.ToLower(tp.Parent)
	}
}

func (gm *GameMount) addColsFromBytes(b []byte) {
	cols, err := ParseColArchive(b)
	if err != nil {
		return
	}
	for _, c := range cols {
		if c.ModelID > 0 {
			gm.collisionsByID[c.ModelID] = c
		}
		if c.Name != "" {
			gm.collisionsByName[strings.ToLower(c.Name)] = c
		}
	}
}

func (gm *GameMount) scanArchive(arch *ImgArchive) {
	for _, e := range arch.Entries() {
		low := strings.ToLower(e.Name)
		if strings.HasSuffix(low, ".col") {
			if b, err := arch.Get(e.Name); err == nil && b != nil {
				gm.addColsFromBytes(b)
			}
		} else if strings.HasSuffix(low, ".ipl") && strings.Contains(low, "_stream") {
			if b, err := arch.Get(e.Name); err == nil && b != nil {
				if insts, err := ParseBinaryIPL(b); err == nil {
					gm.worldInstances = append(gm.worldInstances, insts...)
				}
			}
		}
	}
}

func (gm *GameMount) indexLooseTxds(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".txd") {
			stem := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
			gm.looseTxdPaths[stem] = filepath.Join(dir, e.Name())
		}
	}
}

func sectorCoord(v float64) int {
	norm := math3d.Clamp((v+worldExtent)/(2*worldExtent), 0, 0.999999)
	return int(math.Floor(norm * gridDim))
}

func sectorKey(sx, sy int) int { return sy*gridDim + sx }

func (gm *GameMount) rebuildIndices() {
	clear(gm.modelNameToID)
	for id, m := range gm.models {
		gm.modelNameToID[strings.ToLower(m.ModelName)] = id
	}
	clear(gm.sectorGrid)
	for i, inst := range gm.worldInstances {
		k := sectorKey(sectorCoord(inst.Position.X), sectorCoord(inst.Position.Y))
		gm.sectorGrid[k] = append(gm.sectorGrid[k], i)
	}
}

// MountWorkspaceModels mounts 0.3.DL artconfig.txt and loose .dff/.txd models from workspaceDir.
func (gm *GameMount) MountWorkspaceModels(workspaceDir string) int {
	modelsDir, ok := ResolveCaseInsensitive(workspaceDir, "models")
	if !ok {
		if p, ok2 := ResolveCaseInsensitive(workspaceDir, "Server/models"); ok2 {
			modelsDir = p
		} else {
			modelsDir = filepath.Join(workspaceDir, "models")
		}
	}
	gm.indexLooseTxds(modelsDir)

	registered := 0
	registeredDffs := map[string]bool{}

	artCandidates := []string{
		filepath.Join(modelsDir, "artconfig.txt"),
		filepath.Join(workspaceDir, "Server", "artconfig.txt"),
		filepath.Join(workspaceDir, "artconfig.txt"),
	}
	for _, cand := range artCandidates {
		src, err := ReadTextLossy(cand)
		if err != nil {
			continue
		}
		for _, raw := range strings.Split(src, "\n") {
			if idx := strings.Index(raw, "//"); idx >= 0 {
				raw = raw[:idx]
			}
			line := strings.TrimSpace(raw)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			openIdx := strings.IndexByte(line, '(')
			closeIdx := strings.LastIndexByte(line, ')')
			if openIdx < 0 || closeIdx <= openIdx {
				continue
			}
			fn := strings.TrimSpace(line[:openIdx])
			args := splitCSVFields(line[openIdx+1 : closeIdx])
			var (
				modelID        int32
				dffArg, txdArg string
				isChar, valid  bool
			)
			switch fn {
			case "AddSimpleModel", "AddSimpleModelTimed":
				if len(args) >= 5 {
					if id, err := strconv.ParseInt(args[2], 10, 32); err == nil {
						modelID, dffArg, txdArg, valid = int32(id), strings.Trim(args[3], `"`), strings.Trim(args[4], `"`), true
					}
				}
			case "AddCharModel":
				if len(args) >= 4 {
					if id, err := strconv.ParseInt(args[1], 10, 32); err == nil {
						modelID, dffArg, txdArg, isChar, valid = int32(id), strings.Trim(args[2], `"`), strings.Trim(args[3], `"`), true, true
					}
				}
			}
			if !valid {
				continue
			}
			dffPath, found := ResolveCaseInsensitive(modelsDir, dffArg)
			if !found {
				dffPath, found = ResolveCaseInsensitive(workspaceDir, dffArg)
			}
			if !found {
				continue
			}
			txdPath, tFound := ResolveCaseInsensitive(modelsDir, txdArg)
			if !tFound {
				txdPath, _ = ResolveCaseInsensitive(workspaceDir, txdArg)
			}
			gm.RegisterCustomModel(modelID, dffPath, txdPath, isChar)
			registeredDffs[strings.ToLower(filepath.Base(dffPath))] = true
			registered++
		}
		break
	}

	// Discover remaining loose .dff files in modelsDir.
	if entries, err := os.ReadDir(modelsDir); err == nil {
		var dffFiles []string
		var txdStems []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if strings.HasSuffix(low, ".dff") && !registeredDffs[low] {
				dffFiles = append(dffFiles, e.Name())
			} else if strings.HasSuffix(low, ".txd") {
				txdStems = append(txdStems, strings.TrimSuffix(low, ".txd"))
			}
		}
		sort.Strings(dffFiles)
		sort.Strings(txdStems)
		autoID := int32(-10000)
		for _, name := range dffFiles {
			for {
				if _, exists := gm.models[autoID]; !exists {
					break
				}
				autoID--
			}
			stem := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
			prefix := strings.SplitN(stem, "_", 2)[0]
			txdPath := gm.looseTxdPaths[stem]
			if txdPath == "" {
				for _, ts := range txdStems {
					if strings.HasPrefix(ts, prefix) {
						txdPath = gm.looseTxdPaths[ts]
						break
					}
				}
			}
			if txdPath == "" && len(txdStems) > 0 {
				txdPath = gm.looseTxdPaths[txdStems[0]]
			}
			gm.RegisterCustomModel(autoID, filepath.Join(modelsDir, name), txdPath, false)
			autoID--
			registered++
		}
	}

	if registered > 0 {
		gm.mountEpoch = nextMountEpoch.Add(1)
	}
	return registered
}

// RegisterCustomModel registers a loose custom 0.3.DL DFF/TXD pair into the mount.
func (gm *GameMount) RegisterCustomModel(modelID int32, dffPath, txdPath string, isChar bool) {
	modelName := strings.TrimSuffix(filepath.Base(dffPath), filepath.Ext(dffPath))
	txdName := ""
	if txdPath != "" {
		txdName = strings.TrimSuffix(filepath.Base(txdPath), filepath.Ext(txdPath))
		gm.looseTxdPaths[strings.ToLower(txdName)] = txdPath
	}
	if b, err := os.ReadFile(dffPath); err == nil {
		if dff, err := ParseDFF(b); err == nil && dff.EmbeddedCol != nil {
			c := *dff.EmbeddedCol
			c.ModelID = modelID
			if c.Name == "" {
				c.Name = modelName
			}
			gm.collisionsByID[modelID] = c
			gm.collisionsByName[strings.ToLower(c.Name)] = c
			gm.collisionsByName[strings.ToLower(modelName)] = c
		}
	}
	kind := ModelKind{Kind: "object"}
	if isChar {
		kind = ModelKind{Kind: "ped"}
	}
	gm.models[modelID] = ModelDef{
		ID: modelID, ModelName: modelName, TxdName: txdName, DrawDistance: 300.0, Kind: kind,
	}
	gm.modelNameToID[strings.ToLower(modelName)] = modelID
	gm.customDffPaths[modelID] = dffPath
	gm.customModelCount++
}

func (gm *GameMount) GameDir() string               { return gm.gameDir }
func (gm *GameMount) MountEpoch() uint64            { return gm.mountEpoch }
func (gm *GameMount) AnimLibraries() []string       { return gm.animLibraries }
func (gm *GameMount) Interiors() []InteriorEntry    { return gm.interiors }
func (gm *GameMount) WorldInstances() []IplInstance { return gm.worldInstances }

func (gm *GameMount) Summary() GameSummary {
	return GameSummary{
		GameDir:            gm.gameDir,
		ModelCount:         len(gm.models),
		WorldInstanceCount: len(gm.worldInstances),
		ImgArchiveCount:    len(gm.archives),
		ColCount:           len(gm.collisionsByName),
		InteriorCount:      len(gm.interiors),
		HasSampAssets:      gm.hasSampAssets,
		CustomModelCount:   gm.customModelCount,
		AnimLibraryCount:   len(gm.animLibraries),
		MountEpoch:         gm.mountEpoch,
	}
}

func (gm *GameMount) GetModel(id int32) (ModelDef, bool) {
	m, ok := gm.models[id]
	return m, ok
}

func (gm *GameMount) ResolveModelQuery(q string) (ModelDef, bool) {
	q = strings.TrimSpace(q)
	if id, err := strconv.ParseInt(q, 10, 32); err == nil {
		return gm.GetModel(int32(id))
	}
	if id, ok := gm.modelNameToID[strings.ToLower(q)]; ok {
		return gm.GetModel(id)
	}
	return ModelDef{}, false
}

func (gm *GameMount) GetCollision(modelID int32) (*ColModel, bool) {
	if m, ok := gm.models[modelID]; ok {
		if c, ok2 := gm.collisionsByName[strings.ToLower(m.ModelName)]; ok2 {
			return &c, true
		}
	}
	if c, ok := gm.collisionsByID[modelID]; ok {
		return &c, true
	}
	return nil, false
}

func (gm *GameMount) SearchModels(query string, limit int) []ModelDef {
	return gm.SearchModelsFiltered(query, "", limit)
}

func (gm *GameMount) SearchModelsFiltered(query, category string, limit int) []ModelDef {
	q := strings.ToLower(strings.TrimSpace(query))
	cat := strings.ToLower(strings.TrimSpace(category))
	var res []ModelDef
	for _, m := range gm.models {
		switch cat {
		case "", "all":
		case "ped", "skin":
			if m.Kind.Kind != "ped" {
				continue
			}
		case "vehicle", "car":
			if m.Kind.Kind != "vehicle" {
				continue
			}
		case "custom":
			if m.ID >= 0 {
				continue
			}
		case "samp":
			if m.ID < 18631 {
				continue
			}
		case "object":
			if m.Kind.Kind != "object" && m.Kind.Kind != "timed_object" && m.Kind.Kind != "animated_object" {
				continue
			}
		}
		if q != "" && !strings.Contains(strconv.Itoa(int(m.ID)), q) &&
			!strings.Contains(strings.ToLower(m.ModelName), q) &&
			!strings.Contains(strings.ToLower(m.TxdName), q) {
			continue
		}
		res = append(res, m)
	}
	sort.Slice(res, func(i, j int) bool { return res[i].ID < res[j].ID })
	if limit > 0 && len(res) > limit {
		res = res[:limit]
	}
	return res
}

func (gm *GameMount) readArchiveFile(filename string) ([]byte, bool) {
	for i := len(gm.archives) - 1; i >= 0; i-- {
		if b, err := gm.archives[i].Get(filename); err == nil && b != nil {
			return b, true
		}
	}
	return nil, false
}

func (gm *GameMount) readTxdBytes(txdLower string) ([]byte, bool) {
	if p, ok := gm.looseTxdPaths[txdLower]; ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, true
		}
	}
	return gm.readArchiveFile(txdLower + ".txd")
}

func (gm *GameMount) SearchTextures(query string, limit int) []TextureCatalogEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	type txdOwner struct {
		modelID int32
		txd     string
	}
	byTxd := map[string]txdOwner{}
	for _, m := range gm.models {
		if m.TxdName == "" {
			continue
		}
		low := strings.ToLower(m.TxdName)
		if cur, ok := byTxd[low]; !ok || m.ID < cur.modelID {
			byTxd[low] = txdOwner{modelID: m.ID, txd: m.TxdName}
		}
	}
	owners := make([]txdOwner, 0, len(byTxd))
	for _, o := range byTxd {
		owners = append(owners, o)
	}
	sort.Slice(owners, func(i, j int) bool { return owners[i].modelID < owners[j].modelID })

	var out []TextureCatalogEntry
	for _, o := range owners {
		txdLow := strings.ToLower(o.txd)
		raw, ok := gm.readTxdBytes(txdLow)
		if !ok {
			continue
		}
		for _, tn := range ParseTXDTextureNames(raw) {
			if q != "" && !strings.Contains(strings.ToLower(tn), q) && !strings.Contains(txdLow, q) {
				continue
			}
			out = append(out, TextureCatalogEntry{
				Model:   o.modelID,
				Txd:     o.txd,
				Texture: tn,
				Samp:    o.modelID >= 18631,
				Custom:  o.modelID < 0,
			})
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func (gm *GameMount) LoadAnimLibrary(library string) (*IfpLibrary, error) {
	low := strings.ToLower(strings.TrimSpace(library))
	if low == "ped" && gm.pedIfpPath != "" {
		b, err := os.ReadFile(gm.pedIfpPath)
		if err != nil {
			return nil, err
		}
		return ParseIFP(b)
	}
	if gm.animImg != nil {
		if b, err := gm.animImg.Get(low + ".ifp"); err == nil && b != nil {
			return ParseIFP(b)
		}
	}
	return nil, fmt.Errorf("animation library not found: %s", library)
}

func (gm *GameMount) ListAnimsInLibrary(library string) ([]AnimSummary, error) {
	lib, err := gm.LoadAnimLibrary(library)
	if err != nil {
		return nil, err
	}
	out := make([]AnimSummary, 0, len(lib.Animations))
	for _, a := range lib.Animations {
		out = append(out, AnimSummary{
			Library: strings.ToUpper(library), Name: a.Name, Duration: a.Duration, BoneCount: len(a.Bones),
		})
	}
	return out, nil
}

func (gm *GameMount) LoadAnimation(library, animName string) (*IfpAnimation, error) {
	lib, err := gm.LoadAnimLibrary(library)
	if err != nil {
		return nil, err
	}
	a := lib.Find(animName)
	if a == nil {
		return nil, fmt.Errorf("animation %s not found in %s", animName, library)
	}
	return a, nil
}

func (gm *GameMount) LoadModelMesh(modelID int32) (*DffModel, error) {
	if p, ok := gm.customDffPaths[modelID]; ok {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		return ParseDFF(b)
	}
	def, ok := gm.models[modelID]
	if !ok {
		return nil, fmt.Errorf("unknown model id %d", modelID)
	}
	b, ok := gm.readArchiveFile(def.ModelName + ".dff")
	if !ok {
		return nil, fmt.Errorf("dff not found for model %d (%s)", modelID, def.ModelName)
	}
	return ParseDFF(b)
}

func (gm *GameMount) LoadPosedModelMesh(modelID int32, animLib, animName string, timeSec float32, looped bool) ([]DffGeometry, error) {
	dff, err := gm.LoadModelMesh(modelID)
	if err != nil {
		return nil, err
	}
	var anim *IfpAnimation
	if animLib != "" && animName != "" {
		anim, _ = gm.LoadAnimation(animLib, animName)
	}
	return dff.PosedGeometries(anim, timeSec, looped), nil
}

func (gm *GameMount) LoadTexture(txdName, textureName string) (*DecodedTexture, error) {
	cur := strings.ToLower(strings.TrimSpace(txdName))
	for hop := 0; hop < 8 && cur != ""; hop++ {
		if raw, ok := gm.readTxdBytes(cur); ok {
			if arch, err := ParseTXD(raw); err == nil {
				if tex := arch.Find(textureName); tex != nil {
					return tex, nil
				}
			}
		}
		cur = gm.txdParents[cur]
	}
	for _, fb := range []string{"vehicle", "generic"} {
		if p, ok := gm.looseTxdPaths[fb]; ok {
			if raw, err := os.ReadFile(p); err == nil {
				if arch, err := ParseTXD(raw); err == nil {
					if tex := arch.Find(textureName); tex != nil {
						return tex, nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf("texture %s not found in %s", textureName, txdName)
}

func (gm *GameMount) IsLodInstance(inst IplInstance) bool {
	if strings.HasPrefix(strings.ToLower(inst.ModelName), "lod") {
		return true
	}
	if m, ok := gm.models[inst.ModelID]; ok {
		return strings.HasPrefix(strings.ToLower(m.ModelName), "lod")
	}
	return false
}

func IsWorldInstanceRemoved(inst IplInstance, removals []scene.RemovedBuilding) bool {
	for _, r := range removals {
		if r.ModelID != -1 && r.ModelID != inst.ModelID {
			continue
		}
		rad := max(float64(r.Radius), 0.0)
		if inst.Position.Sub(r.Position).LenSq() <= rad*rad {
			return true
		}
	}
	return false
}

// WorldInstancesInRadius returns indices into WorldInstances within 2D radius of (cx, cy).
func (gm *GameMount) WorldInstancesInRadius(cx, cy, radius float64) []int {
	minX, maxX := sectorCoord(cx-radius), sectorCoord(cx+radius)
	minY, maxY := sectorCoord(cy-radius), sectorCoord(cy+radius)
	rSq := radius * radius
	var out []int
	for sy := minY; sy <= maxY; sy++ {
		for sx := minX; sx <= maxX; sx++ {
			for _, idx := range gm.sectorGrid[sectorKey(sx, sy)] {
				inst := gm.worldInstances[idx]
				dx, dy := inst.Position.X-cx, inst.Position.Y-cy
				if dx*dx+dy*dy <= rSq {
					out = append(out, idx)
				}
			}
		}
	}
	return out
}

func (gm *GameMount) RaycastWorld(start, end math3d.Vec3) (WorldRayHit, bool) {
	return gm.RaycastWorldFiltered(start, end, nil, nil)
}

func (gm *GameMount) RaycastWorldFiltered(start, end math3d.Vec3, removals []scene.RemovedBuilding, interior *int32) (WorldRayHit, bool) {
	delta := end.Sub(start)
	dist := delta.Len()
	if dist < 1e-6 {
		return WorldRayHit{}, false
	}
	dir := delta.Scale(1.0 / dist)
	mid := start.Add(end).Scale(0.5)
	cands := gm.WorldInstancesInRadius(mid.X, mid.Y, dist*0.5+120.0)
	bestT := dist
	var best WorldRayHit
	found := false
	for _, idx := range cands {
		inst := gm.worldInstances[idx]
		if gm.IsLodInstance(inst) || IsWorldInstanceRemoved(inst, removals) {
			continue
		}
		if interior != nil && inst.Interior != *interior {
			continue
		}
		col, ok := gm.GetCollision(inst.ModelID)
		if !ok {
			continue
		}
		wq := math3d.IPLQuatToWorldQuat(inst.Rotation)
		basis := math3d.RwQuatToBasis(math3d.RwQuat{X: -wq[0], Y: -wq[1], Z: -wq[2], W: wq[3]})
		localOrig := basis.WorldToLocal(start.Sub(inst.Position))
		localDir := basis.WorldToLocal(dir)
		if hit, ok := col.RaycastLocal(localOrig, localDir, bestT); ok {
			bestT = hit.T
			worldPt := start.Add(dir.Scale(hit.T))
			worldNorm := basis.LocalToWorld(hit.Normal).Normalize()
			name := inst.ModelName
			if name == "" {
				if m, ok := gm.models[inst.ModelID]; ok {
					name = m.ModelName
				}
			}
			best = WorldRayHit{
				Hit:        RayHit{T: hit.T, Point: worldPt, Normal: worldNorm},
				WorldIndex: idx,
				ModelID:    inst.ModelID,
				ModelName:  name,
			}
			found = true
		}
	}
	return best, found
}

func (gm *GameMount) GroundZAt(x, y, refZ float64) (float64, math3d.Vec3, bool) {
	return gm.GroundZAtFilteredInInterior(x, y, refZ, nil, nil)
}

func (gm *GameMount) GroundZAtFiltered(x, y, refZ float64, removals []scene.RemovedBuilding) (float64, math3d.Vec3, bool) {
	return gm.GroundZAtFilteredInInterior(x, y, refZ, removals, nil)
}

func (gm *GameMount) GroundZAtFilteredInInterior(x, y, refZ float64, removals []scene.RemovedBuilding, interior *int32) (float64, math3d.Vec3, bool) {
	if h, ok := gm.RaycastWorldFiltered(math3d.Vec3{X: x, Y: y, Z: refZ + 1.5}, math3d.Vec3{X: x, Y: y, Z: refZ - 25.0}, removals, interior); ok {
		return h.Hit.Point.Z, h.Hit.Normal, true
	}
	if h, ok := gm.RaycastWorldFiltered(math3d.Vec3{X: x, Y: y, Z: refZ + 50.0}, math3d.Vec3{X: x, Y: y, Z: refZ - 200.0}, removals, interior); ok {
		return h.Hit.Point.Z, h.Hit.Normal, true
	}
	return 0, math3d.Vec3{}, false
}
