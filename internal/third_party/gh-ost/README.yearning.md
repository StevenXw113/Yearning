# Yearning embedded gh-ost

Source: `github.com/github/gh-ost@v1.1.11` (GitHub, MIT license in LICENSE).
Module checksum: `h1:EZU/KkgU6PyL7lmk5nqdSREhunmgEnGSQ3cUwAvGXHk=`.
Only production Go files from `go/{base,binlog,logic,metrics,mysql,sql}` are included; CLI, upstream tests, containers and scripts are omitted.
Root `go.mod` pins this version and replaces it with this local module.

Embedding patches:

- Per-migrator status writer defaults to discard; no global stdout redirection.
- No control server when both socket path and TCP port are unset.
- Track migration goroutines in `MigrationContext.Go/Wait`; recover worker panics into cancellation. Await workers before releasing replication IDs/TLS registrations.
- Cancellation-aware panic listener, row-copy/event consumers, binlog reads/sends, startup and cutover waits.
- Cancel before teardown, close binlog readers, tolerate partially initialized DB pools, remove credential-bearing cached DSNs after completion.
- In-memory TLS configuration, cloned settings and isolated registry namespace shared by the migration's connection duplicates; deregister on shutdown.
- Escape database names when constructing driver DSNs.
- Return cleanup errors rather than silently reporting success.
- Silence the binlog syncer's per-instance logger.

`go/compat/sqlutils` copies production files from `github.com/openark/golib@v0.0.0-20210531070646-355f37940af8/sqlutils`; its Apache-2.0 license and source notices are retained. `go/compat/log` implements only the legacy logging API consumed here, with no output, syslog or process exit. This avoids upstream golib's Unix-only syslog dependency on Windows and prevents library SQL errors from leaking into Yearning logs. Yearning supplies a per-migration logger that turns fatal errors into cancellation.

The adapter in `src/handler/order/audit/osc_embedded.go` owns defaults, supported options, credentials, strict TLS, numeric progress and cancellation. It never invokes CLI main, global flag parsing, hooks, or an external gh-ost process. Success requires the library's cutover-complete flag. Existing statement restrictions remain in force.

When updating, download the pinned upstream module, compare each included file and reapply/review these patches. Compilation alone does not establish MySQL migration correctness. Real embedded migration acceptance passed on 2026-12-07, including ordinary and mutual-TLS MySQL migrations, concurrent dispatch, platform cancellation and Race checks. See [the validation report](../../../docs/engine-refactor/embedded-ghost-brand-validation-2026-12-07.md) for results and environment boundaries. Earlier subprocess acceptance reports remain historical.
