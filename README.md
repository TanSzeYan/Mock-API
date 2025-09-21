# Mock API & Validation Service

A lightweight Go service for mocking third-party APIs, switching between predefined states, validating expectations, and notifying external tools via webhooks.

## Features
- RESTful endpoints to configure mock services and toggle their states.
- In-memory storage of service definitions (no external database required).
- Customizable responses with per-state status codes, headers, and bodies.
- Validation endpoint to inspect the currently active state.
- Optional webhook notifications when a state changes.

## Prerequisites
- Go 1.21 or newer

## Run the service
```bash
go run main.go
```

Set a custom port with the `PORT` environment variable:
```bash
PORT=9090 go run main.go
```

## API reference

### Configure or update a mock service
`PUT /mock/{service}`

```bash
curl -X PUT http://localhost:8787/mock/payments \
  -H 'Content-Type: application/json' \
  -d '{
        "default_state": "success",
        "webhook_url": "https://example.com/webhooks/mock",
        "states": {
          "success": {
            "statusCode": 200,
            "headers": {"Content-Type": "application/json"},
            "body": {"paymentId": "123", "status": "confirmed"}
          },
          "failure": {
            "statusCode": 500,
            "body": {"error": "upstream failure"}
          },
          "pending": {
            "statusCode": 202,
            "body": {"status": "pending"}
          }
        }
      }'
```

### Switch the active state
`POST /mock/{service}/state`

```bash
curl -X POST http://localhost:8787/mock/payments/state \
  -H 'Content-Type: application/json' \
  -d '{"state": "failure"}'
```

### Retrieve the mock response
`GET /mock/{service}`

```bash
curl http://localhost:8787/mock/payments
```

The response mirrors the currently active state (status code, headers, and body).

### Validate the current configuration
`GET /validate/{service}`

```bash
curl http://localhost:8787/validate/payments
```

Returns metadata including the active state, default state, available states, and configured webhook URL.

## Webhooks
When a state change is requested and succeeds, the service POSTs a JSON payload to the configured `webhook_url`:

```json
{
  "service": "payments",
  "state": "failure"
}
```

Webhook delivery happens asynchronously; failures are logged but do not block the API response.

## Development notes
- All data is stored in-memory. Restarting the process clears all configured services.
- The service uses the [Chi](https://github.com/go-chi/chi) router and standard library HTTP server with sensible defaults.
