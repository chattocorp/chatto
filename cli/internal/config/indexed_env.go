package config

import (
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var indexedEnvField = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)*$`)

// parseEnvIndex accepts decimal digits in the range of a nonnegative int.
func parseEnvIndex(raw string) (int, error) {
	n, err := strconv.ParseUint(raw, 10, strconv.IntSize-1)
	return int(n), err
}

// indexedEnv returns nil when no recognized field overrides the file.
// apply reports whether it recognizes the field. Only recognized fields
// can create an entry or fill a gap in the index sequence.
func indexedEnv[T any](prefix, kind string, apply func(*T, string, string, string) (bool, error)) ([]T, error) {
	byIndex := make(map[int]*T)
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		rest, matches := strings.CutPrefix(name, prefix)
		if !ok || !matches {
			continue
		}
		indexPart, field, ok := strings.Cut(rest, "_")
		if !ok || !indexedEnvField.MatchString(field) {
			return nil, fmt.Errorf("%q must use %s<index>_<field>", name, prefix)
		}
		index, err := parseEnvIndex(indexPart)
		if err != nil {
			return nil, fmt.Errorf("%q uses invalid %s index %q", name, kind, indexPart)
		}

		item := byIndex[index]
		if item == nil {
			item = new(T)
		}
		known, err := apply(item, name, field, value)
		if err != nil {
			return nil, err
		}
		if !known {
			// The server logger is not configured yet. Never log the entry or its value.
			log.Printf("Warning: ignoring unknown environment variable %q", name)
			continue
		}
		byIndex[index] = item
	}

	var items []T
	for index := range len(byIndex) {
		item, ok := byIndex[index]
		if !ok {
			return nil, fmt.Errorf("%s* indexes must be contiguous starting at 0; missing index %d", prefix, index)
		}
		items = append(items, *item)
	}
	return items, nil
}
