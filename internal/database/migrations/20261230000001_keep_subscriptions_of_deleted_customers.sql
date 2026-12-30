-- migrate:up
-- Deleting a team or user also deletes their customer. Their subscriptions stay as billing
-- history: stripe_customer_id still names the customer in Stripe.
ALTER TABLE billing.stripe_subscriptions
    DROP CONSTRAINT stripe_subscriptions_stripe_customer_id_fkey;

-- migrate:down
-- NOT VALID skips the rows whose customer was deleted since.
ALTER TABLE billing.stripe_subscriptions
    ADD CONSTRAINT stripe_subscriptions_stripe_customer_id_fkey
    FOREIGN KEY (stripe_customer_id) REFERENCES billing.stripe_customers(id) NOT VALID;
