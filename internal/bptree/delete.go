package bptree

import "slices"

// Delete reports whether it removed an existing key.
func (t *Tree[V]) Delete(key string) bool {
	if t.root == nil || !t.root.remove(key) {
		return false
	}
	t.count--
	if len(t.root.keys) == 0 {
		if t.root.leaf() {
			t.root = nil
		} else {
			t.root = t.root.children[0]
		}
	}
	return true
}

func (n *node[V]) minKeys() int {
	if n.leaf() {
		return order / 2 // ceil((order-1)/2) pairs
	}
	return (order - 1) / 2 // ceil(order/2) children
}

func (n *node[V]) remove(key string) bool {
	if n.leaf() {
		i, found := slices.BinarySearch(n.keys, key)
		if !found {
			return false
		}
		n.keys = slices.Delete(n.keys, i, i+1)
		n.values = slices.Delete(n.values, i, i+1)
		return true
	}

	i := n.childIndex(key)
	child := n.children[i]
	if !child.remove(key) {
		return false
	}
	if i > 0 && n.keys[i-1] == key {
		// A key can be a separator at only one level. Refresh it before
		// a rotation or merge can move it down into an internal node.
		first := child
		for !first.leaf() {
			first = first.children[0]
		}
		n.keys[i-1] = first.keys[0]
	}
	if len(child.keys) < child.minKeys() {
		n.rebalance(i)
	}
	return true
}

// Borrow from an adjacent sibling with spare capacity. Otherwise join two
// siblings, which may leave this parent short of a child in turn.
func (n *node[V]) rebalance(i int) {
	child := n.children[i]
	minimum := child.minKeys()
	if i > 0 && len(n.children[i-1].keys) > minimum {
		left := n.children[i-1]
		last := len(left.keys) - 1
		if child.leaf() {
			child.keys = slices.Insert(child.keys, 0, left.keys[last])
			child.values = slices.Insert(child.values, 0, left.values[last])
			left.values = slices.Delete(left.values, last, last+1)
		} else {
			// The old parent separator now lies between the moved child
			// and its new right neighbor.
			child.keys = slices.Insert(child.keys, 0, n.keys[i-1])
			child.children = slices.Insert(child.children, 0, left.children[last+1])
			left.children = slices.Delete(left.children, last+1, last+2)
		}
		n.keys[i-1] = left.keys[last]
		left.keys = slices.Delete(left.keys, last, last+1)
		return
	}
	if i+1 < len(n.children) && len(n.children[i+1].keys) > minimum {
		right := n.children[i+1]
		if child.leaf() {
			child.keys = append(child.keys, right.keys[0])
			child.values = append(child.values, right.values[0])
			right.values = slices.Delete(right.values, 0, 1)
			n.keys[i] = right.keys[1]
		} else {
			child.keys = append(child.keys, n.keys[i])
			child.children = append(child.children, right.children[0])
			right.children = slices.Delete(right.children, 0, 1)
			n.keys[i] = right.keys[0]
		}
		right.keys = slices.Delete(right.keys, 0, 1)
		return
	}
	if i > 0 {
		i--
	}
	n.merge(i)
}

// Merge children i and i+1 into the left node, retiring their separator.
func (n *node[V]) merge(i int) {
	left, right := n.children[i], n.children[i+1]
	if left.leaf() {
		left.values = append(left.values, right.values...)
		left.next = right.next
	} else {
		left.keys = append(left.keys, n.keys[i])
		left.children = append(left.children, right.children...)
	}
	left.keys = append(left.keys, right.keys...)
	n.keys = slices.Delete(n.keys, i, i+1)
	n.children = slices.Delete(n.children, i+1, i+2)
}
