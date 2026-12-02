---
type: feature
---

The administration page of each user has an Activity panel. It lists the account's history, newest first: sign-ins and sign-outs, account creation, profile, email, and password changes, app authorizations and revocations, administrator access changes, and deletion requests. Account creation and email changes show the email address, and app entries show the app name. An entry that an administrator caused links to that administrator.

Authling now records password sign-ins, sign-ins after a password reset, and sign-outs as events, with their time and method only: no IP address, browser name, or location. If Authling cannot record a sign-in, the sign-in fails. These are new event types: upgrade all replicas together, and do not roll back to an earlier version after the upgrade.
