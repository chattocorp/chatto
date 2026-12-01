#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
# SPDX-License-Identifier: AGPL-3.0-or-later

# Checks the development environment that mise calculates, and the port
# preflight. Run from the repository root. No development services are started.
set -euo pipefail

mkdir -p .context
scratch=$(mktemp -d "$PWD/.context/test-dev-env.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/bin"

# Keep host workspace settings out of the isolated port cases.
isolated=(env -u GEORDI_PORT -u CONDUCTOR_PORT -u CHATTO_DEV_WORKSPACE)
for name in CHATTO_PORT CHATTO_URL AUTHLING_PORT RUNLING_PORT LIVEKIT_PORT \
	LIVEKIT_RTC_TCP_PORT LIVEKIT_RTC_UDP_PORT SMTP_PORT MAILPIT_PORT; do
	isolated+=(-u "CHATTO_DEV_${name}_OVERRIDE")
done

# Check actual mise evaluation of the defaults and of the override inputs.
"${isolated[@]}" mise env --json >"$scratch/default.json"
"${isolated[@]}" CONDUCTOR_PORT=45000 mise env --json >"$scratch/conductor.json"
"${isolated[@]}" GEORDI_PORT=46000 CONDUCTOR_PORT=45000 mise env --json >"$scratch/geordi.json"
# tools/geordi-dev-stack.sh sets these inputs from the named ports of a workspace.
"${isolated[@]}" GEORDI_PORT=46000 \
	CHATTO_DEV_CHATTO_PORT_OVERRIDE=53001 CHATTO_DEV_CHATTO_URL_OVERRIDE=http://localhost:53001 \
	CHATTO_DEV_MAILPIT_PORT_OVERRIDE=53002 CHATTO_DEV_SMTP_PORT_OVERRIDE=53003 \
	CHATTO_DEV_LIVEKIT_PORT_OVERRIDE=53004 CHATTO_DEV_LIVEKIT_RTC_TCP_PORT_OVERRIDE=53005 \
	CHATTO_DEV_LIVEKIT_RTC_UDP_PORT_OVERRIDE=53005 CHATTO_DEV_AUTHLING_PORT_OVERRIDE=53006 \
	CHATTO_DEV_RUNLING_PORT_OVERRIDE=53007 \
	mise env --json >"$scratch/overrides.json"
python3 - "$scratch" <<'PY'
import json
import os
import subprocess
import sys
from pathlib import Path

root = Path(sys.argv[1])
for name, base, workspace in (
    ("default", 4000, "local"),
    ("conductor", 45000, "ws45000"),
    ("geordi", 46000, "ws46000"),
):
    data = json.loads((root / f"{name}.json").read_text())
    assert data["CHATTO_DEV_CHATTO_PORT"] == str(base), name
    assert data["CHATTO_DEV_NATS_PORT"] == str(base + 4), name
    assert data["CHATTO_DEV_CHATTO_URL"] == f"http://chatto.{workspace}.localhost:{base}", name
    assert data["CHATTO_DEV_SMTP_PORT"] == str(base + 8), name
    assert data["CHATTO_DEV_LIVEKIT_URL"] == f"ws://localhost:{base + 5}", name
# Each override replaces one value. Values without an override keep the port block.
overrides = json.loads((root / "overrides.json").read_text())
for key, value in {
    "CHATTO_DEV_CHATTO_PORT": "53001",
    "CHATTO_DEV_CHATTO_URL": "http://localhost:53001",
    "CHATTO_DEV_MAILPIT_PORT": "53002",
    "CHATTO_DEV_SMTP_PORT": "53003",
    "CHATTO_DEV_LIVEKIT_PORT": "53004",
    "CHATTO_DEV_LIVEKIT_URL": "ws://localhost:53004",
    "CHATTO_DEV_LIVEKIT_RTC_TCP_PORT": "53005",
    "CHATTO_DEV_LIVEKIT_RTC_UDP_PORT": "53005",
    "CHATTO_DEV_AUTHLING_PORT": "53006",
    "CHATTO_DEV_AUTHLING_URL": "http://authling.ws46000.localhost:53006",
    "CHATTO_DEV_RUNLING_PORT": "53007",
    "CHATTO_DEV_NATS_PORT": "46004",
}.items():
    assert overrides[key] == value, key
# Resolved values from a parent mise process must not override a new Conductor block.
inherited = json.loads((root / "default.json").read_text())
inherited.update(CONDUCTOR_PORT="45000", CHATTO_DEV_WORKSPACE="ws45000")
environment = {
    key: value
    for key, value in os.environ.items()
    if key != "GEORDI_PORT" and not (key.startswith("CHATTO_DEV_") and key.endswith("_OVERRIDE"))
}
resolved = json.loads(subprocess.check_output(["mise", "env", "--json"], env={**environment, **inherited}))
for key in ("CHATTO_DEV_CHATTO_PORT", "CHATTO_DEV_CHATTO_URL", "CHATTO_DEV_NATS_PORT", "CHATTO_DEV_SMTP_PORT", "CHATTO_DEV_LIVEKIT_URL"):
    assert resolved[key] == json.loads((root / "conductor.json").read_text())[key], key
PY

# The preflight asks for each port of `mise dev`. A busy port must reject startup.
cat >"$scratch/bin/lsof" <<'SH'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$PORT_CHECK_LOG"
if [[ " $* " == *" -iTCP:53002 "* ]]; then
	printf '%s\n' "$$"
fi
SH
chmod +x "$scratch/bin/lsof"
export PORT_CHECK_LOG="$scratch/ports.log"
PATH="$scratch/bin:$PATH" CHATTO_DEV_CHATTO_PORT=53001 \
	CHATTO_DEV_NATS_PORT=53004 bash tools/check-dev-ports.sh
[[ $(cat "$PORT_CHECK_LOG") == $'-nP -t -iTCP:53001 -sTCP:LISTEN\n-nP -t -iTCP:53004 -sTCP:LISTEN' ]]
if PATH="$scratch/bin:$PATH" CHATTO_DEV_CHATTO_PORT=53002 \
	CHATTO_DEV_NATS_PORT=53004 bash tools/check-dev-ports.sh >"$scratch/busy.log" 2>&1; then
	echo 'error: port preflight accepted an occupied port' >&2
	exit 1
fi
echo 'Development environment checks passed.'
