# Personal play modes

Migration 006 adds separate Story and Free roam contexts. Existing characters
retain their saves in Free roam. Newly created Ryo characters start in Story;
other avatars start in Free roam at the canonical Dobuita spawn.

Authenticated, character-owner-only endpoints:

- `POST /api/characters/:id/play-mode`: `{"mode":"story","revision":0}`
  (or `free_roam`). Flushes realtime position, atomically swaps contexts,
  increments mode revision and disconnects only the superseded mode connection.
  Exact retries are idempotent; stale revisions and active story leases are 409.
- `POST /api/characters/:id/opening-complete`: `{"revision":0}`.
  Atomically records presentation completion and, in Story mode, OP00's
  bank-2 flag 961, December 3 at 08:55, and JOMO entry-1 bedside arrival.
  No reward or client-selected arrival/time is accepted. Retries return the
  current save without rewinding it; mismatched mode revision or an active
  story lease is 409. Unfinished openings cannot connect to gameplay WebSockets.
- `GET /api/characters/:id/state` includes the active character and a personal
  `worldState` in Story mode. WebSocket welcome/updates supply the live clock.

Characters retain their canonical `avatar_key`. Story presence is forced to
Ryo on the server; changing mode never overwrites the chosen Free roam avatar.
Player rooms and chat remain shared by world id, not split by story state.

Active location and progression stay in existing character/dialogue/script
tables. Inactive contexts live in `character_play_contexts`; swaps hold the
character and script-state locks. Native and Yarn revisions increase across
swaps. Each position/clock write carries the connection's mode revision, so
late flushes cannot overwrite the restored context. Inventory, collection,
money, HP and experience remain shared character properties.
Delayed old-mode WebSocket handshakes are rejected. Existing old-mode tabs get
the terminal session-replaced event, so they cannot reconnect over a new save.

Personal clocks resume from saved game time and use the public clock's 15×
waking-day calculation. Offline and inactive-mode wall time is not counted.

Reviewed waiting actions are ordinary Yarn events. `advance_story_time` resolves
a target from the authoritative personal date/hour, stages an internal RFC3339
clock effect and commits it with the existing script transaction. The private
receipt advances the live clock and resets only that viewer's NPC schedule.
Revision/mode fences ignore old receipts, and monotonic location checkpointing
prevents a pre-wait flush from rewinding the stored clock. Cancel/decline grants
no jump; reconnect restores the durable time. The current targets are 19:00
today and 08:30 tomorrow. This is an authored wait-anywhere adaptation, without
bed animation, automatic allowance or a new curfew destination.
Periodic persistence also checkpoints stationary players. Personal NPC views
share compiled programs, use native bank-2 flags and personal time, and keep
their movement/revision state separate. Timed doors and script eligibility use
that view. Server-configured weather remains the shared weather policy.

Initial pre-opening time is December 3, 1986, 08:50 (the dream caption).
Completion advances it to the recovered OP00 final clock write, 08:55, and
arrives at JOMO entry 1. Native state and character changes share one transaction;
failure rolls both back. Incomplete openings replay after interruption. This
does not reconstruct the original JOMO room controller.

New Story contexts start with the original zeroed native banks, before the
opening and room scripts apply their effects. Free roam retains the existing
save-derived preset. That preset includes bank-2 bit 5 (native STEP 11), so it
is not suitable for first-entry story initialization. Missing snapshots use the
active mode's baseline; saving an inactive context and creating a new target
context use their respective baselines. Existing stored snapshots are preserved.

This does not implement every quest, notebook population or original sleep
routine. The native snapshot and Yarn story flags are still separate state
models, now isolated together by mode. Native snapshot validation remains
shape/revision validation, not server execution of every original story rule.

Tests: `go test -p 1 ./...`. To run the database tests, set
`NEW_YOKOSUKA_TEST_DATABASE_URL` to a disposable PostgreSQL database; opening the
store applies all migrations. Never use a production database for these tests.
