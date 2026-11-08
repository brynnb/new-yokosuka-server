-- NULL denotes a pre-upgrade event: retain its ordinary time-based lease.
ALTER TABLE script_event_runs ADD COLUMN owner_lock_key integer;
