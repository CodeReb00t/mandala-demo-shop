# sutra-demo-shop

A small online shop made of three Go microservices, fully instrumented with OpenTelemetry and
shipped with a complete local observability stack. It's the demo production system for
Sutra's healer service.

```mermaid
flowchart LR
    LG[loadgen] --> O[orders :8081]
    O --> I[inventory :8083]
    O --> P[payments :8082]
    O & I & P -->|OTLP| C[OTel Collector]
    C --> T[Tempo] & L[Loki] & PR[Prometheus]
    C --> H[HyperDX :8080]
    PR --> AM[Alertmanager]
    G[Grafana :3000] --> T & L & PR
```

| Service | Does |
|---|---|
| **orders** | Takes orders: prices them, reserves stock, applies coupons, charges the card |
| **inventory** | Product prices and stock |
| **payments** | Fake payment processor (`tok_declined` is always declined) |
| **loadgen** | Simulated shoppers |

## Quickstart (5 minutes)

Requirements: Docker with Compose v2.

```sh
docker compose up -d --build
```

Then open (ports bind to IPv4 loopback, so use `127.0.0.1` if `localhost` doesn't load):

| What | URL |
|---|---|
| HyperDX: search logs, traces and metrics in one place | http://127.0.0.1:8080 |
| Grafana: dashboard "Shop overview", plus Explore for traces and logs | http://127.0.0.1:3000 |
| Prometheus: metrics and alert rules | http://127.0.0.1:9090 |
| Alertmanager | http://127.0.0.1:9093 |

HyperDX asks you to create a local account on the first visit. The collector sends HyperDX every
signal with the ingestion key `HYPERDX_INGESTION_KEY` (default `local-demo-key`; HyperDX's OTLP
port is not published outside Docker). Set your own in a `.env` file if you like.

`loadgen` starts sending normal traffic straight away. Place an order yourself:

```sh
curl -s localhost:8081/orders -H 'Content-Type: application/json' -d '{
  "customer_id": "cust_0001",
  "items": [{"sku": "TEA-ASSAM-250", "qty": 2}],
  "coupon": "WELCOME10",
  "card_token": "tok_visa"
}'
```

Stop everything with `docker compose down` (add `-v` to delete stored traces and the HyperDX data,
including your HyperDX account).

## Traffic scenarios

```sh
go run ./loadgen -scenario normal  -rps 5      # everyday shoppers (what compose runs)
go run ./loadgen -scenario coupons -rps 4      # a marketing email: lots of coupon codes
go run ./loadgen -scenario sale    -rps 4      # weekend sale: discounted sale items
go run ./loadgen -scenario rush                # limited sneaker drop: 100 buyers at once
```

Add `-duration 2m` to stop automatically.

## Alerts

Prometheus alert rules live in [deploy/alerts.yaml](deploy/alerts.yaml). Alertmanager sends
alerts as webhooks to `HEALER_WEBHOOK_URL` (default `http://host.docker.internal:8090/alerts`):

```sh
HEALER_WEBHOOK_URL=http://host.docker.internal:9999/hook docker compose up -d
```

## Telemetry

- **Traces:** one order is one trace across all three services (W3C trace context over HTTP).
- **Logs:** `log/slog` through the OpenTelemetry bridge. Every log line carries `trace_id` and
  `span_id`, so Grafana and HyperDX link logs to traces in both directions.
- **Metrics:** HTTP server/client metrics, plus `orders_total{status}`, `charges_total{result,reason}`
  and `inventory_stock{sku}`.
- **Version:** each service reports `service.version` = the git commit it was built from.

## Development

```sh
go test ./...
go vet ./...
go run ./inventory & go run ./payments & go run ./orders   # without Docker; telemetry export fails quietly
```

## License

[Apache License 2.0](LICENSE)
