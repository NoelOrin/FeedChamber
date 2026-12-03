package model

import "encoding/json"

// OAuthClient represents a registered OAuth 2.0 client (third-party application).
type OAuthClient struct {
	ID           uint   `gorm:"primaryKey" json:"id"`
	ClientID     string `gorm:"uniqueIndex;not null" json:"client_id"`
	ClientSecret string `gorm:"not null" json:"-"`
	Name         string `gorm:"not null" json:"name"`
	RedirectURIs string `gorm:"type:text" json:"redirect_uris"` // JSON 数组
	Scopes       string `gorm:"type:text" json:"scopes"`        // 允许的 scope
	CreatedBy    string `json:"created_by"`
	CreatedAt    int64  `json:"created_at"`
}

func (OAuthClient) TableName() string { return "oauth_clients" }

// RedirectURIList parses the JSON-encoded redirect_uris column into a slice of
// allowed callback URLs. A malformed value yields an empty list, so the caller's
// allow-list check fails closed (no redirect is ever permitted).
func (c OAuthClient) RedirectURIList() []string {
	var uris []string
	if err := json.Unmarshal([]byte(c.RedirectURIs), &uris); err != nil {
		return nil
	}
	return uris
}
