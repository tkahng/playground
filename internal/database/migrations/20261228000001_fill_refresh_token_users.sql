-- migrate:up
-- Refresh tokens are now found by user instead of email. This keeps the people signed in who
-- are signed in now. A token that is older than the user with its email isn't theirs.
UPDATE auth.tokens t
SET user_id = u.id
FROM auth.users u
WHERE t.type = 'refresh_token'
    AND t.user_id IS NULL
    AND t.identifier = u.email
    AND t.created_at >= u.created_at;

-- migrate:down
-- Nothing to undo: the earlier version ignores user_id.
SELECT 1;
