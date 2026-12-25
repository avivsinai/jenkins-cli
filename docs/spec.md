# Jenkins CLI ("jk") Specification & Technical Plan

> **Status (v0.0.36):** this document is the design blueprint and still describes planned scope. The shipped command surface is what `jk help --json` reports: `auth`, `context`, `search`, `job`, `run`, `log`, `artifact`, `test`, `cred`, `node`, `queue`, `plugin`, `completion`, `version`. Items marked *(planned)* below — the companion plugin (§10), `casc`/`events`/`metrics`/`extension`/`config`/`analytics`, `jk doctor`, `jk whoami`, telemetry, rate limiting — are not implemented yet.

## 1. Context & Vision
- Deliver a cross-platform command line experience that makes Jenkins approachable for day-to-day development workflows while remaining safe for production environments.
- Pair a lightweight Go CLI with Jenkins intrinsic REST APIs and a thin companion plugin that unifies inconsistent surfaces (runs, credentials, job provisioning, events).
- Provide parity with the ergonomics of GitHub CLI (`gh`) where it overlaps with CI/CD (contexts, runs, logs, secrets, extensions).

## 2. Goals
- Time-to-first-run under 60 seconds from `jk auth login` to `jk run start`.
- Uniform, scriptable coverage for Jenkins essentials: contexts, jobs/pipelines, runs, logs, artifacts, tests, credentials, nodes, queue, plugins, configuration-as-code, events, metrics.
- Developer-friendly defaults: human output with optional `--json`/`--yaml`/`--format json|yaml`, colorized summaries, auto-completions, and extension support.
- Safe-by-default mutations with clear capability detection, dry-run flags, and respect for Jenkins RBAC and CSRF protections.
- Modular architecture that works against stock Jenkins installs while unlocking richer UX when the companion plugin is installed.

### Confirmed baselines & policies
- **Supported Jenkins versions:** target the maintained LTS lines; the e2e suite runs against `jenkins/jenkins:lts-jdk17` (current LTS) in CI. Older LTS versions receive best-effort support only.
- **Authentication:** v1.0 ships with Jenkins API token + Basic auth, which is also the supported scripted-client path for Google/OIDC/SSO security realms. Browser/device OAuth login flows remain tracked for a post-v1.0 iteration.
- **Air-gapped & FIPS:** provide offline bundles (binaries, checksums, trust store guidance) in v1.0. FIPS-compatible builds are planned for the 1.x roadmap once Go/toolchain support is validated.
- **Proxy & CA handling:** support `--proxy`, `HTTPS_PROXY`/`NO_PROXY`, and `--ca-file`/`JK_CA_FILE`, with precedence `flag > env > context config`.
- **Telemetry (planned):** opt-in only (`jk analytics enable|disable` or `JK_ANALYTICS=1`); no telemetry code ships today. Payload is limited to command name, duration, exit code, and capability hash; never transmit URLs, tokens, or identifiers.
- **Distribution:** GitHub Releases (primary), Homebrew tap, Scoop manifest, and `.deb` packages (goreleaser nfpm). RPM packages and apt/yum repositories are backlog.
- **CLI ↔ plugin version handshake (planned):** CLI sends `X-JK-Client: <semver>` and `X-JK-Features: core` today. The plugin will respond via `/jk/api/status` with `{version, features[], minClient, recommendedClient}` enabling graceful degradation messaging.

## 3. Non-Goals
- Managing non-CI/CD GitHub concerns (issues, PRs, code reviews).
- Recreating or depending on Blue Ocean specific APIs.
- Provisioning infrastructure outside Jenkins (cloud agents, Kubernetes cluster management).
- Replacing Jenkins web UI; the CLI complements it and surfaces clear links back to the UI.

## 4. Target Users & Workflows
- **Application developer:** triggers or inspects pipeline runs, watches logs, fetches artifacts, inspects test results.
- **Release engineer:** creates and maintains multibranch pipeline jobs, inspects and patches `config.xml`, manages credentials, reruns failed stages.
- **DevOps/SRE:** monitors queue health, node availability, plugin versions, controller metrics.
- **Jenkins administrator:** applies configuration-as-code bundles, installs plugins, observes events.

Key workflows the CLI must make trivial:
1. Start a pipeline run with parameters and follow live stage/log progress.
2. Create or update a multibranch pipeline job from Bitbucket inputs or raw `config.xml`.
3. Manage secrets scoped to folders or the system store.
4. Inspect the latest runs, download artifacts, and export test results.
5. Observe queue latency, node capacity, and controller metrics in near real time.
6. Stream controller events for automation or dashboards.

## 5. Functional Requirements
- **Authentication & contexts**
  - `jk auth login <url>` stores API tokens and TLS settings, then verifies the credentials via `GET /whoAmI/api/json`: definite rejections (401/403, anonymous, or a redirect to a sign-in page) fail the login and restore the previous context/token/active selection; unreachable controllers save unverified with a warning; `--no-verify` skips the check.
  - Google/OIDC/SSO users authenticate through Jenkins API tokens: sign in through the browser realm, create a token under `/me/configure`, and pass the Jenkins user ID with `--username`. If the user ID is not known, open `/whoAmI/api/json` while signed in through the browser and use the returned `name` value; some SSO realms use an opaque provider ID rather than an email address. Jenkins core validates API tokens before the security realm, so SSO realms (e.g. `google-login`) keep token-based CLI access working — verified by an e2e test that switches the harness controller to the google-login realm.
  - `jk context ls|use|rm`; `jk whoami` *(planned)*.
  - Optional `jk auth status` to show crumb/token health.
- **Jobs & pipeline management**
  - List and view metadata for Jenkins jobs.
  - Create Bitbucket-backed Multibranch Pipeline jobs.
  - Fetch raw `config.xml`, replace it from a file/stdin payload, or patch a Multibranch Pipeline Jenkinsfile path.
  - Support folders and multibranch job resolution via human-readable paths (e.g., `team/service/build`).
  - Trigger multibranch scans when allowed.
  - Copy/delete jobs and high-level YAML import remain roadmap items.
- **Runs**
  - Trigger builds with parameters and optional `--follow`.
  - List and filter runs by status/branch.
  - View run details, including stage graph, parameters, SCM info, and artifacts.
  - Cancel, rebuild/replay, restart from stage when plugins support it (surface capability flags).
- **Logs & artifacts**
  - Stream console logs with robust resume (`jk log follow`).
  - List and download artifacts with glob filtering and output directory controls.
- **Tests**
  - Summarize test results (failures, flaky, pass rate) from the `testReport` API.
  - Export raw JUnit data for downstream tooling.
- **Credentials**
  - CRUD operations for common credential types in system and folder scopes.
  - Surface type metadata and last-updated timestamps.
- **Nodes & queue**
  - List nodes, cordon/uncordon, toggle temporary offline messages.
  - List queue items, inspect causes, cancel items.
- **Plugins**
  - List installed plugins, versions, updates available.
  - Install, enable/disable plugins with confirmation gates.
- **Configuration as Code (JCasC)**
  - Apply, export, reload configuration bundles with optional dry-run.
- **Events & metrics**
  - Stream events via SSE (`jk events stream --kind run,queue`).
  - Fetch Prometheus metrics snapshots or tail key gauges (queue length, executor usage).
- **Diagnostics** *(planned)*
  - `jk doctor` validates context configuration, reachability, authentication, crumb retrieval, permission checks for core commands, and optional capabilities (SSE, Prometheus) with both human-readable and `--json` output.
- **Extensions**
  - Install and manage exec-based extensions (`jk extension install <repo>`, `jk extension ls|rm`).
- **General UX**
- Support `--json`/`--yaml`/`--format` output and template-friendly fields.
  - Provide shell completions (bash/zsh/fish) and context-aware prompts.
  - Return normative exit codes detailed in §9.6, including specialized mappings for `jk run --follow`.
  - Telemetry *(planned)* is opt-in via `jk analytics enable|disable` or `JK_ANALYTICS=0|1`; default is disabled.

## 6. Non-Functional Requirements
- **Security:** TLS verification by default with explicit opt-out, secure token storage (OS keychain), automatic crumb handling, adherence to Jenkins permissions.
- **Performance:** `jk log follow` latency < 500 ms refresh; listing commands limited via pagination (`--limit`) and `tree` query parameters to minimize payloads. Outbound request concurrency limits (`--max-concurrency`, `JK_MAX_CONCURRENCY`) are planned; there is no limiter today.
- **Reliability:** Reads retain bounded retries for transient network errors. Mutating requests do not retry transport failures, because a lost reply may follow an accepted action. A 401/403 response still permits one authentication/crumb refresh and resubmission. CLI caches crumbs until expiry.
- **Portability:** Single static binary for macOS (amd64/arm64), Linux (amd64/arm64), Windows (amd64).
- **Observability:** Optional verbose logging (`JK_LOG=debug|trace`), structured logs for integration tests, plugin exposes audit logs/metrics.
- **Extensibility:** Clear public interfaces for third-party extensions and plugin endpoints; maintain semantic versioning for the CLI and plugin.

## 7. High-Level Architecture
```
+----------------+        HTTPS + Crumb/API token        +----------------------+
| Jenkins CLI jk |-------------------------------------->| Jenkins Controller   |
| (Go binary)    |                                       | (Remote API, Pipeline|
|                |<-------------- SSE/HTTP --------------| REST, Credentials)   |
+----------------+                                       +----------------------+
        |                                                           |
        | optional rich features                                    |
        |                                                           v
        |                                             +---------------------------+
        |                                             | Companion Plugin (jk-api) |
        |                                             | - Runs facade             |
        +-------------------------------------------->| - Job spec endpoints      |
                                                      | - Credentials facade      |
                                                      | - Event router            |
                                                      +---------------------------+
```
- CLI communicates directly with Jenkins core APIs for baseline functionality.
- When installed, the companion plugin exposes additional REST/SSE endpoints. Detection of these endpoints is planned with the plugin; the CLI does not probe for them today.
- Jenkins authentication uses API token + Basic auth; crumb issuer ensures CSRF compliance.
- SSE Gateway and Prometheus endpoints provide streaming/events and metrics.

## 8. External Interfaces & API Usage
| Feature             | Primary API(s)                                                   | Notes |
|---------------------|------------------------------------------------------------------|-------|
| Job metadata        | `GET /job/<path>/api/json?tree=...`, `POST /createItem`, `POST /job/<path>/config.xml` | Use CloudBees Folders conventions for nested paths. |
| Runs                | `POST /job/<path>/build[WithParameters]`, `GET .../api/json`, `POST .../stop` | Pipeline REST (`/wfapi/**`) for stage graph. |
| Logs                | `GET .../logText/progressiveText?start=N`, `GET .../consoleText` | Resume on 416 errors by resetting start offset. |
| Artifacts           | `GET .../artifact/*`, `GET .../api/json?tree=artifacts[fileName,relativePath]` | Supports glob filtering client-side. |
| Tests               | `GET .../testReport/api/json` (JUnit plugin) | Fail gracefully if plugin absent. |
| Credentials         | `POST /credentials/store/(system|folder)/domain/_/createCredentials`, similar update/delete | JSON payloads with `$class`. Companion plugin normalizes types. |
| Queue               | `GET /queue/api/json?tree=items[id,task[name,url],why,inQueueSince]`, `POST /queue/cancelItem?id=<id>` | |
| Nodes               | `GET /computer/api/json`, `POST /computer/<name>/toggleOffline` | For safety, creation routed via JCasC. |
| Plugins             | `GET /pluginManager/api/json?depth=1`, `POST /pluginManager/installNecessaryPlugins` | Install API requires XML list. |
| Config-as-Code      | JCasC endpoints or script console; companion plugin should add `/jk/casc/**` wrappers | |
| Events              | SSE Gateway `/sse-gateway/stats`, `/sse-gateway/stream?topic=...` | Companion plugin publishes stable topic names. |
| Metrics             | Prometheus plugin `/prometheus` | Parse text exposition format. |
| CSRF crumb          | `GET /crumbIssuer/api/json` | Cache crumbRequestField + crumb per context. |

## 9. CLI Design

### 9.1 Command Tree
| Group          | Example commands                                                | Notes |
|----------------|-----------------------------------------------------------------|-------|
| `auth`         | `jk auth login`, `jk auth status`, `jk auth logout`             | Stores contexts securely. |
| `context`      | `jk context ls`, `jk context use`, `jk context rm`              | Config stored under `os.UserConfigDir()/jk/config.yaml` (`~/.config/jk` on Linux/XDG, `~/Library/Application Support/jk` on macOS, `%AppData%\jk` on Windows). |
| `search`       | `jk search --job-glob '*ada*'`, `jk search --folder tools`      | Top-level alias for cross-job run search (`run search`). |
| `job`          | `jk job ls`, `jk job view`, `jk job create`, `jk job config`, `jk job configure`, `jk job scan` | `create` builds a Bitbucket-backed Multibranch Pipeline from flags, or any job type from a full `config.xml` via `--file`/`--stdin`; `config` emits raw XML; `configure` supports `--file`, `--stdin`, or `--script-path`; `scan` is multibranch-only. |
| `run`          | `jk run start`, `jk run ls`, `jk run search`, `jk run params`, `jk run view`, `jk run watch`, `jk run steps`, `jk run cancel`, `jk run rerun` | `run restart-from` *(planned)*. |
| `log`          | `jk log`, `jk log --follow`                                     | Snapshot default; `--follow` streams like `gh run view --log`. |
| `artifact`     | `jk artifact ls`, `jk artifact download`                        | Glob filtering via `--pattern`. |
| `test`         | `jk test report`                                                | `--json` output; `jk test junit` *(planned)*. |
| `cred`         | `jk cred ls`, `jk cred create-secret`, `jk cred rm`  | Additional types added iteratively; falls back to core APIs when plugin absent. |
| `node`         | `jk node ls`, `jk node cordon`, `jk node uncordon`, `jk node rm` | Cordon optionally sets offline message. |
| `queue`        | `jk queue ls`, `jk queue cancel`                                | `jk queue ls --watch` (SSE) *(planned)*. |
| `plugin`       | `jk plugin ls`, `jk plugin install`, `jk plugin enable`, `jk plugin disable` | `install` prompts for confirmation unless `--yes`. |
| `casc` *(planned)* | `jk casc apply`, `jk casc export`, `jk casc reload`         | Requires admin rights. |
| `events` *(planned)* | `jk events stream`, `jk events tail`                       | Fallback to polling with refresh interval when SSE missing. |
| `metrics` *(planned)* | `jk metrics dump`, `jk metrics top`                       | `top` keeps refreshing selected gauges. |
| `extension` *(planned)* | `jk extension install`, `jk extension ls`, `jk extension rm` | Exec-based, loads `jk-<name>` on PATH. |
| `config` *(planned)* | `jk config set|get|unset`                                 | Manage CLI preferences. |
| `analytics` *(planned)* | `jk analytics enable`, `jk analytics disable`, `jk analytics status` | Manage opt-in telemetry state. |
| `completion`   | `jk completion bash|zsh|fish|powershell`                        | Cobra-generated shell completions. |
| Global flags   | `--context/-c`, `--json`, `--yaml`, `--format`, `--jq`, `--template/-t`, `--quiet/-q` | Persistent on the root command. `--url`, `--token`, `--insecure` belong to `auth login`; `--color` and `--trace` are *(planned)*. Context precedence: flag > `JK_CONTEXT` > active context. |

#### Source revision selection

Run list/view/search and commit filters prefer the job's `SCMRevisionAction`
`hash` or `pullHash`. A merge-strategy GitHub PR reports its head revision.
Checkout metadata requires an exact current Git `lastBuiltRevision` match, or
an associated marked revision whose built revision matches that current
checkout. Historical `buildsByBranchName` entries and branch-name equality alone
do not identify source repositories. Unmatched branch/repository fields are
omitted. Unsupported revision types retain the legacy first-checkout fallback;
lookup failures are errors rather than silently selecting a library checkout.

### 9.2 Configuration & State
- Config file `config.yaml` holds contexts (`url`, `username`, `insecure`, `proxy`, `ca_file`, `allow_insecure_store`, `front_door`) and `preferences` (`color`, `output_format`).
- `front_door` (`mode: proxy-bearer-command`, `header`, `token_command`) adds a front-door credential (WAF, SSO proxy, Google IAP) next to Jenkins Basic auth: `token_command` runs as argv without a shell, again when the token is older than 30 minutes; its trimmed output is sent as `<header>: Bearer <token>` on every request to the context's host (not on cross-host redirects). `header: Authorization` is rejected when the context is used because Jenkins auth uses it. `jk auth login` keeps an existing `front_door` block.
- Secrets (API tokens) stored in OS keychain via `go-keyring`; `--allow-insecure-store` or `JK_ALLOW_INSECURE_STORE=1` selects the encrypted file backend instead of native keyrings. `KEYRING_BACKEND` remains an explicit backend override.
- Proxy configuration precedence is `flag (--proxy) > environment (HTTPS_PROXY/HTTP_PROXY/NO_PROXY) > context config`. CLI also honors custom CA bundles via `--ca-file` and `JK_CA_FILE`.
- The crumb is cached in memory for the life of the process; nothing is cached on disk.
- Context resolution precedence is `--context` > `JK_CONTEXT` > active config (`SetActive`). An empty `JK_CONTEXT` must be treated as unset so automation can clear it without mutating local config.
- Each OS keyring operation, including the wait for the lock that serializes macOS Keychain access between `jk` processes, ends with an error after 60 seconds, or after 3 seconds without a terminal in a CI, SSH or display-less session. After the first timeout, the command does not ask the keyring again. `JK_KEYRING_TIMEOUT` (positive Go duration) overrides the limit. The encrypted file store uses neither the lock nor the limit; without a passphrase and a terminal it fails at once.
- `JK_TIMEOUT` sets the per-request timeout for non-streaming requests (positive Go duration, default `30s`). Timeouts are not retried.
- A nonempty `JK_TOKEN` overrides the selected context's stored token and bypasses secret-store opening entirely. Empty or whitespace-only `JK_TOKEN`, `JK_URL` and `JK_USER` values are treated as unset. With no selected context, a complete `JK_URL`/`JK_USER`/`JK_TOKEN` tuple supplies an ephemeral in-memory context. If URL or user is supplied, the entire tuple is required; with a selected stored context, URL and user must match it. An explicit missing context remains an error. `JK_URL` must be HTTP(S), without userinfo, query or fragment. Neither environment credentials nor the ephemeral context are persisted. `auth status` reports `Credential source: environment` (or `stored`) without printing the token. `auth login` and `auth logout` require these three variables to be unset before changing stored credentials.

#### 9.2.1 Code layout (gh parity)
- `cmd/jk` contains only the entrypoint; execution flows into `internal/jkcmd` mirroring `ghcmd`.
- `pkg/cmd/<command>` houses each Cobra command tree (`auth`, `context`, `run`, `log`, etc.), matching the GitHub CLI directory shape for ergonomics.
- `pkg/cmd/shared` centralises helpers (context resolution, JSON/YAML output, progressive log streaming, test reports) so commands stay slim.
- `pkg/cmdutil` provides the lightweight factory/exit wiring borrowed from `gh`'s `cmdutil`.
- `pkg/iostreams` is a direct port of the GitHub CLI IO abstraction, ensuring identical TTY, colour, and pager behaviour.
- Legacy `internal/cmd` package was removed to avoid drift; new codepaths must follow the gh-style layering.

#### 9.2.2 Current job command flags
- `jk job create <name>` supports `--folder`, `--description`, `--repo-owner`, `--repository`, `--script-path`, `--credentials`, `--bitbucket-url`, `--branch-strategy`, `--discover-origin-prs`, and `--discover-fork-prs`. With `--file <config.xml>` or `--stdin` it creates a job of any type (Pipeline, Freestyle, Multibranch, Folder) from that config in one `createItem` request; the multibranch flags are refused alongside it.
- `jk job config <jobPath>` emits raw `config.xml` to stdout and does not currently support JSON or YAML output.
- `jk job configure <jobPath>` supports raw replacement via `--file` or `--stdin`, and targeted Jenkinsfile path updates via `--script-path`.
- `jk job scan <jobPath>` has no command-specific flags; it validates that the target is a Multibranch Pipeline job before posting `/build?delay=0`.

#### 9.2.3 Optional Pipeline stage and step inspection

- `jk run steps <jobPath> <buildNumber>` reads Pipeline Graph View's `<build>/stages/tree` and `<build>/stages/allSteps`. It decodes their `{status:"ok",data:...}` envelopes and returns stage hierarchy plus step IDs, labels, stage IDs and states. The plugin is optional; ordinary commands do not probe it.
- `jk log <jobPath> <buildNumber> --step <id>` validates the ID against those nodes, then reads `<build>/stages/log?nodeId=<id>`. Stage IDs select that stage's combined step log. Node labels are not identifiers and may repeat in parallel branches.
- The build is checked before plugin discovery so an absent run is reported as not found. Plugin-route 404 on an existing run reports unsupported Pipeline Graph View; 401/403 remains an authentication/authorization error.
- Step snapshots read at most 2 MiB plus one detection byte, exposing `truncated` and `complete` in JSON/YAML. `complete` requires completed graph/step snapshots, a finished build and an uncapped log response. Reject `--step` with `--follow`, `--tail` or `--grep`. Plain output contains only the selected log.
- Metadata reads are capped at 16 MiB. Wire-format fixtures follow the plugin's `PipelineGraph`, `PipelineStepList` and `PipelineJsonWriterTest` contracts; the issue reporter's fixture used plugin `1053.v9df19e6ceed2`.

### 9.3 HTTP & Auth Flow
1. Resolve server URL (ensuring trailing slash trimmed) and credentials from context or flags.
2. Issue `GET /crumbIssuer/api/json` when performing first mutating request or crumb missing/expired.
3. Attach version handshake headers to every request: `X-JK-Client: <semver>` and `X-JK-Features: core`.
4. All requests include `Authorization: Basic <user:token>` and `Content-Type` appropriate to method.
   For Google/OIDC/SSO controllers, `<user>` is the Jenkins user ID from `/whoAmI/api/json` in a signed-in browser session and `<token>` is a Jenkins API token, not an upstream OAuth access token.
5. Respect Jenkins CSRF configuration; if crumb endpoint 404, assume crumbs disabled.
6. Retry on 401/403 once after refreshing crumb; propagate descriptive error if still failing.
7. Abort redirect chains that lead to an interactive sign-in page (Jenkins `/login`/`/loginError`, `securityRealm/commenceLogin` on any host, or identity-provider authorize endpoints such as `accounts.google.com`) with a typed error and API-token guidance; the reported redirect target is sanitized to scheme+host+path. All other redirects (e.g. artifact downloads to object storage) follow normally, capped at 10 hops.

### 9.4 Output & UX
- Human output includes concise tables or cards; use color when stdout is TTY.
- `--json`/`--yaml`/`--format json|yaml` return stable schemas documented per command; CLI uses struct tags and `omitempty`.
- `--jq` and `--template` are JSON-only formatters; they are rejected unless JSON output is selected.
- JSON output is pretty-printed only when stdout is a TTY; piped output is compact.
- Support pagination flags `--limit`, `--cursor` for list commands; CLI surfaces server pagination (if plugin adds support) via `Link` headers.
- Provide `--open` flag for commands that can open Jenkins UI in browser (optional, off by default) *(planned)*.
- Autocomplete scripts generated via Cobra's built-in support.

### 9.5 Extension Model *(planned)*
- Compatible executables under PATH named `jk-<name>` or installed into `~/.config/jk/extensions/`.
- `jk extension install <git-url>` clones repo (shallow) and links binary/script, similar to `gh`.
- CLI offers environment variables to extensions (`JK_CONTEXT`, `JK_JENKINS_URL`, `JK_TOKEN_PATH`).
- Document contract for extension authors (input args, help text, JSON output expectations).

### 9.6 Exit codes & run result mapping
| Code | Meaning                                      |
|------|----------------------------------------------|
| 0    | Success                                       |
| 1    | General error (unexpected failure)            |
| 2    | Validation error (bad flags, schema issues)   |
| 3    | Not found (job/run/artifact absent)           |
| 4    | Authentication failure                        |
| 5    | Permission denied                             |
| 6    | Connectivity/DNS/TLS failure                  |
| 7    | Timeout (server or client)                    |
| 8    | Feature unsupported (capability missing)      |

`jk run --follow` adopts build-result exit codes in addition to the table above:
| Result    | Exit code |
|-----------|-----------|
| SUCCESS   | 0         |
| UNSTABLE  | 10        |
| FAILURE   | 11        |
| ABORTED   | 12        |
| NOT_BUILT | 13        |
| RUNNING   | 14        |

A finished build without a result is `UNKNOWN`. `UNKNOWN` and any other unlisted result exit 1.

`run start/rerun --follow` read the progressive log to its end, then poll the build status, which decides the exit code. Wait loops (`--follow`, `--wait`, `run watch`) tolerate up to five consecutive 5xx replies to a read; the triggering request is never repeated.

`jk run view --result --exit-status` also uses RUNNING=14 when a build is still in progress. Other commands keep the general-purpose codes, surfaced consistently in help text and docs.

#### Commit watching

- `jk run watch <jobPath> --commit <sha>` requires an exact full 40- or 64-digit hexadecimal source SHA. Discovery reads retained history in newest-first pages of 100 and chooses the newest matching build; it then pins that build number through completion.
- Before a matching build exists, queue entries with the job's task URL are job-level context only. For a selected running build, executor waits require the queue task URL to identify that same job and build number. Unrelated queue entries are never attributed to the commit.
- Poll immediately, then at `--interval` (default `2s`, must be positive). A nonnegative `--timeout` (default `0`, unlimited) covers both discovery and execution, including HTTP requests. Terminal timeout/cancellation codes are 124/130. With `--exit-status`, terminal builds use the result table above and unknown terminal results exit 1.
- Emit state changes and normalized queue reasons on stderr, suppressing changing parenthesized ETA values. JSON/YAML output is a single final object with `jobPath`, `commit`, `number`, `url`, `status`, `result` and `durationMs`; timeout/cancellation statuses are `timed_out`/`cancelled`, with `number: 0` when no build was identified. Normal completion uses `status: completed`.

### 9.7 Discovery flags, cursors & metadata
- `jk run ls` accepts composable discovery flags:
  - `--filter key[op]value` (repeatable) covering result/status/branch, parameter prefixes (`param.*`), artifact prefixes (`artifact.*`), and cause data.
  - `--since` with RFC3339 timestamps or human durations (`72h`, `7d`) to short-circuit scans.
  - `--select field1,field2` to project additional fields into a stable `fields{}` map for agents.
  - `--group-by FIELD` with `--agg count|first|last` to surface grouped aggregates alongside recent items. Groups count every matching run in the searched history; `--limit` caps only the items.
  - `--with-meta` to attach machine-readable metadata (available filters/operators, inferred parameters, selectable fields, applied selections, grouping context).
  - `--include-queued` to prepend queued (not yet started) builds to the output. Queued items use a synthetic ID format `<jobPath>/q<queueId>` (e.g., `team/app/q12345`), have `number: 0`, `status: "queued"`, and include `queueReason` in the `fields{}` map. The `--limit` flag applies to the combined list of queued items and completed builds. Note: `--filter` expressions apply only to completed builds; queued items are always included when `--include-queued` is set, since they lack result/duration/branch metadata.
- Responses now include a `schemaVersion` (currently `1.0`), optional `groups[]`, and a `metadata` block when requested:
  ```json
  {
    "schemaVersion": "1.0",
    "items": [...],
    "groups": [...],
    "nextCursor": "g2wAAA...",
    "metadata": {
      "filters": {"available": [...], "operators": [...]},
      "parameters": [{"name": "CHART_NAME", "sampleValues": ["nova", "gamma"], "frequency": 1}],
      "fields": ["number", "result", "parameters"],
      "selection": ["parameters"],
      "groupBy": "param.CHART_NAME",
      "aggregation": "last"
    }
  }
  ```
- Human-readable output mirrors the classic `#<number> RESULT START DURATION` table, switches to a grouped summary when `--group-by` is provided, and still emits `Next cursor: <value>` when more data is available.
- Against baseline Jenkins endpoints, the CLI reads retained history in bounded `allBuilds` ranges and applies `--limit` client-side. `--filter` and `--group-by` search up to 5000 builds per command (`--limit` plus 50 if that is larger); if that bound stops the search, the output reports the number of builds searched (`scanStoppedAfter` in JSON) and a cursor for the older ones. The CLI checks that consecutive ranges overlap. If the history shifts too far during a request, retry with the same cursor.

#### 9.7.1 Run command structured output
- `jk run ls --json` follows the enhanced schema above. When `--select` is used, the selected attributes appear under `item.fields{}` while the canonical columns remain stable for humans.
- `jk run view --json` emits the normative run detail payload (parameters, SCM, causes, stages, artifacts, tests, queue/node metadata). Human output now highlights parameters, SCM, and test counts inline.
- `jk run start` and `jk run rerun` emit `{jobPath, message, queueLocation}` in JSON/YAML modes when not following. When `--follow` is combined with structured output, the CLI suppresses live log streaming and instead waits for completion before printing the full run detail document, keeping machine-readable pipelines intact.
- `jk run start` accepts scalar parameters with `-p NAME=VALUE` and Extended Choice `PT_CHECKBOX` and `PT_MULTI_SELECT` selections with `--param-list 'NAME=["a","b"]'`. Each name can appear once across both flags. A list must contain at least one string. The CLI sends each selection as a separate form value under the same name to `buildWithParameters`. The plugin validates the selections and joins them with the job's configured delimiter. For explicit selections, the plugin applies `quoteValue` in its UI form handler only. Commas in `-p` values and within individual list entries are preserved on the wire.
- `jk run cancel` accepts `--mode stop|term|kill` and returns a short `{jobPath, build, action, status}` acknowledgement in JSON/YAML.

#### 9.7.2 Parameter discovery (`jk run params`)
- `jk run params <jobPath>` surfaces parameter metadata for scripts and agents. Sources:
  - `--source config` parses `<parameterDefinitions>` from `config.xml`, capturing type, defaults, and curated choice lists.
  - `--source runs` scans the last *N* runs (default 50) and infers usage frequency plus sample values from observed parameters (`executeRunList` powers the inference path).
  - `--source auto` (default) attempts config first, then falls back to run inference when definitions are absent or Jenkins denies config access.
- Output includes `{jobPath, source, parameters[]}` where each parameter surfaces `name`, `type`, `default`, `isSecret`, `sampleValues[]`, and `frequency` (fraction of scanned runs containing the parameter). Secret heuristics hide defaults and samples by name/type and re-use the `filter.IsLikelySecret` helper.
- Configuration discovery adds `inputFlag: "--param-list"` to known Extended Choice checkbox and multi-select definitions. Run history stores the resulting build value, so history-based discovery omits this hint.
- Human-readable output lists parameters with type/required status (`frequency≈1`), default value when safe, highlighted secrecy, and representative sample values.

#### 9.7.3 Cross-job search (`jk search`, `jk run search`)
- `jk search` (alias: `jk run search`) traverses folders (default depth 5) and aggregates matching runs across jobs without requiring the companion plugin. One nested `tree` request lists all folders; if it fails or times out (`JK_TIMEOUT`), `jk` lists the folders one by one. Builds are then requested from up to 8 jobs at a time.
- Flags mirror `run ls`: `--filter`, `--since`, `--select`, plus:
  - `--folder` to anchor discovery.
  - `--job-glob` (doublestar) to limit jobs by name/path.
  - `--max-scan` to cap runs inspected per job (default 500). If that cap ends the search of a job before it has `--limit` matches, the output says so (`scanStoppedAfter` in JSON).
- The result lists runs, not jobs: a job without runs does not appear, and one busy job can fill `--limit`. `--max-scan 1` returns only the newest run of each job. `jk job ls` lists the jobs in one folder.
- `--with-meta` is accepted for CLI parity with `jk run ls`, but structured search output already includes its lightweight metadata block without requiring the flag.
- Results are sorted by start time descending and returned as `schemaVersion: 1.0` documents with `items[]` and lightweight metadata (`folder`, `jobGlob`, `filters`, `jobsScanned`, `selection`). Each item includes `jobPath`, `number`, `status/result`, duration, timestamps, optional SCM, and any selected `fields{}`.
- Human output prints `jobPath	#<run>	RESULT	start	elapsed` per match; structured output enables agents to fan out without scraping.

#### 9.7.4 Command introspection (`jk help --json`)
- `jk help --json [command]` emits a versioned (`schemaVersion: 1.0`) catalog of commands, subcommands, flags (including inherited/persistent), examples, and (for the root command) documented exit codes.
- The schema mirrors the Cobra tree, enabling agents to self-discover supported commands without scraping text help.
- `help` respects `--json` globally: `jk --json` falls back to the same representation when help is invoked implicitly.

#### 9.7.5 JUnit reports and failure summaries

- `jk test report <job> <build>` retains JUnit aggregate counts and suite/case identity. Optional case fields `errorDetails`, `errorStackTrace`, `age` and `failedSince` are preserved in JSON/YAML when nonempty. `passCount` is also retained when nonzero.
- An absent or null `totalCount` is derived from `passCount + failCount + skipCount`; an explicit total, including zero, is authoritative. Missing counts default to zero. Missing reports keep the existing “No test report available” behavior.
- `test report --failed` includes only `FAILED` and `REGRESSION` cases, omits suites without matching cases and preserves aggregate counts for the complete report. Human output lists matching case identities (up to 160 Unicode characters), failure history and error details (up to 1,024 characters), plus an ellipsis when truncated. Whitespace is collapsed and control characters are removed. JSON/YAML retain the exact original data and full stack traces.
- `run view --summary` lists up to five matching failed cases, with failure history and error details. Case identities are limited to 160 Unicode characters and error details to 240 (plus an ellipsis), whitespace is collapsed, control characters are removed and stack traces are omitted. The summary indicates omitted cases and points to `test report --failed`. Existing `run view --json` test aggregates remain unchanged.

### 9.8 Job path encoding
- Accept human-readable job paths such as `team/app/main`.
- Split on `/`, percent-encode each segment (spaces → `%20`, encode `%` and characters disallowed in Jenkins identifiers), and join with `/job/<segment>`.
- Reuse encoder everywhere (HTTP requests, UI links, plugin identifiers) and verify via unit tests covering nested folders, spaces, and special characters.

### 9.9 Progressive log streaming
- `jk log <jobPath> <buildNumber>` prints a formatted console snapshot, capped at 2 MiB even if Jenkins returns a complete log in one response. `truncated` indicates omitted bytes. `complete` is true only for a completed build whose requested output is exact; a running snapshot is never a complete build log.
- `--tail N` selects the last N lines of a completed console, with positive N required. `--grep <pattern>` matches Go regular expressions against individual lines without their CRLF/LF endings. Filtering precedes tail selection. Empty patterns match every line; empty input produces no lines. Line endings and an absent final newline are retained in JSON/YAML.
- Filters stream `consoleText` through a fixed byte-budget accumulator, scanning the complete console rather than tailing the default snapshot prefix. The selected result remains capped at 2 MiB. For tail output, keep the newest whole lines that fit; grep-only output retains the first whole matching lines that fit. If selected lines are omitted by that cap, `truncated: true` and `complete: false` explicitly indicate an inexact requested result. Requested tail exclusion and grep nonmatches do not by themselves mean truncation. A line over 1 MiB (including its line ending) fails explicitly so a possible match cannot silently disappear. N never determines the allocation size.
- `--tail`/`--grep` reject running builds and combinations with `--follow`.
- `jk log --follow` streams live output, reusing the progressive text endpoint with a default 1s polling interval (`--interval` override).
- Honor `X-Text-Size` to maintain offsets. Follow mode resets to `0` on 416 (Jenkins rotated logs); snapshots restart only before emitting any bytes, otherwise mark the snapshot truncated to avoid duplicate content.
- `--plain` disables headings and truncation notices for scripts. (`--since` remains a backlog item captured in §19).
- If the progressive log ends early, `--follow` polls the build until it finishes. The status footer reports the final result, or `UNKNOWN` when Jenkins supplies none; `--plain` omits the footer. A failed build does not make a successful `jk log` command fail.

### 9.10 Quiet mode
- `--quiet` (or `JK_QUIET`) suppresses HTTP client library warnings such as the resty "Using Basic Auth in HTTP mode" message emitted for plain-HTTP Jenkins instances.

### 9.11 Artifact download semantics
- `jk artifact download` accepts `--pattern` globs (default `**/*`) using case-sensitive matching consistent with Go filepath globbing.
- Duplicate artifact names across directories are all downloaded unless `--unique` is set (warn otherwise).
- Preserve artifact-relative directory structure under the output directory unless `--flat` is supplied.
- Copy or response-close errors leave the destination for that artifact untouched. Replacements use a new file; they preserve ordinary mode bits and require verifiable equivalent access controls. Read-only files, symlinks, non-regular files, linked files, and files with unsupported access metadata are refused. Linux requires a supported filesystem and no extended attributes (including POSIX ACLs or SELinux labels); macOS requires a cgo build, a local filesystem and no ACLs or extended attributes other than `com.apple.provenance`, which macOS adds itself. Use `--output` with a new directory in those cases. This is not an inode or metadata backup, nor a guarantee of atomic replacement on non-Unix platforms.
- Exit with code 3 when no artifacts match filters and `--allow-empty` is not set.

### 9.12 Error messaging standard
- First line states the human-readable cause (`Error: failed to fetch job 'team/app' (403 Forbidden)`).
- Follow with concise remediation hint (`hint: check that your token has Job/Read permission`).
- Mention `JK_LOG=debug` (or `--trace`, *planned*) for verbose logs. Never surface raw HTML responses; log sanitized details under trace mode only.

### 9.13 Rate limiting & concurrency controls *(planned)*
- Default to 4 concurrent outbound requests; configurable via `--max-concurrency` CLI flag, `JK_MAX_CONCURRENCY` env var, or `config.concurrency` per context.
- Implement token-bucket rate limiting (default 5 requests/second burst 10). Allow overrides via config for high-throughput automation with caution banner.

## 10. Companion Plugin Design *(planned — `plugin/` is a stub; the CLI runs against baseline Jenkins APIs today)*

### 10.1 Overview
- Plugin name: `jk-api` (working name).
- Built with Jenkins plugin parent POM, Java 11 (matching Jenkins LTS baseline 2.361+).
- Provides REST endpoints under `/jk/api/**` and SSE topics under `/jk/events/**`.
- Packages Jenkins descriptors to register capabilities; the CLI will detect the plugin via `GET /jk/api/status` (planned).

### 10.2 Runs Facade
- Endpoint: `GET /jk/api/runs?jobPath=<path>&limit=<n>&after=<buildNumber>` returns normalized list of runs (id, number, status, result, startTime, duration, branch, commit, stages, artifacts, testSummary).
- Endpoint: `GET /jk/api/runs/<jobPath>/<buildId>` returns full detail, combining classic build data and Pipeline REST when available.
- Endpoint: `GET /jk/api/runs/<jobPath>/<buildId>/logs?start=<offset>` returns structured progressive log pointer.

### 10.3 Job Provisioner
- Endpoint: `POST /jk/api/jobs` with payload describing job type (`pipeline`, `multibranch`, `freestyle`), SCM, Jenkinsfile path, parameters, triggers.
- Endpoint: `PUT /jk/api/jobs/<jobPath>` updates existing job declaratively.
- Implementation internally uses Job DSL or config XML generation with validation and diff preview (optional `dryRun=true` query).
- Returns created job URL and warnings.

### 10.4 Credentials Facade
- Endpoint: `GET /jk/api/credentials?scope=system|folder&folderPath=...` returns normalized credential list.
- Endpoint: `POST /jk/api/credentials` accepts simplified JSON for common types:
  ```
  {
    "scope": "folder",
    "folderPath": "team/app",
    "type": "secretText",
    "id": "slack-token",
    "description": "Slack notifier",
    "data": {"secret": "****"}
  }
  ```
- Endpoints for update (`PUT`) and delete (`DELETE`) mirror this shape.
- Plugin maps to underlying Credentials plugin classes and handles folder RBAC checks.
- CLI falls back to core Jenkins endpoints (`/credentials/store/system/domain/_/api/json`, `/job/<path>/credentials/store/folder/domain/_/api/json`) when the companion plugin is unavailable, emitting a single informational warning.
- Current CLI supports secret text credentials via `jk cred create-secret`; additional credential types (username/password, SSH, certificates) follow the same payload wiring.
- Jenkins plugin management (`jk plugin`) shells out to `/pluginManager/api/json` for inventory and `/pluginManager/installNecessaryPlugins` for installs, mirroring `gh extension` UX with a confirmation prompt (bypass via `--yes`).

- `jk plugin install` posts `<install plugin="shortName@version"/>` XML to `/pluginManager/installNecessaryPlugins` after confirming with the user (skip prompt via `--yes`).

### 10.5 Events Router
- Exposes SSE stream at `/jk/events/stream?topics=run,queue,node`.
- Converts Jenkins event bus notifications and SSE Gateway messages into stable JSON events:
  ```
  { "topic": "run.started", "job": "team/app/main", "build": 128, "timestamp": "...", "causes": [...] }
  ```
- Supports server-side filters and heartbeat frames.

### 10.6 Safety & Permissions
- Enforces `@RequirePOST` on mutating endpoints.
- Validates user permissions (e.g., `Job.CREATE`, `Credentials.CREATE`) before invoking operations.
- Supports `X-Client-Dry-Run: true` header to preview actions.
- Emits audit log entries to Jenkins log with user, endpoint, parameters.

### 10.7 Packaging & Dependencies
- Depends on Pipeline, Credentials, SSE Gateway, Job DSL plugins via optional dependencies; features degrade gracefully when absent.
- Ships with simple configuration page allowing admins to disable individual endpoints or require admin approval.
- Versioned REST contract; `/jk/api/status` returns `{ "version": "1.0.0", "features": ["runs","credentials","events"], "minClient": "0.3.0", "recommendedClient": "1.0.0" }`. Planned: the CLI compares its version, warns on incompatibility, and falls back to core APIs when it is below `minClient`.

## 11. Security Considerations
- CLI encourages dedicated service accounts with least privileges; documentation includes recommended Jenkins matrix permissions per command.
- Tokens stored in OS keychain (macOS Keychain, Windows Credential Manager, Linux Secret Service). When `--allow-insecure-store` or `JK_ALLOW_INSECURE_STORE=1` is set, the CLI uses encrypted file storage; noninteractive unlocks can use `JK_KEYRING_PASSPHRASE`, `KEYRING_FILE_PASSWORD`, or `KEYRING_PASSWORD`.
- Companion plugin uses Jenkins standard stapler routing with CSRF crumb requirements and Strict-Transport-Security headers (inherits from controller).
- Provide `jk auth logout --purge` to remove cached tokens and crumbs.
- Support mutual TLS by allowing custom CA bundles via `--ca-file` and `JK_CA_FILE`.
- Logging redacts tokens and secrets both client and server side.

| Command group                                       | Required Jenkins permissions                                           |
|-----------------------------------------------------|------------------------------------------------------------------------|
| `auth`, `context`, `config` *(config planned)*      | Client-side only                                                       |
| `job ls`, `job view`, `job config`                  | `Overall/Read` + `Job/Read` (folder scoped)                            |
| `job create`                                        | `Job/Create` + `Job/Configure` (folder scoped)                         |
| `job configure`                                     | `Overall/Read` + `Job/Read` + `Job/Configure` (folder scoped)         |
| `job scan`                                          | `Overall/Read` + `Job/Read` + `Job/Build` (folder scoped)             |
| `run start`                                         | `Job/Build`                                                            |
| `run cancel`                                        | `Job/Cancel` (or equivalent policy)                                   |
| `run rerun`                                         | `Job/Build` (re-triggers via core `build`/`buildWithParameters`)      |
| `run restart-from` *(planned)*                      | Plugin-specific (`Replay`, `Restart from Stage`)                      |
| `log follow`, `artifact ls/download`, `test report` | `Job/Read`                                                             |
| `cred ls`                                           | `Credentials/View` (system or folder scoped)                           |
| `cred create/update/delete`                         | `Credentials/Create`, `Credentials/Update`, `Credentials/Delete`      |
| `node ls`                                           | `Overall/Read`                                                         |
| `node cordon/uncordon`, `node rm`                   | `Computer/Configure` (rm also `Computer/Delete` if enabled)            |
| `queue ls`                                          | `Overall/Read`                                                         |
| `queue cancel`                                      | `Job/Cancel`                                                           |
| `plugin ls/install/enable`                          | `Overall/Administer`                                                   |
| `casc apply/export/reload` *(planned)*              | `Overall/Administer`                                                   |
| `events stream`, `metrics` *(planned)*              | `Overall/Read` (metrics may require `Overall/Administer` per policy)  |

## 12. Technology Selection & Tooling

### 12.1 CLI
- Language: Go 1.26+ (module mode, static builds).
- Libraries:
  - `spf13/cobra` + `spf13/pflag` for command structure.
  - `spf13/viper` for config binding and env overrides.
  - `go-resty/resty` for HTTP client with retry/backoff.
  - `99designs/keyring` for cross-platform secret storage.
  - `fatih/color` for TTY coloring (with disable flag).
  - `tidwall/gjson` (or typed structs) for JSON filtering; `tidwall/sjson` when editing JSON.
  - `r3labs/sse/v2` or `launchdarkly/eventsource` for SSE streams.
  - Lightweight table renderer (e.g., `olekukonko/tablewriter`) or custom formatting to minimize dependencies.
  - `rs/zerolog` (or similar) for structured logging.
  - `spf13/afero` for test-friendly filesystem abstraction.
- Testing:
  - `stretchr/testify` for assertions.
  - `h2non/gock` for HTTP mocking.
  - Integration tests using Dockerized Jenkins via `testcontainers-go`.
- Build & release:
  - `make` or `mage` tasks for lint/test/build.
  - `golangci-lint` for linting.
  - `goreleaser` to produce binaries and release artifacts (tarballs, checksums, SBOM).
  - Provide Docker image for CI pipelines (Go + required tools).

### 12.2 Companion Plugin
- Language: Java 11 (optionally Kotlin for DSL-heavy areas).
- Build: Maven with Jenkins plugin parent POM (baseline matching LTS).
- Testing:
  - `jenkinsci/jenkins-test-harness` (`JenkinsRule`) unit/integration tests.
  - Contract tests verifying REST endpoints with CLI fixtures.
- Dependencies:
  - `workflow-api`, `workflow-job`, `workflow-cps` for pipeline data.
  - `credentials`, `credentials-binding`.
  - `job-dsl`.
  - `sse-gateway`, `pubsub-light` optional.
- Release: hosted on internal update center or artifacts repository (Artifactory), packaged as `.hpi`.

### 12.3 Development Workflow
- Mono-repo layout with `/cmd/jk`, `/internal/...`, `/plugin`.
- Use GitHub Actions or Jenkins pipelines for CI: run Go tests, plugin Maven tests, integration suites.
- Manage dependencies with Renovate or Dependabot.
- Documentation site generated via MkDocs or Docusaurus (optional) fed by `docs/`.

## 13. Observability & Telemetry *(planned)*
- CLI:
  - `--trace` flag outputs HTTP request/response summaries (headers sanitized).
  - Optional OpenTelemetry exporter via `JK_OTEL_EXPORTER` for command metrics (duration, exit code) when teams opt in.
  - `jk analytics enable|disable` (or `JK_ANALYTICS=0|1`) controls telemetry; when enabled, CLI emits command name, duration, exit code, Jenkins capability hash, and anonymized client identifier.
- Plugin:
  - Exposes metrics under `/jk/metrics` (or integrate with Prometheus registry) showing API usage counts, error counts, latency histograms.
  - Logs structured audit events to Jenkins logs (JSON line format).
  - Supports configurable log level via Jenkins system configuration.

## 14. Testing Strategy

### 14.1 CLI
- Unit tests per package with coverage target 80%.
- Contract tests using recorded fixtures from Jenkins LTS to guard JSON schema stability.
- Integration tests:
  - Spin up Jenkins LTS container with required plugins via Docker Compose or Testcontainers.
  - Run scenarios: login, create job, trigger run, follow logs, download artifact.
  - Ensure tests cover crumb logic, SSE fallback, plugin detection.
  - Repository provides `hack/e2e/` for the JCasC bundle, custom controller image, and helper scripts plus `test/e2e` Go suites that exercise the CLI against the dogfood pipeline defined in `Jenkinsfile`.

### 14.2 Companion Plugin
- JenkinsRule tests for each endpoint validating permission enforcement, payload schema, and error paths.
- Smoke tests deploying plugin to container and executing CLI integration suite.
- Performance tests ensuring endpoints respond within acceptable latency under load (simulate ~100 concurrent clients).

### 14.3 Continuous Integration
- Pipeline stages: lint -> unit tests (Go + Java) -> build binaries -> integration tests (matrix by OS) -> package artifacts -> publish preview docs.
- Nightly job to run extended integration matrix (multiple Jenkins versions, plugin combinations).
- Maintain continuous integration matrix for `2.361.4`, `baseline+~1yr`, and latest LTS, ensuring CLI + plugin tests run across all three.

## 15. Implementation Roadmap

### Phase 0 – Project Bootstrap (Week 0-1)
- Initialize repository structure (`cmd/jk`, `internal/...`, `/plugin`).
- Set up Go module, basic Cobra scaffold, logging, configuration plumbing.
- Establish CI pipeline (lint, unit tests) and coding standards.
- Document contributing guidelines and decision log format.

### Phase 1 – CLI MVP (Week 2-6)
- Implement contexts/auth storage, crumb handling, HTTP client abstraction.
- Deliver commands: `auth`, `context`, `job ls/view/create`, `run start/ls/view`, `log follow`, `artifact ls/download`, `queue ls/cancel`, `test report`.
- Add `--json` output and table renderer.
- Build integration test harness against Jenkins LTS without companion plugin.
- Ship `examples/parity-smoke.sh` demonstrating `jk` parity with `gh` workflows (login, job ls, run follow exit codes, artifact download, credential create).
- Publish the initial preview release with documentation for supported commands.

### Phase 2 – Core Admin Features (Week 7-11)
- Add credentials CRUD (direct Credentials API), node cordon/uncordon, plugin list/install (with confirmations), JCasC apply/export (existing endpoints).
- Implement events stream (SSE + polling fallback) and metrics fetch.
- Harden error handling, add retries and capability detection logic.
- Ship autocompletion scripts and extension framework skeleton.
- Release v0.2.0 with updated docs and changelog.

### Phase 3 – Companion Plugin (Week 12-18)
- Scaffold plugin project, implement `/jk/api/status`.
- Deliver runs facade endpoints and integrate CLI to consume them (stage graph parity for freestyle/matrix jobs).
- Implement job provisioner with high-level YAML spec support.
- Implement credentials facade and event router (SSE topics).
- Add audit logging and admin configuration UI.
- Publish plugin beta and CLI v0.3.0 toggling enhanced features automatically.

### Phase 4 – Polish & Extensions (Week 19-22)
- Finalize extension tooling (`jk extension install/ls/rm`).
- Add CLI telemetry opt-in and improved error messages.
- Improve artifact filtering, test summaries, queue watch using SSE.
- Package installers (Homebrew tap, Scoop manifest, `.deb` via nfpm shipped; RPM optional).
- Document plugin installation and security practices.
- Release v1.0.0.

### Phase 5 – Maintenance & Scale (post GA)
- Add TUI variant for `jk run watch`.
- Support additional credential types (certificates, Kubernetes service account tokens).
- Evaluate caching strategies and offline modes for metadata.
- Track Jenkins upstream changes and update compatibility matrix.

Each phase is gated by acceptance criteria (functional coverage, test suite passing, documentation updates).

## 16. Release & Distribution Plan
- Use semantic versioning for CLI (`vMAJOR.MINOR.PATCH`).
- Publish binaries to GitHub Releases with checksums and SBOM (CycloneDX via `syft`).
- Homebrew: maintain tap repository to install `jk`.
- Windows: deliver Scoop manifest and optional MSI installer (WiX) for enterprise distribution.
- Provide offline bundles (CLI binaries, checksums, trusted CA instructions) for air-gapped environments.
- Companion plugin distributed via internal update center (Jenkins plugin manager) with release notes.
- Provide `jk version --check` to notify users of updates (opt-in).

## 17. Risks & Mitigations
- **API inconsistency across Jenkins versions:** test against supported LTS versions; implement feature flags and graceful degradation messages.
- **CSRF or crumb failures:** fallback detection, clear remediation guidance, ability to disable crumb usage if server configured accordingly.
- **Plugin optional dependency drift:** maintain compatibility matrix, adopt Jenkins plugin BOM, run nightly compatibility tests.
- **Performance impact on controller:** ensure CLI uses `tree` filters and rate limits; plugin caches heavy data and enforces paging.
- **Security of stored tokens:** default to OS keyring; require explicit opt-in before encrypted file storage.
- **User expectation mismatch:** invest in documentation, `jk help` examples, `jk doctor` command to validate environment.

## 18. API Contracts Reference
- Canonical JSON schemas, cursor contracts, and status payloads live in `docs/api.md`. Changes to these artifacts require a semver-major or explicit compatibility notes.
- Fixtures used in integration and contract tests mirror the samples in `docs/api.md` to guarantee parity between CLI and plugin implementations.

## 19. Open Follow-Ups
- Schedule FIPS-compatible build validation during the 1.x cycle and document cryptography constraints.
- Gauge demand and prioritize timeline for RPM packages and apt/yum repositories after GA (`.deb` artifacts already ship on GitHub Releases).
- Reassess priority of OIDC/SSO support post-v1.0 based on customer feedback.
- Monitor usage of `jk analytics` opt-in telemetry and publish governance documentation alongside release notes.

## 20. Ready-to-code checklist
- [x] Normative exit codes and `jk run --follow` result mappings captured (§9.6).
- [x] Pagination, cursor semantics, and `--limit/--cursor/--since/--until` behavior documented (§9.7, docs/api.md).
- [x] JSON schemas for runs, credentials, events, and status handshake published (`docs/api.md`).
- [x] Jenkins permission map per command group defined (§11).
- [x] Supported Jenkins LTS matrix and compatibility policy finalized (§2, §14).
- [x] CLI ↔ plugin handshake headers and `/jk/api/status` response specified (§2, §9.3, §10.7).
- [x] Job path encoding algorithm detailed (§9.8).
- [x] Proxy precedence, CA handling, and telemetry policy outlined (§2, §9.2, §13).
- [x] `jk doctor` scope and outputs defined (§5).
- [x] Artifact download semantics and concurrency controls captured (§9.11, §9.13).
- [x] Error messaging style and trace guidance documented (§9.12).

---

This specification provides the shared blueprint needed to begin implementation while leaving room for iterative discovery. Update as decisions solidify during development.
