package xspo

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kostyay/ecom/provider"
	"github.com/kostyay/ecom/providers/internal/shoputil"
)

type searchDocument struct {
	Items []json.RawMessage `json:"items"`
	Total *int              `json:"total"`
	Page  struct {
		Current int  `json:"current"`
		Limit   int  `json:"limit"`
		Last    *int `json:"last"`
		Next    *int `json:"next"`
		Prev    *int `json:"prev"`
	} `json:"page"`
}

type price struct {
	Amount    *int64 `json:"amount"`
	Currency  string `json:"currency"`
	Precision *int   `json:"precision"`
	Ref       *int64 `json:"ref"`
}

type product struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Link struct {
		Href string `json:"href"`
	} `json:"link"`
	Supplier struct {
		Label string `json:"label"`
	} `json:"supplier"`
	Cover []struct {
		Src string `json:"src"`
	} `json:"cover"`
	Price          price `json:"price"`
	ActiveVariants []struct {
		Price price `json:"price"`
	} `json:"activeVariants"`
}

func parseSearch(response provider.ResourceResponse, page int, currency string) (provider.ProductPage, error) {
	var doc searchDocument
	if json.Unmarshal(response.Body, &doc) != nil || doc.Items == nil || doc.Total == nil || *doc.Total < 0 || doc.Page.Last == nil || doc.Page.Current != page || doc.Page.Limit != pageSize {
		return provider.ProductPage{}, shoputil.InvalidResult("XSPO returned invalid search metadata")
	}
	last := *doc.Total / pageSize
	if *doc.Total%pageSize != 0 {
		last++
	}
	count := min(pageSize, max(0, *doc.Total-(page-1)*pageSize))
	if *doc.Page.Last != last || page > max(1, last) || len(doc.Items) != count || (doc.Page.Next != nil) != (page < last) || doc.Page.Next != nil && *doc.Page.Next != page+1 || (doc.Page.Prev != nil) != (page > 1) || doc.Page.Prev != nil && *doc.Page.Prev != page-1 {
		return provider.ProductPage{}, shoputil.InvalidResult("XSPO returned inconsistent pagination")
	}
	result := provider.ProductPage{
		Items: []provider.ProductSummary{},
		Page:  provider.PageInfo{Number: page, Size: pageSize, TotalItems: doc.Total, TotalPages: doc.Page.Last, HasNext: new(doc.Page.Next != nil)},
	}
	seen := make(map[string]bool)
	for _, raw := range doc.Items {
		var p product
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		item, ok := parseProduct(p, response.RetrievedAt)
		if !ok || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		result.Items = append(result.Items, item)
	}
	return shoputil.Finish(result, len(doc.Items), currency)
}

func parseProduct(p product, stamp time.Time) (provider.ProductSummary, bool) {
	item := provider.ProductSummary{
		ID: strings.TrimSpace(p.Key), Name: strings.TrimSpace(p.Name), Brand: strings.TrimSpace(p.Supplier.Label),
		URL: shoputil.ProductURL(p.Link.Href, baseURL+"/", "/"), RetrievedAt: stamp,
		DetailLevel: provider.DetailLevelSummary, Availability: provider.AvailabilityUnknown,
	}
	if item.ID == "" || item.Name == "" || item.URL == "" || item.URL == baseURL+"/" {
		return item, false
	}
	if len(p.Cover) > 0 {
		item.ImageURL = shoputil.ProductURL(p.Cover[0].Src, "https://cdn.xspo.de/", "/")
	}
	lowest, highest := p.Price, p.Price
	// The storefront replaces the listing price with the cheapest active variant.
	for i, v := range p.ActiveVariants {
		if money(v.Price) == nil {
			return item, false
		}
		if i == 0 || *v.Price.Amount < *lowest.Amount {
			lowest = v.Price
		}
		if i == 0 || *v.Price.Amount > *highest.Amount {
			highest = v.Price
		}
	}
	item.Price = money(lowest)
	if item.Price == nil {
		return item, false
	}
	if lowest.Ref != nil && *lowest.Ref != 0 {
		if *lowest.Ref < *lowest.Amount {
			return item, false
		}
		original := lowest
		original.Amount = lowest.Ref
		item.OriginalPrice = money(original)
	}
	if *highest.Amount != *lowest.Amount {
		item.PriceRange = &provider.PriceRange{Minimum: *item.Price, Maximum: *money(highest)}
		item.Price.Display = "ab " + item.Price.Display
		item.ProviderData = provider.Data{Name: json.RawMessage(`{"starting_price":true}`)}
	}
	return item, item.Validate() == nil
}

func money(p price) *provider.Money {
	if p.Amount == nil || *p.Amount < 0 || p.Precision == nil || *p.Precision != 2 || p.Currency != "EUR" || p.Ref != nil && *p.Ref < 0 {
		return nil
	}
	amount := fmt.Sprintf("%d.%02d", *p.Amount/100, *p.Amount%100)
	return &provider.Money{Amount: amount, Currency: "EUR", Display: strings.ReplaceAll(amount, ".", ",") + " €"}
}
