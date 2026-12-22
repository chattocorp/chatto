#!/bin/sh
# SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
# SPDX-License-Identifier: Apache-2.0
# Publish this deployment's OAuth identity and link-preview metadata before
# starting the static server.
#
# Generated files go to a runtime directory, not to the web root. Nginx also
# needs /var/run for its pid file, so a read-only root file system needs no
# additional writable mount. nginx.conf serves these files from this directory.
set -eu

runtime=/var/run/chatto-frontend
metadata=$runtime/oauth/frontend-client-metadata.json
origin=${CHATTO_FRONTEND_ORIGIN:-}

canonical_origin() {
    # Accept a DNS hostname and optional port, not a URL with credentials,
    # paths, queries, or fragments. The allowlist also makes JSON insertion safe.
    if ! printf '%s\n' "$1" | awk '
        NR != 1 { invalid = 1 }
        {
            if ($0 !~ /^https:\/\/[A-Za-z0-9.-]+(:[0-9]+)?\/?$/) invalid = 1
            sub(/^https:\/\//, "")
            sub(/\/$/, "")
            count = split($0, authority, ":")
            if (count == 2 && (authority[2] !~ /^[1-9][0-9]*$/ || authority[2] + 0 > 65535)) invalid = 1
            if (length(authority[1]) > 253) invalid = 1
            labels = split(authority[1], hostname, ".")
            for (i = 1; i <= labels; i++) {
                label = hostname[i]
                if (length(label) > 63 || label !~ /^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?$/) invalid = 1
            }
            # Browsers interpret numeric final labels as IPv4 addresses.
            # Require canonical dotted decimal so the client ID stays exact.
            if (hostname[labels] ~ /^[0-9]+$/ || hostname[labels] ~ /^0[xX][0-9a-fA-F]+$/) {
                if (labels != 4) invalid = 1
                for (i = 1; i <= labels; i++) {
                    if (hostname[i] !~ /^(0|[1-9][0-9]*)$/ || hostname[i] + 0 > 255) invalid = 1
                }
            }
        }
        END { exit invalid || NR != 1 }
    '; then
        echo "$2" 'must be an HTTPS origin with a DNS hostname and optional port (1-65535), without credentials, path, query, or fragment.' >&2
        exit 1
    fi

    # Match the canonical origin that browsers use to construct the client ID.
    origin=$(printf '%s' "${1%/}" | tr '[:upper:]' '[:lower:]')
    printf '%s' "${origin%:443}"
}

locked=${CHATTO_FRONTEND_SERVERS_LOCKED:-false}
case $locked in
    true|false) ;;
    *) echo 'CHATTO_FRONTEND_SERVERS_LOCKED must be true or false.' >&2; exit 1 ;;
esac

servers=
hostnames=
entry=0
remaining=${CHATTO_FRONTEND_SERVERS:-}
if [ -n "$remaining" ]; then
    while :; do
        entry=$((entry + 1))
        value=${remaining%%,*}
        value=${value#"${value%%[! ]*}"}
        value=${value%"${value##*[! ]}"}
        # Identify invalid input by position. It may contain credentials.
        server=$(canonical_origin "$value" "CHATTO_FRONTEND_SERVERS entry $entry")
        case ,$servers, in
            *,"$server",*) ;;
            *)
                authority=${server#https://}
                hostname=${authority%:*}
                case ,$hostnames, in
                    *,"$hostname",*)
                        echo "CHATTO_FRONTEND_SERVERS entry $entry repeats a hostname with a different port. Use one origin per hostname." >&2
                        exit 1
                        ;;
                esac
                hostnames=${hostnames:+$hostnames,}$hostname
                servers=${servers:+$servers,}$server
                ;;
        esac
        case $remaining in
            *,*) remaining=${remaining#*,} ;;
            *) break ;;
        esac
    done
    if [ -z "$origin" ]; then
        echo 'Warning: CHATTO_FRONTEND_ORIGIN is unset. Remote sign-in will not work.' >&2
    fi
elif [ "$locked" = true ]; then
    echo 'CHATTO_FRONTEND_SERVERS_LOCKED=true requires CHATTO_FRONTEND_SERVERS.' >&2
    exit 1
fi

if [ -n "$origin" ]; then
    origin=$(canonical_origin "$origin" CHATTO_FRONTEND_ORIGIN)
    mkdir -p "$(dirname "$metadata")"
    cat > "$metadata" <<EOF
{
  "client_id": "$origin/oauth/frontend-client-metadata.json",
  "client_name": "Chatto Web",
  "client_uri": "$origin",
  "application_type": "web",
  "redirect_uris": ["$origin/servers/callback?mode=popup"],
  "token_endpoint_auth_method": "none",
  "grant_types": ["authorization_code", "refresh_token"],
  "response_types": ["code"]
}
EOF
else
    # A container can restart with a different environment and the same files.
    rm -f "$metadata"
fi

# Link previews. Every start renders the SPA document from the unmodified
# build output, so a restart with different values replaces the earlier tags.
document=$runtime/200.html
template=/usr/share/nginx/200.html.template
title=${CHATTO_FRONTEND_TITLE:-Chatto}
description=${CHATTO_FRONTEND_DESCRIPTION:-Chat with your teams and communities. Sign in to any Chatto server and keep all your conversations in one place.}
image=${CHATTO_FRONTEND_IMAGE:-/icons/social-preview.png}

case $image in
    https://*) ;;
    /*) image=${origin:+$origin$image} ;;
    *)
        echo 'CHATTO_FRONTEND_IMAGE must be an HTTPS URL or a path that starts with /.' >&2
        exit 1
        ;;
esac

escape_html() {
    printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g' \
        -e 's/"/\&quot;/g' -e "s/'/\&#39;/g" | tr '\n\r\t' '   '
}

meta() {
    printf '<meta %s="%s" content="%s" />\n' "$1" "$2" "$(escape_html "$3")"
}

mkdir -p "$runtime"
tags=$(
    printf '<title>%s</title>\n' "$(escape_html "$title")"
    printf '<meta name="description" content="%s" />\n' "$(escape_html "$description")"
    meta property og:type website
    meta property og:site_name "$title"
    meta property og:title "$title"
    meta property og:description "$description"
    if [ -n "$origin" ]; then meta property og:url "$origin/"; fi
    if [ -n "$image" ]; then
        meta property og:image "$image"
        meta name twitter:card summary_large_image
        meta name twitter:image "$image"
    else
        meta name twitter:card summary
    fi
    meta name twitter:title "$title"
    meta name twitter:description "$description"
)
# Replace the block of default tags, including its markers. index() matches
# literal text, and ENVIRON avoids escape processing of the values.
config=$(
    meta name chatto-servers "$servers"
    meta name chatto-servers-locked "$locked"
)
if ! TAGS=$tags CONFIG=$config SERVERS=$servers awk '
    { doc = doc $0 "\n" }
    END {
        marker = "<!-- FRONTEND_CONFIG_PLACEHOLDER -->"
        pos = index(doc, marker)
        if (pos) doc = substr(doc, 1, pos - 1) ENVIRON["CONFIG"] substr(doc, pos + length(marker))
        else if (ENVIRON["SERVERS"] != "") {
            print "Missing FRONTEND_CONFIG_PLACEHOLDER." > "/dev/stderr"
            exit 1
        }
        start = index(doc, "<!-- OG_META_START -->")
        end = index(doc, "<!-- OG_META_END -->")
        if (!start || end < start) {
            print FILENAME " has no OG_META_START and OG_META_END block." > "/dev/stderr"
            exit 1
        }
        printf "%s%s%s", substr(doc, 1, start - 1), ENVIRON["TAGS"], substr(doc, end + 20)
    }
' "$template" > "$document.tmp"; then
    exit 1
fi
mv "$document.tmp" "$document"
# gzip_static would serve an older compressed copy before the new document.
rm -f "$document.gz"
if command -v gzip > /dev/null; then gzip -c "$document" > "$document.gz"; fi

exec "$@"
