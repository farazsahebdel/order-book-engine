# Implementation Plan - Production-Grade Event-Driven Order Book Engine (Clean Architecture)

---

## Architectural & Concurrency Design Decisions

### 1. Fixed-Point Price & Quantity Representation
All prices and quantities use `int64` fixed-point representation:
* `PricePrecision = 8` decimal places (1_00000000 = 1.00000000)
* `QtyPrecision = 8` decimal places (1_00000000 = 1.00000000)
* Headroom: `int64` max = 9,223,372,036,854,775,807.

### 2. High-Performance Key Types (`uint64`)
All identifiers (`OrderID`, `ClientID`, `TradeID`) are `uint64` internally:
* Eliminates string heap allocations and GC pressure in the hot path.
* `map[uint64]*Order` for O(1) cancel lookups.
* Human-readable string IDs are mapped at the HTTP DTO boundary only.
* **`ClientID` clarification**: `ClientID` is a single `uint64` field on `Order` identifying the owning account/client. It is used for Self-Trade Prevention. `ClientOrderID` is a separate gateway-level concept (external idempotency key mapped to `uint64` at the DTO boundary).

### 3. Price Level Sorting (Pure In-Repo Balanced Search Tree)
Active price levels are tracked using a **Balanced Search Tree** (Red-Black Tree or AVL Tree):
* Guarantees O(log N) insertions, lookups, and deletions of price levels.
* No slice-shifting memory overhead.
* **Decision**: Pure in-repo implementation in `internal/domain/pricelevels/` — no external dependency. This keeps `domain/` free of third-party imports, simplifies fuzzing invariants, and avoids review churn over dependency choice.

**Dual-Structure Sync Invariant**: `bids`/`asks` maps and `bidPrices`/`askPrices` trees must stay in perfect sync. Every key in the tree must have a non-empty `Limit` in the map, and every map key must appear in the tree. Phase 1 tests verify this.

### 4. Single-Writer Engine Goroutine (Correctness Contract)
The order book is only correct with **exactly one goroutine** mutating each `OrderBook`:
* No mutex on the book in the hot path.
* HTTP/WS handlers only enqueue commands into a channel and await a reply.
* The `domain/services/orderbook.go` matching loop is **pure**: no `context.Context`, no I/O, no port calls. It receives an order, returns trades.
* The `usecase/engine/process.go` orchestrator wraps it with ports and context awareness.

### 5. Multi-Symbol Engine Topology
* The engine maintains a `map[uint32]*OrderBook` — one `OrderBook` instance per trading pair, with symbols interned to `uint32` at startup via a `SymbolRegistry` (see Phase 2).
* **One engine goroutine owns the entire map**, consuming from a single command channel. Symbol is resolved once to a book pointer at the top of the processing loop; no repeated string compares inside `Match`.
* **Head-of-line blocking (accepted v1 risk)**: One channel for all symbols means a burst on symbol A delays symbol B. Acceptable for v1; v2 upgrades to per-symbol channels with per-symbol goroutines.
* Snapshot serializes the full map (all books + per-symbol `LastAppliedSequence`).

### 6. Request/Reply Over Channels (CommandEnvelope)
Handlers enqueue commands and block on a reply using a minimal envelope contract:
```go
type CommandEnvelope struct {
    Cmd     EngineCommand
    ReplyCh chan Result // buffered 1
}
```
* Reply timeout aligns with HTTP `ctx` via select-guard.
* If the engine goroutine dies mid-wait, the handler receives `ctx.Done()` and returns 503.
* No double-placement risk: `ClientOrderID` dedup in the gateway usecase prevents re-enqueue.

### 7. Durability Modes (v1 vs v2)

| Mode | Command Ingress | Durability | ACK Model |
|------|-----------------|------------|-----------|
| **v1 (in-process)** | Go channel (CommandEnvelope) | Periodic Postgres snapshot; replay from in-memory event buffer + snapshot on recovery | No RabbitMQ; backpressure via bounded channel + buffer limits |
| **v2 (distributed)** | RabbitMQ durable queues | Deferred ACK after Postgres snapshot commits; consumer prefetch via `ch.Qos(prefetchCount, 0, false)` | Messages stay unacknowledged until snapshot transaction succeeds |

**v1 Recovery**: Load snapshot from Postgres, replay buffered events per symbol after each symbol's `LastAppliedSequence`. Events not yet snapshotted are lost (RPO = snapshot interval N seconds).

**v2 Recovery**: Load snapshot from Postgres, consume unacknowledged messages from RabbitMQ, filter by symbol, compare against that symbol's `LastAppliedSequence` watermark. Zero data loss (at-least-once + idempotent sequence check).

### 8. Sequencing & Idempotency
Per-symbol monotonic sequence numbers assigned at the gateway:
```go
type EngineCommand struct {
    Symbol   uint32
    Sequence uint64 // monotonically increasing per symbol
    Type     CommandType
    // ... payload
}

type EngineState struct {
    Books               map[uint32]*OrderBook
    LastAppliedSequence map[uint32]uint64 // per symbol
}
```
* Engine applies commands in sequence order per symbol.
* Snapshot stores per-symbol `LastAppliedSequence`.
* Duplicate detection:
  ```go
  if cmd.Sequence <= state.LastAppliedSequence[cmd.Symbol] {
      return // already processed
  }
  ```
* **Sequence gap tolerance**: Gateway may skip sequence numbers on validation failure (e.g., invalid price rejected before enqueue). Engine only requires `Sequence > LastAppliedSequence[symbol]`, not `Sequence == LastApplied + 1`.

**ClientOrderID Idempotency Store (Phase 2)**:
* Bounded in-memory map: `ClientOrderID → {Sequence, Result}`.
* TTL = max(snapshot interval, client retry window) — prevents unbounded growth.
* Re-submitting a place request with an already-seen `ClientOrderID` returns the existing result without re-enqueuing.

### 9. Bounded Snapshot Buffer & Backpressure
* **Max buffer size**: When buffered events exceed a configurable threshold, force an immediate snapshot flush.
* **Channel backpressure (v1)**: Full command channel → select-guarded send returns context timeout (429/503).
* **Metrics**: `snapshot_lag_seconds`, `buffered_events_count`, `snapshot_duration_ms` — stub no-op metric interfaces in Phase 3 snapshot loop so hooks are in place before Phase 5 telemetry.

### 10. Self-Trade Prevention (STP)
* **Default policy: Cancel-Taker (entire order)** — on the first self-cross (incoming taker would match against a resting order from the same `ClientID`), the **entire taker order** is rejected immediately. No partial fills against other makers before the self-cross are unwound; matching simply stops and the taker is dropped.
* Domain returns `ErrSelfTradePrevented` so the API can report it clearly.
* STP can be toggled off per symbol in config (some internal matchers allow self-trade).
* Phase 1 test: place maker from client A, place taker from client A at crossing price → zero trades, maker untouched, taker not resting.

### 11. Market Order Behavior & Crossed Book Rules
* **Market orders**: Walk price levels from best to worst until quantity is fully filled or the book is empty. Unfilled remainder is dropped (not rested).
* **Max slippage (optional)**: Fixed-point `MaxSlippagePrice` field. If the next fill price exceeds this limit, matching stops and remainder is cancelled.
* **Crossed book invariant**: "No resting crossed state after any operation completes" — `bestBid < bestAsk` when the engine is idle between commands. During matching, the book transiently crosses as fills execute.
* **API response for partial market fills**: The command `Result` includes `filledQty` vs `requestedQty` so HTTP DTOs clearly communicate partial execution. `Trade` struct remains a pure fill record: `{Price, Qty, BuyOrderID, SellOrderID, ...}` — no partial fill metadata on individual trades.

### 12. Complexity Claims (Corrected)
* **Cancel by OrderID**: O(1) — map lookup + doubly-linked list pointer removal.
* **Price level insert/delete**: O(log N) — balanced search tree.
* **Match at best price**: O(log N) tree lookup + O(F) fills at that level.
* **Enqueue order to level**: O(1) — linked list tail append.

### 13. Snapshot Payload Shape
Serialized as a versioned binary blob:
* Version byte (for future migration).
* Per-symbol: sorted price levels, each with its ordered list of resting orders.
* Per-symbol `LastAppliedSequence` map (`map[uint32]uint64`).
* Recovery tests validate round-trip: snapshot → deserialize → re-serialize → byte-equal.

### 14. Error Domain Clarity
* `ErrDuplicateOrderID` — engine-level: an order with this `uint64` ID already rests in the book.
* `ErrDuplicateClientOrderID` — gateway-level: a `ClientOrderID` has already been processed (idempotency rejection).
* Both are distinct errors with distinct handling paths.

### 15. Domain Model & LOB Coupling
`Order` carries `prev`/`next` pointers and a parent `Limit` pointer — this couples the entity to the book implementation. Accepted for a performance-first v1. If alternate matchers are needed later, introduce an internal `bookNode` wrapper and keep `Order` as an immutable fact record. Not blocking for v1.

---

## Non-Goals (v1)

- Balance / account management
- Risk engine or margin checks
- Global order sequencer (single gateway assumed)
- Event sourcing / WAL (memory-first snapshot model used)
- L2/L3 market data feeds
- Multi-region or multi-primary deployment
- Consistent hash hotspot rebalancing
- Full exchange UI or trading terminal

---

## Modular Project Layout

```
order-book-engine/
├── cmd/
│   ├── app/                      # Monolith entry point (gateway + engine in-process)
│   │   └── main.go
│   └── redis-updater/            # Optional Redis depth cache sync worker
│       └── main.go
├── internal/
│   ├── app/                      # Bootstrap and DI logic implementing Runner interface
│   │   ├── runner.go             # Runner interface definition
│   │   ├── app.go                # Monolith wiring (gateway + engine + snapshot goroutines)
│   │   └── updater.go            # Redis worker wiring
│   ├── config/                   # Centralized configuration loaders (nested structs)
│   │   └── config.go
│   ├── domain/                   # Enterprise business logic (no external deps)
│   │   ├── models/               # Order, Trade, Side, OrderType (uint64 IDs, int64 price/qty)
│   │   │   └── models.go
│   │   ├── services/             # Core matching: pure functions, no I/O, no context
│   │   │   ├── orderbook.go
│   │   │   └── orderbook_test.go
│   │   ├── pricelevels/          # Pure in-repo balanced search tree
│   │   │   └── tree.go
│   │   ├── errors/               # Domain-specific rich error types
│   │   │   └── errors.go
│   │   └── ports/                # Interfaces split by concern
│   │       ├── repository.go     # TradeRepository, SnapshotRepository
│   │       ├── queue.go          # CommandBus interface (channel in v1, Rabbit in v2)
│   │       └── cache.go
│   ├── usecase/                  # Application command handlers
│   │   ├── order/                # API-facing: validates DTO, builds EngineCommand
│   │   │   ├── commands.go       # PlaceOrderCommand, CancelOrderCommand (API-level)
│   │   │   ├── place_order.go
│   │   │   └── cancel_order.go
│   │   ├── engine/               # Engine-facing: processes EngineCommand against OrderBook
│   │   │   ├── commands.go       # EngineCommand (Place/Cancel variants), CommandEnvelope, Result
│   │   │   └── process.go        # Orchestrates ports + calls domain OrderBook
│   │   └── trade/                # Trade persistence
│   │       ├── commands.go
│   │       └── persist_trade.go
│   ├── infrastructure/           # Infrastructure adapters
│   │   ├── database/             # PostgreSQL adapter (pgx)
│   │   │   └── postgres.go
│   │   ├── cache/                # Redis adapter
│   │   │   └── redis.go
│   │   └── messaging/            # CommandBus implementations
│   │       ├── channel/          # v1: in-process Go channel adapter
│   │       │   └── command_bus.go
│   │       └── rabbitmq/         # v2: RabbitMQ adapter
│   │           ├── publisher.go
│   │           └── consumer.go
│   └── delivery/                 # Presentation adapters
│       ├── http/                 # Gin HTTP REST routes
│       │   ├── dto/              # Transport DTOs with binding/json tags
│       │   │   └── order_dto.go
│       │   └── handler.go        # bind DTO → build command → enqueue → await reply
│       └── ws/                   # WebSocket server (coder/websocket)
│           ├── client.go         # Connection wrapper (buffer limits, ping/pong, write deadline)
│           └── hub.go            # Hub with backpressure (slow client drop)
└── pkg/                          # Shared utility packages
    ├── logger/                   # Structured logger wrapper
    └── telemetry/                # OpenTelemetry (not imported in domain tests)
```

---

## Phase-by-Phase Roadmap

### **Phase 1: Domain Logic, Matching Engine & Rich Errors**
Implement in this precise order:
1. **`internal/domain/models/models.go`**:
   * `Side` (int8: Buy=1, Sell=-1), `OrderType` (int8: Limit=1, Market=2).
   * `Order` with `uint64` IDs (`OrderID`, `ClientID`), `int64` price/qty, `Sequence uint64`, prev/next pointers, parent `Limit` pointer.
   * `Limit` with unexported `head`/`tail`, `Enqueue`/`Dequeue`/`Remove` methods.
   * `Trade` as a pure fill record: `{Price, Qty, BuyOrderID, SellOrderID, Timestamp}` — no partial fill metadata.
   * Constants: `PricePrecision = 8`, `QtyPrecision = 8`.
   * `OrderBook` struct omits `symbol` field — symbol is the key in the engine's `map[uint32]*OrderBook`, not duplicated on the book.
2. **`internal/domain/errors/errors.go`**:
   * `ErrOrderNotFound`, `ErrInvalidSide`, `ErrNegativePrice`, `ErrInvalidQuantity`, `ErrDuplicateOrderID`, `ErrSelfTradePrevented`.
3. **`internal/domain/pricelevels/tree.go`**:
   * Pure in-repo balanced search tree for sorted price level tracking.
4. **`internal/domain/ports/`**:
   * Split interfaces: `SnapshotRepository`, `TradeRepository`, `CommandBus`, `DepthCache`.
5. **`internal/domain/services/orderbook.go`**:
   * `OrderBook` struct:
     ```go
     type OrderBook struct {
         bids      map[int64]*Limit
         asks      map[int64]*Limit
         bidPrices *pricelevels.Tree  // sorted descending
         askPrices *pricelevels.Tree  // sorted ascending
         orders    map[uint64]*Order  // O(1) cancel
     }
     ```
   * Pure matching loop: no context, no I/O, no ports.
   * Market order: walk levels until filled or empty; optional max slippage.
   * STP: cancel-entire-taker on first self-cross.
6. **`internal/domain/services/orderbook_test.go`**:
   * Write invariants as comments first:
     ```go
     // Invariants:
     // 1. executedQty <= restingOrderQty (never overfill)
     // 2. totalMatchedBuyQty == totalMatchedSellQty (volume conservation)
     // 3. bestBid < bestAsk after any operation completes (no resting crossed book)
     // 4. cancel(id) removes exactly one order, book volume decreases by that qty
     // 5. FIFO: orders at same price level fill in arrival order
     // 6. every key in bidPrices/askPrices tree has a non-empty Limit in bids/asks map
     // 7. sum(resting qty across all levels) matches tally from orders map (no orphan nodes)
     ```
   * Unit tests: exact fill, partial fill, multi-level fill, no match, cancel head/middle/tail, market order walk, self-trade prevention, duplicate ID rejection.
   * Benchmarks: `BenchmarkMatch`, `BenchmarkCancel`, `BenchmarkInsertPriceLevel` (all with `-benchmem`).
   * Fuzz/property test: random place/cancel/match sequences via `testing/quick` verifying all invariants.

### **Phase 2: Config, Use Cases & HTTP Delivery (Gin + DTOs)**
* Nested `Config` struct in `internal/config/config.go`.
* **`SymbolRegistry`**: Bootstrap-time `string → uint32` intern table. Unknown symbol → 400 before enqueue.
* DTOs with validation tags in `internal/delivery/http/dto/`.
* `usecase/order`: API-facing — validate DTO, build `EngineCommand`, enqueue via `CommandEnvelope`, await reply.
* `usecase/engine/process.go`: Engine-facing — single processing loop, calls domain `OrderBook`, orchestrates ports.
* `usecase/trade`: Persistence orchestration.
* `ClientOrderID` dedup: bounded in-memory map with TTL.
* `ErrDuplicateClientOrderID` distinct from `ErrDuplicateOrderID`.
* **Testing**: Usecase mocks + `httptest` handler tests.

### **Phase 3: Postgres Snapshot Adapter & Early Graceful Shutdown**
* Implement `SnapshotRepository` port in `internal/infrastructure/database/`.
* Snapshot goroutine: periodic flush of all books + per-symbol `LastAppliedSequence` map + event buffer to Postgres.
* Snapshot payload: versioned binary blob (version byte + per-symbol levels/orders + sequence).
* Bounded buffer enforcement: force snapshot when buffer exceeds threshold.
* Recovery bootstrap: load snapshot → rebuild `map[uint32]*OrderBook` → resume.
* **Early graceful shutdown**: stop accepting HTTP → drain command channel → force final snapshot → exit. Do not defer to Phase 5.
* Stub no-op metric interfaces (`snapshot_lag_seconds`, `buffered_events_count`).
* **Testing**: Snapshot save/load round-trip tests.

### **Phase 4: WebSocket Hub with Backpressure**
* Build WebSocket hub using `coder/websocket`.
* Slow-consumer drop, write timeouts, connection buffers.
* Only broadcast trades/depth that have been snapshotted (crash-recoverable).

### **Phase 5: RabbitMQ (v2 Prep), Redis, Telemetry & Docker Compose**
* `infrastructure/messaging/rabbitmq/` implementing `ports.CommandBus`.
* `infrastructure/messaging/channel/command_bus.go` for v1.
* Redis depth cache adapter.
* Deferred ACK + prefetch limits.
* DLQ topology.
* Wire real metrics into snapshot/engine loops.
* Docker-compose: Postgres, Redis, RabbitMQ.

---

## Verification Plan (Phase 1)

```bash
go test -v ./internal/domain/...
go test -bench=. -benchmem ./internal/domain/...
go test -fuzz=. -fuzztime=30s ./internal/domain/services/...
```
