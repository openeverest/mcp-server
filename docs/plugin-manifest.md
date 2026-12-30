# Plugin MCP manifest

An OpenEverest backend plugin can contribute typed MCP tools without changing
the MCP server release. Publish the following JSON document at
`/mcp/manifest.json` on the plugin backend:

```json
{
  "version": "v1alpha1",
  "tools": [
    {
      "name": "lookup",
      "description": "Lookup an object",
      "permission": "read",
      "method": "GET",
      "path": "/objects/{name}",
      "pathParams": ["name"],
      "queryParams": ["limit"],
      "inputSchema": {
        "type": "object",
        "properties": {
          "name": {"type": "string"},
          "limit": {"type": "integer", "minimum": 1, "maximum": 100}
        },
        "required": ["name"],
        "additionalProperties": false
      }
    }
  ]
}
```

The manifest is reached through the existing OpenEverest plugin proxy. The
proxy base and cluster are not repeated in operation paths.

## Version

`v1alpha1` is experimental. The format may change after OpenEverest 2.0.0,
so a plugin that publishes it may need updating for a later MCP server
release. A later release may accept a stable `v1` alongside `v1alpha1`.
This server accepts only `v1alpha1` and rejects a manifest with any other
version, naming the version it accepts.

## Fields

- `version`: `v1alpha1`, the only version accepted today (see
  [Version](#version)).
- `name`: a unique operation name for this plugin.
- `description`: the text exposed to MCP clients.
- `permission`: one of `read`, `operate`, `restore`, `configuration`,
  `destructive`, or `admin`.
- `method`: `GET`, `POST`, `PUT`, `PATCH`, or `DELETE`.
- `path`: an absolute path relative to the plugin backend. It may contain
  `{field}` placeholders declared in `pathParams`.
- `pathParams`: argument fields substituted into escaped path segments.
- `queryParams`: argument fields copied into query parameters when present.
- `bodyField`: the argument field forwarded as the JSON request body.
- `inputSchema`: a draft-07 or draft 2020-12 JSON Schema. Remote `$ref`
  loading is not permitted.
- `destructive`: sets the MCP `destructiveHint`.
- `idempotent`: sets the MCP `idempotentHint`.

Plugins must not publish absolute URLs, query strings, fragments, parent
traversal, undeclared path parameters, duplicate tool names, or unsupported
methods. Invalid manifests are rejected as a unit.

Discovery registers only plugins visible through the OpenEverest plugin list
that OpenEverest allows the caller to use, as a `usePlugin` self-access review
answers. It rechecks those conditions for every tool call, so upstream RBAC
revocation, or a review OpenEverest cannot answer, fails closed. The manifest
permission controls catalog visibility but does not grant OpenEverest
permissions.
