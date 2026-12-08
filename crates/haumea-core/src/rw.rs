use crate::col::{ColModel, parse_col_archive};
use crate::ifp::IfpAnimation;
use serde::{Deserialize, Serialize};
use thiserror::Error;

const RW_STRUCT: u32 = 0x01;
const RW_STRING: u32 = 0x02;
const RW_EXTENSION: u32 = 0x03;
const RW_TEXTURE: u32 = 0x06;
const RW_MATERIAL: u32 = 0x07;
const RW_MATERIAL_LIST: u32 = 0x08;
const RW_FRAME_LIST: u32 = 0x0E;
const RW_GEOMETRY: u32 = 0x0F;
const RW_CLUMP: u32 = 0x10;
const RW_ATOMIC: u32 = 0x14;
const RW_TEXTURE_NATIVE: u32 = 0x15;
const RW_TEXTURE_DICT: u32 = 0x16;
const RW_GEOMETRY_LIST: u32 = 0x1A;
const RW_SKIN_PLG: u32 = 0x0116;
const RW_HANIM_PLG: u32 = 0x011E;
const RW_BIN_MESH: u32 = 0x050E;
const RW_ROCKSTAR_COL_MODEL: u32 = 0x0253_F2FA;
const RW_ROCKSTAR_NODE_NAME: u32 = 0x0253_F2FE;

#[derive(Debug, Error)]
pub enum RwError {
    #[error("unexpected EOF while reading RenderWare stream")]
    UnexpectedEof,
    #[error("invalid chunk: {0}")]
    InvalidChunk(String),
    #[error("unsupported texture format: {0}")]
    UnsupportedTextureFormat(String),
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DffMaterial {
    pub color: [u8; 4],
    pub texture_name: Option<String>,
    pub mask_name: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DffSubmesh {
    pub material_index: u32,
    pub indices: Vec<u32>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DffFrame {
    pub name: String,
    /// RenderWare local basis rows: `[right, up, at]` (row-vector convention: `p' = p * R + pos`).
    pub rotation: [[f32; 3]; 3],
    pub position: [f32; 3],
    pub parent: i32,
    pub hanim_node_id: Option<i32>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct HAnimBone {
    pub node_id: i32,
    pub node_index: u32,
    pub flags: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DffAtomic {
    pub frame_index: u32,
    pub geometry_index: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DffSkin {
    pub num_bones: u8,
    pub bone_indices: Vec<[u8; 4]>,
    pub bone_weights: Vec<[f32; 4]>,
    /// Row-major 4×4 inverse bind matrices (`v_bone = v_mesh * inv_bind`).
    pub inv_bind_matrices: Vec<[[f32; 4]; 4]>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DffGeometry {
    pub positions: Vec<[f32; 3]>,
    pub normals: Vec<[f32; 3]>,
    pub uvs: Vec<[f32; 2]>,
    pub colors: Vec<[u8; 4]>,
    pub materials: Vec<DffMaterial>,
    pub submeshes: Vec<DffSubmesh>,
    pub bounding_sphere: [f32; 4],
    #[serde(default)]
    pub skin: Option<DffSkin>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DffModel {
    pub frame_names: Vec<String>,
    #[serde(default)]
    pub frames: Vec<DffFrame>,
    #[serde(default)]
    pub hanim_bones: Vec<HAnimBone>,
    #[serde(default)]
    pub atomics: Vec<DffAtomic>,
    pub geometries: Vec<DffGeometry>,
    #[serde(default, skip)]
    pub embedded_col: Option<ColModel>,
}

#[derive(Debug, Clone)]
pub struct DecodedTexture {
    pub name: String,
    pub width: u32,
    pub height: u32,
    /// Tightly packed RGBA8 (`width * height * 4` bytes).
    pub rgba: Vec<u8>,
}

#[derive(Debug, Clone, Default)]
pub struct TxdArchive {
    pub textures: Vec<DecodedTexture>,
}

impl TxdArchive {
    pub fn find(&self, name: &str) -> Option<&DecodedTexture> {
        self.textures
            .iter()
            .find(|t| t.name.eq_ignore_ascii_case(name))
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

    fn take(&mut self, len: usize) -> Result<&'a [u8], RwError> {
        let end = self.pos.checked_add(len).ok_or(RwError::UnexpectedEof)?;
        if end > self.data.len() {
            return Err(RwError::UnexpectedEof);
        }
        let slice = &self.data[self.pos..end];
        self.pos = end;
        Ok(slice)
    }

    fn read_u8(&mut self) -> Result<u8, RwError> {
        Ok(self.take(1)?[0])
    }

    fn read_u16(&mut self) -> Result<u16, RwError> {
        Ok(u16::from_le_bytes(self.take(2)?.try_into().unwrap()))
    }

    fn read_u32(&mut self) -> Result<u32, RwError> {
        Ok(u32::from_le_bytes(self.take(4)?.try_into().unwrap()))
    }

    fn read_f32(&mut self) -> Result<f32, RwError> {
        Ok(f32::from_le_bytes(self.take(4)?.try_into().unwrap()))
    }

    fn read_chunk(&mut self) -> Result<(u32, &'a [u8], u32), RwError> {
        let kind = self.read_u32()?;
        let size = self.read_u32()? as usize;
        let version = self.read_u32()?;
        let payload = self.take(size)?;
        Ok((kind, payload, version))
    }
}

fn unpack_rw_library_version(stamp: u32) -> u32 {
    if (stamp & 0xFFFF_0000) != 0 {
        (((stamp >> 14) & 0x3FF00) + 0x30000) | ((stamp >> 16) & 0x3F)
    } else {
        stamp << 8
    }
}

fn read_cstr(bytes: &[u8]) -> String {
    let end = bytes.iter().position(|&b| b == 0).unwrap_or(bytes.len());
    String::from_utf8_lossy(&bytes[..end]).into_owned()
}

pub fn parse_dff(bytes: &[u8]) -> Result<DffModel, RwError> {
    let mut cur = Cursor::new(bytes);
    let (kind, clump_payload, _) = cur.read_chunk()?;
    if kind != RW_CLUMP {
        return Err(RwError::InvalidChunk(format!(
            "expected Clump (0x10), got 0x{kind:X}"
        )));
    }

    let mut frames = Vec::new();
    let mut hanim_bones = Vec::new();
    let mut geometries = Vec::new();
    let mut atomics = Vec::new();
    let mut embedded_col = None;
    let mut inner = Cursor::new(clump_payload);
    while inner.remaining() >= 12 {
        let (child_kind, child_payload, _) = inner.read_chunk()?;
        match child_kind {
            RW_FRAME_LIST => {
                let (parsed_frames, parsed_bones) = parse_frame_list(child_payload)?;
                frames = parsed_frames;
                hanim_bones = parsed_bones;
            }
            RW_GEOMETRY_LIST => geometries = parse_geometry_list(child_payload)?,
            RW_ATOMIC => {
                if let Some(a) = parse_atomic(child_payload) {
                    atomics.push(a);
                }
            }
            RW_EXTENSION => {
                let mut ext = Cursor::new(child_payload);
                while ext.remaining() >= 12 {
                    let (ek, eb, _) = ext.read_chunk()?;
                    if ek == RW_ROCKSTAR_COL_MODEL
                        && let Ok(cols) = parse_col_archive(eb)
                        && let Some(c) = cols.into_iter().next()
                    {
                        embedded_col = Some(c);
                    }
                }
            }
            _ => {}
        }
    }

    let frame_names = frames.iter().map(|f| f.name.clone()).collect();
    Ok(DffModel {
        frame_names,
        frames,
        hanim_bones,
        atomics,
        geometries,
        embedded_col,
    })
}

fn parse_atomic(payload: &[u8]) -> Option<DffAtomic> {
    let mut cur = Cursor::new(payload);
    while cur.remaining() >= 12 {
        let (kind, body, _) = cur.read_chunk().ok()?;
        if kind == RW_STRUCT && body.len() >= 8 {
            let mut s = Cursor::new(body);
            let frame_index = s.read_u32().ok()?;
            let geometry_index = s.read_u32().ok()?;
            return Some(DffAtomic {
                frame_index,
                geometry_index,
            });
        }
    }
    None
}

fn parse_frame_list(payload: &[u8]) -> Result<(Vec<DffFrame>, Vec<HAnimBone>), RwError> {
    let mut cur = Cursor::new(payload);
    let mut frames: Vec<DffFrame> = Vec::new();
    let mut hanim_bones: Vec<HAnimBone> = Vec::new();
    let mut ext_idx = 0usize;

    while cur.remaining() >= 12 {
        let (kind, body, _) = cur.read_chunk()?;
        match kind {
            RW_STRUCT if body.len() >= 4 => {
                let mut s = Cursor::new(body);
                let count = s.read_u32()? as usize;
                let need = count.checked_mul(56).ok_or(RwError::UnexpectedEof)?;
                if need <= s.remaining() {
                    frames.reserve(count);
                    for _ in 0..count {
                        let r0 = [s.read_f32()?, s.read_f32()?, s.read_f32()?];
                        let r1 = [s.read_f32()?, s.read_f32()?, s.read_f32()?];
                        let r2 = [s.read_f32()?, s.read_f32()?, s.read_f32()?];
                        let pos = [s.read_f32()?, s.read_f32()?, s.read_f32()?];
                        let parent = s.read_u32()? as i32;
                        let _flags = s.read_u32()?;
                        frames.push(DffFrame {
                            name: String::new(),
                            rotation: [r0, r1, r2],
                            position: pos,
                            parent,
                            hanim_node_id: None,
                        });
                    }
                }
            }
            RW_EXTENSION => {
                let mut ext = Cursor::new(body);
                let mut found_name = None;
                let mut found_node_id = None;
                while ext.remaining() >= 12 {
                    let (ext_kind, ext_body, _) = ext.read_chunk()?;
                    if ext_kind == RW_ROCKSTAR_NODE_NAME {
                        found_name = Some(read_cstr(ext_body));
                    } else if ext_kind == RW_HANIM_PLG && ext_body.len() >= 12 {
                        let mut hs = Cursor::new(ext_body);
                        let _ver = hs.read_u32()?;
                        let node_id = hs.read_u32()? as i32;
                        let num_nodes = hs.read_u32()? as usize;
                        found_node_id = Some(node_id);
                        if num_nodes > 0 && hs.remaining() >= 8 + num_nodes * 12 {
                            let _flags = hs.read_u32()?;
                            let _key_size = hs.read_u32()?;
                            let mut bones = Vec::with_capacity(num_nodes);
                            for _ in 0..num_nodes {
                                let b_id = hs.read_u32()? as i32;
                                let b_idx = hs.read_u32()?;
                                let b_flags = hs.read_u32()?;
                                bones.push(HAnimBone {
                                    node_id: b_id,
                                    node_index: b_idx,
                                    flags: b_flags,
                                });
                            }
                            if hanim_bones.is_empty() {
                                hanim_bones = bones;
                            }
                        }
                    }
                }
                if let Some(frame) = frames.get_mut(ext_idx) {
                    if let Some(name) = found_name {
                        frame.name = name;
                    }
                    frame.hanim_node_id = found_node_id;
                } else {
                    frames.push(DffFrame {
                        name: found_name.unwrap_or_default(),
                        rotation: [[1.0, 0.0, 0.0], [0.0, 1.0, 0.0], [0.0, 0.0, 1.0]],
                        position: [0.0, 0.0, 0.0],
                        parent: -1,
                        hanim_node_id: found_node_id,
                    });
                }
                ext_idx += 1;
            }
            _ => {}
        }
    }
    Ok((frames, hanim_bones))
}

fn parse_geometry_list(payload: &[u8]) -> Result<Vec<DffGeometry>, RwError> {
    let mut cur = Cursor::new(payload);
    let mut out = Vec::new();
    while cur.remaining() >= 12 {
        let (kind, body, version) = cur.read_chunk()?;
        if kind == RW_GEOMETRY {
            out.push(parse_geometry(body, version)?);
        }
    }
    Ok(out)
}

fn parse_geometry(payload: &[u8], rw_stamp: u32) -> Result<DffGeometry, RwError> {
    let mut cur = Cursor::new(payload);
    let mut positions = Vec::new();
    let mut normals = Vec::new();
    let mut uvs = Vec::new();
    let mut colors = Vec::new();
    let mut fallback_tris: Vec<(u16, [u32; 3])> = Vec::new();
    let mut materials = Vec::new();
    let mut submeshes = Vec::new();
    let mut skin = None;
    let mut bounding_sphere = [0.0f32; 4];

    while cur.remaining() >= 12 {
        let (kind, body, version) = cur.read_chunk()?;
        match kind {
            RW_STRUCT => {
                let mut s = Cursor::new(body);
                let format = s.read_u32()?;
                let num_tris = s.read_u32()? as usize;
                let num_verts = s.read_u32()? as usize;
                let _num_morphs = s.read_u32()?;

                let lib_ver = unpack_rw_library_version(if version != 0 { version } else { rw_stamp });
                if lib_ver < 0x34000 {
                    let _ambient = s.read_f32()?;
                    let _specular = s.read_f32()?;
                    let _diffuse = s.read_f32()?;
                }

                let is_native = (format & 0x0100_0000) != 0;
                if !is_native {
                    if (format & 0x08) != 0 {
                        let need = num_verts.checked_mul(4).ok_or(RwError::UnexpectedEof)?;
                        if need > s.remaining() {
                            return Err(RwError::UnexpectedEof);
                        }
                        colors.reserve(num_verts);
                        for _ in 0..num_verts {
                            let c = s.take(4)?;
                            colors.push([c[0], c[1], c[2], c[3]]);
                        }
                    }

                    let mut uv_sets = ((format >> 16) & 0xFF) as usize;
                    if uv_sets == 0 {
                        if (format & 0x80) != 0 {
                            uv_sets = 2;
                        } else if (format & 0x04) != 0 {
                            uv_sets = 1;
                        }
                    }
                    let uv_need = uv_sets
                        .checked_mul(num_verts)
                        .and_then(|n| n.checked_mul(8))
                        .ok_or(RwError::UnexpectedEof)?;
                    if uv_need > s.remaining() {
                        return Err(RwError::UnexpectedEof);
                    }
                    for set_idx in 0..uv_sets {
                        for _ in 0..num_verts {
                            let u = s.read_f32()?;
                            let v = s.read_f32()?;
                            if set_idx == 0 {
                                uvs.push([u, v]);
                            }
                        }
                    }

                    let tri_need = num_tris.checked_mul(8).ok_or(RwError::UnexpectedEof)?;
                    if tri_need > s.remaining() {
                        return Err(RwError::UnexpectedEof);
                    }
                    fallback_tris.reserve(num_tris);
                    for _ in 0..num_tris {
                        let v2 = s.read_u16()? as u32;
                        let v1 = s.read_u16()? as u32;
                        let mat_id = s.read_u16()?;
                        let v3 = s.read_u16()? as u32;
                        fallback_tris.push((mat_id, [v1, v2, v3]));
                    }
                }

                // Morph target 0
                bounding_sphere = [s.read_f32()?, s.read_f32()?, s.read_f32()?, s.read_f32()?];
                let has_verts = s.read_u32()? != 0;
                let has_normals = s.read_u32()? != 0;
                if has_verts {
                    let need = num_verts.checked_mul(12).ok_or(RwError::UnexpectedEof)?;
                    if need > s.remaining() {
                        return Err(RwError::UnexpectedEof);
                    }
                    positions.reserve(num_verts);
                    for _ in 0..num_verts {
                        positions.push([s.read_f32()?, s.read_f32()?, s.read_f32()?]);
                    }
                }
                if has_normals {
                    let need = num_verts.checked_mul(12).ok_or(RwError::UnexpectedEof)?;
                    if need > s.remaining() {
                        return Err(RwError::UnexpectedEof);
                    }
                    normals.reserve(num_verts);
                    for _ in 0..num_verts {
                        normals.push([s.read_f32()?, s.read_f32()?, s.read_f32()?]);
                    }
                }
            }
            RW_MATERIAL_LIST => {
                materials = parse_material_list(body)?;
            }
            RW_EXTENSION => {
                let mut ext = Cursor::new(body);
                while ext.remaining() >= 12 {
                    let (ext_kind, ext_body, _) = ext.read_chunk()?;
                    if ext_kind == RW_BIN_MESH {
                        submeshes = parse_bin_mesh(ext_body)?;
                    } else if ext_kind == RW_SKIN_PLG {
                        skin = parse_skin_plg(ext_body, positions.len()).ok();
                    }
                }
            }
            _ => {}
        }
    }

    if submeshes.is_empty() && !fallback_tris.is_empty() {
        let mut by_mat: std::collections::BTreeMap<u32, Vec<u32>> = std::collections::BTreeMap::new();
        for (mat_id, tri) in fallback_tris {
            by_mat.entry(mat_id as u32).or_default().extend_from_slice(&tri);
        }
        submeshes = by_mat
            .into_iter()
            .map(|(material_index, indices)| DffSubmesh {
                material_index,
                indices,
            })
            .collect();
    }

    Ok(DffGeometry {
        positions,
        normals,
        uvs,
        colors,
        materials,
        submeshes,
        bounding_sphere,
        skin,
    })
}

fn parse_skin_plg(payload: &[u8], num_verts: usize) -> Result<DffSkin, RwError> {
    let mut s = Cursor::new(payload);
    let num_bones = s.read_u8()?;
    let num_used = s.read_u8()? as usize;
    let max_weights = s.read_u8()?;
    let _pad = s.read_u8()?;

    let _used_indices = s.take(num_used)?;

    let idx_need = num_verts.checked_mul(4).ok_or(RwError::UnexpectedEof)?;
    if idx_need > s.remaining() {
        return Err(RwError::UnexpectedEof);
    }
    let mut bone_indices = Vec::with_capacity(num_verts);
    for _ in 0..num_verts {
        let b = s.take(4)?;
        bone_indices.push([b[0], b[1], b[2], b[3]]);
    }

    let w_need = num_verts.checked_mul(16).ok_or(RwError::UnexpectedEof)?;
    if w_need > s.remaining() {
        return Err(RwError::UnexpectedEof);
    }
    let mut bone_weights = Vec::with_capacity(num_verts);
    for _ in 0..num_verts {
        bone_weights.push([s.read_f32()?, s.read_f32()?, s.read_f32()?, s.read_f32()?]);
    }

    let n_bones = num_bones as usize;
    let mut inv_bind_matrices = Vec::with_capacity(n_bones);
    for _ in 0..n_bones {
        if max_weights == 0 && s.remaining() >= 4 {
            // RW 3.4/3.5 marker before each bone matrix
            let _ = s.read_u32()?;
        }
        if s.remaining() < 64 {
            return Err(RwError::UnexpectedEof);
        }
        let mut m = [[0.0f32; 4]; 4];
        for row in &mut m {
            for cell in row.iter_mut() {
                *cell = s.read_f32()?;
            }
        }
        // RW sometimes writes 0xdeaddead into column 3 of inverse-bind matrices; force affine [0,0,0,1].
        m[0][3] = 0.0;
        m[1][3] = 0.0;
        m[2][3] = 0.0;
        m[3][3] = 1.0;
        inv_bind_matrices.push(m);
    }

    Ok(DffSkin {
        num_bones,
        bone_indices,
        bone_weights,
        inv_bind_matrices,
    })
}

fn parse_material_list(payload: &[u8]) -> Result<Vec<DffMaterial>, RwError> {
    let mut cur = Cursor::new(payload);
    let mut mats = Vec::new();
    while cur.remaining() >= 12 {
        let (kind, body, _) = cur.read_chunk()?;
        if kind == RW_MATERIAL {
            mats.push(parse_material(body)?);
        }
    }
    Ok(mats)
}

fn parse_material(payload: &[u8]) -> Result<DffMaterial, RwError> {
    let mut cur = Cursor::new(payload);
    let mut color = [255u8; 4];
    let mut texture_name = None;
    let mut mask_name = None;

    while cur.remaining() >= 12 {
        let (kind, body, _) = cur.read_chunk()?;
        match kind {
            RW_STRUCT if body.len() >= 8 => {
                color = [body[4], body[5], body[6], body[7]];
            }
            RW_TEXTURE => {
                let mut tex = Cursor::new(body);
                let mut str_idx = 0;
                while tex.remaining() >= 12 {
                    let (tk, tb, _) = tex.read_chunk()?;
                    if tk == RW_STRING {
                        let s = read_cstr(tb);
                        if str_idx == 0 && !s.is_empty() {
                            texture_name = Some(s);
                        } else if str_idx == 1 && !s.is_empty() {
                            mask_name = Some(s);
                        }
                        str_idx += 1;
                    }
                }
            }
            _ => {}
        }
    }

    Ok(DffMaterial {
        color,
        texture_name,
        mask_name,
    })
}

fn parse_bin_mesh(payload: &[u8]) -> Result<Vec<DffSubmesh>, RwError> {
    let mut s = Cursor::new(payload);
    let flags = s.read_u32()?;
    let is_strip = (flags & 1) != 0;
    let num_splits = s.read_u32()? as usize;
    let _total_indices = s.read_u32()?;

    let split_header_need = num_splits.checked_mul(8).ok_or(RwError::UnexpectedEof)?;
    if split_header_need > s.remaining() {
        return Err(RwError::UnexpectedEof);
    }
    let mut out = Vec::with_capacity(num_splits);
    for _ in 0..num_splits {
        let count = s.read_u32()? as usize;
        let material_index = s.read_u32()?;
        let idx_need = count.checked_mul(4).ok_or(RwError::UnexpectedEof)?;
        if idx_need > s.remaining() {
            return Err(RwError::UnexpectedEof);
        }
        let mut raw = Vec::with_capacity(count);
        for _ in 0..count {
            raw.push(s.read_u32()?);
        }
        let indices = if is_strip {
            let tri_cap = count
                .saturating_sub(2)
                .checked_mul(3)
                .ok_or(RwError::UnexpectedEof)?;
            let mut tris = Vec::with_capacity(tri_cap);
            for i in 0..raw.len().saturating_sub(2) {
                let (a, b, c) = if i % 2 == 0 {
                    (raw[i], raw[i + 1], raw[i + 2])
                } else {
                    (raw[i], raw[i + 2], raw[i + 1])
                };
                if a != b && b != c && a != c {
                    tris.extend_from_slice(&[a, b, c]);
                }
            }
            tris
        } else {
            raw
        };
        out.push(DffSubmesh {
            material_index,
            indices,
        });
    }
    Ok(out)
}

pub fn parse_txd(bytes: &[u8]) -> Result<TxdArchive, RwError> {
    let mut cur = Cursor::new(bytes);
    let (kind, payload, _) = cur.read_chunk()?;
    if kind != RW_TEXTURE_DICT {
        return Err(RwError::InvalidChunk(format!(
            "expected TextureDictionary (0x16), got 0x{kind:X}"
        )));
    }

    let mut textures = Vec::new();
    let mut inner = Cursor::new(payload);
    while inner.remaining() >= 12 {
        let (child_kind, child_payload, _) = inner.read_chunk()?;
        if child_kind == RW_TEXTURE_NATIVE
            && let Ok(tex) = parse_texture_native(child_payload)
        {
            textures.push(tex);
        }
    }

    Ok(TxdArchive { textures })
}

/// Fast header-only scan that extracts texture names from a PC TXD archive without decoding
/// palettes or DXT/BGRA raster buffers.
pub fn parse_txd_texture_names(bytes: &[u8]) -> Result<Vec<String>, RwError> {
    let mut cur = Cursor::new(bytes);
    let (kind, payload, _) = cur.read_chunk()?;
    if kind != RW_TEXTURE_DICT {
        return Err(RwError::InvalidChunk(format!(
            "expected TextureDictionary (0x16), got 0x{kind:X}"
        )));
    }

    let mut names = Vec::new();
    let mut inner = Cursor::new(payload);
    while inner.remaining() >= 12 {
        let (child_kind, child_payload, _) = inner.read_chunk()?;
        if child_kind == RW_TEXTURE_NATIVE
            && let Ok(name) = parse_texture_native_name(child_payload)
            && !name.is_empty()
        {
            names.push(name);
        }
    }

    Ok(names)
}

fn parse_texture_native_name(payload: &[u8]) -> Result<String, RwError> {
    let mut cur = Cursor::new(payload);
    while cur.remaining() >= 12 {
        let (kind, body, _) = cur.read_chunk()?;
        if kind != RW_STRUCT {
            continue;
        }
        let mut s = Cursor::new(body);
        let platform_id = s.read_u32()?;
        if platform_id != 8 && platform_id != 9 {
            return Err(RwError::UnsupportedTextureFormat(format!(
                "non-PC platform id {platform_id}"
            )));
        }
        let _filter_flags = s.read_u32()?;
        return Ok(read_cstr(s.take(32)?));
    }
    Err(RwError::InvalidChunk("TextureNative missing Struct".into()))
}

fn parse_texture_native(payload: &[u8]) -> Result<DecodedTexture, RwError> {
    let mut cur = Cursor::new(payload);
    while cur.remaining() >= 12 {
        let (kind, body, _) = cur.read_chunk()?;
        if kind != RW_STRUCT {
            continue;
        }
        let mut s = Cursor::new(body);
        let platform_id = s.read_u32()?;
        if platform_id != 8 && platform_id != 9 {
            return Err(RwError::UnsupportedTextureFormat(format!(
                "non-PC platform id {platform_id}"
            )));
        }
        let _filter_flags = s.read_u32()?;
        let name = read_cstr(s.take(32)?);
        let _mask_name = read_cstr(s.take(32)?);
        let raster_format = s.read_u32()?;
        let d3d_or_alpha = s.read_u32()?;
        let width = s.read_u16()? as u32;
        let height = s.read_u16()? as u32;
        let depth = s.read_u8()?;
        let _num_levels = s.read_u8()?;
        let _raster_type = s.read_u8()?;
        let flags_or_comp = s.read_u8()?;

        let is_pal8 = (raster_format & 0x2000) != 0;
        let palette = if is_pal8 {
            Some(s.take(256 * 4)?)
        } else {
            None
        };

        let data_size = s.read_u32()? as usize;
        let pixel_bytes = s.take(data_size)?;

        let rgba = decode_pc_raster(
            platform_id,
            raster_format,
            d3d_or_alpha,
            flags_or_comp,
            depth,
            width,
            height,
            palette,
            pixel_bytes,
        )?;

        return Ok(DecodedTexture {
            name,
            width,
            height,
            rgba,
        });
    }
    Err(RwError::InvalidChunk("TextureNative missing Struct".into()))
}

#[allow(clippy::too_many_arguments)]
fn decode_pc_raster(
    platform_id: u32,
    raster_format: u32,
    d3d_or_alpha: u32,
    flags_or_comp: u8,
    depth: u8,
    width: u32,
    height: u32,
    palette: Option<&[u8]>,
    data: &[u8],
) -> Result<Vec<u8>, RwError> {
    const MAX_TEX_DIM: u32 = 4096;
    if width == 0 || height == 0 || width > MAX_TEX_DIM || height > MAX_TEX_DIM {
        return Err(RwError::UnsupportedTextureFormat(format!(
            "invalid texture dimensions {width}x{height}"
        )));
    }
    let pixel_count = (width as usize)
        .checked_mul(height as usize)
        .ok_or_else(|| RwError::UnsupportedTextureFormat("texture size overflow".into()))?;
    let rgba_len = pixel_count
        .checked_mul(4)
        .ok_or_else(|| RwError::UnsupportedTextureFormat("texture byte size overflow".into()))?;

    if let Some(pal) = palette {
        let mut out = vec![0u8; rgba_len];
        for (i, &idx) in data.iter().take(pixel_count).enumerate() {
            let p = idx as usize * 4;
            out[i * 4..i * 4 + 4].copy_from_slice(&pal[p..p + 4]);
        }
        return Ok(out);
    }

    // D3D9 FourCC compression (`DXT1`, `DXT3`, `DXT5`) or D3D8 compression byte (1, 3, 5)
    let is_dxt1 = (platform_id == 9 && d3d_or_alpha == u32::from_le_bytes(*b"DXT1"))
        || (platform_id == 8 && flags_or_comp == 1);
    let is_dxt3 = (platform_id == 9 && d3d_or_alpha == u32::from_le_bytes(*b"DXT3"))
        || (platform_id == 8 && flags_or_comp == 3);
    let is_dxt5 = (platform_id == 9 && d3d_or_alpha == u32::from_le_bytes(*b"DXT5"))
        || (platform_id == 8 && flags_or_comp == 5);

    if is_dxt1 {
        return Ok(decode_dxt1(data, width, height));
    }
    if is_dxt3 {
        return Ok(decode_dxt3(data, width, height));
    }
    if is_dxt5 {
        return Ok(decode_dxt5(data, width, height));
    }

    let mut out = vec![255u8; rgba_len];
    let fmt_bits = raster_format & 0x0F00;

    match depth {
        32 => {
            let force_opaque = fmt_bits == 0x0600 || (platform_id == 9 && d3d_or_alpha == 22);
            for (i, px) in data.as_chunks::<4>().0.iter().take(pixel_count).enumerate() {
                // PC D3D8/D3D9 32-bit rasters store BGRA
                out[i * 4] = px[2];
                out[i * 4 + 1] = px[1];
                out[i * 4 + 2] = px[0];
                out[i * 4 + 3] = if force_opaque { 255 } else { px[3] };
            }
            Ok(out)
        }
        24 => {
            for (i, px) in data.as_chunks::<3>().0.iter().take(pixel_count).enumerate() {
                out[i * 4] = px[2];
                out[i * 4 + 1] = px[1];
                out[i * 4 + 2] = px[0];
                out[i * 4 + 3] = 255;
            }
            Ok(out)
        }
        16 => {
            for (i, px) in data.as_chunks::<2>().0.iter().take(pixel_count).enumerate() {
                let v = u16::from_le_bytes([px[0], px[1]]);
                let (r, g, b, a) = match fmt_bits {
                    0x0100 => (
                        (((v >> 10) & 0x1F) * 255 / 31) as u8,
                        (((v >> 5) & 0x1F) * 255 / 31) as u8,
                        ((v & 0x1F) * 255 / 31) as u8,
                        if (v & 0x8000) != 0 { 255 } else { 0 },
                    ),
                    0x0300 => (
                        (((v >> 8) & 0x0F) * 17) as u8,
                        (((v >> 4) & 0x0F) * 17) as u8,
                        ((v & 0x0F) * 17) as u8,
                        (((v >> 12) & 0x0F) * 17) as u8,
                    ),
                    _ => {
                        let (r, g, b) = unpack_rgb565(v);
                        (r, g, b, 255)
                    }
                };
                out[i * 4..i * 4 + 4].copy_from_slice(&[r, g, b, a]);
            }
            Ok(out)
        }
        _ => Err(RwError::UnsupportedTextureFormat(format!(
            "depth={depth} fmt=0x{raster_format:X} d3d=0x{d3d_or_alpha:X}"
        ))),
    }
}

fn unpack_rgb565(c: u16) -> (u8, u8, u8) {
    let r = (((c >> 11) & 0x1F) * 255 / 31) as u8;
    let g = (((c >> 5) & 0x3F) * 255 / 63) as u8;
    let b = ((c & 0x1F) * 255 / 31) as u8;
    (r, g, b)
}

fn decode_dxt_color_block(block: &[u8], allow_transparent_1bit: bool) -> [[u8; 4]; 16] {
    let c0 = u16::from_le_bytes([block[0], block[1]]);
    let c1 = u16::from_le_bytes([block[2], block[3]]);
    let (r0, g0, b0) = unpack_rgb565(c0);
    let (r1, g1, b1) = unpack_rgb565(c1);

    let palette: [[u8; 4]; 4] = if c0 > c1 || !allow_transparent_1bit {
        [
            [r0, g0, b0, 255],
            [r1, g1, b1, 255],
            [
                ((2 * r0 as u16 + r1 as u16) / 3) as u8,
                ((2 * g0 as u16 + g1 as u16) / 3) as u8,
                ((2 * b0 as u16 + b1 as u16) / 3) as u8,
                255,
            ],
            [
                ((r0 as u16 + 2 * r1 as u16) / 3) as u8,
                ((g0 as u16 + 2 * g1 as u16) / 3) as u8,
                ((b0 as u16 + 2 * b1 as u16) / 3) as u8,
                255,
            ],
        ]
    } else {
        [
            [r0, g0, b0, 255],
            [r1, g1, b1, 255],
            [
                ((r0 as u16 + r1 as u16) / 2) as u8,
                ((g0 as u16 + g1 as u16) / 2) as u8,
                ((b0 as u16 + b1 as u16) / 2) as u8,
                255,
            ],
            [0, 0, 0, 0],
        ]
    };

    let indices = u32::from_le_bytes([block[4], block[5], block[6], block[7]]);
    let mut pixels = [[0u8; 4]; 16];
    for (i, px) in pixels.iter_mut().enumerate() {
        let code = ((indices >> (i * 2)) & 0x3) as usize;
        *px = palette[code];
    }
    pixels
}

fn blit_4x4(out: &mut [u8], width: u32, height: u32, bx: u32, by: u32, pixels: &[[u8; 4]; 16]) {
    for py in 0..4 {
        let y = by * 4 + py;
        if y >= height {
            continue;
        }
        for px in 0..4 {
            let x = bx * 4 + px;
            if x >= width {
                continue;
            }
            let dst = ((y * width + x) * 4) as usize;
            out[dst..dst + 4].copy_from_slice(&pixels[(py * 4 + px) as usize]);
        }
    }
}

pub fn decode_dxt1(data: &[u8], width: u32, height: u32) -> Vec<u8> {
    let Some(rgba_len) = (width as usize)
        .checked_mul(height as usize)
        .and_then(|p| p.checked_mul(4))
    else {
        return Vec::new();
    };
    let mut out = vec![0u8; rgba_len];
    let bw = width.div_ceil(4) as usize;
    let bh = height.div_ceil(4) as usize;
    for by in 0..bh {
        for bx in 0..bw {
            let Some(off) = by
                .checked_mul(bw)
                .and_then(|r| r.checked_add(bx))
                .and_then(|b| b.checked_mul(8))
            else {
                break;
            };
            if off + 8 > data.len() {
                break;
            }
            let pixels = decode_dxt_color_block(&data[off..off + 8], true);
            blit_4x4(&mut out, width, height, bx as u32, by as u32, &pixels);
        }
    }
    out
}

pub fn decode_dxt3(data: &[u8], width: u32, height: u32) -> Vec<u8> {
    let Some(rgba_len) = (width as usize)
        .checked_mul(height as usize)
        .and_then(|p| p.checked_mul(4))
    else {
        return Vec::new();
    };
    let mut out = vec![0u8; rgba_len];
    let bw = width.div_ceil(4) as usize;
    let bh = height.div_ceil(4) as usize;
    for by in 0..bh {
        for bx in 0..bw {
            let Some(off) = by
                .checked_mul(bw)
                .and_then(|r| r.checked_add(bx))
                .and_then(|b| b.checked_mul(16))
            else {
                break;
            };
            if off + 16 > data.len() {
                break;
            }
            let alpha_bits = u64::from_le_bytes(data[off..off + 8].try_into().unwrap());
            let mut pixels = decode_dxt_color_block(&data[off + 8..off + 16], false);
            for (i, px) in pixels.iter_mut().enumerate() {
                let a4 = ((alpha_bits >> (i * 4)) & 0x0F) as u8;
                px[3] = a4 * 17;
            }
            blit_4x4(&mut out, width, height, bx as u32, by as u32, &pixels);
        }
    }
    out
}

pub fn decode_dxt5(data: &[u8], width: u32, height: u32) -> Vec<u8> {
    let Some(rgba_len) = (width as usize)
        .checked_mul(height as usize)
        .and_then(|p| p.checked_mul(4))
    else {
        return Vec::new();
    };
    let mut out = vec![0u8; rgba_len];
    let bw = width.div_ceil(4) as usize;
    let bh = height.div_ceil(4) as usize;
    for by in 0..bh {
        for bx in 0..bw {
            let Some(off) = by
                .checked_mul(bw)
                .and_then(|r| r.checked_add(bx))
                .and_then(|b| b.checked_mul(16))
            else {
                break;
            };
            if off + 16 > data.len() {
                break;
            }
            let a0 = data[off];
            let a1 = data[off + 1];
            let mut lut = [0u8; 8];
            lut[0] = a0;
            lut[1] = a1;
            if a0 > a1 {
                for k in 1..=6 {
                    lut[k + 1] = (((7 - k) as u16 * a0 as u16 + k as u16 * a1 as u16) / 7) as u8;
                }
            } else {
                for k in 1..=4 {
                    lut[k + 1] = (((5 - k) as u16 * a0 as u16 + k as u16 * a1 as u16) / 5) as u8;
                }
                lut[6] = 0;
                lut[7] = 255;
            }
            let mut alpha_idx_bits: u64 = 0;
            for b in 0..6 {
                alpha_idx_bits |= (data[off + 2 + b] as u64) << (b * 8);
            }
            let mut pixels = decode_dxt_color_block(&data[off + 8..off + 16], false);
            for (i, px) in pixels.iter_mut().enumerate() {
                let code = ((alpha_idx_bits >> (i * 3)) & 0x7) as usize;
                px[3] = lut[code];
            }
            blit_4x4(&mut out, width, height, bx as u32, by as u32, &pixels);
        }
    }
    out
}

/// Packs the primary DFF geometry into a zero-JSON little-endian binary buffer (`HM3D`) for Tauri IPC:
/// - `[0..4]`: magic `b"HM3D"`
/// - `[4..8]`: `vertex_count: u32`
/// - `[8..12]`: `index_count: u32`
/// - `[12..16]`: flags (`bit 0 = has_colors`, `bit 1 = has_uvs`, `bit 2 = has_normals`, rest 0)
/// - `[16..32]`: `bounding_sphere: [f32; 4]`
/// - followed by `positions ([f32;3])`, `normals ([f32;3])`, `uvs ([f32;2])`, `colors ([u8;4])`, `indices (u32)`.
pub fn encode_mesh_binary(model: &DffModel) -> Vec<u8> {
    let Some(geom) = model.geometries.first() else {
        let mut empty = Vec::with_capacity(32);
        empty.extend_from_slice(b"HM3D");
        empty.extend_from_slice(&[0u8; 28]);
        return empty;
    };

    let vert_count = geom.positions.len();
    let indices: Vec<u32> = geom
        .submeshes
        .iter()
        .flat_map(|s| s.indices.iter().copied())
        .collect();
    let idx_count = indices.len();

    let flags: u32 = (u32::from(!geom.colors.is_empty()))
        | (u32::from(!geom.uvs.is_empty()) << 1)
        | (u32::from(!geom.normals.is_empty()) << 2);

    let total_bytes = 32 + vert_count * (12 + 12 + 8 + 4) + idx_count * 4;
    let mut buf = Vec::with_capacity(total_bytes);
    buf.extend_from_slice(b"HM3D");
    buf.extend_from_slice(&(vert_count as u32).to_le_bytes());
    buf.extend_from_slice(&(idx_count as u32).to_le_bytes());
    buf.extend_from_slice(&flags.to_le_bytes());
    for f in geom.bounding_sphere {
        buf.extend_from_slice(&f.to_le_bytes());
    }

    for p in &geom.positions {
        for c in p {
            buf.extend_from_slice(&c.to_le_bytes());
        }
    }
    for i in 0..vert_count {
        let n = geom.normals.get(i).copied().unwrap_or([0.0, 0.0, 1.0]);
        for c in n {
            buf.extend_from_slice(&c.to_le_bytes());
        }
    }
    for i in 0..vert_count {
        let uv = geom.uvs.get(i).copied().unwrap_or([0.0, 0.0]);
        buf.extend_from_slice(&uv[0].to_le_bytes());
        buf.extend_from_slice(&uv[1].to_le_bytes());
    }
    for i in 0..vert_count {
        let c = geom.colors.get(i).copied().unwrap_or([255, 255, 255, 255]);
        buf.extend_from_slice(&c);
    }
    for idx in indices {
        buf.extend_from_slice(&idx.to_le_bytes());
    }
    buf
}

/// Packs all geometries & per-material submesh groups of a DFF into `HM3M` binary format for
/// multi-material Three.js rendering (`BufferGeometry.addGroup` + per-slot TXD textures):
/// - `[0..4]`: magic `b"HM3M"`
/// - `[4..8]`: `vertex_count: u32`
/// - `[8..12]`: `index_count: u32`
/// - `[12..16]`: flags (`bit 0 = has_colors`, `bit 1 = has_uvs`, `bit 2 = has_normals`)
/// - `[16..32]`: `bounding_sphere: [f32; 4]`
/// - `[32..36]`: `group_count: u32`
/// - `[36..40]`: `material_count: u32`
/// - `positions`, `normals`, `uvs`, `colors`, `indices`,
/// - `groups`: `[start: u32, count: u32, material_index: u32]` * `group_count`
/// - `materials`: `[rgba: [u8;4], tex_name_len: u16, tex_name_bytes]` * `material_count`.
pub fn encode_multimaterial_mesh_binary(model: &DffModel) -> Vec<u8> {
    let posed = model.posed_geometries(None, 0.0, true);
    encode_multimaterial_mesh_binary_from_geoms(&posed)
}

/// Packs a slice of already-posed or transformed geometries into `HM3M` binary format.
pub fn encode_multimaterial_mesh_binary_from_geoms(geometries: &[DffGeometry]) -> Vec<u8> {
    if geometries.is_empty() {
        let mut empty = Vec::with_capacity(40);
        empty.extend_from_slice(b"HM3M");
        empty.extend_from_slice(&[0u8; 36]);
        return empty;
    }

    let mut positions: Vec<[f32; 3]> = Vec::new();
    let mut normals: Vec<[f32; 3]> = Vec::new();
    let mut uvs: Vec<[f32; 2]> = Vec::new();
    let mut colors: Vec<[u8; 4]> = Vec::new();
    let mut indices: Vec<u32> = Vec::new();
    let mut groups: Vec<[u32; 3]> = Vec::new();
    let mut materials: Vec<([u8; 4], String)> = Vec::new();

    let mut any_colors = false;
    let mut any_uvs = false;
    let mut any_normals = false;
    let bounding_sphere = geometries[0].bounding_sphere;

    for geom in geometries {
        let v_base = positions.len() as u32;
        let m_base = materials.len() as u32;
        any_colors |= !geom.colors.is_empty();
        any_uvs |= !geom.uvs.is_empty();
        any_normals |= !geom.normals.is_empty();

        for i in 0..geom.positions.len() {
            positions.push(geom.positions[i]);
            normals.push(geom.normals.get(i).copied().unwrap_or([0.0, 0.0, 1.0]));
            uvs.push(geom.uvs.get(i).copied().unwrap_or([0.0, 0.0]));
            colors.push(geom.colors.get(i).copied().unwrap_or([255, 255, 255, 255]));
        }

        if geom.materials.is_empty() {
            materials.push(([255, 255, 255, 255], String::new()));
        } else {
            for m in &geom.materials {
                materials.push((m.color, m.texture_name.clone().unwrap_or_default()));
            }
        }

        let mat_count_local = geom.materials.len().max(1) as u32;
        for sm in &geom.submeshes {
            if sm.indices.is_empty() {
                continue;
            }
            let start = indices.len() as u32;
            let mat_idx = m_base + (sm.material_index.min(mat_count_local - 1));
            for &[a, b, c] in sm.indices.as_chunks::<3>().0 {
                if (a as usize) < geom.positions.len()
                    && (b as usize) < geom.positions.len()
                    && (c as usize) < geom.positions.len()
                {
                    indices.push(v_base + a);
                    indices.push(v_base + b);
                    indices.push(v_base + c);
                }
            }
            let count = (indices.len() as u32) - start;
            if count > 0 {
                groups.push([start, count, mat_idx]);
            }
        }
    }

    let vert_count = positions.len();
    let idx_count = indices.len();
    let flags: u32 = (u32::from(any_colors))
        | (u32::from(any_uvs) << 1)
        | (u32::from(any_normals) << 2);

    let mut buf = Vec::with_capacity(
        40 + vert_count * 36 + idx_count * 4 + groups.len() * 12 + materials.len() * 24,
    );
    buf.extend_from_slice(b"HM3M");
    buf.extend_from_slice(&(vert_count as u32).to_le_bytes());
    buf.extend_from_slice(&(idx_count as u32).to_le_bytes());
    buf.extend_from_slice(&flags.to_le_bytes());
    for f in bounding_sphere {
        buf.extend_from_slice(&f.to_le_bytes());
    }
    buf.extend_from_slice(&(groups.len() as u32).to_le_bytes());
    buf.extend_from_slice(&(materials.len() as u32).to_le_bytes());

    for p in &positions {
        for c in p {
            buf.extend_from_slice(&c.to_le_bytes());
        }
    }
    for n in &normals {
        for c in n {
            buf.extend_from_slice(&c.to_le_bytes());
        }
    }
    for uv in &uvs {
        buf.extend_from_slice(&uv[0].to_le_bytes());
        buf.extend_from_slice(&uv[1].to_le_bytes());
    }
    for c in &colors {
        buf.extend_from_slice(c);
    }
    for idx in &indices {
        buf.extend_from_slice(&idx.to_le_bytes());
    }
    for g in &groups {
        buf.extend_from_slice(&g[0].to_le_bytes());
        buf.extend_from_slice(&g[1].to_le_bytes());
        buf.extend_from_slice(&g[2].to_le_bytes());
    }
    for (rgba, tex_name) in &materials {
        buf.extend_from_slice(rgba);
        let bytes = tex_name.as_bytes();
        let len = bytes.len().min(u16::MAX as usize) as u16;
        buf.extend_from_slice(&len.to_le_bytes());
        buf.extend_from_slice(&bytes[..len as usize]);
    }
    buf
}

impl DffModel {
    /// Returns true if any geometry in this clump carries a RenderWare `Skin` PLG.
    pub fn is_skinned(&self) -> bool {
        self.geometries.iter().any(|g| g.skin.is_some())
    }

    /// Computes ready-to-render model-space geometries:
    /// - For skinned clumps (`ped` / `actor`), evaluates the RenderWare `HAnim` bone hierarchy
    ///   against `anim` at `time_sec` (or the bind pose when `anim` is `None`) and applies smooth
    ///   4-bone linear blend skinning.
    /// - For multi-atomic rigid clumps (such as vehicles), applies each non-damage/non-VLO
    ///   atomic's accumulated frame hierarchy transform so wheels, doors, and bumpers sit in place.
    /// - For single-geometry static objects, returns the geometries directly.
    pub fn posed_geometries(
        &self,
        anim: Option<&IfpAnimation>,
        time_sec: f32,
        looped: bool,
    ) -> Vec<DffGeometry> {
        if self.geometries.is_empty() {
            return Vec::new();
        }

        // Skinned ped/character path (always evaluate frame hierarchy so bind pose stands upright in Z-up!)
        if self.is_skinned() {
            let anim_state = anim.map(|a| (a, time_sec, looped));
            let world_mats = self.compute_frame_world_matrices(anim_state);
            // Build bone_index -> frame_index lookup via HAnim bone table & frame node IDs
            let mut node_id_to_frame: std::collections::HashMap<i32, usize> =
                std::collections::HashMap::new();
            for (fi, f) in self.frames.iter().enumerate() {
                if let Some(nid) = f.hanim_node_id {
                    node_id_to_frame.entry(nid).or_insert(fi);
                }
            }

            let mut out = Vec::with_capacity(self.geometries.len());
            for geom in &self.geometries {
                let Some(skin) = &geom.skin else {
                    out.push(geom.clone());
                    continue;
                };
                let n_bones = skin.inv_bind_matrices.len();
                let mut skin_mats = vec![mat4_identity(); n_bones];
                for (bone_idx, slot) in skin_mats.iter_mut().enumerate().take(n_bones) {
                    let frame_idx = self
                        .hanim_bones
                        .iter()
                        .find(|b| b.node_index as usize == bone_idx)
                        .and_then(|b| node_id_to_frame.get(&b.node_id).copied())
                        .or_else(|| {
                            self.hanim_bones
                                .get(bone_idx)
                                .and_then(|b| node_id_to_frame.get(&b.node_id).copied())
                        })
                        .or_else(|| {
                            // Fallback: frame 1 + bone_idx (standard GTA SA ped layout)
                            let candidate = bone_idx + 1;
                            (candidate < world_mats.len()).then_some(candidate)
                        });
                    if let Some(fi) = frame_idx
                        && let Some(wm) = world_mats.get(fi)
                    {
                        *slot = mat4_mul(skin.inv_bind_matrices[bone_idx], *wm);
                    }
                }

                let mut posed = geom.clone();
                let v_count = geom.positions.len();
                posed.positions = Vec::with_capacity(v_count);
                let has_normals = geom.normals.len() == v_count;
                if has_normals {
                    posed.normals = Vec::with_capacity(v_count);
                }

                for vi in 0..v_count {
                    let p = geom.positions[vi];
                    let bi = skin.bone_indices.get(vi).copied().unwrap_or([0; 4]);
                    let bw = skin.bone_weights.get(vi).copied().unwrap_or([1.0, 0.0, 0.0, 0.0]);

                    let mut acc = [0.0f32; 3];
                    let mut n_acc = [0.0f32; 3];
                    let mut w_sum = 0.0f32;
                    for k in 0..4 {
                        let w = bw[k];
                        if w <= 1e-6 {
                            continue;
                        }
                        let idx = bi[k] as usize;
                        let Some(m) = skin_mats.get(idx) else {
                            continue;
                        };
                        let tp = mat4_transform_point(*m, p);
                        acc[0] += tp[0] * w;
                        acc[1] += tp[1] * w;
                        acc[2] += tp[2] * w;
                        if has_normals {
                            let tn = mat4_transform_dir(*m, geom.normals[vi]);
                            n_acc[0] += tn[0] * w;
                            n_acc[1] += tn[1] * w;
                            n_acc[2] += tn[2] * w;
                        }
                        w_sum += w;
                    }
                    if w_sum > 1e-5 {
                        posed.positions.push([acc[0] / w_sum, acc[1] / w_sum, acc[2] / w_sum]);
                        if has_normals {
                            let len = (n_acc[0] * n_acc[0] + n_acc[1] * n_acc[1] + n_acc[2] * n_acc[2])
                                .sqrt()
                                .max(1e-6);
                            posed.normals.push([n_acc[0] / len, n_acc[1] / len, n_acc[2] / len]);
                        }
                    } else {
                        posed.positions.push(p);
                        if has_normals {
                            posed.normals.push(geom.normals[vi]);
                        }
                    }
                }
                out.push(posed);
            }
            return out;
        }

        // Rigid multi-atomic clump path (vehicles, compound objects)
        if !self.atomics.is_empty() && !self.frames.is_empty() && self.geometries.len() > 1 {
            let world_mats = self.compute_frame_world_matrices(None);
            let mut out = Vec::new();
            let mut wheel_geom: Option<DffGeometry> = None;
            let mut wheel_src_frame: Option<usize> = None;
            for atomic in &self.atomics {
                let gi = atomic.geometry_index as usize;
                let fi = atomic.frame_index as usize;
                let Some(geom) = self.geometries.get(gi) else {
                    continue;
                };
                if let Some(frame) = self.frames.get(fi) {
                    let lower = frame.name.to_ascii_lowercase();
                    if lower.ends_with("_dam")
                        || lower.ends_with("_vlo")
                        || lower.contains("chassis_vlo")
                        || lower.ends_with("_lo")
                    {
                        continue;
                    }
                    if lower == "wheel" || lower.starts_with("wheel_") {
                        wheel_geom = Some(geom.clone());
                        wheel_src_frame = Some(fi);
                    }
                }
                let mat = world_mats.get(fi).copied().unwrap_or_else(mat4_identity);
                out.push(transform_geometry(geom, mat, false));
            }
            // GTA SA vehicle clumps store one wheel mesh under wheel_rf_dummy and instance it on
            // the remaining wheel_*_dummy frames at runtime.
            if let Some(ref wg) = wheel_geom {
                let src_parent = wheel_src_frame.and_then(|fi| self.frames.get(fi).map(|f| f.parent));
                for (fi, frame) in self.frames.iter().enumerate() {
                    if Some(fi) == wheel_src_frame || src_parent == Some(fi as i32) {
                        continue;
                    }
                    let lower = frame.name.to_ascii_lowercase();
                    if lower.starts_with("wheel_") && lower.ends_with("_dummy") {
                        let mat = world_mats.get(fi).copied().unwrap_or_else(mat4_identity);
                        let mirror_x = lower.contains("_l");
                        out.push(transform_geometry(wg, mat, mirror_x));
                    }
                }
            }
            if !out.is_empty() {
                return out;
            }
        }

        self.geometries.clone()
    }

    fn compute_frame_world_matrices(
        &self,
        anim_state: Option<(&IfpAnimation, f32, bool)>,
    ) -> Vec<[[f32; 4]; 4]> {
        let n = self.frames.len();
        let is_skinned = self.is_skinned();
        let root_bone_id = self.hanim_bones.first().map(|b| b.node_id);
        let mut locals = Vec::with_capacity(n);
        for f in &self.frames {
            // For GTA SA skinned peds, the HAnim root bone (`bone_id == 0`) defines the
            // upright Z-up character root space at identity in bind pose (the DFF frame's raw
            // 3ds Max export matrix is bypassed by RpHAnimHierarchy).
            let is_hanim_root = is_skinned
                && root_bone_id.is_some()
                && f.hanim_node_id == root_bone_id;
            let mut m = if is_hanim_root {
                mat4_from_rw_frame(
                    [[1.0, 0.0, 0.0], [0.0, 1.0, 0.0], [0.0, 0.0, 1.0]],
                    f.position,
                )
            } else {
                mat4_from_rw_frame(f.rotation, f.position)
            };
            if let Some((anim, time_sec, looped)) = anim_state
                && let Some(pose) =
                    anim.sample_bone_pose(f.hanim_node_id, &f.name, time_sec, looped)
            {
                let rot = quat_to_rw_mat3(pose.rotation);
                let pos = match pose.translation {
                    Some(t) => [
                        f.position[0] + t[0],
                        f.position[1] + t[1],
                        f.position[2] + t[2],
                    ],
                    None => f.position,
                };
                m = mat4_from_rw_frame(rot, pos);
            }
            locals.push(m);
        }

        let mut worlds = vec![None::<[[f32; 4]; 4]>; n];
        for i in 0..n {
            resolve_frame_world(i, &self.frames, &locals, &mut worlds, 0);
        }
        worlds
            .into_iter()
            .map(|w| w.unwrap_or_else(mat4_identity))
            .collect()
    }
}

fn resolve_frame_world(
    idx: usize,
    frames: &[DffFrame],
    locals: &[[[f32; 4]; 4]],
    cache: &mut [Option<[[f32; 4]; 4]>],
    depth: usize,
) -> [[f32; 4]; 4] {
    if let Some(m) = cache[idx] {
        return m;
    }
    if depth > 64 {
        return locals[idx];
    }
    let parent = frames[idx].parent;
    let world = if parent >= 0 && (parent as usize) < frames.len() && (parent as usize) != idx {
        let pm = resolve_frame_world(parent as usize, frames, locals, cache, depth + 1);
        mat4_mul(locals[idx], pm)
    } else {
        locals[idx]
    };
    cache[idx] = Some(world);
    world
}

fn transform_geometry(geom: &DffGeometry, mat: [[f32; 4]; 4], mirror_x: bool) -> DffGeometry {
    let mut g = geom.clone();
    for p in &mut g.positions {
        let lp = if mirror_x { [-p[0], p[1], p[2]] } else { *p };
        *p = mat4_transform_point(mat, lp);
    }
    for n in &mut g.normals {
        let ln = if mirror_x { [-n[0], n[1], n[2]] } else { *n };
        let tn = mat4_transform_dir(mat, ln);
        let len = (tn[0] * tn[0] + tn[1] * tn[1] + tn[2] * tn[2]).sqrt().max(1e-6);
        *n = [tn[0] / len, tn[1] / len, tn[2] / len];
    }
    if mirror_x {
        // Flipping X reverses handedness; swap triangle indices (1, 2) to preserve outward winding.
        for sm in &mut g.submeshes {
            for tri in sm.indices.as_chunks_mut::<3>().0 {
                tri.swap(1, 2);
            }
        }
    }
    g
}

fn mat4_identity() -> [[f32; 4]; 4] {
    [
        [1.0, 0.0, 0.0, 0.0],
        [0.0, 1.0, 0.0, 0.0],
        [0.0, 0.0, 1.0, 0.0],
        [0.0, 0.0, 0.0, 1.0],
    ]
}

fn mat4_from_rw_frame(r: [[f32; 3]; 3], p: [f32; 3]) -> [[f32; 4]; 4] {
    [
        [r[0][0], r[0][1], r[0][2], 0.0],
        [r[1][0], r[1][1], r[1][2], 0.0],
        [r[2][0], r[2][1], r[2][2], 0.0],
        [p[0], p[1], p[2], 1.0],
    ]
}

/// Row-vector matrix multiplication: `(v * A) * B == v * mat4_mul(A, B)`.
fn mat4_mul(a: [[f32; 4]; 4], b: [[f32; 4]; 4]) -> [[f32; 4]; 4] {
    let mut out = [[0.0f32; 4]; 4];
    for r in 0..4 {
        for c in 0..4 {
            out[r][c] = a[r][0] * b[0][c]
                + a[r][1] * b[1][c]
                + a[r][2] * b[2][c]
                + a[r][3] * b[3][c];
        }
    }
    out
}

fn mat4_transform_point(m: [[f32; 4]; 4], p: [f32; 3]) -> [f32; 3] {
    [
        p[0] * m[0][0] + p[1] * m[1][0] + p[2] * m[2][0] + m[3][0],
        p[0] * m[0][1] + p[1] * m[1][1] + p[2] * m[2][1] + m[3][1],
        p[0] * m[0][2] + p[1] * m[1][2] + p[2] * m[2][2] + m[3][2],
    ]
}

fn mat4_transform_dir(m: [[f32; 4]; 4], d: [f32; 3]) -> [f32; 3] {
    [
        d[0] * m[0][0] + d[1] * m[1][0] + d[2] * m[2][0],
        d[0] * m[0][1] + d[1] * m[1][1] + d[2] * m[2][1],
        d[0] * m[0][2] + d[1] * m[1][2] + d[2] * m[2][2],
    ]
}

/// Converts a unit quaternion `[x, y, z, w]` into RenderWare row-major basis rows `[right, up, at]`.
fn quat_to_rw_mat3(q: [f32; 4]) -> [[f32; 3]; 3] {
    let [x, y, z, w] = q;
    let xx = x * x;
    let yy = y * y;
    let zz = z * z;
    let xy = x * y;
    let xz = x * z;
    let yz = y * z;
    let wx = w * x;
    let wy = w * y;
    let wz = w * z;
    // Row-vector convention: row0 = R * (1,0,0), row1 = R * (0,1,0), row2 = R * (0,0,1)
    [
        [1.0 - 2.0 * (yy + zz), 2.0 * (xy + wz), 2.0 * (xz - wy)],
        [2.0 * (xy - wz), 1.0 - 2.0 * (xx + zz), 2.0 * (yz + wx)],
        [2.0 * (xz + wy), 2.0 * (yz - wx), 1.0 - 2.0 * (xx + yy)],
    ]
}
