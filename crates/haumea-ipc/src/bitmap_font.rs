/// Pure-Rust crisp bitmap text rasterizer for SA-MP `SetDynamicObjectMaterialText` and
/// 3D Text Labels (`{RRGGBB}` inline color tags, `\n` newlines, left/center/right alignment).
pub struct RasterizedText {
    pub width: u32,
    pub height: u32,
    pub rgba: Vec<u8>,
}

#[derive(Clone, Copy)]
struct StyledChar {
    ch: char,
    color: [u8; 4],
}

/// Folds common Vietnamese/Latin diacritics to readable ASCII glyphs for the 5×7 bitmap font.
fn fold_char(ch: char) -> char {
    match ch {
        'à' | 'á' | 'ả' | 'ã' | 'ạ' | 'ă' | 'ằ' | 'ắ' | 'ẳ' | 'ẵ' | 'ặ' | 'â' | 'ầ' | 'ấ' | 'ẩ'
        | 'ẫ' | 'ậ' => 'a',
        'À' | 'Á' | 'Ả' | 'Ã' | 'Ạ' | 'Ă' | 'Ằ' | 'Ắ' | 'Ẳ' | 'Ẵ' | 'Ặ' | 'Â' | 'Ầ' | 'Ấ' | 'Ẩ'
        | 'Ẫ' | 'Ậ' => 'A',
        'đ' => 'd',
        'Đ' => 'D',
        'è' | 'é' | 'ẻ' | 'ẽ' | 'ẹ' | 'ê' | 'ề' | 'ế' | 'ể' | 'ễ' | 'ệ' => 'e',
        'È' | 'É' | 'Ẻ' | 'Ẽ' | 'Ẹ' | 'Ê' | 'Ề' | 'Ế' | 'Ể' | 'Ễ' | 'Ệ' => 'E',
        'ì' | 'í' | 'ỉ' | 'ĩ' | 'ị' => 'i',
        'Ì' | 'Í' | 'Ỉ' | 'Ĩ' | 'Ị' => 'I',
        'ò' | 'ó' | 'ỏ' | 'õ' | 'ọ' | 'ô' | 'ồ' | 'ố' | 'ổ' | 'ỗ' | 'ộ' | 'ơ' | 'ờ' | 'ớ' | 'ở'
        | 'ỡ' | 'ợ' => 'o',
        'Ò' | 'Ó' | 'Ỏ' | 'Õ' | 'Ọ' | 'Ô' | 'Ồ' | 'Ố' | 'Ổ' | 'Ỗ' | 'Ộ' | 'Ơ' | 'Ờ' | 'Ớ' | 'Ở'
        | 'Ỡ' | 'Ợ' => 'O',
        'ù' | 'ú' | 'ủ' | 'ũ' | 'ụ' | 'ư' | 'ừ' | 'ứ' | 'ử' | 'ữ' | 'ự' => 'u',
        'Ù' | 'Ú' | 'Ủ' | 'Ũ' | 'Ụ' | 'Ư' | 'Ừ' | 'Ứ' | 'Ử' | 'Ữ' | 'Ự' => 'U',
        'ỳ' | 'ý' | 'ỷ' | 'ỹ' | 'ỵ' => 'y',
        'Ỳ' | 'Ý' | 'Ỷ' | 'Ỹ' | 'Ỵ' => 'Y',
        other => other,
    }
}

fn parse_samp_colored_lines(text: &str, default_rgba: [u8; 4]) -> Vec<Vec<StyledChar>> {
    let mut lines = Vec::new();
    let mut current = Vec::new();
    let mut cur_color = default_rgba;
    let chars: Vec<char> = text.chars().collect();
    let mut i = 0;

    while i < chars.len() {
        if chars[i] == '\r' {
            i += 1;
            continue;
        }
        if chars[i] == '\\' && i + 1 < chars.len() && chars[i + 1] == 'n' {
            lines.push(std::mem::take(&mut current));
            i += 2;
            continue;
        }
        if chars[i] == '\n' {
            lines.push(std::mem::take(&mut current));
            i += 1;
            continue;
        }
        if chars[i] == '{'
            && i + 7 < chars.len()
            && chars[i + 7] == '}'
            && chars[i + 1..i + 7].iter().all(|c| c.is_ascii_hexdigit())
        {
            let hex: String = chars[i + 1..i + 7].iter().collect();
            if let Ok(rgb) = u32::from_str_radix(&hex, 16) {
                cur_color = [
                    ((rgb >> 16) & 0xFF) as u8,
                    ((rgb >> 8) & 0xFF) as u8,
                    (rgb & 0xFF) as u8,
                    255,
                ];
                i += 8;
                continue;
            }
        }
        current.push(StyledChar {
            ch: fold_char(chars[i]),
            color: cur_color,
        });
        i += 1;
    }
    lines.push(current);
    lines
}

pub fn argb_to_rgba(argb: u32) -> [u8; 4] {
    [
        ((argb >> 16) & 0xFF) as u8,
        ((argb >> 8) & 0xFF) as u8,
        (argb & 0xFF) as u8,
        ((argb >> 24) & 0xFF) as u8,
    ]
}

/// Rasterizes SA-MP text (with `{RRGGBB}` tags and `\n`) into an RGBA8 texture.
#[allow(clippy::too_many_arguments)]
pub fn render_text_rgba(
    text: &str,
    width: u32,
    height: u32,
    font_color_argb: u32,
    back_color_argb: u32,
    alignment: u8,
    bold: bool,
    shadow: bool,
) -> RasterizedText {
    let w = width.max(16) as usize;
    let h = height.max(16) as usize;
    let bg = argb_to_rgba(back_color_argb);
    let fg = if font_color_argb == 0 {
        [255, 255, 255, 255]
    } else {
        let mut c = argb_to_rgba(font_color_argb);
        if c[3] == 0 {
            c[3] = 255;
        }
        c
    };

    let mut buf = vec![0u8; w * h * 4];
    for px in buf.as_chunks_mut::<4>().0 {
        *px = bg;
    }

    let lines = parse_samp_colored_lines(text, fg);
    let max_cols = lines.iter().map(Vec::len).max().unwrap_or(1).max(1);
    let line_count = lines.len().max(1);

    let pad_x = (w / 18).max(4);
    let pad_y = (h / 14).max(4);
    let avail_w = w.saturating_sub(pad_x * 2).max(8);
    let avail_h = h.saturating_sub(pad_y * 2).max(8);

    let scale_x = (avail_w / (max_cols * 6)).max(1);
    let scale_y = (avail_h / (line_count * 9)).max(1);
    let scale = scale_x.min(scale_y).clamp(1, 6);

    let char_w = 6 * scale;
    let line_h = 9 * scale;
    let total_h = line_count * line_h;
    let start_y = (h.saturating_sub(total_h)) / 2;

    for (li, line) in lines.iter().enumerate() {
        let line_w = line.len() * char_w;
        let start_x = match alignment {
            0 => pad_x,
            2 => w.saturating_sub(pad_x + line_w),
            _ => (w.saturating_sub(line_w)) / 2,
        };
        let y0 = start_y + li * line_h;
        for (ci, sc) in line.iter().enumerate() {
            let x0 = start_x + ci * char_w;
            if shadow {
                draw_glyph(&mut buf, w, h, x0 + 1, y0 + 1, sc.ch, scale, bold, [0, 0, 0, 220]);
            }
            draw_glyph(&mut buf, w, h, x0, y0, sc.ch, scale, bold, sc.color);
        }
    }

    RasterizedText {
        width: w as u32,
        height: h as u32,
        rgba: buf,
    }
}

#[allow(clippy::too_many_arguments)]
fn draw_glyph(
    buf: &mut [u8],
    w: usize,
    h: usize,
    x0: usize,
    y0: usize,
    ch: char,
    scale: usize,
    bold: bool,
    color: [u8; 4],
) {
    let rows = glyph_5x7(ch);
    for (ry, &bits) in rows.iter().enumerate() {
        for rx in 0..5 {
            if (bits & (1 << (4 - rx))) == 0 {
                continue;
            }
            let extra_w = if bold { 1 } else { 0 };
            for sy in 0..scale {
                for sx in 0..(scale + extra_w) {
                    let px = x0 + rx * scale + sx;
                    let py = y0 + ry * scale + sy;
                    if px < w && py < h {
                        let idx = (py * w + px) * 4;
                        buf[idx..idx + 4].copy_from_slice(&color);
                    }
                }
            }
        }
    }
}

fn glyph_5x7(ch: char) -> [u8; 7] {
    match ch.to_ascii_uppercase() {
        'A' => [0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11],
        'B' => [0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E],
        'C' => [0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E],
        'D' => [0x1C, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1C],
        'E' => [0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F],
        'F' => [0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10],
        'G' => [0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F],
        'H' => [0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11],
        'I' => [0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E],
        'J' => [0x07, 0x02, 0x02, 0x02, 0x02, 0x12, 0x0C],
        'K' => [0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11],
        'L' => [0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F],
        'M' => [0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11],
        'N' => [0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11],
        'O' => [0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E],
        'P' => [0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10],
        'Q' => [0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D],
        'R' => [0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11],
        'S' => [0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E],
        'T' => [0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04],
        'U' => [0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E],
        'V' => [0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04],
        'W' => [0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11],
        'X' => [0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11],
        'Y' => [0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04],
        'Z' => [0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F],
        '0' => [0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E],
        '1' => [0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E],
        '2' => [0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F],
        '3' => [0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E],
        '4' => [0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02],
        '5' => [0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E],
        '6' => [0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E],
        '7' => [0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08],
        '8' => [0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E],
        '9' => [0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C],
        '!' => [0x04, 0x04, 0x04, 0x04, 0x04, 0x00, 0x04],
        '?' => [0x0E, 0x11, 0x01, 0x02, 0x04, 0x00, 0x04],
        '.' => [0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C],
        ',' => [0x00, 0x00, 0x00, 0x00, 0x04, 0x04, 0x08],
        ':' => [0x00, 0x0C, 0x0C, 0x00, 0x0C, 0x0C, 0x00],
        '-' => [0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00],
        '_' => [0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x1F],
        '+' => [0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00],
        '/' => [0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10],
        '[' => [0x0E, 0x08, 0x08, 0x08, 0x08, 0x08, 0x0E],
        ']' => [0x0E, 0x02, 0x02, 0x02, 0x02, 0x02, 0x0E],
        '(' => [0x02, 0x04, 0x08, 0x08, 0x08, 0x04, 0x02],
        ')' => [0x08, 0x04, 0x02, 0x02, 0x02, 0x04, 0x08],
        '$' => [0x04, 0x0F, 0x14, 0x0E, 0x05, 0x1E, 0x04],
        '#' => [0x0A, 0x0A, 0x1F, 0x0A, 0x1F, 0x0A, 0x0A],
        '%' => [0x18, 0x19, 0x02, 0x04, 0x08, 0x13, 0x03],
        '&' => [0x0C, 0x12, 0x14, 0x08, 0x15, 0x12, 0x0D],
        '=' => [0x00, 0x00, 0x1F, 0x00, 0x1F, 0x00, 0x00],
        '*' => [0x00, 0x04, 0x15, 0x0E, 0x15, 0x04, 0x00],
        ' ' => [0x00; 7],
        _ => [0x00, 0x00, 0x0E, 0x0A, 0x0E, 0x00, 0x00],
    }
}
