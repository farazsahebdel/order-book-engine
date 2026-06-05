# Order Book Engine (Go)

Production-style **limit order book (LOB)** matcher in Go, structured with clean/hexagonal architecture. Built in public as a portfolio project with small, reviewable commits per phase.

## Status

| Phase | Scope | Status |
|-------|--------|--------|
| **1** | Domain models, price-level tree, matching engine, tests/fuzz | In progress |
| 2 | Config, use cases, HTTP (Gin) | Planned |
| 3 | Postgres snapshots, graceful shutdown | Planned |
| 4 | WebSocket hub with backpressure | Planned |
| 5 | RabbitMQ v2 prep, Redis, Docker Compose | Planned |

### Phase 1 progress

- [x] **Step 1** — `internal/domain/models`: fixed-point types, `Order`, `Limit` FIFO, `Trade`
- [ ] Step 2 — Domain errors
- [ ] Step 3 — Balanced search tree (`pricelevels`)
- [ ] Step 4 — Ports (interfaces)
- [ ] Step 5–7 — `OrderBook` matching, invariants, benchmarks, fuzz

## Design highlights

- **Fixed-point** `int64` prices/quantities (8 decimal places) — no `float64` in matching
- **`uint64` IDs** on the hot path; strings only at the HTTP boundary (Phase 2)
- **FIFO** per price level via intrusive doubly-linked lists
- **Map + balanced tree** for price levels (Phase 1 step 3+)
- **Single-writer engine** goroutine (Phase 2+); domain matching stays pure (no I/O, no `context`)

See [implementation_plan.md](./implementation_plan.md) for the full architecture (copy from planning repo if not present).

## Requirements

- Go 1.22+

## Run tests (Phase 1)

```bash
go test -v ./internal/domain/...
```

## License

MIT (add `LICENSE` when you publish)
