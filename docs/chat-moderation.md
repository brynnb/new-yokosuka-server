# Public chat and names

The server rejects high-confidence explicit sexual messages before storing,
broadcasting, or forwarding them to Discord. The sender receives a private
notice. Ordinary profanity retains the existing word-masking behavior.
History and incoming Discord messages pass through the same explicit-content
rules. These are narrow phrase rules, not a general understanding of context.

Matching normalizes Unicode and common letter substitutions, recognizes
deliberate spelling obfuscation, and respects word boundaries. Innocent words
such as `load`, `sister`, and `dry` are not individually blocked. Regression
tests cover ordinary conversation, longer words, and harmless names.

Three explicit-content violations within five minutes mute public chat for ten
minutes. Strikes are stored per account in `account_chat_moderation`, surviving
reconnects and server restarts. Attempts while muted do not extend the timeout.
Existing chat rate limits also apply to rejected messages. Database errors fail
closed with a temporary-unavailability notice rather than bypassing moderation.

Offensive names are rejected at creation. A legacy offensive name receives a
safe guest display name when connecting; operators can assign a permanent benign
name without replacing the character or its progress. Silly names are allowed.

`go run ./cmd/moderation-audit` reads newline-delimited JSON records containing
`id`, `name`, and optionally `text`. Its review hints are deliberately broader
than the live rules: never automatically delete or rename all its results.
Review surrounding conversation, back up the database, and change only explicit
record IDs in a transaction. Keep audit output and backups private. Deleting a
chat row does not erase copies already seen by connected clients or Discord.

## Operator IP policies

Set `IP_POLICY_FILE` to a private JSON file outside the repository:

```json
{"denyConnect": ["192.0.2.10"], "silentChat": ["192.0.2.11"]}
```

These are exact IPs, not network ranges. IPv4-mapped IPv6 is normalized. A deny
rule takes precedence and rejects game HTTP/API requests before authentication
or WebSocket upgrade. It does not prevent fetching the static website.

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
