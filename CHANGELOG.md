# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.4.0] - 2026-12-28
### Fixed
- `history delete <id> --all` and `history delete <id> --failed` now fail. Before, they ignored the ID and deleted all entries.
- `history delete` and `history mark-completed` find older entries on SABnzbd before 3.2.0. Before, they said "not in the history" for an entry that was there.
- `config set --json` and `rss set --json` show the names of the changed keys in `applied` and `updated`, without the values, because a value can be a password or an indexer key.
- A connection error shows the server address without the request parameters. They can hold a password.


## [0.3.0] - 2026-12-27
### Fixed
- `queue list` and `status` show the downloaded MB in the `Done/Left` column. Before, they showed the total size there, so a new job looked complete.
- `queue item priority <id> -1` sets the priority to low. Before, it failed with "unknown shorthand flag", and only `-- -1` worked. The command also accepts `low`, `normal`, `high` and `force`.
- `speed limit --rate` sets the exact rate. Before, `MB/s`, `MiB/s` and `Mbps` gave a limit that was up to 5% too high. `800K` and `4M` do not change: these units are multiples of 1024, as in SABnzbd. `1G` is now 1024M, not 1000M. In `--json`, `value` is now the rate in bytes per second.
- `speed limit --rate 50%` fails if SABnzbd has no maximum bandwidth, and tells you how to set one. Before, it printed success, but SABnzbd set no limit or kept the old one. A percentage must be a whole number from 1 to 100: SABnzbd reads 33.3% as no limit. The output and the `value` in `--json` now show the percent sign.
- `history list --completed` looks for completed entries in the full history. Before, it looked only at the newest 10 entries of any status, so it could say "0 history entries" although there were some.
- `history list` tells you when SABnzbd has more entries, for example "10 of 23 history entries". With `--json`, this note goes to stderr. Before, the list stopped at 10 entries without a note. `--failed` and `--completed` together are now an error; before, the result was always empty.
- `history delete` and `history mark-completed` exit 1 for an unknown ID and name it. The known IDs are still changed, and the output lists only those. Before, both printed success for any ID.
- `history delete` says that SABnzbd can keep a deleted entry, with its full URL, in its archive. The new flag `--permanent` deletes it there too. Before, the help said "Delete entire history", and sabx had no way to empty the archive. In `--json`, the new field `permanent` shows which one happened.
- `config set`, `categories add|set` and `rss add|set` tell you when SABnzbd stored another value than the one you sent, for example "Config updated, but SABnzbd stored 20 for queue_limit" after `queue_limit=abc`. Before, they printed only success. The exit code stays 0. In `--json`, the new field `not_stored_as_sent` lists these keys. A text value is never shown, because it can be a secret. SABnzbd reads `yes` as off; use 1 and 0.


## [0.2.1] - 2026-12-26
### Fixed
- When `queue purge` stops on an error, it now shows what it already deleted. The exit code is still 1.
- `queue purge` says "Deleted 1 item", not "Deleted 1 items".


## [0.2.0] - 2026-12-26
### Fixed
- Scoop releases publish to `bucket/sabx.json`, where Scoop reads the manifest, instead of the scoop-bucket root.
- A call that SABnzbd refuses now exits 1 with the SABnzbd message. Before, most changes exited 0 and some printed success: deleting or retrying an unknown item, a config change while the configuration is locked. Scripts that relied on exit 0 for an unknown item now fail. `queue purge` with no match still exits 0.
- `queue item priority` changes the priority. SABnzbd refused every call before, because the item ID and the priority were in the wrong order.
- `queue item move <id> top|up|down|bottom` moves the item. Before, SABnzbd ignored the request. `move <id> to N` now fails for an unknown item or a position outside the queue.
- `queue purge` keeps the downloaded data unless you add `--with-data`. Before, SABnzbd deleted the data in both cases. The kept folders show in `status orphans list`; add `--with-data` if you relied on purge to clean them up.
- `queue sort eta` sorts the queue by the share of each job that is left to download. Before, SABnzbd ignored the request and sabx exited 0.
- The ETA in `queue list`, `queue item show` and `top` shows the time left. Before, it was always blank. The `eta` field, which was always empty, is gone from the `--json` output; read `timeleft`.
- `history list --failed` lists only failed items. Before, SABnzbd ignored the filter and the list also held completed items.
- `history list` shows why an item failed: a `Failure` column in the table and `fail_message` in `--json`. In `--json`, `stage_log` entries are now `name` and `actions`; the old `stage` and `log` were always empty. The `Source` stage is left out, because its URL can hold the API key of an indexer. `dump state` changes in the same way.
- `logs list` and `logs tail` leave out the copy of sabnzbd.ini that SABnzbd appends to the log. Before, the last lines were from that copy, so `logs tail` showed settings and not the log, and parts of API keys could appear. Use `dump config` for the settings.
- `logs tail --follow` prints every new line, also when more than `--lines` arrive between two polls. It polls every 10 s, not every 2 s, because each poll downloads the whole log; `--interval` changes this.
- `server list`, `server test` and `categories list` show the configured entries. Before, they found none.
- `config set <section> --name <item>` changes the named item. Before, it left the item unchanged and created a new one named after each key. A server is found by its name, or by its display name if only one server has it. Without `--name`, `config set` on `servers`, `rss`, `categories` or `sorters` is now an error.
- `rss add` creates the feed enabled. The setting is `enable`, not `enabled`.
- `categories add <name>` without options creates the category, and `--set key=` clears a value. Before, both printed success and changed nothing.
- `config set --name`, `rss set`, `categories set` and the matching `delete` commands now fail for an unknown item or a section without named items, and `set` fails for an unknown key. Before, `set` created a new item and `delete` printed success. `categories delete` accepts any letter case, also for a name that a hand-edited sabnzbd.ini stores with capital letters.
- `speed status`, `whoami`, `doctor` and `top` show the paused state, the speed and the limit of the server. Before, they showed `paused=false` and an empty or zero speed also for a paused or busy server. The last line of `status` and `queue list` changes too, because its limit was a percentage without a unit. All now print one form: `paused=true speed=1234.00KB/s limit=5120.00KB/s`, with `limit=none` for no limit and `-` for a value that the server did not send.
- `status --json` and `dump state` fill the `status` object, which was always empty, and add `speedlimit_abs` (bytes per second) to it. `limit_kbps` in `speed status --json` and `queue list --json` is the limit in KB/s, empty for no limit; in `queue list` it was the percentage. `speed_limit` and `queue_limit` stay the percentage.
- `paused` and `kbpersec` are gone from the queue items in `--json` output. SABnzbd does not send them, so `paused` was `false` also for a paused item; read `status`.
- `status`, `speed status` and `whoami` make one request, not two, and `top` makes about a third of the requests (22, not 63, in 21 s). The request that is gone could make SABnzbd look up its public IP address each time.
- A failed `extension install` leaves no folder behind, so you can try again without `--force`. `--force` replaces the installed extension only after the new one is ready. If an earlier version left a folder behind, use `--force` once.
- A keyring that does not answer no longer holds `sabx` for 60 seconds when nobody can answer a prompt (no terminal, and a CI or SSH session or, on Linux, no display): the limit is now 3 seconds. It also covers opening the keyring, which had no limit. The error names the likely causes and `SABX_API_KEY`, which bypasses the keyring; before, it said that the API key was not found.
- With `SABX_KEYRING_BACKEND=file`, the encrypted file store no longer waits for another `sabx` process that is using the macOS Keychain.
- On macOS, `login` makes `sabx` a trusted application of the new Keychain item. Before, the item trusted no application. An existing item does not change; run `sabx logout` and then `sabx login` to replace it.
- `queue list`, `history list`, `status`, `top` and `dump state` show only the host of a URL in a job name. SABnzbd uses the full URL as the name while it fetches an NZB and after a failed fetch, and that URL can hold the API key of an indexer.
- `warnings list`, `history list` and `dump state` show only the host of a URL in a warning or a failure message, and hide a key in a file name that comes from a URL. SABnzbd writes the full URL there when an NZB is empty.
- `server test` fails and lists the matching servers if several have the given display name. Before, it tested the first one.
- `doctor` exits 1 if a check fails, and `notifications test --json` exits 1 if the test failed. Both still print the result. Before, both exited 0, so a script that ignored the output saw a success.
- `queue purge` and `queue sort` print what they did. With `--json`, `queue purge` prints the IDs of the deleted items in `deleted`. Before, both printed nothing.
- Ctrl-C during `extension install` leaves no `.install-*` folder behind. A second Ctrl-C stops at once and can leave it.
- `stage_log` is gone from the queue items in `--json` output. SABnzbd does not send it, so it was always `null`.

### Removed
- `schedule list|add|set|delete`. SABnzbd has no such config section, so these commands never worked; `schedule` now exits 1 and says so. Use the SABnzbd web UI, or read the schedules with `config get misc --key schedlines`. `dump config` no longer has the empty `scheduler` section.
- `config delete --key`. SABnzbd can only delete named items; use `--name`.


## [0.1.17] - 2026-12-06
### Added
- Cut a release from GitHub Actions: the `Release Request` workflow takes `version` (X.Y.Z), runs `scripts/release.sh --ci`, and opens the `chore(release): vX.Y.Z` PR with squash auto-merge.

### Fixed
- `history list` and `dump state` failed with `cannot unmarshal number into ... HistorySlot.completed of type string`: SABnzbd 4+ sends history `completed` (and `bytes`) as numbers. These fields now accept a JSON string or number, and history slots also carry `bytes` and `storage`.


## [0.1.16] - 2026-10-25
### Fixed
- Release workflow re-fetches the freshly created tag before the publishing steps; v0.1.14's run failed in GoReleaser because the checkout still only had pre-creation tags.


## [0.1.14] - 2026-10-25
### Fixed
- Release workflow creates the `v*` tag with the release App and pushes the
  Homebrew tap formula with a short-lived App token. The v0.1.13 release
  published its binaries but failed at the tap step on an expired PAT, so the
  tap, Docker image and skills jobs were skipped; this release completes them.

## [0.1.13] - 2026-10-25
### Security
- Build with the Go 1.26.10 toolchain and with golang.org/x/crypto 0.58.0 and
  golang.org/x/text 0.43.0, which fix published security advisories.
- Release and skill-publishing workflows run on Node 24.

### Changed
- Building from source requires Go 1.26 or later.


## [0.1.12] - 2026-10-20
### Changed
- Publish the Homebrew formula to `avivsinai/homebrew-tap` via GoReleaser `brews` (same token and Formula layout as bitbucket-cli, jk, and amq).

### Fixed
- `sabx login` on macOS release binaries failed with "open keyring: Specified keyring backend not available": the darwin binaries were cross-compiled on Linux without cgo, and the macOS Keychain backend needs cgo. Releases now build the darwin binaries with cgo on a macOS runner.
- macOS release binaries are signed with a Developer ID (identifier `io.github.avivsinai.sabx`) and notarized when the release signing secrets are configured. Keychain then keys the API key's partition to the team ID instead of the build hash, so one "Always Allow" survives `brew upgrade`. Without the secrets, releases are signed ad-hoc with the same identifier.
- Documented the live install command `brew install avivsinai/tap/sabx` alongside `go install`, GitHub release archives, Docker, and source.
- Consolidated skill publishing into the release workflow so it no longer depends on tag-push events that `GITHUB_TOKEN` cannot trigger.
- Pinned all GitHub Actions to commit SHAs across every workflow for supply-chain safety.
- Added missing `timeout-minutes` and `concurrency` blocks to all workflows.
- Standalone publish-skill workflow now accepts `workflow_dispatch` with an explicit `tag` input.


## [0.1.11] - 2026-04-02
### Fixed

- Passed the temp release-notes path directly to GoReleaser so GitHub Actions preserves the `--release-notes` argument during publishing.


## [0.1.10] - 2026-04-02
### Fixed

- Wrote generated GitHub release notes to the runner temp directory so GoReleaser can publish without modifying the checked-in `RELEASE_NOTES.md`.


## [0.1.9] - 2026-04-02
### Changed

- Switched releases to the shared PR-based `scripts/release.sh` flow, with `CHANGELOG.md` supplying the GitHub release notes and CI creating the version tag only after the merged release commit verifies.

### Fixed

- Removed deprecated release shims so there is exactly one supported release entrypoint.


## [0.1.8] - 2026-04-01

### Fixed

- Keyed manual release rerun concurrency by tag so rerunning one release tag cannot cancel a different release recovery run.

## [0.1.7] - 2026-04-01

### Fixed

- Treated `Version already exists` as success when a skill publish reruns after retrying without an alias, preventing false-negative publish failures on release reruns.

## [0.1.6] - 2026-04-01

### Changed

- Simplified the GitHub release workflow to rely on `actions/setup-go`'s built-in caching instead of a separate cache step, reducing failure modes during tag reruns.

## [0.1.5] - 2026-04-01

### Fixed

- Serialized macOS keychain reads and writes behind an inter-process lock to prevent prompt storms when multiple `sabx` processes access the same API key concurrently.
- Added stable release metadata verification so skill/plugin versions must match the release tag before publishing binaries or skills.

### Changed

- Ad-hoc signed local macOS builds and Homebrew-installed binaries with the stable identifier `io.github.avivsinai.sabx` so Keychain approvals survive upgrades.

## [0.1.2] - 2026-02-21

### Features

- Add plugin manifest and agent-scoped skills
- Add sabx skill for Claude Code and Codex (#2)

### Miscellaneous

- Migrate golangci-lint from v1 to v2 (#12)
- Bump Go module dependencies: keyring, cobra, viper, testcontainers (#6)
- Bump GitHub Actions: checkout v6, cache v5, upload-artifact v6, setup-node v6 (#4, #5, #7, #8)
- Add dependabot for Go modules and GitHub Actions (#3)
- Add skild.sh and skills.sh installation methods
- Align skill config with amq-cli pattern
- Add check-skills to CI workflow
- Prevent release race condition with concurrency control
- Remove scheduled gitleaks scan, keep push/PR triggers

## [0.1.1] - 2026-01-18

### Bug Fixes

- Update goreleaser config for v2 schema compatibility
- Improve extensions and redact API key

### Miscellaneous

- Add gitleaks secret scanning and pre-commit hooks
- Align tooling with module path
- Remove prerelease flag from release badge

## [0.1.0] - 2025-11-03

### Features

- Initial release
- Full SABnzbd API parity (queue, history, config, RSS, admin)
- Keyring-backed authentication with profile support
- Interactive TUI dashboard (`sabx top`)
- Extension system for custom commands
- JSON/YAML/table output modes with `--jq` support
- Smoke tests with Testcontainers
- Homebrew, Scoop, and binary distribution

### Bug Fixes

- Correct module path to match repository URL
- Respect SABX_ALLOW_INSECURE_STORE env var in all commands
- Skip keyring deletion for config-stored API keys
- Allow commands without config when flags provided
