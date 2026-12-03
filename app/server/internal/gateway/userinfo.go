package gateway

import (
	"feedchamber/internal/model"
)

// userinfoClaims builds the userinfo claims shared by the OAuth 2.0 Provider
// (/oauth/userinfo) and the OIDC SSO IdP (/sso/userinfo). The claim set is
// narrowed by scope so a token without the email scope never leaks the email:
// "openid" is the OIDC identifier (always present as sub), "profile" adds the
// display fields, and "email" adds email + email_verified. Legacy OAuth scopes
// (read/write) that don't map to profile/email still receive the sub/name pair.
//
// Both endpoints must produce identical fields for the same user + scope, so the
// mapping lives in exactly one place.
func userinfoClaims(user *model.User, scope string) map[string]any {
	claims := map[string]any{
		"sub":                user.ID,
		"name":               displayNameOf(user),
		"preferred_username": user.Username,
	}

	// Normalize scope tokens (space/comma/tab/newline separated, per splitScopes).
	has := map[string]bool{}
	for _, s := range splitScopes(scope) {
		has[s] = true
	}

	// "profile" or the legacy "read" scope expose display fields. Without any
	// profile-bearing scope we still return name (already set above) but not email.
	if has["profile"] || has["read"] || has["email"] {
		claims["name"] = displayNameOf(user)
	}
	if has["email"] {
		claims["email"] = user.Email
		claims["email_verified"] = user.EmailVerified
	}

	return claims
}

// displayNameOf returns the user's preferred display name, falling back to the
// username when no display name is set.
func displayNameOf(user *model.User) string {
	if user.DisplayName != "" {
		return user.DisplayName
	}
	return user.Username
}
