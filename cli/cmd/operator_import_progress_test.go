package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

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
	path := t.TempDir() + "/progress"
	old := func(socket string) string { return importRef("archive" + socket) }
	resume := func(socket, origin string) (*importProgress, error) {
		return destinationProgress(path, socket, origin, old)
	}
	if _, err := resume("socket", "new"); err == nil {
		t.Fatal("created missing journal")
	}
	p, err := openImportProgress(path, old("socket"))
	if err != nil {
		t.Fatal(err)
	}
	key := p.operation("message")
	if err = p.put("session", "pending"); err != nil {
		t.Fatal(err)
	}
	p.file.Close()
	if _, err = resume("wrong", "new"); err == nil {
		t.Fatal("accepted wrong socket")
	}
	for range 2 {
		p, err = resume("socket", "new")
		if err != nil {
			t.Fatal(err)
		}
		if p.operation("message") != key || p.values["session"] != "pending" {
			t.Fatal("lost progress")
		}
		p.file.Close()
	}
	if _, err = resume("socket", "other"); err == nil {
		t.Fatal("accepted wrong destination")
	}
}
