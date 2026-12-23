package table

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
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

func TestGetReportsMissingRow(t *testing.T) {
	rows, _ := newRows()
	rows.Put(row{id: 1, value: 1})
	if got, ok := rows.Get(2); ok || got != (row{}) {
		t.Fatalf("Get = %v, %v, want no row", got, ok)
	}
}

func TestIterationCanStopEarly(t *testing.T) {
	rows, byGroup := newRows()
	for id := range 3 {
		rows.Put(row{id: id})
	}
	for name, all := range map[string]iter.Seq[row]{"All": rows.All(), "Find": byGroup.Find(0)} {
		visited := 0
		for range all {
			visited++
			break
		}
		if visited != 1 {
			t.Fatalf("%s visited %d rows, want 1", name, visited)
		}
	}
}

// model applies each change to a table with several indexes and to a plain map.
type model struct {
	rows    *Table[int, row]
	byGroup *Index[int, row] // Some rows are not in this index.
	byValue *Index[int, row] // Few rows share a key.
	hidden  *Index[bool, row]
	want    map[int]row
}

func newModel() *model {
	rows, byGroup := newRows()
	return &model{
		rows:    rows,
		byGroup: byGroup,
		byValue: NewIndex(rows, func(r row) (int, bool) { return r.value, true }),
		hidden:  NewIndex(rows, func(r row) (bool, bool) { return r.hidden, true }),
		want:    map[int]row{},
	}
}

func (m *model) put(r row) {
	m.rows.Put(r)
	m.want[r.id] = r
}

func (m *model) insert(t *testing.T, r row) {
	t.Helper()
	_, exists := m.want[r.id]
	if m.rows.Insert(r) == exists {
		t.Fatalf("Insert(%v) = %v, want %v", r, exists, !exists)
	}
	if !exists {
		m.want[r.id] = r
	}
}

func (m *model) delete(id int) {
	m.rows.Delete(id)
	delete(m.want, id)
}

// deleteGroup deletes every second row of a group while it iterates over them.
func (m *model) deleteGroup(group int) {
	remove := true
	for r := range m.byGroup.Find(group) {
		if remove {
			m.delete(r.id)
		}
		remove = !remove
	}
}

// check compares all reads with a full scan of the map.
func (m *model) check(t *testing.T) {
	t.Helper()
	expectRows(t, "All", m.rows.All(), slices.Collect(maps.Values(m.want)))
	if m.rows.Len() != len(m.want) {
		t.Fatalf("Len = %d, want %d", m.rows.Len(), len(m.want))
	}
	for id, want := range m.want {
		if got, ok := m.rows.Get(id); !ok || got != want {
			t.Fatalf("Get(%d) = %v, %v, want %v", id, got, ok, want)
		}
	}
	checkIndex(t, "byGroup", m.byGroup, m.want)
	checkIndex(t, "byValue", m.byValue, m.want)
	checkIndex(t, "hidden", m.hidden, m.want)
}

func checkIndex[I comparable](t *testing.T, name string, index *Index[I, row], rows map[int]row) {
	t.Helper()
	want := map[I][]row{}
	for _, r := range rows {
		if key, ok := index.key(r); ok {
			want[key] = append(want[key], r)
		}
	}
	if index.Len() != len(want) {
		t.Fatalf("%s: Len = %d, want %d", name, index.Len(), len(want))
	}
	keys := 0
	for key := range index.Keys() {
		keys++
		if len(want[key]) == 0 {
			t.Fatalf("%s: unexpected key %v", name, key)
		}
	}
	if keys != len(want) {
		t.Fatalf("%s: Keys returned %d keys, want %d", name, keys, len(want))
	}
	for key, rows := range want {
		expectRows(t, name, index.Find(key), rows)
		if got := index.Count(key); got != len(rows) {
			t.Fatalf("%s: Count(%v) = %d, want %d", name, key, got, len(rows))
		}
		if first, ok := index.First(key); !ok || !slices.Contains(rows, first) {
			t.Fatalf("%s: First(%v) = %v, %v, want one of %v", name, key, first, ok, rows)
		}
	}
}

// TestRandomChangesMatchMap compares the table with a plain map. The small case
// checks each change. The large case grows and shrinks across many blocks.
func TestRandomChangesMatchMap(t *testing.T) {
	for _, test := range []struct {
		name                          string
		ids, steps, checkEvery, seeds int
	}{
		{"small", 30, 1000, 1, 20},
		{"large", 20 * pageSize, 30_000, 1500, 10},
	} {
		for seed := range test.seeds {
			t.Run(fmt.Sprintf("%s/%d", test.name, seed), func(t *testing.T) {
				t.Parallel()
				random := rand.New(rand.NewPCG(uint64(seed), 1))
				m := newModel()
				for step := range test.steps {
					r := row{id: random.IntN(test.ids), group: random.IntN(5), hidden: random.IntN(3) == 0, value: random.IntN(test.ids)}
					// Growth and shrinkage alternate.
					deletes := 2
					if step/(test.steps/4)%2 == 1 {
						deletes = 8
					}
					switch n := random.IntN(10); {
					case random.IntN(test.ids) == 0:
						m.deleteGroup(r.group)
					case n < deletes:
						m.delete(r.id)
					case n == 9:
						m.insert(t, r)
					default:
						m.put(r)
					}
					if (step+1)%test.checkEvery == 0 {
						m.check(t)
					}
				}
				m.check(t)
				for id := range test.ids {
					m.delete(id)
				}
				m.check(t)
			})
		}
	}
}

// FuzzTable reads each group of three bytes as one change. A bulk change moves
// the table across block boundaries.
func FuzzTable(f *testing.F) {
	f.Add([]byte{0, 1, 1, 0, 2, 1, 2, 1, 0})
	f.Add([]byte{4, 0, 3, 4, 1, 7, 3, 1, 0, 5, 0, 0, 0, 9, 9})
	f.Fuzz(func(t *testing.T, data []byte) {
		m := newModel()
		for ; len(data) >= 3; data = data[3:] {
			a, b := int(data[1]), int(data[2])
			r := row{id: a, group: b % 5, hidden: b%3 == 0, value: b}
			switch data[0] % 6 {
			case 0:
				m.put(r)
			case 1:
				m.insert(t, r)
			case 2:
				m.delete(a)
			case 3:
				m.deleteGroup(b % 5)
			case 4:
				for i := range pageSize {
					r.id, r.group = a%4*pageSize+i, (b+i)%5
					m.put(r)
				}
			case 5:
				for i := range pageSize {
					m.delete(a%4*pageSize + i)
				}
			}
		}
		m.check(t)
	})
}
