-- migrate:up
-- Emails are saved in lower case, so that capital letters don't make a different account. With
-- these checks, the unique constraints on the columns ignore capitals too.
UPDATE auth.users SET email = lower(email) WHERE email <> lower(email);
UPDATE gaming.players SET email = lower(email) WHERE email <> lower(email);
UPDATE org.team_invitations SET email = lower(email) WHERE email <> lower(email);

ALTER TABLE auth.users ADD CONSTRAINT users_email_lowercase CHECK (email = lower(email));
ALTER TABLE gaming.players ADD CONSTRAINT players_email_lowercase CHECK (email = lower(email));
ALTER TABLE org.team_invitations ADD CONSTRAINT team_invitations_email_lowercase CHECK (email = lower(email));

-- migrate:down
ALTER TABLE org.team_invitations DROP CONSTRAINT team_invitations_email_lowercase;
ALTER TABLE gaming.players DROP CONSTRAINT players_email_lowercase;
ALTER TABLE auth.users DROP CONSTRAINT users_email_lowercase;
