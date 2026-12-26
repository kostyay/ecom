# XSPO discovery

Verified on **2026-11-09** with anonymous HTTP requests from Andorra. No
account, cookies, JavaScript execution, browser session, proxy, or CAPTCHA
solver was needed.

## Feasibility and access

**A search-only Provider looks straightforward with existing Core HTTP
transport.** The website has a firewall layer, but it allowed the tested
requests. Homepage, search page, product page, JavaScript assets, and successful
search API requests returned HTTP 200. Responses identified BunnyCDN and
reported `s-waf-action: allow` and `s-waf-score: 0`. No challenge was observed.
The final API page and sample product page also worked with the
`Go-http-client/1.1` User-Agent; these were probes, not a Core transport test.

This establishes low-volume access from one location, not the absence of bot
protection or future blocking. Rate limits and access from other networks were
not tested. Keep the Core's existing request limits and caching.

The storefront is Nuxt with a Frontic JSON backend. Shopware-related fields
appear in product data, but XSPO does not expose the same storefront-key flow
used by the YT Industries Provider.

## Verified search requests

The human-facing search URL is:

```text
https://www.xspo.de/search?name=atomic
```

`?search=atomic` returns HTTP 200 but does not set the search term. Do not treat
a successful HTTP status alone as proof that the query was applied.

The site's JavaScript client uses this request through its same-origin proxy:

```sh
curl 'https://www.xspo.de/frontic/listing/product/search' \
  -H 'Content-Type: application/json' \
  -H 'fs-domain: www.xspo.de' \
  -H 'fs-target-url: https://fetch-5c6617fc9d36a1b79aa70153ff8961.frontic.com/listing/product/search' \
  --data '{"param":{},"search":"atomic","page":1,"limit":12}'
```

No access key or context token was supplied. Omitting `fs-target-url` returns
HTTP 400 with `Missing fs-target-url header`; that is a request-shape error,
not a bot challenge. The public target hostname above comes from the generated
Frontic client in the current entry JavaScript bundle. It may change; discover
it from the storefront assets or explicitly validate any pinned assumption.
The current Nuxt runtime configuration sets `frontic.proxyPath` to `/frontic`.

The response contains `items`, `total`, `page`, `filter`, `aggregation`, and
`sort`. With `limit: 12`, the following live checks passed:

| Request | Items | Total | Current / last page | Next |
| --- | ---: | ---: | --- | --- |
| `atomic`, page 1 | 12 | 197 | 1 / 17 | 2 |
| `atomic`, page 2 | 12 | 197 | 2 / 17 | 3 |
| `atomic`, page 17 | 5 | 197 | 17 / 17 | null |
| `zzzxspo987654nomatch`, page 1 | 0 | 0 | 1 / 0 | null |

Pages 1 and 2 had disjoint product IDs. Assert-based live checks verified this,
the explicit empty response, the final page, and the sample price below.
The implemented Provider also has sanitized offline fixtures and tests under
`providers/xspo`, plus CLI serialization and cache replay coverage.

## Mapping product summaries

- Provider item ID: `key` (a string).
- Name: `name`; brand: `supplier.label`.
- Canonical URL: `link.href`; validate the scheme and provider host.
- Image: an entry in `cover`, such as `src` or `thumbnailSrc`.
- Price: `price.amount` is an integer scaled by `price.precision`, with an
  explicit `price.currency`. Convert with integer/decimal operations, not
  binary floating point. Preserve starting-price or variant-price distinctions
  when established by the storefront rather than assuming a single SKU price.
- Variant information: `activeVariants`, including variant `key`,
  `ordernumber`, `options`, `price`, and `stock`. Configurable products also
  have `configSets`; their semantics need separate investigation.

Sample product `67408`, Atomic Sohlenplatten Kit Hawx Magna ab 26/27 Alpin ISO
5355, returned `amount: 3495`, `precision: 2`, and `currency: EUR`. Its
[product page](https://www.xspo.de/atomic-sohlenplatten-kit-hawx-magna-ab-2627-alpin-iso-5355-189364)
showed **34,95 EUR**, including statutory VAT and excluding shipping. This
checks one product, not every price or variant case.

## Implemented scope

The `xspo` Provider implements search, page size 12, and the DE/de/EUR storefront.
Set `ECOM_MARKET_LANGUAGE=de`; the default country is already DE. It uses Core
HTTP transport and caching for the homepage, discovered entry bundle, and
search response. The entry script must be a same-origin `/_nuxt/*.js` module;
the discovered target is restricted to HTTPS `fetch-*.frontic.com` hosts.

The parser validates returned counts and page metadata, rejects out-of-range
pages, and distinguishes a legitimate empty response from an access failure.
Prices require EUR and precision 2 and use integer arithmetic. The storefront's
price helper picks the cheapest active variant, including its reference price;
the Provider follows that rule and reports a range and starting-price marker
when active variant prices differ. Without active variants, it uses the listing
price. Availability remains unknown. Other requested currencies return actual
EUR prices with `currency_unavailable`.

Tests cover normal, later, last, empty, malformed, and partial responses, money,
URL and discovery safety, request validation and policies, error propagation,
and CLI cache replay. See the [fixture notes](../../providers/xspo/testdata/README.md).
The built CLI was also checked live on 2026-11-09: search pages 1, 2, and 17,
empty results, JSON/table/JSONPath output, and three-resource cache replay all
passed without browser access.

Category, brand, filter, sort, item-detail, variant-selection, and other-market
capabilities remain unverified. Filter/sort metadata and variants in the search
response make extensions plausible, but they are outside the initial scope.
The [robots file](https://www.xspo.de/robots.txt) contains crawler restrictions,
including legacy search routes; it is separate from observed firewall behavior.
