# Yearning embedded gh-ost

Source: `github.com/github/gh-ost@v1.1.11` (GitHub, MIT license in LICENSE).
Module checksum: `h1:EZU/KkgU6PyL7lmk5nqdSREhunmgEnGSQ3cUwAvGXHk=`.
Only production Go files from `go/{base,binlog,logic,metrics,mysql,sql}` are included; CLI, upstream tests, containers and scripts are omitted.
The engine module's `go.mod` pins this version and replaces it with this local module.

Embedding patches:

- Per-migrator status writer defaults to discard; no global stdout redirection.
- No control server when both socket path and TCP port are unset.
- Track migration goroutines in `MigrationContext.Go/Wait`; recover worker panics into cancellation. Await workers before releasing replication IDs/TLS registrations.
- Cancellation-aware panic listener, row-copy/event consumers, binlog reads/sends, startup and cutover waits.
- Cancel before teardown, close binlog readers, tolerate partially initialized DB pools, remove credential-bearing cached DSNs after completion.
- In-memory TLS configuration, cloned settings and isolated registry namespace shared by the migration's connection duplicates; deregister on shutdown.
- Escape database names when constructing driver DSNs.
- Return cleanup errors rather than silently reporting success.
- Optional pre-cutover callback and a receipt table rename in the same atomic RENAME TABLE, enabling durable cutover proof after an acknowledgement is lost.
- Serialize binlog reader publication and teardown; a reconnect that finishes after cancellation closes its reader instead of publishing it.
- Silence the binlog syncer's per-instance logger.

`go/compat/sqlutils` copies production files from `github.com/openark/golib@v0.0.0-20210531070646-355f37940af8/sqlutils`; its Apache-2.0 license and source notices are retained. `go/compat/log` implements only the legacy logging API consumed here, with no output, syslog or process exit. This avoids upstream golib's Unix-only syslog dependency on Windows and prevents library SQL errors from leaking into Yearning logs. Yearning supplies a per-migration logger that turns fatal errors into cancellation.

The adapter in `engine/internal/osc` owns defaults, supported options, credentials, strict TLS, numeric progress and cancellation. It never invokes CLI main, global flag parsing, hooks, or an external gh-ost process. The manager confirms success from its atomic cutover receipt, target/old schema hashes and artifact inventory; the library flag alone is insufficient. Existing statement restrictions remain in force.

When updating, compare the pinned upstream module and reapply these patches. Runtime and upgrade constraints are described in [the engine integration guide](../../../../docs/engine-refactor/engine-ownership-implementation.md). Open validation and recovery work is tracked in [the pending validation list](../../../../docs/PENDING_VALIDATION.md).
