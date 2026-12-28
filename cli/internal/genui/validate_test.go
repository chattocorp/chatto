package genui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDocuments(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile("../../../schema/genui/v1/" + name + ".json")
		require.NoError(t, err)
		return raw
	}
	require.Equal(t, read("document.schema"), schemaJSON, "run go generate ./internal/genui")
	for _, name := range []string{"poll-create", "poll-add-option", "poll-errors", "feedback", "selection", "poll-voting", "poll-results"} {
		require.NoError(t, Validate(read("examples/"+name)), name)
	}
	var invalid map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(read("invalid"), &invalid))
	require.EqualError(t, Validate(invalid["version"]), "unsupported GenUI version")
	for name, raw := range invalid {
		require.Error(t, Validate(raw), name)
	}
	// Both suites expand the same small templates, including exact byte boundaries.
	for _, suite := range []string{"cases", "forms"} {
		var cases []struct {
			Name, Template, Repeat string
			Count                  int
			Valid                  bool
		}
		require.NoError(t, json.Unmarshal(read(suite), &cases))
		for _, c := range cases {
			raw := strings.ReplaceAll(c.Template, "@", strings.Repeat(c.Repeat, c.Count))
			require.Equal(t, c.Valid, Validate([]byte(raw)) == nil, c.Name)
		}
	}
	for _, raw := range []string{`{"version":1,"version":1,"root":{"type":"divider"}}`, `{"version":1,"root":{"type":"text","text":"\ud800"}}`} {
		require.Error(t, Validate([]byte(raw)))
	}
}
