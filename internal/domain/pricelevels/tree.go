// Package pricelevels provides a balanced search tree for active price levels.
//
// Bids use Descending order (best = highest price). Asks use Ascending order
// (best = lowest price). All operations are O(log N).
package pricelevels

// Order defines how prices are ranked from best to worst.
type Order int8

const (
	// Ascending ranks lower prices first (ask side).
	Ascending Order = 1
	// Descending ranks higher prices first (bid side).
	Descending Order = -1
)

type color bool

const (
	red   color = false
	black color = true
)

type node struct {
	price  int64
	color  color
	left   *node
	right  *node
	parent *node
}

// Tree tracks distinct price levels in sorted order.
type Tree struct {
	root  *node
	order Order
	size  int
}

// New returns an empty tree with the given sort order.
func New(order Order) *Tree {
	return &Tree{order: order}
}

// Len returns the number of price levels in the tree.
func (t *Tree) Len() int {
	return t.size
}

// Insert adds price if it is not already present. Returns false when price exists.
func (t *Tree) Insert(price int64) bool {
	if t.contains(price) {
		return false
	}
	n := &node{price: price, color: red}
	t.insertNode(n)
	t.size++
	return true
}

// Delete removes price. Returns false when price is not present.
func (t *Tree) Delete(price int64) bool {
	z := t.find(price)
	if z == nil {
		return false
	}
	t.deleteNode(z)
	t.size--
	return true
}

// Contains reports whether price is in the tree.
func (t *Tree) Contains(price int64) bool {
	return t.find(price) != nil
}

// Best returns the most competitive price (highest for bids, lowest for asks).
func (t *Tree) Best() (int64, bool) {
	if t.root == nil {
		return 0, false
	}
	if t.order == Ascending {
		return t.minimum(t.root).price, true
	}
	return t.maximum(t.root).price, true
}

// NextWorse returns the next price level after price in the worse direction:
// lower for bids, higher for asks. The current price need not still be in the tree.
func (t *Tree) NextWorse(price int64) (int64, bool) {
	if t.order == Ascending {
		return t.nextGreater(price)
	}
	return t.nextLess(price)
}

// Each walks prices from best to worst, stopping early if fn returns false.
func (t *Tree) Each(fn func(price int64) bool) {
	price, ok := t.Best()
	for ok {
		if !fn(price) {
			return
		}
		price, ok = t.NextWorse(price)
	}
}

func (t *Tree) contains(price int64) bool {
	return t.find(price) != nil
}

func (t *Tree) find(price int64) *node {
	cur := t.root
	for cur != nil {
		switch {
		case price < cur.price:
			cur = cur.left
		case price > cur.price:
			cur = cur.right
		default:
			return cur
		}
	}
	return nil
}

func (t *Tree) minimum(n *node) *node {
	for n.left != nil {
		n = n.left
	}
	return n
}

func (t *Tree) maximum(n *node) *node {
	for n.right != nil {
		n = n.right
	}
	return n
}

func (t *Tree) nextGreater(price int64) (int64, bool) {
	var candidate *node
	cur := t.root
	for cur != nil {
		if price < cur.price {
			candidate = cur
			cur = cur.left
		} else {
			cur = cur.right
		}
	}
	if candidate == nil {
		return 0, false
	}
	return candidate.price, true
}

func (t *Tree) nextLess(price int64) (int64, bool) {
	var candidate *node
	cur := t.root
	for cur != nil {
		if price > cur.price {
			candidate = cur
			cur = cur.right
		} else {
			cur = cur.left
		}
	}
	if candidate == nil {
		return 0, false
	}
	return candidate.price, true
}

func (t *Tree) insertNode(z *node) {
	var y *node
	x := t.root
	for x != nil {
		y = x
		if z.price < x.price {
			x = x.left
		} else {
			x = x.right
		}
	}
	z.parent = y
	if y == nil {
		t.root = z
	} else if z.price < y.price {
		y.left = z
	} else {
		y.right = z
	}
	t.insertFixup(z)
}

func (t *Tree) insertFixup(z *node) {
	for z.parent != nil && z.parent.color == red {
		if z.parent == z.parent.parent.left {
			y := z.parent.parent.right
			if y != nil && y.color == red {
				z.parent.color = black
				y.color = black
				z.parent.parent.color = red
				z = z.parent.parent
			} else {
				if z == z.parent.right {
					z = z.parent
					t.leftRotate(z)
				}
				z.parent.color = black
				z.parent.parent.color = red
				t.rightRotate(z.parent.parent)
			}
		} else {
			y := z.parent.parent.left
			if y != nil && y.color == red {
				z.parent.color = black
				y.color = black
				z.parent.parent.color = red
				z = z.parent.parent
			} else {
				if z == z.parent.left {
					z = z.parent
					t.rightRotate(z)
				}
				z.parent.color = black
				z.parent.parent.color = red
				t.leftRotate(z.parent.parent)
			}
		}
	}
	t.root.color = black
}

func (t *Tree) leftRotate(x *node) {
	y := x.right
	x.right = y.left
	if y.left != nil {
		y.left.parent = x
	}
	y.parent = x.parent
	if x.parent == nil {
		t.root = y
	} else if x == x.parent.left {
		x.parent.left = y
	} else {
		x.parent.right = y
	}
	y.left = x
	x.parent = y
}

func (t *Tree) rightRotate(x *node) {
	y := x.left
	x.left = y.right
	if y.right != nil {
		y.right.parent = x
	}
	y.parent = x.parent
	if x.parent == nil {
		t.root = y
	} else if x == x.parent.right {
		x.parent.right = y
	} else {
		x.parent.left = y
	}
	y.right = x
	x.parent = y
}

func (t *Tree) deleteNode(z *node) {
	y := z
	if z.left != nil && z.right != nil {
		y = t.minimum(z.right)
	}

	var x *node
	if y.left != nil {
		x = y.left
	} else {
		x = y.right
	}

	parent := y.parent
	isLeft := parent != nil && y == parent.left

	if x != nil {
		x.parent = parent
	}
	if parent == nil {
		t.root = x
	} else if isLeft {
		parent.left = x
	} else {
		parent.right = x
	}

	if y != z {
		z.price = y.price
	}

	if y.color == black {
		t.deleteFixup(x, parent, isLeft)
	}
}

func (t *Tree) deleteFixup(x, parent *node, isLeft bool) {
	for x != t.root && (x == nil || x.color == black) {
		if parent == nil {
			break
		}

		if isLeft {
			w := parent.right
			if w != nil && w.color == red {
				w.color = black
				parent.color = red
				t.leftRotate(parent)
				w = parent.right
			}
			if w == nil ||
				(w.left == nil || w.left.color == black) &&
					(w.right == nil || w.right.color == black) {
				if w != nil {
					w.color = red
				}
				x = parent
				parent = x.parent
				if parent != nil {
					isLeft = x == parent.left
				}
				continue
			}
			if w.right == nil || w.right.color == black {
				if w.left != nil {
					w.left.color = black
				}
				w.color = red
				t.rightRotate(w)
				w = parent.right
			}
			w.color = parent.color
			parent.color = black
			if w.right != nil {
				w.right.color = black
			}
			t.leftRotate(parent)
			x = t.root
			break
		}

		w := parent.left
		if w != nil && w.color == red {
			w.color = black
			parent.color = red
			t.rightRotate(parent)
			w = parent.left
		}
		if w == nil ||
			(w.right == nil || w.right.color == black) &&
				(w.left == nil || w.left.color == black) {
			if w != nil {
				w.color = red
			}
			x = parent
			parent = x.parent
			if parent != nil {
				isLeft = x == parent.left
			}
			continue
		}
		if w.left == nil || w.left.color == black {
			if w.right != nil {
				w.right.color = black
			}
			w.color = red
			t.leftRotate(w)
			w = parent.left
		}
		w.color = parent.color
		parent.color = black
		if w.left != nil {
			w.left.color = black
		}
		t.rightRotate(parent)
		x = t.root
		break
	}
	if x != nil {
		x.color = black
	}
}
