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
	for _, avatar := range fixture.ImagePaths() {
		require.NotEmpty(t, avatars[avatar], avatar)
	}
	for _, room := range fixture.Rooms {
		if room.Name == "community-chat" {
			require.Equal(t, "Community Rooms", room.CommunityGroup)
			require.Contains(t, room.Members, "bob")
			return
		}
	}
	t.Fatal("development fixture is missing community-chat")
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
