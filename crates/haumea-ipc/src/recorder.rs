use crate::bitmap_font::render_text_rgba;
use crate::png::write_rgba_png;
use crate::renderer::{RenderSnapshot, render_snapshot_rgba};
use crate::state::CameraState;
use haumea_core::math::{RotationDegrees, Vec3};
use haumea_core::mission::{CameraEasing, CameraFollow, CameraShot};
use haumea_core::playtest::ReplaySample;
use haumea_core::scene::{ElementKind, PlacedObject};
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(tag = "mode", rename_all = "snake_case")]
pub enum RecordMode {
    Shot {
        shot: CameraShot,
    },
    Orbit {
        center: [f64; 3],
        #[serde(default = "default_orbit_radius")]
        radius: f64,
        #[serde(default = "default_orbit_height")]
        height: f64,
        #[serde(default = "default_duration_sec")]
        duration_sec: f64,
        #[serde(default = "default_orbit_caption")]
        caption: Option<String>,
    },
    Replay {
        frames: Vec<ReplaySample>,
        #[serde(default = "default_player_skin")]
        player_skin: i32,
        #[serde(default)]
        mission_title: Option<String>,
    },
}

fn default_orbit_radius() -> f64 {
    24.0
}

fn default_orbit_height() -> f64 {
    10.0
}

fn default_duration_sec() -> f64 {
    3.0
}

fn default_orbit_caption() -> Option<String> {
    Some("Haumea Scene Showcase".into())
}

fn default_player_skin() -> i32 {
    0
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RecordRequest {
    pub mode: RecordMode,
    pub output_path: String,
    #[serde(default = "default_width")]
    pub width: u32,
    #[serde(default = "default_height")]
    pub height: u32,
    #[serde(default = "default_fps")]
    pub fps: u32,
    #[serde(default = "default_true")]
    pub burn_hud: bool,
    #[serde(default)]
    pub show_collision: bool,
    #[serde(default)]
    pub storyboard_path: Option<String>,
    #[serde(default)]
    pub keep_frames_dir: Option<String>,
}

fn default_width() -> u32 {
    640
}

fn default_height() -> u32 {
    360
}

fn default_fps() -> u32 {
    12
}

fn default_true() -> bool {
    true
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RecordResult {
    pub output_path: String,
    pub encoder: String,
    pub frames_rendered: usize,
    pub width: u32,
    pub height: u32,
    pub fps: u32,
    pub duration_sec: f64,
    pub storyboard_path: Option<String>,
    pub frames_dir: Option<String>,
    pub note: Option<String>,
}

/// Renders a multi-frame video (CameraShot, Orbit showcase, or Playtest Replay) via `wgpu`
/// (or software fallback), optionally burns in HUD/captions, encodes to `.mp4`/`.gif` with
/// `ffmpeg` when available, and optionally writes a 2x2 storyboard contact sheet PNG.
pub fn record_video(
    base_snapshot: &RenderSnapshot,
    req: &RecordRequest,
) -> Result<RecordResult, String> {
    // Enforce even dimensions so libx264 yuv420p encoding never fails on odd pixel sizes.
    let width = req.width.clamp(160, 1280) & !1;
    let height = req.height.clamp(90, 720) & !1;
    let fps = req.fps.clamp(4, 30);

    let frame_specs = build_frame_plan(base_snapshot, &req.mode, fps)?;
    if frame_specs.is_empty() {
        return Err("Recording produced 0 frames.".into());
    }

    let out_path = PathBuf::from(&req.output_path);
    if let Some(parent) = out_path.parent()
        && !parent.as_os_str().is_empty()
    {
        fs::create_dir_all(parent).map_err(|e| format!("failed to create output dir: {e}"))?;
    }

    let temp_dir = if let Some(ref keep) = req.keep_frames_dir {
        PathBuf::from(keep)
    } else {
        std::env::temp_dir().join(format!(
            "haumea_rec_{}_{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        ))
    };
    fs::create_dir_all(&temp_dir).map_err(|e| format!("failed to create frames dir: {e}"))?;

    let mut storyboard_samples: Vec<(Vec<u8>, u32, u32)> = Vec::new();
    let total = frame_specs.len();
    let sample_indices: [usize; 4] = [
        0,
        total / 3,
        (total * 2) / 3,
        total.saturating_sub(1),
    ];

    for (idx, plan) in frame_specs.iter().enumerate() {
        let mut snap = base_snapshot.clone();
        if let Some((vid, vpos, vheading)) = plan.driven_vehicle_pose
            && let Some(veh) = snap.objects.iter_mut().find(|o| o.id == vid)
        {
            veh.position = vpos;
            veh.rotation = RotationDegrees::new(0.0, 0.0, vheading);
        }
        if let Some(ref player_obj) = plan.synthetic_player {
            snap.objects.push(player_obj.clone());
        }
        let cam = CameraState {
            position: plan.position,
            target: plan.target,
            up: [0.0, 0.0, 1.0],
            fov: plan.fov,
            viewport: [width, height],
        };
        let mut rgba = render_snapshot_rgba(&snap, &cam, width, height, req.show_collision);

        if req.burn_hud {
            if let Some(ref top) = plan.hud_top {
                overlay_banner(&mut rgba, width, height, top, true);
            }
            if let Some(ref bottom) = plan.hud_bottom {
                overlay_banner(&mut rgba, width, height, bottom, false);
            }
        }

        let frame_path = temp_dir.join(format!("frame_{idx:05}.png"));
        write_rgba_png(&frame_path, width, height, &rgba)
            .map_err(|e| format!("failed writing frame {idx}: {e}"))?;

        if req.storyboard_path.is_some() && sample_indices.contains(&idx) && storyboard_samples.len() < 4 {
            storyboard_samples.push((rgba, width, height));
        }
    }

    let storyboard_written = if let Some(ref sb_path) = req.storyboard_path
        && !storyboard_samples.is_empty()
    {
        write_storyboard_2x2(Path::new(sb_path), &storyboard_samples)?;
        Some(sb_path.clone())
    } else {
        None
    };

    let ext = out_path
        .extension()
        .and_then(|s| s.to_str())
        .unwrap_or("mp4")
        .to_ascii_lowercase();

    let (encoder, final_output, note, keep_dir_out) = encode_frames(
        &temp_dir,
        &out_path,
        &ext,
        fps,
        req.keep_frames_dir.is_some(),
    );

    if keep_dir_out.is_none() {
        let _ = fs::remove_dir_all(&temp_dir);
    }

    Ok(RecordResult {
        output_path: final_output,
        encoder,
        frames_rendered: total,
        width,
        height,
        fps,
        duration_sec: total as f64 / f64::from(fps),
        storyboard_path: storyboard_written,
        frames_dir: keep_dir_out,
        note,
    })
}

struct PlannedFrame {
    position: [f64; 3],
    target: [f64; 3],
    fov: f64,
    hud_top: Option<String>,
    hud_bottom: Option<String>,
    synthetic_player: Option<PlacedObject>,
    driven_vehicle_pose: Option<(u64, Vec3, f64)>,
}

fn build_frame_plan(
    snap: &RenderSnapshot,
    mode: &RecordMode,
    fps: u32,
) -> Result<Vec<PlannedFrame>, String> {
    const MAX_FRAMES: usize = 360;
    match mode {
        RecordMode::Orbit {
            center,
            radius,
            height,
            duration_sec,
            caption,
        } => {
            let dur = duration_sec.clamp(0.5, 15.0);
            let total = ((dur * f64::from(fps)).round() as usize).clamp(4, MAX_FRAMES);
            let mut frames = Vec::with_capacity(total);
            for i in 0..total {
                let t = i as f64 / total.max(1) as f64;
                let angle = t * std::f64::consts::TAU;
                let pos = [
                    center[0] + angle.cos() * radius,
                    center[1] + angle.sin() * radius,
                    center[2] + height,
                ];
                frames.push(PlannedFrame {
                    position: pos,
                    target: *center,
                    fov: 58.0,
                    hud_top: caption.clone(),
                    hud_bottom: Some(format!("ORBIT {:04.1}s / {:04.1}s", t * dur, dur)),
                    synthetic_player: None,
                    driven_vehicle_pose: None,
                });
            }
            Ok(frames)
        }
        RecordMode::Shot { shot } => {
            if shot.keyframes.is_empty() {
                return Err("CameraShot has no keyframes.".into());
            }
            let mut kfs = shot.keyframes.clone();
            kfs.sort_by(|a, b| a.time_sec.total_cmp(&b.time_sec));
            let t_start = kfs.first().map(|k| k.time_sec).unwrap_or(0.0);
            let t_end = kfs.last().map(|k| k.time_sec).unwrap_or(t_start + 1.0);
            let duration = (t_end - t_start).max(0.5);
            let total = ((duration * f64::from(fps)).round() as usize).clamp(4, MAX_FRAMES);
            let mut frames = Vec::with_capacity(total);

            for i in 0..total {
                let frac = i as f64 / total.saturating_sub(1).max(1) as f64;
                let t = t_start + frac * duration;
                let (pos, mut target, fov, caption, follow) = sample_keyframes(&kfs, t);
                if let Some(CameraFollow::Entity { entity_key }) = follow
                    && let Some(obj) = snap.objects.iter().find(|o| {
                        o.extra.get("mission_key").map(String::as_str) == Some(entity_key.as_str())
                    })
                {
                    target = [obj.position.x, obj.position.y, obj.position.z + 1.0];
                }
                frames.push(PlannedFrame {
                    position: pos,
                    target,
                    fov,
                    hud_top: Some(format!("SHOT: {}", shot.name)),
                    hud_bottom: caption.or_else(|| Some(format!("T={t:04.1}s"))),
                    synthetic_player: None,
                    driven_vehicle_pose: None,
                });
            }
            Ok(frames)
        }
        RecordMode::Replay {
            frames: samples,
            player_skin,
            mission_title,
        } => {
            if samples.is_empty() {
                return Err("Replay has no recorded frames. Run a playtest or Play Mode first.".into());
            }
            let max_t = samples.last().map(|s| s.time_sec).unwrap_or(0.0).max(0.5);
            let total = ((max_t * f64::from(fps)).round() as usize)
                .clamp(samples.len().clamp(4, 8), MAX_FRAMES);
            let mut planned = Vec::with_capacity(total);

            for i in 0..total {
                let frac = i as f64 / total.saturating_sub(1).max(1) as f64;
                let t = frac * max_t;
                let sample = sample_replay(samples, t);
                let (pos, target) = if let Some(ov) = sample.camera_override {
                    ov
                } else {
                    let rad = sample.player_heading.to_radians();
                    let fx = -rad.sin();
                    let fy = rad.cos();
                    let dist = if sample.in_vehicle_model.is_some() { 8.5 } else { 5.4 };
                    let height = if sample.in_vehicle_model.is_some() { 3.3 } else { 2.2 };
                    (
                        [
                            sample.player_pos.x - fx * dist,
                            sample.player_pos.y - fy * dist,
                            sample.player_pos.z + height,
                        ],
                        [
                            sample.player_pos.x + fx * 2.5,
                            sample.player_pos.y + fy * 2.5,
                            sample.player_pos.z + 0.7,
                        ],
                    )
                };

                let synthetic = if sample.in_vehicle_model.is_none() {
                    Some(PlacedObject {
                        id: u64::MAX - 1,
                        kind: ElementKind::Actor,
                        model_id: *player_skin,
                        position: Vec3::new(
                            sample.player_pos.x,
                            sample.player_pos.y,
                            sample.player_pos.z,
                        ),
                        rotation: RotationDegrees::new(0.0, 0.0, sample.player_heading),
                        source_degrees: None,
                        draw_distance: 200.0,
                        stream_distance: 200.0,
                        world_id: -1,
                        interior_id: -1,
                        label: Some("Player".into()),
                        group: None,
                        materials: Vec::new(),
                        extra: BTreeMap::from([
                            ("anim_lib".into(), "PED".into()),
                            ("anim_name".into(), "run_player".into()),
                        ]),
                    })
                } else {
                    None
                };

                let top = match mission_title {
                    Some(mt) => format!("{mt}  -  T={:04.1}s", sample.time_sec),
                    None => format!("PLAYTEST REPLAY  -  T={:04.1}s", sample.time_sec),
                };
                let bottom = sample
                    .game_text
                    .clone()
                    .unwrap_or_else(|| sample.objective.clone());

                let driven_vehicle_pose = sample.in_vehicle_id.map(|vid| {
                    (
                        vid,
                        Vec3::new(
                            sample.player_pos.x,
                            sample.player_pos.y,
                            sample.player_pos.z - 0.25,
                        ),
                        sample.player_heading,
                    )
                });

                planned.push(PlannedFrame {
                    position: pos,
                    target,
                    fov: 60.0,
                    hud_top: Some(top),
                    hud_bottom: Some(bottom),
                    synthetic_player: synthetic,
                    driven_vehicle_pose,
                });
            }
            Ok(planned)
        }
    }
}

fn sample_keyframes(
    kfs: &[haumea_core::mission::CameraKeyframe],
    t: f64,
) -> ([f64; 3], [f64; 3], f64, Option<String>, Option<CameraFollow>) {
    if kfs.len() == 1 || t <= kfs[0].time_sec {
        let k = &kfs[0];
        return (k.position, k.target, k.fov, k.caption.clone(), k.follow.clone());
    }
    for win in kfs.windows(2) {
        let (a, b) = (&win[0], &win[1]);
        if t <= b.time_sec {
            let span = (b.time_sec - a.time_sec).max(1e-6);
            let raw = ((t - a.time_sec) / span).clamp(0.0, 1.0);
            let u = match a.easing {
                CameraEasing::Linear => raw,
                CameraEasing::Smoothstep => raw * raw * (3.0 - 2.0 * raw),
            };
            return (
                lerp3(a.position, b.position, u),
                lerp3(a.target, b.target, u),
                a.fov + (b.fov - a.fov) * u,
                a.caption.clone().or_else(|| b.caption.clone()),
                a.follow.clone().or_else(|| b.follow.clone()),
            );
        }
    }
    let last = &kfs[kfs.len() - 1];
    (
        last.position,
        last.target,
        last.fov,
        last.caption.clone(),
        last.follow.clone(),
    )
}

fn sample_replay(samples: &[ReplaySample], t: f64) -> ReplaySample {
    if samples.len() == 1 || t <= samples[0].time_sec {
        return samples[0].clone();
    }
    for win in samples.windows(2) {
        let (a, b) = (&win[0], &win[1]);
        if t <= b.time_sec {
            let span = (b.time_sec - a.time_sec).max(1e-6);
            let u = ((t - a.time_sec) / span).clamp(0.0, 1.0);
            let mut out = a.clone();
            out.time_sec = t;
            out.player_pos = Vec3::new(
                a.player_pos.x + (b.player_pos.x - a.player_pos.x) * u,
                a.player_pos.y + (b.player_pos.y - a.player_pos.y) * u,
                a.player_pos.z + (b.player_pos.z - a.player_pos.z) * u,
            );
            out.player_heading = lerp_angle_deg(a.player_heading, b.player_heading, u);
            return out;
        }
    }
    samples[samples.len() - 1].clone()
}

fn lerp3(a: [f64; 3], b: [f64; 3], t: f64) -> [f64; 3] {
    [
        a[0] + (b[0] - a[0]) * t,
        a[1] + (b[1] - a[1]) * t,
        a[2] + (b[2] - a[2]) * t,
    ]
}

fn lerp_angle_deg(a: f64, b: f64, t: f64) -> f64 {
    let diff = ((b - a + 540.0).rem_euclid(360.0)) - 180.0;
    (a + diff * t).rem_euclid(360.0)
}

fn sanitize_hud_text(raw: &str) -> String {
    let chars: Vec<char> = raw.chars().collect();
    let mut out = String::with_capacity(raw.len());
    let mut i = 0;
    while i < chars.len() {
        // Strip SA-MP GameText ~g~, ~w~, ~r~, ~y~, ~n~ tags
        if chars[i] == '~' && i + 2 < chars.len() && chars[i + 2] == '~' {
            if chars[i + 1].eq_ignore_ascii_case(&'n') {
                out.push(' ');
            }
            i += 3;
            continue;
        }
        match chars[i] {
            '|' => out.push('-'),
            '\'' | '"' => {}
            c => out.push(c),
        }
        i += 1;
    }
    out
}

fn overlay_banner(rgba: &mut [u8], width: u32, height: u32, text: &str, top: bool) {
    let clean = sanitize_hud_text(text);
    let bar_h = (height / 10).clamp(24, 40);
    let rendered = render_text_rgba(
        &clean,
        width,
        bar_h,
        0xFFFFFFFF,
        0xB80E1420,
        1,
        true,
        true,
    );
    let y_start = if top { 0 } else { height.saturating_sub(bar_h) };
    for y in 0..rendered.height.min(height.saturating_sub(y_start)) {
        for x in 0..rendered.width.min(width) {
            let si = ((y * rendered.width + x) * 4) as usize;
            let di = (((y_start + y) * width + x) * 4) as usize;
            let a = f32::from(rendered.rgba[si + 3]) / 255.0;
            for c in 0..3 {
                let src = f32::from(rendered.rgba[si + c]);
                let dst = f32::from(rgba[di + c]);
                rgba[di + c] = (src * a + dst * (1.0 - a)).round().clamp(0.0, 255.0) as u8;
            }
            rgba[di + 3] = 255;
        }
    }
}

fn write_storyboard_2x2(path: &Path, frames: &[(Vec<u8>, u32, u32)]) -> Result<(), String> {
    let (_, w, h) = frames[0];
    let out_w = w * 2;
    let out_h = h * 2;
    let mut canvas = vec![0u8; (out_w * out_h * 4) as usize];
    for (idx, (rgba, fw, fh)) in frames.iter().take(4).enumerate() {
        let ox = (idx as u32 % 2) * w;
        let oy = (idx as u32 / 2) * h;
        for y in 0..(*fh).min(h) {
            let src_row = (y * fw * 4) as usize;
            let dst_row = (((oy + y) * out_w + ox) * 4) as usize;
            let bytes = ((*fw).min(w) * 4) as usize;
            canvas[dst_row..dst_row + bytes].copy_from_slice(&rgba[src_row..src_row + bytes]);
        }
    }
    if let Some(parent) = path.parent()
        && !parent.as_os_str().is_empty()
    {
        let _ = fs::create_dir_all(parent);
    }
    write_rgba_png(path, out_w, out_h, &canvas).map_err(|e| format!("failed storyboard write: {e}"))
}

fn encode_frames(
    frames_dir: &Path,
    out_path: &Path,
    ext: &str,
    fps: u32,
    keep_frames: bool,
) -> (String, String, Option<String>, Option<String>) {
    let pattern = frames_dir.join("frame_%05d.png");
    let mut cmd = Command::new("ffmpeg");
    cmd.arg("-y")
        .arg("-framerate")
        .arg(fps.to_string())
        .arg("-i")
        .arg(&pattern);

    if ext == "gif" {
        cmd.arg("-vf").arg(format!("fps={fps},scale=iw:-1:flags=lanczos"));
    } else {
        cmd.arg("-c:v")
            .arg("libx264")
            .arg("-pix_fmt")
            .arg("yuv420p")
            .arg("-movflags")
            .arg("+faststart");
    }
    cmd.arg(out_path);

    match cmd.output() {
        Ok(out) if out.status.success() => (
            format!("ffmpeg_{ext}"),
            out_path.display().to_string(),
            None,
            keep_frames.then(|| frames_dir.display().to_string()),
        ),
        Ok(out) => {
            let stderr = String::from_utf8_lossy(&out.stderr);
            (
                "png_sequence".into(),
                frames_dir.display().to_string(),
                Some(format!(
                    "ffmpeg failed (kept PNG sequence): {}",
                    stderr.lines().last().unwrap_or("unknown error")
                )),
                Some(frames_dir.display().to_string()),
            )
        }
        Err(e) => (
            "png_sequence".into(),
            frames_dir.display().to_string(),
            Some(format!("ffmpeg unavailable ({e}); kept PNG frame sequence.")),
            Some(frames_dir.display().to_string()),
        ),
    }
}
