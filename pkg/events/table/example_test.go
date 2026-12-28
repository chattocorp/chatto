package table_test

import (
	"fmt"

	"github.com/chattocorp/chatto/pkg/events/table"
)

type grant struct {
	id, owner string
	revoked   bool
}

func Example() {
	grants := table.New(func(g grant) string { return g.id })
	activeByOwner := table.NewIndex(grants, func(g grant) (string, bool) { return g.owner, !g.revoked })

	grants.Put(grant{id: "g1", owner: "account-42"})
	grants.Put(grant{id: "g2", owner: "account-42"})

	// A read returns a copy. Put stores the change and updates the index.
	g, _ := grants.Get("g1")
	g.revoked = true
	grants.Put(g)

	for g := range activeByOwner.Find("account-42") {
		fmt.Println(g.id)
	}
	// Output: g2
}
