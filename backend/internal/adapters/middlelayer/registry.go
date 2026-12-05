package middlelayer

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
)

// ErrIntegrationNotConfigured indicates that the caller's clinic (organization_id) has no 1C
// integration via topmd-middlelayer. Fail-closed: calls are never proxied to another clinic's
// middlelayer (in CRM → HTTP 501 Not Implemented, code "integration_not_configured").
var ErrIntegrationNotConfigured = errors.New("1C integration is not configured for this organization")

const (
	// EnvMiddlewareURL / EnvSiteAPIKey are the per-org env prefixes: MIDDLEWARE_URL_<ORG>, SITE_API_KEY_<ORG>.
	EnvMiddlewareURL = "MIDDLEWARE_URL"
	EnvSiteAPIKey    = "SITE_API_KEY"

	// EnvMiddlewareDefaultOrg binds the legacy single-tenant MIDDLEWARE_URL / SITE_API_KEY pair
	// to exactly one organization_id. Without it the legacy pair is rejected as ambiguous.
	EnvMiddlewareDefaultOrg = "MIDDLEWARE_DEFAULT_ORG"
)

// ClientRegistry resolves the topmd-middlelayer client that serves a given clinic.
// organization_id must always come from the authenticated principal, never from client input.
type ClientRegistry interface {
	// ClientForOrg returns the client bound to orgID or ErrIntegrationNotConfigured.
	ClientForOrg(orgID string) (MiddlelayerClient, error)
}

// StaticRegistry is an immutable organization_id → MiddlelayerClient map built at startup.
type StaticRegistry struct {
	clients map[string]MiddlelayerClient
}

// NewStaticRegistry copies clients into an immutable registry. Empty org IDs and nil clients are skipped.
func NewStaticRegistry(clients map[string]MiddlelayerClient) *StaticRegistry {
	cp := make(map[string]MiddlelayerClient, len(clients))
	for orgID, client := range clients {
		id := strings.TrimSpace(orgID)
		if id == "" || client == nil {
			continue
		}
		cp[id] = client
	}
	return &StaticRegistry{clients: cp}
}

// ClientForOrg returns the client bound to orgID. There is deliberately no default/fallback client.
func (r *StaticRegistry) ClientForOrg(orgID string) (MiddlelayerClient, error) {
	if r == nil {
		return nil, ErrIntegrationNotConfigured
	}
	client, ok := r.clients[strings.TrimSpace(orgID)]
	if !ok || client == nil {
		return nil, ErrIntegrationNotConfigured
	}
	return client, nil
}

// Organizations returns the sorted organization IDs that have a 1C integration.
func (r *StaticRegistry) Organizations() []string {
	if r == nil {
		return nil
	}
	ids := make([]string, 0, len(r.clients))
	for id := range r.clients {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// NewFixturesRegistry builds a registry with an isolated in-memory FixturesClient per demo clinic
// (separate catalogs, slot pools, idempotency keys and appointments).
func NewFixturesRegistry() *StaticRegistry {
	clients := make(map[string]MiddlelayerClient, len(fixtureDatasets))
	for orgID := range fixtureDatasets {
		client, err := NewFixturesClientForOrg(orgID)
		if err != nil {
			// fixtureDatasets is static; an error here is a programming bug.
			panic(err)
		}
		clients[orgID] = client
	}
	return NewStaticRegistry(clients)
}

// OrgEnvSuffix maps an organization_id to its env suffix: "rakhat" → "RAKHAT", "topmd_internal" → "TOPMD_INTERNAL".
func OrgEnvSuffix(orgID string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(orgID)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

// HTTPRegistryOptions carries shared HTTP adapter settings applied to every per-org client.
type HTTPRegistryOptions struct {
	Logger *slog.Logger
}

// NewHTTPRegistryFromEnv builds per-org HTTP clients from environment entries ("KEY=VALUE", as os.Environ()):
//
//   - MIDDLEWARE_URL_<ORG> + SITE_API_KEY_<ORG> → client for organization_id = lower(<ORG>).
//   - Legacy MIDDLEWARE_URL + SITE_API_KEY are bound only to MIDDLEWARE_DEFAULT_ORG.
//
// Misconfiguration (missing key, invalid URL, ambiguous legacy pair, duplicate org) is an error so the
// server fails at startup instead of routing a clinic to the wrong 1C. Errors name env vars, never values.
func NewHTTPRegistryFromEnv(environ []string, opts HTTPRegistryOptions) (*StaticRegistry, error) {
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		key, value, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		env[key] = strings.TrimSpace(value)
	}

	type orgConfig struct {
		urlVar string
		keyVar string
	}
	configs := make(map[string]orgConfig)

	urlPrefix := EnvMiddlewareURL + "_"
	for key, value := range env {
		if !strings.HasPrefix(key, urlPrefix) || value == "" {
			continue
		}
		suffix := strings.TrimPrefix(key, urlPrefix)
		if suffix == "" || OrgEnvSuffix(suffix) != suffix {
			return nil, fmt.Errorf("invalid env name %s: org suffix must match [A-Z0-9_]+", key)
		}
		configs[strings.ToLower(suffix)] = orgConfig{
			urlVar: key,
			keyVar: EnvSiteAPIKey + "_" + suffix,
		}
	}

	legacyURL := env[EnvMiddlewareURL]
	defaultOrg := strings.TrimSpace(env[EnvMiddlewareDefaultOrg])
	switch {
	case legacyURL != "" && defaultOrg == "":
		return nil, fmt.Errorf("%s is set without %s: a shared 1C middlelayer for all clinics is not allowed; "+
			"use %s_<ORG>/%s_<ORG> or bind the legacy pair via %s",
			EnvMiddlewareURL, EnvMiddlewareDefaultOrg, EnvMiddlewareURL, EnvSiteAPIKey, EnvMiddlewareDefaultOrg)
	case legacyURL == "" && defaultOrg != "":
		return nil, fmt.Errorf("%s is set but %s is empty", EnvMiddlewareDefaultOrg, EnvMiddlewareURL)
	case legacyURL != "":
		if OrgEnvSuffix(defaultOrg) != strings.ToUpper(defaultOrg) {
			return nil, fmt.Errorf("invalid %s: organization_id must match [a-z0-9_]+", EnvMiddlewareDefaultOrg)
		}
		orgID := strings.ToLower(defaultOrg)
		if existing, dup := configs[orgID]; dup {
			return nil, fmt.Errorf("organization %q is configured twice (%s and %s)", orgID, existing.urlVar, EnvMiddlewareURL)
		}
		configs[orgID] = orgConfig{urlVar: EnvMiddlewareURL, keyVar: EnvSiteAPIKey}
	}

	clients := make(map[string]MiddlelayerClient, len(configs))
	for orgID, cfg := range configs {
		siteKey := env[cfg.keyVar]
		if siteKey == "" {
			return nil, fmt.Errorf("%s is set but %s is empty for organization %q", cfg.urlVar, cfg.keyVar, orgID)
		}
		client, err := NewHTTPClient(HTTPConfig{
			BaseURL: env[cfg.urlVar],
			SiteKey: siteKey,
			Logger:  opts.Logger,
		})
		if err != nil {
			// NewHTTPClient errors never include the site key; report the env var name only.
			return nil, fmt.Errorf("configure 1C middlelayer for organization %q (%s): %w", orgID, cfg.urlVar, err)
		}
		clients[orgID] = client
	}

	return NewStaticRegistry(clients), nil
}

// NewRegistryFromEnv selects the registry for CRM_SOURCE: isolated per-clinic fixtures or per-org HTTP clients.
func NewRegistryFromEnv(source string, environ []string, logger *slog.Logger) (*StaticRegistry, error) {
	if strings.TrimSpace(source) == "fixtures" {
		return NewFixturesRegistry(), nil
	}
	return NewHTTPRegistryFromEnv(environ, HTTPRegistryOptions{Logger: logger})
}
