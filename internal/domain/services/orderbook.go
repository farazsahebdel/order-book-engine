// Package services implements the pure limit order book matching engine.
//
// No context, I/O, or port dependencies — safe to call from a single-writer goroutine.
package services

import (
	"github.com/farazsahebdel/order-book-engine/internal/domain/errors"
	"github.com/farazsahebdel/order-book-engine/internal/domain/models"
	"github.com/farazsahebdel/order-book-engine/internal/domain/pricelevels"
)

// PlaceOpts configures optional placement behavior.
type PlaceOpts struct {
	// MaxSlippagePrice limits market order walk: buy stops above this price,
	// sell stops below this price. Zero disables the check.
	MaxSlippagePrice int64
	// Timestamp is stamped on every trade produced by this placement (Unix nanos).
	Timestamp int64
}

// OrderBook is a single-symbol limit order book.
type OrderBook struct {
	bids      map[int64]*models.Limit
	asks      map[int64]*models.Limit
	bidPrices *pricelevels.Tree
	askPrices *pricelevels.Tree
	orders    map[uint64]*models.Order

	nextTradeID uint64
	stpEnabled  bool
}

// NewOrderBook returns an empty book with self-trade prevention enabled.
func NewOrderBook() *OrderBook {
	return &OrderBook{
		bids:       make(map[int64]*models.Limit),
		asks:       make(map[int64]*models.Limit),
		bidPrices:  pricelevels.New(pricelevels.Descending),
		askPrices:  pricelevels.New(pricelevels.Ascending),
		orders:     make(map[uint64]*models.Order),
		stpEnabled: true,
	}
}

// SetSTPEnabled toggles self-trade prevention for this book.
func (ob *OrderBook) SetSTPEnabled(enabled bool) {
	ob.stpEnabled = enabled
}

// BestBid returns the highest resting bid price.
func (ob *OrderBook) BestBid() (int64, bool) {
	return ob.bidPrices.Best()
}

// BestAsk returns the lowest resting ask price.
func (ob *OrderBook) BestAsk() (int64, bool) {
	return ob.askPrices.Best()
}

// RestingCount returns the number of orders on the book.
func (ob *OrderBook) RestingCount() int {
	return len(ob.orders)
}

// Place validates, matches, and rests any unfilled limit quantity.
func (ob *OrderBook) Place(o *models.Order, opts PlaceOpts) ([]models.Trade, error) {
	if err := validateOrder(o); err != nil {
		return nil, err
	}
	if _, exists := ob.orders[o.OrderID]; exists {
		return nil, errors.ErrDuplicateOrderID
	}

	trades, err := ob.match(o, opts)
	if err != nil {
		return trades, err
	}

	if o.RemainingQty > 0 && o.Type == models.OrderLimit {
		if err := ob.addResting(o); err != nil {
			return trades, err
		}
	}
	return trades, nil
}

// Cancel removes a resting order by ID.
func (ob *OrderBook) Cancel(orderID uint64) error {
	o, ok := ob.orders[orderID]
	if !ok {
		return errors.ErrOrderNotFound
	}
	limit := o.RestingLimit()
	if limit == nil {
		return errors.ErrOrderNotFound
	}
	side := o.Side
	price := limit.Price

	limit.Remove(o)
	delete(ob.orders, orderID)
	if limit.IsEmpty() {
		ob.removeLevel(side, price)
	}
	return nil
}

func validateOrder(o *models.Order) error {
	if !o.Side.Valid() {
		return errors.ErrInvalidSide
	}
	if o.Quantity <= 0 || o.RemainingQty <= 0 {
		return errors.ErrInvalidQuantity
	}
	if o.Type == models.OrderLimit {
		if o.Price < 0 {
			return errors.ErrNegativePrice
		}
		if o.Price == 0 {
			return errors.ErrNegativePrice
		}
	}
	return nil
}

func (ob *OrderBook) match(taker *models.Order, opts PlaceOpts) ([]models.Trade, error) {
	var trades []models.Trade

	for taker.RemainingQty > 0 {
		contraTree, contraMap := ob.contraBook(taker.Side)
		price, ok := contraTree.Best()
		if !ok {
			break
		}
		if !canCross(taker, price) {
			break
		}
		if slippageExceeded(taker, price, opts.MaxSlippagePrice) {
			break
		}

		limit := contraMap[price]
		if limit == nil || limit.IsEmpty() {
			ob.removeLevel(taker.Side.Opposite(), price)
			continue
		}

		maker := limit.Head()
		if ob.stpEnabled && maker.ClientID == taker.ClientID {
			return trades, errors.ErrSelfTradePrevented
		}

		fillQty := taker.RemainingQty
		if maker.RemainingQty < fillQty {
			fillQty = maker.RemainingQty
		}

		trades = append(trades, ob.newTrade(taker, maker, price, fillQty, opts.Timestamp))
		taker.RemainingQty -= fillQty
		maker.RemainingQty -= fillQty

		if maker.RemainingQty == 0 {
			limit.Remove(maker)
			delete(ob.orders, maker.OrderID)
			if limit.IsEmpty() {
				ob.removeLevel(taker.Side.Opposite(), price)
			}
		}
	}

	return trades, nil
}

func (ob *OrderBook) addResting(o *models.Order) error {
	if _, exists := ob.orders[o.OrderID]; exists {
		return errors.ErrDuplicateOrderID
	}

	priceMap, tree := ob.ownBook(o.Side)
	limit, ok := priceMap[o.Price]
	if !ok {
		limit = &models.Limit{Price: o.Price}
		priceMap[o.Price] = limit
		tree.Insert(o.Price)
	}
	limit.Enqueue(o)
	ob.orders[o.OrderID] = o
	return nil
}

func (ob *OrderBook) removeLevel(side models.Side, price int64) {
	if side == models.Buy {
		delete(ob.bids, price)
		ob.bidPrices.Delete(price)
		return
	}
	delete(ob.asks, price)
	ob.askPrices.Delete(price)
}

func (ob *OrderBook) contraBook(side models.Side) (*pricelevels.Tree, map[int64]*models.Limit) {
	if side == models.Buy {
		return ob.askPrices, ob.asks
	}
	return ob.bidPrices, ob.bids
}

func (ob *OrderBook) ownBook(side models.Side) (map[int64]*models.Limit, *pricelevels.Tree) {
	if side == models.Buy {
		return ob.bids, ob.bidPrices
	}
	return ob.asks, ob.askPrices
}

func canCross(taker *models.Order, contraPrice int64) bool {
	if taker.Type == models.OrderMarket {
		return true
	}
	if taker.Side == models.Buy {
		return contraPrice <= taker.Price
	}
	return contraPrice >= taker.Price
}

func slippageExceeded(taker *models.Order, contraPrice, maxSlippage int64) bool {
	if maxSlippage == 0 || taker.Type != models.OrderMarket {
		return false
	}
	if taker.Side == models.Buy {
		return contraPrice > maxSlippage
	}
	return contraPrice < maxSlippage
}

func (ob *OrderBook) newTrade(taker, maker *models.Order, price, qty, ts int64) models.Trade {
	ob.nextTradeID++
	var buyID, sellID uint64
	if taker.Side == models.Buy {
		buyID = taker.OrderID
		sellID = maker.OrderID
	} else {
		buyID = maker.OrderID
		sellID = taker.OrderID
	}
	return models.Trade{
		TradeID:     ob.nextTradeID,
		Price:       price,
		Qty:         qty,
		BuyOrderID:  buyID,
		SellOrderID: sellID,
		Timestamp:   ts,
	}
}
