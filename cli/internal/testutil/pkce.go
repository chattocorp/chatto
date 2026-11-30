package testutil

import (
	"crypto/sha256"
	"encoding/base64"
)

// GenerateCodeChallenge computes the S256 code challenge for a given verifier.
// This is a convenience for tests; clients compute this themselves.
func GenerateCodeChallenge(verifier string) string {
	hash := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}
