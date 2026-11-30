-- Conversations (internal/record): created_by is the person who opened the conversation. The opening event has
-- always said so (detail.opened_by) but the row was written from a key nobody set, so it stayed empty; webhooks and
-- observer actions read it to find whose connections to use. The event says "person:<email>"; the row keeps the email.
UPDATE conversations c
SET created_by = substring(e.doc -> 'detail' ->> 'opened_by' FROM 8)
FROM events e
WHERE c.created_by = ''
  AND e.stream = 'request:' || c.request_id
  AND e.seq = 1
  AND e.doc -> 'detail' ->> 'opened_by' LIKE 'person:%@%';
