// Package xspo implements public XSPO product search.
// Import this package for its registration side effect.
package xspo

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kostyay/ecom/provider"
	"github.com/kostyay/ecom/providers/internal/shoputil"
	"golang.org/x/net/html"
)

// Name is the stable Provider identifier.
const Name = "xspo"
const baseURL = "https://www.xspo.de"
const searchPath = "/listing/product/search"
const pageSize = 12

var entryPathPattern = regexp.MustCompile(`^/_nuxt/[A-Za-z0-9_-]+\.js$`)
var targetPattern = regexp.MustCompile(`https://fetch-[a-z0-9]+\.frontic\.com["']`)

type implementation struct{}

func init() { provider.MustRegister(registration()) }

func registration() provider.Registration {
	return provider.Registration{Name: Name, SDKAPIVersion: provider.APIVersion, Implementation: implementation{}, Capabilities: []provider.CapabilityName{provider.CapabilitySearch}}
}

func (implementation) ValidateConfig(config map[string]any) error {
	return shoputil.ValidateConfig(config)
}

func (implementation) Help(context.Context, provider.HelpRequest) (provider.HelpResult, error) {
	help := provider.Help{
		Name: Name, DisplayName: "XSPO", Description: "Search XSPO's German ski and outdoor catalog.",
		Capabilities: []provider.CapabilityHelp{{Name: provider.CapabilitySearch, Supported: true}},
		Search: &provider.SearchHelp{
			QueryRequired: true, Syntax: "plain product text", Examples: []string{"atomic", "redster"},
			Notes: []string{"Filters, custom sorts, categories, brands, deals, item details, and variant selection are unsupported."},
		},
		Pagination: &provider.PaginationHelp{
			Mode: provider.PaginationPageNumber, FirstPage: 1, DefaultPageSize: pageSize,
			SupportedPageSizes: []int{pageSize}, ReportsTotalItems: true, ReportsTotalPages: true,
			Notes: []string{"Pages 1 to 1000. Read has_next before requesting another page."},
		},
		Markets: &provider.MarketRestrictions{
			Countries: []string{"DE"}, Languages: []string{"de"}, Currencies: []string{"EUR"},
			Notes: []string{
				"Set ECOM_MARKET_LANGUAGE=de for this storefront. Prices include German VAT and exclude shipping. Other requested currencies produce a currency_unavailable warning.",
				"API integer prices are formatted as EUR text. Differing variant prices produce a price range and starting_price in provider_data. Availability remains unknown; search is not a configured-product quote.",
			},
		},
		Access:    &provider.AccessRequirements{Authentication: provider.AuthenticationNone, Browser: provider.BrowserNone},
		Transport: []provider.TransportNote{{Mode: provider.TransportHTTP, UseWhen: "Discover the public Frontic target from storefront assets, then request public search JSON through XSPO's proxy."}},
		Warnings:  []provider.HelpWarning{{Code: "public_endpoint", Message: "XSPO has a firewall and can change or restrict its public endpoints."}},
	}
	return provider.HelpResult{Help: help}, help.Validate()
}

func (implementation) Search(ctx context.Context, r provider.SearchRequest) (provider.ProductPage, error) {
	if err := ctx.Err(); err != nil {
		return provider.ProductPage{}, err
	}
	page := cmp.Or(r.Page.Number, 1)
	query := strings.TrimSpace(r.Query)
	if query == "" || !utf8.ValidString(query) || len(r.Filters) != 0 || r.Sort != nil || page < 1 || page > 1000 || r.Page.Size != 0 && r.Page.Size != pageSize {
		return provider.ProductPage{}, provider.NewError(provider.ErrorCodeInvalidFilter, "XSPO requires search text, pages 1 to 1000, and page size 12; filters and sorts are unsupported", nil)
	}
	if r.Pricing.IncludeShipping {
		return provider.ProductPage{}, provider.NewError(provider.ErrorCodeInvalidProviderConfig, "XSPO cannot include shipping in displayed prices", nil)
	}
	if r.Market.Validate() != nil || !strings.EqualFold(r.Market.Country, "DE") || !strings.EqualFold(r.Market.Language, "de") {
		return provider.ProductPage{}, provider.NewError(provider.ErrorCodeInvalidResourceRequest, "XSPO requires the DE market in German; set ECOM_MARKET_LANGUAGE=de", nil)
	}
	if r.Resources == nil {
		return provider.ProductPage{}, provider.NewError(provider.ErrorCodeInvalidResourceRequest, "the resource service is required", nil)
	}
	resource := provider.ResourceRequest{Method: http.MethodGet, URL: baseURL + "/", Transport: provider.TransportPolicy{Required: provider.TransportHTTP}}
	home, err := shoputil.Fetch(ctx, r.Request, resource)
	if err != nil {
		return provider.ProductPage{}, err
	}
	entry := entryPath(home.Body)
	if entry == "" {
		return provider.ProductPage{}, shoputil.InvalidResult("XSPO did not publish its storefront entry script")
	}
	resource.URL = baseURL + entry
	script, err := shoputil.Fetch(ctx, r.Request, resource)
	if err != nil {
		return provider.ProductPage{}, err
	}
	target := targetPattern.Find(script.Body)
	if target == nil {
		return provider.ProductPage{}, shoputil.InvalidResult("XSPO did not publish its public search target")
	}
	body, err := json.Marshal(map[string]any{"param": struct{}{}, "search": query, "page": page, "limit": pageSize})
	if err != nil {
		return provider.ProductPage{}, err
	}
	resource.Method, resource.URL = http.MethodPost, baseURL+"/frontic"+searchPath
	resource.Headers = []provider.RequestValue{
		{Name: "Content-Type", Values: []string{"application/json"}},
		{Name: "fs-domain", Values: []string{"www.xspo.de"}},
		{Name: "fs-target-url", Values: []string{string(target[:len(target)-1]) + searchPath}},
	}
	resource.Body = provider.RequestBody{Bytes: body}
	response, err := shoputil.Fetch(ctx, r.Request, resource)
	if err != nil {
		return provider.ProductPage{}, err
	}
	return parseSearch(response, page, r.Market.Currency)
}

func entryPath(body []byte) string {
	root, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return ""
	}
	for n := range root.Descendants() {
		if n.Type == html.ElementNode && n.Data == "script" && shoputil.Attr(n, "type") == "module" {
			if path := shoputil.Attr(n, "src"); entryPathPattern.MatchString(path) {
				return path
			}
		}
	}
	return ""
}
