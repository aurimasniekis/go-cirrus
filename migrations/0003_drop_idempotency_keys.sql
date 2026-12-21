-- The idempotency_keys table came with the project's base and was never
-- used: no request of the API is replayed from it.
DROP INDEX IF EXISTS idempotency_keys_created;
DROP TABLE IF EXISTS idempotency_keys;
