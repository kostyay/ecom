package xspo

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kostyay/ecom/provider"
	"github.com/kostyay/ecom/provider/conformance"
)

var captureTime = time.Date(2026, 11, 9, 21, 0, 0, 0, time.UTC)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func searchFixtures(t *testing.T, file string) []conformance.ResourceFixture {
	t.Helper()
	var fixtures []conformance.ResourceFixture
	for _, name := range []string{"home.html", "entry.js", file} {
		fixtures = append(fixtures, conformance.ResourceFixture{Response: provider.ResourceResponse{StatusCode: 200, Body: fixture(t, name), RetrievedAt: captureTime}})
	}
	return fixtures
}

func request(resources provider.ResourceService) provider.SearchRequest {
	return provider.SearchRequest{Resources: resources, Market: provider.Market{Country: "DE", Language: "de", Currency: "EUR"}, Query: "atomic"}
}

func TestConformance(t *testing.T) {
	var resources *conformance.FixtureService
	var fixtures []conformance.ResourceFixture
	var cases []conformance.OperationCase
	for _, test := range []struct {
		file, currency           string
		page, count, total, last int
	}{
		{"search.json", "EUR", 1, 12, 197, 17},
		{"second.json", "EUR", 2, 12, 197, 17},
		{"last.json", "EUR", 17, 5, 197, 17},
		{"empty.json", "EUR", 1, 0, 0, 0},
		{"search.json", "USD", 1, 12, 197, 17},
	} {
		fixtures = append(fixtures, searchFixtures(t, test.file)...)
		cases = append(cases, conformance.OperationCase{
			Name: test.file + test.currency, Capability: provider.CapabilitySearch,
			Invoke: func(ctx context.Context, p provider.Provider) (any, error) {
				r := request(resources)
				r.Page.Number, r.Market.Currency = test.page, test.currency
				if test.total == 0 {
					r.Query = "zzzxspo987654nomatch"
				}
				return p.Search(ctx, r)
			},
			Check: func(value any) error {
				result := value.(provider.ProductPage)
				if result.Items == nil || len(result.Items) != test.count || result.Page.Number != test.page || result.Page.Size != pageSize || result.Page.TotalItems == nil || *result.Page.TotalItems != test.total || result.Page.TotalPages == nil || *result.Page.TotalPages != test.last || result.Page.HasNext == nil || *result.Page.HasNext != (test.page < test.last) {
					return errors.New("unexpected product count or page metadata")
				}
				for _, item := range result.Items {
					if item.RetrievedAt != captureTime || item.Price == nil || item.Price.Currency != "EUR" || item.Availability != provider.AvailabilityUnknown {
						return errors.New("missing retrieval time, price, or unknown availability")
					}
				}
				if test.currency == "USD" {
					if len(result.Warnings) != 1 || result.Warnings[0].Code != provider.WarningCodeCurrencyUnavailable || result.Warnings[0].RequestedCurrency != "USD" || result.Warnings[0].ActualCurrency != "EUR" {
						return errors.New("missing currency warning")
					}
				} else if len(result.Warnings) != 0 {
					return errors.New("unexpected warnings")
				}
				return nil
			},
		})
	}
	resources = conformance.NewFixtureService(fixtures...)
	conformance.Run(t, conformance.Suite{Registration: registration(), Resources: resources, Cases: cases})
}

func TestRequestDiscoveryAndPolicies(t *testing.T) {
	resources := conformance.NewFixtureService(searchFixtures(t, "second.json")...)
	r := request(resources)
	r.Query = "  ski & size=M + \"quoted\"?  "
	r.Page.Number = 2
	r.Cache, r.Interactive = provider.CachePolicy{Refresh: true, StaleIfError: true}, true
	if _, err := (implementation{}).Search(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	requests := resources.Requests()
	if len(requests) != 3 || requests[0].URL != baseURL+"/" || requests[1].URL != baseURL+"/_nuxt/entry.js" || requests[2].URL != baseURL+"/frontic"+searchPath || requests[0].Method != "GET" || requests[1].Method != "GET" || requests[2].Method != "POST" {
		t.Fatalf("unexpected requests: %+v", requests)
	}
	for _, resource := range requests {
		if resource.Market != r.Market || resource.Cache != r.Cache || resource.Interactive != r.Interactive || resource.Transport.Required != provider.TransportHTTP {
			t.Fatalf("request policy not forwarded: %+v", resource)
		}
	}
	headers := make(map[string]string)
	for _, h := range requests[2].Headers {
		headers[h.Name] = h.Values[0]
	}
	if headers["fs-target-url"] != "https://fetch-fixture.frontic.com"+searchPath || headers["fs-domain"] != "www.xspo.de" || headers["Content-Type"] != "application/json" {
		t.Fatalf("headers=%v", headers)
	}
	var body map[string]any
	if err := json.Unmarshal(requests[2].Body.Bytes, &body); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(body, map[string]any{"param": map[string]any{}, "search": strings.TrimSpace(r.Query), "page": float64(2), "limit": float64(12)}) {
		t.Fatalf("body=%v", body)
	}
}

func TestValidationBeforeFetch(t *testing.T) {
	for name, mutate := range map[string]func(*provider.SearchRequest){
		"query":         func(r *provider.SearchRequest) { r.Query = " " },
		"UTF8":          func(r *provider.SearchRequest) { r.Query = string([]byte{255}) },
		"filters":       func(r *provider.SearchRequest) { r.Filters = []provider.Filter{{Key: "brand", Value: "atomic"}} },
		"sort":          func(r *provider.SearchRequest) { r.Sort = &provider.Sort{Value: "price"} },
		"negative page": func(r *provider.SearchRequest) { r.Page.Number = -1 },
		"high page":     func(r *provider.SearchRequest) { r.Page.Number = 1001 },
		"size":          func(r *provider.SearchRequest) { r.Page.Size = 24 },
		"country":       func(r *provider.SearchRequest) { r.Market.Country = "AD" },
		"language":      func(r *provider.SearchRequest) { r.Market.Language = "en" },
		"currency":      func(r *provider.SearchRequest) { r.Market.Currency = "eur" },
		"shipping":      func(r *provider.SearchRequest) { r.Pricing.IncludeShipping = true },
		"resources":     func(r *provider.SearchRequest) { r.Resources = nil },
	} {
		t.Run(name, func(t *testing.T) {
			resources := conformance.NewFixtureService()
			r := request(resources)
			mutate(&r)
			_, err := (implementation{}).Search(t.Context(), r)
			if _, coded := provider.ErrorCodeOf(err); !coded || len(resources.Requests()) != 0 {
				t.Fatalf("err=%v requests=%v", err, resources.Requests())
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (implementation{}).Search(ctx, request(nil)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, config := range []map[string]any{nil, {}} {
		if err := (implementation{}).ValidateConfig(config); err != nil {
			t.Fatal(err)
		}
	}
	if err := (implementation{}).ValidateConfig(map[string]any{"page_size": 24}); !errors.Is(err, provider.ErrorCodeInvalidProviderConfig) {
		t.Fatal(err)
	}
}

func TestDiscoveryAndTransportFailures(t *testing.T) {
	for _, test := range []struct {
		name      string
		step      int
		response  provider.ResourceResponse
		err, want error
	}{
		{"missing script", 0, provider.ResourceResponse{StatusCode: 200, Body: []byte(`<html>secret</html>`)}, nil, provider.ErrorCodeInvalidProviderResult},
		{"foreign script", 0, provider.ResourceResponse{StatusCode: 200, Body: []byte(`<script type="module" src="https://evil.example/_nuxt/entry.js"></script>`)}, nil, provider.ErrorCodeInvalidProviderResult},
		{"missing target", 1, provider.ResourceResponse{StatusCode: 200, Body: []byte(`"https://fetch-fixture.frontic.com.evil.example"`)}, nil, provider.ErrorCodeInvalidProviderResult},
		{"forbidden", 2, provider.ResourceResponse{StatusCode: 403}, nil, provider.ErrorCodeAccessBlocked},
		{"redirect", 2, provider.ResourceResponse{StatusCode: 200, FinalURL: "https://www.xspo.com/frontic" + searchPath}, nil, provider.ErrorCodeInvalidProviderResult},
		{"network", 1, provider.ResourceResponse{}, errors.New("secret"), provider.ErrorCodeHTTPFailure},
		{"cancellation", 2, provider.ResourceResponse{}, context.Canceled, context.Canceled},
		{"challenge", 2, provider.ResourceResponse{}, provider.NewError(provider.ErrorCodeBrowserChallengeRequired, "challenge required", nil), provider.ErrorCodeBrowserChallengeRequired},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixtures := searchFixtures(t, "search.json")[:test.step+1]
			fixtures[test.step] = conformance.ResourceFixture{Response: test.response, Err: test.err}
			resources := conformance.NewFixtureService(fixtures...)
			_, err := (implementation{}).Search(t.Context(), request(resources))
			if !errors.Is(err, test.want) || strings.Contains(err.Error(), "secret") || len(resources.Requests()) != test.step+1 {
				t.Fatalf("err=%v requests=%d", err, len(resources.Requests()))
			}
		})
	}
}
