// Package models defines the core domain types for the limit order book.
//
// Prices and quantities use int64 fixed-point arithmetic (see PricePrecision and
// QtyPrecision) to avoid floating-point rounding errors in matching.
//
// OrderID and ClientID are uint64 for hot-path performance; string IDs are mapped
// at the HTTP boundary in Phase 2. ClientID identifies the account for self-trade
// prevention; ClientOrderID (gateway idempotency) is introduced in Phase 2.
package models

const (
	// PricePrecision is the number of decimal places for price fixed-point values.
	// Example: 1_00000000 represents 1.00000000 quote units.
	PricePrecision = 8

	// QtyPrecision is the number of decimal places for quantity fixed-point values.
	QtyPrecision = 8

	// Scale is 10^PricePrecision (and 10^QtyPrecision); multiply human-readable
	// decimals by Scale to get internal int64 values.
	Scale int64 = 100_000_000
)

// Side is the order direction. Buy = 1, Sell = -1.
type Side int8

const (
	Buy  Side = 1
	Sell Side = -1
)

// Valid reports whether s is Buy or Sell.
func (s Side) Valid() bool {
	return s == Buy || s == Sell
}

// Opposite returns the other side of the book.
func (s Side) Opposite() Side {
	return -s
}

// OrderType distinguishes limit and market orders.
type OrderType int8

const (
	OrderLimit  OrderType = 1
	OrderMarket OrderType = 2
)

// Valid reports whether t is a known order type.
func (t OrderType) Valid() bool {
	return t == OrderLimit || t == OrderMarket
}

// Order is a single order in the book or entering matching.
//
// prev/next and limit couple the order to a price-level FIFO queue for O(1)
// cancel and FIFO matching. This coupling is intentional for v1 performance.
type Order struct {
	OrderID  uint64
	ClientID uint64
	Side     Side
	Type     OrderType

	// Price is fixed-point quote per unit. Market orders use Price == 0 at rest;
	// matching uses the contra side's resting price.
	Price int64

	// Quantity is the original size; RemainingQty decreases as fills occur.
	Quantity     int64
	RemainingQty int64

	// Sequence is assigned by the gateway per symbol (Phase 2); zero in pure domain tests.
	Sequence uint64

	prev  *Order
	next  *Order
	limit *Limit
}

// Limit is a FIFO queue of resting orders at one price level.
type Limit struct {
	Price int64
	head  *Order
	tail  *Order
}

// Enqueue appends o to the tail of this level (price-time priority: later = worse).
func (l *Limit) Enqueue(o *Order) {
	o.limit = l
	o.prev = nil
	o.next = nil
	if l.head == nil {
		l.head = o
		l.tail = o
		return
	}
	o.prev = l.tail
	l.tail.next = o
	l.tail = o
}

// Remove unlinks o from this level. No-op if o is not on this limit.
func (l *Limit) Remove(o *Order) {
	if o == nil || o.limit != l {
		return
	}
	if o.prev != nil {
		o.prev.next = o.next
	} else {
		l.head = o.next
	}
	if o.next != nil {
		o.next.prev = o.prev
	} else {
		l.tail = o.prev
	}
	o.prev = nil
	o.next = nil
	o.limit = nil
}

// Dequeue removes and returns the head order (best time priority at this price).
func (l *Limit) Dequeue() *Order {
	if l.head == nil {
		return nil
	}
	o := l.head
	l.Remove(o)
	return o
}

// IsEmpty reports whether there are no resting orders at this level.
func (l *Limit) IsEmpty() bool {
	return l.head == nil
}

// Head returns the front of the FIFO queue (best time priority).
func (l *Limit) Head() *Order {
	return l.head
}

// RestingLimit returns the price level queue when the order is on the book.
func (o *Order) RestingLimit() *Limit {
	return o.limit
}

// Volume returns the sum of RemainingQty across all orders at this level.
func (l *Limit) Volume() int64 {
	var total int64
	for o := l.head; o != nil; o = o.next {
		total += o.RemainingQty
	}
	return total
}

// Trade is one fill between a buy and a sell order (pure execution record).
type Trade struct {
	TradeID     uint64
	Price       int64
	Qty         int64
	BuyOrderID  uint64
	SellOrderID uint64
	Timestamp   int64 // Unix nanoseconds
}

// NewOrder builds an order with RemainingQty initialized to quantity.
func NewOrder(orderID, clientID uint64, side Side, typ OrderType, price, quantity int64) *Order {
	return &Order{
		OrderID:      orderID,
		ClientID:     clientID,
		Side:         side,
		Type:         typ,
		Price:        price,
		Quantity:     quantity,
		RemainingQty: quantity,
	}
}

// ToScale converts a human-readable decimal mantissa (e.g. 1.5 with prec=8)
// into fixed-point int64. Useful in tests: ToScale(1, 5) -> 1.5 * Scale with
// integer parts only — for 1.5 use ToScale(1_50000000) directly or a helper.
func ToScale(whole int64, fractional int64) int64 {
	if fractional < 0 || fractional >= Scale {
		panic("models: fractional part must be in [0, Scale)")
	}
	if whole < 0 {
		return whole*Scale - fractional
	}
	return whole*Scale + fractional
}
