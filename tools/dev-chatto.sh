#!/bin/sh
# SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
# SPDX-License-Identifier: AGPL-3.0-or-later

set -eu
case "${1:-}" in
  run|start)
    unset CHATTO_API_KEY CHATTO_SERVER_URL
    if [ -z "${CHATTO_SYSTEM_API_KEYS+x}" ] && ! grep -Eq '^[[:space:]]*(\[\[?)?[[:space:]]*system_api_keys' chatto.toml; then
      CHATTO_SYSTEM_API_KEYS=$(node ../tools/dev-system-key.mjs) || exit 1
      export CHATTO_SYSTEM_API_KEYS
    fi
    ;;
  user|room|message|asset|import|seed)
    if [ "${1}" = seed ] || { [ -z "${CHATTO_API_KEY+x}" ] && [ -z "${CHATTO_SERVER_URL+x}" ]; }; then
      export CHATTO_SERVER_URL="http://127.0.0.1:$CHATTO_DEV_CHATTO_PORT"
      CHATTO_API_KEY=$(cat "$CHATTO_DEV_DATA_ROOT/dev-api.key") || exit 1
      export CHATTO_API_KEY
    fi
    ;;
esac
exec bin/chatto "$@"
