---
type: upgrade
---

The per-network limit for authentication requests is off by default. To enable it, set `CHATTO_AUTH_REQUEST_RATE_LIMIT_ENABLED=true` or set `request_rate_limit_enabled = true` under `[auth]` in `chatto.toml`. Both password-attempt limits are on by default.

If Chatto runs behind a reverse proxy, set `webserver.trusted_proxies` to the proxy address so features that rate-limit requests by client network can tell those networks apart. For example, without this setting, password attempts for the same login name or email address share one per-network allowance behind the proxy. Attempts from one network can then use up the allowance for a user on another network.

For the Docker Compose example, run `docker inspect "$(docker compose ps -q caddy)"` to find Caddy's IP address on the network it shares with Chatto. Set `CHATTO_WEBSERVER_TRUSTED_PROXIES` to that address in your existing `.env`, then run `docker compose up -d --no-deps chatto`. See [Configure Caddy for client IP addresses](https://docs.chatto.run/guides/deployment/docker-compose/#configure-caddy-for-client-ip-addresses).
