# FDR-073: System API Keys

**Status:** Active
**Last reviewed:** 2026-12-23

## Overview

Operators can opt into full server access through ConnectRPC for provisioning,
recovery and targeted reads. This works before the first account exists.
The [supported methods](../../apps/docs-website/src/content/docs/guides/operations/security.mdx#system-api-keys)
cover provisioning, recovery, room and member administration, message lookup,
mapped uploads and historical imports. The CLI uses these methods on the public listener.

## Behavior

- No keys are enabled by default. Run `chatto system-key generate` locally.
  Keep the secret in a secret store and install the generated hash on the
  server. Use a distinct non-personal name for each integration.
- Configure repeated `[[system_api_keys]]` entries in `chatto.toml`, each
  with `name`, `key_hash` and `allowed_cidrs`. Alternatively set
  `CHATTO_SYSTEM_API_KEYS` to a JSON array of those objects. The environment
  value replaces the entire list. An empty array disables access.
- Invalid entries prevent startup. Each key needs explicit IP ranges.
  Use narrow ranges, such as `127.0.0.1/32` and `::1/128` for direct local
  access. Configure trusted proxies explicitly. A proxy must supply reliable
  client addresses. Never allow a proxy's own address as a client.
- Use the secret as a bearer key over HTTPS. Only direct loopback can use
  plain HTTP. Browser requests with an Origin header are rejected.
- The system actor bypasses authorization, including access controls on
  private data. It has no inbox, read state or personal account. It cannot
  sign in, open a realtime connection or use MCP. Input, integrity and
  resource limits still apply. Audit records distinguish configured keys.
- For rotation, install both hashes on every replica, switch clients, then
  remove the old entry and restart every replica. A replica retains the old
  key until its configuration changes. For loss or compromise, remove the
  old entry immediately and generate a replacement locally. Restore the
  listener and trusted network path before using the CLI.

## Administration and historical data

- On public ConnectRPC, only system keys can provision users, look up a verified email, add a
  verified email without a challenge, or manage another user's sign-in links
  through the recovery service. A configured owner email grants ownership.
  Unlinking preserves sessions and requires another enabled sign-in method.
- System channel creation uses the first group by default and creates no
  membership for the system. Private creation requires an account. System
  member additions respect suspensions and the selected history boundary.
- System uploads require a mapped author. Only system keys can continue them, including after key rotation. Completion issues no asset tickets.
- Historical writes honor permanent receipts from earlier socket imports.
  Changing the key used to authenticate a retry does not change its result.
  The separate single-message retry window lasts 30 minutes.

## Design Decisions

### 1. Keep root access outside account administration

**Decision:** Only server configuration controls system keys. No settings page or public API can retrieve or change them.
**Why:** Operators must recover a server even when nobody can sign in.
**Tradeoff:** Access requires a working HTTP listener and a secret. The deprecated local commands still use socket permissions through 0.7.x.

### 2. Require a network restriction for every key

**Decision:** Check the source network on every call.
**Why:** A copied secret alone must be insufficient outside the allowed network.
**Tradeoff:** Proxy and network changes can interrupt automation.

## Gates

Only configured keys from allowed addresses can act as the system. Personal and bot keys cannot acquire system authority through roles.

## Related

- **ADRs:** [ADR-139](../adr/ADR-139-public-api-principals.md), ADR-045, ADR-085, ADR-087
- **FDRs:** FDR-028, FDR-053, FDR-070
