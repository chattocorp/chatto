package video

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// linkPreviewConversionTimeout bounds one link-preview GIF conversion. A
// link-preview GIF is at most linkpreview.MaxMediaSize bytes, so a normal
// conversion takes seconds.
const linkPreviewConversionTimeout = 5 * time.Minute

// ConvertLinkPreviewGIF converts a link-preview GIF to one looping, muted MP4
// at the largest height that attachment GIFs get, and returns its bytes. It
// implements core.LinkPreviewGIFConverter.
func (s *Service) ConvertLinkPreviewGIF(ctx context.Context, sourceID string, source io.Reader) ([]byte, error) {
	parentCtx := ctx
	ctx, cancel := context.WithTimeout(parentCtx, linkPreviewConversionTimeout)
	defer cancel()

	tmpDir, err := os.MkdirTemp(s.config.TempDir, "chatto-link-preview-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inputPath := filepath.Join(tmpDir, "input.gif")
	if err := writeBoundedFile(inputPath, source, linkpreview.MaxMediaSize); err != nil {
		return nil, err
	}
	probe, err := s.probe(ctx, inputPath, "image/gif")
	if err != nil || probe.Height == 0 || probe.VideoCodec != "gif" {
		return nil, &jobqueue.Failure{Category: "unprocessable", Permanent: true}
	}
	heights := selectVariantHeights(probe.Height)[:1]
	outputs := s.encodeVariants(ctx, sourceID, inputPath, tmpDir, heights, false, animationInputOptions(probe), false)
	if len(outputs) == 0 {
		if parentCtx.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, &jobqueue.Failure{Category: "timeout", Permanent: true}
		}
		return nil, errors.New("transcode link preview GIF failed")
	}
	data, err := os.ReadFile(outputs[0].path)
	if err != nil {
		return nil, fmt.Errorf("read link preview MP4: %w", err)
	}
	return data, nil
}

// writeBoundedFile copies at most limit bytes from source to path. It fails
// when source has more bytes.
func writeBoundedFile(path string, source io.Reader, limit int64) error {
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create input file: %w", err)
	}
	written, err := io.Copy(file, io.LimitReader(source, limit+1))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write input file: %w", err)
	}
	if written > limit {
		return &jobqueue.Failure{Category: "too_large", Permanent: true}
	}
	return nil
}
