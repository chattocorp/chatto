---
type: performance
---

Profile reads are faster on servers with many accounts. Each server process now keeps decryption keys in memory and can use each one for a maximum of 5 minutes, so the user directory, name search, and message reads do not fetch the same keys again for each request. After the deletion of an account, a server replica that has processed the deletion returns no data of that account. A replica that has not yet processed the deletion can read that account for a maximum of 5 more minutes.
