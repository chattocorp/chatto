package config

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/caarlos0/env/v11"
	"github.com/pelletier/go-toml/v2"
)

// CheckConfig checks names before running the normal configuration loader. It
// makes no network connections. Deprecated aliases fail this opt-in check, but
// remain accepted by ReadConfig. Diagnostics never include configuration values.
// An explicit path must exist; an absent default file permits ENV-only checks.
func CheckConfig(path string) error {
	explicit := path != ""
	if !explicit {
		path = "chatto.toml"
	}
	data, err := os.ReadFile(path)
	if err != nil && (explicit || !errors.Is(err, os.ErrNotExist)) {
		return errors.New("cannot read configuration file; check the path and file permissions")
	}
	var document map[string]any
	if err := toml.Unmarshal(data, &document); err != nil {
		// Only report the position. Parser errors may quote source text.
		if syntax, ok := errors.AsType[*toml.DecodeError](err); ok {
			line, column := syntax.Position()
			return fmt.Errorf("invalid TOML syntax at line %d, column %d (values omitted)", line, column)
		}
		return errors.New("invalid TOML syntax; check the configuration file (values omitted)")
	}
	var diagnostics []string
	checkTOMLNames(document, reflect.TypeFor[ChattoConfig](), "", "", &diagnostics)
	diagnostics = append(diagnostics, checkEnvNames(os.Environ())...)
	sort.Strings(diagnostics)
	if len(diagnostics) > 0 {
		return errors.New(strings.Join(diagnostics, "\n"))
	}
	_, err = ReadServerConfig(path)
	if err == nil {
		return nil
	}
	if p, ok := err.(problem); ok {
		return fmt.Errorf("%s\n(values omitted)", p)
	}
	// Ask the same decoders about isolated settings only on failure. Their
	// messages may contain values, and ENV field names like Port are ambiguous.
	if _, ok := errors.AsType[env.AggregateError](err); ok {
		for _, entry := range os.Environ() {
			name, value, _ := strings.Cut(entry, "=")
			if !strings.HasPrefix(name, "CHATTO_") {
				continue
			}
			var cfg ChattoConfig
			isolated := env.ParseWithOptions(&cfg, env.Options{Environment: map[string]string{name: value}})
			if parse, ok := errors.AsType[env.ParseError](isolated); ok {
				diagnostics = append(diagnostics, name+" "+typeRequirement(parse.Type))
			}
		}
	} else {
		// Custom TOML text parsers can return plain errors without a position.
		checkTOMLTypes(document, reflect.TypeFor[ChattoConfig](), "", &diagnostics)
	}
	if len(diagnostics) > 0 {
		sort.Strings(diagnostics)
		return errors.New(strings.Join(diagnostics, "\n") + "\n(values omitted)")
	}
	if decode, ok := errors.AsType[*toml.DecodeError](err); ok {
		line, column := decode.Position()
		return fmt.Errorf("invalid TOML type or format at line %d, column %d (values omitted)", line, column)
	}
	return errors.New("configuration decoding failed; check the configuration reference (values omitted)")
}

// Decode a single setting in its original parent type, preserving custom
// UnmarshalText rules. Use schema keys and array positions for diagnostics.
func checkTOMLTypes(document map[string]any, t reflect.Type, prefix string, diagnostics *[]string) {
	fields := configFields(t)
	for name, value := range document {
		field, ok := fields[name]
		if !ok {
			continue
		}
		path := prefix + name
		typ := field.Type
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		if table, ok := value.(map[string]any); ok && typ.Kind() == reflect.Struct {
			checkTOMLTypes(table, typ, path+".", diagnostics)
			continue
		}
		if list, ok := value.([]any); ok && typ.Kind() == reflect.Slice && typ.Elem().Kind() == reflect.Struct {
			for i, item := range list {
				indexed := fmt.Sprintf("%s[%d]", path, i)
				if table, ok := item.(map[string]any); ok {
					checkTOMLTypes(table, typ.Elem(), indexed+".", diagnostics)
				} else {
					*diagnostics = append(*diagnostics, indexed+" must be a table")
				}
			}
			continue
		}
		data, err := toml.Marshal(map[string]any{name: value})
		if err == nil && toml.Unmarshal(data, reflect.New(t).Interface()) != nil {
			*diagnostics = append(*diagnostics, path+" "+typeRequirement(typ))
		}
	}
}

func typeRequirement(t reflect.Type) string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t {
	case reflect.TypeFor[Duration]():
		return "must be a duration such as 30m or 7d"
	case reflect.TypeFor[ByteSize]():
		return "must be a byte size such as 25MiB"
	case reflect.TypeFor[ByteSizeLimit]():
		return "must be a positive byte size or -1"
	}
	switch t.Kind() {
	case reflect.Bool:
		return "must be a boolean (true or false)"
	case reflect.Int, reflect.Int64, reflect.Uint, reflect.Uint64:
		return "must be an integer"
	case reflect.String:
		return "must be a string"
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Struct {
			return "must be an array of tables"
		}
		return "must be an array of strings"
	case reflect.Struct:
		return "must be a table"
	default:
		return "has an invalid type or format"
	}
}

// Retired settings are listed even when absent from the schema so operators get
// migration instructions instead of a generic unknown-name message.
var deprecatedTOML = map[string]string{
	"limits.max_users":                  "use core.accounts.max_users",
	"video.max_upload_size":             "set core.assets.max_upload_size to the desired limit for all files and remove video.max_upload_size",
	"livekit.instance_id":               "use livekit.server_id",
	"livekit.webhook_url":               "remove this unused setting; configure webhook.urls in LiveKit",
	"auth.providers[].provider_options": "remove this unused setting; use documented auth.providers fields",
	"bootstrap.instance":                "use bootstrap.server",
	"bootstrap.users[].instance_role":   "use bootstrap.users[].server_role",
	"operator_api.socket_mode":          "remove this setting; the socket always uses mode 0600",
}

func configFields(t reflect.Type) map[string]reflect.StructField {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	fields := map[string]reflect.StructField{}
	if t.Kind() != reflect.Struct {
		return fields
	}
	for field := range t.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("toml"), ",")
		if field.IsExported() && name != "" && name != "-" {
			fields[name] = field
		}
	}
	return fields
}

// schemaPath uses [] for array entries; displayPath keeps their numeric index.
func checkTOMLNames(document map[string]any, t reflect.Type, schemaPath, displayPath string, diagnostics *[]string) {
	fields := configFields(t)
	for name, value := range document {
		schemaKey, displayKey := schemaPath+name, displayPath+name
		if replacement, ok := deprecatedTOML[schemaKey]; ok {
			*diagnostics = append(*diagnostics, fmt.Sprintf("TOML %q is deprecated: %s", displayKey, replacement))
		}
		field, ok := fields[name]
		if !ok {
			if _, deprecated := deprecatedTOML[schemaKey]; !deprecated {
				*diagnostics = append(*diagnostics, fmt.Sprintf("unknown TOML key %q; remove it or use a documented configuration key", displayKey))
			}
			continue
		}
		fieldType := field.Type
		for fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		}
		switch v := value.(type) {
		case map[string]any:
			if fieldType.Kind() != reflect.Struct {
				*diagnostics = append(*diagnostics, displayKey+" "+typeRequirement(fieldType)+" (values omitted)")
				continue
			}
			checkTOMLNames(v, fieldType, schemaKey+".", displayKey+".", diagnostics)
		case []any:
			if fieldType.Kind() != reflect.Slice || fieldType.Elem().Kind() != reflect.Struct {
				continue
			}
			for i, item := range v {
				if table, ok := item.(map[string]any); ok {
					checkTOMLNames(table, fieldType.Elem(), schemaKey+"[].", fmt.Sprintf("%s[%d].", displayKey, i), diagnostics)
				}
			}
		}
	}
}

func taggedEnvNames(t reflect.Type, names map[string]bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for field := range t.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("env"), ",")
		if name == "-" {
			continue
		}
		if name != "" {
			names[name] = true
		}
		taggedEnvNames(field.Type, names)
	}
}

func checkEnvNames(environ []string) []string {
	names := map[string]bool{"CHATTO_BOOTSTRAP_SERVER_NAME": true, "CHATTO_BOOTSTRAP_SERVER_ROOMS": true}
	taggedEnvNames(reflect.TypeFor[ChattoConfig](), names)
	deprecated := map[string]string{
		"CHATTO_LIMITS_MAX_USERS":         "use CHATTO_CORE_ACCOUNTS_MAX_USERS",
		"CHATTO_VIDEO_MAX_UPLOAD_SIZE":    "set CHATTO_CORE_ASSETS_MAX_UPLOAD_SIZE to the desired limit for all files and remove CHATTO_VIDEO_MAX_UPLOAD_SIZE",
		"CHATTO_LIVEKIT_INSTANCE_ID":      "use CHATTO_LIVEKIT_SERVER_ID",
		"CHATTO_LIVEKIT_WEBHOOK_URL":      "remove this unused setting; configure webhook.urls in LiveKit",
		"CHATTO_OPERATOR_API_SOCKET_MODE": "remove this setting; the socket always uses mode 0600",
	}
	for _, field := range []string{"ENABLED", "LABEL", "ISSUER_URL", "CLIENT_ID", "CLIENT_SECRET"} {
		deprecated["CHATTO_AUTH_OIDC_"+field] = "use CHATTO_AUTH_PROVIDERS_<index>_<field>; indexes start at 0"
	}
	var diagnostics []string
	indices := map[string]map[int]bool{}
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(name, "CHATTO_") {
			continue
		}
		if replacement, ok := deprecated[name]; ok {
			diagnostics = append(diagnostics, fmt.Sprintf("ENV %q is deprecated: %s", name, replacement))
			continue
		}
		if names[name] {
			continue
		}
		known := false
		for prefix, typ := range map[string]reflect.Type{
			"CHATTO_AUTH_PROVIDERS_":  reflect.TypeFor[AuthProviderConfig](),
			"CHATTO_BOOTSTRAP_USERS_": reflect.TypeFor[BootstrapUser](),
			"CHATTO_BOOTSTRAP_BOTS_":  reflect.TypeFor[BootstrapBot](),
		} {
			if !strings.HasPrefix(name, prefix) {
				continue
			}
			index, field, ok := strings.Cut(strings.TrimPrefix(name, prefix), "_")
			n, err := parseEnvIndex(index)
			if !ok || err != nil {
				break
			}
			// These fields are supported by the manual indexed loaders, not env tags.
			_, known = configFields(typ)[strings.ToLower(field)]
			known = known && field == strings.ToUpper(field)
			if prefix == "CHATTO_BOOTSTRAP_USERS_" && field == "INSTANCE_ROLE" {
				known = false
			}
			if known {
				if indices[prefix] == nil {
					indices[prefix] = map[int]bool{}
				}
				indices[prefix][n] = true
			}
			if prefix == "CHATTO_AUTH_PROVIDERS_" && field == "PROVIDER_OPTIONS" {
				diagnostics = append(diagnostics, fmt.Sprintf("ENV %q is deprecated: remove this unused setting; use documented provider fields", name))
				known = true
			}
			break
		}
		if !known {
			diagnostics = append(diagnostics, fmt.Sprintf("unknown ENV name %q; remove it or use a documented CHATTO_ variable (indexed fields use <index>_<field>)", name))
		}
	}
	for prefix, present := range indices {
		for i := 0; i < len(present); i++ {
			if !present[i] {
				diagnostics = append(diagnostics, fmt.Sprintf("ENV %s* indexes must be contiguous starting at 0; missing index %d", prefix, i))
				break
			}
		}
	}
	return diagnostics
}
