package deploykit

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// MaxAccessTokenNameLen is the longest name an access token can have, in
// characters.
const MaxAccessTokenNameLen = 100

// MaxAccessTokens is the most access tokens a user can have, expired ones
// included, so no user can make storage grow.
const MaxAccessTokens = 50

// AccessTokenUseInterval is how stale an access token's UsedAt may get.
const AccessTokenUseInterval = 5 * time.Minute

type AccessToken struct {
	ID     AccessTokenID `json:"id"`
	UserID UserID        `json:"userId"`

	// Attached by FindAccessTokenBySecret.
	User *User `json:"user,omitempty"`

	Name string `json:"name"`

	// Hint is the secret's last few characters, so its user can tell
	// which token a program holds.
	Hint string `json:"hint"`

	CreatedAt time.Time `json:"createdAt"`

	// UsedAt is zero if the token was never used.
	UsedAt time.Time `json:"usedAt,omitzero"`

	// ExpiresAt is zero if the token never expires.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
}

func (AccessToken) IDPrefix() string { return "tok" }

type AccessTokenID = ID[AccessToken]

func (t *AccessToken) Validate(now time.Time) error {
	var v Invalid
	v.Required("name", t.Name, "token|Enter a name.")
	v.MaxRunes("name", t.Name, MaxAccessTokenNameLen)
	if !t.ExpiresAt.IsZero() && !t.ExpiresAt.After(now) {
		v.Add("expiresAt", FieldInvalid, "Choose a date in the future.")
	}
	return v.Err()
}

func (t *AccessToken) NeedsTouch(now time.Time) bool {
	return now.Sub(t.UsedAt) >= AccessTokenUseInterval
}

// Every method that reads or deletes a user's access tokens takes the user
// as a required argument and touches only theirs: another user's token is
// ENOTFOUND, and the zero UserID matches no token.
type AccessTokenService interface {
	// CreateAccessToken sets token's ID, Hint and CreatedAt, trims its
	// name, and returns its secret, which is shown only here. Returns
	// ENOTFOUND if the user does not exist, and ECONFLICT if they already
	// have MaxAccessTokens.
	CreateAccessToken(ctx context.Context, token *AccessToken) (secret string, err error)

	// FindAccessTokenBySecret retrieves the unexpired token a secret
	// belongs to, with its user. Returns ENOTFOUND for an unknown or
	// expired secret. It never writes: TouchAccessToken records the use.
	FindAccessTokenBySecret(ctx context.Context, secret string) (*AccessToken, error)

	// FindAccessTokens retrieves a user's tokens, expired ones included,
	// newest first, and their total count.
	FindAccessTokens(ctx context.Context, userID UserID, filter AccessTokenFilter) ([]*AccessToken, int, error)

	// TouchAccessToken records that token is in use now, in storage and on
	// token. Returns ENOTFOUND if it does not exist or has expired.
	TouchAccessToken(ctx context.Context, token *AccessToken) error

	DeleteAccessToken(ctx context.Context, userID UserID, id AccessTokenID) error
}

type AccessTokenFilter struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

const accessTokenPrefix = "dkp_"

// AccessTokenSecretLen is the length of every secret, so a transport can
// refuse another before hashing it.
const AccessTokenSecretLen = len(accessTokenPrefix) + 26 // rand.Text's length

// accessTokenHintLen shows 20 of a secret's 128 random bits: too few to
// help a guess.
const accessTokenHintLen = 4

func IsAccessTokenSecret(s string) bool {
	return len(s) == AccessTokenSecretLen && strings.HasPrefix(s, accessTokenPrefix)
}

func NewAccessTokenSecret() (secret, hint string) {
	secret = accessTokenPrefix + rand.Text()
	return secret, secret[len(secret)-accessTokenHintLen:]
}

// HashToken returns the hash of a session token or an access token's
// secret, which is what is stored. Both hold 128 random bits, so a fast
// hash is enough: there is nothing to guess, unlike a password.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
