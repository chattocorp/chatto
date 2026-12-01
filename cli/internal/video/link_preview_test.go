package video

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"io"
	"os/exec"
	"strings"
	"testing"

	"github.com/charmbracelet/log"
	"github.com/stretchr/testify/require"

	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

func newFFmpegTestService(t *testing.T) *Service {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe is not installed")
	}
	return &Service{ffmpegPath: ffmpeg, ffprobePath: ffprobe, logger: log.New(io.Discard)}
}

func TestConvertLinkPreviewGIF(t *testing.T) {
	service := newFFmpegTestService(t)
	palette := color.Palette{color.Black, color.White}
	animation := &gif.GIF{}
	for i := range 4 {
		frame := image.NewPaletted(image.Rect(0, 0, 32, 24), palette)
		frame.SetColorIndex(i, i, 1)
		animation.Image = append(animation.Image, frame)
		animation.Delay = append(animation.Delay, 10)
	}
	var source bytes.Buffer
	require.NoError(t, gif.EncodeAll(&source, animation))

	video, err := service.ConvertLinkPreviewGIF(context.Background(), "Asource", &source)
	require.NoError(t, err)
	require.Greater(t, len(video), 8)
	require.Equal(t, "ftyp", string(video[4:8]), "the output is an MP4 file")
}

func TestConvertLinkPreviewGIFRejectsOtherContent(t *testing.T) {
	service := newFFmpegTestService(t)

	_, err := service.ConvertLinkPreviewGIF(context.Background(), "Asource", strings.NewReader("not a GIF"))
	var failure *jobqueue.Failure
	require.True(t, errors.As(err, &failure))
	require.True(t, failure.Permanent)
}
