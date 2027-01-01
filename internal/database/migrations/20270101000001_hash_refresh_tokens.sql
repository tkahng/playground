-- migrate:up
-- Refresh tokens are now saved as SHA-256 hashes. This converts the saved ones, so that everyone
-- who is signed in stays signed in.
UPDATE auth.tokens
SET token = encode(sha256(convert_to(token, 'UTF8')), 'hex')
WHERE type = 'refresh_token';

-- migrate:down
-- A hash can't be turned back into a token, and the earlier version can't use it. People have to
-- sign in again.
DELETE FROM auth.tokens WHERE type = 'refresh_token';
