# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.0.55] - 2026-12-27
### Fixed
- `jk node cordon` on a node that is already cordoned no longer brings it back online, and `jk node uncordon` on an online node no longer takes it offline. Before, `jk` switched the node to the other state each time and reported the state that you asked for. Now it reads the node first and says when there is nothing to change.
- `jk node cordon --message` on a node that is already cordoned replaces its message.
- `jk node cordon`, `uncordon` and `rm` know the name `Built-In Node`, as `jk node ls` prints it.


## [0.0.54] - 2026-12-25
### Fixed
- `jk run start --follow` and `jk run rerun --follow` print the log to its end before they report the result. The last lines of a failed build are no longer lost, and `still running` lines no longer appear inside the log.
- `--follow`, `--wait` and `jk run watch` keep waiting through up to five consecutive 5xx replies instead of failing on the first one.
- A finished build without a result is reported as `UNKNOWN` instead of `SUCCESS` by `jk run start`, `jk run rerun`, `jk run view` and `jk log`. `jk run` with `--follow`, `--wait` or `--exit-status` exits 1 for it and for any other unrecognized result.
- `jk run ls --filter` searches the job's history until `--limit` matching runs are found, and `--group-by` counts every matching run. Before, both looked at only the newest `--limit` plus 50 builds and then reported that there was nothing more. One command searches up to 5000 builds; if that bound stops it, the output says so (`scanStoppedAfter` in JSON) and gives a cursor for the older builds.
- `jk run ls --json` always includes `items`, also when no run matches.
- `jk search` searches at most `--max-scan` builds per job, as documented, instead of up to 50 more.
- `jk search` no longer prints `No matching runs found` when `--max-scan` stopped the search. It says that older builds were not searched (`scanStoppedAfter` in JSON) and that a higher `--max-scan` searches them. The help and the docs now say that it lists runs, not jobs.
- `jk search` lists the jobs in all folders with one request instead of one request per folder, and reads up to 8 jobs at a time. Without a filter it asks each job for `--limit` builds instead of 500; with a filter it asks for the rest of `--max-scan` only when the newest `--limit` plus 50 builds do not hold enough matches. If the single request fails or times out, `jk` lists the folders one by one as before.
- `jk run start` with a mistyped job name no longer lists every folder one by one before it reports that the job was not found. Only `--fuzzy` can still do that, when the single request fails.
- `jk run start` with a mistyped job name no longer waits forever for a selection when there is no terminal. It exits with the list of similar jobs, as with `--non-interactive`.
- When `jk run start` does not find a job, the error names the context and points to `jk job ls`. Before, it suggested a `jk search` that could not find a job in a nested folder or a job without runs.
- `jk` no longer waits forever for a keyring that does not answer, or for another `jk` process that is using the macOS Keychain. The command exits with an error after 60 seconds, or after 3 seconds when nobody can answer a prompt. `JK_KEYRING_TIMEOUT` changes the limit.
- The encrypted file store no longer waits for the lock of the macOS Keychain. If it needs a passphrase and there is no terminal, the error names `JK_KEYRING_PASSPHRASE`.
- Commands no longer request `/jk/api/status`, `/sse-gateway/stats` and `/prometheus` before their own request. No command used the answers.
- `jk run view --result` no longer downloads the test report.
- The configuration setting `preferences.max_concurrency` is removed, because it had no effect. A file that contains it still loads.
- `jk artifact download` can replace a file on macOS that has only the `com.apple.provenance` attribute, which macOS adds to files that `jk` downloaded.


## [0.0.53] - 2026-12-15
### Fixed
- `jk artifact download` stages downloads before replacing existing files and refuses replacements when write access or equivalent file access controls cannot be verified.
- `jk log --follow` waits for the build to finish and prints the final run status instead of exiting when the progressive log ends early.


## [0.0.52] - 2026-12-15
### Fixed
- `jk run rerun` preserves every value of a multi-value build parameter.
- `jk cred create-secret` submits the credential payload in Jenkins' `json` form field.
- `jk auth login` keeps the previous context, active selection and token when storing new credentials fails.


## [0.0.51] - 2026-12-15
### Changed
- `jk job ls` requests only names and URLs by default. Use `--with-status` to restore the `color` field in JSON output.

### Fixed
- Stop retrying timed-out Jenkins requests. Set `JK_TIMEOUT` to change the default 30-second timeout for non-streaming requests.

### Added
- `jk log --tail/--grep`: human output now shows `[showing last N of M lines]` when the tail hides earlier lines, and JSON/YAML output gains `totalLines` with the number of matching lines.

### Added
- `jk run view <jobPath>` and `jk log <jobPath>` accept an omitted build number and resolve the job's `lastBuild` with one API call; jobs without builds fail with a clear error.


## [0.0.50] - 2026-12-14
### Changed
- Publish skills with a pinned version of Skild and locked dependencies.


## [0.0.49] - 2026-12-13
### Security
- Require Go 1.26.12, `golang.org/x/net` 0.64.0 and `golang.org/x/crypto` 0.61.0 to address published dependency advisories.


## [0.0.48] - 2026-11-30
### Fixed
- Match a literal closing bracket in job and artifact glob filters (for example, `[]]`), via the Doublestar update in [#221](https://github.com/avivsinai/jenkins-cli/pull/221).


## [0.0.47] - 2026-11-19
### Fixed
- List more than 100 builds with `jk run ls --limit` and follow cursors through older retained builds. Contributed by benjamin-di in [#214](https://github.com/avivsinai/jenkins-cli/pull/214).


## [0.0.46] - 2026-11-18
### Fixed
- Submit Extended Choice checkbox and multi-select parameters with `jk run start --param-list` and reject repeated parameter names. Reported by Tair-Bitan in [#211](https://github.com/avivsinai/jenkins-cli/issues/211).


## [0.0.45] - 2026-11-09
### Fixed
- Fetch newly created release tags before GoReleaser resolves the release version.
  The 0.0.44 publish run was stopped before packaging because it shared this defect.
  This release includes the lost-mutation-reply fix documented under 0.0.44 below.


## [0.0.44] - 2026-11-09
### Fixed
- Do not replay mutating requests after a transport failure; preserve read retries and one authentication/crumb refresh after a 401/403 response.


## [0.0.43] - 2026-11-06
### Added
- GitHub Actions `Release request` workflow to open a `chore(release): vX.Y.Z` PR from `workflow_dispatch`, so a release can be cut without running `scripts/release.sh` locally.
- Headless authentication through `JK_TOKEN` and ephemeral `JK_URL`/`JK_USER`
  contexts, with credential-source reporting and no token persistence.
- `jk run watch --commit` follows a source revision from queue to completion,
  with structured output, result exit codes, timeouts and signal cancellation.
- JUnit failure details and regression history, `test report --failed`, and
  bounded failed-test diagnostics in `run view --summary`.
- Optional Pipeline Graph View stage/step inspection through `run steps` and
  isolated node logs through `log --step`.
- Completed-console `log --tail` and regular-expression `log --grep`, with
  bounded memory and explicit completeness/truncation metadata.

### Fixed
- Stream `log --follow` responses in bounded chunks, including completed consoles.
- Derive JUnit totals from pass/fail/skip counts when Jenkins omits the total.
- Enforce the console snapshot byte budget even for a large single response.
- Sanitize terminal controls in new human test and Pipeline metadata output.
- `jk run ls`, `jk run view` and `jk search` report the job's own source commit,
  branch and repository when a Pipeline library is loaded from Git. They
  previously showed the library checkout's revision. Pull requests built with
  the merge strategy report the pull request head commit and its branch and
  repository. Bitbucket and GitLab pull request revisions, which carry neither
  `hash` nor `pullHash`, keep the previous behaviour.

### Security
- Build with golang.org/x/net 0.62.0, which fixes GO-2026-6860 and
  GO-2026-6866.


## [0.0.42] - 2026-10-25
### Security
- Build with golang.org/x/net 0.61.0 and golang.org/x/crypto 0.58.0, which fix
  published security advisories.
- Release and skill-publishing workflows run on Node 24.


## [0.0.41] - 2026-10-20
### Fixed
- macOS release binaries run on macOS 13 and later again. Releases built on the
  `macos-latest` runner required macOS 26, so older Macs refused to start `jk`.
- macOS release binaries are signed with a Developer ID and notarized when the
  release signing secrets are configured. Keychain then keys the token's
  partition to the team ID instead of the build hash, so one "Always Allow"
  survives `brew upgrade`. The first run of the first signed release asks one
  last time.


## [0.0.40] - 2026-10-19
### Changed
- Build with updated Go dependencies: doublestar 4.10.3, go-gh 2.16.2,
  go-colorable 0.1.16 and x/term 0.47.0 (#167).


## [0.0.39] - 2026-10-15
### Added
- `jk auth login --with-token` reads the API token from stdin, so a script signs in without the token showing in the process list. It needs `--username` and refuses `--token`.


## [0.0.38] - 2026-10-11
### Added
- `jk auth login` hints at the `front_door` config block when verification is rejected (401/403/407) by something that is not Jenkins (no `X-Jenkins` header) and the context has no `front_door` block.
- Per-context `front_door` config for controllers behind a WAF, SSO proxy, or Google IAP: `jk` runs `token_command` (argv, no shell), refreshes the token every 30 minutes, and sends `<header>: Bearer <token>` on every request to the controller, next to the unchanged Jenkins Basic auth. `header: Authorization` is rejected because Jenkins auth uses it (#129).
- `jk job create <name> --file config.xml` (or `--stdin`) creates a job of any type from a full config.xml in one `createItem` request; the multibranch-only flags are refused alongside it.
### Changed
- Build with the Go 1.26 toolchain and updated Go dependencies (#158).
### Fixed
- Fatal errors print one `Error:` line on stderr instead of two.
- The streaming client keeps the 30s API timeout; before, it zeroed the timeout so API calls could hang (#157).


## [0.0.37] - 2026-09-13
### Fixed
- `jk job create` now emits the Multibranch `<owner reference="../.."/>` back-ref inside `<sources>`, so created jobs can be saved in the Jenkins UI (#146).

### Changed
- README first screen names `jk`, who it is for, what it does, one-line official-CLI disambiguation, and the v0.0.36 status (REST APIs ship; companion plugin, JCasC, events, and metrics do not).
- Documentation audit against the shipped CLI: README quickstart now streams logs with `jk log --follow` (`jk run view` has no `--follow`), manual skill install points at `skills/jk`, stale version and platform lists updated; `docs/api.md` filter/operator/field catalogs, `run params` `source` values, cancel/rerun acknowledgements and the `help --json` shape corrected, with companion-plugin endpoints marked as planned; the two agent-cookbook recipes that could not work (`--limit 0`, queued-run detection) rewritten; unimplemented command groups in `docs/spec.md` marked *(planned)*; the `jk` skill documents `--no-verify` and the keyring environment variables; stale `docs/CHANGELOG.md` removed.
### Fixed
- Skip the encrypted file keyring passphrase prompt when the secrets directory is empty or existing items unlock with an empty passphrase, so `--allow-insecure-store` no longer asks to unlock unencrypted stores.



## [0.0.36] - 2026-08-11
### Fixed
- `jk auth status` and `jk auth logout` now honor context selection in positional argument, `--context`/`-c`, `JK_CONTEXT`, then active-context order. This prevents `jk -c ctx-b auth logout` from deleting the active context's configuration and credentials, and status labels a selected non-active context accurately (#127).


## [0.0.35] - 2026-06-19
### Added
- Added a Codex plugin composer icon for marketplace display (#85).
- `jk auth login` now verifies credentials against the controller (`/whoAmI/api/json`): definite rejections fail the login with SSO-aware guidance and restore the previous context, token, and active selection; unreachable controllers save unverified with a warning; `--no-verify` skips the check (#77).
- Requests that get redirected to a sign-in page (Jenkins form login, `securityRealm/commenceLogin`, or identity-provider authorize endpoints) now fail with a clear "use a Jenkins API token" error instead of an HTML parse failure; other redirects, such as artifact downloads to object storage, are unaffected (#77).
- End-to-end coverage proving Jenkins API tokens keep working when the controller uses the `google-login` SSO realm, and that password Basic auth fails with actionable guidance there (#77).
- SSO auth guidance now tells users to capture the Jenkins user ID from browser `/whoAmI/api/json` when email/login fails, covering realms that use opaque provider IDs (#102).

### Fixed
- `jk run view` and other JSON-decoding requests now fail on Jenkins non-2xx responses instead of printing zero-value data such as `Run #0 SUCCESS` after a 401/403/404 (#101).
- Made `--allow-insecure-store` and `JK_ALLOW_INSECURE_STORE=1` select encrypted file storage directly instead of trying native Linux keyrings first, so SecretService/KWallet failures no longer block the requested file backend (#88, #89).

### Changed
- Documented noninteractive encrypted file-store unlocks via `JK_KEYRING_PASSPHRASE`, `KEYRING_FILE_PASSWORD`, or `KEYRING_PASSWORD`, and clarified that `KEYRING_BACKEND` remains the explicit backend override.


## [0.0.34] - 2026-05-13
### Changed
- Clarified `jk auth login` username/token wording and added README/docs/spec/skill sections walking Google/OIDC/SSO users through the Jenkins API token workflow (#82).
- Bumped runtime dependencies: `github.com/mattn/go-isatty` 0.0.21 → 0.0.22 (Windows 7 pipe-name fix) and `github.com/rs/zerolog` 1.35.0 → 1.35.1 (restore `Err()` logging when `ErrorStackMarshaler` returns nil) (#75).


## [0.0.33] - 2026-05-11
### Fixed
- Removed the accidentally committed root-level `jk` binary and added a repository hygiene CI check to prevent it from returning (#79).
- Checked the Darwin keychain lock file close error so local macOS lint is clean (#79).


## [0.0.32] - 2026-04-24
### Added
- Release archives now bundle the `skills/jk/` directory alongside the CLI binary and docs, so plugin/skill consumers get documentation out of the box.
- Release artifacts now ship CycloneDX SBOMs (one `.sbom.json` per archive) generated by Syft.
- Linux release artifacts now include Debian packages (`jk_X.Y.Z_{amd64,arm64}.deb`) in addition to tarballs.
- `gh attestation verify --repo avivsinai/jenkins-cli <file>` now verifies build-provenance attestations on every released artifact (the v0.0.31 attestation step failed on macOS runners and is repaired here).
- `cmd/docgen` generates Cobra command-reference markdown under `skills/jk/rules/`. New Makefile targets `generate-skill` and `check-generated-skill` enforce the rules stay in sync with the CLI surface in CI.

### Changed
- Renamed `scripts/sign-darwin-binary.sh` to `scripts/codesign-macos.sh` to match the bitbucket-cli convention.
- Release pipeline now uses portable shell for attestation-subject collection (removes the Bash-4 `mapfile` dependency that made v0.0.31's attestation step fail on macOS runners).
- Release verification now runs `gofmt`, `go vet`, `make check-generated-skill`, tests, and a version-embedded build gate, matching bitbucket-cli.
- `.goreleaser.yaml changelog.use` switched from `github` to `git` for more hermetic release-note generation.


## [0.0.31] - 2026-04-24
### Fixed
- macOS Keychain "Always Allow" now survives `brew upgrade jk`. The release codesign script pins the Designated Requirement to the bundle identifier (`-r='designated => identifier "..."'`) instead of letting it default to the cdhash, which changes on every build. This mirrors the fix shipped in `bitbucket-cli` for the same underlying issue.
- Token saves on macOS now delete any stale Keychain item before writing, so the new entry is created with the current binary's DR instead of inheriting an ACL from a previous jk build. Re-run `jk auth login` once after upgrading to benefit.
- macOS Keychain items created by jk now set `KeychainTrustApplication` on darwin, so fresh items trust the calling binary at create time instead of prompting on every access. `KeychainAccessibleWhenUnlocked` is set alongside for forward compatibility (currently a no-op on the file-based Keychain path 99designs/keyring uses).
- Widened `secret.Store.Delete` to treat `os.ErrNotExist` as success so the encrypted file backend matches Keychain semantics.


## [0.0.30] - 2026-04-07
### Fixed
- Skipped nil parameter values in rerun payloads so optional Jenkins parameters are no longer serialized as the literal string `<nil>` (#46).
- Rendered nil parameter values as empty string instead of `<nil>` in human-readable `jk run view` output (#59).
- Consolidated skill publishing into the release workflow so it no longer depends on tag-push events that `GITHUB_TOKEN` cannot trigger.
- Pinned all GitHub Actions to commit SHAs across every workflow for supply-chain safety.
- Added missing `timeout-minutes` and `concurrency` blocks to all workflows.
- Standalone publish-skill workflow now accepts `workflow_dispatch` with an explicit `tag` input.

### Changed
- Bumped `github.com/itchyny/gojq` from 0.12.18 to 0.12.19 (bugfixes + regexp caching performance) (#58).
- Bumped `actions/setup-node` from 4.4.0 to 6.3.0 in CI workflows (#57).


## [0.0.29] - 2026-04-05

### Added
- Added `jk job create` for Bitbucket-backed Multibranch Pipeline jobs, including flags for Jenkinsfile path, credentials, branch discovery strategy, and pull request discovery.
- Added `jk job config` to fetch raw `config.xml`, `jk job configure` to replace or patch it, and `jk job scan` to trigger multibranch rescans.
- Added shared XML patch helpers plus targeted unit and end-to-end coverage for job creation, config round-trips, stdin/file updates, and scan triggering.

### Fixed
- Preserved literal `$` characters during XML replacement and rejected `--script-path` updates unless the target factory is `WorkflowBranchProjectFactory`.
- Validated output flags before `job create`, `job config`, `job configure`, and `job scan` perform Jenkins-side effects, and removed stale references to a nonexistent `jk job delete` command.
- Surfaced Jenkins response body details on create/config failures, preserved `--insecure` when `--ca-file` is also set, and accepted Jenkins `302` redirects for successful scan triggers.
- Improved scan safety and diagnostics by validating multibranch targets before posting `/build?delay=0`, adding a clearer non-buildable-job error, setting required request content types, and aligning the e2e Jenkins image with the Bitbucket multibranch plugin.

## [0.0.28] - 2026-04-02
### Fixed
- Passed the temp release-notes path directly to GoReleaser so GitHub Actions preserves the `--release-notes` argument during publishing.


## [0.0.27] - 2026-04-02
### Fixed
- Wrote generated GitHub release notes to the runner temp directory so GoReleaser can publish without dirtying the checked-out tree.


## [0.0.26] - 2026-04-02
### Changed
- Switched releases to the shared PR-based `scripts/release.sh` flow, with `CHANGELOG.md` supplying the GitHub release notes and CI creating the version tag only after the merged release commit verifies.

### Fixed
- Removed deprecated release shims so there is exactly one supported release entrypoint.


## [0.0.25] - 2026-04-01

### Fixed
- Keyed manual release rerun concurrency by tag so rerunning one release tag cannot cancel a different release recovery run.

## [0.0.24] - 2026-04-01

### Fixed
- Treated `Version already exists` as success when a skill publish reruns after retrying without an alias, preventing false-negative publish failures on release reruns.

## [0.0.23] - 2026-04-01

### Changed
- Simplified the GitHub release workflow to use `actions/setup-go`'s built-in module and build caching instead of a separate cache step, making tag reruns more reliable.

## [0.0.22] - 2026-04-01

### Fixed
- Reworked macOS signing invocation so Linux CI, Jenkins-based end-to-end tests, and GoReleaser all call the helper through `bash` instead of relying on executable mode propagation through every checkout path.

## [0.0.21] - 2026-04-01

### Fixed
- Serialized macOS keychain reads and writes behind an inter-process lock to prevent prompt storms when multiple `jk` processes access the same token concurrently.
- Ad-hoc signed macOS binaries with the stable identifier `io.github.avivsinai.jk` in both local builds and GoReleaser artifacts so Keychain approvals survive Homebrew upgrades.

## [0.0.20] - 2026-03-31

### Changed
- Bumped `github.com/rs/zerolog` from `1.34.0` to `1.35.0`.

### Fixed
- Release and skill publishing now fail fast when the tag version does not match the skill and plugin manifests, preventing another partially aligned tag.

## [0.0.19] - 2026-03-31

### Fixed
- `jk search` and `jk run search` now accept `--with-meta` as a compatibility alias, while the docs now explain that structured search output already includes lightweight metadata by default.

## [0.0.16] - 2026-02-25

### Changed
- `--quiet`/`-q` now also suppresses resty HTTP client warnings (e.g. "Using Basic Auth in HTTP mode") for plain-HTTP Jenkins instances.

## [0.0.15] - 2026-01-27

### Fixed
- Fixed `-p/--param` flag incorrectly splitting comma-separated values. Parameters like `SERVICES=a,b,c` are now preserved as a single value instead of being split into multiple parameters. Changed from `StringSliceVarP` to `StringArrayVarP` in cobra flag definition.

## [0.0.13] - 2025-12-31

### Changed
- `--format` now validates allowed values (`json`, `yaml`) and rejects unsupported formats.
- `--json`/`--yaml` and `--format` conflicts are validated up front with gh-style errors.
- `--jq`/`--template` validations run before command execution and accept `--format=json`.
- JSON and jq outputs are pretty-printed only when stdout is a TTY; piped output is compact.

## [0.0.12] - 2025-12-31

### Added
- `--jq` flag for filtering JSON output using jq expressions (`jk run view --json --jq '.result'`)
- `--result` flag to output only the build result (SUCCESS, FAILURE, etc.)
- `--exit-status` flag to exit with code based on build result
- `--wait` flag for blocking until build completes without log streaming
- `--quiet`/`-q` flag to suppress non-essential output (outputs build number in scripting mode)
- `--summary` flag for human-readable build summary with colors and status symbols
- `--template`/`-t` flag for Go template output formatting
- `--format` flag for output format selection (json, yaml, table)
- `JK_QUIET` environment variable support
- Documented `JK_CONTEXT` environment variable in help text

### Fixed
- Interval validation in `--wait` to prevent ticker panic on zero/negative values

## [0.0.11] - 2025-12-14
- CI: upgraded golangci-lint-action to v9 and golangci-lint to v2.
- CI: stabilized required check names for branch protection.

## [0.0.10] - 2025-12-10
- Updated dependencies (go-gh, docker, resty, cobra, x/term).

## [0.0.9] - 2025-10-26
- Fixed version information display for `go install` users by adding runtime/debug.ReadBuildInfo() fallback, showing proper version instead of "dev".

## [0.0.8] - 2025-10-20
- Fixed authentication streaming issues.

## [0.0.7] - 2025-10-20
- Fixed macOS release binaries by enabling cgo so the CLI can access the system Keychain again.

## [0.0.6] - 2025-10-20
- Restored the encrypted file keyring fallback for existing contexts without `allow_insecure_store`, fixing authentication for headless hosts upgrading from earlier releases.

## [0.0.5] - 2025-10-20
- Added top-level `jk search` alias (wrapping `jk run search`) with refreshed help text, documentation, and CLI hints for job discovery ergonomics.
- Redesigned `jk --help` output with gh-style command groups, flag summaries, and examples for improved discoverability.

## [0.0.4] - 2025-10-18

- Added discovery-focused flags to `jk run ls` (`--filter`, `--since`, `--select`, `--group-by`, `--with-meta`) with a versioned JSON schema and metadata payload for agents.
- Introduced `jk run params` for parameter discovery (config- and run-based sources) with frequency and sample heuristics.
- Added `jk run search` for cross-job discovery with folder/glob support and schema-aligned output.
- Exposed `jk help --json` to emit a versioned command/flag catalog and documented exit codes.
- Factored reusable filter parsing/evaluation utilities for parameter/artifact/cause matching and expanded test coverage.
- Initial open-source preparation (community health files, README refresh).
- Improved `jk run --fuzzy` ranking by wiring the command to the new fuzzy scorer and adding regression tests.
