# XSPO fixtures

Captured anonymously over HTTP on 2026-11-09 from `www.xspo.de`, DE/de/EUR.

| File | Source |
| --- | --- |
| `home.html` | `GET /`, reduced to the entry module script |
| `entry.js` | Entry bundle's public Frontic server declaration, with a synthetic target hostname |
| `search.json` | `POST /frontic/listing/product/search`, search `atomic`, page 1 |
| `second.json` | Same search, page 2 |
| `last.json` | Same search, page 17 |
| `empty.json` | Same endpoint, search `zzzxspo987654nomatch`, page 1 |

JSON requests use `limit: 12`, `param: {}`, `fs-domain: www.xspo.de`, and the
public `fs-target-url` published by the entry bundle. No cookies or access keys
were sent. Search fixtures retain source paging metadata, product IDs, names,
links, brand labels, one cover image, listing prices, and active variant prices.
Unconsumed product and filter fields were removed. Price integers and other
retained source values were not changed. Synthetic variant-price differences
and malformed data are constructed in tests, not presented as captured values.

Tests are offline and never modify fixtures. See the
[discovery notes](../../../docs/providers/xspo-research.md).
