package ports

import "context"

// DepthLevel is one aggregated price level in the public depth view.
type DepthLevel struct {
	Price int64
	Qty   int64
}

// DepthCache publishes top-of-book depth for external consumers (Redis adapter in Phase 5).
type DepthCache interface {
	PublishDepth(ctx context.Context, symbol uint32, bids, asks []DepthLevel) error
}
