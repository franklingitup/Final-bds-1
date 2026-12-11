// Command mint-token prints a JWT access token matching the shape the auth
// service issues (issuer "bdsplatform-auth", HS256), for local HTTP smoke
// testing of other services without needing a running auth service.
//
// Usage: JWT_SIGNING_KEY=... go run ./tools/mint-token <userID> <email>
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type accessClaims struct {
	Email string `json:"email"`
	jwt.RegisteredClaims
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: mint-token <userID> <email>")
		os.Exit(1)
	}
	key := os.Getenv("JWT_SIGNING_KEY")
	if key == "" {
		fmt.Fprintln(os.Stderr, "JWT_SIGNING_KEY is required")
		os.Exit(1)
	}
	claims := accessClaims{
		Email: os.Args[2],
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   os.Args[1],
			Issuer:    "bdsplatform-auth",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(key))
	if err != nil {
		fmt.Fprintln(os.Stderr, "sign:", err)
		os.Exit(1)
	}
	fmt.Println(signed)
}
