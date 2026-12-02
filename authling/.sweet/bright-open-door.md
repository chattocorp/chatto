---
type: feature
---

Your own website or console can now send people straight to Authling signup and skip the consent screen. Clients can send `prompt=create` to start a signed-out person on signup instead of login, and `login_hint` with an email address to fill in the email field. Discovery lists the supported values in `prompt_values_supported`. Set `first_party = true` on a configured `[[oidc.clients]]` entry that belongs to your own service: Authling then records the authorization without asking, and people can still revoke it under Connected apps. CIMD clients cannot be first-party.
