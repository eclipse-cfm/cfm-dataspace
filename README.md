<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/logo/cfm-dataspace-logo-reversed.svg">
  <source media="(prefers-color-scheme: light)" srcset="./docs/logo/cfm-dataspace-logo.svg">
  <img alt="CFM Dataspace logo" src="./docs/logo/cfm-dataspace-logo.svg" width="200">
</picture>

# cfm-dataspace

The CFM Dataspace repo contains dataspace-specific resources, such as the Tenant Manager and specific agent
implementations for the Component Fabric Manager.

These components were moved here from [eclipse-cfm/cfm](https://github.com/eclipse-cfm/cfm) after its
`v0.0.10` release. They build on the generic engine (Provision Manager, `common`, `assembly`) published as the Go
module `github.com/eclipse-cfm/cfm`.

## Layout

| Path | Contents |
|---|---|
| `tmanager/` | Tenant Manager |
| `agent/orchestration/` | orchestration agents (EDC-V, IdentityHub, registration, onboarding, JWTlet, Siglet, Certo) |
| `agent/lifecycle/` | lifecycle agents (key management) |
| `agent/common/` | clients and the VPA adapter shared by the agents |
| `dataspace/` | dataspace model shared by the Tenant Manager and the agents (was `common/dataspace` in `cfm`) |
| `e2e/` | end-to-end tests running the Provision Manager, the Tenant Manager and a test agent |
| `docker/` | Dockerfiles for the Tenant Manager and the agents |

## Migrating from `github.com/eclipse-cfm/cfm`

| Old import path | New import path |
|---|---|
| `github.com/eclipse-cfm/cfm/tmanager/...` | `github.com/eclipse-cfm/cfm-dataspace/tmanager/...` |
| `github.com/eclipse-cfm/cfm/agent/...` | `github.com/eclipse-cfm/cfm-dataspace/agent/...` |
| `github.com/eclipse-cfm/cfm/common/dataspace` | `github.com/eclipse-cfm/cfm-dataspace/dataspace` |

All other `github.com/eclipse-cfm/cfm/...` packages are unchanged.

## Configuration

The Tenant Manager serves its API with the HTTP server and the query endpoints of `cfm`, which documents them. Agents use
the same server for their health endpoints when `httpPort` is set.

- [The HTTP server](https://github.com/eclipse-cfm/cfm/blob/main/docs/developer/http-server.md): timeouts, limits and
  TLS. The keys are relative to the prefix of the component, so `http.tls.cert` is `TM_HTTP_TLS_CERT` for the Tenant
  Manager, whose `httpPort` defaults to `8080`.
- [Query limits and paging](https://github.com/eclipse-cfm/cfm/blob/main/docs/developer/architecture/query/cfm.query.language.md#paging):
  `tenants/query` and `participant-profiles/query` return at most 100 entities unless the request sets `limit` (up to
  10000), and only return the `X-Total-Count` header if it sets `"count": true`. An `offset` or `limit` out of range is
  answered with `400`.

## Building and testing

```sh
make build
make test   # needs Docker for the Postgres and NATS test containers
make lint
```

To work on `cfm` and `cfm-dataspace` together, use a Go workspace (`go.work` is gitignored):

```sh
go work init . ../cfm
```
