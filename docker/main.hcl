# The workflow runs Bake in the directory of prebuilt image contexts.
variable "REVISION" {}
variable "BUILDER_ID" {}
variable "IMAGE_VERSION" {}
variable "SAVE_RUNTIME_CACHE" {
  default = false
}

target "runtime" {
  matrix = { arch = ["amd64", "arm64"] }
  name = "runtime-${arch}"
  context = "linux-${arch}"
  platforms = ["linux/${arch}"]
  target = "runtime"
  cache-from = ["type=gha,scope=chatto-main-${arch}"]
  cache-to = SAVE_RUNTIME_CACHE ? ["type=gha,scope=chatto-main-${arch},mode=max"] : []
  output = ["type=cacheonly"]
}

# BuildKit shares the runtime steps with the cache targets above. Never
# export the commit-specific binary to the Actions cache.
target "server" {
  matrix = { arch = ["amd64", "arm64"] }
  name = "server-${arch}"
  context = "linux-${arch}"
  platforms = ["linux/${arch}"]
  cache-from = ["type=gha,scope=chatto-main-${arch}"]
  tags = ["ghcr.io/chattocorp/chatto:${REVISION}-${arch}"]
  labels = {
    "org.opencontainers.image.source" = "https://github.com/chattocorp/chatto"
    "org.opencontainers.image.revision" = REVISION
    "org.opencontainers.image.version" = IMAGE_VERSION
    "org.opencontainers.image.licenses" = "AGPL-3.0-or-later"
  }
  # The frontend Docker exporter disables automatic provenance in bake-action.
  attest = ["type=provenance,mode=max,builder-id=${BUILDER_ID}"]
  # Only the gated publish step overrides this with the registry exporter.
  output = ["type=oci,dest=server-${arch}.tar"]
}

# Prepare both platforms alongside the server. Load only the smoke-test
# image. The later client push reuses both builds after the check passes.
target "frontend" {
  matrix = { arch = ["amd64", "arm64"] }
  name = "frontend-${arch}"
  context = "frontend"
  platforms = ["linux/${arch}"]
  tags = arch == "amd64" ? ["chatto-client:check"] : []
  output = arch == "amd64" ? ["type=docker"] : ["type=cacheonly"]
}
