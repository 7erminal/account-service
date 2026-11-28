# PROPOSAL ONLY — creation trace metadata (not a migration)

Do not apply without separate approval. No ORM fields, writes, backfills, indexes,
key changes or idempotency changes are part of this work. These columns would
represent only the request that created each row. Null means unknown. IDs are
untrusted observability metadata and must never authorize or identify business
records.

```sql
-- Apply only after the checks and a separate approval, one table at a time.
ALTER TABLE customer_account_history
  ADD COLUMN observability_request_id VARCHAR(64) NULL,
  ADD COLUMN trace_id VARCHAR(64) NULL,
  ADD COLUMN session_id VARCHAR(64) NULL;

ALTER TABLE customer_account_anomalies
  ADD COLUMN observability_request_id VARCHAR(64) NULL,
  ADD COLUMN trace_id VARCHAR(64) NULL,
  ADD COLUMN session_id VARCHAR(64) NULL;
```

Recommendation: skip `customer_accounts` in this change: balances are mutable;
a single creation trace cannot represent later credits or debits. If needed later,
add creation-only fields separately and never overwrite them on updates. Confirm
ownership of the shared schema and deployment order with other services first.

## Preflight (not run: no database access)

Collect exact counts where operationally safe; `TABLE_ROWS` is often approximate
for InnoDB. Record actual results, permissions and maintenance window before
approval. Table sizes and version/engine are **unknown**, not estimates.

```sql
SELECT VERSION() AS server_version, @@version_comment AS server_flavor;
SELECT TABLE_NAME, ENGINE, TABLE_ROWS, DATA_LENGTH, INDEX_LENGTH,
       DATA_FREE, ROW_FORMAT
FROM information_schema.TABLES
WHERE TABLE_SCHEMA = DATABASE()
  AND TABLE_NAME IN ('customer_account_history', 'customer_account_anomalies');
-- If safe for the production workload:
SELECT COUNT(*) FROM customer_account_history;
SELECT COUNT(*) FROM customer_account_anomalies;
SHOW CREATE TABLE customer_account_history;
SHOW CREATE TABLE customer_account_anomalies;
```

Check server/version-specific online-DDL support, available disk, replication lag,
long-running transactions and metadata locks. Adding nullable columns may be
instant on some versions/configurations, but may rebuild tables or wait for a
metadata lock on others; do not assume `LOCK=NONE` or instant behavior. Rehearse
on a production-sized copy and use the approved online-schema-change procedure
if necessary. Apply history first, verify, then anomalies; pause on lock wait or
replication lag and verify each schema before any future application write is
released. A rollback would drop the three columns from the second table, then
from the first, after confirming no other deployment depends on them; dropping
columns is destructive and may itself lock/rebuild the table. Back up first.
