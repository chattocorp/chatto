// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package testutil

// Frozen EVT version 1 records assign one role to U1 in R1. The role
// "muted" carries a message.read denial in rollback tests. Keep these bytes
// independent of the current protobuf bindings and writer.
const (
	ScopedOwnerRecord  = "\x00\x01\x0a\x05local\xfa\x32\x13\x0a\x11\x0a\x02U1\x12\x05owner\x1a\x04\x12\x02R1"
	ScopedDenialRecord = "\x00\x01\x0a\x05local\xfa\x32\x13\x0a\x11\x0a\x02U1\x12\x05muted\x1a\x04\x12\x02R1"
)
