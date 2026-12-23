package cmd

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/interchange"
	"github.com/stretchr/testify/require"
)

func TestImportProgressGroupedCheckpoints(t *testing.T) {
	p, err := openImportProgress(filepath.Join(t.TempDir(), "progress"), "binding")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, p.file.Close()) })
	for i := range importProgressSyncEvery - 1 {
		require.NoError(t, p.putReplayable(fmt.Sprint(i), "result"))
	}
	require.Equal(t, importProgressSyncEvery-1, p.unsynced)
	require.NoError(t, p.putReplayable("last", "result"))
	require.Zero(t, p.unsynced)
	require.NoError(t, p.putReplayable("next", "result"))
	require.NoError(t, p.put("complete", "true"))
	require.Zero(t, p.unsynced, "completion must sync all preceding results")
}

func TestImportProgressCrashRecoveryAndLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress")
	p, err := openImportProgress(path, "binding-a")
	require.NoError(t, err)
	require.NoError(t, p.put("operation", "result"))
	key := p.operation("next")
	_, err = openImportProgress(path, "binding-a")
	require.ErrorContains(t, err, "in use")
	_, err = p.file.WriteString(`{"key":"unfinished`)
	require.NoError(t, err)
	require.NoError(t, p.file.Close())
	p, err = openImportProgress(path, "binding-a")
	require.NoError(t, err)
	require.Equal(t, "result", p.values["operation"])
	require.Equal(t, key, p.operation("next"))
	require.NoError(t, p.file.Close())
	_, err = openImportProgress(path, "binding-b")
	require.ErrorContains(t, err, "another archive")
	require.NoError(t, os.Chmod(path, 0644))
	_, err = openImportProgress(path, "binding-a")
	require.ErrorContains(t, err, "private regular")
}

func TestImportLegacyDestination(t *testing.T) {
	env := newOperatorCLITestEnv(t)
	a, err := interchange.ReadDirectory("../../schema/interchange/v1/examples/conversation")
	require.NoError(t, err)
	defer a.Close()
	path := filepath.Join(t.TempDir(), "progress")
	naming := importNaming{}
	options, err := json.Marshal(naming)
	require.NoError(t, err)
	old := importRef(a.Digest() + "\x00socket\x00" + string(options))
	_, err = newCLIArchiveImport(a, naming, path, "socket")
	require.Error(t, err)
	p, err := openImportProgress(path, old)
	require.NoError(t, err)
	key := p.operation("message")
	require.NoError(t, p.put("session", "pending"))
	require.NoError(t, p.file.Close())
	_, err = newCLIArchiveImport(a, naming, path, "wrong")
	require.Error(t, err)
	stopped := httptest.NewServer(nil)
	stopped.Close()
	for _, tc := range []struct {
		url, token string
		validate   bool
	}{
		{stopped.URL, "test-cli", false}, {env.url, "wrong", false}, {env.url, "test-cli", true},
	} {
		t.Setenv("CHATTO_SERVER_URL", tc.url)
		t.Setenv("CHATTO_API_KEY", tc.token)
		m, err := newCLIArchiveImport(a, naming, path, "socket")
		require.NoError(t, err)
		err = m.run(env.ctx, tc.validate, true)
		m.close()
		if tc.validate {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
		p, err = openImportProgress(path, old)
		require.NoError(t, err)
		require.Equal(t, key, p.operation("message"))
		require.Equal(t, "pending", p.values["session"])
		require.NoError(t, p.file.Close())
	}
	for range 2 {
		m, err := newCLIArchiveImport(a, naming, path, "socket")
		require.NoError(t, err)
		require.NoError(t, m.run(env.ctx, false, true))
		require.Equal(t, key, m.progress.operation("message"))
		m.close()
	}
	t.Setenv("CHATTO_SERVER_URL", stopped.URL)
	_, err = newCLIArchiveImport(a, naming, path, "socket")
	require.Error(t, err)
}
