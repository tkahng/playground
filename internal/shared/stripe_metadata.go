package shared

// Metadata keys on Stripe objects. They link Stripe's billing history to our teams and users,
// also after those are deleted here. Store only IDs that never change, and no personal data.
const (
	StripeMetadataTeamID = "team_id"
	StripeMetadataUserID = "user_id"
	// StripeMetadataDeletedAt is set on the customer of a deleted team or user.
	StripeMetadataDeletedAt = "deleted_at"
)
