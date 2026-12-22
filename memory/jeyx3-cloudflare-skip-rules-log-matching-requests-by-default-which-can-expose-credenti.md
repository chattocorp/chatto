---
data:
  kind: gotcha
  tags:
    - docs
    - webhooks
id: jeyx3
title: Cloudflare Skip rules log matching requests by default, which can expose credentials in URL paths
---

Incoming webhook URLs contain a credential in the path. When you document or configure a Cloudflare WAF Skip rule for `/webhooks/incoming/`, turn off **Log matching requests**. Otherwise, matching requests appear in Security Events, which can show the path. Cloudflare documents that the API logs these requests when the option is omitted. See [Available skip options](https://developers.cloudflare.com/waf/custom-rules/skip/options/).

Events for challenged or blocked requests can also show the path. Do not share their details. [Chatto's request logger](../cli/internal/http_server/server.go) redacts this path, but it cannot redact the logs of a proxy. See the [webhook guide](../apps/docs-website/src/content/docs/guides/integrations/bot-accounts.mdx) and [ADR-083](../docs/adr/ADR-083-action-limited-bot-incoming-webhooks.md).
