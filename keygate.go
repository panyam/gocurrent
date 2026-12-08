package gocurrent

import (
	"context"
	"sync"
)

// KeyGate limits how many keys do work at once, while any number of callers share one key's slot.
//
// A server opening documents is the case it was written for. Each document is expensive to load,
// so a burst of first opens should load a few documents at a time rather than all of them at once
// in memory. Five readers opening one document still share one slot, though, and so do the
// separate pieces of work that load it.
//
// Usage:
//
//	gate := NewKeyGate[string](4)
//	ctx, done, err := gate.Enter(ctx, docID)
//	if err != nil {
//		return err // ctx ended while waiting for a slot
//	}
//	defer done()
//	load(ctx, docID)
//
// Enter marks the context it returns as holding a slot of this gate. A call to Enter with that
// context, for any key, takes no second slot and returns at once. So a load that loads another
// document as part of its own work never waits on itself, even with one slot. The mark belongs to
// one gate: a holder of one gate still waits at another.
//
// A nil *KeyGate, or one made with slots <= 0, sets no limit, and Enter returns at once. This lets
// a caller keep a *KeyGate field and call Enter without checking whether a limit was configured.
type KeyGate[K comparable] struct {
	mu    sync.Mutex
	slots int
	// held counts the callers holding each key's slot.
	held map[K]int
	// changed is closed and replaced whenever a key takes or frees a slot, waking the callers that
	// wait for one.
	changed chan struct{}
}

// keyGateHeld marks a context whose caller holds a slot of the gate it points to.
type keyGateHeld struct{ gate any }

// NewKeyGate makes a gate that lets at most slots keys hold a slot at once. slots <= 0 sets no
// limit.
func NewKeyGate[K comparable](slots int) *KeyGate[K] {
	return &KeyGate[K]{slots: slots, held: map[K]int{}, changed: make(chan struct{})}
}

// Enter waits until key holds a slot, and returns the context to do key's work under and a func
// that gives the slot back. The slot frees when the last caller holding it calls its func. Each
// returned func is safe to call more than once, and only its first call counts.
//
// key's slot is taken at once when key already holds one, when fewer than slots keys hold one, or
// when ctx came from an earlier Enter on this gate. Otherwise Enter waits. If ctx ends first, Enter
// returns ctx's error, a nil func and no slot.
//
// Waiting callers are not served in order: when a slot frees, any of them may take it.
func (g *KeyGate[K]) Enter(ctx context.Context, key K) (context.Context, func(), error) {
	if g == nil || g.slots <= 0 || ctx.Value(keyGateHeld{g}) != nil {
		return ctx, func() {}, nil
	}
	for {
		g.mu.Lock()
		if g.held[key] > 0 || len(g.held) < g.slots {
			if g.held[key] == 0 {
				g.wake()
			}
			g.held[key]++
			g.mu.Unlock()
			break
		}
		wait := g.changed
		g.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx, nil, ctx.Err()
		}
	}
	var once sync.Once
	return context.WithValue(ctx, keyGateHeld{g}, true), func() { once.Do(func() { g.leave(key) }) }, nil
}

// leave ends one caller's hold on key, and frees key's slot after the last.
func (g *KeyGate[K]) leave(key K) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held[key]--
	if g.held[key] == 0 {
		delete(g.held, key)
		g.wake()
	}
}

// wake tells every waiting caller the slots changed. Call it holding mu.
func (g *KeyGate[K]) wake() {
	close(g.changed)
	g.changed = make(chan struct{})
}
