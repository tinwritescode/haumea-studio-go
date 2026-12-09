package render

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/tinwritescode/haumea-studio-go/pkg/math3d"
	"github.com/tinwritescode/haumea-studio-go/pkg/mission"
	"github.com/tinwritescode/haumea-studio-go/pkg/scene"
)

type RecordRequest struct {
	OutputPath     string
	Mode           string // "orbit" | "shot" | "replay"
	Center         [3]float64
	Radius         float64
	OrbitHeight    float64
	DurationSec    float64
	Caption        string
	Shot           *mission.CameraShot
	ReplayFrames   []mission.ReplaySample
	ReplayTitle    string
	PlayerSkin     int32
	Width          int
	Height         int
	FPS            int
	BurnHUD        bool
	StoryboardPath string
	KeepFramesDir  string
}

type RecordResult struct {
	OutputPath     string  `json:"output_path"`
	Encoder        string  `json:"encoder"`
	FramesRendered int     `json:"frames_rendered"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	FPS            int     `json:"fps"`
	DurationSec    float64 `json:"duration_sec"`
	StoryboardPath *string `json:"storyboard_path"`
	FramesDir      *string `json:"frames_dir"`
	Note           string  `json:"note"`
}

var (
	runFFmpeg = func(args []string) error {
		return exec.Command("ffmpeg", args...).Run()
	}
	mkTempDir     = os.MkdirTemp
	writeFramePNG = WriteRGBAPNG
)

func compositeBanner(frame []byte, width, height, yOff, barH int, text string) {
	clean := StripSAMPTags(text)
	if clean == "" {
		return
	}
	bar := RenderTextRGBA(clean, width, barH, 0xFFFFFFFF, 0xB80E1420, 1, true, true)
	for y := 0; y < barH && yOff+y < height; y++ {
		for x := 0; x < width; x++ {
			so := (y*width + x) * 4
			do := ((yOff+y)*width + x) * 4
			a := int(bar[so+3])
			inv := 255 - a
			frame[do] = uint8((int(bar[so])*a + int(frame[do])*inv) / 255)
			frame[do+1] = uint8((int(bar[so+1])*a + int(frame[do+1])*inv) / 255)
			frame[do+2] = uint8((int(bar[so+2])*a + int(frame[do+2])*inv) / 255)
		}
	}
}

func lerp3(a, b [3]float64, t float64) [3]float64 {
	return [3]float64{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

func lerpAngleDeg(a, b, t float64) float64 {
	diff := math.Mod(b-a+540.0, 360.0) - 180.0
	return a + diff*t
}

// RecordVideo renders frames for orbit, shot, or replay mode and encodes via ffmpeg (or PNG sequence fallback).
func RecordVideo(snap *RenderSnapshot, req RecordRequest) (RecordResult, error) {
	if req.OutputPath == "" {
		return RecordResult{}, errors.New("output_path is required")
	}
	w := max(min(req.Width, 1280), 160) &^ 1
	h := max(min(req.Height, 720), 90) &^ 1
	fps := max(min(req.FPS, 30), 4)

	dur := req.DurationSec
	switch req.Mode {
	case "shot":
		if req.Shot == nil || len(req.Shot.Keyframes) == 0 {
			return RecordResult{}, errors.New("shot mode requires at least one keyframe")
		}
		kfs := slices.Clone(req.Shot.Keyframes)
		sort.Slice(kfs, func(i, j int) bool { return kfs[i].TimeSec < kfs[j].TimeSec })
		dur = max(kfs[len(kfs)-1].TimeSec, 0.5)
	case "replay":
		if len(req.ReplayFrames) == 0 {
			return RecordResult{}, errors.New("replay mode requires recorded playtest frames")
		}
		dur = max(req.ReplayFrames[len(req.ReplayFrames)-1].TimeSec, 0.5)
	default:
		req.Mode = "orbit"
		if dur <= 0 {
			dur = 3.0
		}
		dur = math3d.Clamp(dur, 0.5, 15.0)
	}

	totalFrames := max(min(int(math.Ceil(dur*float64(fps))), 360), 1)
	framesDir := req.KeepFramesDir
	ownsTempDir := false
	if framesDir == "" {
		d, err := mkTempDir("", "haumea_frames_*")
		if err != nil {
			return RecordResult{}, err
		}
		framesDir = d
		ownsTempDir = true
	} else if err := os.MkdirAll(framesDir, 0o755); err != nil {
		return RecordResult{}, err
	}

	tileIndices := [4]int{0, totalFrames / 3, (2 * totalFrames) / 3, totalFrames - 1}
	var storyTiles [4][]byte
	barH := max(min(h/10, 40), 24)

	for fi := 0; fi < totalFrames; fi++ {
		t := 0.0
		if totalFrames > 1 {
			t = dur * float64(fi) / float64(totalFrames-1)
		}
		frameSnap := *snap
		var cam CameraPose
		var topText, botText string

		switch req.Mode {
		case "orbit":
			rad := max(req.Radius, 4.0)
			ang := 2 * math.Pi * float64(fi) / float64(totalFrames)
			cam = CameraPose{
				Position: [3]float64{req.Center[0] + math.Cos(ang)*rad, req.Center[1] + math.Sin(ang)*rad, req.Center[2] + req.OrbitHeight},
				Target:   req.Center,
				Up:       [3]float64{0, 0, 1},
				FovDeg:   58.0,
			}
			topText = req.Caption
			botText = fmt.Sprintf("ORBIT %.1f / %.1fs", t, dur)

		case "shot":
			kfs := slices.Clone(req.Shot.Keyframes)
			sort.Slice(kfs, func(i, j int) bool { return kfs[i].TimeSec < kfs[j].TimeSec })
			a, b := kfs[0], kfs[len(kfs)-1]
			for i := 0; i+1 < len(kfs); i++ {
				if t >= kfs[i].TimeSec && t <= kfs[i+1].TimeSec {
					a, b = kfs[i], kfs[i+1]
					break
				}
			}
			alpha := 0.0
			if span := b.TimeSec - a.TimeSec; span > 1e-6 {
				alpha = math3d.Clamp((t-a.TimeSec)/span, 0, 1)
			}
			if a.Easing != "linear" {
				alpha = alpha * alpha * (3 - 2*alpha)
			}
			tgt := lerp3(a.Target, b.Target, alpha)
			if a.Follow != nil && a.Follow.Mode == "entity" {
				for _, o := range snap.Objects {
					if o.Extra["mission_key"] == a.Follow.EntityKey {
						tgt = o.Position.Add(math3d.Vec3{Z: 1}).Array()
						break
					}
				}
			}
			cam = CameraPose{
				Position: lerp3(a.Position, b.Position, alpha),
				Target:   tgt,
				Up:       [3]float64{0, 0, 1},
				FovDeg:   a.Fov + (b.Fov-a.Fov)*alpha,
			}
			topText = "SHOT: " + req.Shot.Name
			if a.Caption != nil && *a.Caption != "" {
				botText = *a.Caption
			} else {
				botText = fmt.Sprintf("T=%.1fs", t)
			}

		case "replay":
			rf := req.ReplayFrames
			a, b := rf[0], rf[len(rf)-1]
			for i := 0; i+1 < len(rf); i++ {
				if t >= rf[i].TimeSec && t <= rf[i+1].TimeSec {
					a, b = rf[i], rf[i+1]
					break
				}
			}
			alpha := 0.0
			if span := b.TimeSec - a.TimeSec; span > 1e-6 {
				alpha = math3d.Clamp((t-a.TimeSec)/span, 0, 1)
			}
			pPos := math3d.Vec3FromArray(lerp3(a.PlayerPos.Array(), b.PlayerPos.Array(), alpha))
			pHead := lerpAngleDeg(a.PlayerHeading, b.PlayerHeading, alpha)
			objs := slices.Clone(snap.Objects)
			if a.InVehicleID != nil {
				for idx := range objs {
					if objs[idx].ID == *a.InVehicleID {
						objs[idx].Position = pPos.Sub(math3d.Vec3{Z: 0.25})
						objs[idx].Rotation = math3d.RotationDegrees{Z: pHead}
					}
				}
			} else {
				objs = append(objs, scene.PlacedObject{
					ID: math.MaxUint64 - 1, Kind: scene.KindActor, ModelID: req.PlayerSkin,
					Position: pPos, Rotation: math3d.RotationDegrees{Z: pHead},
					Extra: map[string]string{"anim_lib": "PED", "anim_name": "run_player"},
				})
			}
			frameSnap.Objects = objs
			if a.CameraOverride != nil {
				cam = CameraPose{Position: a.CameraOverride[0], Target: a.CameraOverride[1], Up: [3]float64{0, 0, 1}, FovDeg: 60}
			} else {
				rad := pHead * math.Pi / 180.0
				fwd := math3d.Vec3{X: -math.Sin(rad), Y: math.Cos(rad)}
				dist, ch := 5.4, 2.2
				if a.InVehicleID != nil {
					dist, ch = 8.5, 3.3
				}
				cam = CameraPose{
					Position: pPos.Sub(fwd.Scale(dist)).Add(math3d.Vec3{Z: ch}).Array(),
					Target:   pPos.Add(fwd.Scale(2.5)).Add(math3d.Vec3{Z: 0.6}).Array(),
					Up:       [3]float64{0, 0, 1},
					FovDeg:   60,
				}
			}
			topText = fmt.Sprintf("%s - T=%.1fs", req.ReplayTitle, t)
			if a.GameText != nil && *a.GameText != "" {
				botText = *a.GameText
			} else {
				botText = a.Objective
			}
		}

		rgba := RenderSnapshotRGBA(&frameSnap, cam, w, h)
		if req.BurnHUD {
			compositeBanner(rgba, w, h, 0, barH, topText)
			compositeBanner(rgba, w, h, h-barH, barH, botText)
		}
		for slot, idx := range tileIndices {
			if fi == idx {
				storyTiles[slot] = rgba
			}
		}
		if err := writeFramePNG(filepath.Join(framesDir, fmt.Sprintf("frame_%05d.png", fi)), w, h, rgba); err != nil {
			return RecordResult{}, err
		}
	}

	var storyPtr *string
	if req.StoryboardPath != "" {
		sw, sh := w*2, h*2
		sheet := make([]byte, sw*sh*4)
		for slot := 0; slot < 4; slot++ {
			tile := storyTiles[slot]
			ox, oy := (slot%2)*w, (slot/2)*h
			for y := 0; y < h; y++ {
				srcOff := y * w * 4
				dstOff := ((oy+y)*sw + ox) * 4
				copy(sheet[dstOff:dstOff+w*4], tile[srcOff:srcOff+w*4])
			}
		}
		if err := WriteRGBAPNG(req.StoryboardPath, sw, sh, sheet); err != nil {
			return RecordResult{}, err
		}
		p := req.StoryboardPath
		storyPtr = &p
	}

	// Encode via ffmpeg; fallback gracefully to PNG sequence on error.
	_ = os.MkdirAll(filepath.Dir(req.OutputPath), 0o755)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(req.OutputPath), "."))
	inPattern := filepath.Join(framesDir, "frame_%05d.png")
	var ffArgs []string
	encoder := "ffmpeg_mp4"
	if ext == "gif" {
		encoder = "ffmpeg_gif"
		ffArgs = []string{"-y", "-framerate", fmt.Sprintf("%d", fps), "-i", inPattern, "-vf", fmt.Sprintf("fps=%d,scale=iw:-1:flags=lanczos", fps), req.OutputPath}
	} else {
		if ext != "" && ext != "mp4" {
			encoder = "ffmpeg_" + ext
		}
		ffArgs = []string{"-y", "-framerate", fmt.Sprintf("%d", fps), "-i", inPattern, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", req.OutputPath}
	}
	if err := runFFmpeg(ffArgs); err != nil {
		fDir := framesDir
		return RecordResult{
			OutputPath: framesDir, Encoder: "png_sequence", FramesRendered: totalFrames,
			Width: w, Height: h, FPS: fps, DurationSec: dur, StoryboardPath: storyPtr, FramesDir: &fDir,
			Note: fmt.Sprintf("ffmpeg unavailable or failed (%v); preserved PNG frames", err),
		}, nil
	}

	var fDirPtr *string
	if ownsTempDir {
		_ = os.RemoveAll(framesDir)
	} else {
		fDir := framesDir
		fDirPtr = &fDir
	}
	return RecordResult{
		OutputPath: req.OutputPath, Encoder: encoder, FramesRendered: totalFrames,
		Width: w, Height: h, FPS: fps, DurationSec: dur, StoryboardPath: storyPtr, FramesDir: fDirPtr,
		Note: "encoded successfully",
	}, nil
}
