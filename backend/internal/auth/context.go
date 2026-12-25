package auth

import "context"

// UserFromContext retrieves the authenticated user
// stored by the RequireAuth middleware.
func UserFromContext(ctx context.Context) (*SessionUser, bool) {
	user, ok := ctx.Value(userContextKey{}).(*SessionUser)

	if !ok || user == nil {
		return nil, false
	}

	return user, true
}
