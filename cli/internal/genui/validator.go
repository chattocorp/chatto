// Package genui validates complete GenUI documents.
//
//go:generate cp ../../../schema/genui/v1/document.schema.json document.schema.json
package genui

import (
	_ "embed"
	"encoding/json"
	"errors"
	"sync"
	"unicode/utf8"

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
	count := 0
	if err := boundTree(doc["root"], 1, &count); err != nil {
		return err
	}
	if resolved.Validate(value) != nil {
		return errInvalid
	}
	rules := documentRules{actions: make(map[string]bool), forms: make(map[string]bool)}
	return rules.check(doc["root"].(map[string]any), nil)
}

func boundTree(v any, depth int, count *int) error {
	if depth > 8 || *count >= 100 {
		return errLimit
	}
	node, ok := v.(map[string]any)
	if !ok {
		return errInvalid
	}
	*count++
	children, _ := node["children"].([]any)
	for _, child := range children {
		if err := boundTree(child, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

type documentRules struct {
	actions, forms map[string]bool
}

// The schema has checked all shapes. Each form introduces a field namespace
// inherited by its descendants. Never descend into opaque action data.
func (r documentRules) check(node map[string]any, fields map[string]bool) error {
	switch node["type"] {
	case "form":
		id := node["id"].(string)
		if fields != nil || r.forms[id] {
			return errInvalid
		}
		if len(r.forms) >= 4 {
			return errLimit
		}
		r.forms[id] = true
		fields = make(map[string]bool)
	case "fieldGroup":
		children := node["children"].([]any)
		for i, raw := range children {
			child := raw.(map[string]any)
			if child["type"] == "button" && (i == 0 || i != len(children)-1 || child["action"].(map[string]any)["submit"] != nil) {
				return errInvalid
			}
		}
	case "input", "textarea", "choice", "checkbox":
		name := node["name"].(string)
		if fields == nil || fields[name] {
			return errInvalid
		}
		if len(fields) >= 32 {
			return errLimit
		}
		fields[name] = true
		if node["type"] == "choice" {
			seen := make(map[string]bool)
			for _, raw := range node["options"].([]any) {
				id := raw.(map[string]any)["value"].(string)
				if seen[id] {
					return errInvalid
				}
				seen[id] = true
			}
			if value, _ := node["value"].(string); value != "" && !seen[value] {
				return errInvalid
			}
		}
		if maxLength, ok := node["maxLength"].(float64); ok {
			minLength, _ := node["minLength"].(float64)
			value, _ := node["value"].(string)
			if minLength > maxLength || float64(utf8.RuneCountInString(value)) > maxLength {
				return errInvalid
			}
		}
	case "meter", "progress":
		value, hasValue := node["value"].(float64)
		max, hasMax := node["max"].(float64)
		if hasValue != hasMax || value > max {
			return errInvalid
		}
	case "button":
		action := node["action"].(map[string]any)
		id := action["id"].(string)
		if r.actions[id] || (action["submit"] != nil && fields == nil) {
			return errInvalid
		}
		r.actions[id] = true
		data, err := json.Marshal(action["data"])
		if err != nil || len(data) > 2048 {
			return errLimit
		}
	}
	children, _ := node["children"].([]any)
	for _, child := range children {
		if err := r.check(child.(map[string]any), fields); err != nil {
			return err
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
