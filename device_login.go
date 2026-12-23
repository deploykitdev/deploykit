package deploykit

import (
	"context"
	"crypto/rand"
	"strings"
	"time"
	"unicode"
)

const (
	DeviceLoginLifetime      = 10 * time.Minute
	DeviceLoginPollInterval  = 5 * time.Second
	DeviceLoginTokenLifetime = 90 * 24 * time.Hour

	MaxPendingDeviceLogins = 1000
)

type DeviceLogin struct {
	ID DeviceLoginID `json:"id"`

	ApprovedBy UserID `json:"-"`

	Name   string `json:"name"`
	Client string `json:"client"`

	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (DeviceLogin) IDPrefix() string { return "devlogin" }

type DeviceLoginID = ID[DeviceLogin]

func (l *DeviceLogin) Validate() error {
	var v Invalid
	v.Required("name", l.Name, "device|Enter a name.")
	v.MaxRunes("name", l.Name, MaxAccessTokenNameLen)
	if strings.ContainsFunc(l.Name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		v.Add("name", FieldInvalid, "Use only letters, digits, spaces and symbols.")
	}
	return v.Err()
}

type DeviceLoginService interface {
	CreateDeviceLogin(ctx context.Context, login *DeviceLogin) (secret, code string, err error)
	FindPendingDeviceLogin(ctx context.Context, code string) (*DeviceLogin, error)
	ApproveDeviceLogin(ctx context.Context, userID UserID, code string) error
	RefuseDeviceLogin(ctx context.Context, code string) error

	CollectDeviceLogin(ctx context.Context, secret string) (DeviceLoginResult, error)
}

type DeviceLoginResult struct {
	Token  *AccessToken
	Secret string
}

func (r DeviceLoginResult) Pending() bool { return r.Token == nil }

const (
	deviceLoginSecretPrefix = "dkd_"
	DeviceLoginSecretLen    = len(deviceLoginSecretPrefix) + 26 // rand.Text's length
)

func NewDeviceLoginSecret() string {
	return deviceLoginSecretPrefix + rand.Text()
}

const (
	deviceCodeLetters = "BCDFGHJKLMNPQRSTVWXZ"
	deviceCodeLen     = 8
)

func NewDeviceCode() string {
	var letters string
	for len(letters) < deviceCodeLen {
		letters += strings.Map(func(r rune) rune {
			if strings.ContainsRune(deviceCodeLetters, r) {
				return r
			}
			return -1
		}, rand.Text())
	}
	return letters[:deviceCodeLen/2] + "-" + letters[deviceCodeLen/2:deviceCodeLen]
}

func HashDeviceCode(code string) (hash string, ok bool) {
	letters := strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, code)
	if len(letters) != deviceCodeLen {
		return "", false
	}
	return HashToken(letters), true
}
