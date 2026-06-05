package ports

import (
	"context"

	"github.com/farazsahebdel/order-book-engine/internal/domain/models"
)

// TradeRepository persists executed trades (Postgres adapter in Phase 3).
type TradeRepository interface {
	SaveTrades(ctx context.Context, trades []models.Trade) error
}

// SnapshotRepository stores and loads versioned engine snapshots (Postgres adapter in Phase 3).
//
// Payload is an opaque versioned binary blob produced by the snapshot codec; the
// repository does not interpret book layout or sequence watermarks.
type SnapshotRepository interface {
	Save(ctx context.Context, payload []byte) error
	LoadLatest(ctx context.Context) ([]byte, error)
}
