package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/connectapi"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

var operatorOutputJSON bool

func init() {
	rootCmd.AddCommand(&cobra.Command{Use: "operator", Hidden: true, DisableFlagParsing: true, RunE: func(*cobra.Command, []string) error {
		return errors.New("remove 'operator' from the command and set CHATTO_SERVER_URL and CHATTO_API_KEY for the public API")
	}})
}

func addAPICommand(cmd *cobra.Command) {
	cmd.Long = cmd.Short + ". Set CHATTO_SERVER_URL and CHATTO_API_KEY in the process environment."
	cmd.PersistentFlags().BoolVar(&operatorOutputJSON, "json", false, "print JSON output")
	cmd.PersistentPreRunE = func(*cobra.Command, []string) error { _, _, err := apiDestination(); return err }
	rootCmd.AddCommand(cmd)
}

// apiDestination returns a canonical origin for both requests and import journals.
// Plaintext requests require literal loopback addresses to avoid DNS and proxy hops.
func apiDestination() (string, string, error) {
	raw := os.Getenv("CHATTO_SERVER_URL")
	u, err := url.Parse(raw)
	invalid := errors.New("set CHATTO_SERVER_URL to an HTTPS origin or an HTTP loopback IP origin")
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#%") || (u.Path != "" && u.Path != "/") || strings.HasSuffix(u.Host, ":") {
		return "", "", invalid
	}
	host := strings.ToLower(u.Hostname())
	ip, ipErr := netip.ParseAddr(host)
	if u.Scheme != "https" && !(u.Scheme == "http" && ipErr == nil && ip.IsLoopback()) {
		return "", "", invalid
	}
	if ipErr == nil {
		host = ip.String()
		if ip.Is6() {
			host = "[" + host + "]"
		}
	} else if strings.ContainsAny(u.Host, "[]") {
		return "", "", invalid
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return "", "", invalid
		}
		if !(port == 443 && u.Scheme == "https" || port == 80 && u.Scheme == "http") {
			host += fmt.Sprintf(":%d", port)
		}
	}
	key := os.Getenv("CHATTO_API_KEY")
	if key == "" || strings.IndexFunc(key, func(r rune) bool { return r <= 32 || r >= 127 }) >= 0 {
		return "", "", errors.New("set CHATTO_API_KEY to a single API key")
	}
	return u.Scheme + "://" + host, key, nil
}

type apiTransport struct {
	*http.Transport
	key string
}

func (t apiTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+t.key)
	return t.Transport.RoundTrip(r)
}

func newOperatorHTTPClient() (*http.Client, string, error) {
	origin, key, err := apiDestination()
	if err != nil {
		return nil, "", err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{
		Transport:     apiTransport{transport, key},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("Chatto API redirects are disabled") },
	}
	return client, origin + connectapi.Prefix, nil
}

func apiClient[T any](create func(connect.HTTPClient, string, ...connect.ClientOption) T) (T, error) {
	h, base, err := newOperatorHTTPClient()
	if err != nil {
		var zero T
		return zero, err
	}
	return create(h, base), nil
}

func operatorRequest[T any](msg *T) *connect.Request[T] { return connect.NewRequest(msg) }

// Keep the command's JSON fields independent of the RPC response envelope.
// Protobuf values must retain protobuf JSON semantics (timestamps, enums and int64).
type cliFields map[string]any

func cliJSON(value any) ([]byte, error) {
	if msg, ok := value.(proto.Message); ok {
		return protojson.Marshal(msg)
	}
	if fields, ok := value.(cliFields); ok {
		encoded := map[string]json.RawMessage{}
		for k, v := range fields {
			b, err := cliJSON(v)
			if err != nil {
				return nil, err
			}
			encoded[k] = b
		}
		return json.Marshal(encoded)
	}
	return json.Marshal(value)
}

func protoList[T proto.Message](items []T) ([]json.RawMessage, error) {
	var out []json.RawMessage
	for _, item := range items {
		b, err := protojson.Marshal(item)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func printOperatorOutput(out io.Writer, message any, human func()) error {
	if !operatorOutputJSON {
		human()
		return nil
	}
	b, err := cliJSON(message)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(json.RawMessage(b))
}
