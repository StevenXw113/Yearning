# Project context

Read `docs/DEVELOPMENT.md` for local development and `docs/DOCUMENTATION.md` before changing documentation.

The Go application lives in `src/`; `engine/` is a separate Go module. The React application lives in `front/`.

For the 4.0 refactor, use `docs/v4/PLAN.md` and the requirements in cookieY/Yearning issue #1273. Management roles do not override business permissions. Keep frozen approval and execution participants independent of later template edits.

Metadata stays on MySQL 8. Expose only the current `/api/v4` API; do not add legacy API aliases, Vue pages, or old execution schedulers.

Preserve unrelated local changes, including `graphify-out/`. Do not add or run tests unless the user requests them. Do not commit or push unless requested.
