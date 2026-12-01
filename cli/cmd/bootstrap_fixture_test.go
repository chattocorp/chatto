//go:build bootstrap

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDevelopmentSeedFixtureLoads keeps the committed fixture and its photos valid.
func TestDevelopmentSeedFixtureLoads(t *testing.T) {
	path := filepath.Join("..", "..", "tools", "fixtures", "dev-seed", "seed.yaml")
	fixture, avatars, err := loadBootstrapFixture(path)
	require.NoError(t, err)
	require.NotEmpty(t, fixture.Users)
	require.NotEmpty(t, fixture.Rooms)
	for _, avatar := range fixture.ImagePaths() {
		require.NotEmpty(t, avatars[avatar], avatar)
	}
}

func TestLoadBootstrapFixtureReportsMissingAvatar(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seed.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`users:
  - login: maya
    display_name: Maya
    avatar: missing.jpg
`), 0o600))
	_, _, err := loadBootstrapFixture(path)
	require.ErrorContains(t, err, "missing.jpg")
}
