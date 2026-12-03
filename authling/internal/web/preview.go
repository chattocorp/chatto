package web

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const previewTextWidth = 580
const previewImagePath = "/opengraph.jpg"
const previewWidth, previewHeight = 1200, 630

// previewFont is the static bold cut of the typeface that the pages use. The
// bundled web fonts are WOFF2, which the font parser cannot read.
//
//go:embed fonts/IBMPlexSans-Bold.ttf
var previewFont []byte

type previewOriginKey struct{}

// previewImage caches one immutable JPEG per handler. A site rename replaces it
// on the next request, including when another replica saved the new name.
type previewImage struct {
	mu   sync.Mutex
	name string
	data []byte
}

func (p *previewImage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, err := p.forName(siteFromContext(r.Context()).Name)
	if err != nil {
		http.Error(w, "preview unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, no-cache")
	// A content tag lets caches revalidate without a download, and all replicas
	// of one release agree on it.
	digest := sha256.Sum256(data)
	w.Header().Set("ETag", `"`+hex.EncodeToString(digest[:16])+`"`)
	http.ServeContent(w, r, "opengraph.jpg", time.Time{}, bytes.NewReader(data))
}

func (p *previewImage) forName(name string) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.data != nil && p.name == name {
		return p.data, nil
	}
	data, err := renderPreview(name)
	if err == nil {
		p.name, p.data = name, data
	}
	return data, err
}

func renderPreview(name string) ([]byte, error) {
	canvas := image.NewRGBA(image.Rect(0, 0, previewWidth, previewHeight))
	paintPreviewBackdrop(canvas)
	paintPreviewShield(canvas, 905, 315, 150)

	typeface, err := opentype.Parse(previewFont)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(name)
	// Hostnames can also break after a dot or a hyphen.
	parts := strings.Fields(strings.NewReplacer(".", ". ", "-", "- ").Replace(name))
	for size := 148; size >= 12; size -= 4 {
		face, err := opentype.NewFace(typeface, &opentype.FaceOptions{Size: float64(size), DPI: 72})
		if err != nil {
			return nil, err
		}
		tooWide := func(word string) bool {
			return font.MeasureString(face, word).Ceil() > previewTextWidth
		}
		// Reduce the type size before breaking a word, first to keep whole words
		// and then to keep the parts of a hostname.
		if size > 72 && slices.ContainsFunc(words, tooWide) || size > 40 && slices.ContainsFunc(parts, tooWide) {
			face.Close()
			continue
		}
		lines := previewLines(face, name)
		height := face.Metrics().Height.Ceil()
		if len(lines)*height > 440 {
			face.Close()
			continue
		}
		d := font.Drawer{Dst: canvas, Src: image.NewUniform(color.RGBA{255, 255, 255, 255}), Face: face}
		y := (previewHeight-len(lines)*height)/2 + face.Metrics().Ascent.Ceil()
		for _, line := range lines {
			d.Dot = fixed.P(72, y)
			d.DrawString(line)
			y += height
		}
		face.Close()
		break
	}
	var out bytes.Buffer
	err = jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 88})
	return out.Bytes(), err
}

func previewLines(face font.Face, name string) []string {
	var lines []string
	line := ""
	for _, ch := range name {
		next := line + string(ch)
		if font.MeasureString(face, next).Ceil() > previewTextWidth {
			if i := strings.LastIndexAny(line, " .-"); i > 0 {
				lines = append(lines, strings.TrimRight(line[:i+1], " "))
				line = line[i+1:]
			} else {
				lines = append(lines, line)
				line = ""
			}
			next = strings.TrimLeft(line+string(ch), " ")
		}
		line = next
	}
	return append(lines, line)
}

// paintPreviewBackdrop fills the canvas with a midnight gradient, two soft
// colour glows, and a faint dot grid that fades out toward the text.
func paintPreviewBackdrop(img *image.RGBA) {
	glow := func(x, y, cx, cy, radius float64) float64 {
		d := math.Hypot(x-cx, y-cy) / radius
		return math.Exp(-d * d * 2.2)
	}
	for y := 0; y < previewHeight; y++ {
		for x := 0; x < previewWidth; x++ {
			fx, fy := float64(x), float64(y)
			t := (fx/previewWidth + fy/previewHeight) / 2
			r, g, b := mix3(18, 14, 42, 30, 20, 78, t)
			a := glow(fx, fy, 905, 315, 430)
			r, g, b = mix3(r, g, b, 112, 84, 255, a*0.55)
			c := glow(fx, fy, 120, 640, 420)
			r, g, b = mix3(r, g, b, 36, 99, 235, c*0.35)
			if x%36 == 18 && y%36 == 18 {
				r, g, b = mix3(r, g, b, 255, 255, 255, 0.10*a)
			}
			img.SetRGBA(x, y, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
		}
	}
}

func mix3(r1, g1, b1, r2, g2, b2, t float64) (float64, float64, float64) {
	return r1 + (r2-r1)*t, g1 + (g2-g1)*t, b1 + (b2-b1)*t
}

// shieldHalfWidth returns the shield's half-width, in units of half the shield
// width, at depth v (0 top, 1 bottom point). It is zero outside the shield.
func shieldHalfWidth(v float64) float64 {
	switch {
	case v < 0 || v > 1:
		return 0
	case v < 0.06: // rounded top corners
		return 0.9 + 0.1*math.Sqrt(1-math.Pow((0.06-v)/0.06, 2))
	case v < 0.48:
		return 1
	}
	return 1 - math.Pow((v-0.48)/0.52, 1.7)
}

// paintPreviewShield draws a glowing glass shield with a check mark, centered
// on (cx, cy), half its width wide as radius. Edges use 4x4 supersampling.
func paintPreviewShield(img *image.RGBA, cx, cy, radius float64) {
	height := radius * 2.5
	top := cy - height*0.52
	inside := func(x, y, scale float64) bool {
		v := (y - top) / height
		return math.Abs(x-cx) <= radius*scale*shieldHalfWidth(v) && v >= 0 && v <= 1
	}
	// Check mark: two segments with round caps.
	p1, p2, p3 := [2]float64{cx - radius*0.42, cy - radius*0.05}, [2]float64{cx - radius*0.1, cy + radius*0.3}, [2]float64{cx + radius*0.46, cy - radius*0.38}
	segDist := func(x, y float64, a, b [2]float64) float64 {
		dx, dy := b[0]-a[0], b[1]-a[1]
		t := math.Max(0, math.Min(1, ((x-a[0])*dx+(y-a[1])*dy)/(dx*dx+dy*dy)))
		return math.Hypot(x-a[0]-t*dx, y-a[1]-t*dy)
	}
	for y := int(top) - 2; y <= int(top+height)+2; y++ {
		for x := int(cx-radius) - 2; x <= int(cx+radius)+2; x++ {
			var body, rim, tick float64
			for sy := 0; sy < 4; sy++ {
				for sx := 0; sx < 4; sx++ {
					fx, fy := float64(x)+(float64(sx)+0.5)/4, float64(y)+(float64(sy)+0.5)/4
					if inside(fx, fy, 1) {
						body++
						if !inside(fx, fy, 0.93) {
							rim++
						}
					}
					if math.Min(segDist(fx, fy, p1, p2), segDist(fx, fy, p2, p3)) <= radius*0.085 {
						tick++
					}
				}
			}
			if body == 0 {
				continue
			}
			v := (float64(y) - top) / height
			r, g, b := mix3(150, 128, 255, 70, 52, 214, v)
			// Soft light from the top left.
			light := math.Max(0, 1-math.Hypot(float64(x)-cx+radius*0.5, float64(y)-top-height*0.15)/(radius*1.3))
			r, g, b = mix3(r, g, b, 255, 255, 255, light*0.35)
			r, g, b = mix3(r, g, b, 255, 255, 255, rim/body*0.55)
			r, g, b = mix3(r, g, b, 255, 255, 255, tick/16)
			old := img.RGBAAt(x, y)
			cov := body / 16
			r, g, b = mix3(float64(old.R), float64(old.G), float64(old.B), r, g, b, cov)
			img.SetRGBA(x, y, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
		}
	}
}
