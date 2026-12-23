// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"

	"github.com/disintegration/gift"
	"github.com/disintegration/imageorient"
	xdraw "golang.org/x/image/draw"
)

const (
	// MaxEmojiUploadBytes bounds the source before header inspection.
	MaxEmojiUploadBytes = 2 << 20
	// MaxEmojiDim bounds the square used for stored images.
	MaxEmojiDim       = 256
	maxEmojiSourceDim = 2048
	maxEmojiFrames    = 100
	maxEmojiPixels    = 16_000_000
	maxEmojiBytes     = 256 << 10
)

// EmojiOptions selects a custom emoji derivative. A nil crop fits the full
// image. A supplied square uses pixels after EXIF orientation.
type EmojiOptions struct {
	Crop *image.Rectangle
}

// Upload handlers can distinguish actionable validation errors without
// exposing decoder details to clients.
var (
	ErrEmojiInvalid        = errors.New("invalid emoji image")
	ErrEmojiUploadTooLarge = errors.New("emoji upload exceeds 2 MiB")
	ErrEmojiFormat         = errors.New("expected PNG, JPEG, static WebP or GIF")
	ErrEmojiDimensions     = errors.New("emoji dimensions exceed 2048 pixels")
	ErrEmojiFrameLimit     = errors.New("emoji exceeds 100 frames or 16000000 canvas pixels")
	ErrEmojiCrop           = errors.New("invalid emoji crop")
	ErrEmojiOutputTooLarge = errors.New("processed emoji exceeds 256 KiB")
)

func prepareEmoji(data []byte, opts EmojiOptions) (*ImageTransform, error) {
	if len(data) > MaxEmojiUploadBytes {
		return nil, ErrEmojiUploadTooLarge
	}
	info, err := InspectImage(bytes.NewReader(data))
	if err != nil {
		switch {
		case errors.Is(err, image.ErrFormat):
			return nil, ErrEmojiFormat
		case errors.Is(err, errImageDimensions):
			return nil, ErrEmojiDimensions
		case errors.Is(err, errAnimationLimit):
			return nil, ErrEmojiFrameLimit
		default:
			return nil, ErrEmojiInvalid
		}
	}
	switch info.Format {
	case "png":
		if info.Frames > 0 {
			return nil, ErrEmojiFormat
		}
	case "webp":
		if IsAnimatedWebP(data) {
			return nil, ErrEmojiFormat
		}
	case "jpeg", "gif":
	default:
		return nil, ErrEmojiFormat
	}
	if info.Width > maxEmojiSourceDim || info.Height > maxEmojiSourceDim {
		return nil, ErrEmojiDimensions
	}
	// Even a single changed pixel requires compositing the whole logical frame.
	if info.Frames > maxEmojiFrames || int64(info.Width)*int64(info.Height)*int64(info.Frames) > maxEmojiPixels {
		return nil, ErrEmojiFrameLimit
	}
	orient := emojiOrientation(data, info.Format)
	if orient != nil {
		bounds := orient.Bounds(image.Rect(0, 0, info.Width, info.Height))
		info.Width, info.Height = bounds.Dx(), bounds.Dy()
	}
	if opts.Crop != nil {
		r := *opts.Crop
		if r.Empty() || !r.In(image.Rect(0, 0, info.Width, info.Height)) || r.Dx() != r.Dy() {
			return nil, ErrEmojiCrop
		}
		opts.Crop = &r
	}
	return &ImageTransform{data: data, info: info, emoji: &opts, emojiOrientation: orient}, nil
}

// Fit a composited frame onto a transparent square without enlarging it.
func (src *ImageTransform) emojiFrame(img image.Image, limit int) *image.NRGBA {
	r := img.Bounds()
	if src.emoji.Crop != nil {
		r = src.emoji.Crop.Add(r.Min)
	}
	longest := max(r.Dx(), r.Dy())
	side := min(limit, longest)
	dst := image.NewNRGBA(image.Rect(0, 0, side, side))
	w, h := max(1, r.Dx()*side/longest), max(1, r.Dy()*side/longest)
	target := image.Rect(0, 0, w, h).Add(image.Pt((side-w)/2, (side-h)/2))
	if side == longest {
		draw.Draw(dst, target, img, r.Min, draw.Src)
	} else {
		xdraw.CatmullRom.Scale(dst, target, img, r, draw.Src, nil)
	}
	return dst
}

func emojiPNG(frame image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, frame); err != nil {
		return nil, fmt.Errorf("encode emoji PNG: %w", err)
	}
	if buf.Len() > maxEmojiBytes {
		return nil, ErrEmojiOutputTooLarge
	}
	return buf.Bytes(), nil
}

func (src *ImageTransform) renderEmoji(limit int) (*TransformResult, error) {
	out, err := src.renderEmojiAtSize(limit)
	// Keep small animations usable without dropping frames or increasing the byte budget.
	const fallback = 128
	side := max(src.info.Width, src.info.Height)
	if src.emoji.Crop != nil {
		side = src.emoji.Crop.Dx()
	}
	if errors.Is(err, ErrEmojiOutputTooLarge) && min(side, limit) > fallback {
		return src.renderEmojiAtSize(fallback)
	}
	return out, err
}

func (src *ImageTransform) renderEmojiAtSize(limit int) (*TransformResult, error) {
	if src.info.Format != "gif" {
		img, _, err := imageorient.Decode(bytes.NewReader(src.data))
		if err != nil {
			return nil, ErrEmojiInvalid
		}
		if filter := src.emojiOrientation; filter != nil {
			dst := image.NewNRGBA(filter.Bounds(img.Bounds()))
			gift.New(filter).Draw(dst, img)
			img = dst
		}
		data, err := emojiPNG(src.emojiFrame(img, limit))
		if err != nil {
			return nil, err
		}
		return &TransformResult{Data: data, ContentType: "image/png"}, nil
	}
	g, err := gif.DecodeAll(bytes.NewReader(src.data))
	if err != nil {
		return nil, ErrEmojiInvalid
	}
	out := &gif.GIF{Delay: g.Delay, LoopCount: g.LoopCount}
	var first *image.NRGBA
	walkGIFFrames(g, func(i int, canvas *image.NRGBA) {
		frame := src.emojiFrame(canvas, limit)
		if i == 0 {
			first = frame
			if len(g.Image) == 1 {
				return
			}
		}
		out.Image = append(out.Image, emojiPalette(frame))
		// Each output frame already contains the result of earlier disposals.
		out.Disposal = append(out.Disposal, gif.DisposalBackground)
	})
	still, err := emojiPNG(first)
	if err != nil {
		return nil, err
	}
	if len(g.Image) == 1 {
		return &TransformResult{Data: still, ContentType: "image/png"}, nil
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, out); err != nil {
		return nil, fmt.Errorf("encode emoji GIF: %w", err)
	}
	if buf.Len() > maxEmojiBytes {
		return nil, ErrEmojiOutputTooLarge
	}
	return &TransformResult{Data: buf.Bytes(), ContentType: "image/gif", StillPNG: still}, nil
}

// Keep exact colors for small palettes. If scaling or composition introduced
// too many colors, use a 6x6x6 cube with index zero reserved for transparency.
func emojiPalette(frame *image.NRGBA) *image.Paletted {
	var palette color.Palette
	if !frame.Opaque() {
		palette = color.Palette{color.Transparent}
	}
	dst := image.NewPaletted(frame.Bounds(), palette)
	indices := make(map[color.NRGBA]uint8)
	for i := range dst.Pix {
		p := frame.Pix[4*i : 4*i+4]
		if p[3] < 128 {
			continue
		}
		c := color.NRGBA{R: p[0], G: p[1], B: p[2], A: 255}
		index, ok := indices[c]
		if !ok {
			if len(dst.Palette) == 256 {
				return quantizeEmoji(frame)
			}
			index = uint8(len(dst.Palette))
			indices[c] = index
			dst.Palette = append(dst.Palette, c)
		}
		dst.Pix[i] = index
	}
	return dst
}

func quantizeEmoji(frame *image.NRGBA) *image.Paletted {
	palette := color.Palette{color.Transparent}
	for i := range 216 {
		palette = append(palette, color.RGBA{R: uint8(i / 36 * 51), G: uint8(i / 6 % 6 * 51), B: uint8(i % 6 * 51), A: 255})
	}
	dst := image.NewPaletted(frame.Bounds(), palette)
	level := func(v byte) byte { return byte((int(v) + 25) / 51) }
	for i := range dst.Pix {
		p := frame.Pix[4*i : 4*i+4]
		if p[3] >= 128 {
			dst.Pix[i] = 1 + 36*level(p[0]) + 6*level(p[1]) + level(p[2])
		}
	}
	return dst
}
