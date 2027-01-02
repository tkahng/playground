-- migrate:up
-- Which Stripe customer got the free trial of a person who creates teams. Everyone gets one trial,
-- however many teams they create. The customer has no foreign key, because Stripe keeps it and its
-- plans after the team is deleted here.
CREATE TABLE billing.plan_trials (
    user_id            uuid        PRIMARY KEY REFERENCES auth.users (id) ON DELETE CASCADE ON UPDATE CASCADE,
    stripe_customer_id text        NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- People whose team already had a plan have used their trial. The first member of a team created it.
INSERT INTO billing.plan_trials (user_id, stripe_customer_id)
SELECT DISTINCT ON (creator.user_id) creator.user_id, customer.id
FROM billing.stripe_subscriptions subscription
JOIN billing.stripe_customers customer ON customer.id = subscription.stripe_customer_id
JOIN (
    SELECT DISTINCT ON (team_id) team_id, user_id
    FROM org.team_members
    ORDER BY team_id, created_at, id
) creator ON creator.team_id = customer.team_id
WHERE creator.user_id IS NOT NULL
ORDER BY creator.user_id, subscription.created;

-- migrate:down
DROP TABLE IF EXISTS billing.plan_trials;
