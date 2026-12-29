package msauth

import (
	"context"
	"fmt"
	"sync"
	"time"
)

const tokenRefreshMargin = 5 * time.Minute

// TokenSource supplies the access token for each Microsoft Graph request.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// StaticTokenCredential is a TokenSource for a pre-obtained access token from
// our OAuth2 device-code flow.
type StaticTokenCredential struct {
	accessToken string
	expiresOn   time.Time
}

// NewStaticTokenCredential creates a new StaticTokenCredential with the given
// access token and expiration time.
func NewStaticTokenCredential(token string, expiresOn time.Time) *StaticTokenCredential {
	return &StaticTokenCredential{
		accessToken: token,
		expiresOn:   expiresOn,
	}
}

// Token returns the static access token.
func (c *StaticTokenCredential) Token(context.Context) (string, error) {
	return c.accessToken, nil
}

// Clear overwrites the access token to reduce exposure in memory.
// Note: Go strings are immutable, so this replaces the reference but the
// original bytes may persist until garbage collected. This is a best-effort
// mitigation — use short-lived credentials where possible.
func (c *StaticTokenCredential) Clear() {
	c.accessToken = ""
	c.expiresOn = time.Time{}
}

// CachedTokenCredential is a TokenSource for long-lived callers (such as the
// MCP server). It caches the active access token in memory and reloads it via
// the Authenticator only on first use or when the cached token is within 5
// minutes of expiry.
type CachedTokenCredential struct {
	auth  *Authenticator
	email string

	mu        sync.Mutex
	token     string
	expiresOn time.Time
	epoch     string
}

// NewCachedTokenCredential creates a CachedTokenCredential bound to auth and email.
func NewCachedTokenCredential(auth *Authenticator, email string) *CachedTokenCredential {
	return &CachedTokenCredential{
		auth:  auth,
		email: email,
	}
}

// Token returns the cached access token when it is still valid beyond the
// refresh margin and no cross-process sign-out or re-login has bumped the
// account epoch, otherwise reloading it from the token store.
func (c *CachedTokenCredential) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	currentEpoch, err := readAccountEpoch(c.email)
	if err != nil {
		c.token, c.expiresOn = "", time.Time{}
		c.epoch = ""
		return "", fmt.Errorf("reading account epoch for %s: %w", c.email, err)
	}
	if c.token != "" && currentEpoch == c.epoch && time.Now().Add(tokenRefreshMargin).Before(c.expiresOn) {
		return c.token, nil
	}

	cred, err := c.auth.staticCredential(ctx, c.email)
	if err != nil {
		c.token, c.expiresOn = "", time.Time{}
		c.epoch = currentEpoch
		return "", err
	}
	c.token, c.expiresOn = cred.accessToken, cred.expiresOn
	c.epoch = currentEpoch
	return c.token, nil
}
