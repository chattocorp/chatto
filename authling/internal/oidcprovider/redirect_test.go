package oidcprovider

import "testing"

// RFC 8252 sections 7.3 and 8.3: only HTTP redirect URIs on loopback IP
// literals may differ from a registered URI in the port. Everything else,
// including the localhost name, must match exactly.
func TestClientAcceptsRedirectURI(t *testing.T) {
	client := &Client{Redirects: []string{
		"https://client.example/callback",
		"http://127.0.0.1/auth/callback",
		"http://[::1]:8080/auth/callback?app=console",
		"http://localhost:5173/auth/callback",
		"http://127.0.0.2:9000",
	}}
	accepted := []string{
		"https://client.example/callback",
		"http://127.0.0.1/auth/callback",
		"http://127.0.0.1:5173/auth/callback",
		"http://127.0.0.1:65535/auth/callback",
		"http://[::1]/auth/callback?app=console",
		"http://[::1]:49152/auth/callback?app=console",
		"http://localhost:5173/auth/callback",
		"http://127.0.0.2:1",
	}
	rejected := []string{
		"",
		"https://client.example:8443/callback",
		"http://localhost:5174/auth/callback",
		"http://localhost/auth/callback",
		"https://127.0.0.1:5173/auth/callback",
		"HTTP://127.0.0.1:5173/auth/callback",
		"http://127.0.0.1:5173/auth/callback/",
		"http://127.0.0.1:5173/auth/Callback",
		"http://127.0.0.1:5173/auth/callback?x=1",
		"http://127.0.0.1:5173/auth/callback#x",
		"http://127.0.0.1:5173/auth/%63allback",
		"http://127.0.0.1:/auth/callback",
		"http://127.0.0.1:0/auth/callback",
		"http://127.0.0.1:05173/auth/callback",
		"http://127.0.0.1:65536/auth/callback",
		"http://127.0.0.1:+80/auth/callback",
		"http://127.0.0.1:80:80/auth/callback",
		"http://user@127.0.0.1:5173/auth/callback",
		"http://127.0.0.1:5173@attacker.example/auth/callback",
		"http://attacker.example@127.0.0.1/auth/callback",
		"http://127.0.0.1:5173\\@attacker.example/auth/callback",
		"http://127.0.0.2:5173/auth/callback",
		"http://127.1:5173/auth/callback",
		"http://[0:0:0:0:0:0:0:1]:5173/auth/callback?app=console",
		"http://[::1%25lo0]:5173/auth/callback?app=console",
		"http://::1:5173/auth/callback?app=console",
		"http://[::1]:5173/auth/callback",
		"http://[::ffff:127.0.0.1]:5173/auth/callback",
		"http://127.0.0.1:5173",
		"http://127.0.0.2:9000/",
		"//127.0.0.1:5173/auth/callback",
	}
	for _, uri := range accepted {
		if !client.acceptsRedirectURI(uri) {
			t.Errorf("acceptsRedirectURI(%q) = false, want true", uri)
		}
	}
	for _, uri := range rejected {
		if client.acceptsRedirectURI(uri) {
			t.Errorf("acceptsRedirectURI(%q) = true, want false", uri)
		}
	}
}

// A registered non-loopback HTTP URI never gets port relaxation, even if a
// future configuration rule admitted one.
func TestClientAcceptsRedirectURIOnlyRelaxesLoopbackIPLiterals(t *testing.T) {
	client := &Client{Redirects: []string{"http://10.0.0.1:80/cb", "http://chatto.localhost:80/cb"}}
	for _, uri := range []string{"http://10.0.0.1:81/cb", "http://chatto.localhost:81/cb"} {
		if client.acceptsRedirectURI(uri) {
			t.Errorf("acceptsRedirectURI(%q) = true, want false", uri)
		}
	}
}
