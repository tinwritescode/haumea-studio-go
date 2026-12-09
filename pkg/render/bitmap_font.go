package render

import (
	"strconv"
	"strings"
)

// 5x7 uppercase ASCII glyph bitmaps (7 rows, 5 LSBs per row, MSB = leftmost pixel).
var font5x7 = map[byte][7]uint8{
	' ': {0, 0, 0, 0, 0, 0, 0},
	'!': {4, 4, 4, 4, 4, 0, 4},
	'"': {10, 10, 0, 0, 0, 0, 0},
	'#': {10, 31, 10, 10, 31, 10, 0},
	'$': {4, 15, 20, 14, 5, 30, 4},
	'%': {25, 26, 4, 4, 11, 19, 0},
	'&': {12, 18, 20, 8, 21, 18, 13},
	'\'': {4, 4, 0, 0, 0, 0, 0},
	'(': {2, 4, 8, 8, 8, 4, 2},
	')': {8, 4, 2, 2, 2, 4, 8},
	'*': {0, 4, 21, 14, 21, 4, 0},
	'+': {0, 4, 4, 31, 4, 4, 0},
	',': {0, 0, 0, 0, 0, 4, 8},
	'-': {0, 0, 0, 31, 0, 0, 0},
	'.': {0, 0, 0, 0, 0, 0, 4},
	'/': {1, 2, 2, 4, 8, 8, 16},
	'0': {14, 17, 19, 21, 25, 17, 14},
	'1': {4, 12, 4, 4, 4, 4, 14},
	'2': {14, 17, 1, 6, 8, 16, 31},
	'3': {30, 1, 1, 14, 1, 1, 30},
	'4': {2, 6, 10, 18, 31, 2, 2},
	'5': {31, 16, 30, 1, 1, 17, 14},
	'6': {14, 16, 30, 17, 17, 17, 14},
	'7': {31, 1, 2, 4, 8, 8, 8},
	'8': {14, 17, 17, 14, 17, 17, 14},
	'9': {14, 17, 17, 15, 1, 2, 12},
	':': {0, 4, 0, 0, 0, 4, 0},
	';': {0, 4, 0, 0, 4, 4, 8},
	'<': {2, 4, 8, 16, 8, 4, 2},
	'=': {0, 0, 31, 0, 31, 0, 0},
	'>': {8, 4, 2, 1, 2, 4, 8},
	'?': {14, 17, 1, 2, 4, 0, 4},
	'@': {14, 17, 23, 21, 23, 16, 14},
	'A': {14, 17, 17, 31, 17, 17, 17},
	'B': {30, 17, 17, 30, 17, 17, 30},
	'C': {14, 17, 16, 16, 16, 17, 14},
	'D': {30, 17, 17, 17, 17, 17, 30},
	'E': {31, 16, 16, 30, 16, 16, 31},
	'F': {31, 16, 16, 30, 16, 16, 16},
	'G': {14, 17, 16, 23, 17, 17, 14},
	'H': {17, 17, 17, 31, 17, 17, 17},
	'I': {14, 4, 4, 4, 4, 4, 14},
	'J': {7, 2, 2, 2, 18, 18, 12},
	'K': {17, 18, 20, 24, 20, 18, 17},
	'L': {16, 16, 16, 16, 16, 16, 31},
	'M': {17, 27, 21, 17, 17, 17, 17},
	'N': {17, 25, 21, 19, 17, 17, 17},
	'O': {14, 17, 17, 17, 17, 17, 14},
	'P': {30, 17, 17, 30, 16, 16, 16},
	'Q': {14, 17, 17, 17, 21, 18, 13},
	'R': {30, 17, 17, 30, 20, 18, 17},
	'S': {15, 16, 16, 14, 1, 1, 30},
	'T': {31, 4, 4, 4, 4, 4, 4},
	'U': {17, 17, 17, 17, 17, 17, 14},
	'V': {17, 17, 17, 17, 17, 10, 4},
	'W': {17, 17, 17, 17, 21, 27, 17},
	'X': {17, 17, 10, 4, 10, 17, 17},
	'Y': {17, 17, 10, 4, 4, 4, 4},
	'Z': {31, 1, 2, 4, 8, 16, 31},
	'[': {14, 8, 8, 8, 8, 8, 14},
	'\\': {16, 8, 8, 4, 2, 2, 1},
	']': {14, 2, 2, 2, 2, 2, 14},
	'_': {0, 0, 0, 0, 0, 0, 31},
	'|': {4, 4, 4, 4, 4, 4, 4},
}

func foldRune(r rune) byte {
	if r >= 'a' && r <= 'z' {
		return byte(r - 32)
	}
	if r >= 32 && r <= 126 {
		return byte(r)
	}
	switch r {
	case 'à', 'á', 'ả', 'ã', 'ạ', 'ă', 'ằ', 'ắ', 'ẳ', 'ẵ', 'ặ', 'â', 'ầ', 'ấ', 'ẩ', 'ẫ', 'ậ',
		'À', 'Á', 'Ả', 'Ã', 'Ạ', 'Ă', 'Ằ', 'Ắ', 'Ẳ', 'Ẵ', 'Ặ', 'Â', 'Ầ', 'Ấ', 'Ẩ', 'Ẫ', 'Ậ':
		return 'A'
	case 'đ', 'Đ':
		return 'D'
	case 'è', 'é', 'ẻ', 'ẽ', 'ẹ', 'ê', 'ề', 'ế', 'ể', 'ễ', 'ệ',
		'È', 'É', 'Ẻ', 'Ẽ', 'Ẹ', 'Ê', 'Ề', 'Ế', 'Ể', 'Ễ', 'Ệ':
		return 'E'
	case 'ì', 'í', 'ỉ', 'ĩ', 'ị', 'Ì', 'Í', 'Ỉ', 'Ĩ', 'Ị':
		return 'I'
	case 'ò', 'ó', 'ỏ', 'õ', 'ọ', 'ô', 'ồ', 'ố', 'ổ', 'ỗ', 'ộ', 'ơ', 'ờ', 'ớ', 'ở', 'ỡ', 'ợ',
		'Ò', 'Ó', 'Ỏ', 'Õ', 'Ọ', 'Ô', 'Ồ', 'Ố', 'Ổ', 'Ỗ', 'Ộ', 'Ơ', 'Ờ', 'Ớ', 'Ở', 'Ỡ', 'Ợ':
		return 'O'
	case 'ù', 'ú', 'ủ', 'ũ', 'ụ', 'ư', 'ừ', 'ứ', 'ử', 'ữ', 'ự',
		'Ù', 'Ú', 'Ủ', 'Ũ', 'Ụ', 'Ư', 'Ừ', 'Ứ', 'Ử', 'Ữ', 'Ự':
		return 'U'
	case 'ỳ', 'ý', 'ỷ', 'ỹ', 'ỵ', 'Ỳ', 'Ý', 'Ỷ', 'Ỹ', 'Ỵ':
		return 'Y'
	default:
		return ' '
	}
}

type styledGlyph struct {
	ch    byte
	color [4]uint8
}

func argbToRGBA(c uint32) [4]uint8 {
	return [4]uint8{uint8(c >> 16), uint8(c >> 8), uint8(c), uint8(c >> 24)}
}

func parseColoredLines(text string, defaultRGBA [4]uint8) [][]styledGlyph {
	normalized := strings.ReplaceAll(text, `\n`, "\n")
	rawLines := strings.Split(normalized, "\n")
	curColor := defaultRGBA
	out := make([][]styledGlyph, 0, len(rawLines))
	for _, line := range rawLines {
		var row []styledGlyph
		runes := []rune(line)
		for i := 0; i < len(runes); i++ {
			if runes[i] == '{' && i+7 < len(runes) && runes[i+7] == '}' {
				hex := string(runes[i+1 : i+7])
				if v, err := strconv.ParseUint(hex, 16, 32); err == nil {
					curColor = [4]uint8{uint8(v >> 16), uint8(v >> 8), uint8(v), defaultRGBA[3]}
					i += 7
					continue
				}
			}
			row = append(row, styledGlyph{ch: foldRune(runes[i]), color: curColor})
		}
		out = append(out, row)
	}
	return out
}

// RenderTextRGBA rasterizes SA-MP colored text onto an RGBA8 canvas.
func RenderTextRGBA(text string, width, height int, fgARGB, bgARGB uint32, alignment uint8, bold, shadow bool) []byte {
	rgba := make([]byte, width*height*4)
	bg := argbToRGBA(bgARGB)
	for i := 0; i < width*height; i++ {
		copy(rgba[i*4:i*4+4], bg[:])
	}
	fg := argbToRGBA(fgARGB)
	lines := parseColoredLines(text, fg)
	maxCols := 1
	for _, l := range lines {
		if len(l) > maxCols {
			maxCols = len(l)
		}
	}
	padX, padY := max(width/16, 4), max(height/10, 4)
	availW, availH := max(width-2*padX, 6), max(height-2*padY, 8)
	scaleW := availW / (maxCols * 6)
	scaleH := availH / (len(lines) * 9)
	scale := max(min(min(scaleW, scaleH), 6), 1)

	lineH := 9 * scale
	totalH := len(lines) * lineH
	startY := max((height-totalH)/2, 0)

	putPx := func(x, y int, c [4]uint8) {
		if x < 0 || y < 0 || x >= width || y >= height {
			return
		}
		o := (y*width + x) * 4
		alpha := int(c[3])
		inv := 255 - alpha
		rgba[o] = uint8((int(c[0])*alpha + int(rgba[o])*inv) / 255)
		rgba[o+1] = uint8((int(c[1])*alpha + int(rgba[o+1])*inv) / 255)
		rgba[o+2] = uint8((int(c[2])*alpha + int(rgba[o+2])*inv) / 255)
		rgba[o+3] = uint8(min(int(rgba[o+3])+alpha, 255))
	}

	shadowCol := [4]uint8{0, 0, 0, 220}
	for li, row := range lines {
		rowW := len(row) * 6 * scale
		var startX int
		switch alignment {
		case 0:
			startX = padX
		case 2:
			startX = max(width-padX-rowW, 0)
		default:
			startX = max((width-rowW)/2, 0)
		}
		y0 := startY + li*lineH
		for ci, g := range row {
			bmp, ok := font5x7[g.ch]
			if !ok {
				bmp = font5x7[' ']
			}
			x0 := startX + ci*6*scale
			for gy := 0; gy < 7; gy++ {
				bits := bmp[gy]
				for gx := 0; gx < 5; gx++ {
					if (bits & (1 << (4 - gx))) == 0 {
						continue
					}
					for sy := 0; sy < scale; sy++ {
						for sx := 0; sx < scale; sx++ {
							px, py := x0+gx*scale+sx, y0+gy*scale+sy
							if shadow {
								putPx(px+1, py+1, shadowCol)
							}
							putPx(px, py, g.color)
							if bold {
								putPx(px+1, py, g.color)
							}
						}
					}
				}
			}
		}
	}
	return rgba
}

// StripSAMPTags strips SA-MP ~x~ formatting tags (~n~ becomes space).
func StripSAMPTags(s string) string {
	s = strings.ReplaceAll(s, "~n~", " ")
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '~' && i+2 < len(s) && s[i+2] == '~' {
			i += 2
			continue
		}
		sb.WriteByte(s[i])
	}
	return strings.TrimSpace(sb.String())
}
