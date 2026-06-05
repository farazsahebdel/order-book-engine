package errors_test

import (
	stderrors "errors"
	"testing"

	domainerrors "github.com/farazsahebdel/order-book-engine/internal/domain/errors"
)

func TestSentinelErrors(t *testing.T) {
	t.Parallel()
	sentinels := []error{
		domainerrors.ErrOrderNotFound,
		domainerrors.ErrInvalidSide,
		domainerrors.ErrNegativePrice,
		domainerrors.ErrInvalidQuantity,
		domainerrors.ErrDuplicateOrderID,
		domainerrors.ErrSelfTradePrevented,
	}
	seen := make(map[string]struct{}, len(sentinels))
	for _, err := range sentinels {
		if err == nil {
			t.Fatal("sentinel error must not be nil")
		}
		if err.Error() == "" {
			t.Fatalf("sentinel error message must not be empty: %v", err)
		}
		if _, ok := seen[err.Error()]; ok {
			t.Fatalf("duplicate sentinel message: %q", err.Error())
		}
		seen[err.Error()] = struct{}{}
		if !stderrors.Is(err, err) {
			t.Fatalf("errors.Is(%v, %v) = false, want true", err, err)
		}
	}
}
