package inventorydoc

import (
	"strings"
	"testing"
)

const sample = "# Sample\n\n" +
	"<!-- inventory:jobs -->\n\n" +
	"### Group\n\n" +
	"- `email`: `chatto-jobs-email-v1`, runs on\n" +
	"  HTTP server replicas.\n" +
	"- `evt.room.{roomId}.webhook`: `chatto-jobs-webhook-v1`.\n\n" +
	"<!-- /inventory:jobs -->\n\n" +
	"<!-- inventory:table -->\n\n" +
	"| Job type | Consumer |\n" +
	"| -------- | -------- |\n" +
	"| `media`  | `chatto-jobs-media-v1` |\n\n" +
	"<!-- /inventory:table -->\n"

func lastToken(span string) string {
	return span[strings.LastIndex(span, ".")+1:]
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name  string
		list  List
		items []Item
		want  []string
	}{
		{
			name: "matching list with a heading, continuation lines, and a key function",
			list: List{Name: "jobs", KeyOf: lastToken},
			items: []Item{
				{Key: "email", Facts: []string{"`chatto-jobs-email-v1`", "HTTP server replicas"}},
				{Key: "webhook"},
			},
		},
		{
			name:  "table rows are entries, header rows are not",
			list:  List{Name: "table"},
			items: []Item{{Key: "media", Facts: []string{"`chatto-jobs-media-v1`"}}},
		},
		{
			name: "missing, unknown, and wrong entries",
			list: List{Name: "jobs", KeyOf: lastToken},
			items: []Item{
				{Key: "email", Facts: []string{"`chatto-jobs-mail-v1`"}},
				{Key: "media", Facts: []string{"`chatto-jobs-media-v1`"}},
			},
			want: []string{
				"entry for `webhook`, which the code does not define",
				"missing entry for `media` (it must contain `chatto-jobs-media-v1`)",
				"the entry for `email` must contain `chatto-jobs-mail-v1`",
			},
		},
		{
			name: "exact entry text, with a line break as one space",
			list: List{Name: "jobs", KeyOf: lastToken},
			items: []Item{
				{Key: "email", Exact: "- `email`: `chatto-jobs-email-v1`, runs on HTTP server replicas."},
				{Key: "webhook", Exact: "- `evt.room.{roomId}.webhook`: `chatto-jobs-webhook-v1`."},
			},
		},
		{
			name: "exact entry text rejects more text, and an empty fact is an error",
			list: List{Name: "jobs", KeyOf: lastToken},
			items: []Item{
				{Key: "email", Exact: "- `email`: `chatto-jobs-email-v1`"},
				{Key: "webhook", Facts: []string{""}},
			},
			want: []string{
				"the code gives an empty fact for `webhook`",
				"the entry for `email` must be \"- `email`: `chatto-jobs-email-v1`\"",
			},
		},
		{
			name:  "duplicate items in code",
			list:  List{Name: "table"},
			items: []Item{{Key: "media"}, {Key: "media"}},
			want:  []string{"the code gives `media` more than once"},
		},
		{
			name: "missing marker",
			list: List{Name: "absent"},
			want: []string{"marker <!-- inventory:absent --> not found"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := check(sample, test.list, test.items)
			if strings.Join(got, "\n") != strings.Join(test.want, "\n") {
				t.Fatalf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(test.want, "\n"))
			}
		})
	}
}

func TestCheckFindsMarkersAsCompleteLines(t *testing.T) {
	// The list "job" must not match the markers of the list "jobs". Trailing
	// spaces and Windows line ends must not hide a marker.
	content := "<!-- inventory:jobs -->\n- `a`\n<!-- /inventory:jobs -->\n" +
		"<!-- inventory:job -->  \r\n- `b`\r\n<!-- /inventory:job -->\r\n"
	if got := check(content, List{Name: "job"}, []Item{{Key: "b"}}); len(got) != 0 {
		t.Fatalf("list job: %v", got)
	}
	if got := check(content, List{Name: "jobs"}, []Item{{Key: "a"}}); len(got) != 0 {
		t.Fatalf("list jobs: %v", got)
	}
	repeated := content + "<!-- inventory:job -->\n<!-- /inventory:job -->\n"
	if got := check(repeated, List{Name: "job"}, []Item{{Key: "b"}}); len(got) != 1 || !strings.Contains(got[0], "more than once") {
		t.Fatalf("repeated marker: %v", got)
	}
}

func TestCheckRejectsDuplicateEntriesAndProse(t *testing.T) {
	duplicate := "<!-- inventory:x -->\n- `a`: one\n- `a`: two\n<!-- /inventory:x -->\n"
	if got := check(duplicate, List{Name: "x"}, []Item{{Key: "a"}}); len(got) != 1 || got[0] != "more than one entry for `a`" {
		t.Fatalf("duplicate entries: %v", got)
	}
	prose := "<!-- inventory:x -->\nA paragraph.\n<!-- /inventory:x -->\n"
	if got := check(prose, List{Name: "x"}, nil); len(got) != 1 || !strings.Contains(got[0], "not an entry") {
		t.Fatalf("prose in a list: %v", got)
	}
}
