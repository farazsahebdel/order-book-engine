package ports

import "context"

// CommandBus delivers commands to the single-writer engine goroutine.
//
// v1 uses an in-process channel adapter; v2 uses a RabbitMQ adapter.
type CommandBus interface {
	Enqueue(ctx context.Context, envelope CommandEnvelope) error
}

// CommandEnvelope is the request/reply handoff between producers and the engine.
//
// Cmd and ReplyCh use opaque types so domain ports stay free of usecase imports.
// Producers set Cmd to usecase/engine.EngineCommand and ReplyCh to chan engine.Result
// (buffered capacity 1). Adapters pass envelopes through without decoding payload.
type CommandEnvelope struct {
	Cmd     any
	ReplyCh chan<- any
}
