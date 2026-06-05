// Package errors defines sentinel errors returned by the order book domain layer.
//
// Import with an alias when used alongside the standard library errors package:
//
//	import (
//	    stderrors "errors"
//	    domainerrors "github.com/farazsahebdel/order-book-engine/internal/domain/errors"
//	)
package errors

import stderrors "errors"

// Sentinel errors for order book validation and matching.
var (
	// ErrOrderNotFound is returned when cancel or lookup targets a missing order ID.
	ErrOrderNotFound = stderrors.New("order not found")

	// ErrInvalidSide is returned when Side is not Buy or Sell.
	ErrInvalidSide = stderrors.New("invalid side")

	// ErrNegativePrice is returned when a limit order carries a negative fixed-point price.
	ErrNegativePrice = stderrors.New("negative price")

	// ErrInvalidQuantity is returned when quantity is zero or negative.
	ErrInvalidQuantity = stderrors.New("invalid quantity")

	// ErrDuplicateOrderID is returned when an order ID already rests in the book.
	ErrDuplicateOrderID = stderrors.New("duplicate order id")

	// ErrSelfTradePrevented is returned when STP blocks a taker from matching its own resting order.
	ErrSelfTradePrevented = stderrors.New("self trade prevented")
)
