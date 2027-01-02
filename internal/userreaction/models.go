package userreaction

import (
	"time"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/models"
)

type ReactionByCountry struct {
	Country        string `json:"country"`
	TotalReactions int64  `json:"total_reactions"`
}

type UserReactionStats struct {
	TotalReactions   int64               `json:"total_reactions"`
	TopFiveCountries []ReactionByCountry `json:"top_five_countries"`
	LastCreated      *UserReaction       `json:"last_created" required:"false"`
}

// UserReaction is what everyone can see of a hello. The stats and the live stream are public,
// so add a field only if the page shows it.
type UserReaction struct {
	ID        uuid.UUID `json:"id"`
	Country   string    `json:"country"` // empty if unknown
	CreatedAt time.Time `json:"created_at"`
}

func FromModelUserReaction(ur *models.UserReaction) *UserReaction {
	if ur == nil || ur.Country == nil {
		return nil
	}
	return &UserReaction{
		ID:        ur.ID,
		Country:   *ur.Country,
		CreatedAt: ur.CreatedAt,
	}
}
