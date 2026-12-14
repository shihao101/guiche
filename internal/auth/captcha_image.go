package auth

import (
	"bytes"
	"crypto/rand"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math/big"
)

const captchaAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

var captchaGlyphs = map[rune][7]string{
	'A': {"01110", "10001", "10001", "11111", "10001", "10001", "10001"},
	'B': {"11110", "10001", "10001", "11110", "10001", "10001", "11110"},
	'C': {"01111", "10000", "10000", "10000", "10000", "10000", "01111"},
	'D': {"11110", "10001", "10001", "10001", "10001", "10001", "11110"},
	'E': {"11111", "10000", "10000", "11110", "10000", "10000", "11111"},
	'F': {"11111", "10000", "10000", "11110", "10000", "10000", "10000"},
	'G': {"01111", "10000", "10000", "10111", "10001", "10001", "01111"},
	'H': {"10001", "10001", "10001", "11111", "10001", "10001", "10001"},
	'J': {"00111", "00010", "00010", "00010", "10010", "10010", "01100"},
	'K': {"10001", "10010", "10100", "11000", "10100", "10010", "10001"},
	'L': {"10000", "10000", "10000", "10000", "10000", "10000", "11111"},
	'M': {"10001", "11011", "10101", "10101", "10001", "10001", "10001"},
	'N': {"10001", "11001", "10101", "10011", "10001", "10001", "10001"},
	'P': {"11110", "10001", "10001", "11110", "10000", "10000", "10000"},
	'Q': {"01110", "10001", "10001", "10001", "10101", "10010", "01101"},
	'R': {"11110", "10001", "10001", "11110", "10100", "10010", "10001"},
	'S': {"01111", "10000", "10000", "01110", "00001", "00001", "11110"},
	'T': {"11111", "00100", "00100", "00100", "00100", "00100", "00100"},
	'U': {"10001", "10001", "10001", "10001", "10001", "10001", "01110"},
	'V': {"10001", "10001", "10001", "10001", "10001", "01010", "00100"},
	'W': {"10001", "10001", "10001", "10101", "10101", "10101", "01010"},
	'X': {"10001", "10001", "01010", "00100", "01010", "10001", "10001"},
	'Y': {"10001", "10001", "01010", "00100", "00100", "00100", "00100"},
	'Z': {"11111", "00001", "00010", "00100", "01000", "10000", "11111"},
	'2': {"01110", "10001", "00001", "00010", "00100", "01000", "11111"},
	'3': {"11110", "00001", "00001", "01110", "00001", "00001", "11110"},
	'4': {"00010", "00110", "01010", "10010", "11111", "00010", "00010"},
	'5': {"11111", "10000", "10000", "11110", "00001", "00001", "11110"},
	'6': {"01111", "10000", "10000", "11110", "10001", "10001", "01110"},
	'7': {"11111", "00001", "00010", "00100", "01000", "01000", "01000"},
	'8': {"01110", "10001", "10001", "01110", "10001", "10001", "01110"},
	'9': {"01110", "10001", "10001", "01111", "00001", "00001", "11110"},
}

// NewCaptchaAnswer returns a cryptographically random uppercase challenge.
func NewCaptchaAnswer(length int) (string, error) {
	if length < 4 || length > 8 {
		return "", errors.New("CAPTCHA length must be between 4 and 8")
	}
	answer := make([]byte, length)
	for i := range answer {
		index, err := randomInt(len(captchaAlphabet))
		if err != nil {
			return "", err
		}
		answer[i] = captchaAlphabet[index]
	}
	return string(answer), nil
}

// GenerateCaptcha returns the answer and an encoded PNG. The caller must only
// store a keyed hash of answer and must never log or persist the plaintext.
func GenerateCaptcha() (string, []byte, error) {
	answer, err := NewCaptchaAnswer(5)
	if err != nil {
		return "", nil, err
	}
	pngData, err := RenderCaptcha(answer)
	if err != nil {
		return "", nil, err
	}
	return answer, pngData, nil
}

// RenderCaptcha draws a bitmap challenge without shipping external font files.
func RenderCaptcha(answer string) ([]byte, error) {
	if len(answer) != 5 {
		return nil, errors.New("CAPTCHA answer must contain five ASCII characters")
	}

	const width, height, scale = 190, 64, 3
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	background := color.RGBA{R: 18, G: 27, B: 40, A: 255}
	fill(canvas, background)

	for i := 0; i < 9; i++ {
		x1, err := randomInt(width)
		if err != nil {
			return nil, err
		}
		y1, err := randomInt(height)
		if err != nil {
			return nil, err
		}
		x2, err := randomInt(width)
		if err != nil {
			return nil, err
		}
		y2, err := randomInt(height)
		if err != nil {
			return nil, err
		}
		drawLine(canvas, x1, y1, x2, y2, color.RGBA{R: 67, G: 104, B: 133, A: 170})
	}

	for i := 0; i < 180; i++ {
		x, err := randomInt(width)
		if err != nil {
			return nil, err
		}
		y, err := randomInt(height)
		if err != nil {
			return nil, err
		}
		put(canvas, x, y, color.RGBA{R: 82, G: 119, B: 145, A: 210})
	}

	colors := []color.RGBA{
		{R: 197, G: 225, B: 166, A: 255},
		{R: 142, G: 190, B: 228, A: 255},
		{R: 236, G: 199, B: 130, A: 255},
		{R: 213, G: 180, B: 222, A: 255},
		{R: 227, G: 222, B: 174, A: 255},
	}
	for index, character := range answer {
		glyph, ok := captchaGlyphs[character]
		if !ok {
			return nil, errors.New("CAPTCHA contains an unsupported character")
		}
		jitter, err := randomInt(9)
		if err != nil {
			return nil, err
		}
		startX := 20 + index*34 + jitter - 4
		startY := 19 + (index%3)*3
		for row, pattern := range glyph {
			for column, bit := range pattern {
				if bit != '1' {
					continue
				}
				x := startX + column*scale
				y := startY + row*scale
				fillRect(canvas, x, y, scale, scale, colors[index])
			}
		}
	}

	var output bytes.Buffer
	if err := png.Encode(&output, canvas); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func randomInt(max int) (int, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0, err
	}
	return int(value.Int64()), nil
}

func fill(img *image.RGBA, c color.RGBA) {
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func put(img *image.RGBA, x, y int, c color.RGBA) {
	if image.Pt(x, y).In(img.Bounds()) {
		img.SetRGBA(x, y, c)
	}
}

func fillRect(img *image.RGBA, x, y, width, height int, c color.RGBA) {
	for row := 0; row < height; row++ {
		for column := 0; column < width; column++ {
			put(img, x+column, y+row, c)
		}
	}
}

func drawLine(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	dx := abs(x1 - x0)
	sx := -1
	if x0 < x1 {
		sx = 1
	}
	dy := -abs(y1 - y0)
	sy := -1
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy

	for {
		put(img, x0, y0, c)
		if x0 == x1 && y0 == y1 {
			return
		}
		doubleError := 2 * err
		if doubleError >= dy {
			err += dy
			x0 += sx
		}
		if doubleError <= dx {
			err += dx
			y0 += sy
		}
	}
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
