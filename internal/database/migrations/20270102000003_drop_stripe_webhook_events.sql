-- migrate:up
-- Nothing ever wrote to this table.
DROP TABLE IF EXISTS billing.stripe_webhook_events;

-- migrate:down
CREATE TABLE billing.stripe_webhook_events (
    id                  text        PRIMARY KEY,
    type                text        NOT NULL,
    object_type         text        NOT NULL,
    object_stripe_id    text        NOT NULL,
    event_creation_date timestamptz NOT NULL,
    request_id          text,
    created_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at          timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER handle_stripe_webhook_events_updated_at BEFORE UPDATE ON billing.stripe_webhook_events
FOR EACH ROW EXECUTE PROCEDURE utility.set_current_timestamp_updated_at();
