# Application integration tests

These tests start the application in a separate process and exercise its real
HTTP API using temporary configuration, SQLite databases, and data directories.
They verify that routing, middleware, services, and persistence work together.
The server listens on a local ephemeral port; no running Answer instance or
external database is required.

Run this suite from the repository root:

```sh
go test ./tests/integration -count=1
```

The suite is also included in `go test ./...`. `make test` runs only the
repository tests in `internal/repo/repo_test`.

`TestPersonalAccessTokenHTTPWorkflow` covers the personal access token lifecycle,
scoped access to questions, answers and votes, ownership checks, and the site
security switch. `TestPATHTTPServerProcess` is its subprocess entry point.

Keep repository tests in `internal/repo/repo_test` and unit tests beside their
implementation. Put tests here when they need the running application's HTTP
API across multiple layers.
