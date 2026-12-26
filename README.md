# ecom

![Agents using the ecom CLI gateway to access ecommerce websites](docs/logo.png)

`ecom` is a command-line tool for product discovery on one commerce provider at a time. It gives stable JSON to agents and scripts. It can also give tables to people.

The compiled providers are Bike24, Bike-Discount, BuscoCotxe, Canyon, Propain, Tradeinn, Wallapop, XSPO, and YT Industries. `ecom` does not compare providers. Run one command for each provider and compare the results in your own program.

<p align="center">
  <img src="docs/demo.gif" alt="ecom CLI demo" width="700">
</p>

## Install

Go 1.27.0 or newer is required.

```sh
go install github.com/kostyay/ecom@latest
```

You can also build the repository:

```sh
make build
./bin/ecom version
```

## Start

The default provider is `bike-discount`.

```sh
ecom provider help bike-discount -o table
ecom filters deals -o table
ecom search "powertube" -o table
ecom deals --page 1 --page-size 48
ecom item "https://www.bike-discount.de/en/yamaha-500-wh-36v/13.6ah-frame-battery"
ecom provider help bike24 -o table
ecom search "Garmin Edge" --provider bike24 --page 1 --page-size 30
ecom provider help buscocotxe -o table
ecom search "BMW X3" --provider buscocotxe --page 1 --page-size 30
ecom provider help tradeinn -o table
ecom search "powertube" --provider tradeinn
ecom provider help wallapop -o table
ecom search "gravel talla M" --provider wallapop --filter max_distance_km=100 --filter max_price=2000 --sort closest
```

JSON is the default for data commands. Use `-o table` for a human-readable result. Use a kubectl-style JSONPath expression to select fields:

```sh
ecom search "helmet" -o 'jsonpath={.data.items[*].price.display}'
ecom search "helmet" | jq .
```

The CLI does not include jq expressions or a pretty-JSON option. Pipe its compact JSON to `jq` when you need them.

The returned price is the item price that the site shows. Shipping and optional fees are not included by default. `ecom` does not convert currency.

Bike24 supports public product search for the German market in English and EUR. Page size 30 is required. Filters, custom sorts, and item details are not supported. Bike24 can reject direct HTTP requests, so `ecom` can use browser or CDP transport as a fallback.

Tradeinn searches across its shops, including Bikeinn, without an account or browser. It supports Germany and Andorra in English, with EUR prices. Use at least three search characters. Pages 1 to 10 use size 45; read `page.has_next` before requesting another page. Filters, custom sorts, and item details are not supported.

```sh
ecom search "powertube" --provider tradeinn --page 2
ECOM_MARKET_COUNTRY=AD ecom search "powertube" --provider tradeinn -o table
```

Tradeinn prices depend on the selected country and exclude shipping. Query correction or expansion produces a `search_semantics_unverified` warning. Catalog stock status does not confirm immediate warehouse stock or a delivery date. See the [browser research](docs/providers/tradeinn-research.md) for the verified search API and limits.

YT Industries and Propain support public product search for Germany in English, with EUR prices. Canyon supports bike search on its English/Spain storefront, including outlet bikes:

```sh
ecom search "capra" --provider yt-industries
ecom search "tyee" --provider propain
ECOM_MARKET_COUNTRY=ES ecom search "spectral" --provider canyon
```

YT Industries and Canyon use page size 24; Propain uses 10. Read `page.has_next` before requesting another page. All three are search-only: filters, custom sorts, item details, and variant selection are not supported. Starting prices are marked in `provider_data`; they are not quotes for a configured bike. Shipping is excluded. See the [manufacturer research](docs/providers/manufacturers-research.md) for sources, market limits, and price handling.

XSPO supports public ski and outdoor product search on its German/EUR storefront, with page size 12 and direct HTTP. Set the language explicitly:

```sh
ECOM_MARKET_LANGUAGE=de ecom search "atomic" --provider xspo -o table
```

Prices include German VAT and exclude shipping. Differing variant prices produce a price range and `starting_price` in `provider_data.xspo`; availability remains unknown. Filters, custom sorts, item details, and variant selection are unsupported. See the [XSPO research](docs/providers/xspo-research.md).

Wallapop supports public `search` and `item` requests without authentication or a browser. Search uses Andorra la Vella as its default center. You can set `latitude`, `longitude`, `max_distance_km`, `min_price`, `max_price`, and `category_id` filters. Run `ecom provider help wallapop` for current sort and paging limits. Wallapop can change or limit its public endpoints.

BuscoCotxe supports public car search without authentication or a browser. It uses the Andorra catalog in Catalan and returns 30 cars on a full page. Results can include sold cars and cars with no stated price. Filters, custom sorts, and item details are not supported.

See [the user guide](docs/user-guide.md) for all commands, configuration, browser setup, cache behavior, and provider limits.

## Configuration

The optional file is `ecom/config.yaml` in the operating system user configuration directory. For example, this is usually `~/.config/ecom/config.yaml` on Linux and `~/Library/Application Support/ecom/config.yaml` on macOS. You can use another file with `--config`.

```yaml
provider: bike-discount

market:
  country: DE
  language: en
  currency: EUR

pricing:
  include_shipping: false

cache:
  path: ""
  ttl: 24h
  max_size: 512MiB
  max_response_size: 20MiB

network:
  requests_per_second: 1
  max_concurrent_http: 2
  max_concurrent_browser: 1
  retries: 3

browser:
  cdp_address: ""
  headed: false
  interactive_timeout: 5m

providers:
  bike-discount:
    page_size: 48

log:
  level: info
  file: ""
```

Flags override environment variables. Environment variables override the file. For example, `ECOM_MARKET_CURRENCY=EUR` sets `market.currency`.

Bike-Discount supports only `pricing.include_shipping: false`. It returns `invalid_provider_config` before a network request if this value is `true`.
Bike24 also requires `pricing.include_shipping: false` and does not accept provider-specific configuration values.
Tradeinn has the same price policy and does not accept provider-specific configuration values.
Wallapop also requires `pricing.include_shipping: false` and does not accept provider-specific configuration values.
BuscoCotxe has the same price policy and does not accept provider-specific configuration values.
YT Industries, Propain, and Canyon also require `pricing.include_shipping: false` and do not accept provider-specific configuration values.
XSPO has the same price policy and does not accept provider-specific configuration values.

## Hosted MCP

The yad2 deployment uses native Go Streamable HTTP at `https://commerce.pragmatico.ad/mcp`.
A client can call `list_providers` to discover the enabled Ecom providers
and `provider_help` to check each provider's capabilities. The catalog tools
accept a provider name and return Ecom's existing JSON envelope. The server
supports MCP 2026-07-28 and serves the `commerce-discovery` Skill to compatible clients.

The MCP uses the configured market when the provider supports it and selects
the provider's first declared option for unsupported country, language, or
currency values. All compiled providers are enabled by default except Bike24,
Bike-Discount, and Propain, which failed live checks with storefront access
restrictions or browser fallback errors. Set `ECOM_MCP_DISABLED_PROVIDERS` to
replace that list with comma-separated provider names. An empty value enables
all compiled providers. The yad2 Compose deployment also disables Wallapop
because its public search endpoint rejects requests from that host.

Cloudflare Access Managed OAuth handles sign-in. The Access application and
yad2 tunnel are managed in the `cloudflare-iac` repository. Set
`CF_ACCESS_TEAM`, `CF_ACCESS_AUD`, and `CF_ACCESS_EMAIL` in
`~/app/commerce-mcp/.env` on yad2 with mode `600`. Use the values from the
`commerce_mcp_access` Terraform output. Run `make deploy-mcp` to build and
restart the origin. An anonymous request to the public endpoint should receive
a `401` OAuth challenge before you connect the URL in an MCP client.

### Usage and traces

Run `make mcp-usage` for call counts, outcomes, and p95 latency by tool and provider
from the current container's retained logs. Set `MCP_USAGE_SINCE=24h` to change
the reporting window. Usage events contain no arguments, product responses, or token claims.

To export the same usage events and one span per tool call, set
`OTEL_EXPORTER_OTLP_ENDPOINT` to an OTLP/HTTP endpoint in the origin's `.env`.
Set `OTEL_EXPORTER_OTLP_HEADERS` if the endpoint requires authentication.
For Grafana Cloud, use the stack's OTLP endpoint and a token with
`logs:write` and `traces:write`. For ClickHouse, point Ecom at an OTLP/HTTP
collector configured with a ClickHouse exporter. Export is off when the endpoint
is unset. See the [OpenTelemetry Go exporter configuration](https://opentelemetry.io/docs/languages/go/exporters/)
and [Grafana Cloud access policies](https://grafana.com/docs/grafana-cloud/platform/security-and-account-management/security-and-access/authentication-and-permissions/access-policies/).

## Develop

Run the full repository check before you send a change:

```sh
make quality
```

The quality check runs the format check, linter, vet, full offline tests, focused
fixture and conformance tests, documentation example tests, race tests, and the
build. The standard suite does not access a live website and does not start a
browser. Tests read the checked-in fixtures but do not change them. Run
`make fmt` separately when you want to change source formatting.

`make build` writes `bin/ecom`. Providers are compiled by blank Go imports in `main.go`.
See [the provider author guide](docs/provider-author-guide.md) to create and test an external provider with only the public SDK.

## License

MIT
