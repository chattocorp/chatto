//go:build bootstrap

package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/charmbracelet/log"
	"gopkg.in/yaml.v3"

	"github.com/chattocorp/chatto/cli/internal/core"
)

// maxBootstrapFixtureImageBytes bounds one source image before image processing.
const maxBootstrapFixtureImageBytes = 4 << 20

// loadBootstrapFixture reads a seed fixture and the image files it names.
// Image paths are relative to the fixture file.
func loadBootstrapFixture(path string) (*core.SeedFixture, map[string][]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	var fixture core.SeedFixture
	if err := yaml.Unmarshal(data, &fixture); err != nil {
		return nil, nil, fmt.Errorf("parse fixture: %w", err)
	}
	if err := fixture.Validate(); err != nil {
		return nil, nil, err
	}
	images := map[string][]byte{}
	for _, image := range fixture.ImagePaths() {
		if images[image] != nil {
			continue
		}
		file := filepath.Join(filepath.Dir(path), image)
		info, err := os.Stat(file)
		if err != nil {
			return nil, nil, fmt.Errorf("image %q: %w", image, err)
		}
		if info.Size() > maxBootstrapFixtureImageBytes {
			return nil, nil, fmt.Errorf("image %q exceeds %d bytes", image, maxBootstrapFixtureImageBytes)
		}
		if images[image], err = os.ReadFile(file); err != nil {
			return nil, nil, fmt.Errorf("image %q: %w", image, err)
		}
	}
	return &fixture, images, nil
}

// applyBootstrapFixture applies the configured seed fixture once. Errors are
// logged, not fatal, so a broken fixture never blocks a development server.
func applyBootstrapFixture(ctx context.Context, logger *log.Logger, c *core.ChattoCore, path string) {
	if path == "" {
		return
	}
	fixture, images, err := loadBootstrapFixture(path)
	if err != nil {
		logger.Error("Could not load [bootstrap] fixture", "path", path, "error", err)
		return
	}
	started := time.Now()
	applied, err := c.ApplySeedFixture(ctx, fixture, images, started)
	switch {
	case err != nil:
		logger.Error("Applying [bootstrap] fixture failed; earlier fixture writes remain", "error", err)
	case applied:
		logger.Info("Applied [bootstrap] fixture", "users", len(fixture.Users), "rooms", len(fixture.Rooms),
			"duration", time.Since(started).Round(time.Millisecond))
	default:
		logger.Debug("[bootstrap] fixture already applied")
	}
}
