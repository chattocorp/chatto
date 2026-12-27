// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"fmt"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"google.golang.org/protobuf/proto"
)

// BenchmarkThreadAssignments isolates the additional RBAC cost. Threads
// with no explicit assignments add no rows to this projection.
func BenchmarkThreadAssignments(b *testing.B) {
	for _, n := range []int{1000, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			records := make([][]byte, n)
			for i := range records {
				target := RoleAssignmentTarget{RoomID: "R", ThreadRootEventID: NewEventID()}
				event := scopedRoleEvent(NewEventID(), scopedRoleAssignment{fmt.Sprintf("U%d", i%1000), "helper", target}, false)
				data, err := proto.MarshalOptions{}.MarshalAppend([]byte{0, 1}, event)
				if err != nil {
					b.Fatal(err)
				}
				records[i] = data
			}
			replay := func(b *testing.B) *RBACProjection {
				p := NewRBACProjection()
				for i, data := range records {
					var event evtv1.Event
					if err := evtstream.DecodeEvent(data, &event); err != nil {
						b.Fatal(err)
					}
					if err := p.Apply(&event, uint64(i+1)); err != nil {
						b.Fatal(err)
					}
				}
				p.CompleteStartupReplay()
				return p
			}
			p := replay(b)
			snapshot, err := p.Snapshot()
			if err != nil {
				b.Fatal(err)
			}
			b.Run("Replay", func(b *testing.B) {
				for b.Loop() {
					replay(b)
				}
			})
			b.Run("Snapshot", func(b *testing.B) {
				for b.Loop() {
					if _, err := p.Snapshot(); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(len(snapshot)), "bytes/snapshot")
			})
			b.Run("Restore", func(b *testing.B) {
				for b.Loop() {
					restored := NewRBACProjection()
					if err := restored.Restore(snapshot); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

// Model realtime fan-out to readers with many assignments. Each delivered
// message checks one exact target, independently of the size of the room.
func BenchmarkThreadRecipient(b *testing.B) {
	for _, n := range []int{1, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			p := NewRBACProjection()
			for i := range n {
				key := RoleAssignmentTarget{RoomID: "R", ThreadRootEventID: fmt.Sprint(i)}
				p.scopedAssignments.Insert(scopedRoleAssignment{"U", "helper", key})
			}
			for b.Loop() {
				if !p.userHasThreadAssignment("U", "R", "0") || p.userHasThreadAssignment("U", "R", "other") {
					b.Fatal("wrong thread")
				}
			}
		})
	}
}
