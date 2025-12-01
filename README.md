Revoker
=======

Small Go service for revoking JWT tokens with [KrakenD](https://www.krakend.io/). To learn more about KrakenD's JWT revocation with bloom filters, check out their [documentation](https://www.krakend.io/docs/authorization/revoking-tokens/).

## Work In Progress

**This project is a work in progress and should not be considered complete, tested, functional or even remotely close to production ready.**

## Configuration

Revoker supports two discovery modes for finding bloom filter servers: **static** and **dns**.

### Environment Variables

#### General

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `PORT` | No | `8080` | Port the server listens on |
| `BLOOM_DISCOVERY` | No | `static` | Discovery mode: `static` or `dns` |

#### Static Discovery Mode

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `BLOOM_SERVERS` | Yes | - | Comma-separated list of bloom server addresses (e.g., `server1:8020,server2:8020`) |

#### DNS Discovery Mode

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `BLOOM_DNS_NAME` | Yes | - | DNS name to lookup for bloom server IPs (e.g., `krakend-gateway.internal`) |
| `BLOOM_DNS_PORT` | No | `8020` | Port to connect to on discovered servers |

### Static Discovery Mode (Default)

For local development or when you have a fixed list of bloom servers:

```bash
# Single server
BLOOM_SERVERS=localhost:8020

# Multiple servers
BLOOM_SERVERS=server1:8020,server2:8020,server3:8020
```

### DNS Discovery Mode

For dynamic environments where bloom servers are discovered via DNS (e.g., Fly.io, Kubernetes):

```bash
BLOOM_DISCOVERY=dns
BLOOM_DNS_NAME=krakend-gateway.internal
BLOOM_DNS_PORT=8020
```

In this mode, the service will:
- Perform DNS lookups on `BLOOM_DNS_NAME` to discover bloom server IPs
- Connect to all discovered addresses (both IPv4 and IPv6) on `BLOOM_DNS_PORT`
- Periodically refresh the server list every 5 minutes

#### Example: Fly.io

```bash
BLOOM_DISCOVERY=dns
BLOOM_DNS_NAME=krakend-gateway.internal
```

#### Example: Kubernetes

```bash
BLOOM_DISCOVERY=dns
BLOOM_DNS_NAME=krakend-bloom.default.svc.cluster.local
```

### Extending Discovery

The discovery system is designed to be extensible. New discovery providers can be added by implementing the `BloomServerDiscovery` interface:

```go
type BloomServerDiscovery interface {
    Discover() ([]string, error)
    SupportsRefresh() bool
}
```

### Routes

The service maintains four (4) routes:

#### `/ (GET)`

The base route returns a 200 response to any GET request. This is a simple liveness check.

**Response:**

```json
{
  "status": 200,
  "message": "OK"
}
```

#### `/_health (GET)`

The health route performs a deep health check by verifying connectivity to at least one bloom server.

**Response (healthy):**

```json
{
  "status": 200,
  "message": "healthy"
}
```

**Response (unhealthy - no servers configured):**

```json
{
  "status": 503,
  "message": "no bloom servers available"
}
```

**Response (unhealthy - servers unreachable):**

```json
{
  "status": 503,
  "message": "bloom servers unreachable"
}
```

#### `/add (POST)`

The add route is the primary service route, it allows you to add revocations to the bloom filter.

**Payload:**

```json
{
  "key": "key",
  "subject": "subject"
}
```

`key`: Any JWT claim you've configured in your bloom filter config's `token_key` property (refer to the [documentation](https://www.krakend.io/docs/authorization/revoking-tokens/) for more details).

`subject`: The data associated to the key.

**Response:**

```json
{
  "status": 201,
  "message": "Added"
}
```


#### `/check (POST)`

The check route allows you to check if a revocation exists in the bloom filter.

**Payload:**

```json
{
  "key": "key",
  "subject": "subject"
}
```

`key`: Any JWT claim you've configured in your bloom filter config's `token_key` property (refer to the [documentation](https://www.krakend.io/docs/authorization/revoking-tokens/) for more details).

`subject`: The data associated to the key.

**Response:**

```json
{
    "status": 200,
    "subject": "key-subject",
    "exists": true
}
```
