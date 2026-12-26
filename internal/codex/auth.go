// Package codex manages local Codex CLI authorizations: discovery of auth
// files, raw-byte snapshot storage, official-login wrapping, safe switching
// of $CODEX_HOME/auth.json, and daemon/process checks.
//
// The package never calls OAuth refresh endpoints and never rewrites token
// fields. Saved authorizations are stored as the original raw file bytes.
package codex

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/i18n"
)

type localizedError struct {
	key string
}

func (e localizedError) Error() string { return i18n.T(e.key) }

var (
	// ErrNotAuthFile reports that a JSON document does not look like a
	// ChatGPT/Codex OAuth auth file. The message is resolved lazily so it
	// follows the runtime language selection.
	ErrNotAuthFile error = localizedError{key: "codex.error.not_auth_file"}
	// ErrSymlink is returned when a target path is a symbolic link and the
	// operation would need to replace it.
	ErrSymlink error = localizedError{key: "codex.error.symlink"}
)

const maxAuthFileSize = 1 << 20

// AuthDoc is a parsed Codex auth.json document. Raw is always the untouched
// original bytes.
type AuthDoc struct {
	Raw          []byte
	AccessToken  string
	RefreshToken string
	IDToken      string
	AccountID    string
	Email        string
	Plan         string
	AuthMode     string
	LastRefresh  time.Time
	ExpiresAt    time.Time
	HasExpiry    bool
}

// ParseAuth parses a Codex auth JSON document. Only the fields needed for
// identity/expiry are decoded; the raw bytes remain available for saving.
func ParseAuth(raw []byte) (*AuthDoc, error) {
	if len(raw) == 0 || !json.Valid(raw) {
		return nil, errors.New(i18n.T("codex.error.invalid_json"))
	}
	var doc struct {
		AuthMode    string `json:"auth_mode"`
		LastRefresh string `json:"last_refresh"`
		Tokens      struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			IDToken      string `json:"id_token"`
			AccountID    string `json:"account_id"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("codex.error.invalid_json"))
	}
	if doc.Tokens.AccessToken == "" {
		return nil, ErrNotAuthFile
	}

	out := &AuthDoc{
		Raw:          append([]byte(nil), raw...),
		AccessToken:  doc.Tokens.AccessToken,
		RefreshToken: doc.Tokens.RefreshToken,
		IDToken:      doc.Tokens.IDToken,
		AccountID:    doc.Tokens.AccountID,
		AuthMode:     doc.AuthMode,
	}
	if doc.LastRefresh != "" {
		if t, err := time.Parse(time.RFC3339Nano, doc.LastRefresh); err == nil {
			out.LastRefresh = t
		} else if t, err := time.Parse(time.RFC3339, doc.LastRefresh); err == nil {
			out.LastRefresh = t
		}
	}

	idClaims := decodeJWTPayload(doc.Tokens.IDToken)
	accessClaims := decodeJWTPayload(doc.Tokens.AccessToken)

	if out.AccountID == "" {
		out.AccountID = chatGPTClaimString(idClaims, "chatgpt_account_id")
	}
	if out.AccountID == "" {
		out.AccountID = chatGPTClaimString(accessClaims, "chatgpt_account_id")
	}
	if email, ok := idClaims["email"].(string); ok {
		out.Email = email
	}
	if out.Email == "" {
		if email, ok := accessClaims["email"].(string); ok {
			out.Email = email
		}
	}
	if plan := chatGPTClaimString(idClaims, "chatgpt_plan_type"); plan != "" {
		out.Plan = plan
	}
	if out.Plan == "" {
		out.Plan = chatGPTClaimString(accessClaims, "chatgpt_plan_type")
	}
	if exp, ok := numericClaim(accessClaims, "exp"); ok {
		out.ExpiresAt = time.Unix(exp, 0)
		out.HasExpiry = true
	} else if exp, ok := numericClaim(idClaims, "exp"); ok {
		out.ExpiresAt = time.Unix(exp, 0)
		out.HasExpiry = true
	}
	return out, nil
}

// ParseAccessToken builds a minimal document for a pasted/manual access
// token. It still decodes JWT claims when the token is a JWT.
func ParseAccessToken(token string) *AuthDoc {
	doc := &AuthDoc{AccessToken: token, Raw: []byte(token)}
	claims := decodeJWTPayload(token)
	if email, ok := claims["email"].(string); ok {
		doc.Email = email
	}
	doc.AccountID = chatGPTClaimString(claims, "chatgpt_account_id")
	doc.Plan = chatGPTClaimString(claims, "chatgpt_plan_type")
	if exp, ok := numericClaim(claims, "exp"); ok {
		doc.ExpiresAt = time.Unix(exp, 0)
		doc.HasExpiry = true
	}
	return doc
}

func decodeJWTPayload(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var claims map[string]any
	if json.Unmarshal(payload, &claims) != nil {
		return nil
	}
	return claims
}

func chatGPTClaimString(claims map[string]any, key string) string {
	if claims == nil {
		return ""
	}
	auth, ok := claims["https://api.openai.com/auth"].(map[string]any)
	if !ok {
		return ""
	}
	v, _ := auth[key].(string)
	return v
}

func numericClaim(claims map[string]any, key string) (int64, bool) {
	if claims == nil {
		return 0, false
	}
	switch v := claims[key].(type) {
	case float64:
		return int64(v), true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	}
	return 0, false
}

// IdentityKey is the stable deduplication key: account_id first, then
// email, then a hash of the access token.
func (d *AuthDoc) IdentityKey() string {
	if d == nil {
		return ""
	}
	if d.AccountID != "" {
		return "aid:" + d.AccountID
	}
	if d.Email != "" {
		return "email:" + strings.ToLower(d.Email)
	}
	sum := sha256.Sum256([]byte(d.AccessToken))
	return "tok:" + hex.EncodeToString(sum[:8])
}

// ID returns an opaque filesystem-safe identifier derived from the stable
// identity key.
func (d *AuthDoc) ID() string {
	sum := sha256.Sum256([]byte(d.IdentityKey()))
	return hex.EncodeToString(sum[:8])
}

// ExpiredAt reports whether the access token is expired or expires within
// the skew window. Tokens without a parseable exp claim return false.
func (d *AuthDoc) ExpiredAt(now time.Time, skew time.Duration) bool {
	if d == nil || !d.HasExpiry {
		return false
	}
	return !now.Add(skew).Before(d.ExpiresAt)
}

// HasRefreshToken reports whether the doc carries an OAuth refresh token.
func (d *AuthDoc) HasRefreshToken() bool {
	return d != nil && d.RefreshToken != ""
}

// compareAuthFreshness reports whether a is newer than b (+1), older than b
// (-1), or tied/incomparable (0) using LastRefresh first and JWT ExpiresAt
// second. Both documents are expected to represent the same account identity.
func compareAuthFreshness(a, b *AuthDoc) int {
	if a == nil || b == nil {
		return 0
	}
	if !a.LastRefresh.IsZero() && !b.LastRefresh.IsZero() {
		if a.LastRefresh.After(b.LastRefresh) {
			return 1
		}
		if b.LastRefresh.After(a.LastRefresh) {
			return -1
		}
	}
	if a.HasExpiry && b.HasExpiry {
		if a.ExpiresAt.After(b.ExpiresAt) {
			return 1
		}
		if b.ExpiresAt.After(a.ExpiresAt) {
			return -1
		}
	}
	if !a.LastRefresh.IsZero() && b.LastRefresh.IsZero() {
		return 1
	}
	if a.LastRefresh.IsZero() && !b.LastRefresh.IsZero() {
		return -1
	}
	return 0
}

// isAuthDocFresher reports whether candidate is strictly fresher than current.
func isAuthDocFresher(candidate, current *AuthDoc, now time.Time) bool {
	if candidate == nil || current == nil {
		return false
	}
	if cmp := compareAuthFreshness(candidate, current); cmp != 0 {
		return cmp > 0
	}
	return current.ExpiredAt(now, expirySkew) && !candidate.ExpiredAt(now, expirySkew)
}

// DisplayIdentity returns an email when available, otherwise a short
// account id or token fingerprint (never the token itself).
func (d *AuthDoc) DisplayIdentity() string {
	if d == nil {
		return ""
	}
	if d.Email != "" {
		return d.Email
	}
	if d.AccountID != "" {
		id := strings.ReplaceAll(d.AccountID, "-", "")
		if len(id) > 8 {
			id = id[:8]
		}
		return "acct-" + id
	}
	return "token-" + d.ID()[:8]
}

// ReadAuthFile reads and parses an auth file without modifying it. For
// reads, symlinks are followed only if they resolve to a regular file.
func ReadAuthFile(path string) ([]byte, *AuthDoc, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s", i18n.T("codex.error.not_regular_file", path))
	}
	if info.Size() > maxAuthFileSize {
		return nil, nil, fmt.Errorf("%s", i18n.T("codex.error.file_too_large", path))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	doc, err := ParseAuth(raw)
	if err != nil {
		return nil, nil, err
	}
	return raw, doc, nil
}
