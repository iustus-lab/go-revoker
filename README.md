Revoker
=======

Small Go service for revoking JWT tokens with [KrakenD](https://www.krakend.io/). To learn more about KrakenD's JWT revocation with bloom filters, check out their [documentation](https://www.krakend.io/docs/authorization/revoking-tokens/).

## Work In Progress

**This project is a work in progress and should not be considered complete, tested, functional or even remotely close to production ready.**

## Configuration

### Environment Variables

| Variable | Required | Description |
|----------|----------|-------------|
| `BLOOM_SERVER` | Yes (single-server mode) | Address of your KrakenD bloom filter RPC server |
| `BLOOM_MULTIPLE` | No | Set to `"true"` to enable multi-server mode |
| `KRAKEND_SERVICE_NAME` | Yes (multi-server mode) | DNS name prefix for discovering bloom servers via internal DNS |

### Single Server Mode (Default)

For local development or single-instance deployments, set the `BLOOM_SERVER` environment variable:

```bash
BLOOM_SERVER=localhost:1234
```

### Multi-Server Mode

For deployments with multiple KrakenD instances (e.g., on Fly.io), set `BLOOM_MULTIPLE` to `"true"` and provide the service name:

```bash
BLOOM_MULTIPLE=true
KRAKEND_SERVICE_NAME=krakend-gateway
```

In this mode, the service will:
- Perform DNS lookups using `<KRAKEND_SERVICE_NAME>.internal` to discover bloom server IPs
- Connect to all discovered IPv6 addresses on port 8020
- Periodically refresh the server list every 5 minutes

### Routes

The service maintains three (3) routes:

#### `/ (GET)`

The base route returns a 200 response to any GET request. This request exists primarily for health checks.

**Response:**

```json
{
  "status": 200,
  "message": "OK"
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
