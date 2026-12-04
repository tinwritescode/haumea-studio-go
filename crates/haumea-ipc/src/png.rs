use std::fs;
use std::path::Path;

/// Writes an uncompressed valid RGBA8 PNG file (zero external compression crates) so headless
/// captures and asset previews produce real readable PNGs for PIL and MCP Image responses.
pub fn write_rgba_png(path: &Path, width: u32, height: u32, rgba: &[u8]) -> std::io::Result<()> {
    if let Some(parent) = path.parent()
        && !parent.as_os_str().is_empty()
    {
        fs::create_dir_all(parent)?;
    }

    let stride = (width as usize) * 4;
    let mut scanlines = Vec::with_capacity((stride + 1) * (height as usize));
    for y in 0..(height as usize) {
        scanlines.push(0u8); // filter type 0 (None)
        let row_start = y * stride;
        let copied = if row_start < rgba.len() {
            let row_end = (row_start + stride).min(rgba.len());
            scanlines.extend_from_slice(&rgba[row_start..row_end]);
            row_end - row_start
        } else {
            0
        };
        if copied < stride {
            scanlines.resize(scanlines.len() + (stride - copied), 0);
        }
    }

    let zlib_stream = zlib_store(&scanlines);

    let mut png = Vec::with_capacity(64 + zlib_stream.len());
    png.extend_from_slice(b"\x89PNG\r\n\x1a\n");

    let mut ihdr = Vec::with_capacity(13);
    ihdr.extend_from_slice(&width.to_be_bytes());
    ihdr.extend_from_slice(&height.to_be_bytes());
    ihdr.extend_from_slice(&[8, 6, 0, 0, 0]); // 8-bit RGBA
    write_chunk(&mut png, b"IHDR", &ihdr);
    write_chunk(&mut png, b"IDAT", &zlib_stream);
    write_chunk(&mut png, b"IEND", &[]);

    fs::write(path, png)
}

/// Renders a crisp 2D projected viewport preview (dark grid + placed objects + camera marker).
pub fn render_scene_preview_rgba(
    width: u32,
    height: u32,
    points: &[(f64, f64, [u8; 4])],
    center: (f64, f64),
    span: f64,
) -> Vec<u8> {
    let mut buf = vec![0u8; (width * height * 4) as usize];
    for y in 0..height {
        for x in 0..width {
            let idx = ((y * width + x) * 4) as usize;
            let grid = x % 32 == 0 || y % 32 == 0;
            buf[idx] = if grid { 28 } else { 18 };
            buf[idx + 1] = if grid { 36 } else { 23 };
            buf[idx + 2] = if grid { 48 } else { 32 };
            buf[idx + 3] = 255;
        }
    }

    let half_span = span.max(10.0) * 0.5;
    for &(px, py, color) in points {
        let nx = ((px - center.0) / half_span + 1.0) * 0.5;
        let ny = (1.0 - (py - center.1) / half_span) * 0.5;
        let sx = (nx * width as f64) as i32;
        let sy = (ny * height as f64) as i32;
        for dy in -3..=3 {
            for dx in -3..=3 {
                let x = sx + dx;
                let y = sy + dy;
                if x >= 0 && y >= 0 && (x as u32) < width && (y as u32) < height {
                    let idx = ((y as u32 * width + x as u32) * 4) as usize;
                    buf[idx..idx + 4].copy_from_slice(&color);
                }
            }
        }
    }
    buf
}

/// One shaded 3D world-space triangle for the software perspective capture renderer.
#[derive(Debug, Clone, Copy)]
pub struct RenderTriangle {
    pub v0: [f64; 3],
    pub v1: [f64; 3],
    pub v2: [f64; 3],
    pub color: [u8; 3],
}

/// Appends the 12 triangles of an axis-aligned box transformed by `transform_point`.
pub fn push_box_triangles<F>(
    out: &mut Vec<RenderTriangle>,
    min: [f64; 3],
    max: [f64; 3],
    color: [u8; 3],
    transform_point: F,
) where
    F: Fn([f64; 3]) -> [f64; 3],
{
    let c = [
        transform_point([min[0], min[1], min[2]]),
        transform_point([max[0], min[1], min[2]]),
        transform_point([max[0], max[1], min[2]]),
        transform_point([min[0], max[1], min[2]]),
        transform_point([min[0], min[1], max[2]]),
        transform_point([max[0], min[1], max[2]]),
        transform_point([max[0], max[1], max[2]]),
        transform_point([min[0], max[1], max[2]]),
    ];
    let faces = [
        (0, 2, 1), (0, 3, 2), // bottom
        (4, 5, 6), (4, 6, 7), // top
        (0, 1, 5), (0, 5, 4), // south
        (2, 3, 7), (2, 7, 6), // north
        (1, 2, 6), (1, 6, 5), // east
        (3, 0, 4), (3, 4, 7), // west
    ];
    for (a, b, d) in faces {
        out.push(RenderTriangle {
            v0: c[a],
            v1: c[b],
            v2: c[d],
            color,
        });
    }
}

/// Renders a Z-buffered 3D perspective shaded view of `tris` from the live camera pose.
#[allow(clippy::too_many_arguments)]
pub fn render_3d_perspective_rgba(
    width: u32,
    height: u32,
    cam_pos: [f64; 3],
    cam_target: [f64; 3],
    cam_up: [f64; 3],
    fov_deg: f64,
    tris: &[RenderTriangle],
) -> Vec<u8> {
    if width == 0 || height == 0 {
        return Vec::new();
    }
    let w = width as usize;
    let h = height as usize;
    let mut buf = vec![0u8; w * h * 4];
    let mut zbuf = vec![f32::INFINITY; w * h];

    // Sky-to-ground ambient gradient
    for y in 0..h {
        let t = y as f64 / h.max(1) as f64;
        let (r, g, b) = if t < 0.55 {
            let k = t / 0.55;
            (
                (108.0 + k * 76.0) as u8,
                (152.0 + k * 56.0) as u8,
                (212.0 + k * 24.0) as u8,
            )
        } else {
            let k = (t - 0.55) / 0.45;
            (
                (70.0 - k * 24.0) as u8,
                (76.0 - k * 24.0) as u8,
                (86.0 - k * 24.0) as u8,
            )
        };
        for x in 0..w {
            let idx = (y * w + x) * 4;
            buf[idx] = r;
            buf[idx + 1] = g;
            buf[idx + 2] = b;
            buf[idx + 3] = 255;
        }
    }

    let fwd = norm3([
        cam_target[0] - cam_pos[0],
        cam_target[1] - cam_pos[1],
        cam_target[2] - cam_pos[2],
    ]);
    let mut right = cross3(fwd, cam_up);
    if len3(right) < 1e-6 {
        right = cross3(fwd, [0.0, 1.0, 0.0]);
    }
    right = norm3(right);
    let up = norm3(cross3(right, fwd));

    let aspect = (width as f64) / (height.max(1) as f64);
    let half_tan_y = (fov_deg.clamp(20.0, 130.0).to_radians() * 0.5).tan();
    let half_tan_x = half_tan_y * aspect;
    let sun = norm3([0.42, -0.36, 0.83]);

    let to_cam = |p: [f64; 3]| -> [f64; 3] {
        let d = [p[0] - cam_pos[0], p[1] - cam_pos[1], p[2] - cam_pos[2]];
        [dot3(d, right), dot3(d, up), dot3(d, fwd)]
    };

    let project = |c: [f64; 3]| -> [f64; 3] {
        let sx = ((c[0] / (c[2] * half_tan_x)) * 0.5 + 0.5) * (width as f64);
        let sy = (0.5 - (c[1] / (c[2] * half_tan_y)) * 0.5) * (height as f64);
        [sx, sy, c[2]]
    };

    let near = 0.35;
    for tri in tris {
        let c0 = to_cam(tri.v0);
        let c1 = to_cam(tri.v1);
        let c2 = to_cam(tri.v2);
        if c0[2] <= near || c1[2] <= near || c2[2] <= near {
            continue;
        }
        let p0 = project(c0);
        let p1 = project(c1);
        let p2 = project(c2);

        let min_x = p0[0].min(p1[0]).min(p2[0]).floor().max(0.0) as i32;
        let max_x = p0[0].max(p1[0]).max(p2[0]).ceil().min((w - 1) as f64) as i32;
        let min_y = p0[1].min(p1[1]).min(p2[1]).floor().max(0.0) as i32;
        let max_y = p0[1].max(p1[1]).max(p2[1]).ceil().min((h - 1) as f64) as i32;
        if min_x > max_x || min_y > max_y {
            continue;
        }

        let area = edge_fn(p0, p1, p2[0], p2[1]);
        if area.abs() < 1e-4 {
            continue;
        }
        let inv_area = 1.0 / area;

        // Flat Lambertian lighting + mild sky fill
        let e1 = [
            tri.v1[0] - tri.v0[0],
            tri.v1[1] - tri.v0[1],
            tri.v1[2] - tri.v0[2],
        ];
        let e2 = [
            tri.v2[0] - tri.v0[0],
            tri.v2[1] - tri.v0[1],
            tri.v2[2] - tri.v0[2],
        ];
        let normal = norm3(cross3(e1, e2));
        let ndl = dot3(normal, sun).abs();
        let shade = 0.42 + 0.58 * ndl;
        let base_r = (tri.color[0] as f64 * shade).clamp(0.0, 255.0);
        let base_g = (tri.color[1] as f64 * shade).clamp(0.0, 255.0);
        let base_b = (tri.color[2] as f64 * shade).clamp(0.0, 255.0);

        for py in min_y..=max_y {
            let fy = py as f64 + 0.5;
            for px in min_x..=max_x {
                let fx = px as f64 + 0.5;
                let w0 = edge_fn(p1, p2, fx, fy) * inv_area;
                let w1 = edge_fn(p2, p0, fx, fy) * inv_area;
                let w2 = 1.0 - w0 - w1;
                if w0 < 0.0 || w1 < 0.0 || w2 < 0.0 {
                    continue;
                }
                let depth = (w0 * p0[2] + w1 * p1[2] + w2 * p2[2]) as f32;
                let pidx = (py as usize) * w + (px as usize);
                if depth < zbuf[pidx] {
                    zbuf[pidx] = depth;
                    let fog = ((depth as f64 - 45.0) / 160.0).clamp(0.0, 0.55);
                    let r = (base_r * (1.0 - fog) + 172.0 * fog) as u8;
                    let g = (base_g * (1.0 - fog) + 190.0 * fog) as u8;
                    let b = (base_b * (1.0 - fog) + 212.0 * fog) as u8;
                    let oidx = pidx * 4;
                    buf[oidx] = r;
                    buf[oidx + 1] = g;
                    buf[oidx + 2] = b;
                    buf[oidx + 3] = 255;
                }
            }
        }
    }

    buf
}

fn edge_fn(a: [f64; 3], b: [f64; 3], px: f64, py: f64) -> f64 {
    (px - a[0]) * (b[1] - a[1]) - (py - a[1]) * (b[0] - a[0])
}

fn dot3(a: [f64; 3], b: [f64; 3]) -> f64 {
    a[0] * b[0] + a[1] * b[1] + a[2] * b[2]
}

fn cross3(a: [f64; 3], b: [f64; 3]) -> [f64; 3] {
    [
        a[1] * b[2] - a[2] * b[1],
        a[2] * b[0] - a[0] * b[2],
        a[0] * b[1] - a[1] * b[0],
    ]
}

fn len3(v: [f64; 3]) -> f64 {
    dot3(v, v).sqrt()
}

fn norm3(v: [f64; 3]) -> [f64; 3] {
    let l = len3(v);
    if l < 1e-9 {
        [0.0, 1.0, 0.0]
    } else {
        [v[0] / l, v[1] / l, v[2] / l]
    }
}

fn zlib_store(data: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(data.len() + (data.len() / 65535 + 1) * 5 + 6);
    out.push(0x78); // CMF
    out.push(0x01); // FLG (no dict, fastest, 0x7801 % 31 == 0)

    let mut offset = 0usize;
    loop {
        let remaining = data.len() - offset;
        let chunk_len = remaining.min(65535);
        let is_final = offset + chunk_len >= data.len();
        out.push(u8::from(is_final));
        let len_u16 = chunk_len as u16;
        out.extend_from_slice(&len_u16.to_le_bytes());
        out.extend_from_slice(&(!len_u16).to_le_bytes());
        out.extend_from_slice(&data[offset..offset + chunk_len]);
        offset += chunk_len;
        if is_final {
            break;
        }
    }

    let adler = adler32(data);
    out.extend_from_slice(&adler.to_be_bytes());
    out
}

fn adler32(data: &[u8]) -> u32 {
    const MOD: u32 = 65521;
    let mut a: u32 = 1;
    let mut b: u32 = 0;
    for &byte in data {
        a = (a + byte as u32) % MOD;
        b = (b + a) % MOD;
    }
    (b << 16) | a
}

fn write_chunk(dst: &mut Vec<u8>, tag: &[u8; 4], data: &[u8]) {
    dst.extend_from_slice(&(data.len() as u32).to_be_bytes());
    dst.extend_from_slice(tag);
    dst.extend_from_slice(data);
    let mut crc = 0xFFFF_FFFFu32;
    for &byte in tag.iter().chain(data.iter()) {
        crc ^= byte as u32;
        for _ in 0..8 {
            crc = if (crc & 1) != 0 {
                (crc >> 1) ^ 0xEDB8_8320
            } else {
                crc >> 1
            };
        }
    }
    dst.extend_from_slice(&(!crc).to_be_bytes());
}
