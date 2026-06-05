package ports_test

import (
	"context"

	"github.com/farazsahebdel/order-book-engine/internal/domain/models"
	"github.com/farazsahebdel/order-book-engine/internal/domain/ports"
)

// Compile-time checks that noop stubs satisfy port contracts.

type noopTradeRepo struct{}

func (noopTradeRepo) SaveTrades(context.Context, []models.Trade) error { return nil }

type noopSnapshotRepo struct{}

func (noopSnapshotRepo) Save(context.Context, []byte) error   { return nil }
func (noopSnapshotRepo) LoadLatest(context.Context) ([]byte, error) { return nil, nil }

type noopCommandBus struct{}

func (noopCommandBus) Enqueue(context.Context, ports.CommandEnvelope) error { return nil }

type noopDepthCache struct{}

func (noopDepthCache) PublishDepth(context.Context, uint32, []ports.DepthLevel, []ports.DepthLevel) error {
	return nil
}

var (
	_ ports.TradeRepository    = noopTradeRepo{}
	_ ports.SnapshotRepository = noopSnapshotRepo{}
	_ ports.CommandBus         = noopCommandBus{}
	_ ports.DepthCache         = noopDepthCache{}
)
