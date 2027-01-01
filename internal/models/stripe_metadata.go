package models

// The metadata we use on Stripe objects. This is the full list: add a key here before using it.
//
//	Object            Key            Value                      Set by
//	Product           type           "subscription" | "points"  hand, in Stripe
//	Product           index          position in lists          hand, in Stripe
//	Price             points_amount  whole number above 0       hand, in Stripe
//	Customer          customer_type  "team" | "user"            the app
//	Customer          team_id        our team ID, for a team    the app
//	Customer          user_id        our user ID, for a user    the app
//	Customer          deleted_at     UTC time, RFC 3339         the app, on deletion
//	Subscription      team_id        our team ID                the app, at checkout
//	Points checkout   purchase_type  "points"                   the app
//	and its payment   user_id        our user ID                the app
//	                  points_amount  points bought              the app
//	Portal settings   settings_hash  hash of the settings       the app
//
// The IDs link Stripe's billing history to our teams and users, also after those are deleted
// here. So never rename a key that is in use: old objects keep the old one.
//
// Some keys are also written out elsewhere: SQL in the product store reads type and index, and the
// points page in the UI reads type and points_amount.
//
// Store no personal data. A customer has its own fields for the email and name.
const (
	StripeMetadataType         = "type"
	StripeMetadataPointsAmount = "points_amount"
	StripeMetadataCustomerType = "customer_type"
	StripeMetadataTeamID       = "team_id"
	StripeMetadataUserID       = "user_id"
	StripeMetadataDeletedAt    = "deleted_at"
	StripeMetadataPurchaseType = "purchase_type"
	StripeMetadataSettingsHash = "settings_hash"
)

// StripePurchaseTypePoints is the only purchase_type so far.
const StripePurchaseTypePoints = "points"
