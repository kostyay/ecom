package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kostyay/ecom/internal/app"
	"github.com/kostyay/ecom/internal/output"
	"github.com/kostyay/ecom/provider"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type providerArgs struct {
	Provider string `json:"provider" jsonschema:"Provider name from list_providers"`
}

func (args providerArgs) providerName() string { return args.Provider }

type pageArgs struct {
	providerArgs
	Page         int  `json:"page,omitempty" jsonschema:"Page number, if supported"`
	PageSize     int  `json:"page_size,omitempty" jsonschema:"Provider-supported page size"`
	Refresh      bool `json:"refresh,omitempty" jsonschema:"Request fresh catalog data"`
	StaleIfError bool `json:"stale_if_error,omitempty" jsonschema:"Allow stale cached data when the provider fails"`
}

type listingArgs struct {
	pageArgs
	Filters []string `json:"filters,omitempty" jsonschema:"Provider filters as key=value pairs"`
	Sort    string   `json:"sort,omitempty" jsonschema:"Provider sort mode"`
}

type searchArgs struct {
	listingArgs
	Query string `json:"query" jsonschema:"Product search terms"`
}

type categoryArgs struct {
	pageArgs
	Query     string `json:"query,omitempty" jsonschema:"Category search terms"`
	ParentID  string `json:"parent_id,omitempty" jsonschema:"Parent category ID"`
	Recursive bool   `json:"recursive,omitempty" jsonschema:"Include the category tree"`
}

type categoryItemsArgs struct {
	listingArgs
	CategoryID string `json:"category_id" jsonschema:"Category ID returned by categories"`
}

type brandArgs struct {
	pageArgs
	Query string `json:"query,omitempty" jsonschema:"Brand search terms"`
}

type brandItemsArgs struct {
	listingArgs
	BrandID string `json:"brand_id" jsonschema:"Brand ID returned by brands"`
}

type filtersArgs struct {
	providerArgs
	Capability provider.CapabilityName `json:"capability,omitempty" jsonschema:"Listing capability name from provider_help"`
	CategoryID string                  `json:"category_id,omitempty" jsonschema:"Optional category context"`
	BrandID    string                  `json:"brand_id,omitempty" jsonschema:"Optional brand context"`
}

type itemArgs struct {
	providerArgs
	IDOrURL      string   `json:"id_or_url" jsonschema:"Item ID or product URL from the selected provider"`
	Variants     []string `json:"variants,omitempty" jsonschema:"Variant selections as key=value pairs"`
	Refresh      bool     `json:"refresh,omitempty" jsonschema:"Request fresh catalog data"`
	StaleIfError bool     `json:"stale_if_error,omitempty" jsonschema:"Allow stale cached data when the provider fails"`
}

type providerList struct {
	Providers []string `json:"providers"`
}

func registerTools(server *mcp.Server, factory *app.Factory, services map[string]*app.Services, logger *slog.Logger, usage toolUsage) {
	names := slices.AppendSeq(make([]string, 0, len(services)), maps.Keys(services))
	slices.Sort(names)
	mcp.AddTool(server, &mcp.Tool{Name: "list_providers", Description: "List all available Ecom providers.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, providerList, error) {
			start := time.Now()
			result := providerList{names}
			usage.record(ctx, "list_providers", "", start, nil)
			return nil, result, nil
		})
	if len(names) == 0 {
		return
	}
	addTool(server, services, usage, "provider_help", "Get a provider's capabilities, filters, sort modes, and examples.",
		func(ctx context.Context, service *app.Services, a providerArgs) (output.Envelope, error) {
			r, err := factory.ProviderHelp(ctx, service.Settings, a.Provider, logger)
			return output.New(r.ProviderName, r.Market, r.Data, nil, output.Metadata{}), err
		})
	addTool(server, services, usage, "search", "Search a provider for products.",
		func(ctx context.Context, service *app.Services, a searchArgs) (output.Envelope, error) {
			r, err := service.Search(ctx, app.SearchInput{Query: strings.TrimSpace(a.Query), Filters: a.Filters, Sort: a.Sort,
				Page: a.Page, PageSet: a.Page != 0, PageSize: a.PageSize, PageSizeSet: a.PageSize != 0, Refresh: a.Refresh, StaleIfError: a.StaleIfError})
			return output.NewProductListing(r.ProviderName, r.Market, r.Page, r.Metadata), err
		})
	addTool(server, services, usage, "categories", "List or search provider categories.",
		func(ctx context.Context, service *app.Services, a categoryArgs) (output.Envelope, error) {
			r, err := service.Categories(ctx, app.CategoriesInput{Query: a.Query, ParentID: a.ParentID, Recursive: a.Recursive,
				Page: a.Page, PageSet: a.Page != 0, PageSize: a.PageSize, PageSizeSet: a.PageSize != 0, Refresh: a.Refresh, StaleIfError: a.StaleIfError})
			return output.NewSearchedListing(r.ProviderName, r.Market, r.Page.Items, r.Page.Page, r.Page.Warnings, r.Page.ProviderData, r.SearchMethod, r.Metadata), err
		})
	addTool(server, services, usage, "category_items", "List products in a provider category.",
		func(ctx context.Context, service *app.Services, a categoryItemsArgs) (output.Envelope, error) {
			r, err := service.CategoryItems(ctx, app.CategoryItemsInput{CategoryID: a.CategoryID, Filters: a.Filters, Sort: a.Sort,
				Page: a.Page, PageSet: a.Page != 0, PageSize: a.PageSize, PageSizeSet: a.PageSize != 0, Refresh: a.Refresh, StaleIfError: a.StaleIfError})
			return output.NewProductListing(r.ProviderName, r.Market, r.Page, r.Metadata), err
		})
	addTool(server, services, usage, "brands", "List or search provider brands.",
		func(ctx context.Context, service *app.Services, a brandArgs) (output.Envelope, error) {
			r, err := service.Brands(ctx, app.BrandsInput{Query: a.Query,
				Page: a.Page, PageSet: a.Page != 0, PageSize: a.PageSize, PageSizeSet: a.PageSize != 0, Refresh: a.Refresh, StaleIfError: a.StaleIfError})
			return output.NewSearchedListing(r.ProviderName, r.Market, r.Page.Items, r.Page.Page, r.Page.Warnings, r.Page.ProviderData, r.SearchMethod, r.Metadata), err
		})
	addTool(server, services, usage, "brand_items", "List products for a provider brand.",
		func(ctx context.Context, service *app.Services, a brandItemsArgs) (output.Envelope, error) {
			r, err := service.BrandItems(ctx, app.BrandItemsInput{BrandID: a.BrandID, Filters: a.Filters, Sort: a.Sort,
				Page: a.Page, PageSet: a.Page != 0, PageSize: a.PageSize, PageSizeSet: a.PageSize != 0, Refresh: a.Refresh, StaleIfError: a.StaleIfError})
			return output.NewProductListing(r.ProviderName, r.Market, r.Page, r.Metadata), err
		})
	addTool(server, services, usage, "deals", "List provider-declared product deals.",
		func(ctx context.Context, service *app.Services, a listingArgs) (output.Envelope, error) {
			r, err := service.Deals(ctx, app.DealsInput{Filters: a.Filters, Sort: a.Sort,
				Page: a.Page, PageSet: a.Page != 0, PageSize: a.PageSize, PageSizeSet: a.PageSize != 0, Refresh: a.Refresh, StaleIfError: a.StaleIfError})
			return output.NewListing(r.ProviderName, r.Market, r.Page.Items, r.Page.Page, r.Page.Warnings, r.Page.ProviderData, r.Metadata), err
		})
	addTool(server, services, usage, "filters", "Get provider filters and sort modes for a listing.",
		func(ctx context.Context, service *app.Services, a filtersArgs) (output.Envelope, error) {
			r, err := service.Filters(ctx, app.FiltersInput{Capability: a.Capability, CategoryID: a.CategoryID, BrandID: a.BrandID})
			return output.New(r.ProviderName, r.Market, r.Result, r.Result.Warnings, r.Metadata), err
		})
	addTool(server, services, usage, "item", "Get product details and available variants.",
		func(ctx context.Context, service *app.Services, a itemArgs) (output.Envelope, error) {
			r, err := service.Item(ctx, app.ItemInput{IDOrURL: a.IDOrURL, Variants: a.Variants, Refresh: a.Refresh, StaleIfError: a.StaleIfError})
			return output.NewItem(r.ProviderName, r.Market, r.Item, r.Metadata), err
		})
}

func addTool[Args interface{ providerName() string }](server *mcp.Server, services map[string]*app.Services, usage toolUsage, name, description string,
	call func(context.Context, *app.Services, Args) (output.Envelope, error),
) {
	mcp.AddTool(server, &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args Args) (_ *mcp.CallToolResult, _ any, err error) {
			start := time.Now()
			providerName := args.providerName()
			service, ok := services[providerName]
			if !ok {
				providerName = "unknown"
			}
			defer func() {
				usage.record(ctx, name, providerName, start, err)
			}()
			if !ok {
				return nil, nil, provider.NewError(provider.ErrorCodeProviderNotFound, "choose a provider from list_providers", nil)
			}
			result, err := call(ctx, service, args)
			if err != nil {
				return nil, nil, err
			}
			body, err := json.Marshal(result)
			if err != nil {
				return nil, nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}, StructuredContent: result}, nil, nil
		})
}
