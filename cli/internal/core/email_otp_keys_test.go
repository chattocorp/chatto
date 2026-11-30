package core

// Key builders that tests use to inspect email OTP records. Production
// builds the same keys with emailOTPCodeKey and emailOTPChallengeKey.

// registrationCodeKey returns the HMAC-derived KV key for one registration code.
func (c *ChattoCore) registrationCodeKey(email, code string) string {
	return c.emailOTPCodeKey(registrationOTPScope, normalizeRegistrationEmail(email), code)
}

func (c *ChattoCore) registrationCodeChallengeKey(email string) string {
	return c.emailOTPChallengeKey(registrationOTPScope, normalizeRegistrationEmail(email))
}

// emailVerificationCodeKey returns the HMAC-derived KV key for one email verification code.
func (c *ChattoCore) emailVerificationCodeKey(userID, email, code string) string {
	return c.emailOTPCodeKey(emailVerificationOTPScope, emailVerificationOTPSubject(userID, email), code)
}
