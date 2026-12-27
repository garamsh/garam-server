# The images this repository builds (ADR-0039). A release, the check of
# a pull request and a local build all read this file.
#
# `make image-build` names each image `garam/<name>:ci`. With
# IMAGE_REGISTRY it is a development build of the repository the release
# publishes to (ADR-0134), and its tag is refused unless it is a prefix
# of HEAD or a prerelease no release takes (ADR-0071, ADR-0432): the
# repositories are IMMUTABLE, so a development push of a release's tag
# would take that version from the release for good. release.yml alone
# sets IMAGE_RELEASE. `docker buildx bake` pushes nothing by itself.

variable "IMAGE_RELEASE" { default = "" }

variable "IMAGE_REVISION" { default = "" }

variable "IMAGE_VERSION" { default = "" }

variable "IMAGE_REGISTRY" {
  default = ""
  validation {
    condition     = IMAGE_REGISTRY == "" || length(regexall("^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]+)?$", IMAGE_REGISTRY)) > 0
    error_message = "IMAGE_REGISTRY is not a host[:port]; this file names the path under it."
  }
  validation {
    condition     = IMAGE_REGISTRY == "" || IMAGE_REVISION != ""
    error_message = "A build for a registry needs IMAGE_REVISION, the commit it is built from."
  }
}

variable "IMAGE_TAG" {
  default = ""
  validation {
    condition     = IMAGE_TAG == "" || IMAGE_REGISTRY != ""
    error_message = "IMAGE_TAG names a development tag, and IMAGE_REGISTRY names the registry it is for."
  }
  validation {
    condition     = IMAGE_RELEASE != "" || length(regexall("^v?(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)$", IMAGE_TAG)) == 0
    error_message = "IMAGE_TAG is a release version, which only a release tag publishes (ADR-0039)."
  }
  validation {
    condition     = IMAGE_RELEASE != "" || length(regexall("^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)-(dev|rc)\\.", IMAGE_TAG)) == 0
    error_message = "IMAGE_TAG is a release tag form, which only a release tag publishes (ADR-0432)."
  }
  validation {
    condition = IMAGE_RELEASE != "" || IMAGE_TAG == "" || (
      length(regexall("^[0-9a-f]{7,40}$", IMAGE_TAG)) > 0
      ? substr(IMAGE_REVISION, 0, strlen(IMAGE_TAG)) == IMAGE_TAG
      : strlen(IMAGE_TAG) <= 128 && length(regexall("^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)-([0-9]*[A-Za-z-][0-9A-Za-z-]*|0|[1-9][0-9]*)(\\.([0-9]*[A-Za-z-][0-9A-Za-z-]*|0|[1-9][0-9]*))*$", IMAGE_TAG)) > 0
    )
    error_message = "IMAGE_TAG is neither a prefix of HEAD of 7 to 40 hex digits nor an X.Y.Z-<prerelease> tag."
  }
}

# `gha` reads each image's layers from the GitHub Actions cache, and
# `gha-write` writes them there as well (#1519).
variable "IMAGE_BUILD_CACHE" {
  default = ""
  validation {
    condition     = IMAGE_BUILD_CACHE == "" || IMAGE_BUILD_CACHE == "gha" || IMAGE_BUILD_CACHE == "gha-write"
    error_message = "IMAGE_BUILD_CACHE takes gha or gha-write."
  }
}

variable "TEST_IMAGE_REPOSITORY" { default = "garam-test" }

function "tag" {
  params = []
  result = IMAGE_TAG != "" ? IMAGE_TAG : (IMAGE_REGISTRY != "" ? substr(IMAGE_REVISION, 0, 12) : "ci")
}

function "ref" {
  params = [name]
  result = IMAGE_REGISTRY == "" ? "garam/${name}:${tag()}" : "${IMAGE_REGISTRY}/garam/${name}:${tag()}"
}

function "cache_from" {
  params = [scope]
  result = IMAGE_BUILD_CACHE == "" ? [] : ["type=gha,scope=${scope}"]
}

function "cache_to" {
  params = [scope]
  result = IMAGE_BUILD_CACHE == "gha-write" ? ["type=gha,mode=max,scope=${scope}"] : []
}

# The IMAGE_REVISION and IMAGE_VERSION labels are what the build claims
# rather than a property of the bytes; the check's build claims neither.
function "labels_args" {
  params = []
  result = {
    IMAGE_REVISION = IMAGE_REVISION != "" ? IMAGE_REVISION : null
    IMAGE_VERSION  = IMAGE_VERSION != "" ? IMAGE_VERSION : (IMAGE_REGISTRY != "" ? tag() : null)
  }
}

group "default" {
  targets = ["server", "console", "site", "policy", "chat"]
}

target "server" {
  context    = "."
  dockerfile = "deploy/local/Dockerfile"
  args       = labels_args()
  tags       = [ref("server")]
  cache-from = cache_from("garam/server")
  cache-to   = cache_to("garam/server")
}

# No address is passed to either web image: the `/api/*` target is read
# from GARAM_API_URL when the container starts, so a published image is
# bound to no release name.
target "console" {
  context    = "."
  dockerfile = "deploy/local/Dockerfile.web"
  args       = merge(labels_args(), { APP = "platform-web" })
  tags       = [ref("console")]
  cache-from = cache_from("garam/console")
  cache-to   = cache_to("garam/console")
}

target "site" {
  context    = "."
  dockerfile = "deploy/local/Dockerfile.web"
  args       = merge(labels_args(), { APP = "site-web" })
  tags       = [ref("site")]
  cache-from = cache_from("garam/site")
  cache-to   = cache_to("garam/site")
}

target "policy" {
  context    = "."
  dockerfile = "deploy/local/Dockerfile.policy"
  args       = labels_args()
  tags       = [ref("policy")]
  cache-from = cache_from("garam/policy")
  cache-to   = cache_to("garam/policy")
}

# The server image with chat-web's static build (ADR-0460).
target "chat" {
  context    = "."
  dockerfile = "deploy/local/Dockerfile.chat"
  contexts   = { server = "target:server" }
  tags       = [ref("chat")]
  cache-from = cache_from("garam/chat")
  cache-to   = cache_to("garam/chat")
}

# The test image another repository's CI copies from (ADR-0092), tagged
# with the commit. One linux/amd64 manifest and no attestation beside
# it, which would make the reference an index.
target "test" {
  context    = "."
  dockerfile = "platform/tests/testprincipal/Dockerfile"
  platforms  = ["linux/amd64"]
  attest     = ["type=provenance,disabled=true", "type=sbom,disabled=true"]
  args       = { IMAGE_REVISION = IMAGE_REVISION }
  tags       = ["${TEST_IMAGE_REPOSITORY}:${IMAGE_REVISION}"]
  cache-from = cache_from("garam-test")
  cache-to   = cache_to("garam-test")
}
