package deploykit

import (
	"context"
	"time"
)

// MaxUserNameLen is the longest name a user can have, in characters.
const MaxUserNameLen = 100

// MaxUserEmailLen is the longest email address a user can have, in bytes:
// the most an SMTP path allows.
const MaxUserEmailLen = 254

// Credentials live apart from
// it, so a User can be logged or encoded without leaking one.
type User struct {
	ID    UserID `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`

	// AvatarKey is the key of the user's avatar in the public file store,
	// and AvatarURL where a browser fetches it. Both are empty for a user
	// without one.
	AvatarKey string `json:"-"`
	AvatarURL string `json:"avatarUrl"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (User) IDPrefix() string { return "user" }

type UserID = ID[User]

func (u *User) Validate() error {
	var v Invalid
	v.Required("name", u.Name, "Enter a name.")
	v.MaxRunes("name", u.Name, MaxUserNameLen)
	v.Required("email", u.Email, "Enter an email address.")
	v.MaxBytes("email", u.Email, MaxUserEmailLen, "Use a shorter email address.")
	v.Email("email", u.Email, "Enter an email address, like you@company.com.")
	return v.Err()
}

// Email addresses
// are unique and compared ignoring ASCII case, so Jo@example.com and
// jo@example.com are the same user.
type UserService interface {
	// FindUserByID retrieves a user by ID.
	// Returns ENOTFOUND if the user does not exist.
	FindUserByID(ctx context.Context, id UserID) (*User, error)

	// FindUsers retrieves a list of users by filter, oldest first. Also
	// returns the total count of matching users, which may differ from
	// the number returned if filter.Limit is set.
	FindUsers(ctx context.Context, filter UserFilter) ([]*User, int, error)

	// CreateUser creates a new user and sets user.ID and timestamps. Name
	// and email are trimmed of surrounding space first. Returns ECONFLICT
	// if another user has the email address.
	CreateUser(ctx context.Context, user *User) error

	// CreateFirstUser creates user as CreateUser does, but only if no
	// user exists yet, checked in the same transaction, so of two
	// racing to be first only one is. Returns EFORBIDDEN if a user
	// exists.
	CreateFirstUser(ctx context.Context, user *User) error

	// UpdateUser updates a user. Returns the user's new state even if an
	// error occurs. Returns ENOTFOUND if the user does not exist, and
	// ECONFLICT if another user has the new email address.
	UpdateUser(ctx context.Context, id UserID, upd UserUpdate) (*User, error)

	// SetUserAvatar sets the key and URL of a user's avatar, both empty to
	// leave them without one, and returns the user and the key it
	// replaced, in one transaction: of two changes racing, each then
	// learns exactly the file it displaced, and deletes that. Returns
	// ENOTFOUND if the user does not exist.
	SetUserAvatar(ctx context.Context, id UserID, key, url string) (user *User, replaced string, err error)

	// DeleteUser permanently deletes a user.
	// Returns ENOTFOUND if the user does not exist.
	DeleteUser(ctx context.Context, id UserID) error
}

type UserFilter struct {
	ID    *UserID `json:"id"`
	Email *string `json:"email"` // compared ignoring ASCII case

	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type UserUpdate struct {
	Name  *string `json:"name"`
	Email *string `json:"email"`
}
