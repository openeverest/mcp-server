# OpenEverest MCP server

A Go implementation of a Model Context Protocol (MCP) server for the
[OpenEverest API](https://github.com/openeverest/openeverest).

The server uses a local stdio transport and registers read-only tools by
default. OpenEverest remains the authorization authority: the MCP
server only exposes a safe subset of the API and forwards the caller's token
on every request.

## Install from source

Build the server with Go 1.25 or later:

```sh
go build -o openeverest-mcp ./cmd/openeverest-mcp
```

Tagged releases contain checksums and archives for Linux, macOS, and Windows
on amd64 and arm64. A multi-architecture image is published to
`ghcr.io/openeverest/mcp-server`.

## Configure

Choose one of these credential modes:

```sh
# A bearer token that is already valid for OpenEverest: an access token
# (JWT) or a personal access token.
export OPENEVEREST_TOKEN="..."

# Long-running mode. The server exchanges a refresh token as required.
export OPENEVEREST_REFRESH_TOKEN="..."

# Initial login mode. The resulting access/refresh pair is kept in memory.
export OPENEVEREST_USERNAME="alice"
export OPENEVEREST_PASSWORD="..."
```

Then set the OpenEverest API server's base URL:

```sh
export OPENEVEREST_URL="https://openeverest.example.com"
```

`OPENEVEREST_URL` may end in `/v1`. In a cluster, the in-cluster URL that
installers give extensions works as it is, for example
`http://openeverest-server.openeverest-system.svc:8080`. `OPENEVEREST_TOKEN`
can be combined with a refresh token or username/password credentials so that
an expiring JWT can be renewed after a `401` response.

`OPENEVEREST_URL`, `OPENEVEREST_TOKEN`, `OPENEVEREST_USERNAME` and
`OPENEVEREST_PASSWORD` are the names the `openeverest` CLI reads too, from
OpenEverest's shared
[environment variable vocabulary](https://github.com/openeverest/openeverest/blob/main/api/contract/ENVIRONMENT.md).
The other variables on this page are specific to the MCP server.

Earlier releases read the token from `OPENEVEREST_ACCESS_TOKEN`. The server
now refuses to start when that variable is set, so a configuration written for
an earlier release does not silently fall back to another credential: rename
it to `OPENEVEREST_TOKEN`.

Optional settings:

```sh
export OPENEVEREST_REQUEST_TIMEOUT="30s"
```

Mutating tools are controlled by `OPENEVEREST_PERMISSION_CEILING`. It defaults
to `read`. The cumulative values are:

- `read`: list and get existing OpenEverest resources
- `operate`: create or update instances and create backups
- `restore`: additionally create restores
- `configuration`: additionally create or update backup storages and
  monitoring destinations
- `destructive`: additionally delete instances, backups, restores, backup
  storages, and monitoring destinations
- `admin`: reserved for a future explicitly permissioned plugin escape hatch

For example:

```sh
export OPENEVEREST_PERMISSION_CEILING="operate"
```

The ceiling only narrows the catalog. A permitted MCP call can still fail with
`403` when the bearer identity lacks the corresponding OpenEverest RBAC
permission. Mutation tools use JSON object `body` inputs and expose
`destructiveHint` and `idempotentHint` annotations.

Credentials are read from the process environment and are never accepted as
tool arguments. A refresh token is one-time and may be rotated by OpenEverest;
the replacement is retained only for the lifetime of the MCP process. Supply
username/password credentials when restart-safe unattended renewal is needed.

## Tools

Read-only tools:

- `clusters.list`, `clusters.get`
- `namespaces.list`
- `providers.list`, `providers.get`
- `instances.list`, `instances.get`
- `events.list`
- `plugins.discover`

Optional mutation tools include:

- `instances.create`, `instances.update`, `instances.delete`
- `backups.create`, `backups.delete`
- `restores.create`, `restores.delete`
- `backup_storages.create`, `backup_storages.update`, `backup_storages.delete`
- `monitoring_destinations.create`, `monitoring_destinations.update`,
  `monitoring_destinations.delete`

All read tools have the MCP `readOnlyHint` annotation. API `401`, `403`, and
other errors are returned to the client as tool errors; response details that
could contain secrets are not copied into errors.

## Plugin tools

Call `plugins.discover` with a cluster name to load MCP capabilities from
enabled, visible plugins. A plugin advertises a manifest at
`/mcp/manifest.json` on its backend. Discovered tools are namespaced as
`plugin.<cluster>.<plugin>.<operation>`.

Discovery and every subsequent tool call recheck plugin visibility and ask
OpenEverest whether the caller may use the plugin, with a `usePlugin`
self-access review item (`plugins:use` on `<cluster>/<plugin>`). An
OpenEverest without self-access reviews is asked `GET /permissions` instead.
Plugins OpenEverest denies are listed as `skippedByRbac`, and plugins it could
not answer for as `skippedUnanswered`, with the reason. Refreshing discovery
removes tools from plugins that are disabled, hidden, or no longer advertise a
manifest.
Plugin operations above the configured permission ceiling are skipped.

See [the plugin manifest contract](docs/plugin-manifest.md) for the versioned
format. Its version, `v1alpha1`, is experimental and may change after
OpenEverest 2.0.0; a later release may accept `v1` alongside it.

## Run with an MCP client

Configure the client to launch the binary over stdio. For example:

```json
{
  "mcpServers": {
    "openeverest": {
      "command": "/absolute/path/to/openeverest-mcp",
      "env": {
        "OPENEVEREST_URL": "https://openeverest.example.com",
        "OPENEVEREST_TOKEN": "..."
      }
    }
  }
}
```

HTTP transport and multi-user credential isolation are intentionally not part
of the MVP. They are tracked separately in issues
[#4](https://github.com/openeverest/mcp-server/issues/4) and
[#5](https://github.com/openeverest/mcp-server/issues/5).

## Development

```sh
make test
make build
make verify
make release-dist VERSION=dev
```
