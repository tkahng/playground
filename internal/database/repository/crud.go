package repository

import (
	"github.com/tkahng/playground/internal/models"
)

var (
	UserBuilder = NewSQLBuilder[models.User](
		UuidV7Generator,
	)
	RoleBuilder = NewSQLBuilder[models.Role](
		UuidV7Generator,
	)
	PermissionBuilder = NewSQLBuilder[models.Permission](
		UuidV7Generator,
	)
	UserAccountBuilder = NewSQLBuilder[models.UserAccount](
		UuidV7Generator,
	)
	UserRoleBuilder = NewSQLBuilder[models.UserRole](
		InsertID,
	)
	UserPermissionBuilder = NewSQLBuilder[models.UserPermission](
		InsertID,
	)
	RolePermissionBuilder = NewSQLBuilder[models.RolePermission](
		InsertID,
	)
	TokenBuilder = NewSQLBuilder[models.Token](
		UuidV7Generator,
	)
	TaskProjectBuilder = NewSQLBuilder[models.TaskProject](
		UuidV7Generator,
	)
	TaskBuilder = NewSQLBuilder[models.Task](
		UuidV7Generator,
	)
	WorkflowBuilder = NewSQLBuilder[models.Workflow](
		UuidV7Generator,
	)
	WorkflowStatusBuilder = NewSQLBuilder[models.WorkflowStatus](
		UuidV7Generator,
	)
	ProductPermissionBuilder = NewSQLBuilder[models.ProductPermission](
		InsertID,
	)
	ProductRoleBuilder = NewSQLBuilder[models.ProductRole](
		InsertID,
	)
	StripeProductBuilder = NewSQLBuilder[models.StripeProduct](
		InsertID,
	)
	StripePriceBuilder = NewSQLBuilder[models.StripePrice](
		InsertID,
	)
	StripeCustomerBuilder = NewSQLBuilder[models.StripeCustomer](
		InsertID,
	)
	StripeSubscriptionBuilder = NewSQLBuilder[models.StripeSubscription](
		InsertID,
	)
	MediaBuilder           = NewSQLBuilder[models.Medium](UuidV7Generator)
	MediaAttachmentBuilder = NewSQLBuilder[models.MediaAttachment](UuidV7Generator)
	AiUsageBuilder         = NewSQLBuilder[models.AiUsage](
		UuidV7Generator,
	)
	PlanFeaturesBuilder = NewSQLBuilder[models.PlanFeatures](
		UuidV7Generator,
	)
	TeamBuilder = NewSQLBuilder[models.Team](
		UuidV7Generator,
	)
	TeamMemberBuilder = NewSQLBuilder[models.TeamMember](
		UuidV7Generator,
	)
	TeamInvitationBuilder = NewSQLBuilder[models.TeamInvitation](
		UuidV7Generator,
	)
	NotificationBuilder = NewSQLBuilder[models.Notification](
		UuidV7Generator,
	)
	JobBuilder = NewSQLBuilder[models.JobRow](
		UuidV7Generator,
	)
	UserReactionBuilder = NewSQLBuilder[models.UserReaction](
		UuidV7Generator,
	)
	PlayerBuilder = NewSQLBuilder[models.Player](
		UuidV7Generator,
	)
	FriendshipBuilder = NewSQLBuilder[models.Friendship](
		UuidV7Generator,
	)
	RpsGameBuilder = NewSQLBuilder[models.RpsGame](
		UuidV7Generator,
	)
	RpsParticipantBuilder = NewSQLBuilder[models.RpsParticipant](
		UuidV7Generator,
	)
	RpsGameInviteBuilder = NewSQLBuilder[models.RpsGameInvite](
		UuidV7Generator,
	)
	RpsRematchRequestBuilder = NewSQLBuilder[models.RpsRematchRequest](
		UuidV7Generator,
	)
	PopulatedPlaceBuilder = NewSQLBuilder[models.PopulatedPlace]()

	LedgerAccountBuilder  = NewSQLBuilder[models.LedgerAccount](UuidV7Generator)
	LedgerTransferBuilder = NewSQLBuilder[models.LedgerTransfer](UuidV7Generator)

	BlogPostBuilder    = NewSQLBuilder[models.BlogPost](UuidV7Generator)
	BlogTagBuilder     = NewSQLBuilder[models.BlogTag](UuidV7Generator)
	TaskCommentBuilder = NewSQLBuilder[models.TaskComment](UuidV7Generator)
)

var (
	User               Repository[models.User]               = NewPostgresRepository(UserBuilder)
	Role               Repository[models.Role]               = NewPostgresRepository(RoleBuilder)
	Permission         Repository[models.Permission]         = NewPostgresRepository(PermissionBuilder)
	UserAccount        Repository[models.UserAccount]        = NewPostgresRepository(UserAccountBuilder)
	UserRole           Repository[models.UserRole]           = NewPostgresRepository(UserRoleBuilder)
	UserPermission     Repository[models.UserPermission]     = NewPostgresRepository(UserPermissionBuilder)
	RolePermission     Repository[models.RolePermission]     = NewPostgresRepository(RolePermissionBuilder)
	Token              Repository[models.Token]              = NewPostgresRepository(TokenBuilder)
	TaskProject        Repository[models.TaskProject]        = NewPostgresRepository(TaskProjectBuilder)
	Task               Repository[models.Task]               = NewPostgresRepository(TaskBuilder)
	Workflow           Repository[models.Workflow]           = NewPostgresRepository(WorkflowBuilder)
	WorkflowStatus     Repository[models.WorkflowStatus]     = NewPostgresRepository(WorkflowStatusBuilder)
	ProductRole        Repository[models.ProductRole]        = NewPostgresRepository(ProductRoleBuilder)
	ProductPermission  Repository[models.ProductPermission]  = NewPostgresRepository(ProductPermissionBuilder)
	StripeProduct      Repository[models.StripeProduct]      = NewPostgresRepository(StripeProductBuilder)
	StripePrice        Repository[models.StripePrice]        = NewPostgresRepository(StripePriceBuilder)
	StripeCustomer     Repository[models.StripeCustomer]     = NewPostgresRepository(StripeCustomerBuilder)
	StripeSubscription Repository[models.StripeSubscription] = NewPostgresRepository(StripeSubscriptionBuilder)
	Media              Repository[models.Medium]             = NewPostgresRepository(MediaBuilder)
	MediaAttachment    Repository[models.MediaAttachment]    = NewPostgresRepository(MediaAttachmentBuilder)
	AiUsage            Repository[models.AiUsage]            = NewPostgresRepository(AiUsageBuilder)
	PlanFeatures       Repository[models.PlanFeatures]       = NewPostgresRepository(PlanFeaturesBuilder)
	Team               Repository[models.Team]               = NewPostgresRepository(TeamBuilder)
	TeamMember         Repository[models.TeamMember]         = NewPostgresRepository(TeamMemberBuilder)
	TeamInvitation     Repository[models.TeamInvitation]     = NewPostgresRepository(TeamInvitationBuilder)
	Notification       Repository[models.Notification]       = NewPostgresRepository(NotificationBuilder)
	Job                Repository[models.JobRow]             = NewPostgresRepository(JobBuilder)
	UserReaction       Repository[models.UserReaction]       = NewPostgresRepository(UserReactionBuilder)
	Player             Repository[models.Player]             = NewPostgresRepository(PlayerBuilder)
	Friendship         Repository[models.Friendship]         = NewPostgresRepository(FriendshipBuilder)
	RpsGame            Repository[models.RpsGame]            = NewPostgresRepository(RpsGameBuilder)
	RpsParticipant     Repository[models.RpsParticipant]     = NewPostgresRepository(RpsParticipantBuilder)
	RpsGameInvite      Repository[models.RpsGameInvite]      = NewPostgresRepository(RpsGameInviteBuilder)
	RpsRematchRequest  Repository[models.RpsRematchRequest]  = NewPostgresRepository(RpsRematchRequestBuilder)
	PopulatedPlace     Repository[models.PopulatedPlace]     = NewPostgresRepository(PopulatedPlaceBuilder)

	LedgerAccount  Repository[models.LedgerAccount]  = NewPostgresRepository(LedgerAccountBuilder)
	LedgerTransfer Repository[models.LedgerTransfer] = NewPostgresRepository(LedgerTransferBuilder)

	BlogPost    Repository[models.BlogPost]    = NewPostgresRepository(BlogPostBuilder)
	BlogTag     Repository[models.BlogTag]     = NewPostgresRepository(BlogTagBuilder)
	TaskComment Repository[models.TaskComment] = NewPostgresRepository(TaskCommentBuilder)
)
