module github.com/chattocorp/chatto/authling

go 1.26.0

tool google.golang.org/protobuf/cmd/protoc-gen-go

require (
	github.com/a-h/templ v0.3.1020
	github.com/chattocorp/chatto/pkg/appconfig v0.0.0
	github.com/chattocorp/chatto/pkg/datacrypto v0.0.0
	github.com/chattocorp/chatto/pkg/events v0.0.0
	github.com/chattocorp/chatto/pkg/jetstreamutil v0.0.0
	github.com/chattocorp/chatto/pkg/jobs v0.0.0
	github.com/chattocorp/chatto/pkg/natsruntime v0.0.0
	github.com/go-jose/go-jose/v4 v4.1.5
	github.com/nats-io/nats-server/v2 v2.14.7
	github.com/nats-io/nats.go v1.56.0
	github.com/rs/cors v1.11.1
	github.com/wneessen/go-mail v0.8.1
	github.com/zitadel/oidc/v3 v3.51.8
	golang.org/x/crypto v0.57.0
	golang.org/x/sync v0.23.0
	golang.org/x/text v0.42.0
	google.golang.org/protobuf v1.36.12
)

tool github.com/a-h/templ/cmd/templ

require (
	github.com/a-h/parse v0.0.0-20250122154542-74294addb73e // indirect
	github.com/andybalholm/brotli v1.1.0 // indirect
	github.com/antithesishq/antithesis-sdk-go v0.8.0-default-no-op // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.2 // indirect
	github.com/caarlos0/env/v11 v11.4.1 // indirect
	github.com/cenkalti/backoff/v4 v4.3.0 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/cli/browser v1.3.0 // indirect
	github.com/fatih/color v1.16.0 // indirect
	github.com/fsnotify/fsnotify v1.7.0 // indirect
	github.com/go-chi/chi/v5 v5.3.2 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/google/go-tpm v0.9.8 // indirect
	github.com/gorilla/securecookie v1.1.2 // indirect
	github.com/jellydator/ttlcache/v3 v3.4.1 // indirect
	github.com/klauspost/compress v1.20.1 // indirect
	github.com/mattn/go-colorable v0.1.13 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/minio/highwayhash v1.0.4 // indirect
	github.com/muhlemmer/gu v0.3.1 // indirect
	github.com/muhlemmer/httpforwarded v0.1.0 // indirect
	github.com/natefinch/atomic v1.0.1 // indirect
	github.com/nats-io/jwt/v2 v2.8.2 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/zitadel/schema v1.3.2 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/otel v1.46.0 // indirect
	go.opentelemetry.io/otel/metric v1.46.0 // indirect
	go.opentelemetry.io/otel/trace v1.46.0 // indirect
	golang.org/x/image v0.46.0 // indirect
	golang.org/x/mod v0.41.0 // indirect
	golang.org/x/net v0.59.0 // indirect
	golang.org/x/oauth2 v0.37.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	golang.org/x/tools v0.49.0 // indirect
)

replace github.com/chattocorp/chatto/pkg/events => ../pkg/events

replace github.com/chattocorp/chatto/pkg/jetstreamutil => ../pkg/jetstreamutil

replace github.com/chattocorp/chatto/pkg/jobs => ../pkg/jobs

replace github.com/chattocorp/chatto/pkg/appconfig => ../pkg/appconfig

replace github.com/chattocorp/chatto/pkg/datacrypto => ../pkg/datacrypto

replace github.com/chattocorp/chatto/pkg/natsruntime => ../pkg/natsruntime
