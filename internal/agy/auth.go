// Package agy manages local Antigravity (agy) CLI authorizations: discovery,
// raw-byte snapshots, isolated per-account query profiles and safe switching
// of the active login.
//
// The package never contacts Google endpoints directly and never rewrites
// OAuth token fields. Queries always run the unmodified official `agy` CLI in
// an isolated HOME; switching only copies saved raw token files.
package agy

import (
	"crypto/sha256"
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
	// ErrNotAuthFile reports that a JSON document does not look like an agy
	// OAuth token file.
	ErrNotAuthFile error = localizedError{key: "agy.error.not_auth_file"}
	// ErrSymlink is returned when a target path is a symbolic link and the
	// operation would need to replace it.
	ErrSymlink error = localizedError{key: "agy.error.symlink"}
)

const maxAuthFileSize = 1 << 20

// AuthDoc is a parsed agy token document. Raw is always the untouched
// original bytes.
type AuthDoc struct {
	Raw          []byte
	AccessToken  string
	RefreshToken string
	TokenType    string
	Email        string
	AuthMethod   string
	Unified      bool
	Expiry       time.Time
	HasExpiry    bool
}

// ParseAuth parses an agy token JSON document.
func ParseAuth(raw []byte) (*AuthDoc, error) {
	if len(raw) == 0 || !json.Valid(raw) {
		return nil, errors.New(i18n.T("agy.error.invalid_json"))
	}
	var doc struct {
		AuthMethod string `json:"auth_method"`
		Unified    bool   `json:"unified"`
		Email      string `json:"id_token_email"`
		Token      struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			TokenType    string `json:"token_type"`
			Expiry       string `json:"expiry"`
		} `json:"token"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("agy.error.invalid_json"))
	}
	if doc.Token.AccessToken == "" && doc.Token.RefreshToken == "" {
		return nil, ErrNotAuthFile
	}

	out := &AuthDoc{
		Raw:          append([]byte(nil), raw...),
		AccessToken:  doc.Token.AccessToken,
		RefreshToken: doc.Token.RefreshToken,
		TokenType:    doc.Token.TokenType,
		Email:        strings.TrimSpace(doc.Email),
		AuthMethod:   doc.AuthMethod,
		Unified:      doc.Unified,
	}
	if strings.TrimSpace(doc.Token.Expiry) != "" {
		if t, err := time.Parse(time.RFC3339Nano, doc.Token.Expiry); err == nil {
			out.Expiry = t
			out.HasExpiry = true
		} else if t, err := time.Parse(time.RFC3339, doc.Token.Expiry); err == nil {
			out.Expiry = t
			out.HasExpiry = true
		}
	}
	return out, nil
}

// IdentityKey is the stable deduplication key: email first, then a hash of
// the refresh token, then the access token.
func (d *AuthDoc) IdentityKey() string {
	if d == nil {
		return ""
	}
	if d.Email != "" {
		return "email:" + strings.ToLower(d.Email)
	}
	if d.RefreshToken != "" {
		sum := sha256.Sum256([]byte(d.RefreshToken))
		return "rt:" + hex.EncodeToString(sum[:8])
	}
	sum := sha256.Sum256([]byte(d.AccessToken))
	return "tok:" + hex.EncodeToString(sum[:8])
}

// ID returns an opaque filesystem-safe identifier derived from IdentityKey.
func (d *AuthDoc) ID() string {
	sum := sha256.Sum256([]byte(d.IdentityKey()))
	return hex.EncodeToString(sum[:8])
}

// HasRefreshToken reports whether the doc carries an OAuth refresh token.
func (d *AuthDoc) HasRefreshToken() bool {
	return d != nil && d.RefreshToken != ""
}

// ExpiredAt reports whether the access token is expired or expires within
// the skew window. Tokens without a parseable expiry return false.
func (d *AuthDoc) ExpiredAt(now time.Time, skew time.Duration) bool {
	if d == nil || !d.HasExpiry {
		return false
	}
	return !now.Add(skew).Before(d.Expiry)
}

// DisplayIdentity returns an email when available, otherwise a short token
// fingerprint (never the token itself).
func (d *AuthDoc) DisplayIdentity() string {
	if d == nil {
		return ""
	}
	if d.Email != "" {
		return d.Email
	}
	return "token-" + d.ID()[:8]
}

// UnifiedBytes returns the token JSON suitable for agy's unified active
// file. If the document already has unified=true it is returned unchanged;
// otherwise the flag is set while preserving all other fields.
func (d *AuthDoc) UnifiedBytes() ([]byte, error) {
	if d == nil {
		return nil, ErrNotAuthFile
	}
	if d.Unified {
		return append([]byte(nil), d.Raw...), nil
	}
	// Preserve every other field as raw JSON so unknown numeric values (for
	// example large timestamps) are not rounded through float64.
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(d.Raw, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("%s", i18n.T("agy.error.invalid_json"))
	}
	obj["unified"] = json.RawMessage("true")
	data, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ReadAuthFile reads and parses an auth file without modifying it.
func ReadAuthFile(path string) ([]byte, *AuthDoc, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s", i18n.T("agy.error.not_regular_file", path))
	}
	if info.Size() > maxAuthFileSize {
		return nil, nil, fmt.Errorf("%s", i18n.T("agy.error.file_too_large", path))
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
