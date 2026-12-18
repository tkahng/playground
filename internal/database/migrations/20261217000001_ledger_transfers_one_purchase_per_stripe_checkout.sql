-- migrate:up
-- Enforce that a Stripe checkout session can grant points at most once.
-- FulfillPointsPurchase checks for an existing transfer before writing, but two
-- concurrent webhook deliveries can both pass that check. This index stops the
-- second write.
CREATE UNIQUE INDEX idx_ledger_transfers_one_purchase_per_stripe_checkout
    ON ledger.transfers (reference_type, reference_id)
    WHERE reference_type = 'stripe_checkout' AND transfer_code = 'purchase';

-- migrate:down
DROP INDEX IF EXISTS ledger.idx_ledger_transfers_one_purchase_per_stripe_checkout;
