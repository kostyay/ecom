package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/kostyay/ecom/internal/app"
	"github.com/kostyay/ecom/internal/config"
	"github.com/kostyay/ecom/internal/testprovider"
	"github.com/kostyay/ecom/provider"
	_ "github.com/kostyay/ecom/providers/bikediscount"
	"github.com/modelcontextprotocol/go-sdk/extensions/skills"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/viper"
)

func TestHostedMCP(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, ok := provider.Lookup(testprovider.Name); !ok {
		provider.MustRegister(testprovider.Registration())
	}
	settings, err := config.Load(viper.New(), "")
	if err != nil {
		t.Fatal(err)
	}
	factory := app.NewFactory(provider.Resolve)
	services := make(map[string]*app.Services)
	for _, name := range enabledProviders(" bike-discount, ") {
		services[name] = &app.Services{Settings: settings}
	}
	var events bytes.Buffer
	usage := toolUsage{local: slog.New(slog.NewJSONHandler(&events, nil))}
	server, err := newServer(factory, services, slog.New(slog.DiscardHandler), usage)
	if err != nil {
		t.Fatal(err)
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})

	const issuer, audience, email = "https://team.cloudflareaccess.com", "commerce-test", "owner@example.com"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sign, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertion := func(aud, address string) string {
		t.Helper()
		token, err := jwt.Signed(sign).Claims(jwt.Claims{Issuer: issuer, Audience: jwt.Audience{aud}, Subject: "owner",
			Expiry: jwt.NewNumericDate(time.Now().Add(time.Minute))}).Claims(map[string]any{"email": address}).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	verifier := oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{key.Public()}},
		&oidc.Config{ClientID: audience, SupportedSigningAlgs: []string{oidc.RS256}})
	protected := protect(handler, verifier, "commerce.example.com", email)
	for _, test := range []struct {
		token, origin string
		status        int
	}{
		{"", "", http.StatusUnauthorized},
		{assertion("another-app", email), "", http.StatusUnauthorized},
		{assertion(audience, "stranger@example.com"), "", http.StatusForbidden},
		{assertion(audience, email), "https://other.example.com", http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		req.Header.Set("Cf-Access-Jwt-Assertion", test.token)
		req.Header.Set("Origin", test.origin)
		res := httptest.NewRecorder()
		protected.ServeHTTP(res, req)
		if res.Code != test.status {
			t.Fatalf("authentication status %d, want %d", res.Code, test.status)
		}
	}

	token := assertion(audience, email)
	httpServer := httptest.NewServer(protected)
	defer httpServer.Close()
	capabilities := new(mcp.ClientCapabilities)
	capabilities.AddExtension(skills.ExtensionID, nil)
	client := mcp.NewClient(&mcp.Implementation{Name: "ecom-test", Version: "1"}, &mcp.ClientOptions{
		Capabilities: capabilities,
	})
	if err := skills.AddMethods(client); err != nil {
		t.Fatal(err)
	}
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL, HTTPClient: &http.Client{Transport: accessTransport{token}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	discovery, err := session.Discover(ctx, nil)
	if err != nil || !slices.Contains(discovery.SupportedVersions, "2026-07-28") {
		t.Fatalf("modern MCP discovery failed: %+v, %v", discovery, err)
	}
	listed, err := skills.ListPage(ctx, session, nil, nil)
	if err != nil || len(listed.Skills) != 1 {
		t.Fatalf("list skills: %+v, %v", listed, err)
	}
	entry := listed.Skills[0]
	fetched, err := skills.Get(ctx, session, &skills.GetSkillParams{URI: entry.URI})
	if err != nil || fetched.Skill.URI != entry.URI {
		t.Fatalf("get skill: %+v, %v", fetched, err)
	}
	resource, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: entry.URI})
	if err != nil || len(resource.Contents) != 1 {
		t.Fatalf("read skill: %+v, %v", resource, err)
	}
	if err := skills.VerifySkillMD(entry, []byte(resource.Contents[0].Text)); err != nil {
		t.Fatal(err)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 10 {
		t.Fatalf("list tools: %+v, %v", tools, err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_providers"})
	if err != nil || result.IsError || result.Content[0].(*mcp.TextContent).Text != `{"providers":["test-fixture"]}` {
		t.Fatalf("list providers: %+v, %v", result, err)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "provider_help", Arguments: map[string]string{"provider": testprovider.Name}})
	if err != nil || result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, testprovider.Name) {
		t.Fatalf("help for %s: %+v, %v", testprovider.Name, result, err)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]string{"provider": "bike-discount", "query": "helmet"}})
	if err != nil || !result.IsError || !strings.Contains(events.String(), "provider_not_found") {
		t.Fatalf("disabled provider was not rejected: %+v, %v", result, err)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "provider_help", Arguments: map[string]string{"provider": "private-input"}})
	if err != nil || !result.IsError || strings.Contains(events.String(), "private-input") || !strings.Contains(events.String(), "provider_not_found") {
		t.Fatalf("provider rejection or metrics: %+v, %v, %s", result, err, events.String())
	}

	notificationCtx, stopNotifications := context.WithCancel(ctx)
	defer stopNotifications()
	req, err := http.NewRequestWithContext(notificationCtx, http.MethodPost, httpServer.URL, strings.NewReader(`{
		"jsonrpc":"2.0","id":1,"method":"subscriptions/listen",
		"params":{"notifications":{"resourcesListChanged":true},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "subscriptions/listen")
	req.Header.Set("Cf-Access-Jwt-Assertion", token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("notification stream: status %d, content type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	scan := bufio.NewScanner(res.Body)
	waitForNotification(t, scan, "notifications/subscriptions/acknowledged")
	server.RemoveResources(commerceSkillURI)
	waitForNotification(t, scan, "notifications/resources/list_changed")
}

func TestProviderMarketUsesSupportedValues(t *testing.T) {
	defaults, err := config.Load(viper.New(), "")
	if err != nil {
		t.Fatal(err)
	}
	defaults.Market = config.MarketSettings{Country: "ES", Language: "es", Currency: "USD"}
	defaults.Cache.Path = t.TempDir() + "/cache.db"
	service, err := makeProviderServices(t.Context(), app.NewFactory(provider.Resolve), defaults, "bike-discount", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if want := (provider.Market{Country: "DE", Language: "en", Currency: "EUR"}); service.Market != want {
		t.Fatalf("provider market = %+v, want %+v", service.Market, want)
	}
}

func TestNoEnabledProviders(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	logger := slog.New(slog.DiscardHandler)
	server, err := newServer(nil, nil, logger, toolUsage{local: logger})
	if err != nil {
		t.Fatal(err)
	}
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "ecom-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "list_providers" {
		t.Fatalf("list tools with providers disabled: %+v, %v", tools, err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_providers"})
	if err != nil || result.IsError || result.Content[0].(*mcp.TextContent).Text != `{"providers":[]}` {
		t.Fatalf("list providers when empty: %+v, %v", result, err)
	}
}

func waitForNotification(t *testing.T, scan *bufio.Scanner, method string) {
	t.Helper()
	for scan.Scan() {
		if strings.Contains(scan.Text(), method) {
			return
		}
	}
	t.Fatalf("notification %s not seen: %v", method, scan.Err())
}

type accessTransport struct{ token string }

func (transport accessTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	copy.Header.Set("Cf-Access-Jwt-Assertion", transport.token)
	return http.DefaultTransport.RoundTrip(copy)
}
