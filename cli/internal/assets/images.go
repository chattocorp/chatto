package assets

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	_ "image/jpeg" // Register JPEG decoder
	_ "image/png"  // Register PNG decoder
	"io"

	"github.com/HugoSmits86/nativewebp"
	"github.com/disintegration/gift"
	"github.com/disintegration/imageorient"
	xdraw "golang.org/x/image/draw"
)

// Default values for asset processing
const (
	// DefaultMaxUploadSize is the default maximum size for uploaded files (25 MB).
	DefaultMaxUploadSize int64 = 25 * 1024 * 1024
	// MaxAvatarDim is the maximum dimension of the remote provider-avatar
	// preview preset.
	MaxAvatarDim = 256
	// MaxAvatarStoreDim is the maximum dimension of a stored avatar. Clients
	// get smaller sizes through signed transform URLs.
	MaxAvatarStoreDim = 512
	// MaxLogoDim is the maximum dimension for server logo images.
	MaxLogoDim = 512
	// DefaultTransformJPEGQuality is the JPEG quality used by transformed images
	// unless the caller selects a surface-specific quality (1-100).
	// 80 provides a good balance between file size and visual quality.
	DefaultTransformJPEGQuality = 80
	// MaxDecodedImageDimension and MaxDecodedImagePixels bound allocations made
	// by image decoders before images are resized for display.
	MaxDecodedImageDimension = 16_384
	MaxDecodedImagePixels    = 40_000_000
	// Bound the full canvas work across all animation frames.
	MaxAnimatedImageFrames           = 256
	MaxAnimatedImageCumulativePixels = 100_000_000
)

// Config holds configuration for asset processing.
type Config struct {
	// MaxUploadSize is the maximum size for uploaded files in bytes.
	MaxUploadSize int64
}

// DefaultConfig returns a Config with default values.
func DefaultConfig() Config {
	return Config{
		MaxUploadSize: DefaultMaxUploadSize,
	}
}

func readAndValidateImage(input io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(input, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read image: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("image exceeds maximum size of %d bytes", maxBytes)
	}
	if err := validateDecodedImageSize(data); err != nil {
		return nil, err
	}
	return data, nil
}

func validateDecodedImageSize(data []byte) error {
	_, err := InspectImage(bytes.NewReader(data))
	return err
}

var (
	errImageDimensions = errors.New("image exceeds supported dimensions")
	errAnimationLimit  = errors.New("animated image exceeds supported frame limits")
)

// ImageInfo describes an image from its headers, without its pixel data.
type ImageInfo struct {
	// Width and Height are the display dimensions after EXIF orientation.
	Width  int
	Height int
	// Format is the name of the decoder, for example "jpeg", "png", or "gif".
	Format string
	// Frames is the GIF frame count or the declared APNG count. Other formats report 0.
	Frames int
}

// InspectImage reads the image headers from r and applies the decoded-size
// limits. It does not decode pixel data, so its memory use does not increase
// with the image dimensions. It starts at the beginning of r and leaves the
// read position undefined.
//
// InspectImage does not prove that the pixel data is valid. A decoder that
// later reads the pixels can still fail.
func InspectImage(r io.ReadSeeker) (ImageInfo, error) {
	return inspectImage(r, true)
}

// InspectImageForVideo inspects headers like InspectImage, but does not apply
// the GIF frame-count and cumulative-pixel limits used by image decoders.
// Canvas and per-frame size limits still apply. It does not decode pixels or
// retain frames. Callers must bound the input bytes and send animated GIFs to
// the video processor, which applies its own processing time limit.
func InspectImageForVideo(r io.ReadSeeker) (ImageInfo, error) {
	return inspectImage(r, false)
}

func inspectImage(r io.ReadSeeker, enforceAnimationLimits bool) (ImageInfo, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return ImageInfo{}, fmt.Errorf("rewind image: %w", err)
	}
	config, format, err := imageorient.DecodeConfig(bufio.NewReader(r))
	if err != nil {
		return ImageInfo{}, fmt.Errorf("failed to decode image configuration: %w", err)
	}
	if format == "heic" {
		if err := validateHEICStill(r); err != nil {
			return ImageInfo{}, err
		}
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > MaxDecodedImageDimension || config.Height > MaxDecodedImageDimension {
		return ImageInfo{}, fmt.Errorf("%w: %dx%d", errImageDimensions, config.Width, config.Height)
	}
	pixels := int64(config.Width) * int64(config.Height)
	if pixels > MaxDecodedImagePixels {
		return ImageInfo{}, fmt.Errorf("%w: %d pixels, maximum %d", errImageDimensions, pixels, MaxDecodedImagePixels)
	}
	info := ImageInfo{Width: config.Width, Height: config.Height, Format: format}
	if format == "png" {
		info.Frames = pngAnimationFrames(r)
	}
	if format == "gif" {
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return ImageInfo{}, fmt.Errorf("rewind image: %w", err)
		}
		if info.Frames, err = inspectGIFFrames(r, enforceAnimationLimits); err != nil {
			return ImageInfo{}, err
		}
	}
	return info, nil
}

// pngAnimationFrames reads the declared frame count before the first IDAT.
// The PNG decoder only reads the default image. Neither passthrough nor
// conversion by ffmpeg retains the frames in the Go image decoder.
// Missing or invalid animation metadata leaves the default PNG image usable.
func pngAnimationFrames(input io.ReadSeeker) int {
	const afterIHDR = 8 + 12 + 13 // signature, chunk framing, IHDR payload
	if _, err := input.Seek(afterIHDR, io.SeekStart); err != nil {
		return 0
	}
	r := bufio.NewReader(input)
	var header [8]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return 0
		}
		size := binary.BigEndian.Uint32(header[:4])
		switch string(header[4:]) {
		case "IDAT", "IEND":
			return 0
		case "acTL":
			var control [12]byte // frame count, play count, CRC
			if size != 8 {
				return 0
			}
			if _, err := io.ReadFull(r, control[:]); err != nil {
				return 0
			}
			crc := crc32.Update(crc32.ChecksumIEEE(header[4:]), crc32.IEEETable, control[:8])
			if crc != binary.BigEndian.Uint32(control[8:]) {
				return 0
			}
			return int(binary.BigEndian.Uint32(control[:4]))
		}
		if _, err := io.CopyN(io.Discard, r, int64(size)+4); err != nil {
			return 0
		}
	}
}

// IsAnimatedWebP reports whether data is an extended WebP file with the
// animation flag set. The flags are the first byte of the VP8X chunk payload.
// The registered WebP decoder (golang.org/x/image/webp, through nativewebp)
// reads the canvas size of such a file but cannot decode its frames.
func IsAnimatedWebP(data []byte) bool {
	const animationFlag = 1 << 1
	return len(data) > 20 && string(data[12:16]) == "VP8X" && data[20]&animationFlag != 0
}

// inspectGIFFrames walks GIF block framing without decompressing image data,
// allowing size limits to be enforced before decoding. Video admission keeps
// canvas and per-frame limits but does not retain all frames in memory.
func inspectGIFFrames(input io.Reader, enforceAnimationLimits bool) (int, error) {
	r := bufio.NewReader(input)
	var header [13]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, fmt.Errorf("invalid GIF header")
	}
	if err := skipGIFColorTable(r, header[10]); err != nil {
		return 0, fmt.Errorf("invalid GIF color table")
	}

	frames := 0
	var cumulativePixels int64
	for {
		marker, err := r.ReadByte()
		if err != nil {
			return 0, io.ErrUnexpectedEOF
		}
		switch marker {
		case 0x3b: // trailer
			return frames, nil
		case 0x21: // extension
			if _, err := r.ReadByte(); err != nil { // label
				return 0, io.ErrUnexpectedEOF
			}
			if err := skipGIFSubBlocks(r); err != nil {
				return 0, fmt.Errorf("invalid GIF extension: %w", err)
			}
		case 0x2c: // image descriptor
			var descriptor [9]byte
			if _, err := io.ReadFull(r, descriptor[:]); err != nil {
				return 0, io.ErrUnexpectedEOF
			}
			width := int(binary.LittleEndian.Uint16(descriptor[4:6]))
			height := int(binary.LittleEndian.Uint16(descriptor[6:8]))
			if width <= 0 || height <= 0 || width > MaxDecodedImageDimension || height > MaxDecodedImageDimension {
				return 0, fmt.Errorf("GIF frame dimensions %dx%d exceed the supported limit", width, height)
			}
			framePixels := int64(width) * int64(height)
			if framePixels > MaxDecodedImagePixels {
				return 0, fmt.Errorf("GIF frame contains %d pixels, exceeding the supported limit of %d", framePixels, MaxDecodedImagePixels)
			}
			frames++
			cumulativePixels += framePixels
			if enforceAnimationLimits && (frames > MaxAnimatedImageFrames || cumulativePixels > MaxAnimatedImageCumulativePixels) {
				return 0, errAnimationLimit
			}
			if err := skipGIFColorTable(r, descriptor[8]); err != nil {
				return 0, io.ErrUnexpectedEOF
			}
			if _, err := r.ReadByte(); err != nil { // LZW minimum code size
				return 0, io.ErrUnexpectedEOF
			}
			if err := skipGIFSubBlocks(r); err != nil {
				return 0, fmt.Errorf("invalid GIF image data: %w", err)
			}
		default:
			return 0, fmt.Errorf("invalid GIF block marker 0x%x", marker)
		}
	}
}

// skipGIFColorTable skips the color table that the packed field declares.
func skipGIFColorTable(r *bufio.Reader, packed byte) error {
	if packed&0x80 == 0 {
		return nil
	}
	_, err := r.Discard(3 * (1 << ((packed & 0x07) + 1)))
	return err
}

// skipGIFSubBlocks skips a chain of data sub-blocks, including its terminator.
func skipGIFSubBlocks(r *bufio.Reader) error {
	for {
		size, err := r.ReadByte()
		if err != nil {
			return io.ErrUnexpectedEOF
		}
		if size == 0 {
			return nil
		}
		if _, err := r.Discard(int(size)); err != nil {
			return io.ErrUnexpectedEOF
		}
	}
}

func decodeBoundedImage(input io.Reader, cfg Config) (image.Image, error) {
	data, err := readAndValidateImage(input, cfg.MaxUploadSize)
	if err != nil {
		return nil, err
	}
	img, _, err := imageorient.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}
	return img, nil
}

// FitMode defines how an image should be fitted within the target dimensions.
type FitMode string

const (
	// FitContain fits the image within bounds while preserving aspect ratio.
	// The entire image will be visible, with possible letterboxing.
	FitContain FitMode = "contain"

	// FitCover fills the entire bounds while preserving aspect ratio.
	// The image is center-cropped if necessary.
	FitCover FitMode = "cover"

	// FitExact stretches the image to exactly match the target dimensions.
	// This may distort the image if the aspect ratio differs.
	FitExact FitMode = "exact"
)

// TransformResult is shared by concurrent requests. Callers must not modify Data.
type TransformResult struct {
	// StillPNG is the first displayed frame of an animated custom emoji.
	StillPNG    []byte
	Data        []byte
	ContentType string
	// Original means Data aliases the source. Apply the original file's response
	// policy and do not cache it as a derivative.
	Original bool
}

// TransformOptions controls image derivative encoding.
type TransformOptions struct {
	// Emoji selects the server emoji upload limits and PNG/GIF encoding.
	// Use FitContain with a square target up to MaxEmojiDim.
	Emoji *EmojiOptions
	// JPEGQuality is used for opaque static images outside the emoji profile. It must be between 1 and 100.
	JPEGQuality int
	// PreserveAPNG lets attachment previews return the original animation.
	PreserveAPNG bool
}

// DetectImageContentType returns the MIME type of image data based on magic bytes.
// Returns "image/jpeg" for JPEG, "image/webp" for WebP, "image/gif" for GIF,
// "image/png" for PNG, or "application/octet-stream" if unrecognized.
func DetectImageContentType(data []byte) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case len(data) >= 3 && string(data[0:3]) == "GIF":
		return "image/gif"
	case len(data) >= 4 && data[0] == 0x89 && string(data[1:4]) == "PNG":
		return "image/png"
	default:
		return "application/octet-stream"
	}
}

// ProcessAvatarImageWithConfig reads an image from the input reader, resizes it to fit
// within MaxAvatarStoreDim x MaxAvatarStoreDim while maintaining aspect ratio, and
// encodes it as WebP. Returns an error if the input exceeds cfg.MaxUploadSize.
func ProcessAvatarImageWithConfig(input io.Reader, cfg Config) (io.Reader, error) {
	return ProcessAvatarImageToDim(input, cfg, MaxAvatarStoreDim)
}

// ProcessAvatarImageToDim works like ProcessAvatarImageWithConfig, but fits the
// image within maxDim x maxDim. Callers with a byte budget, such as the
// development seed, use a smaller dimension.
func ProcessAvatarImageToDim(input io.Reader, cfg Config, maxDim int) (io.Reader, error) {
	// Limit input size to prevent memory exhaustion
	img, err := decodeBoundedImage(input, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}

	// Resize if necessary
	resized := resizeToFit(img, maxDim, maxDim)

	// Encode to WebP (lossless)
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, resized, nil); err != nil {
		return nil, fmt.Errorf("failed to encode to webp: %w", err)
	}

	return bytes.NewReader(buf.Bytes()), nil
}

// ProcessLogoImageWithConfig reads an image from the input reader, resizes it to fit
// within MaxLogoDim x MaxLogoDim while maintaining aspect ratio, and
// encodes it as WebP. Returns an error if the input exceeds cfg.MaxUploadSize.
func ProcessLogoImageWithConfig(input io.Reader, cfg Config) (io.Reader, error) {
	// Limit input size to prevent memory exhaustion
	img, err := decodeBoundedImage(input, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}

	// Resize if necessary
	resized := resizeToFit(img, MaxLogoDim, MaxLogoDim)

	// Encode to WebP (lossless)
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, resized, nil); err != nil {
		return nil, fmt.Errorf("failed to encode to webp: %w", err)
	}

	return bytes.NewReader(buf.Bytes()), nil
}

// MaxLinkPreviewWidth is the maximum width for link preview OG images.
// Standard OG images are 1200x630; we preserve that resolution for sharp display on 2x screens.
const MaxLinkPreviewWidth = 1200

// MaxLinkPreviewHeight is the maximum height for link preview OG images.
const MaxLinkPreviewHeight = 630

// ProcessLinkPreviewImageWithConfig reads an image from the input reader, resizes it to fit
// within MaxLinkPreviewWidth x MaxLinkPreviewHeight while maintaining aspect ratio, and
// encodes it as WebP. Returns an error if the input exceeds cfg.MaxUploadSize.
func ProcessLinkPreviewImageWithConfig(input io.Reader, cfg Config) (io.Reader, error) {
	// Limit input size to prevent memory exhaustion
	img, err := decodeBoundedImage(input, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}

	// Resize if necessary
	resized := resizeToFit(img, MaxLinkPreviewWidth, MaxLinkPreviewHeight)

	// Encode to WebP (lossless)
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, resized, nil); err != nil {
		return nil, fmt.Errorf("failed to encode to webp: %w", err)
	}

	return bytes.NewReader(buf.Bytes()), nil
}

// ProcessLinkPreviewPoster encodes the first frame of data as a still WebP
// image within MaxLinkPreviewWidth x MaxLinkPreviewHeight. Callers must bound
// the input bytes and check data with InspectImageForVideo first. The GIF
// decoder reads only the first frame, so the GIF frame-count and
// cumulative-pixel limits of InspectImage do not apply here.
func ProcessLinkPreviewPoster(data []byte) ([]byte, error) {
	img, _, err := imageorient.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, resizeToFit(img, MaxLinkPreviewWidth, MaxLinkPreviewHeight), nil); err != nil {
		return nil, fmt.Errorf("failed to encode to webp: %w", err)
	}
	return buf.Bytes(), nil
}

// resizeToFit resizes an image to fit within the specified maximum width and height
// while maintaining aspect ratio. If the image is already smaller, it's returned as-is.
func resizeToFit(img image.Image, maxWidth, maxHeight int) image.Image {
	bounds := img.Bounds()
	srcWidth := bounds.Dx()
	srcHeight := bounds.Dy()

	// If image is already within bounds, return as-is
	if srcWidth <= maxWidth && srcHeight <= maxHeight {
		return img
	}

	// Calculate the scaling factor to fit within bounds
	widthRatio := float64(maxWidth) / float64(srcWidth)
	heightRatio := float64(maxHeight) / float64(srcHeight)
	ratio := widthRatio
	if heightRatio < widthRatio {
		ratio = heightRatio
	}

	// Calculate new dimensions
	newWidth := int(float64(srcWidth) * ratio)
	newHeight := int(float64(srcHeight) * ratio)

	// Create destination image
	dst := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))

	// Use high-quality CatmullRom interpolation for resizing
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)

	return dst
}

// hasTransparency checks if an image contains any non-opaque pixels.
func hasTransparency(img image.Image) bool {
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a < 0xffff {
				return true
			}
		}
	}
	return false
}

// ImageTransform binds the validated headers to the source used for decoding.
type ImageTransform struct {
	emoji            *EmojiOptions
	emojiOrientation gift.Filter
	data             []byte
	info             ImageInfo
	quality          int
	originalType     string
}

// PrepareTransform checks image limits before the caller reserves decoder
// capacity. The caller must keep data unchanged. Nil options use default encoding.
func PrepareTransform(data []byte, options *TransformOptions) (*ImageTransform, error) {
	if options == nil {
		options = &TransformOptions{JPEGQuality: DefaultTransformJPEGQuality}
	}
	if options.Emoji != nil {
		return prepareEmoji(data, *options.Emoji)
	}
	if options.JPEGQuality < 1 || options.JPEGQuality > 100 {
		return nil, fmt.Errorf("invalid JPEG quality: %d", options.JPEGQuality)
	}
	info, err := InspectImage(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	src := &ImageTransform{data: data, info: info, quality: options.JPEGQuality}
	if options.PreserveAPNG && info.Format == "png" && info.Frames > 1 {
		src.originalType = "image/apng"
	}
	return src, nil
}

// PixelWeight counts the canvas of each decoded GIF frame, capped at the
// per-process budget. Returning the original needs no decoder capacity.
func (src *ImageTransform) PixelWeight() int64 {
	if src.originalType != "" {
		return 0
	}
	frames := 1
	if src.info.Format == "gif" && src.info.Frames > 1 {
		frames = src.info.Frames
	}
	return min(int64(src.info.Width)*int64(src.info.Height)*int64(frames), MaxDecodedImagePixels)
}

// Transform encodes custom emoji as PNG or animated GIF. For other images
// it returns the original animation when requested, lossless WebP
// for animated GIFs and transparent images, or JPEG for opaque stills.
func (src *ImageTransform) Transform(width, height int, fit FitMode) (*TransformResult, error) {
	if src.emoji != nil {
		if fit != FitContain || width != height || width < 1 || width > MaxEmojiDim {
			return nil, fmt.Errorf("invalid emoji output dimensions or fit")
		}
		return src.renderEmoji(width)
	}
	if src.originalType != "" {
		return &TransformResult{Data: src.data, ContentType: src.originalType, Original: true}, nil
	}
	if src.info.Format == "gif" && src.info.Frames > 1 {
		return transformAnimatedGIF(src.data, width, height, fit)
	}

	// Decode the input image (applies EXIF orientation)
	img, _, err := imageorient.Decode(bytes.NewReader(src.data))
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}

	var transformed image.Image

	switch fit {
	case FitContain:
		// Fit within bounds, preserve aspect ratio (same as resizeToFit)
		transformed = resizeToFit(img, width, height)

	case FitCover:
		// Fill bounds and center-crop excess
		transformed = resizeToCover(img, width, height)

	case FitExact:
		// Stretch to exact dimensions
		transformed = resizeToExact(img, width, height)

	default:
		return nil, fmt.Errorf("invalid fit mode: %s", fit)
	}

	// Encode to WebP if the image has transparency (JPEG doesn't support alpha),
	// otherwise use JPEG for smaller file sizes.
	var buf bytes.Buffer
	if hasTransparency(transformed) {
		if err := nativewebp.Encode(&buf, transformed, nil); err != nil {
			return nil, fmt.Errorf("failed to encode to webp: %w", err)
		}
		return &TransformResult{
			Data:        buf.Bytes(),
			ContentType: "image/webp",
		}, nil
	}

	if err := jpeg.Encode(&buf, transformed, &jpeg.Options{Quality: src.quality}); err != nil {
		return nil, fmt.Errorf("failed to encode to jpeg: %w", err)
	}

	return &TransformResult{
		Data:        buf.Bytes(),
		ContentType: "image/jpeg",
	}, nil
}

// transformAnimatedGIF converts an animated GIF to animated WebP with proper
// frame compositing. GIF frames can be partial sub-rectangles with disposal
// methods that control how the canvas is updated between frames. This function
// composites frames correctly onto a running canvas before resizing, avoiding
// the palette destruction and compositing bugs inherent in frame-by-frame GIF
// resizing.
func transformAnimatedGIF(data []byte, width, height int, fit FitMode) (*TransformResult, error) {
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to decode animated GIF: %w", err)
	}

	if len(g.Image) == 0 {
		return nil, fmt.Errorf("GIF has no frames")
	}
	if len(g.Image) > MaxAnimatedImageFrames {
		return nil, fmt.Errorf("animated image has %d frames, exceeding the supported limit of %d", len(g.Image), MaxAnimatedImageFrames)
	}

	// Use Config dimensions (the logical canvas size), not first frame bounds
	// which may be a sub-rectangle.
	canvasWidth := g.Config.Width
	canvasHeight := g.Config.Height
	if canvasWidth == 0 || canvasHeight == 0 {
		canvasWidth = g.Image[0].Bounds().Max.X
		canvasHeight = g.Image[0].Bounds().Max.Y
	}
	if int64(canvasWidth)*int64(canvasHeight)*int64(len(g.Image)) > MaxAnimatedImageCumulativePixels {
		return nil, fmt.Errorf("animated image exceeds the cumulative pixel limit of %d", MaxAnimatedImageCumulativePixels)
	}

	// Calculate target dimensions
	var newWidth, newHeight int
	switch fit {
	case FitContain:
		if canvasWidth <= width && canvasHeight <= height {
			newWidth, newHeight = canvasWidth, canvasHeight
		} else {
			widthRatio := float64(width) / float64(canvasWidth)
			heightRatio := float64(height) / float64(canvasHeight)
			ratio := widthRatio
			if heightRatio < widthRatio {
				ratio = heightRatio
			}
			newWidth = int(float64(canvasWidth) * ratio)
			newHeight = int(float64(canvasHeight) * ratio)
		}
	case FitCover, FitExact:
		newWidth, newHeight = width, height
	default:
		return nil, fmt.Errorf("invalid fit mode: %s", fit)
	}

	// Scale each frame before the compositor reuses its canvas.
	webpFrames := make([]image.Image, len(g.Image))
	walkGIFFrames(g, func(i int, canvas *image.NRGBA) {
		dst := image.NewNRGBA(image.Rect(0, 0, newWidth, newHeight))
		if dst.Bounds() == canvas.Bounds() {
			copy(dst.Pix, canvas.Pix)
		} else {
			xdraw.CatmullRom.Scale(dst, dst.Bounds(), canvas, canvas.Bounds(), xdraw.Src, nil)
		}
		webpFrames[i] = dst
	})

	// Convert GIF timing and loop semantics to WebP
	durations := make([]uint, len(g.Image))
	disposals := make([]uint, len(g.Image))
	for i := range g.Image {
		delay := 0
		if i < len(g.Delay) {
			delay = g.Delay[i]
		}
		durations[i] = uint(delay) * 10 // centiseconds → milliseconds
		disposals[i] = 0                // keep — compositing already resolved
	}

	ani := &nativewebp.Animation{
		Images:          webpFrames,
		Durations:       durations,
		Disposals:       disposals,
		LoopCount:       convertGIFLoopCount(g.LoopCount),
		BackgroundColor: 0, // transparent
	}

	var buf bytes.Buffer
	if err := nativewebp.EncodeAll(&buf, ani, nil); err != nil {
		return nil, fmt.Errorf("failed to encode animated WebP: %w", err)
	}

	return &TransformResult{
		Data:        buf.Bytes(),
		ContentType: "image/webp",
	}, nil
}

// walkGIFFrames calls visit after drawing each frame and before its disposal.
// The canvas is borrowed. The visitor must not modify or retain it.
func walkGIFFrames(g *gif.GIF, visit func(int, *image.NRGBA)) {
	canvasWidth := g.Config.Width
	canvasHeight := g.Config.Height
	if canvasWidth == 0 || canvasHeight == 0 {
		canvasWidth = g.Image[0].Bounds().Max.X
		canvasHeight = g.Image[0].Bounds().Max.Y
	}

	canvas := image.NewNRGBA(image.Rect(0, 0, canvasWidth, canvasHeight))
	var previous *image.NRGBA

	for i, frame := range g.Image {
		disposal := byte(0)
		if g.Disposal != nil && i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}

		// For DisposalPrevious, snapshot canvas BEFORE drawing this frame
		if disposal == gif.DisposalPrevious {
			if previous == nil {
				previous = image.NewNRGBA(canvas.Bounds())
			}
			copy(previous.Pix, canvas.Pix)
		}

		// Draw frame onto canvas (Over respects GIF transparent index)
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)

		visit(i, canvas)

		// Apply disposal for the next frame
		switch disposal {
		case gif.DisposalBackground:
			// Clear the frame's rectangle to transparent
			draw.Draw(canvas, frame.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			// Restore canvas from snapshot taken before this frame
			copy(canvas.Pix, previous.Pix)
			// DisposalNone (0x01) and unspecified (0x00): leave canvas as-is
		}
	}
}

// convertGIFLoopCount converts a GIF loop count to a WebP loop count.
// GIF: 0=forever, -1=once, N=play N+1 times.
// WebP: 0=infinite, N=play N times.
func convertGIFLoopCount(gifLoop int) uint16 {
	switch {
	case gifLoop == 0:
		return 0 // infinite
	case gifLoop < 0:
		return 1 // play once
	default:
		n := min(gifLoop+1, 65535)
		return uint16(n)
	}
}

// resizeToCover resizes and crops an image to fill the target dimensions while
// preserving aspect ratio. The image is center-cropped if necessary.
func resizeToCover(img image.Image, targetWidth, targetHeight int) image.Image {
	bounds := img.Bounds()
	srcWidth := bounds.Dx()
	srcHeight := bounds.Dy()

	// Calculate the scaling factor to cover the entire target area
	widthRatio := float64(targetWidth) / float64(srcWidth)
	heightRatio := float64(targetHeight) / float64(srcHeight)
	ratio := widthRatio
	if heightRatio > widthRatio {
		ratio = heightRatio
	}

	// Calculate scaled dimensions (will be >= target dimensions)
	scaledWidth := int(float64(srcWidth) * ratio)
	scaledHeight := int(float64(srcHeight) * ratio)

	// Create intermediate scaled image
	scaled := image.NewRGBA(image.Rect(0, 0, scaledWidth, scaledHeight))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), img, bounds, xdraw.Over, nil)

	// Calculate crop offset to center the image
	cropX := (scaledWidth - targetWidth) / 2
	cropY := (scaledHeight - targetHeight) / 2

	// Create destination image with target dimensions
	dst := image.NewRGBA(image.Rect(0, 0, targetWidth, targetHeight))

	// Copy the center portion
	draw.Draw(
		dst,
		dst.Bounds(),
		scaled,
		image.Point{X: cropX, Y: cropY},
		draw.Src,
	)

	return dst
}

// resizeToExact stretches an image to exactly match the target dimensions,
// potentially distorting the aspect ratio.
func resizeToExact(img image.Image, targetWidth, targetHeight int) image.Image {
	bounds := img.Bounds()

	// Create destination image with exact target dimensions
	dst := image.NewRGBA(image.Rect(0, 0, targetWidth, targetHeight))

	// Scale to exact dimensions using CatmullRom interpolation
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)

	return dst
}
