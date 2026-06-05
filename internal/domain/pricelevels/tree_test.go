package pricelevels_test

import (
	"math/rand"
	"slices"
	"testing"
	"testing/quick"

	"github.com/farazsahebdel/order-book-engine/internal/domain/pricelevels"
)

func TestInsertContainsDelete(t *testing.T) {
	t.Parallel()
	tree := pricelevels.New(pricelevels.Ascending)

	if tree.Insert(100) != true || tree.Len() != 1 {
		t.Fatalf("first insert failed: len=%d", tree.Len())
	}
	if tree.Insert(100) != false || tree.Len() != 1 {
		t.Fatal("duplicate insert should be no-op")
	}
	if !tree.Contains(100) || tree.Contains(50) {
		t.Fatal("contains mismatch after insert")
	}
	if tree.Delete(50) != false || tree.Delete(100) != true || tree.Len() != 0 {
		t.Fatal("delete mismatch")
	}
	if tree.Contains(100) {
		t.Fatal("tree should be empty after delete")
	}
}

func TestBestAscending(t *testing.T) {
	t.Parallel()
	tree := pricelevels.New(pricelevels.Ascending)
	for _, p := range []int64{300, 100, 200} {
		tree.Insert(p)
	}
	best, ok := tree.Best()
	if !ok || best != 100 {
		t.Fatalf("Best() = (%d, %v), want (100, true)", best, ok)
	}
}

func TestBestDescending(t *testing.T) {
	t.Parallel()
	tree := pricelevels.New(pricelevels.Descending)
	for _, p := range []int64{300, 100, 200} {
		tree.Insert(p)
	}
	best, ok := tree.Best()
	if !ok || best != 300 {
		t.Fatalf("Best() = (%d, %v), want (300, true)", best, ok)
	}
}

func TestNextWorseAscending(t *testing.T) {
	t.Parallel()
	tree := pricelevels.New(pricelevels.Ascending)
	for _, p := range []int64{100, 200, 300} {
		tree.Insert(p)
	}

	next, ok := tree.NextWorse(100)
	if !ok || next != 200 {
		t.Fatalf("NextWorse(100) = (%d, %v), want (200, true)", next, ok)
	}
	next, ok = tree.NextWorse(300)
	if ok {
		t.Fatalf("NextWorse(300) = (%d, %v), want (_, false)", next, ok)
	}
}

func TestNextWorseDescending(t *testing.T) {
	t.Parallel()
	tree := pricelevels.New(pricelevels.Descending)
	for _, p := range []int64{100, 200, 300} {
		tree.Insert(p)
	}

	next, ok := tree.NextWorse(300)
	if !ok || next != 200 {
		t.Fatalf("NextWorse(300) = (%d, %v), want (200, true)", next, ok)
	}
	next, ok = tree.NextWorse(100)
	if ok {
		t.Fatalf("NextWorse(100) = (%d, %v), want (_, false)", next, ok)
	}
}

func TestNextWorseAfterDelete(t *testing.T) {
	t.Parallel()
	tree := pricelevels.New(pricelevels.Descending)
	for _, p := range []int64{300, 200, 100} {
		tree.Insert(p)
	}
	tree.Delete(300)

	next, ok := tree.NextWorse(300)
	if !ok || next != 200 {
		t.Fatalf("NextWorse(300) after delete = (%d, %v), want (200, true)", next, ok)
	}
}

func TestEachOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		order  pricelevels.Order
		want   []int64
		prices []int64
	}{
		{pricelevels.Ascending, []int64{100, 200, 300}, []int64{300, 100, 200}},
		{pricelevels.Descending, []int64{300, 200, 100}, []int64{300, 100, 200}},
	}
	for _, tt := range tests {
		tree := pricelevels.New(tt.order)
		for _, p := range tt.prices {
			tree.Insert(p)
		}
		var got []int64
		tree.Each(func(price int64) bool {
			got = append(got, price)
			return true
		})
		if !slices.Equal(got, tt.want) {
			t.Fatalf("order %d: Each() = %v, want %v", tt.order, got, tt.want)
		}
	}
}

func TestBSTInvariant(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(42))
	for range 200 {
		tree := pricelevels.New(pricelevels.Ascending)
		seen := make(map[int64]struct{})
		for range 50 {
			p := int64(rng.Intn(1000))
			if rng.Intn(2) == 0 {
				tree.Insert(p)
				seen[p] = struct{}{}
			} else {
				tree.Delete(p)
				delete(seen, p)
			}
		}
		if tree.Len() != len(seen) {
			t.Fatalf("len=%d want=%d", tree.Len(), len(seen))
		}
		var got []int64
		tree.Each(func(price int64) bool {
			got = append(got, price)
			return true
		})
		if !slices.IsSorted(got) {
			t.Fatalf("in-order not sorted: %v", got)
		}
	}
}

func TestRandomOpsQuick(t *testing.T) {
	t.Parallel()
	f := func(seed int64) bool {
		rng := rand.New(rand.NewSource(seed))
		tree := pricelevels.New(pricelevels.Descending)
		seen := make(map[int64]struct{})
		for i := 0; i < 80; i++ {
			p := int64(rng.Intn(200))
			if rng.Intn(3) == 0 {
				tree.Delete(p)
				delete(seen, p)
			} else {
				tree.Insert(p)
				seen[p] = struct{}{}
			}
		}
		if tree.Len() != len(seen) {
			return false
		}
		var prev int64
		first := true
		ok := true
		tree.Each(func(price int64) bool {
			if !first && price >= prev {
				ok = false
				return false
			}
			prev = price
			first = false
			return true
		})
		return ok
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}
