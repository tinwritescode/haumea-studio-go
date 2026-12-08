use serde::{Deserialize, Serialize};
use thiserror::Error;

#[derive(Debug, Error)]
pub enum IfpError {
    #[error("unexpected EOF while reading IFP stream")]
    UnexpectedEof,
    #[error("invalid IFP header magic (expected ANP3 or ANPK)")]
    InvalidMagic,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IfpKeyframe {
    pub time: f32,
    /// Unit quaternion `[x, y, z, w]` in RenderWare frame-local rotation space.
    pub rotation: [f32; 4],
    pub translation: Option<[f32; 3]>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IfpBoneTrack {
    pub name: String,
    pub bone_id: i32,
    pub frame_type: i32,
    pub frames: Vec<IfpKeyframe>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IfpAnimation {
    pub name: String,
    pub duration: f32,
    pub bones: Vec<IfpBoneTrack>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IfpLibrary {
    pub name: String,
    pub animations: Vec<IfpAnimation>,
}

#[derive(Debug, Clone, Copy)]
pub struct SampledBonePose {
    pub rotation: [f32; 4],
    pub translation: Option<[f32; 3]>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct AnimSummary {
    pub library: String,
    pub name: String,
    pub duration: f32,
    pub bone_count: usize,
}

impl IfpLibrary {
    pub fn find(&self, name: &str) -> Option<&IfpAnimation> {
        self.animations
            .iter()
            .find(|a| a.name.eq_ignore_ascii_case(name))
    }
}

impl IfpAnimation {
    /// Evaluates the interpolated rotation (SLERP) and optional translation (LERP) for a bone
    /// matched by GTA SA `bone_id` first, then case-insensitive trimmed bone name.
    pub fn sample_bone_pose(
        &self,
        bone_id: Option<i32>,
        bone_name: &str,
        time_sec: f32,
        looped: bool,
    ) -> Option<SampledBonePose> {
        let track = bone_id
            .and_then(|id| self.bones.iter().find(|b| b.bone_id == id))
            .or_else(|| {
                let clean = bone_name.trim();
                if clean.is_empty() {
                    return None;
                }
                self.bones
                    .iter()
                    .find(|b| b.name.trim().eq_ignore_ascii_case(clean))
            })?;

        if track.frames.is_empty() {
            return None;
        }
        if track.frames.len() == 1 || self.duration <= 1e-6 {
            let f = &track.frames[0];
            return Some(SampledBonePose {
                rotation: f.rotation,
                translation: f.translation,
            });
        }

        let t = if looped && self.duration > 1e-6 {
            time_sec.rem_euclid(self.duration)
        } else {
            time_sec.clamp(0.0, self.duration)
        };

        let frames = &track.frames;
        if t <= frames[0].time {
            return Some(SampledBonePose {
                rotation: frames[0].rotation,
                translation: frames[0].translation,
            });
        }
        let last = frames.len() - 1;
        if t >= frames[last].time {
            return Some(SampledBonePose {
                rotation: frames[last].rotation,
                translation: frames[last].translation,
            });
        }

        let idx = frames
            .partition_point(|f| f.time <= t)
            .saturating_sub(1)
            .min(last - 1);
        let a = &frames[idx];
        let b = &frames[idx + 1];
        let dt = (b.time - a.time).max(1e-6);
        let alpha = ((t - a.time) / dt).clamp(0.0, 1.0);

        let rotation = slerp_quat(a.rotation, b.rotation, alpha);
        let translation = match (a.translation, b.translation) {
            (Some(ta), Some(tb)) => Some([
                ta[0] + (tb[0] - ta[0]) * alpha,
                ta[1] + (tb[1] - ta[1]) * alpha,
                ta[2] + (tb[2] - ta[2]) * alpha,
            ]),
            (Some(ta), None) => Some(ta),
            (None, Some(tb)) => Some(tb),
            (None, None) => None,
        };
        Some(SampledBonePose {
            rotation,
            translation,
        })
    }
}

struct Cursor<'a> {
    data: &'a [u8],
    pos: usize,
}

impl<'a> Cursor<'a> {
    fn new(data: &'a [u8]) -> Self {
        Self { data, pos: 0 }
    }

    fn remaining(&self) -> usize {
        self.data.len().saturating_sub(self.pos)
    }

    fn take(&mut self, len: usize) -> Result<&'a [u8], IfpError> {
        let end = self.pos.checked_add(len).ok_or(IfpError::UnexpectedEof)?;
        if end > self.data.len() {
            return Err(IfpError::UnexpectedEof);
        }
        let slice = &self.data[self.pos..end];
        self.pos = end;
        Ok(slice)
    }

    fn read_u32(&mut self) -> Result<u32, IfpError> {
        Ok(u32::from_le_bytes(self.take(4)?.try_into().unwrap()))
    }

    fn read_i32(&mut self) -> Result<i32, IfpError> {
        Ok(i32::from_le_bytes(self.take(4)?.try_into().unwrap()))
    }

    fn read_i16(&mut self) -> Result<i16, IfpError> {
        Ok(i16::from_le_bytes(self.take(2)?.try_into().unwrap()))
    }

    fn read_f32(&mut self) -> Result<f32, IfpError> {
        Ok(f32::from_le_bytes(self.take(4)?.try_into().unwrap()))
    }

    fn read_fixed_str(&mut self, len: usize) -> Result<String, IfpError> {
        let bytes = self.take(len)?;
        let end = bytes.iter().position(|&b| b == 0).unwrap_or(bytes.len());
        Ok(String::from_utf8_lossy(&bytes[..end]).into_owned())
    }
}

/// Parses a GTA San Andreas (`ANP3`) or GTA III/VC (`ANPK`) `.ifp` animation archive.
pub fn parse_ifp(bytes: &[u8]) -> Result<IfpLibrary, IfpError> {
    if bytes.len() < 8 {
        return Err(IfpError::UnexpectedEof);
    }
    match &bytes[0..4] {
        b"ANP3" => parse_anp3(bytes),
        b"ANPK" => parse_anpk(bytes),
        _ => Err(IfpError::InvalidMagic),
    }
}

fn parse_anp3(bytes: &[u8]) -> Result<IfpLibrary, IfpError> {
    let mut cur = Cursor::new(bytes);
    let _magic = cur.take(4)?;
    let _offset_eof = cur.read_u32()?;
    let lib_name = cur.read_fixed_str(24)?;
    let num_anims = cur.read_u32()? as usize;

    let mut animations = Vec::with_capacity(num_anims.min(2048));
    for _ in 0..num_anims {
        if cur.remaining() < 36 {
            break;
        }
        let anim_name = cur.read_fixed_str(24)?;
        let num_objects = cur.read_u32()? as usize;
        let _frame_data_size = cur.read_u32()?;
        let _unk = cur.read_u32()?;

        let mut bones = Vec::with_capacity(num_objects.min(256));
        let mut max_time = 0.0f32;
        for _ in 0..num_objects {
            if cur.remaining() < 36 {
                break;
            }
            let obj_name = cur.read_fixed_str(24)?;
            let frame_type = cur.read_i32()?;
            let num_frames = cur.read_i32()?.max(0) as usize;
            let bone_id = cur.read_i32()?;

            let mut frames = Vec::with_capacity(num_frames.min(4096));
            for _ in 0..num_frames {
                let qx = cur.read_i16()? as f32 / 4096.0;
                let qy = cur.read_i16()? as f32 / 4096.0;
                let qz = cur.read_i16()? as f32 / 4096.0;
                let qw = cur.read_i16()? as f32 / 4096.0;
                let time = (cur.read_i16()? as f32 / 60.0).max(0.0);
                let translation = if frame_type == 4 {
                    let tx = cur.read_i16()? as f32 / 1024.0;
                    let ty = cur.read_i16()? as f32 / 1024.0;
                    let tz = cur.read_i16()? as f32 / 1024.0;
                    Some([tx, ty, tz])
                } else {
                    None
                };
                if time > max_time {
                    max_time = time;
                }
                // GTA SA ANP3 stores RenderWare row-vector quaternions directly (`quat_to_rw_mat3`).
                let rotation = normalize_quat([qx, qy, qz, qw]);
                frames.push(IfpKeyframe {
                    time,
                    rotation,
                    translation,
                });
            }

            bones.push(IfpBoneTrack {
                name: obj_name,
                bone_id,
                frame_type,
                frames,
            });
        }

        animations.push(IfpAnimation {
            name: anim_name,
            duration: max_time,
            bones,
        });
    }

    Ok(IfpLibrary {
        name: lib_name,
        animations,
    })
}

fn read_anpk_chunk<'a>(cur: &mut Cursor<'a>) -> Result<([u8; 4], &'a [u8]), IfpError> {
    let tag: [u8; 4] = cur.take(4)?.try_into().unwrap();
    let size = cur.read_u32()? as usize;
    let padded = (size + 3) & !3;
    let slice = cur.take(padded.min(cur.remaining()))?;
    let body = &slice[..size.min(slice.len())];
    Ok((tag, body))
}

fn parse_anpk(bytes: &[u8]) -> Result<IfpLibrary, IfpError> {
    let mut cur = Cursor::new(bytes);
    let (magic, anpk_body) = read_anpk_chunk(&mut cur)?;
    if &magic != b"ANPK" {
        return Err(IfpError::InvalidMagic);
    }

    let mut inner = Cursor::new(anpk_body);
    let mut lib_name = String::new();
    let mut animations = Vec::new();

    while inner.remaining() >= 8 {
        let (tag, body) = read_anpk_chunk(&mut inner)?;
        match &tag {
            b"INFO" if body.len() >= 4 => {
                let name_bytes = &body[4..];
                let end = name_bytes
                    .iter()
                    .position(|&b| b == 0)
                    .unwrap_or(name_bytes.len());
                lib_name = String::from_utf8_lossy(&name_bytes[..end]).into_owned();
            }
            b"NAME" => {
                let end = body.iter().position(|&b| b == 0).unwrap_or(body.len());
                let anim_name = String::from_utf8_lossy(&body[..end]).into_owned();
                if inner.remaining() >= 8 {
                    let (dtag, dbody) = read_anpk_chunk(&mut inner)?;
                    if &dtag == b"DGAN" {
                        animations.push(parse_anpk_dgan(anim_name, dbody)?);
                    }
                }
            }
            _ => {}
        }
    }

    Ok(IfpLibrary {
        name: lib_name,
        animations,
    })
}

fn parse_anpk_dgan(anim_name: String, dgan_body: &[u8]) -> Result<IfpAnimation, IfpError> {
    let mut cur = Cursor::new(dgan_body);
    let mut bones = Vec::new();
    let mut max_time = 0.0f32;

    while cur.remaining() >= 8 {
        let (tag, body) = read_anpk_chunk(&mut cur)?;
        if &tag != b"CPAN" {
            continue;
        }
        let mut cpan = Cursor::new(body);
        let mut bone_name = String::new();
        let mut bone_id = -1;
        let mut frames = Vec::new();
        let mut frame_type = 3;

        while cpan.remaining() >= 8 {
            let (ctag, cbody) = read_anpk_chunk(&mut cpan)?;
            match &ctag {
                b"ANIM" if cbody.len() >= 28 => {
                    let end = cbody[..28].iter().position(|&b| b == 0).unwrap_or(28);
                    bone_name = String::from_utf8_lossy(&cbody[..end]).into_owned();
                    if cbody.len() >= 44 {
                        bone_id = i32::from_le_bytes(cbody[40..44].try_into().unwrap());
                    }
                }
                b"KR00" | b"KRT0" | b"KRTS" => {
                    let has_trans = &ctag != b"KR00";
                    let has_scale = &ctag == b"KRTS";
                    frame_type = if has_trans { 4 } else { 3 };
                    let stride = 20 + if has_trans { 12 } else { 0 } + if has_scale { 12 } else { 0 };
                    let mut fc = Cursor::new(cbody);
                    while fc.remaining() >= stride {
                        let qx = fc.read_f32()?;
                        let qy = fc.read_f32()?;
                        let qz = fc.read_f32()?;
                        let qw = fc.read_f32()?;
                        let translation = if has_trans {
                            Some([fc.read_f32()?, fc.read_f32()?, fc.read_f32()?])
                        } else {
                            None
                        };
                        if has_scale {
                            let _ = fc.take(12)?;
                        }
                        let time = fc.read_f32()?.max(0.0);
                        if time > max_time {
                            max_time = time;
                        }
                        frames.push(IfpKeyframe {
                            time,
                            rotation: normalize_quat([qx, qy, qz, qw]),
                            translation,
                        });
                    }
                }
                _ => {}
            }
        }

        bones.push(IfpBoneTrack {
            name: bone_name,
            bone_id,
            frame_type,
            frames,
        });
    }

    Ok(IfpAnimation {
        name: anim_name,
        duration: max_time,
        bones,
    })
}

pub fn normalize_quat(q: [f32; 4]) -> [f32; 4] {
    let len = (q[0] * q[0] + q[1] * q[1] + q[2] * q[2] + q[3] * q[3]).sqrt();
    if len <= 1e-7 {
        [0.0, 0.0, 0.0, 1.0]
    } else {
        [q[0] / len, q[1] / len, q[2] / len, q[3] / len]
    }
}

pub fn slerp_quat(a: [f32; 4], b: [f32; 4], t: f32) -> [f32; 4] {
    let mut dot = a[0] * b[0] + a[1] * b[1] + a[2] * b[2] + a[3] * b[3];
    let mut b2 = b;
    if dot < 0.0 {
        dot = -dot;
        b2 = [-b[0], -b[1], -b[2], -b[3]];
    }
    if dot > 0.9995 {
        return normalize_quat([
            a[0] + (b2[0] - a[0]) * t,
            a[1] + (b2[1] - a[1]) * t,
            a[2] + (b2[2] - a[2]) * t,
            a[3] + (b2[3] - a[3]) * t,
        ]);
    }
    let theta_0 = dot.clamp(-1.0, 1.0).acos();
    let theta = theta_0 * t;
    let sin_theta = theta.sin();
    let sin_theta_0 = theta_0.sin();
    let s0 = theta.cos() - dot * sin_theta / sin_theta_0;
    let s1 = sin_theta / sin_theta_0;
    normalize_quat([
        s0 * a[0] + s1 * b2[0],
        s0 * a[1] + s1 * b2[1],
        s0 * a[2] + s1 * b2[2],
        s0 * a[3] + s1 * b2[3],
    ])
}
