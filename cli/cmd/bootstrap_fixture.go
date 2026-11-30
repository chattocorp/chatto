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

// maxBootstrapFixtureAvatarBytes bounds one source photo before avatar processing.
const maxBootstrapFixtureAvatarBytes = 4 << 20

// loadBootstrapFixture reads a seed fixture and the avatar files it names.
// Avatar paths are relative to the fixture file.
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
	avatars := map[string][]byte{}
	for _, user := range fixture.Users {
		if user.Avatar == "" || avatars[user.Avatar] != nil {
			continue
		}
		file := filepath.Join(filepath.Dir(path), user.Avatar)
		info, err := os.Stat(file)
		if err != nil {
			return nil, nil, fmt.Errorf("avatar for %q: %w", user.Login, err)
		}
		if info.Size() > maxBootstrapFixtureAvatarBytes {
			return nil, nil, fmt.Errorf("avatar for %q exceeds %d bytes", user.Login, maxBootstrapFixtureAvatarBytes)
		}
		if avatars[user.Avatar], err = os.ReadFile(file); err != nil {
			return nil, nil, fmt.Errorf("avatar for %q: %w", user.Login, err)
		}
	}
	return &fixture, avatars, nil
}

// applyBootstrapFixture applies the configured seed fixture once. Errors are
// logged, not fatal, so a broken fixture never blocks a development server.
func applyBootstrapFixture(ctx context.Context, logger *log.Logger, c *core.ChattoCore, path string) {
	if path == "" {
		return
	}
	fixture, avatars, err := loadBootstrapFixture(path)
	if err != nil {
		logger.Error("Could not load [bootstrap] fixture", "path", path, "error", err)
		return
	}
	started := time.Now()
	applied, err := c.ApplySeedFixture(ctx, fixture, avatars, started)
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
