package ccache

import (
	"strings"
	"sync"
	"time"
)

type bucket[T any] struct {
	sync.RWMutex
	lookup map[string]*Item[T]
}

func (b *bucket[T]) itemCount() int {
	b.RLock()
	defer b.RUnlock()
	return len(b.lookup)
}

// The lock is not held while matches runs, so matches can safely use the cache.
func (b *bucket[T]) forEachFunc(matches func(key string, item *Item[T]) bool) bool {
	for _, item := range b.items() {
		if !matches(item.key, item) {
			return false
		}
	}
	return true
}

func (b *bucket[T]) items() []*Item[T] {
	b.RLock()
	defer b.RUnlock()
	items := make([]*Item[T], 0, len(b.lookup))
	for _, item := range b.lookup {
		items = append(items, item)
	}
	return items
}

func (b *bucket[T]) get(key string) *Item[T] {
	b.RLock()
	defer b.RUnlock()
	return b.lookup[key]
}

func (b *bucket[T]) setnx(key string, value T, duration time.Duration, track bool) *Item[T] {
	b.RLock()
	item := b.lookup[key]
	b.RUnlock()
	if item != nil {
		return item
	}

	expires := time.Now().Add(duration).UnixNano()
	newItem := newItem(key, value, expires, track)

	b.Lock()
	defer b.Unlock()

	// check again under write lock
	item = b.lookup[key]
	if item != nil {
		return item
	}

	b.lookup[key] = newItem
	return newItem
}

func (b *bucket[T]) setnx2(key string, f func() T, duration time.Duration, track bool) (*Item[T], bool) {
	b.RLock()
	item := b.lookup[key]
	b.RUnlock()
	if item != nil {
		return item, true
	}

	b.Lock()
	defer b.Unlock()

	// check again under write lock
	item = b.lookup[key]
	if item != nil {
		return item, true
	}

	expires := time.Now().Add(duration).UnixNano()
	newItem := newItem(key, f(), expires, track)

	b.lookup[key] = newItem
	return newItem, false
}

func (b *bucket[T]) set(key string, value T, duration time.Duration, track bool) (*Item[T], *Item[T]) {
	expires := time.Now().Add(duration).UnixNano()
	item := newItem(key, value, expires, track)
	b.Lock()
	existing := b.lookup[key]
	b.lookup[key] = item
	b.Unlock()
	return item, existing
}

func (b *bucket[T]) remove(key string) *Item[T] {
	b.Lock()
	item := b.lookup[key]
	delete(b.lookup, key)
	b.Unlock()
	return item
}

func (b *bucket[T]) deleteItem(item *Item[T]) {
	b.Lock()
	if b.lookup[item.key] == item {
		delete(b.lookup, item.key)
	}
	b.Unlock()
}

// This is an expensive operation, so we do what we can to optimize it and limit
// the impact it has on concurrent operations. Specifically, we:
// 1 - Do an initial iteration to collect matches. This allows us to do the
//     "expensive" prefix check (on all values) using only a read-lock
// 2 - Do a second iteration, under write lock, for the matched results to do
//     the actual deletion

func (b *bucket[T]) deleteFunc(matches func(key string, item *Item[T]) bool, deletables chan *Item[T]) int {
	items := b.items()
	matched := items[:0]
	for _, item := range items {
		if matches(item.key, item) {
			matched = append(matched, item)
		}
	}

	if len(matched) == 0 {
		// avoid the write lock if we can
		return 0
	}

	// A matched item may have been replaced or removed since the items
	// were collected. Only delete (and report) items that are still the ones
	// stored under their key, so a replacement is never deleted in place of
	// the item that actually matched.
	deleted := matched[:0]
	b.Lock()
	for _, item := range matched {
		if b.lookup[item.key] == item {
			delete(b.lookup, item.key)
			deleted = append(deleted, item)
		}
	}
	b.Unlock()

	// The worker draining deletables may need this bucket's write lock for eviction.
	for _, item := range deleted {
		deletables <- item
	}
	return len(deleted)
}

func (b *bucket[T]) deletePrefix(prefix string, deletables chan *Item[T]) int {
	return b.deleteFunc(func(key string, item *Item[T]) bool {
		return strings.HasPrefix(key, prefix)
	}, deletables)
}

// we expect the caller to have acquired a write lock
func (b *bucket[T]) clear() {
	for _, item := range b.lookup {
		item.promotions = -2
	}
	b.lookup = make(map[string]*Item[T])
}
