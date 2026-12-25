# Indexed tables

`github.com/chattocorp/chatto/pkg/events/table` stores the rows of a projection
in memory by primary key. Secondary indexes follow each change automatically.
It is an optional utility with only standard library imports. It does not
import the parent `events` package or NATS.

```go
grants := table.New(func(g Grant) string { return g.ID })
activeByOwner := table.NewIndex(grants, func(g Grant) (string, bool) {
    return g.Owner, !g.Revoked
})

grants.Put(grant)
for grant := range activeByOwner.Find("account-42") {
    fmt.Println(grant.ID)
}
```

## Rules

- **Store each change with `Put`.** `Get`, `First`, `Find` and `All` return
  copies. A change to a copy has no effect before `Put`.
- **Supply the lock.** A table does no synchronization. Consume an iterator
  before you release the lock.
- **During an iteration, only delete the current row.** Other changes can
  cause rows to be skipped or repeated.
- **Calculate keys only from the row.** If a row contains a pointer, do not
  change the target in a way that changes a key.
- **Create all indexes before the first row.** `NewIndex` panics if the table
  has rows.
- **Do not depend on the order of rows.** Sort by a stable key when a snapshot
  requires deterministic order.

`Insert` keeps an existing row and reports false. `Put` replaces it. An index
function that returns false keeps the row out of that index. `First` is for an
index in which at most one row can match. The table does not enforce this.
`DeleteAll` on an index removes all rows with one index key from the table.

## Memory

Rows are in blocks of 256 without gaps. The key map and the indexes refer to a
row by a four-byte slot number. The table releases blocks when rows go away.
The Go maps for keys do not shrink.

`EstimatedBytes` approximates the heap memory of the rows and indexes for
diagnostics. It is usually within a few percent, and within about 15 percent
when a key map is close to its next growth. It excludes data that rows and keys
point to, such as the text of strings. It reads each index key, so do not call
it on a hot path.

Use [interned IDs](../intern/README.md) in rows and keys when many rows repeat
the same IDs. String keys can use three times as much memory.

## Limits

The table has no query language, joins, transactions, persistence, or snapshot
codec. Save the rows in a snapshot and insert them again to build the indexes.
A table supports at most `2^32` rows. `Insert` and `Put` panic when a new row
exceeds this limit.
