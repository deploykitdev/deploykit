package deploykit

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// MaxAvatarUploadLen is the largest picture a user can upload as their
// avatar, in bytes.
const MaxAvatarUploadLen = 5 << 20

// AvatarSize is the width and height of a stored avatar, in pixels:
// twice the largest size one is shown at, for dense screens.
const AvatarSize = 256

type AvatarEncoder interface {
	// EncodeAvatar returns the picture in src upright, cropped to its
	// central square and scaled to AvatarSize pixels a side, with its
	// media type. Returns EINVALID if src isn't a picture it reads, or
	// would take more memory to decode than it allows.
	EncodeAvatar(src []byte) (image []byte, contentType string, err error)
}

// The transport passes the current user; user is never nil.
type AvatarService interface {
	// SetAvatar makes the picture read from r user's avatar, stored under
	// a new key, and returns the user. Their previous
	// avatar's file is then deleted. Returns EINVALID on the field
	// avatar: FieldTooLong if r holds more than MaxAvatarUploadLen bytes,
	// FieldInvalid if AvatarEncoder refuses it. Returns ETOOMANYREQUESTS,
	// without reading r, after too many uploads.
	SetAvatar(ctx context.Context, user *User, r io.Reader) (*User, error)

	// RemoveAvatar leaves user without an avatar, deletes its file, and
	// returns the user. A user who has none is returned as they are.
	RemoveAvatar(ctx context.Context, user *User) (*User, error)
}

var _ AvatarService = (*Avatars)(nil)

type Avatars struct {
	users   UserService
	files   FileStorage
	encoder AvatarEncoder
	limiter RateLimiter

	// Every upload counts, refused ones too, and nothing resets it.
	// Defaults to 10, enough to try a few pictures or crops in a row,
	// then one a minute.
	UploadLimit Limit
}

// NewAvatars returns an Avatars that records avatars on users in users,
// keeps their files in files, which must be public, makes them with
// encoder, and counts uploads in limiter.
func NewAvatars(users UserService, files FileStorage, encoder AvatarEncoder, limiter RateLimiter) *Avatars {
	return &Avatars{
		users:       users,
		files:       files,
		encoder:     encoder,
		limiter:     limiter,
		UploadLimit: Limit{Burst: 10, Every: time.Minute},
	}
}

func (a *Avatars) SetAvatar(ctx context.Context, actor *User, r io.Reader) (*User, error) {
	// Before a byte is read, so a refused upload costs nothing.
	ok, retryAfter, err := a.limiter.Allow(ctx, "avatar:"+actor.ID.String(), a.UploadLimit)
	if err != nil {
		return nil, fmt.Errorf("rate limit: %w", err)
	}
	if !ok {
		return nil, TooManyRequests(retryAfter)
	}

	// One byte past the limit tells a picture at the limit from a larger
	// one, without reading the rest of a larger one.
	src, err := io.ReadAll(io.LimitReader(r, MaxAvatarUploadLen+1))
	if err != nil {
		return nil, fmt.Errorf("read avatar: %w", err)
	}
	if len(src) > MaxAvatarUploadLen {
		var v Invalid
		v.Add("avatar", FieldTooLong, "Use a picture of at most {max} MB.", Params{"max": MaxAvatarUploadLen >> 20})
		return nil, v.Err()
	}
	avatar, contentType, err := a.encoder.EncodeAvatar(src)
	if e := (*Error)(nil); errors.As(err, &e) && e.Code == EINVALID {
		var v Invalid
		v.Add("avatar", FieldInvalid, e.Text, e.Params)
		return nil, v.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("encode avatar: %w", err)
	}

	ext := ".jpg"
	if contentType == "image/png" {
		ext = ".png"
	}
	key := "avatars/" + actor.ID.String() + "/" + strings.ToLower(rand.Text()) + ext
	url, err := a.files.URL(ctx, key, 0) // a public store's URLs don't expire
	if err != nil {
		return nil, fmt.Errorf("avatar URL: %w", err)
	}

	// Once the file is stored, the work runs to its end whatever the
	// client does: the file becomes the avatar or is deleted, and the
	// avatar it replaces is deleted. Cancelled halfway, it would leave a
	// file nothing points at, and a client could pile them up by
	// uploading and hanging up. Each call is bounded by storageTimeout
	// instead.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	put, cancel := context.WithTimeout(ctx, storageTimeout)
	err = a.files.Put(put, key, bytes.NewReader(avatar), FileInfo{ContentType: contentType, Size: int64(len(avatar))})
	cancel()
	if err != nil {
		return nil, fmt.Errorf("put avatar: %w", err)
	}
	user, replaced, err := a.swap(ctx, actor.ID, key, url)
	if err != nil {
		// Nothing refers to the file, so nothing would ever delete it.
		if derr := a.delete(ctx, key); derr != nil {
			return nil, errors.Join(err, fmt.Errorf("delete unused avatar: %w", derr))
		}
		return nil, err
	}
	// The swap said which file this upload displaced: a racing upload
	// or removal deletes the one it displaced, never the same one.
	if err := a.delete(ctx, replaced); err != nil {
		return nil, fmt.Errorf("delete previous avatar: %w", err)
	}
	return user, nil
}

func (a *Avatars) RemoveAvatar(ctx context.Context, actor *User) (*User, error) {
	// The user was read when the request began. If an upload has given
	// them an avatar since, this ends as if it had come first, and the
	// avatar stays theirs; if a removal has taken it, the swap below
	// finds no key and deletes nothing. No file is left behind either way.
	if actor.AvatarKey == "" {
		return actor, nil
	}

	// From the first write on, as in SetAvatar, the work runs to its end.
	ctx = context.WithoutCancel(ctx)
	user, replaced, err := a.swap(ctx, actor.ID, "", "")
	if err != nil {
		return nil, err
	}
	if err := a.delete(ctx, replaced); err != nil {
		return nil, fmt.Errorf("delete avatar: %w", err)
	}
	return user, nil
}

// storageTimeout bounds each storage call that runs on after the client
// has gone, so a stuck store can't hold a request for ever.
const storageTimeout = 30 * time.Second

// swap makes key the user's avatar, or none if it is empty, and returns
// the key it replaced.
func (a *Avatars) swap(ctx context.Context, userID UserID, key, url string) (*User, string, error) {
	ctx, cancel := context.WithTimeout(ctx, storageTimeout)
	defer cancel()
	return a.users.SetUserAvatar(ctx, userID, key, url)
}

// delete deletes the file under key, if there is one.
func (a *Avatars) delete(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, storageTimeout)
	defer cancel()
	return a.files.Delete(ctx, key)
}
