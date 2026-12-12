package provider

import "strings"

// KimiOAuthProvider reuses the public Kimi usage parser with the OAuth
// access token stored by Kimi Code CLI.
type KimiOAuthProvider struct {
	token   string
	baseURL string
}

func NewKimiOAuthProvider(token, baseURL string) *KimiOAuthProvider {
	base := strings.TrimSuffix(baseURL, "/")
	if base == "" {
		base = "https://api.kimi.com"
	}
	return &KimiOAuthProvider{token: token, baseURL: base}
}

func (p *KimiOAuthProvider) Name() string { return "kimi" }

func (p *KimiOAuthProvider) IsAvailable() bool { return p.token != "" }

func (p *KimiOAuthProvider) GetUsage() (*Usage, error) {
	return kimiQuery(p.token, p.baseURL)
}
