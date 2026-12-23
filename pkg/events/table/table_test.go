package table

import (
	"cmp"
	"iter"
	"math/rand/v2"
	"slices"
	"testing"
)

type row struct {
	id, group int
	hidden    bool
	value     int
}

func newRows() (*Table[int, row], *Index[int, row]) {
	t := New(func(r row) int { return r.id })
	return t, NewIndex(t, func(r row) (int, bool) { return r.group, !r.hidden })
}

// sorted collects rows by ID, so that a comparison ignores their order.
func sorted(rows iter.Seq[row]) []row {
	return slices.SortedFunc(rows, func(a, b row) int { return cmp.Compare(a.id, b.id) })
}

func expectRows(t *testing.T, what string, got iter.Seq[row], want []row) {
	t.Helper()
	if got, want := sorted(got), sorted(slices.Values(want)); !slices.Equal(got, want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func TestInsertKeepsExistingRow(t *testing.T) {
	rows, _ := newRows()
	if !rows.Insert(row{id: 1, value: 1}) || rows.Insert(row{id: 1, value: 2}) {
		t.Fatal("Insert must accept a key once")
	}
	if got, ok := rows.Get(1); !ok || got.value != 1 {
		t.Fatalf("Get = %v, %v, want the first row", got, ok)
	}
}

func TestGetReturnsCopy(t *testing.T) {
	rows, _ := newRows()
	rows.Put(row{id: 1, value: 1})
	got, _ := rows.Get(1)
	got.value = 2
	if stored, _ := rows.Get(1); stored.value != 1 {
		t.Fatalf("stored value = %d, want 1", stored.value)
	}
}

func TestDeleteDuringIterationVisitsEachRowOnce(t *testing.T) {
	for name, iterate := range map[string]func(*Table[int, row], *Index[int, row]) iter.Seq[row]{
		"All":  func(rows *Table[int, row], _ *Index[int, row]) iter.Seq[row] { return rows.All() },
		"Find": func(_ *Table[int, row], byGroup *Index[int, row]) iter.Seq[row] { return byGroup.Find(0) },
	} {
		for _, every := range []int{1, 2, 3} {
			t.Run(name, func(t *testing.T) {
				rows, byGroup := newRows()
				for id := range 3 * pageSize {
					rows.Put(row{id: id, group: id % 2})
				}
				want := sorted(iterate(rows, byGroup))
				var visited, kept []row
				for r := range iterate(rows, byGroup) {
					visited = append(visited, r)
					if len(visited)%every == 0 {
						rows.Delete(r.id)
					} else {
						kept = append(kept, r)
					}
				}
				expectRows(t, "visited rows", slices.Values(visited), want)
				expectRows(t, "remaining rows", iterate(rows, byGroup), kept)
				for group := range byGroup.Keys() {
					for r := range byGroup.Find(group) {
						if stored, ok := rows.Get(r.id); !ok || stored != r || r.group != group {
							t.Fatalf("index row %v, stored row %v, %v", r, stored, ok)
						}
					}
				}
			})
		}
	}
}

func TestDeleteReleasesStorage(t *testing.T) {
	rows, byGroup := newRows()
	for id := range 10 * pageSize {
		rows.Put(row{id: id, value: 1})
	}
	if got := len(rows.rows.blocks); got != 10 {
		t.Fatalf("blocks = %d, want 10", got)
	}
	for id := range 10 * pageSize {
		rows.Delete(id)
	}
	if len(rows.rows.blocks) > 1 || len(byGroup.positions.blocks) > 1 {
		t.Fatalf("blocks after deletion = %d and %d, want at most 1", len(rows.rows.blocks), len(byGroup.positions.blocks))
	}
	for _, block := range rows.rows.blocks {
		if *block != [pageSize]row{} {
			t.Fatal("deleted rows remain in storage")
		}
	}
}

func TestNewIndexRejectsFilledTable(t *testing.T) {
	rows, _ := newRows()
	rows.Put(row{id: 1})
	defer func() {
		if recover() == nil {
			t.Fatal("NewIndex accepted a table with rows")
		}
	}()
	NewIndex(rows, func(r row) (int, bool) { return r.value, true })
}

// TestIndexMatchesScan compares the table with a full scan of a plain map after
// each random change, including changes of the indexed fields.
func TestIndexMatchesScan(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	rows, byGroup := newRows()
	want := map[int]row{}
	for step := range 5000 {
		r := row{id: random.IntN(30), group: random.IntN(5), hidden: random.IntN(3) == 0, value: step}
		if random.IntN(3) == 0 {
			rows.Delete(r.id)
			delete(want, r.id)
		} else {
			rows.Put(r)
			want[r.id] = r
		}
		var all []row
		groups := map[int][]row{}
		for _, r := range want {
			all = append(all, r)
			if !r.hidden {
				groups[r.group] = append(groups[r.group], r)
			}
		}
		expectRows(t, "All", rows.All(), all)
		if rows.Len() != len(want) || byGroup.Len() != len(groups) {
			t.Fatalf("Len = %d and %d, want %d and %d", rows.Len(), byGroup.Len(), len(want), len(groups))
		}
		for group := range 5 {
			expectRows(t, "Find", byGroup.Find(group), groups[group])
			if got := byGroup.Count(group); got != len(groups[group]) {
				t.Fatalf("Count = %d, want %d", got, len(groups[group]))
			}
			first, ok := byGroup.First(group)
			if ok != (len(groups[group]) > 0) || ok && !slices.Contains(groups[group], first) {
				t.Fatalf("First = %v, %v, want one of %v", first, ok, groups[group])
			}
		}
	}
}
