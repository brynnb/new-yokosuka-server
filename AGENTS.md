# Client / Server Contract Guard

- `internal/contract.Build()` automatically publishes shared embedded JSON catalog hashes, reflected `protocol.CharacterProfile`/`Welcome` wire fields, and Go VCS build info in `/healthz` and WebSocket `welcome`.
- Reserve `protocol.Version` bumps for breaking wire protocol changes; additive wire fields and server-internal changes require no manual version bump.
- When adding a new shared JSON catalog embedded in the server, register it in `internal/contract/contract.go` alongside the client's `scripts/server-contract-fingerprint.mjs` and `scripts/check-server-contract.mjs`.
- Rebuild and restart `.build/new-yokosuka-server` after server code changes or branch switches so its embedded VCS revision matches the checkout and clears the client's local dev contract check.
