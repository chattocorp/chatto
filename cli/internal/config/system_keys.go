package config

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"strings"
)

// SystemKeyPrefix is reserved for Connect-only credentials.
const SystemKeyPrefix = "cht_SK_"
const systemKeysEnv = "CHATTO_SYSTEM_API_KEYS"
const verifierPrefix = "sha256:"

var systemName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

// SystemAPIKey contains a non-personal audit label, verifier and mandatory
// client networks. The server never needs the bearer secret in configuration.
type SystemAPIKey struct {
	Name         string   `toml:"name" json:"name"`
	KeyHash      string   `toml:"key_hash" json:"key_hash"`
	AllowedCIDRs []string `toml:"allowed_cidrs" json:"allowed_cidrs"`
}

// GenerateSystemKey returns the show-once bearer and its configuration hash.
func GenerateSystemKey() (secret, verifier string) {
	var raw [32]byte
	rand.Read(raw[:])
	secret = SystemKeyPrefix + base64.RawURLEncoding.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(secret))
	return secret, verifierPrefix + hex.EncodeToString(hash[:])
}

func applySystemKeysEnv(c *ChattoConfig) error {
	raw, set := os.LookupEnv(systemKeysEnv)
	if !set {
		return nil
	}
	var entries []SystemAPIKey
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&entries) != nil || entries == nil || dec.Decode(new(any)) != io.EOF {
		return errors.New(systemKeysEnv + " must be a JSON array of system key entries")
	}
	c.SystemAPIKeys = entries
	return nil
}

// SystemKeys is the immutable authentication policy for one server process.
type SystemKeys struct {
	keys    []systemKey
	proxies []netip.Prefix
}

type systemKey struct {
	name     string
	hash     [sha256.Size]byte
	networks []netip.Prefix
}

// Normalize mapped addresses before checking the width. A mapped /96 is
// the entire IPv4 space and cannot be an allowed client network.
func systemPrefix(value string, proxy bool) (netip.Prefix, error) {
	invalid := errors.New("invalid or unrestricted network")
	p, err := netip.ParsePrefix(value)
	if err != nil && proxy {
		a, e := netip.ParseAddr(value)
		if e != nil || a.Zone() != "" {
			return p, invalid
		}
		p = netip.PrefixFrom(a, a.BitLen())
	} else if err != nil {
		return p, invalid
	}
	if p.Addr().Is4In6() {
		if p.Bits() < 96 {
			return p, invalid
		}
		p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
	}
	if p.Bits() == 0 {
		return p, invalid
	}
	return p.Masked(), nil
}

// CompileSystemKeys validates all entries before accepting any of them.
// Diagnostics identify only the field and the entry position.
func (c *ChattoConfig) CompileSystemKeys() (SystemKeys, error) {
	var policy SystemKeys
	if len(c.SystemAPIKeys) == 0 {
		return policy, nil
	}
	for i, value := range c.Webserver.TrustedProxies {
		p, err := systemPrefix(strings.TrimSpace(value), true)
		if err != nil {
			return SystemKeys{}, fmt.Errorf("webserver.trusted_proxies[%d]: invalid or unrestricted system key proxy", i)
		}
		policy.proxies = append(policy.proxies, p)
	}
	names := map[string]bool{}
	hashes := map[[sha256.Size]byte]bool{}
	for i, entry := range c.SystemAPIKeys {
		if !systemName.MatchString(entry.Name) || names[entry.Name] || strings.HasPrefix(entry.Name, SystemKeyPrefix) {
			return SystemKeys{}, fmt.Errorf("system_api_keys[%d].name: invalid or duplicate audit identifier", i)
		}
		names[entry.Name] = true
		key := systemKey{name: entry.Name}
		encoded, ok := strings.CutPrefix(entry.KeyHash, verifierPrefix)
		if !ok || len(encoded) != hex.EncodedLen(len(key.hash)) {
			return SystemKeys{}, fmt.Errorf("system_api_keys[%d].key_hash: expected sha256 verifier", i)
		}
		if _, err := hex.Decode(key.hash[:], []byte(encoded)); err != nil || hashes[key.hash] {
			return SystemKeys{}, fmt.Errorf("system_api_keys[%d].key_hash: invalid or duplicate verifier", i)
		}
		hashes[key.hash] = true
		if len(entry.AllowedCIDRs) == 0 {
			return SystemKeys{}, fmt.Errorf("system_api_keys[%d].allowed_cidrs: at least one network is required", i)
		}
		for j, value := range entry.AllowedCIDRs {
			p, err := systemPrefix(value, false)
			if err != nil {
				return SystemKeys{}, fmt.Errorf("system_api_keys[%d].allowed_cidrs[%d]: invalid or unrestricted network", i, j)
			}
			key.networks = append(key.networks, p)
		}
		policy.keys = append(policy.keys, key)
	}
	return policy, nil
}

// TrustedProxy reports whether this hop must supply forwarding evidence.
func (s SystemKeys) TrustedProxy(addr netip.Addr) bool {
	for _, p := range s.proxies {
		if p.Contains(addr.Unmap()) {
			return true
		}
	}
	return false
}

// Authenticate checks every verifier and only that key's client networks.
func (s SystemKeys) Authenticate(token string, client netip.Addr) (string, bool) {
	raw, ok := strings.CutPrefix(token, SystemKeyPrefix)
	if !ok || len(raw) != base64.RawURLEncoding.EncodedLen(32) || !client.IsValid() || client.Zone() != "" || s.TrustedProxy(client) {
		return "", false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil || len(b) != 32 {
		return "", false
	}
	digest := sha256.Sum256([]byte(token))
	var name string
	for _, key := range s.keys {
		match := subtle.ConstantTimeCompare(digest[:], key.hash[:])
		for _, p := range key.networks {
			if p.Contains(client.Unmap()) && match == 1 {
				name = key.name
			}
		}
	}
	return name, name != ""
}
