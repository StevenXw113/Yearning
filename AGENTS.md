# Local development deployment

- After code changes pass validation, deploy directly to this project's local development instance. Never deploy to a remote environment or run test writes against configured business databases.
- On this Windows workspace run `pnpm run build` in `front`, then `./scripts/deploy-local-dev.ps1` from the repository root. It refreshes the embedded frontend, builds with the loopback overlay, backs up `yearning_dev`, and replaces only the managed host. The Vite server reads the working tree. If the engine service code changed, also rebuild and restart the managed loopback engine using its local settings.
- Verify `http://127.0.0.1:8000/readyz`, `http://127.0.0.1:13307/healthz`, and `http://127.0.0.1:5173/front/`. Do not stop unrelated services, MySQL or tunnels. If the local configuration or process ownership cannot be verified, stop and report the blocker. Keep credentials and backups out of Git and chat.
