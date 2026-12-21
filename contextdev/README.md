# Context.dev web search for Go applications

Use this [Context.dev](https://docs.context.dev/api-reference/web-scraping/search)
adapter when a caller has explicitly chosen to send a public query to a hosted
search index. It implements OpenSERP's `core.SearchEngine` interface. It is
available as a library only. Building the package leaves the server, CLI,
fallback lists and grouped searches unchanged.

## Try it offline

From the OpenSERP root, run the local HTTPS test with a simulated API response.

```sh
go test -count=1 -run '^TestSearch$' -v ./contextdev
```

The test covers the request body, optional bearer authentication, limits,
links and one-based result ranks. Run `go test ./contextdev` for additional
error, cancellation and unsupported-option tests.

## Run the example

From the repository root, run `go run ./contextdev/example` for instructions.
To send one public query ("Go documentation") and print up to three source
titles and URLs, select Context.dev explicitly.

```sh
go run ./contextdev/example contextdev
```

This command ignores any configured API key. [Keyless search](https://docs.context.dev/keyless)
is unbilled, rate limited and restricted to web searches with up to ten results.
The service may refuse anonymous access. The example never retries with a key.

For authenticated search, set `CONTEXTDEV_API_KEY` in your environment and
opt in with the following command. It may consume credits and exits before
sending a request if the key is missing or empty.

```sh
go run ./contextdev/example contextdev --with-key
```

## Use the engine

```go
var engine core.SearchEngine = contextdev.New("")
rows, err := engine.Search(ctx, core.Query{Text: "Go documentation", Limit: 3})
```

The query, result limit and web index go to `https://api.context.dev/v1/search`.
Avoid sensitive search terms. A configured key is sent only in the authorization
header. Keyed requests may consume credits. If no key is supplied, the engine attempts
anonymous access, which the service may deny. The engine never retries with a
different key or provider. It does not fetch result pages or follow redirects.
The result filter drops URLs containing user information and obvious local
destinations. It performs no DNS checks. Treat returned links as untrusted
and apply your own network policy before following them.

To run one live search, first configure `CONTEXTDEV_API_KEY` in your environment.
The following test prints up to three numbered sources.

```sh
OPENSERP_INTEGRATION_TESTS=1 OPENSERP_CONTEXTDEV_LIVE=1 \
  go test -count=1 -tags=integration -run '^TestLiveContextDev$' -v ./contextdev
```

## Scope

Use only `Text` (1–500 characters) and `Limit` (default 10, maximum 10
without a key or 100 with one). The engine rejects extra query options,
including request-scoped proxy settings, before dispatch. It uses Go's
standard HTTPS transport and environment proxy settings. The request timeout
is 15 seconds and the response limit is 2 MiB. The limiter exposed through
`GetRateLimiter` is for the caller to apply before repeated searches.
