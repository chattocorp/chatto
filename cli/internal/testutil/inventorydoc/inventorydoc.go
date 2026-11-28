// Package inventorydoc checks the lists of the runtime inventory in
// docs/architecture against the code. A test gives the items that the code
// defines. The check fails when a list does not have exactly these items, so
// the inventory cannot drift from the code.
//
// A checked list is the text between two marker lines in an inventory file:
//
//	<!-- inventory:job-consumers -->
//	- `email`: `chatto-jobs-email-v1`, runs on HTTP server replicas.
//	<!-- /inventory:job-consumers -->
//
// Each list item or table row is one entry. The first code span of an entry
// is its key. The text after the key is free: it can hold a source link and a
// short clause. An Item can require facts in that text, or the exact text.
package inventorydoc

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// List identifies one checked list.
type List struct {
	// File is the name of the inventory file, for example "interfaces.md".
	File string
	// Name is the marker name of the list in that file.
	Name string
	// KeyOf maps the first code span of an entry to the key of an Item. Nil
	// uses the code span as the key.
	KeyOf func(span string) string
}

// Item is one item that the code defines.
type Item struct {
	// Key identifies the item. Exactly one entry of the list must have this key.
	Key string
	// Facts are strings that the entry must also contain, for example the
	// name of a payload type in a code span. A fact can be anywhere in the
	// entry, so use Facts only for strings that other text of the entry
	// cannot contain by accident.
	Facts []string
	// Exact, when it is not empty, is the complete text that the entry must
	// have, with each line break replaced by one space. Use it when a wrong
	// value must never pass, for example an authentication policy.
	Exact string
}

// Check fails the test when the list does not have exactly one entry for each
// item, has an entry that matches no item, or has an entry without one of the
// facts of its item. It reports all problems of the list in one failure.
func Check(t testing.TB, list List, items []Item) {
	t.Helper()
	if len(items) == 0 {
		t.Fatalf("no items for list %q of %s: an empty item set cannot check a list", list.Name, list.File)
	}
	path, err := inventoryPath(list.File)
	if err != nil {
		t.Fatalf("locate inventory file %s: %v", list.File, err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read inventory file: %v", err)
	}
	problems := check(string(content), list, items)
	if len(problems) == 0 {
		return
	}
	t.Errorf("docs/architecture/%s, list %q does not match the code:\n  %s\n"+
		"Correct the list: one entry for each item, with the key as the first code span.",
		list.File, list.Name, strings.Join(problems, "\n  "))
}

var codeSpan = regexp.MustCompile("`([^`]+)`")

// check returns the differences between the named list in content and items.
func check(content string, list List, items []Item) []string {
	entries, err := parseEntries(content, list.Name)
	if err != nil {
		return []string{err.Error()}
	}
	keyOf := list.KeyOf
	if keyOf == nil {
		keyOf = func(span string) string { return span }
	}

	var problems []string
	byKey := make(map[string]string, len(entries))
	for _, entry := range entries {
		span := codeSpan.FindStringSubmatch(entry)
		if span == nil {
			problems = append(problems, fmt.Sprintf("entry without a code span: %q", firstLine(entry)))
			continue
		}
		key := keyOf(span[1])
		if _, duplicate := byKey[key]; duplicate {
			problems = append(problems, fmt.Sprintf("more than one entry for `%s`", key))
			continue
		}
		byKey[key] = entry
	}

	known := make(map[string]bool, len(items))
	for _, item := range items {
		if known[item.Key] {
			problems = append(problems, fmt.Sprintf("the code gives `%s` more than once", item.Key))
			continue
		}
		known[item.Key] = true
		entry, found := byKey[item.Key]
		if !found {
			missing := fmt.Sprintf("missing entry for `%s`", item.Key)
			switch {
			case item.Exact != "":
				missing += fmt.Sprintf(" (it must be %q)", item.Exact)
			case len(item.Facts) > 0:
				missing += fmt.Sprintf(" (it must contain %s)", strings.Join(item.Facts, ", "))
			}
			problems = append(problems, missing)
			continue
		}
		if item.Exact != "" && oneLine(entry) != item.Exact {
			problems = append(problems, fmt.Sprintf("the entry for `%s` must be %q", item.Key, item.Exact))
		}
		for _, fact := range item.Facts {
			switch {
			case fact == "":
				problems = append(problems, fmt.Sprintf("the code gives an empty fact for `%s`", item.Key))
			case !strings.Contains(entry, fact):
				problems = append(problems, fmt.Sprintf("the entry for `%s` must contain %s", item.Key, fact))
			}
		}
	}
	for key := range byKey {
		if !known[key] {
			problems = append(problems, fmt.Sprintf("entry for `%s`, which the code does not define", key))
		}
	}
	sort.Strings(problems)
	return problems
}

// parseEntries returns the entries of the named list. A list item or a table
// row starts an entry. Indented lines continue a list item. A table row
// without a code span is a header or separator row and is not an entry. A
// heading can divide a list into groups. Any other text is an error, so a
// checked list cannot collect paragraphs.
func parseEntries(content, name string) ([]string, error) {
	start, end := "<!-- inventory:"+name+" -->", "<!-- /inventory:"+name+" -->"
	// A marker is a complete line. Thus a list name can be the start of
	// another list name.
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	first, last := -1, -1
	for i, line := range lines {
		switch strings.TrimSpace(line) {
		case start:
			if first >= 0 {
				return nil, fmt.Errorf("marker %s found more than once", start)
			}
			first = i
		case end:
			if first >= 0 && last < 0 {
				last = i
			}
		}
	}
	if first < 0 {
		return nil, fmt.Errorf("marker %s not found", start)
	}
	if last < 0 {
		return nil, fmt.Errorf("marker %s not found", end)
	}

	var entries []string
	for _, line := range lines[first+1 : last] {
		line = strings.TrimRight(line, " \t")
		switch {
		case strings.HasPrefix(line, "- "):
			entries = append(entries, line)
		case strings.HasPrefix(line, "|"):
			if codeSpan.MatchString(line) {
				entries = append(entries, line)
			}
		case strings.HasPrefix(line, "  ") && len(entries) > 0:
			entries[len(entries)-1] += "\n" + line
		case strings.TrimSpace(line) == "", strings.HasPrefix(line, "#"):
		default:
			return nil, fmt.Errorf("line in list %q that is not an entry: %q", name, line)
		}
	}
	return entries, nil
}

// oneLine joins the lines of an entry with single spaces.
func oneLine(entry string) string {
	return strings.Join(strings.Fields(entry), " ")
}

func firstLine(entry string) string {
	line, _, _ := strings.Cut(entry, "\n")
	return line
}

// inventoryPath finds docs/architecture/<file> in the repository that holds
// the working directory of the test.
func inventoryPath(file string) (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		path := filepath.Join(dir, "docs", "architecture", file)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no docs/architecture/%s above the working directory", file)
		}
		dir = parent
	}
}
