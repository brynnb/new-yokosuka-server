# Cutscene review feedback

The production review page can post timestamped notes to
`POST /api/cutscene-review/feedback` on the same origin. No account or character
session is required. A successful database write returns HTTP 201 with the
feedback receipt ID and a per-comment deletion token. The review browser stores
both with its local copy. `DELETE /api/cutscene-review/feedback` accepts that
receipt and token as JSON (`id` and `deleteToken`), and returns 204 when the
record has been marked deleted. Retrying preserves the first deletion time.
Older comments submitted before deletion tokens were issued can only be removed
from the browser by the reviewer.

Each new submission stores a random reviewer UUID from browser storage and the
IP address resolved by the server's [trusted proxy setup](deployment.md#cloudflare-visitor-addresses).
The endpoint accepts no client-reported IP. The UUID can change or be omitted by
older or modified clients, and an IP can be shared. Neither grants access to
comments or identifies an account. There is no backfill for older records.

## Private moderation

Use the [moderation script](../tools/cutscene-review-moderation.sql) with your
normal authorized PostgreSQL connection (add your usual connection arguments
to `psql`):

```sh
# Recent active comments, including reviewer IDs and IPs
psql -X -f tools/cutscene-review-moderation.sql

# Preview a browser's comments, or investigate an exact IP
psql -X -v reviewer=12345678-1234-4abc-8def-123456789abc -f tools/cutscene-review-moderation.sql
psql -X -v ip=192.0.2.10 -f tools/cutscene-review-moderation.sql

# After reviewing, hide all current active comments for exactly that reviewer
psql -X -v hide_reviewer=12345678-1234-4abc-8def-123456789abc -f tools/cutscene-review-moderation.sql
```

The hide command reports how many rows it marked with `hidden_at`. The
comments remain in the database, do not appear in the normal listing, and are
distinct from a reviewer's own `deleted_at`. This is a cleanup action, not a
ban on future submissions. For an audit use `hidden_at IS NOT NULL` or
`deleted_at IS NOT NULL` as appropriate. IPs and comments are private: restrict
database access and keep query output and exports private. There is no public
listing or moderation endpoint, and hiding does not erase copies in browsers.

Migrations `021` through `023` are applied on server startup.
Ship the backend with the review page and use the existing same-origin
`/api/*` proxy. Keep the normal validated-address configuration intact.
