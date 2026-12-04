# OpenEverest MCP server

A Go implementation of a Model Context Protocol (MCP) server for the
[OpenEverest API](https://github.com/openeverest/openeverest).

The first release is intentionally limited to a local stdio server with
read-only tools. OpenEverest remains the authorization authority: the MCP
server only exposes a safe subset of the API and forwards the caller's token
on every request.

## Install

Build the server with Go 1.25 or later:

```sh
go build -o openeverest-mcp ./cmd/openeverest-mcp
```

## Configure

Choose one of these credential modes:

```sh
# A bearer token that is already valid for OpenEverest.
export OPENEVEREST_ACCESS_TOKEN="..."

# Long-running mode. The server exchanges a refresh token as required.
export OPENEVEREST_REFRESH_TOKEN="..."

# Initial login mode. The resulting access/refresh pair is kept in memory.
export OPENEVEREST_USERNAME="alice"
export OPENEVEREST_PASSWORD="..."
```

Then set the OpenEverest API origin:

```sh
export OPENEVEREST_URL="https://everest.example.com"
```

`OPENEVEREST_URL` may end in `/v1`. `OPENEVEREST_ACCESS_TOKEN` can be combined
with a refresh token or username/password credentials so that an expiring JWT
can be renewed after a `401` response.

Optional settings:

```sh
export OPENEVEREST_REQUEST_TIMEOUT="30s"
```

Credentials are read from the process environment and are never accepted as
tool arguments. A refresh token is one-time and may be rotated by OpenEverest;
the replacement is retained only for the lifetime of the MCP process. Supply
username/password credentials when restart-safe unattended renewal is needed.

## Tools

The MVP registers only read-only tools:

- `clusters.list`, `clusters.get`
- `namespaces.list`
- `providers.list`, `providers.get`
- `instances.list`, `instances.get`
- `events.list`

Every tool has the MCP `readOnlyHint` annotation. API `401`, `403`, and other
errors are returned to the client as tool errors; response details that could
contain secrets are not copied into errors.

## Run with an MCP client

Configure the client to launch the binary over stdio. For example:

```json
{
  "mcpServers": {
    "openeverest": {
      "command": "/absolute/path/to/openeverest-mcp",
      "env": {
        "OPENEVEREST_URL": "https://everest.example.com",
        "OPENEVEREST_ACCESS_TOKEN": "..."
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
```
