package models

import "testing"

func TestSideValid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		side  Side
		valid bool
	}{
		{Buy, true},
		{Sell, true},
		{Side(0), false},
		{Side(2), false},
	}
	for _, tt := range tests {
		if got := tt.side.Valid(); got != tt.valid {
			t.Errorf("Side(%d).Valid() = %v, want %v", tt.side, got, tt.valid)
		}
	}
}

func TestSideOpposite(t *testing.T) {
	t.Parallel()
	if Buy.Opposite() != Sell || Sell.Opposite() != Buy {
		t.Fatal("Opposite() did not flip buy/sell")
	}
}

func TestOrderTypeValid(t *testing.T) {
	t.Parallel()
	if !OrderLimit.Valid() || !OrderMarket.Valid() {
		t.Fatal("OrderLimit and OrderMarket should be valid")
	}
	if OrderType(0).Valid() {
		t.Fatal("zero OrderType should be invalid")
	}
}

func TestNewOrderRemainingQty(t *testing.T) {
	t.Parallel()
	o := NewOrder(1, 100, Buy, OrderLimit, ToScale(50, 0), ToScale(10, 0))
	if o.RemainingQty != o.Quantity {
		t.Fatalf("RemainingQty = %d, want Quantity %d", o.RemainingQty, o.Quantity)
	}
}

func TestLimitFIFOEnqueue(t *testing.T) {
	t.Parallel()
	limit := &Limit{Price: ToScale(100, 0)}
	first := NewOrder(1, 1, Buy, OrderLimit, limit.Price, ToScale(1, 0))
	second := NewOrder(2, 2, Buy, OrderLimit, limit.Price, ToScale(2, 0))
	third := NewOrder(3, 3, Buy, OrderLimit, limit.Price, ToScale(3, 0))

	limit.Enqueue(first)
	limit.Enqueue(second)
	limit.Enqueue(third)

	if limit.head != first || limit.tail != third {
		t.Fatal("head/tail pointers wrong after enqueue")
	}
	if first.next != second || second.prev != first || second.next != third || third.prev != second {
		t.Fatal("FIFO links broken")
	}
	if limit.Volume() != ToScale(6, 0) {
		t.Fatalf("Volume() = %d, want %d", limit.Volume(), ToScale(6, 0))
	}

	got := limit.Dequeue()
	if got != first {
		t.Fatalf("Dequeue() = order %d, want order %d", got.OrderID, first.OrderID)
	}
	if limit.head != second || limit.tail != third {
		t.Fatal("head/tail wrong after dequeue head")
	}
}

func TestLimitRemoveMiddle(t *testing.T) {
	t.Parallel()
	limit := &Limit{Price: ToScale(50, 0)}
	a := NewOrder(1, 1, Sell, OrderLimit, limit.Price, 1)
	b := NewOrder(2, 2, Sell, OrderLimit, limit.Price, 2)
	c := NewOrder(3, 3, Sell, OrderLimit, limit.Price, 3)
	limit.Enqueue(a)
	limit.Enqueue(b)
	limit.Enqueue(c)

	limit.Remove(b)
	if b.limit != nil || b.prev != nil || b.next != nil {
		t.Fatal("removed order should be detached")
	}
	if a.next != c || c.prev != a {
		t.Fatal("a and c should be linked after removing b")
	}
	if limit.Volume() != 4 {
		t.Fatalf("Volume() = %d, want 4", limit.Volume())
	}
}

func TestLimitRemoveEmptyNoPanic(t *testing.T) {
	t.Parallel()
	limit := &Limit{Price: 1}
	orphan := NewOrder(99, 1, Buy, OrderLimit, 1, 1)
	limit.Remove(orphan) // not enqueued — should not panic
}

func TestToScale(t *testing.T) {
	t.Parallel()
	if got := ToScale(1, 50_000_000); got != 150_000_000 {
		t.Fatalf("ToScale(1, 0.5) = %d, want 150000000", got)
	}
}
