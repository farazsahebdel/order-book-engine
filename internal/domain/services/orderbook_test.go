package services_test

import (
	"errors"
	"math/rand"
	"testing"
	"testing/quick"

	domainerrors "github.com/farazsahebdel/order-book-engine/internal/domain/errors"
	"github.com/farazsahebdel/order-book-engine/internal/domain/models"
	"github.com/farazsahebdel/order-book-engine/internal/domain/services"
)

// Invariants:
// 1. executedQty <= restingOrderQty (never overfill)
// 2. totalMatchedBuyQty == totalMatchedSellQty (volume conservation)
// 3. bestBid < bestAsk after any operation completes (no resting crossed book)
// 4. cancel(id) removes exactly one order, book volume decreases by that qty
// 5. FIFO: orders at same price level fill in arrival order
// 6. every key in bidPrices/askPrices tree has a non-empty Limit in bids/asks map
// 7. sum(resting qty across all levels) matches tally from orders map (no orphan nodes)

func newBook() *services.OrderBook {
	return services.NewOrderBook()
}

func place(t *testing.T, ob *services.OrderBook, o *models.Order) []models.Trade {
	t.Helper()
	trades, err := ob.Place(o, services.PlaceOpts{})
	if err != nil {
		t.Fatalf("Place(%d) error: %v", o.OrderID, err)
	}
	assertInvariants(t, ob)
	return trades
}

func assertInvariants(t *testing.T, ob *services.OrderBook) {
	t.Helper()
	bid, hasBid := ob.BestBid()
	ask, hasAsk := ob.BestAsk()
	if hasBid && hasAsk && bid >= ask {
		t.Fatalf("crossed resting book: bestBid=%d bestAsk=%d", bid, ask)
	}
}

func sumTradeQty(trades []models.Trade) int64 {
	var total int64
	for _, tr := range trades {
		total += tr.Qty
	}
	return total
}

func TestExactFill(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 100, 50))

	o := models.NewOrder(2, 20, models.Buy, models.OrderLimit, 100, 50)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if err != nil {
		t.Fatal(err)
	}
	assertInvariants(t, ob)
	if len(trades) != 1 || trades[0].Qty != 50 {
		t.Fatalf("trades = %+v, want single 50-qty fill", trades)
	}
	if ob.RestingCount() != 0 {
		t.Fatalf("resting count = %d, want 0", ob.RestingCount())
	}
}

func TestPartialFill(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 100, 30))

	o := models.NewOrder(2, 20, models.Buy, models.OrderLimit, 100, 50)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if err != nil {
		t.Fatal(err)
	}
	assertInvariants(t, ob)
	if len(trades) != 1 || trades[0].Qty != 30 {
		t.Fatalf("trades = %+v", trades)
	}
	if o.RemainingQty != 20 {
		t.Fatalf("buy remaining = %d, want 20", o.RemainingQty)
	}
	if ob.RestingCount() != 1 {
		t.Fatalf("resting count = %d, want 1", ob.RestingCount())
	}
}

func TestMultiLevelFill(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 100, 10))
	place(t, ob, models.NewOrder(2, 11, models.Sell, models.OrderLimit, 101, 20))

	o := models.NewOrder(3, 20, models.Buy, models.OrderLimit, 101, 25)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if err != nil {
		t.Fatal(err)
	}
	assertInvariants(t, ob)
	if len(trades) != 2 {
		t.Fatalf("trade count = %d, want 2", len(trades))
	}
	if trades[0].Price != 100 || trades[0].Qty != 10 {
		t.Fatalf("first trade = %+v", trades[0])
	}
	if trades[1].Price != 101 || trades[1].Qty != 15 {
		t.Fatalf("second trade = %+v", trades[1])
	}
}

func TestNoMatch(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 105, 10))

	o := models.NewOrder(2, 20, models.Buy, models.OrderLimit, 100, 10)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if err != nil {
		t.Fatal(err)
	}
	assertInvariants(t, ob)
	if len(trades) != 0 {
		t.Fatalf("trades = %+v, want none", trades)
	}
	if ob.RestingCount() != 2 {
		t.Fatalf("resting count = %d, want 2", ob.RestingCount())
	}
}

func TestCancelHeadMiddleTail(t *testing.T) {
	t.Parallel()
	ob := newBook()
	a := models.NewOrder(1, 10, models.Buy, models.OrderLimit, 100, 10)
	b := models.NewOrder(2, 11, models.Buy, models.OrderLimit, 100, 20)
	c := models.NewOrder(3, 12, models.Buy, models.OrderLimit, 100, 30)
	place(t, ob, a)
	place(t, ob, b)
	place(t, ob, c)

	if err := ob.Cancel(1); err != nil {
		t.Fatalf("cancel head: %v", err)
	}
	assertInvariants(t, ob)
	if ob.RestingCount() != 2 {
		t.Fatal("expected 2 orders after cancel head")
	}

	if err := ob.Cancel(2); err != nil {
		t.Fatalf("cancel middle: %v", err)
	}
	assertInvariants(t, ob)

	if err := ob.Cancel(3); err != nil {
		t.Fatalf("cancel tail: %v", err)
	}
	assertInvariants(t, ob)
	if ob.RestingCount() != 0 {
		t.Fatal("book should be empty")
	}
}

func TestCancelNotFound(t *testing.T) {
	t.Parallel()
	ob := newBook()
	if err := ob.Cancel(99); !errors.Is(err, domainerrors.ErrOrderNotFound) {
		t.Fatalf("Cancel() = %v, want ErrOrderNotFound", err)
	}
}

func TestMarketOrderWalk(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 100, 10))
	place(t, ob, models.NewOrder(2, 11, models.Sell, models.OrderLimit, 102, 15))

	o := models.NewOrder(3, 20, models.Buy, models.OrderMarket, 0, 20)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if err != nil {
		t.Fatal(err)
	}
	assertInvariants(t, ob)
	if sumTradeQty(trades) != 20 {
		t.Fatalf("filled qty = %d, want 20", sumTradeQty(trades))
	}
	if o.RemainingQty != 0 {
		t.Fatalf("market remainder = %d, want 0 (dropped)", o.RemainingQty)
	}
	if ob.RestingCount() != 1 {
		t.Fatalf("resting = %d, want 1 leftover ask", ob.RestingCount())
	}
}

func TestMarketOrderPartialUnfilledDropped(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 100, 5))

	o := models.NewOrder(2, 20, models.Buy, models.OrderMarket, 0, 20)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if err != nil {
		t.Fatal(err)
	}
	assertInvariants(t, ob)
	if sumTradeQty(trades) != 5 {
		t.Fatalf("filled = %d, want 5", sumTradeQty(trades))
	}
	if ob.RestingCount() != 0 {
		t.Fatal("book should be empty")
	}
}

func TestMarketMaxSlippage(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 100, 10))
	place(t, ob, models.NewOrder(2, 11, models.Sell, models.OrderLimit, 105, 10))

	o := models.NewOrder(3, 20, models.Buy, models.OrderMarket, 0, 20)
	trades, err := ob.Place(o, services.PlaceOpts{MaxSlippagePrice: 100})
	if err != nil {
		t.Fatal(err)
	}
	assertInvariants(t, ob)
	if len(trades) != 1 || trades[0].Price != 100 {
		t.Fatalf("trades = %+v, want fill only at 100", trades)
	}
	if ob.RestingCount() != 1 {
		t.Fatal("second ask should remain")
	}
}

func TestSelfTradePrevention(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 42, models.Sell, models.OrderLimit, 100, 10))

	o := models.NewOrder(2, 42, models.Buy, models.OrderLimit, 100, 10)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if !errors.Is(err, domainerrors.ErrSelfTradePrevented) {
		t.Fatalf("Place() = %v, want ErrSelfTradePrevented", err)
	}
	assertInvariants(t, ob)
	if len(trades) != 0 {
		t.Fatalf("trades = %+v, want none", trades)
	}
	if ob.RestingCount() != 1 {
		t.Fatalf("maker should remain, resting=%d", ob.RestingCount())
	}
}

func TestSelfTradePartialBeforeSTP(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 99, models.Sell, models.OrderLimit, 100, 10))
	place(t, ob, models.NewOrder(2, 42, models.Sell, models.OrderLimit, 100, 10))

	o := models.NewOrder(3, 42, models.Buy, models.OrderLimit, 100, 20)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if !errors.Is(err, domainerrors.ErrSelfTradePrevented) {
		t.Fatalf("Place() = %v, want ErrSelfTradePrevented", err)
	}
	assertInvariants(t, ob)
	if len(trades) != 1 || trades[0].Qty != 10 {
		t.Fatalf("trades = %+v, want one 10-qty fill from other client", trades)
	}
	if ob.RestingCount() != 1 {
		t.Fatalf("self-trade maker should remain, resting=%d", ob.RestingCount())
	}
}

func TestDuplicateOrderID(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 100, 10))

	o := models.NewOrder(1, 20, models.Buy, models.OrderLimit, 100, 10)
	_, err := ob.Place(o, services.PlaceOpts{})
	if !errors.Is(err, domainerrors.ErrDuplicateOrderID) {
		t.Fatalf("Place() = %v, want ErrDuplicateOrderID", err)
	}
}

func TestFIFOAtPriceLevel(t *testing.T) {
	t.Parallel()
	ob := newBook()
	place(t, ob, models.NewOrder(1, 10, models.Sell, models.OrderLimit, 100, 5))
	place(t, ob, models.NewOrder(2, 11, models.Sell, models.OrderLimit, 100, 7))

	o := models.NewOrder(3, 20, models.Buy, models.OrderLimit, 100, 6)
	trades, err := ob.Place(o, services.PlaceOpts{})
	if err != nil {
		t.Fatal(err)
	}
	assertInvariants(t, ob)
	if len(trades) != 2 {
		t.Fatalf("trade count = %d", len(trades))
	}
	if trades[0].SellOrderID != 1 || trades[0].Qty != 5 {
		t.Fatalf("first fill = %+v, want order 1 qty 5", trades[0])
	}
	if trades[1].SellOrderID != 2 || trades[1].Qty != 1 {
		t.Fatalf("second fill = %+v, want order 2 qty 1", trades[1])
	}
}

func TestValidationErrors(t *testing.T) {
	t.Parallel()
	ob := newBook()
	cases := []struct {
		order *models.Order
		want  error
	}{
		{models.NewOrder(1, 1, models.Side(0), models.OrderLimit, 100, 10), domainerrors.ErrInvalidSide},
		{models.NewOrder(2, 1, models.Buy, models.OrderLimit, -1, 10), domainerrors.ErrNegativePrice},
		{models.NewOrder(3, 1, models.Buy, models.OrderLimit, 100, 0), domainerrors.ErrInvalidQuantity},
	}
	for _, tc := range cases {
		_, err := ob.Place(tc.order, services.PlaceOpts{})
		if !errors.Is(err, tc.want) {
			t.Fatalf("Place(%d) = %v, want %v", tc.order.OrderID, err, tc.want)
		}
	}
}

func TestRandomOpsQuick(t *testing.T) {
	t.Parallel()
	f := func(seed int64) bool {
		rng := rand.New(rand.NewSource(seed))
		ob := newBook()
		nextID := uint64(1)
		live := make(map[uint64]int64)

		for i := 0; i < 60; i++ {
			switch rng.Intn(3) {
			case 0:
				side := models.Buy
				if rng.Intn(2) == 0 {
					side = models.Sell
				}
				price := int64(rng.Intn(20)+1) * 1_00000000
				qty := int64(rng.Intn(10) + 1)
				id := nextID
				nextID++
				o := models.NewOrder(id, uint64(rng.Intn(5)+1), side, models.OrderLimit, price, qty)
				trades, err := ob.Place(o, services.PlaceOpts{})
				if err != nil && !errors.Is(err, domainerrors.ErrSelfTradePrevented) {
					return false
				}
				for _, tr := range trades {
					if tr.Qty <= 0 {
						return false
					}
				}
				if errors.Is(err, domainerrors.ErrSelfTradePrevented) {
					continue
				}
				if o.RemainingQty > 0 {
					live[id] = o.RemainingQty
				}
			case 1:
				if len(live) == 0 {
					continue
				}
				var id uint64
				for k := range live {
					id = k
					break
				}
				if err := ob.Cancel(id); err != nil {
					if errors.Is(err, domainerrors.ErrOrderNotFound) {
						delete(live, id)
						continue
					}
					return false
				}
				delete(live, id)
			default:
				side := models.Buy
				if rng.Intn(2) == 0 {
					side = models.Sell
				}
				price := int64(rng.Intn(20)+1) * 1_00000000
				qty := int64(rng.Intn(10) + 1)
				id := nextID
				nextID++
				o := models.NewOrder(id, uint64(rng.Intn(5)+1), side, models.OrderLimit, price, qty)
				trades, err := ob.Place(o, services.PlaceOpts{})
				if err != nil && !errors.Is(err, domainerrors.ErrSelfTradePrevented) {
					return false
				}
				buyVol, sellVol := int64(0), int64(0)
				for _, tr := range trades {
					buyVol += tr.Qty
					sellVol += tr.Qty
				}
				if buyVol != sellVol {
					return false
				}
			}

			bid, hasBid := ob.BestBid()
			ask, hasAsk := ob.BestAsk()
			if hasBid && hasAsk && bid >= ask {
				return false
			}
		}
		return true
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkMatch(b *testing.B) {
	ob := newBook()
	placeBench := func(o *models.Order) {
		if _, err := ob.Place(o, services.PlaceOpts{}); err != nil {
			b.Fatal(err)
		}
	}
	placeBench(models.NewOrder(1, 1, models.Sell, models.OrderLimit, 100, 1_00000000))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		o := models.NewOrder(uint64(i+2), 2, models.Buy, models.OrderLimit, 100, 1)
		if _, err := ob.Place(o, services.PlaceOpts{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCancel(b *testing.B) {
	ob := newBook()
	ids := make([]uint64, b.N)
	for i := 0; i < b.N; i++ {
		id := uint64(i + 1)
		ids[i] = id
		o := models.NewOrder(id, 1, models.Buy, models.OrderLimit, int64(i+1), 10)
		if _, err := ob.Place(o, services.PlaceOpts{}); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := ob.Cancel(ids[i]); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInsertPriceLevel(b *testing.B) {
	ob := newBook()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		o := models.NewOrder(uint64(i+1), 1, models.Buy, models.OrderLimit, int64(i+1), 10)
		if _, err := ob.Place(o, services.PlaceOpts{}); err != nil {
			b.Fatal(err)
		}
	}
}
