-- When a thread was last written to: its last entry's at, created_at while it
-- has none. Kept on the thread rather than read off its entries, so a listing
-- by idleness (GET /threads?idle_before=) is one indexed range, not a lookup
-- into every thread's journal. The append's transaction sets it with now(),
-- the same instant the entry's at defaults to.
ALTER TABLE threads ADD COLUMN last_at TIMESTAMPTZ;
UPDATE threads t SET last_at = COALESCE(
  (SELECT max(e.at) FROM entries e WHERE e.thread = t.id), t.created_at);
ALTER TABLE threads
  ALTER COLUMN last_at SET NOT NULL,
  ALTER COLUMN last_at SET DEFAULT now();
CREATE INDEX threads_last_at ON threads (last_at);
-- The listing's order and its keyset: newest first, id breaking ties.
CREATE INDEX threads_listing ON threads (created_at DESC, id);
