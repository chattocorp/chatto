// Package pictures owns profile-picture processing, the encrypted object
// store, uploads with their rate limit, and the durable cleanup of objects that
// are no longer current. The account aggregate owns the picture events.
package pictures

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	"github.com/chattocorp/chatto/authling/internal/accounts"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// MediaType is the media type of every processed picture.
const MediaType = accounts.PictureMediaType

const (
	// OutputSize is the maximum width and height of a processed picture.
	OutputSize = 512
	// MaxSourcePixels bounds the decoded size of an upload. Authling reads the
	// dimensions from the header before it decodes the pixels, so a small file
	// that declares a very large image (a decompression bomb) never allocates.
	MaxSourcePixels = 25_000_000
	// MaxSourceSide bounds each dimension separately, so a long, thin image
	// cannot pass the pixel limit with an extreme aspect ratio.
	MaxSourceSide = 10_000
	// jpegQuality balances size and quality for a 512 × 512 picture.
	jpegQuality = 85
	// maxConcurrentDecodes bounds the memory that decoding can use at the same
	// time. Each decode can allocate about 100 MB at MaxSourcePixels.
	maxConcurrentDecodes = 2
)

var (
	// ErrUnsupportedFormat indicates that an upload is not a JPEG, PNG, or WebP file.
	ErrUnsupportedFormat = errors.New("unsupported picture format")
	// ErrImageTooLarge indicates that the image dimensions exceed the decoder limits.
	ErrImageTooLarge = errors.New("picture dimensions are too large")
	// ErrInvalidImage indicates that an upload claims a supported format but
	// does not decode.
	ErrInvalidImage = errors.New("picture is not a valid image")
)

// decodeSlots limits concurrent decodes in this process.
var decodeSlots = make(chan struct{}, maxConcurrentDecodes)

type codec struct {
	decodeConfig func([]byte) (image.Config, error)
	decode       func([]byte) (image.Image, error)
}

// sniff selects a decoder from the file signature. It never uses the image
// package's global format registry, so another package that registers a
// format, such as GIF, cannot widen the accepted formats.
func sniff(data []byte) (codec, bool) {
	reader := func(fn func(*bytes.Reader) (image.Config, error)) func([]byte) (image.Config, error) {
		return func(b []byte) (image.Config, error) { return fn(bytes.NewReader(b)) }
	}
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return codec{
			decodeConfig: reader(func(r *bytes.Reader) (image.Config, error) { return jpeg.DecodeConfig(r) }),
			decode:       func(b []byte) (image.Image, error) { return jpeg.Decode(bytes.NewReader(b)) },
		}, true
	case len(data) >= 8 && bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")):
		return codec{
			decodeConfig: reader(func(r *bytes.Reader) (image.Config, error) { return png.DecodeConfig(r) }),
			decode:       func(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) },
		}, true
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return codec{
			decodeConfig: reader(func(r *bytes.Reader) (image.Config, error) { return webp.DecodeConfig(r) }),
			decode:       func(b []byte) (image.Image, error) { return webp.Decode(bytes.NewReader(b)) },
		}, true
	}
	return codec{}, false
}

// Process validates an untrusted upload and returns a new JPEG encoding. It
// crops the image to a centered square, scales it to at most OutputSize, and
// flattens transparency onto white. The new encoding contains no metadata
// from the upload, such as EXIF location data. Process waits for a decode slot
// and returns ctx.Err() if the context ends first.
func Process(ctx context.Context, data []byte) ([]byte, error) {
	codec, ok := sniff(data)
	if !ok {
		return nil, ErrUnsupportedFormat
	}
	config, err := codec.decodeConfig(data)
	if err != nil {
		return nil, ErrInvalidImage
	}
	if config.Width < 1 || config.Height < 1 {
		return nil, ErrInvalidImage
	}
	if config.Width > MaxSourceSide || config.Height > MaxSourceSide || int64(config.Width)*int64(config.Height) > MaxSourcePixels {
		return nil, ErrImageTooLarge
	}
	select {
	case decodeSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-decodeSlots }()
	source, err := codec.decode(data)
	if err != nil {
		return nil, ErrInvalidImage
	}
	bounds := source.Bounds()
	// The header and the decoded frame must agree; otherwise the limits above
	// did not apply to the pixels that were decoded.
	if bounds.Dx() != config.Width || bounds.Dy() != config.Height {
		return nil, ErrInvalidImage
	}
	side := min(bounds.Dx(), bounds.Dy())
	crop := image.Rect(0, 0, side, side).Add(bounds.Min).Add(image.Pt((bounds.Dx()-side)/2, (bounds.Dy()-side)/2))
	size := min(side, OutputSize)
	output := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(output, output.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(output, output.Bounds(), source, crop, draw.Over, nil)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, output, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("encode picture: %w", err)
	}
	return encoded.Bytes(), nil
}
