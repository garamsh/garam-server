{{/*
The base name every object takes, and the labels every object carries.
Kept here because a workload's Service name is what another workload
dials: `serve api` and `serve machine` reach the policy service at its
Service, so the name has one definition rather than several.
*/}}

{{- define "garam.fullname" -}}
{{- if eq .Release.Name .Chart.Name -}}
{{- .Release.Name -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name -}}
{{- end -}}
{{- end -}}

{{/*
The name of one workload's objects: the release-scoped base above with
that workload's own word after it.

The base is truncated here rather than in `garam.fullname`, because the
63-character limit applies to the whole name and every caller appends
its word after the helper returns. Truncating the base alone was a
guard that could not fire: Helm caps a release name at 53, so
`<release>-garam` reaches 59 and never met a `trunc 63`, while
`<release>-garam-machine` reached 67 and the apiserver refused it —
`helm template` renders that name and only an apply reports it.

63 is the limit that binds every object here, though for three
different reasons: a Service name is a DNS-1035 label; a Job's name is
copied into its pods' `job-name` label, and a label value is capped at
63 bytes; a Deployment name is a DNS subdomain, but the apiserver warns
above 63 because the name reaches pod hostnames.

The word is never truncated. It is what tells one workload's objects
from another's, and shortening it would collide them.
*/}}
{{- define "garam.name" -}}
{{- printf "%s-%s" (include "garam.fullname" .root | trunc (int (sub 62 (len .word))) | trimSuffix "-") .word -}}
{{- end -}}

{{- define "garam.selectorLabels" -}}
app.kubernetes.io/name: {{ .root.Chart.Name }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "garam.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .root.Chart.Name .root.Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
{{ include "garam.selectorLabels" . }}
{{- end -}}

{{/*
One image reference, read from the block under `image` the caller
names. A digest is optional and renders after the tag rather than in
place of it: `repository:tag@digest` is the form a kubelet resolves by
digest, so the tag goes on naming the version a deployment chose and
the digest decides which bytes that name resolves to.
*/}}
{{- define "garam.image" -}}
{{- $image := index .root.Values.image .name -}}
{{- $repository := required (printf "image.%s.repository is required: the chart names no registry, so a deployment sets it to <registry>/garam/<image> (an empty one renders `image: :<tag>`, which is not a reference any registry resolves)" .name) $image.repository -}}
{{- $tag := required (printf "image.%s.tag is required: the version a deployment runs is its own to name, and a default would go on naming one release after the next lands (ADR-0039)" .name) $image.tag -}}
{{- printf "%s:%s" $repository $tag -}}
{{- with $image.digest -}}@{{ . }}{{- end -}}
{{- end -}}

{{/*
The one DSN every database-reading process takes. It names a Secret the
cluster already holds; the value never passes through this chart.
*/}}
{{- define "garam.databaseEnv" -}}
- name: GARAM_DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ required "database.secretName is required: it names the Secret holding the connection string" .Values.database.secretName }}
      key: {{ required "database.secretKey is required" .Values.database.secretKey }}
{{- end -}}

{{/*
The policy service's own DSN, read by `policy serve` and `policy
migrate` alike. It keeps a database of its own (ADR-0130), so it takes
no part in `database` above, and it names a Secret the cluster already
holds.
*/}}
{{- define "garam.policyDatabaseEnv" -}}
- name: POLICY_DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ required "policy.database.secretName is required: it names the Secret holding the policy service's connection string" .Values.policy.database.secretName }}
      key: {{ required "policy.database.secretKey is required" .Values.policy.database.secretKey }}
{{- end -}}

{{/*
The operator exchange's token endpoint (ADR-0102), read by `serve api`,
which names it in every key it issues, and by `serve machine`, which
compares every assertion's aud with it byte for byte. One value renders
both, so the two cannot disagree. Unset renders nothing, and the binary
then issues no key and answers the exchange 503.

Set, it is held to what the binary's ParseTokenEndpoint accepts: an
https URL with a host and no user information, opaque part, query or
fragment. urlParse reports none of the binary's three empty cases — a
bare `@`, `?` or `#` — so each is read off the string: an `@` before
the first `/` after `://` is user information, and a `?` or `#`
anywhere is a query or a fragment. A value net/url cannot parse at all
is refused by urlParse itself, with its own message rather than this
one.

Indented for a container's env list, the one depth both callers use,
so an unset value leaves no blank line behind.
*/}}
{{- define "garam.machineTokenUrlEnv" -}}
{{- with .Values.machine.tokenUrl }}
{{- $u := urlParse . }}
{{- if or (ne $u.scheme "https") (not $u.host) (regexMatch "^[^:]*://[^/]*@" .) $u.opaque (contains "?" .) (contains "#" .) }}
{{- fail (printf "machine.tokenUrl %q is refused: it must be an absolute https URL with a host and no user information, query or fragment, the shape serve api and serve machine accept at startup (ADR-0102)" .) }}
{{- end }}
            - name: GARAM_MACHINE_TOKEN_URL
              value: {{ . | quote }}
{{- end }}
{{- end -}}

{{/*
Refuses the values of the default bot cluster, which garam no longer
ships (garam ADR-0350): a values file that still sets one would be read
as silence and leave a deployment without the cluster it asked for, so
the render stops and names the value. Included by the two workloads that
read the setting no more, so a render of either refuses.
*/}}
{{- define "garam.removedDefaultCluster" -}}
{{- if hasKey .Values "defaultCluster" }}
{{- fail (printf "defaultCluster %v is refused: garam ships no default bot cluster (garam ADR-0350), so delete the value" .Values.defaultCluster) }}
{{- end }}
{{- if .Values.api.defaultClusterDefinitionsRelease }}
{{- fail (printf "api.defaultClusterDefinitionsRelease %v is refused: garam ships no default bot cluster (garam ADR-0350), so delete the value" .Values.api.defaultClusterDefinitionsRelease) }}
{{- end }}
{{- end -}}

{{/*
garam's OIDC issuer (ADR-0141), read by `serve api` and `serve machine`
from one value, so the two cannot disagree. Unset renders nothing and
the issuer stays off.

Set, it is held to what `identityIssuer` in platform/internal/cli
refuses at start, in the order it refuses: a value that differs from
the policy token issuer, no signing key file, a spelling other than
`ParseIssuer`'s one, and a value equal to the machine issuer. The
caller passes the signing key file it renders and the value that names
it, since the two workloads take theirs from different values.

`ParseIssuer` accepts only a string equal to `https://<host>/api` for
the host it parses, so that comparison covers user information, query,
fragment and a trailing slash; the other terms name the cases it lists.

The second key (ADR-0334) renders beside the issuer, and only with it:
`identitySecondKey` reads it once the issuer is on, so a file named
with no issuer would publish nothing, which a deployment that named one
has not asked for, and the render refuses it. A time with no file is
refused whatever else is set, as the binary refuses it at start.

Indented for a container's env list, the one depth both callers use,
so an unset value leaves no blank line behind.
*/}}
{{- define "garam.identityIssuerEnv" -}}
{{- $issuer := .root.Values.identity.issuer }}
{{- $second := .root.Values.identity.secondKey }}
{{- if and $second.until (not $second.file) }}
{{- fail (printf "identity.secondKey.until %q is set and identity.secondKey.file is not: the time ends a second key, and with no key it ends nothing, so serve api and serve machine refuse it at start (ADR-0334)" (toString $second.until)) }}
{{- end }}
{{- if and $second.file (not $issuer) }}
{{- fail (printf "identity.secondKey.file %q is set and identity.issuer is not: the issuer publishes the second key, and with the issuer off nothing reads it (deployment-contract.md §The identity issuer is off until it is named)" $second.file) }}
{{- end }}
{{- if $issuer }}
{{- $feed := .root.Values.api.policy.tokenIssuer }}
{{- if and $feed (ne $feed $issuer) }}
{{- fail (printf "identity.issuer %q and api.policy.tokenIssuer %q are both set and differ: the policy service trusts one issuer, so set both to one value (deployment-contract.md §The identity issuer is off until it is named)" $issuer $feed) }}
{{- end }}
{{- if not .keyFile }}
{{- fail (printf "identity.issuer is set and %s is not, so the issuer is off: the issuer signs with the policy signing key, and serve api and serve machine serve it only with both (deployment-contract.md §The identity issuer is off until it is named)" .keyFileValue) }}
{{- end }}
{{- $u := urlParse $issuer }}
{{- if or (ne $u.scheme "https") (not $u.host) (ne $u.host (lower $u.host)) (hasSuffix ":" $u.host) (ne $u.path "/api") (ne $issuer (printf "https://%s/api" $u.host)) }}
{{- fail (printf "identity.issuer %q is refused: it must be https, a lowercase host with no empty port, the path /api and no trailing slash, the one spelling serve api and serve machine accept at startup (ADR-0141)" $issuer) }}
{{- end }}
{{- if eq $issuer .root.Values.machine.issuer }}
{{- fail (printf "identity.issuer %q is machine.issuer: a token of one must never verify as the other, so serve refuses to start where the two are equal (ADR-0141)" $issuer) }}
{{- end }}
            - name: GARAM_IDENTITY_ISSUER
              value: {{ $issuer | quote }}
{{- with $second.file }}
            - name: GARAM_IDENTITY_SECOND_KEY_FILE
              value: {{ . | quote }}
{{- end }}
{{- with $second.until }}
            - name: GARAM_IDENTITY_SECOND_KEY_UNTIL
              value: {{ toString . | quote }}
{{- end }}
{{- end }}
{{- end -}}

{{/*
Indented for a pod spec, the one depth all five workloads call it from,
so an empty list leaves no blank line behind.
*/}}
{{- define "garam.imagePullSecrets" -}}
{{- with .Values.image.pullSecrets }}
      imagePullSecrets:
{{- range . }}
        - name: {{ . }}
{{- end }}
{{- end }}
{{- end -}}

{{/*
The two fields PodSecurity `restricted` reads on a container and nowhere
else: neither is settable on a pod spec, so every container carries its
own copy. garam binds no low port and executes nothing that gains a
capability, so dropping all of them and refusing escalation costs the
workloads nothing.

The other two fields `restricted` requires — runAsNonRoot and
seccompProfile — sit on the pod spec, beside the UID that makes
runAsNonRoot admissible for the image a workload runs.

Indented for a container in a pod spec.
*/}}
{{/*
The two fields PodSecurity `restricted` reads on a pod spec, and the
account the containers under it run as.

runAsNonRoot is not implied by a UID: the kubelet reads it as set or
unset, and with it set and no numeric runAsUser it resolves the image's
own user instead. Both images declare that user by name — `USER garam`
and `USER node` — and a name it cannot resolve to a number is refused
at container start, not at admission ("image has non-numeric user",
kubernetes v1.34.0 `pkg/kubelet/kuberuntime/security_context_others.go`).
The numbers are values under the image block the caller names, because
the account is the image's rather than the workload's and four of the
five workloads run one image.

fsGroup is the caller's own and only the machine pod passes one: it is
what gives that pod's containers a group they can read a projected
Secret under.

Indented for a pod spec.
*/}}
{{- define "garam.podSecurityContext" -}}
{{- $image := index .root.Values.image .name }}
      securityContext:
{{- with .fsGroup }}
        fsGroup: {{ . }}
{{- end }}
        runAsNonRoot: true
        runAsUser: {{ required (printf "image.%s.runAsUser is required: runAsNonRoot is asserted beside it, and the kubelet resolves the image's own user only where no number is set" .name) $image.runAsUser }}
        runAsGroup: {{ required (printf "image.%s.runAsGroup is required: the GID is the other half of the account, and a pod naming only the UID leaves it to the image" .name) $image.runAsGroup }}
        seccompProfile:
          type: RuntimeDefault
{{- end -}}

{{- define "garam.containerSecurityContext" }}
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
{{- end -}}

{{/*
The account a workload runs as. The name is a value taken verbatim, and
the chart composes none: a role another repository owns names this
subject in its trust policy, so a name composed from the release name
would move that subject whenever a deployment renamed its release, and
the failure is a credential that stops arriving at runtime (ADR-0043).
No name renders no field, and the workload runs as the namespace
default.

Indented for a pod spec, the one depth all five workloads call it from.
*/}}
{{- define "garam.serviceAccountName" -}}
{{- with (index .root.Values (default .component .valuesKey) "serviceAccount").name }}
      serviceAccountName: {{ . }}
{{- end }}
{{- end -}}

{{/*
Rendered at the end of each workload's own file, so one workload's
objects stay in one file. A caller whose workload is a hook passes the
hook annotations that put its account in the same phase. A component
whose values sit under a key other than its label, because the label
carries a hyphen a values key does not, names that key as `valuesKey`.
*/}}
{{- define "garam.serviceAccount" -}}
{{- $key := default .component .valuesKey -}}
{{- $account := index .root.Values $key "serviceAccount" -}}
{{/*
Annotations reach an account this chart creates, and there is nothing
for them to reach when it creates none: under `create: false` the
account is a subject another repository owns, so an annotation written
here would be dropped without a diagnostic and the role it binds would
never arrive. Refused rather than dropped — the annotation belongs
wherever that account is created.
*/}}
{{- if and (not $account.create) $account.annotations -}}
{{- fail (printf "%s.serviceAccount.annotations is set with create: false. The chart renders no ServiceAccount under create: false, so these annotations would reach nothing: set them where that account is created, or set create: true." $key) -}}
{{- end -}}
{{- if $account.create }}
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: {{ required (printf "%s.serviceAccount.name is required when create is true: the chart composes no name, because another repository owns the role bound to this subject (ADR-0043)" $key) $account.name }}
  labels:
    {{- include "garam.labels" . | nindent 4 }}
  {{- if or .hookAnnotations $account.annotations }}
  annotations:
    {{- with .hookAnnotations }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
    {{- with $account.annotations }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  {{- end }}
{{- end }}
{{- end -}}

{{/*
Where the token signing key is read from, in the api or the machine
container: the file the deployment writes (`signingKeyFile`), or the copy
this chart makes from the Secret `signingKey` names. Both is refused,
since a file the deployment writes and one the pod copies would disagree
on what the process reads. Takes the policy values (`policy`) and the
name they sit under (`value`, such as `api.policy`).
*/}}
{{- define "garam.policySigningKeyFile" -}}
{{- $k := .policy.signingKey -}}
{{- if and $k.secretName .policy.signingKeyFile -}}
{{- fail (printf "%s.signingKey.secretName and %s.signingKeyFile are both set: the pod copies the key from the Secret to its own file, so name one source" .value .value) -}}
{{- end -}}
{{- if $k.secretName -}}
{{- printf "%s/%s" (include "garam.policySigningDir" .) (required (printf "%s.signingKey.key is required beside %s.signingKey.secretName" .value .value) $k.key) -}}
{{- else -}}
{{- .policy.signingKeyFile -}}
{{- end -}}
{{- end -}}

{{/*
The directory the signing key's copy lands in, in the api and the
machine container alike.
*/}}
{{- define "garam.policySigningDir" -}}
/run/garam/policy-signing
{{- end -}}

{{/*
An organization's app connections (ADR 0342) as the owner-only copy
`serve api` and `serve machine` both read (garam ADR-0344): the
providers file, the key and each client secret named under
`api.connections`, or no source where `secretName` is empty. Takes the
root context.
*/}}
{{- define "garam.connections" -}}
{{- $conn := .Values.api.connections -}}
{{- $connections := dict "name" "connections" "source" "/etc/garam/connections-secret" "dest" "/run/garam/connections" "mode" "0400" "sources" list -}}
{{- with $conn.secretName -}}
{{- $connSources := list (dict "secretName" . "key" (required "api.connections.providers is required once api.connections.secretName is set" $conn.providers)) (dict "secretName" . "key" (required "api.connections.key is required once api.connections.secretName is set" $conn.key)) -}}
{{- range $conn.clientSecrets -}}
{{- $connSources = append $connSources (dict "secretName" $conn.secretName "key" .) -}}
{{- end -}}
{{- $_ := set $connections "sources" $connSources -}}
{{- end -}}
{{- toYaml $connections -}}
{{- end -}}

{{/*
The environment naming the app connections' files in the copy
`garam.connections` makes. Takes `root` and `connections`.
*/}}
{{- define "garam.connectionsEnv" -}}
# The OAuth providers an organization connects apps from, and
# the key their tokens are sealed under (ADR 0342).
- name: GARAM_CONNECTION_PROVIDERS_FILE
  value: {{ printf "%s/%s" .connections.dest .root.Values.api.connections.providers | quote }}
- name: GARAM_CONNECTION_KEY_FILE
  value: {{ printf "%s/%s" .connections.dest .root.Values.api.connections.key | quote }}
{{- end -}}

{{/*
The signing key as the files an owner-only copy is made of: one entry
when `signingKey.secretName` is set, none when it is not, as a YAML
list. This is the one place that decides whether a pod copies the key;
the helpers below render nothing for an empty list. Takes `policy`.
*/}}
{{- define "garam.policySigningKeySources" -}}
{{- $k := .policy.signingKey -}}
{{- if $k.secretName -}}
{{- list (dict "secretName" $k.secretName "key" $k.key) | toYaml -}}
{{- else -}}
[]
{{- end -}}
{{- end -}}

{{/*
A process that refuses a key file it does not own, or that any group or
other bit is set on (ADR-0015), cannot read a projected Secret, which is
root-owned. These three helpers give it a copy: a projected volume of
exactly the keys named, an init container that copies each with
`install -m <mode>` as the pod's own account onto a memory-backed
`emptyDir`, so the copy never reaches the node's disk, and the mount of
that directory in the container that reads it. The pod's `fsGroup` is
what lets the copy read the `0440` projection.

Each takes `name` (the init container and the directory's volume; the
Secret's volume is `<name>-secret`), `dest` (where the container reads
the copy), `sources` (a list of `secretName` and `key`, one file each,
so a Secret carrying more projects only what is named) and, for the
init container, `source` (where it reads the projection), `mode`,
`root` and `resources`. All three render nothing for an empty `sources`,
which is how a copy that is switched off by a value vanishes from a
pod; with `header`, the init container also writes the pod's
`initContainers:` key, for a pod with no other.

The mode is the consumer's: the machine listener's key material and the
policy service's pair are installed 0600, as they were before these
helpers, and the token signing key 0400, which a process that only
reads the key once at start needs no more than. Nothing in the binary
asks for a mode beyond ADR-0015's no group or other bit, so this is a
choice of each caller rather than a rule of this helper.

Indented for a pod's initContainers list, a container's volumeMounts
list and a pod's volumes list respectively.
*/}}
{{- define "garam.ownerOnlyInit" -}}
{{- if .sources }}
{{- if .header }}
      initContainers:
{{- end }}
{{- $keys := list }}
{{- range .sources }}{{ $keys = append $keys .key }}{{ end }}
        - name: {{ .name }}
          image: {{ required "machine.copyImage is required" .root.Values.machine.copyImage }}
{{- include "garam.containerSecurityContext" .root }}
          command: ["/bin/sh", "-ec"]
          args:
            - |
              for f in {{ join " " $keys }}; do
                install -m {{ .mode }} "{{ .source }}/$f" "{{ .dest }}/$f"
              done
              ls -l {{ .dest }}
          volumeMounts:
            - name: {{ .name }}-secret
              mountPath: {{ .source }}
              readOnly: true
            - name: {{ .name }}
              mountPath: {{ .dest }}
          resources: {{- toYaml .resources | nindent 12 }}
{{- end }}
{{- end -}}

{{- define "garam.ownerOnlyMount" }}
{{- if .sources }}
            - name: {{ .name }}
              mountPath: {{ .dest }}
              readOnly: true
{{- end }}
{{- end -}}

{{- define "garam.ownerOnlyVolumes" }}
{{- if .sources }}
        - name: {{ .name }}-secret
          projected:
            defaultMode: 0440
            sources:
{{- range .sources }}
              - {{ if .configMapName }}configMap{{ else }}secret{{ end }}:
                  name: {{ default .secretName .configMapName }}
                  items:
                    - key: {{ .key }}
                      path: {{ .key }}
{{- end }}
        - name: {{ .name }}
          emptyDir:
            medium: Memory
            sizeLimit: 1Mi
{{- end }}
{{- end -}}

{{/*
How many replicas a workload runs, and how an upgrade replaces them
(ADR-0178). Takes the workload's values key (`workload`: api, machine,
policy, web or site). The count is a value so that a deployment with one
schedulable Node sets one; zero is refused, since a Deployment that runs
no pod is not one this chart describes. `RollingUpdate` with
`maxUnavailable: 0` and `maxSurge: 1` brings a new pod up before an old
one goes, so an upgrade is a handover and not a gap, at the price of the
version-skew rule the ADR states. `recreate`, which the api and the
machine listener pass, stops every old pod before a new one starts, for a release whose
pods cannot run beside the ones before it (ADR-0379). Indented for a
Deployment spec.
*/}}
{{- define "garam.replicasAndRollout" -}}
{{- $n := int (index .root.Values .workload).replicas -}}
{{- if lt $n 1 }}
{{- fail (printf "%s.replicas %d is refused: a workload runs at least one replica (ADR-0178)" .workload $n) }}
{{- end }}
  replicas: {{ $n }}
  strategy:
{{- if .recreate }}
    type: Recreate
{{- else }}
    type: RollingUpdate
    rollingUpdate:
      maxUnavailable: 0
      maxSurge: 1
{{- end }}
{{- end -}}

{{/*
Has a container go on serving for `preStopSeconds` after its pod starts to
terminate, while the endpoints, the routes and a caller's DNS answer drop
it (ADR-0408). Takes `root`. Indented for a container.
*/}}
{{- define "garam.preStop" }}
{{- if .root.Values.preStopSeconds }}
          lifecycle:
            preStop:
              sleep:
                seconds: {{ int .root.Values.preStopSeconds }}
{{- end }}
{{- end -}}

{{/*
The preStop counts against a pod's grace period, so the period is the preStop
and Kubernetes' default of 30 s after it. Takes `root`. Indented for a pod
spec.
*/}}
{{- define "garam.terminationGrace" }}
      terminationGracePeriodSeconds: {{ add (int .root.Values.preStopSeconds) 30 }}
{{- end -}}

{{/*
Spreads a workload's pods over Nodes: no Node holds more than one pod
more than another (`maxSkew: 1`), and a pod that cannot be placed stays
Pending rather than doubling up (`DoNotSchedule`), so the loss of one
Node leaves the other's pod serving (ADR-0178). On one Node there is one
domain and both pods schedule. Takes `root` and `component`. Indented for
a pod spec.
*/}}
{{- define "garam.topologySpread" }}
      topologySpreadConstraints:
        - maxSkew: 1
          topologyKey: kubernetes.io/hostname
          whenUnsatisfiable: DoNotSchedule
          labelSelector:
            matchLabels:
              {{- include "garam.selectorLabels" . | nindent 14 }}
{{- end -}}

{{/*
A PodDisruptionBudget that lets one pod of the workload be drained at a
time. `maxUnavailable: 1` and not `minAvailable: 1`: a deployment that
sets one replica would otherwise have every drain blocked for good
(ADR-0178). It covers a voluntary eviction only. Takes `root` and
`component`, which is also the word the object is named after.
*/}}
{{- define "garam.podDisruptionBudget" -}}
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: {{ include "garam.name" (dict "root" .root "word" .component) }}
  labels:
    {{- include "garam.labels" . | nindent 4 }}
spec:
  maxUnavailable: 1
  selector:
    matchLabels:
      {{- include "garam.selectorLabels" . | nindent 6 }}
{{- end -}}

{{/*
A Job's activeDeadlineSeconds, read off the value that names it and
refused where Kubernetes would refuse it later: the API server rejects a
deadline that is not a positive integer, and a render that passed it on
would fail at install with a message that does not name the value. Takes
`key` (the value's path, which opens the message) and `value`. A string
is refused too, since `| int` would read "soon" as 0.
*/}}
{{- define "garam.deadlineSeconds" -}}
{{- if and (or (kindIs "float64" .value) (kindIs "int" .value) (kindIs "int64" .value)) (gt (float64 .value) 0.0) (eq (float64 .value) (floor (float64 .value))) -}}
{{- .value | int64 -}}
{{- else -}}
{{- fail (printf "%s %v is refused: it is the seconds a Job may run before Kubernetes stops it, so it must be a positive whole number" .key .value) }}
{{- end -}}
{{- end }}

{{/*
The public clients garam's issuer signs in by the authorization code
with PKCE (garam ADR-0340), rendered on `serve api` beside the issuer
and only with it: the console, a web client returning to its own
/auth/callback, the desktop app, a native client returning to a
loopback port of 127.0.0.1, and the phone app, a native client that signs
a person in from its own screens (ADR-0452). With no issuer there is no authorization
endpoint, and the console has no way to sign in.
*/}}
{{- define "garam.identityClientsEnv" -}}
{{- if .Values.identity.issuer }}
{{- $console := required "site.consoleUrl is required with identity.issuer: the console signs in as the issuer's web client at <site.consoleUrl>/auth/callback (garam ADR-0340)" .Values.site.consoleUrl }}
{{- $clients := list (dict "id" "console" "kind" "web" "redirectUris" (list (printf "%s/auth/callback" (trimSuffix "/" $console)))) (dict "id" "desktop" "kind" "native" "redirectUris" (list "http://127.0.0.1/callback")) (dict "id" "mobile" "kind" "native" "inApp" true) }}
{{- if .Values.chat.enabled }}
{{- $clients = append $clients (dict "id" "chat" "kind" "chat" "redirectUris" (list (printf "%s/auth/callback" (include "garam.chatOrigin" .)))) }}
{{- end }}
            # The issuer's public clients (garam ADR-0340).
            - name: GARAM_IDENTITY_CLIENTS
              value: {{ toJson $clients | quote }}
{{- end }}
{{- end -}}

{{/*
The live channel's relay and the preview (garam-server ADR-0347). `serve
api` and `serve machine` speak mutual TLS on the relay by the SPIFFE
SVIDs cert-manager writes to each workload's Secret and the bundle
trust-manager publishes (ADR-0337). `svid` answers the owner-only copy
of the workload's SVID, empty while liveChannel.trustDomain is; `env`
renders the settings that name it, the bundle and the other end's whole
SPIFFE ID. Each takes the root and the workload's values key
(`component`); `env` takes the other end's (`peer`) and the copy's
directory (`dest`) too.
*/}}
{{- define "garam.liveChannelSVID" -}}
{{- $live := .root.Values.liveChannel -}}
{{- $svid := dict "name" "spiffe-svid" "source" "/etc/garam/spiffe-svid-secret" "dest" "/run/garam/spiffe-svid" "mode" "0400" "sources" list -}}
{{- if $live.trustDomain -}}
{{- $secret := required (printf "liveChannel.%s.svidSecretName is required once liveChannel.trustDomain is set: it names the Secret cert-manager writes the workload's SVID to" .component) (index $live .component "svidSecretName") -}}
{{- $_ := set $svid "sources" (list (dict "secretName" $secret "key" "tls.crt") (dict "secretName" $secret "key" "tls.key")) -}}
{{- end -}}
{{- toYaml $svid -}}
{{- end -}}

{{- define "garam.liveChannelEnv" }}
{{- $live := .root.Values.liveChannel }}
{{- $own := required (printf "%s.serviceAccount.name is required once liveChannel.trustDomain is set: the workload's SPIFFE ID names its account (ADR-0337)" .component) (index .root.Values .component "serviceAccount" "name") }}
{{- $peer := required (printf "%s.serviceAccount.name is required once liveChannel.trustDomain is set: the workload's SPIFFE ID names its account (ADR-0337)" .peer) (index .root.Values .peer "serviceAccount" "name") }}
            # The live channel's relay between serve api and serve
            # machine: this workload's SVID, the trust bundle and the
            # whole SPIFFE ID of the other end (ADR-0337, ADR-0347).
            - name: GARAM_SPIFFE_TRUST_DOMAIN
              value: {{ $live.trustDomain | quote }}
            - name: GARAM_SPIFFE_CERT_FILE
              value: {{ printf "%s/tls.crt" .dest | quote }}
            - name: GARAM_SPIFFE_KEY_FILE
              value: {{ printf "%s/tls.key" .dest | quote }}
            - name: GARAM_SPIFFE_BUNDLE_FILE
              value: {{ printf "/etc/garam/spiffe-bundle/%s" (required "liveChannel.bundle.key is required" $live.bundle.key) | quote }}
            - name: GARAM_LIVE_RELAY_PEER
              value: {{ printf "spiffe://%s/ns/%s/sa/%s" $live.trustDomain .root.Release.Namespace $peer | quote }}
{{- end -}}

{{- define "garam.liveChannelBundleMount" }}
{{- if .Values.liveChannel.trustDomain }}
            - name: spiffe-bundle
              mountPath: /etc/garam/spiffe-bundle
              readOnly: true
{{- end }}
{{- end -}}

{{- define "garam.liveChannelBundleVolume" }}
{{- $live := .Values.liveChannel }}
{{- if $live.trustDomain }}
        # The trust bundle the other end's SVID is checked against. It is
        # public, and mounted as a directory so a replaced authority
        # reaches the file read on every handshake (ADR-0337).
        - name: spiffe-bundle
          configMap:
            name: {{ required "liveChannel.bundle.configMapName is required once liveChannel.trustDomain is set: it names the ConfigMap trust-manager publishes the trust bundle to" $live.bundle.configMapName }}
            items:
              - key: {{ $live.bundle.key }}
                path: {{ $live.bundle.key }}
{{- end }}
{{- end -}}

{{/*
How a workload reaches OpenBao's Transit (ADR-0104, ADR-0379): the
settings both workloads share, the caller adding the variables that name
its keys. The caller passes the values' map and its name.

The token arrives one of two ways and never both. With identityFile the
pod's service account token is projected there and garam logs in with
it; with tokenFile something the deployment runs writes and renews the
token itself. The binary refuses neither, both, and an auth role beside
the token file, so the render refuses each first, naming the value.
*/}}
{{- define "garam.transitEnv" }}
{{- $t := .transit }}
{{- if and $t.identityFile $t.tokenFile }}
{{- fail (printf "%s.tokenFile %s is refused beside %s.identityFile: they are two ways to hold the OpenBao token, so empty the other" .value $t.tokenFile .value) }}
{{- end }}
{{- if not (or $t.identityFile $t.tokenFile) }}
{{- fail (printf "%s.identityFile or %s.tokenFile is required: one of the two gives garam its OpenBao token" .value .value) }}
{{- end }}
{{- if and $t.tokenFile $t.authRole }}
{{- fail (printf "%s.authRole %s is refused beside %s.tokenFile, which logs in to nothing" .value $t.authRole .value) }}
{{- end }}
            - name: GARAM_TRANSIT_ADDR
              value: {{ $t.address | quote }}
{{- with $t.namespace }}
            - name: GARAM_TRANSIT_NAMESPACE
              value: {{ . | quote }}
{{- end }}
            - name: GARAM_TRANSIT_CA_FILE
              value: {{ printf "/etc/garam/transit/%s" (required (printf "%s.caKey is required" .value) $t.caKey) | quote }}
            - name: GARAM_TRANSIT_MOUNT
              value: {{ required (printf "%s.mount is required" .value) $t.mount | quote }}
{{- if $t.tokenFile }}
            - name: GARAM_TRANSIT_TOKEN_FILE
              value: {{ $t.tokenFile | quote }}
{{- else }}
            - name: GARAM_TRANSIT_IDENTITY_FILE
              value: {{ $t.identityFile | quote }}
            - name: GARAM_TRANSIT_AUTH_MOUNT
              value: {{ required (printf "%s.authMount is required beside %s.identityFile: it names the auth method garam logs in to" .value .value) $t.authMount | quote }}
            - name: GARAM_TRANSIT_AUTH_ROLE
              value: {{ required (printf "%s.authRole is required beside %s.identityFile: it names the OpenBao role garam logs in as" .value .value) $t.authRole | quote }}
{{- end }}
{{- end }}

{{/*
Each workload opens what the other sealed, so both name one Transit key
at one OpenBao (ADR-0379). How each logs in is its own.
*/}}
{{- define "garam.transitAgrees" }}
{{- range $setting := list "address" "namespace" "mount" "coworkKey" }}
{{- $api := get $.Values.api.transit $setting }}
{{- $machine := get $.Values.machine.transit $setting }}
{{- if ne (toString $machine) (toString $api) }}
{{- fail (printf "machine.transit.%s %q differs from api.transit.%s %q: each opens what the other sealed, so both name one Transit key" $setting $machine $setting $api) }}
{{- end }}
{{- end }}
{{- end }}

{{- define "garam.transitMounts" }}
            - name: transit-ca
              mountPath: /etc/garam/transit
              readOnly: true
{{- if .transit.identityFile }}
            - name: transit-identity
              mountPath: {{ dir .transit.identityFile }}
              readOnly: true
{{- end }}
{{- end }}

{{/*
The root OpenBao is verified against is public, so it is projected as it
is. The identity is a token of the pod's own service account for
OpenBao's audience alone, which the kubelet writes 0640 to the pod's
fsGroup and renews in place before it expires.
*/}}
{{- define "garam.transitVolumes" }}
{{- $t := .transit }}
        - name: transit-ca
          secret:
            secretName: {{ required (printf "%s.caSecretName is required: it names the Secret holding the root OpenBao's certificate is verified against" .value) $t.caSecretName }}
            items:
              - key: {{ $t.caKey }}
                path: {{ $t.caKey }}
{{- if $t.identityFile }}
        - name: transit-identity
          projected:
            sources:
              - serviceAccountToken:
                  path: {{ base $t.identityFile }}
                  audience: {{ required (printf "%s.identityAudience is required beside %s.identityFile: it is the audience the OpenBao role binds" .value .value) $t.identityAudience | quote }}
                  expirationSeconds: {{ required (printf "%s.identityExpirationSeconds is required beside %s.identityFile" .value .value) $t.identityExpirationSeconds | int }}
{{- end }}
{{- end }}

{{/*
The chat's origin, which `garam chat` is told and its client returns
to: read by both, so the two cannot differ.
*/}}
{{- define "garam.chatOrigin" -}}
{{- $origin := required "chat.origin is required once chat.enabled is true: it is the origin browsers reach the chat at" .Values.chat.origin -}}
{{- if not (regexMatch "^https://[^/?#@]+$" $origin) -}}
{{- fail "chat.origin is an https origin with no path, such as https://chat.example.com" -}}
{{- end -}}
{{- $origin -}}
{{- end -}}
