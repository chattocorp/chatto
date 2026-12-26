// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/spf13/cobra"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/kms"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
)

func newKeyInspectionCommand(name, short string) *cobra.Command {
	var path string
	cmd := &cobra.Command{
		Use:   name,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.ReadConfig(path)
			if err != nil {
				return errors.New("cannot read Chatto configuration. Run 'chatto config check' with the same configuration")
			}
			nc, err := connectForKeys(cfg)
			if err != nil {
				return errors.New("cannot connect to NATS for key inspection")
			}
			defer nc.Close()
			js, err := jetstream.New(nc)
			if err != nil {
				return errors.New("cannot initialize JetStream")
			}
			return inspectKeys(cmd.Context(), js, cmd.OutOrStdout(), name)
		},
	}
	cmd.Flags().StringVarP(&path, "config", "c", "", "path to configuration file (default: chatto.toml)")
	return cmd
}

func inspectKeys(ctx context.Context, js jetstream.JetStream, out io.Writer, name string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	kv, err := js.KeyValue(ctx, natsresources.EncryptionKeys)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		return errors.New("ENCRYPTION_KEYS bucket does not exist")
	}
	if err != nil {
		return errors.New("cannot open ENCRYPTION_KEYS. Check NATS connectivity and permissions")
	}
	watcher, err := kv.WatchAll(ctx)
	if err != nil {
		return errors.New("cannot start encryption key scan. Check NATS connectivity and permissions")
	}
	defer watcher.Stop()
	counts, err := scanKeyRecords(ctx, watcher.Updates())
	if err != nil {
		return fmt.Errorf("encryption key scan incomplete: %w", err)
	}

	if name == "status" {
		_, err = fmt.Fprintf(out, `Backend: built-in
Root key protection: not configured
Key encryption keys: %d
Legacy user keys: %d
Call keys: %d
Unknown: %d
`, counts.keks, counts.legacy, counts.calls, counts.unknown)
		return err
	}
	if _, err := fmt.Fprintf(out, "Valid: %d\nMalformed or unsupported: %d\nUnknown: %d\n", counts.valid, counts.malformed, counts.unknown); err != nil {
		return err
	}
	if counts.malformed+counts.unknown > 0 {
		return errors.New("encryption key record verification failed")
	}
	return nil
}

type keyCounts struct {
	keks, legacy, calls, unknown int
	valid, malformed             int
}

// Only the nil entry marks a complete initial watch. A closed channel can
// mean a lost connection. Keep the latest classification per ref, never the
// key bytes, in case a write or purge arrives during the scan.
func scanKeyRecords(ctx context.Context, updates <-chan jetstream.KeyValueEntry) (keyCounts, error) {
	type record struct {
		kind  kms.RecordKind
		valid bool
	}
	records := make(map[string]record)
scan:
	for {
		select {
		case <-ctx.Done():
			return keyCounts{}, ctx.Err()
		case entry, ok := <-updates:
			if !ok {
				return keyCounts{}, errors.New("watch interrupted")
			}
			if entry == nil {
				break scan
			}
			if entry.Operation() != jetstream.KeyValuePut {
				delete(records, entry.Key())
				continue
			}
			kind, err := kms.ValidateRecord(entry.Key(), entry.Value())
			records[entry.Key()] = record{kind, err == nil}
		}
	}
	var counts keyCounts
	for _, r := range records {
		switch r.kind {
		case kms.RecordKEK:
			counts.keks++
		case kms.RecordLegacyUser:
			counts.legacy++
		case kms.RecordCall:
			counts.calls++
		default:
			counts.unknown++
			continue
		}
		if r.valid {
			counts.valid++
		} else {
			counts.malformed++
		}
	}
	return counts, ctx.Err()
}
