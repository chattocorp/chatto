// Package genui validates complete GenUI documents.
//
//go:generate cp ../../../schema/genui/v1/document.schema.json document.schema.json
package genui

import (
	_ "embed"
	"encoding/json"
	"errors"
	"sync"

	"github.com/chattocorp/chatto/cli/internal/strictjson"
	"github.com/google/jsonschema-go/jsonschema"
)

// newValidator compiles the trusted v1 schema once. Validation errors exclude
// document content, including strings from the schema library's diagnostics.
func newValidator(schema []byte) (func([]byte) error, error) {
	var s jsonschema.Schema
	if err := json.Unmarshal(schema, &s); err != nil {
		return nil, err
	}
	resolved, err := s.Resolve(nil)
	if err != nil {
		return nil, err
	}
	return func(raw []byte) error {
		return validate(resolved, raw)
	}, nil
}

func validate(resolved *jsonschema.Resolved, raw []byte) error {
	if len(raw) > 32768 {
		return errLimit
	}
	value, err := strictjson.Parse(raw)
	if err != nil {
		return err
	}
	doc, ok := value.(map[string]any)
	if !ok {
		return errInvalid
	}
	if doc["version"] != float64(1) {
		return errors.New("unsupported GenUI version")
	}

	// Bound the tree before the schema library follows recursive references.
	var nodes []map[string]any
	if err := collect(doc["root"], 1, &nodes); err != nil {
		return err
	}
	if resolved.Validate(value) != nil {
		return errInvalid
	}
	return checkComponents(nodes)
}

func collect(v any, depth int, nodes *[]map[string]any) error {
	if depth > 8 || len(*nodes) >= 100 {
		return errLimit
	}
	node, ok := v.(map[string]any)
	if !ok {
		return errInvalid
	}
	*nodes = append(*nodes, node)
	children, _ := node["children"].([]any)
	for _, child := range children {
		if err := collect(child, depth+1, nodes); err != nil {
			return err
		}
	}
	return nil
}

func checkComponents(nodes []map[string]any) error {
	ids := map[string]bool{}
	for _, node := range nodes {
		switch node["type"] {
		case "meter":
			if node["value"].(float64) > node["max"].(float64) {
				return errInvalid
			}
		case "button":
			action := node["action"].(map[string]any)
			id := action["id"].(string)
			if ids[id] {
				return errInvalid
			}
			ids[id] = true
			data, err := json.Marshal(action["data"])
			if err != nil || len(data) > 2048 {
				return errLimit
			}
		}
	}
	return nil
}

var (
	errInvalid = errors.New("invalid GenUI document")
	errLimit   = errors.New("GenUI limit exceeded")
)

//go:embed document.schema.json
var schemaJSON []byte

var compiled = sync.OnceValues(func() (func([]byte) error, error) { return newValidator(schemaJSON) })

// Validate checks the received bytes before any normalization.
func Validate(raw []byte) error {
	check, err := compiled()
	if err != nil {
		return err
	}
	return check(raw)
}
