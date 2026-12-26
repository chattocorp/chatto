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
	validate := Validate
	for _, name := range []string{"poll-voting", "poll-results"} {
		require.NoError(t, validate(read("examples/"+name)))
	}
	var invalid map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(read("invalid"), &invalid))
	require.EqualError(t, validate(invalid["version"]), "unsupported GenUI version")
	for name, raw := range invalid {
		require.Error(t, validate(raw), name)
	}
	// Both suites expand the same small templates, including exact byte boundaries.
	var cases []struct {
		Name, Template, Repeat string
		Count                  int
		Valid                  bool
	}
	require.NoError(t, json.Unmarshal(read("cases"), &cases))
	for _, c := range cases {
		raw := strings.ReplaceAll(c.Template, "@", strings.Repeat(c.Repeat, c.Count))
		require.Equal(t, c.Valid, validate([]byte(raw)) == nil, c.Name)
	}
	for _, raw := range []string{`{"version":1,"version":1,"root":{"type":"divider"}}`, `{"version":1,"root":{"type":"text","text":"\ud800"}}`} {
		require.Error(t, validate([]byte(raw)))
	}
}
