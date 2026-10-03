# Public chat and names

High-confidence explicit game chat automatically places the sender's IP in
silent-chat mode before storing, broadcasting, or forwarding the message.
The triggering message itself is echoed only to its sender, with no notice.
Ordinary profanity retains the existing word-masking behavior.
History and incoming Discord messages pass through the same explicit-content
rules. These are narrow phrase rules, not a general understanding of context.

Matching normalizes Unicode and common letter substitutions, recognizes
deliberate spelling obfuscation, and respects word boundaries. Innocent words
such as `load`, `sister`, and `dry` are not individually blocked. Regression
tests cover ordinary conversation, longer words, and harmless names.

The account-level fallback for rejected explicit content uses three violations
within five minutes to mute public chat for ten
minutes. Strikes are stored per account in `account_chat_moderation`, surviving
reconnects and server restarts. Attempts while muted do not extend the timeout.
Existing chat rate limits also apply to rejected messages. Database errors fail
closed with a temporary-unavailability notice rather than bypassing moderation.

Offensive names are rejected at creation. A legacy offensive name receives a
safe guest display name when connecting; operators can assign a permanent benign
name without replacing the character or its progress. Silly names are allowed.

Short name-only terms use whole-word matching before separator removal, including
`ass`, `arse`, `shit`, `cock`, `tits`, `boobs`, `anus`, `penis`, `vagina`, `anal`,
`rectum`, and `porn`, with explicit plural variants. Case, repeated letters,
common substitutions, and spelled-out evasions are recognized. `Assumption`,
`Cassidy`, `Shitara`, `Hancock`, and `Scunthorpe` remain allowed. `Dick` remains
allowed as a legitimate given name. Existing high-confidence explicit compound
rules remain separate. Name rejection alone does not add an account/IP shadow
ban or broaden the chat trigger list.

`go run ./cmd/moderation-audit` reads newline-delimited JSON records containing
`id`, `name`, and optionally `text`. Its review hints are deliberately broader
than the live rules: never automatically delete or rename all its results.
Review surrounding conversation, back up the database, and change only explicit
record IDs in a transaction. Keep audit output and backups private. Deleting a
chat row does not erase copies already seen by connected clients or Discord.

## Operator IP policies

Set `IP_POLICY_FILE` to a private JSON file outside the repository:

```json
{"denyConnect": ["192.0.2.10"], "silentChat": ["192.0.2.11"], "silentAccounts": [123]}
```

These are exact IPs, not network ranges. IPv4-mapped IPv6 is normalized. A deny
rule takes precedence and rejects game HTTP/API requests before authentication
or WebSocket upgrade. It does not prevent fetching the static website.

`silentAccounts` contains positive account IDs. It applies the same private
chat echo and public guest identity to every character on the account, including
future characters and connections from different IPs. It does not deny login
or gameplay. Use the verified client IP separately when blocking other accounts
from that address. Proxy addresses must never be substituted for client IPs.

A silent-chat rule still allows gameplay. Valid chat is echoed only to its
sender, without moderation notices, database writes, activity-log message text,
or Discord forwarding. Oversized/malformed chat is silently discarded; normal
WebSocket transport limits still apply. Other players see a guest name stable
for that connection, including presence and the online directory. The owner
retains their real name in their welcome/profile and private chat echo. Character
records and progression are not renamed or deleted. Connection/IP logging remains.

Restart after editing the policy so existing connections receive the new mode
and public identity. Keep the file mode 0600. Never store real blocked addresses
in Git. An IP may be shared by multiple people; review before blocking it.
For a root-owned file and an unprivileged systemd service, use
`LoadCredential=ip-policy:/path/to/ip-policy.json` and
`Environment=IP_POLICY_FILE=%d/ip-policy`. This gives the server a read-only
credential copy without granting it write access to operator policy.
The server must remain behind a local trusted proxy which overwrites forwarded
headers. Direct non-loopback clients cannot choose their IP through a header.
When Cloudflare is in front of Caddy, enable the validated two-hop resolver
described in [deployment](deployment.md#cloudflare-visitor-addresses). Otherwise
IP rules and logs may identify a shared Cloudflare edge rather than a player.
Account rules are independent of this. Historical edge-only records cannot be
reliably converted back into visitor addresses.

## Automatic silent-chat policies

Game chat triggers the same silent mode for unmistakable racial/homophobic
slurs, explicit sexual phrases from the rejection filter, and whole-word terms
including `pussy`, `cum`, `anal`, `rectum`, `coochie`, `creampie`, `cumshot`,
`blowjob`, and `handjob`. Common obfuscations and inflections are covered.
The authoritative list is in `internal/contentfilter/moderation.go`.
Ambiguous words such as `cock`, `dick`, `load`, and `sister` alone do not trigger
it. Neither do innocent longer words such as `analysis`, `cucumber`, or
`pussycat`; `cum laude` is exempt. Anatomical uses of `anal` and `rectum` still
trigger the rule intentionally: this is a word policy, not contextual judgment.

All connections from that exact IP are affected immediately, including already
connected characters whose public names change to guest aliases. There is no
automatic expiry, and historical messages are not scanned. Shared households,
schools, or VPN exits can therefore affect innocent players too.

Automatic addresses persist atomically in `IP_POLICY_STATE_FILE`, defaulting to
`activity/ip-policy-state.json`. Keep this server-writable file private (0600),
outside Git, and include it in operational backups. Startup fails if the state
cannot be loaded or written. A later disk failure logs an operator error and
still enforces the block in memory; persistence across restart is not guaranteed
until storage is repaired and the state is saved successfully. Manual connection
denials always take precedence; the manual credential file is never modified.

To reverse a false positive, stop the service, remove the exact address from
the automatic JSON array and any manual silent rule, then restart. Do not edit
the automatic file while running: the next automatic block can overwrite edits.
