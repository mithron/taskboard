CREATE TABLE IF NOT EXISTS ticket_history (
    id         TEXT PRIMARY KEY,
    ticket_id  TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    field      TEXT DEFAULT '',
    old_value  TEXT DEFAULT '',
    new_value  TEXT DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_ticket_history_ticket_created ON ticket_history(ticket_id, created_at DESC);

INSERT INTO ticket_history (id, ticket_id, event_type, field, old_value, new_value, created_at)
SELECT
    '0000_' || id,
    id,
    'created',
    'status',
    '',
    status,
    COALESCE(strftime('%Y-%m-%dT%H:%M:%f000000Z', created_at), created_at)
FROM tickets;
