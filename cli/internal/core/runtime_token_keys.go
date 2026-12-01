package core

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// runtimeTokenKey derives a RUNTIME_STATE key from a raw token with an HMAC of
// [core].secret_key. The key prefix is the domain separator. RUNTIME_STATE
// stores no raw token, so a restored backup can match tokens only when the
// server keeps the same secret key.
func (c *ChattoCore) runtimeTokenKey(prefix, token string) string {
	scope := strings.TrimSuffix(prefix, ".")
	return prefix + c.runtimeTokenHash(scope, token)
}

func (c *ChattoCore) runtimeTokenHash(scope, token string) string {
	mac := hmac.New(sha256.New, []byte(c.config.SecretKey))
	_, _ = mac.Write([]byte(scope))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))
}
