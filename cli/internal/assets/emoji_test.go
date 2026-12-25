// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/HugoSmits86/nativewebp"
)

func renderTestEmoji(t *testing.T, data []byte, crop *image.Rectangle) *TransformResult {
	t.Helper()
	src, err := PrepareTransform(data, &TransformOptions{Emoji: &EmojiOptions{Crop: crop}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := src.Transform(MaxEmojiDim, MaxEmojiDim, FitContain)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEmojiStaticFit(t *testing.T) {
	var webp bytes.Buffer
	if err := nativewebp.Encode(&webp, image.NewNRGBA(image.Rect(0, 0, 9, 7)), nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		side int
	}{
		{"small PNG", createTestImage(12, 6), 12},
		{"thin PNG", createTestImage(1, 2048), 256},
		{"oriented JPEG", testJPEGWithOrientation6, 70},
		{"WebP", webp.Bytes(), 9},
		{"single frame GIF", createStaticGIF(10, 6), 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := renderTestEmoji(t, tc.data, nil)
			if out.ContentType != "image/png" || out.StillPNG != nil {
				t.Fatalf("unexpected output %q or extra still", out.ContentType)
			}
			img, err := png.Decode(bytes.NewReader(out.Data))
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds() != image.Rect(0, 0, tc.side, tc.side) {
				t.Fatal(img.Bounds())
			}
			if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
				t.Fatal("expected transparent padding")
			}
			if tc.name == "thin PNG" {
				if _, _, _, a := img.At(127, 128).RGBA(); a == 0 {
					t.Fatal("thin image disappeared")
				}
			}
		})
	}
}

func TestEmojiCropAndAnimation(t *testing.T) {
	data := createAnimatedGIFWithSubFrames(8, 6, []testSubFrame{
		{rect: image.Rect(2, 1, 6, 5), palette: testPalette, colorIdx: 1, delay: 5},
		{rect: image.Rect(2, 1, 4, 3), palette: testPalette, colorIdx: 2, delay: 7, disposal: gif.DisposalBackground},
		{rect: image.Rect(5, 4, 6, 5), palette: testPalette, colorIdx: 3, delay: 9},
	})
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	g.LoopCount = 3
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	out := renderTestEmoji(t, buf.Bytes(), new(image.Rect(2, 1, 6, 5)))
	got, err := gif.DecodeAll(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	if got.Config.Width != 4 || got.Config.Height != 4 || !slices.Equal(got.Delay, g.Delay) || got.LoopCount != 3 || out.ContentType != "image/gif" {
		t.Fatal("incorrect crop, timing, loop count or format")
	}
	still, err := png.Decode(bytes.NewReader(out.StillPNG))
	if err != nil {
		t.Fatal(err)
	}
	frames := compositeGIFFrames(got)
	check := func(img image.Image, x, y, index int) {
		t.Helper()
		if c := color.NRGBAModel.Convert(img.At(x, y)); c != testPalette[index] {
			t.Fatalf("at %d,%d got %v want %v", x, y, c, testPalette[index])
		}
	}
	check(still, 0, 0, 1)
	check(frames[0], 0, 0, 1)
	check(frames[1], 0, 0, 2)
	check(frames[1], 3, 3, 1)
	check(frames[2], 0, 0, 0)
	check(frames[2], 3, 3, 3)
}

func TestEmojiRejectsBeforeDecode(t *testing.T) {
	opts := &TransformOptions{Emoji: &EmojiOptions{}}
	for _, tc := range []struct {
		data []byte
		want error
	}{
		{make([]byte, MaxEmojiUploadBytes+1), ErrEmojiUploadTooLarge},
		{[]byte("unknown format"), ErrEmojiFormat},
		{createPNGHeader(2049, 10), ErrEmojiDimensions},
		{createPNGHeader(20000, 10), ErrEmojiDimensions},
		{createAnimatedGIF(1, 1, 300), ErrEmojiFrameLimit},
		{createAnimatedGIF(1, 1, 101), ErrEmojiFrameLimit},
	} {
		if _, err := PrepareTransform(tc.data, opts); !errors.Is(err, tc.want) {
			t.Fatalf("got %v, want %v", err, tc.want)
		}
	}
	for _, r := range []image.Rectangle{{}, image.Rect(0, 0, 1, 2), image.Rect(-1, 0, 2, 3), image.Rect(0, 49, 22, 71)} {
		if _, err := PrepareTransform(testJPEGWithOrientation6, &TransformOptions{Emoji: &EmojiOptions{Crop: &r}}); !errors.Is(err, ErrEmojiCrop) {
			t.Fatalf("accepted crop %v", r)
		}
	}
	renderTestEmoji(t, testJPEGWithOrientation6, new(image.Rect(0, 50, 20, 70)))
}

func TestEmojiCanvasBudget(t *testing.T) {
	frame := testSubFrame{rect: image.Rect(0, 0, 1, 1), palette: testPalette, colorIdx: 1}
	frames := slices.Repeat([]testSubFrame{frame}, 100)
	for _, width := range []int{400, 401} {
		data := createAnimatedGIFWithSubFrames(width, 400, frames)
		if _, err := PrepareTransform(data, nil); err != nil {
			t.Fatal(err)
		}
		src, err := PrepareTransform(data, &TransformOptions{Emoji: &EmojiOptions{}})
		if width == 400 {
			if err != nil || src.PixelWeight() != 16_000_000 {
				t.Fatalf("at limit: %v", err)
			}
		} else if !errors.Is(err, ErrEmojiFrameLimit) {
			t.Fatalf("expected canvas limit error, got %v", err)
		}
	}
}

func noisyEmojiGIF(t *testing.T, side, frames int) []byte {
	t.Helper()
	g := &gif.GIF{}
	rng := rand.New(rand.NewPCG(123, 456))
	pal := make(color.Palette, 256)
	for i := range pal {
		pal[i] = color.Gray{Y: uint8(i)}
	}
	for range frames {
		frame := image.NewPaletted(image.Rect(0, 0, side, side), pal)
		for i := range frame.Pix {
			frame.Pix[i] = uint8(rng.IntN(255))
		}
		g.Image = append(g.Image, frame)
		g.Delay = append(g.Delay, 2)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEmojiSizeFallback(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	rng := rand.New(rand.NewPCG(123, 456))
	for i := range img.Pix {
		img.Pix[i] = uint8(rng.Uint32())
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= maxEmojiBytes {
		t.Fatal("expected oversize PNG fixture")
	}
	static := renderTestEmoji(t, buf.Bytes(), nil)
	animated := renderTestEmoji(t, noisyEmojiGIF(t, 256, 5), nil)
	for _, data := range [][]byte{static.Data, animated.Data, animated.StillPNG} {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != 128 || cfg.Height != 128 || len(data) > maxEmojiBytes {
			t.Fatalf("unexpected fallback %d x %d, %d bytes", cfg.Width, cfg.Height, len(data))
		}
	}
}

func TestEmojiOutputLimit(t *testing.T) {
	src, err := PrepareTransform(noisyEmojiGIF(t, 128, 24), &TransformOptions{Emoji: &EmojiOptions{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = src.Transform(MaxEmojiDim, MaxEmojiDim, FitContain); !errors.Is(err, ErrEmojiOutputTooLarge) {
		t.Fatalf("expected size rejection, got %v", err)
	}
}

func TestEmojiRejectsAnimatedWebP(t *testing.T) {
	src, err := PrepareTransform(createAnimatedGIF(4, 4, 2), nil)
	if err != nil {
		t.Fatal(err)
	}
	webp, err := src.Transform(4, 4, FitContain)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareTransform(webp.Data, &TransformOptions{Emoji: &EmojiOptions{}}); !errors.Is(err, ErrEmojiFormat) {
		t.Fatal("accepted animated WebP")
	}
}

func TestEmojiScaledAnimation(t *testing.T) {
	data := createAnimatedGIFWithSubFrames(512, 256, []testSubFrame{
		{rect: image.Rect(0, 0, 512, 256), palette: testPalette, colorIdx: 1, delay: 5},
		{rect: image.Rect(0, 0, 256, 256), palette: testPalette, colorIdx: 2, delay: 5},
	})
	out := renderTestEmoji(t, data, nil)
	got, err := gif.DecodeAll(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	if got.Config.Width != 256 || got.Config.Height != 256 {
		t.Fatal("expected 256px square")
	}
	for _, frame := range got.Image {
		if _, _, _, a := frame.At(64, 0).RGBA(); a != 0 {
			t.Fatal("scaled GIF lost transparent padding")
		}
	}
	if r, _, _, _ := got.Image[1].At(200, 100).RGBA(); r != 65535 {
		t.Fatal("scaled GIF lost earlier frame content")
	}
}

func TestEmojiPaletteOverflow(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 8), G: uint8(y * 8), A: 255})
		}
	}
	img.SetNRGBA(31, 31, color.NRGBA{})
	got := emojiPalette(img)
	if _, _, _, a := got.At(31, 31).RGBA(); a != 0 {
		t.Fatal("palette fallback lost transparency")
	}
	if r, g, b, a := got.At(31, 0).RGBA(); r != 65535 || g != 0 || b != 0 || a != 65535 {
		t.Fatal("palette fallback lost red")
	}
}

func TestEmojiPreservesFullOpaquePalette(t *testing.T) {
	palette := make(color.Palette, 256)
	for i := range palette {
		palette[i] = color.Gray{Y: uint8(i)}
	}
	frame := image.NewPaletted(image.Rect(0, 0, 16, 16), palette)
	for i := range frame.Pix {
		frame.Pix[i] = uint8(i)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	out := renderTestEmoji(t, buf.Bytes(), nil)
	g, err := gif.DecodeAll(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	for i := range frame.Pix {
		x, y := i%16, i/16
		if got := color.GrayModel.Convert(g.Image[0].At(x, y)); got != palette[i] {
			t.Fatalf("color %d became %v", i, got)
		}
	}
}

func TestEmojiRejectsMissingPixels(t *testing.T) {
	src, err := PrepareTransform(createPNGHeader(16, 16), &TransformOptions{Emoji: &EmojiOptions{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = src.Transform(MaxEmojiDim, MaxEmojiDim, FitContain); !errors.Is(err, ErrEmojiInvalid) {
		t.Fatalf("expected invalid image, got %v", err)
	}
}

// A red left half and a blue right half become top and bottom after rotation.
func TestEmojiOrientedCrop(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for y := range 2 {
		for x := range 4 {
			c := color.NRGBA{R: 255, A: 255}
			if x >= 2 {
				c = color.NRGBA{B: 255, A: 255}
			}
			src.SetNRGBA(x, y, c)
		}
	}
	var p, w bytes.Buffer
	if err := png.Encode(&p, src); err != nil {
		t.Fatal(err)
	}
	if err := nativewebp.Encode(&w, src, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	pngData := bytes.Clone(p.Bytes()[:33])
	pngData = binary.BigEndian.AppendUint32(pngData, uint32(len(exif)))
	pngData = append(pngData, "eXIf"...)
	pngData = append(pngData, exif...)
	pngData = binary.BigEndian.AppendUint32(pngData, crc32.ChecksumIEEE(pngData[37:]))
	pngData = append(pngData, p.Bytes()[33:]...)
	webp := bytes.Clone(w.Bytes()[:12])
	webp = append(webp, "VP8X\x0a\x00\x00\x00\x08\x00\x00\x00\x03\x00\x00\x01\x00\x00"...)
	webp = append(webp, w.Bytes()[12:]...)
	webp = append(webp, "EXIF"...)
	webp = binary.LittleEndian.AppendUint32(webp, uint32(len(exif)))
	webp = append(webp, exif...)
	binary.LittleEndian.PutUint32(webp[4:], uint32(len(webp)-8))
	for name, data := range map[string][]byte{"PNG": pngData, "WebP": webp} {
		t.Run(name, func(t *testing.T) {
			full, err := png.Decode(bytes.NewReader(renderTestEmoji(t, data, nil).Data))
			if err != nil {
				t.Fatal(err)
			}
			if color.NRGBAModel.Convert(full.At(1, 0)) != (color.NRGBA{R: 255, A: 255}) || color.NRGBAModel.Convert(full.At(1, 3)) != (color.NRGBA{B: 255, A: 255}) {
				t.Fatal("expected red above blue")
			}
			crop := image.Rect(0, 2, 2, 4)
			bottom, err := png.Decode(bytes.NewReader(renderTestEmoji(t, data, &crop).Data))
			if err != nil {
				t.Fatal(err)
			}
			if color.NRGBAModel.Convert(bottom.At(0, 0)) != (color.NRGBA{B: 255, A: 255}) {
				t.Fatal("expected blue crop")
			}
		})
	}
}

func TestEmojiOrientationMetadata(t *testing.T) {
	// Big-endian TIFF, one horizontal mirror tag and an optional WebP prefix.
	tag := []byte("Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x02\x00\x00")
	if exifOrientation(tag) == nil {
		t.Fatal("missing mirror transform")
	}
	for i := range tag {
		if exifOrientation(tag[:i]) != nil {
			t.Fatalf("accepted truncated directory at byte %d", i)
		}
	}
	binary.BigEndian.PutUint32(tag[10:], 0xffffffff)
	if exifOrientation(tag) != nil {
		t.Fatal("accepted out-of-bounds offset")
	}
}
