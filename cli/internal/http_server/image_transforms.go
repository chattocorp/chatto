package http_server

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/chattocorp/chatto/cli/internal/assets"
	"golang.org/x/sync/semaphore"
	"golang.org/x/sync/singleflight"
)

// maxConcurrentImageSources bounds source reads and buffered originals through
// the end of a transform. Two slots allow small transforms to run concurrently
// or one source to load while a large transform holds the pixel budget.
const maxConcurrentImageSources = 2

// imageTransforms limits concurrent on-demand image work in one process.
// A decoder holds all pixels of an image in memory, so a 40
// megapixel image needs approximately 160 MB. The limits are per process
// because memory is per process.
//
//   - Concurrent requests for the same derivative share one transform. Only
//     one of them reads the source.
//   - At most maxConcurrentImageSources operations read or hold source bytes.
//     Other operations wait before opening their source. A source slot stays
//     held while waiting for pixels and through the end of the transform.
//   - Transforms acquire a shared assets.MaxDecodedImagePixels budget before
//     decoding. Small images run concurrently. A large image waits until the
//     transforms in progress release their pixels, and transforms that start
//     to wait later wait behind it.
//
// These limits do not bound total bytes: encoded sources, decoded pixel
// formats, transform output, and buffers retained by callers vary in size.
// An animated GIF counts as at most
// assets.MaxDecodedImagePixels pixels, although its frames together can have
// more.
//
// The zero value is ready for use.
type imageTransforms struct {
	flight     singleflight.Group
	limitsOnce sync.Once
	sources    *semaphore.Weighted
	pixels     *semaphore.Weighted
}

var (
	// errTransformSourceNotFound marks a failure to open the source asset.
	errTransformSourceNotFound = errors.New("transform source not found")
	// errTransformSourceNotImage marks a source asset that is not an image.
	errTransformSourceNotImage = errors.New("transform source is not an image")
	// errTransformRequestEnded marks a failure after the context of the
	// request that did the work ended.
	errTransformRequestEnded = errors.New("transform request ended")
)

// do returns the transform result for key. If another request already
// transforms key, do waits for that result and does not call read. Otherwise,
// it waits for a source slot, calls read to get the source bytes, reserves pixels
// if decoding is necessary, and calls transform. Same-key followers do not hold
// source slots.
//
// The request that does the work uses its own context. If that context ends,
// one of the waiting requests whose context is still active does the work
// again with its own read. Other failures are shared with all waiting
// requests.
func (t *imageTransforms) do(
	ctx context.Context,
	key string,
	options *assets.TransformOptions,
	read func() ([]byte, error),
	transform func(*assets.ImageTransform) (*assets.TransformResult, error),
) (*assets.TransformResult, error) {
	run := func() (any, error) {
		result, err := t.run(ctx, options, read, transform)
		if err != nil && ctx.Err() != nil {
			return nil, fmt.Errorf("%w: %w", errTransformRequestEnded, err)
		}
		return result, err
	}
	for {
		result, err, _ := t.flight.Do(key, run)
		if err == nil {
			return result.(*assets.TransformResult), nil
		}
		if !errors.Is(err, errTransformRequestEnded) || ctx.Err() != nil {
			return nil, err
		}
	}
}

func (t *imageTransforms) run(
	ctx context.Context,
	options *assets.TransformOptions,
	read func() ([]byte, error),
	transform func(*assets.ImageTransform) (*assets.TransformResult, error),
) (*assets.TransformResult, error) {
	t.limitsOnce.Do(func() {
		t.sources = semaphore.NewWeighted(maxConcurrentImageSources)
		t.pixels = semaphore.NewWeighted(assets.MaxDecodedImagePixels)
	})
	if err := t.sources.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	defer t.sources.Release(1)

	data, err := read()
	if err != nil {
		return nil, err
	}
	src, err := assets.PrepareTransform(data, options)
	if err != nil {
		return nil, err
	}
	if weight := src.PixelWeight(); weight > 0 {
		if err := t.pixels.Acquire(ctx, weight); err != nil {
			return nil, err
		}
		defer t.pixels.Release(weight)
	}
	return transform(src)
}
