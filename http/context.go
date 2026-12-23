package http

import (
	"context"

	"github.com/deploykitdev/deploykit"
)

type (
	userKey        struct{}
	sessionKey     struct{}
	accessTokenKey struct{}
	memberKey      struct{}
)

func newContextWithUser(ctx context.Context, user *deploykit.User) context.Context {
	return context.WithValue(ctx, userKey{}, user)
}

// userFromContext returns the logged-in user, or nil. Behind requireAuth
// it is never nil.
func userFromContext(ctx context.Context) *deploykit.User {
	user, _ := ctx.Value(userKey{}).(*deploykit.User)
	return user
}

func newContextWithSession(ctx context.Context, session *deploykit.Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, session)
}

// sessionFromContext returns the session the request was authenticated
// by, or nil.
func sessionFromContext(ctx context.Context) *deploykit.Session {
	session, _ := ctx.Value(sessionKey{}).(*deploykit.Session)
	return session
}

func newContextWithAccessToken(ctx context.Context, token *deploykit.AccessToken) context.Context {
	return context.WithValue(ctx, accessTokenKey{}, token)
}

func accessTokenFromContext(ctx context.Context) *deploykit.AccessToken {
	token, _ := ctx.Value(accessTokenKey{}).(*deploykit.AccessToken)
	return token
}

func newContextWithMember(ctx context.Context, member *deploykit.Member) context.Context {
	return context.WithValue(ctx, memberKey{}, member)
}

func memberFromContext(ctx context.Context) *deploykit.Member {
	member, _ := ctx.Value(memberKey{}).(*deploykit.Member)
	return member
}
