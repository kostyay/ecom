// Package mcp serves Ecom's catalog operations over Streamable HTTP.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/kostyay/ecom/internal/app"
	"github.com/kostyay/ecom/internal/config"
	"github.com/kostyay/ecom/internal/version"
	"github.com/kostyay/ecom/provider"
	"github.com/modelcontextprotocol/go-sdk/extensions/skills"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultDisabledProviders = "bike-discount,bike24,propain"

// Serve starts the Cloudflare Access protected MCP origin.
func Serve(ctx context.Context, addr string, settings config.Settings, factory *app.Factory, logger *slog.Logger) (err error) {
	services := make(map[string]*app.Services)
	defer func() {
		for _, service := range services {
			err = errors.Join(err, service.Close())
		}
	}()
	disabled, configured := os.LookupEnv("ECOM_MCP_DISABLED_PROVIDERS")
	if !configured {
		disabled = defaultDisabledProviders
	}
	names := enabledProviders(disabled)
	for _, name := range names {
		service, err := makeProviderServices(ctx, factory, settings, name, logger)
		if err != nil {
			return fmt.Errorf("initialize MCP provider %s: %w", name, err)
		}
		services[name] = service
	}

	events := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	events.Info("MCP providers enabled", "providers", names)
	usage, flush, err := startUsage(ctx, events)
	if err != nil {
		return fmt.Errorf("configure MCP telemetry: %w", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = errors.Join(err, flush(ctx))
	}()
	server, err := newServer(factory, services, logger, usage)
	if err != nil {
		return err
	}
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 64 << 10, PropagateRequestCancellation: true})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	host := os.Getenv("ECOM_MCP_HOST")
	team, audience, email := os.Getenv("CF_ACCESS_TEAM"), os.Getenv("CF_ACCESS_AUD"), os.Getenv("CF_ACCESS_EMAIL")
	var verifier *oidc.IDTokenVerifier
	if regexp.MustCompile(`^[a-z0-9-]+$`).MatchString(team) && audience != "" && email != "" && host != "" {
		issuer := "https://" + team + ".cloudflareaccess.com"
		keyContext := oidc.ClientContext(ctx, &http.Client{Timeout: 5 * time.Second})
		verifier = oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(keyContext, issuer+"/cdn-cgi/access/certs"),
			&oidc.Config{ClientID: audience, SupportedSigningAlgs: []string{oidc.RS256}})
	} else {
		events.Warn("MCP requests require Cloudflare Access settings")
	}
	mux.Handle("/mcp", protect(transport, verifier, host, email))

	httpServer := &http.Server{
		Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second,
	}
	stopped := make(chan error, 1)
	go func() { stopped <- httpServer.ListenAndServe() }()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdown)
	}
}

func makeProviderServices(ctx context.Context, factory *app.Factory, settings config.Settings, name string, logger *slog.Logger) (*app.Services, error) {
	help, err := factory.ProviderHelp(ctx, settings, name, logger)
	if err != nil {
		return nil, err
	}
	if markets := help.Data.Help.Markets; markets != nil {
		settings.Market.Country = supportedMarketValue(settings.Market.Country, markets.Countries)
		settings.Market.Language = supportedMarketValue(settings.Market.Language, markets.Languages)
		settings.Market.Currency = supportedMarketValue(settings.Market.Currency, markets.Currencies)
	}
	return factory.NewServices(ctx, settings, name, logger)
}

func supportedMarketValue(configured string, supported []string) string {
	if len(supported) == 0 || slices.ContainsFunc(supported, func(value string) bool {
		return strings.EqualFold(value, configured)
	}) {
		return configured
	}
	return supported[0]
}

func enabledProviders(disabled string) []string {
	names := provider.Names()
	excluded := strings.Split(disabled, ",")
	for i, name := range excluded {
		excluded[i] = strings.TrimSpace(name)
	}
	return slices.DeleteFunc(names, func(name string) bool {
		return slices.Contains(excluded, name)
	})
}

func protect(next http.Handler, verifier *oidc.IDTokenVerifier, host, email string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "https://"+host && origin != "https://chatgpt.com" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		assertion := r.Header.Get("Cf-Access-Jwt-Assertion")
		if verifier == nil || assertion == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		token, err := verifier.Verify(r.Context(), assertion)
		if err != nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		var claims struct {
			Email string `json:"email"`
		}
		if err := token.Claims(&claims); err != nil || token.Subject == "" || !strings.EqualFold(claims.Email, email) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func newServer(factory *app.Factory, services map[string]*app.Services, logger *slog.Logger, usage toolUsage) (*mcp.Server, error) {
	caps := &mcp.ServerCapabilities{}
	caps.AddExtension(skills.ExtensionID, nil)
	server := mcp.NewServer(&mcp.Implementation{Name: "ecom", Version: version.Current().Version}, &mcp.ServerOptions{
		Capabilities: caps,
		Instructions: "Use list_providers to discover catalog sources. The commerce-discovery skill describes the shopping workflow.",
	})
	if err := registerSkill(server); err != nil {
		return nil, fmt.Errorf("register commerce MCP skill: %w", err)
	}
	registerTools(server, factory, services, logger, usage)
	return server, nil
}
