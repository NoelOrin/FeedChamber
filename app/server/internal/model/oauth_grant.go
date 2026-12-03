package model

import "time"

// OAuthGrant records a resource owner's consent to a third-party OAuth client.
// When a (user, client) pair has an active grant, the authorization endpoint
// skips the consent screen and issues a code directly. Revoking the grant makes
// the next authorize request re-prompt for consent.
type OAuthGrant struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    string    `gorm:"uniqueIndex:idx_oauth_grant_user_client;index;not null" json:"user_id"`
	ClientID  string    `gorm:"uniqueIndex:idx_oauth_grant_user_client;not null" json:"client_id"`
	Scope     string    `json:"scope"`
	CreatedAt time.Time `json:"created_at"`
}

func (OAuthGrant) TableName() string { return "oauth_grants" }
