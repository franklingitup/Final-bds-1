package observability

import (
	"strings"

	"github.com/golang-jwt/jwt/v5"

	"github.com/bdsplatform/platform/backend/libs/config"
)

// JWTVerifier verifies JWT tokens.
type JWTVerifier struct {
	signingKey []byte
}

// NewTokenVerifier creates a new JWT verifier.
func NewTokenVerifier(cfg config.AuthConfig) *JWTVerifier {
	return &JWTVerifier{signingKey: []byte(cfg.JWTSigningKey)}
}

// Verify validates a JWT token and returns the identity.
func (v *JWTVerifier) Verify(tokenString string) (*Identity, error) {
	token, err := jwt.Parse(tokenString, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return v.signingKey, nil
	})
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return nil, jwt.ErrSignatureInvalid
	}

	sub, _ := claims["sub"].(string)
	email, _ := claims["email"].(string)
	orgID, _ := claims["org_id"].(string)
	rawScopes, _ := claims["scopes"].([]interface{})
	scopes := make([]string, 0, len(rawScopes))
	for _, scope := range rawScopes {
		if value, ok := scope.(string); ok {
			scopes = append(scopes, value)
		}
	}

	// Handle sub formats: "user:<uuid>" or just "<uuid>"
	userID := sub
	if strings.HasPrefix(sub, "user:") {
		userID = strings.TrimPrefix(sub, "user:")
	}

	return &Identity{
		UserID: userID, Email: email, OrgID: orgID, Scopes: scopes,
		ServiceAccount: orgID != "",
	}, nil
}
