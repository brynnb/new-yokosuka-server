# Script authoring and runtime

The server contains a versioned community script repository and a live
server-authoritative Yarn event runtime. Narrative design, canon, client editor
layout, and scene presentation are outside this repository; this document
covers storage, compilation, review, publication, preview, and execution.

## Optional compiler boundary

`tools/yarn-compiler` is a .NET 9 process using the pinned official
`YarnSpinner.Compiler` package. The Go server communicates with it over bounded
JSON messages and receives diagnostics, compiled program bytes, string data,
and node metadata.

Set `YARN_COMPILER_PATH` to the published executable to enable:

- compilation during draft saves and publication workflows;
- script previews and test fixtures; and
- server-authoritative scripted events over WebSocket.

Without that variable, account, world, NPC, chat, economy, and other server
features remain available. Script repository reads remain available, but
compiler-dependent authoring and runtime operations fail explicitly rather than
using a fallback parser.

## Repository model

The PostgreSQL schema stores scripts, immutable numbered versions, compiled
artifacts, triggers, dependencies, identifier usage, collaborators, review
threads and comments, moderation events, test fixtures, and native-source
provenance.

New scripts use `contentFormat: "yarn"`. A typical lifecycle is:

1. a registered account creates a script and initial draft;
2. an authorized owner or collaborator saves source and trigger changes;
3. a new immutable version is created from a draft;
4. the version is submitted and reviewed;
5. an authorized publisher publishes it; and
6. rollback selects an earlier eligible version by creating the appropriate
   audited repository transition.

Authorization and valid status transitions are enforced in `internal/store`,
not solely in an editor. Guest accounts cannot author scripts. Published
versions cannot be edited in place. Archival is soft and audited.

The complete HTTP dispatch lives under `/api/scripts`; route parsers and tests
in `internal/httpapi` are the authoritative endpoint reference. `GET
/api/script-schema` returns the current command registry plus identifiers found
in published scripts.

## HTTP API and authorization

Script repository endpoints return JSON. Public readers may list and inspect
published or recovered-reference content. Every mutation requires an
authenticated registered account; guest accounts are read-only. Authorization
is checked again in `internal/store`, so editor controls are not a security
boundary.

| Route family | Purpose and access |
| --- | --- |
| `GET/POST /api/scripts` | Read visible scripts, or create a community Yarn script. Its creator becomes the owner. |
| `GET/PATCH/DELETE /api/scripts/{id}` and `POST .../{id}/restore` | Read a visible script; owner/editor or moderator/admin may edit metadata; only the owner or moderator/admin may archive or restore a community script. |
| `POST .../{id}/versions`, `PUT .../versions/{version}` | Branch an eligible visible version and save a draft. Owners and editors may edit; reviewers may not. Branching public/reference content makes a registered contributor an editor. Draft saves require the current `revision`. |
| `POST .../versions/{version}/{test,submit,publish,rollback}` | Preview an accessible version; owner/editor may submit a valid draft; moderator/admin may publish or roll back. Rollback creates a newly compiled version instead of changing history. |
| `GET/POST .../{id}/collaborators`, `DELETE .../collaborators/{account}` | The collaborator list is private to collaborators. Only a community script owner may add, change, or remove `editor` and `reviewer` roles. |
| `.../review-threads` and `.../moderation-events` | Review threads follow version visibility; writing requires a registered account with access. The moderation log is limited to collaborators and moderator/admin accounts. |
| `.../{id}/fixtures` and `.../versions/{version}/test` | Visible fixtures may be read with their script. Registered users may create fixtures for accessible compiled versions; the creator, owner/editor, or moderator/admin may update or archive them. |
| `GET /api/script-schema` | Public, read-only command and published-identifier registry. |

Draft and fixture updates use optimistic revisions and return `409 Conflict`
when a client saves stale state. Unpublished versions stay private to authorized
collaborators and moderators. Publication records, review comments, moderation
events, provenance, and runtime traces are immutable or append-only; deletion
uses audited soft archival.

## Commands and triggers

The reviewed `jomo-first-allowance` import is an authored `enter / JOMO`
prototype. Its server predicates require Story mode, completed opening, an
uncompleted milestone and membership in the explicitly authored hallway volume.
The original room controller is not executed. A registered noninteractive scene
acknowledgment permits the script's reviewed one-time reward; QTE/combat success
cannot be inferred from that presentation acknowledgment.

`play_mode()` and `opening_completed()` read the character state pinned at
event start. `game_day()` returns the authoritative UTC day ordinal since 1970;
`record_game_day "progress-key"` stores it through the existing transactional
progress effect. The ordinal remains exact through Yarn's float32 numbers,
unlike a YYYYMMDD integer. Script-event ownership pauses a personal Story clock
and resumes it without charging the time spent in the scene. Free roam's public
clock is unchanged.

Authored browser-space volumes live in `internal/scriptevent/story_regions.json`.
They are distinct from recovered native facing/position records. Both feed
`actor_in_bounds` from server-accepted presence; coordinates in a trigger request
are not trusted. Private character profiles include named `storyFlags` for
notebook/replay UI, but the server still rechecks eligibility and deduplicates
settlement. No new SQL tables are required for this prototype.

`internal/scriptcontent/commands.v1.json` is the embedded command registry.
Compilation receives the same registry used by the server so function names,
parameter types, dependency rules, and identifier kinds are checked against one
definition.

Triggers can select an event by kind and optional actor, object, activity, or
area constraints. Publication rejects ambiguous triggers at the same priority.
At runtime the engine resolves a published trigger for the requesting character
and current world context.

## Live execution

When the compiler bridge is enabled, WebSocket clients use
`script_event_start` and `script_event_advance`. The server responds with
`script_event_yield` or `script_event_rejected`. A durable effect transaction
also emits a private `script_event_committed` notification.

Each character may have at most one active script event. The server owns the
run lease, selected script/version, current node, variables, choices, effects,
trace, and per-character story state. Supported advance actions are
`continue`, `select`, and `cancel`; option selection includes an option ID.
Each running server also owns a PostgreSQL session advisory lock, shared by its
events. On a new attempt the character row is locked before checking whether
the prior event's owner lock still exists. An abandoned owner-tagged run is
expired without committing its staged effects; a live owner is never displaced.
The ordinary five-minute lease remains the boundary for legacy, untagged runs.
The same recovery check precedes dialogue saves, mode changes, opening
settlement and move-scroll use, so those operations do not wait on an orphan.
Renewal and settlement require the original owner and fail closed if its lock
is lost; the server process must be restarted to acquire a fresh owner session
if its dedicated connection itself fails. This requires a direct PostgreSQL connection or session pooling; a
transaction-pooling proxy cannot preserve session advisory locks. Migration 016
adds the nullable owner key and must be applied before this server version runs.
Personal cinematic QTEs and move lessons accept `challenge_ready`,
`challenge_poll`, and `challenge_result`, carrying the current attempt token.
The result includes `challengeOutcome: "success" | "failure"`. The browser owns
prompt timing, button order, simultaneous inputs and move-completion detection;
it sends no per-button traffic. Old `challenge_input` requests are rejected.
Ready/poll replies contain ID/label/token/kind/readiness, not a deadline or next
button. The server verifies ownership, current attempt, readiness and allowed
outcome, then supplies `challenge_result` to Yarn. Stale tokens cannot finish a
new attempt, and Continue/film skip cannot win. Results are intentionally trusted.
Current QTE windows are authored two-second adaptations, not native timings.
The `kind: "training"` lessons use the client's regular combat controls and
actual moves, with nonlethal instructors and no time limit. Other challenge kinds
(navigation, driving and forklift work/races) retain their existing protocols.

Personal Story combat is client-simulated and intentionally trusts the player's
reported outcome. The browser uses the same complete combat engine as Practice:
movement, targeting, move combinations, hits, health, AI and reinforcements.
None of those mechanics run on this server.

`start_combat` selects an authorized encounter from
`internal/scriptevent/combats.json` and issues a random attempt token. The wire
actions are `combat_ready`, `combat_poll` (a five-second client keepalive), and
`combat_result` with `combat: {"outcome":"success"}`. Allowed outcomes are
`success`, `defeated`, `failure`, or `practiced`, constrained per encounter.
The yield contains only ID, label, token and readiness.
Preparation is capped at two minutes; the browser owns gameplay duration too,
so a delayed network packet cannot turn a completed fight into a timeout.
No movement/attack stream
or server-side pose snapshots remain. Old `combat_input` requests are rejected.

The server still checks account/character/run ownership, the current attempt,
readiness, allowed outcome and the durable run lease. Ordinary Continue or film
skip cannot win. A modified client can submit an allowed outcome early: this is
an accepted personal-Story trust policy, not an anti-cheat boundary. Friendly
practice remains nonlethal on the client and reports `practiced`, not victory.
Results stay provisional until the enclosing Yarn event settles its effects
atomically. Disconnect/cancel loses the unfinished attempt, not saved progress;
stale/duplicate results cannot reward another attempt or replay settlement.
Fight-local HP does not overwrite persistent character HP.

`tools/scripting/build_story_combat.mjs` in the client repository generates
client formations and the small server result contract; contract checks compare
that projection, not duplicated mechanics. No schema migration is required.
Ship these client/server protocol changes together. This trust policy is not
intended for PvP: authentication, player identity, shared persistence and future
cross-player hit/outcome validation belong on the server; no speculative PvP
system or shared-enemy AI is implemented here.

Client presentation begins only after a server yield. The client may render a
line, choices, movement, or other declared events, but it does not decide
durable effects or story progression.

### Original native story banks

Scripts can address the existing dialogue snapshot directly:

```yarn
<<if native_value("2:832") == 0>>
    // Presentation and reviewed effects belong here.
    <<set_native_value "2:832" 1>>
<<endif>>
<<complete>>
```

This is a syntax example, not the complete eligibility rule for Ine-san's
allowance. Addresses use canonical decimal `bank:index`: bank 2 has 1,024 bits,
bank 3 has 64 bits, and bank 4 has 32 bytes. Bit values must be 0 or 1; bytes
must be integers from 0 through 255. Invalid addresses/values fail compilation
and are checked again during execution/settlement. These are the original
stored bank values, not aliases for named flags.

The same commands accept `01c7:0` through `01c7:31` for the original saved
scene-parameter bytes, for example `native_value("01c7:2")`. These are a
separate buffer, not bank 4 or the persistent script bit bank. Source:
`1ST_READ.BIN` capture/import helpers `0xc14a910` / `0xc14aa86`, original
save offset `0x1b0`, documented in the client's operation-01c7 evidence.
Reads see staged parameter writes; their transaction, revision, lease, and
receipt rules are identical to native bank writes.

Native snapshot schema **v5** adds the 32-byte base64
`gameState.sceneParameters` field. Only stored pre-v5 snapshots are upgraded,
initializing this formerly unsupported buffer to the verified cold-image
zeros and preserving all existing progress. Missing/malformed v5 fields are
rejected. Client and server must be released together; an old client's v1 save
is rejected rather than overwriting new parameters. No SQL migration is needed
for this JSON snapshot extension. Story/Free-roam contexts remain isolated.
Native load-status flags and the 48-byte actor/clock restoration record are not
part of this new field; those require separate session/capture integration.

Migration `007_script_native_state.sql` adds a nullable pinned native revision
to event runs. Compiler-indexed `native-value` dependencies opt a published
script into snapshot ownership. Event start loads that character's active-mode
snapshot, including the proper fresh-Story or Free-roam baseline. Reads see
staged writes; `complete` or a pre-presentation `pass_trigger` commits all native
writes, other durable effects, and the effect log in one transaction. One
settlement increments the native revision once, regardless of the number of
bank writes. Read-only runs do not create or rewrite a native save.

While such a lease is active, `PUT /api/characters/{id}/dialogue` returns 409
instead of overwriting the snapshot. Settlement also checks the pinned revision.
Cancellation, failure and lease expiry release ownership without committing
staged effects. Duplicate completion cannot grant a second reward, and a stale
browser save cannot overwrite the advanced revision. Scripts without native
dependencies keep their existing dialogue-save behavior.

`script_event_committed` contains `runId`, `characterId`, `modeRevision`, and
the complete settled `state`; its optional `state.nativeDialogue` is the saved
native snapshot and revision. The engine emits it only after a successful
effect transaction, including `pass_trigger`, before attempting the next
candidate. Consequently, a later candidate's failure cannot hide an already
committed gate effect. Terminal yields also retain their state receipt.

The hub updates the affected viewer's personal NPC schedule from newer native
bank-2 revisions and sends the notification only to the matching account,
character and play-mode revision. Public NPCs and other viewers are unchanged.
Failed delivery does not undo a commit: the next connection loads durable state.
Read-only runs, cancellation, failed transactions and previews emit no settlement.

The companion client flushes preceding native saves before event start, keeps
presentation mutations unsaved, and applies the newest committed native receipt
after presentation cleanup. Session and revision fences reject stale saves and
receipts. A receipt is not an instruction to replay the event.

Preview fixtures may supply `nativeDialogue` explicitly;
missing native state fails a query instead of inventing a zero-filled fixture.

Integration limits: this server boundary does not convert existing named
`native.*` flags or generate native story routes. The client integration currently
hydrates native state; settlement-driven reward/inventory UI refresh is still
pending. The opening-to-allowance gameplay path is not verified by these tests.
Outside an owned event lease, legacy native-dialogue saves still accept bounded,
revision-checked client snapshots; full server validation of their progression
is unfinished. Do not treat this bridge alone as anti-cheat authority for the
entire native storyline.

## Built-in scripts

`internal/officialscript` contains reviewed built-in script sources and import
metadata. With PostgreSQL and the compiler configured, import them through:

```sh
go run ./cmd/script-import -builtin all
```

Pass one built-in name instead of `all` to import a single reviewed script. The
same command also accepts JSON batches in `recovered-reference` and
`official-yarn` formats. Built-in source provenance is retained in the
script-version schema; generated or recovered content should not be presented
as independently authored source.

## Preview and testing

Preview runs use explicit fixtures and are bounded to 512 emitted events. They
execute through the same compiler/runtime bridge but do not replace live
authorization and persistence tests.

Ordinary unit tests run with:

```sh
go test ./...
```

Compiler-backed tests additionally require:

```sh
export NEW_YOKOSUKA_YARN_COMPILER="$PWD/.build/yarn-compiler/NewYokosuka.YarnCompiler"
go test ./...
```

PostgreSQL script integration tests also require
`NEW_YOKOSUKA_TEST_DATABASE_URL`. CI publishes the compiler before running the
compiler-backed suite.
