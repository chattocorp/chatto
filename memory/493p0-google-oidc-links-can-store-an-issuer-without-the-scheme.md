---
data:
  kind: gotcha
  tags:
    - oidc
    - authentication
id: 493p0
title: Google OIDC links can store an issuer without the scheme
---

When the configured issuer is `https://accounts.google.com`, go-oidc also accepts `accounts.google.com`. [The callback](../cli/internal/http_server/oidc.go) uses the verified token issuer as the external identity namespace. Keep the stored lookup key. For checks that prevent a second automatic link from the same provider, account for both forms. See [TestProviderEmailMatchOIDCIssuerGuards](../cli/internal/core/verified_emails_test.go).
