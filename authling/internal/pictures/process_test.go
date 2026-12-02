package pictures

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
)

// twoColor is a landscape image: red sides and a blue center square.
func twoColor(width, height int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			c := color.NRGBA{R: 200, G: 30, B: 30, A: 255}
			if x >= (width-height)/2 && x < (width+height)/2 {
				c = color.NRGBA{R: 30, G: 30, B: 200, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// decodeOutput checks that the output is a square JPEG and returns it.
func decodeOutput(t *testing.T, data []byte, size int) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("output is not a JPEG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
		t.Fatalf("output size = %v, want %d", b, size)
	}
	return img
}

// isBlue reports whether a pixel is near the blue center color.
func isBlue(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return b>>8 > 150 && r>>8 < 80 && g>>8 < 80
}

func TestProcessCropsCenterSquareForEachFormat(t *testing.T) {
	webpData, err := os.ReadFile("testdata/landscape.webp")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"png":  encodePNG(t, twoColor(60, 30)),
		"jpeg": encodeJPEG(t, twoColor(60, 30)),
		"webp": webpData,
	} {
		t.Run(name, func(t *testing.T) {
			out, err := Process(context.Background(), data)
			if err != nil {
				t.Fatal(err)
			}
			img := decodeOutput(t, out, 30)
			// The centered crop keeps only the blue square.
			for _, p := range []image.Point{{5, 5}, {24, 5}, {5, 24}, {24, 24}, {15, 15}} {
				if !isBlue(img.At(p.X, p.Y)) {
					t.Fatalf("pixel %v = %v, want the blue center", p, img.At(p.X, p.Y))
				}
			}
		})
	}
}

func TestProcessScalesLargeImagesDown(t *testing.T) {
	out, err := Process(context.Background(), encodePNG(t, twoColor(1500, 1000)))
	if err != nil {
		t.Fatal(err)
	}
	decodeOutput(t, out, OutputSize)
}

func TestProcessFlattensTransparencyOntoWhite(t *testing.T) {
	out, err := Process(context.Background(), encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 8, 8))))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := decodeOutput(t, out, 8).At(4, 4).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("transparent pixel = %d %d %d, want white", r>>8, g>>8, b>>8)
	}
}

func TestProcessStripsMetadata(t *testing.T) {
	source := encodeJPEG(t, twoColor(40, 40))
	secret := []byte("GPS-LATITUDE-52.5200-SECRET")
	exif := append([]byte("Exif\x00\x00"), secret...)
	segment := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(segment[2:], uint16(len(exif)+2))
	segment = append(segment, exif...)
	// Insert the APP1 (EXIF) segment directly after the SOI marker.
	withExif := append(append(append([]byte{}, source[:2]...), segment...), source[2:]...)
	if _, err := jpeg.Decode(bytes.NewReader(withExif)); err != nil {
		t.Fatalf("fixture with EXIF does not decode: %v", err)
	}
	out, err := Process(context.Background(), withExif)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, secret) || bytes.Contains(out, []byte("Exif")) {
		t.Fatal("output keeps EXIF metadata")
	}
	// A PNG text chunk is also dropped.
	pngData := encodePNG(t, twoColor(20, 20))
	text := pngChunk("tEXt", append([]byte("Comment\x00"), secret...))
	withText := append(append(append([]byte{}, pngData[:33]...), text...), pngData[33:]...)
	out, err = Process(context.Background(), withText)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, secret) {
		t.Fatal("output keeps PNG text metadata")
	}
}

func pngChunk(kind string, data []byte) []byte {
	chunk := make([]byte, 8, 12+len(data))
	binary.BigEndian.PutUint32(chunk[:4], uint32(len(data)))
	copy(chunk[4:8], kind)
	chunk = append(chunk, data...)
	return binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
}

// withPNGDimensions rewrites the IHDR dimensions and checksum of a PNG.
func withPNGDimensions(data []byte, width, height uint32) []byte {
	out := append([]byte(nil), data...)
	binary.BigEndian.PutUint32(out[16:20], width)
	binary.BigEndian.PutUint32(out[20:24], height)
	binary.BigEndian.PutUint32(out[29:33], crc32.ChecksumIEEE(out[12:29]))
	return out
}

// withJPEGDimensions rewrites the dimensions of the first SOF0 segment.
func withJPEGDimensions(t *testing.T, data []byte, width, height uint16) []byte {
	t.Helper()
	out := append([]byte(nil), data...)
	index := bytes.Index(out, []byte{0xFF, 0xC0})
	if index < 0 {
		t.Fatal("no SOF0 marker")
	}
	binary.BigEndian.PutUint16(out[index+5:], height)
	binary.BigEndian.PutUint16(out[index+7:], width)
	return out
}

func TestProcessRejectsDecompressionBombsBeforeDecoding(t *testing.T) {
	small := encodePNG(t, twoColor(4, 4))
	for name, data := range map[string][]byte{
		"png pixel count": withPNGDimensions(small, 6000, 6000),
		"png wide":        withPNGDimensions(small, MaxSourceSide+1, 1),
		"png huge":        withPNGDimensions(small, 100000, 100000),
		"jpeg huge":       withJPEGDimensions(t, encodeJPEG(t, twoColor(8, 8)), 60000, 60000),
	} {
		t.Run(name, func(t *testing.T) {
			if len(data) > 4096 {
				t.Fatalf("fixture is %d bytes, want a small file", len(data))
			}
			if _, err := Process(context.Background(), data); !errors.Is(err, ErrImageTooLarge) {
				t.Fatalf("error = %v, want ErrImageTooLarge", err)
			}
		})
	}
}

func TestProcessRejectsUnsupportedAndInvalidFiles(t *testing.T) {
	var gifData bytes.Buffer
	if err := gif.Encode(&gifData, twoColor(4, 4), nil); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"empty":        {nil, ErrUnsupportedFormat},
		"gif":          {gifData.Bytes(), ErrUnsupportedFormat},
		"svg":          {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), ErrUnsupportedFormat},
		"html":         {[]byte("<html><body>hi</body></html>"), ErrUnsupportedFormat},
		"truncated":    {encodePNG(t, twoColor(20, 20))[:60], ErrInvalidImage},
		"bad header":   {[]byte("\x89PNG\r\n\x1a\nnot a png"), ErrInvalidImage},
		"jpeg garbage": {[]byte{0xFF, 0xD8, 0xFF, 0x00, 0x01, 0x02}, ErrInvalidImage},
		"webp garbage": {[]byte("RIFF\x10\x00\x00\x00WEBPVP8 garbage"), ErrInvalidImage},
		// The header says 8 × 8 but the scan data is for a different size.
		"jpeg mismatch": {withJPEGDimensions(t, encodeJPEG(t, twoColor(8, 8)), 2000, 2000), ErrInvalidImage},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Process(context.Background(), tc.data); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestProcessStopsWaitingWhenContextEnds(t *testing.T) {
	for range maxConcurrentDecodes {
		decodeSlots <- struct{}{}
	}
	defer func() {
		for range maxConcurrentDecodes {
			<-decodeSlots
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Process(ctx, encodePNG(t, twoColor(4, 4))); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
