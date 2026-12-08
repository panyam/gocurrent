package gocurrent

import (
	"context"
	"sync"
	"testing"
	"time"
)

// holders enters g once per key, each in its own goroutine, and reports each key whose Enter
// returned. Each holder keeps its slot until release is closed.
func holders(t *testing.T, g *KeyGate[string], release <-chan struct{}, keys ...string) (<-chan string, *sync.WaitGroup) {
	t.Helper()
	entered := make(chan string, len(keys))
	var wg sync.WaitGroup
	for _, k := range keys {
		wg.Go(func() {
			_, done, err := g.Enter(t.Context(), k)
			if err != nil {
				t.Errorf("Enter(%q): %v", k, err)
				return
			}
			entered <- k
			<-release
			done()
		})
	}
	return entered, &wg
}

// enteredWithin collects the keys that enter within d.
func enteredWithin(entered <-chan string, d time.Duration) []string {
	var got []string
	deadline := time.After(d)
	for {
		select {
		case k := <-entered:
			got = append(got, k)
		case <-deadline:
			return got
		}
	}
}

func TestKeyGateLetsSlotsKeysInAtOnce(t *testing.T) {
	for _, tc := range []struct {
		slots, want int
	}{{1, 1}, {2, 2}, {0, 3}} {
		g := NewKeyGate[string](tc.slots)
		release := make(chan struct{})
		entered, wg := holders(t, g, release, "a", "b", "c")
		if got := enteredWithin(entered, 100*time.Millisecond); len(got) != tc.want {
			t.Errorf("slots %d: %d keys entered at once (%v), want %d", tc.slots, len(got), got, tc.want)
		}
		close(release)
		wg.Wait()
	}
}

func TestKeyGateFreesASlotWhenItsLastHolderLeaves(t *testing.T) {
	g := NewKeyGate[string](1)
	_, first, err := g.Enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := g.Enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	entered, wg := holders(t, g, release, "b")
	first()
	first()
	if got := enteredWithin(entered, 100*time.Millisecond); len(got) != 0 {
		t.Errorf("b entered while a still had a holder (%v)", got)
	}
	second()
	if got := enteredWithin(entered, time.Second); len(got) != 1 {
		t.Errorf("b did not enter after a's last holder left (%v)", got)
	}
	close(release)
	wg.Wait()
}

func TestKeyGateHoldersOfOneKeyShareItsSlot(t *testing.T) {
	g := NewKeyGate[string](1)
	release := make(chan struct{})
	entered, wg := holders(t, g, release, "a", "a", "a")
	if got := enteredWithin(entered, 100*time.Millisecond); len(got) != 3 {
		t.Errorf("%d of one key's holders entered at once (%v), want all 3", len(got), got)
	}
	close(release)
	wg.Wait()
}

func TestKeyGateLetsAHolderEnterAnotherKey(t *testing.T) {
	g := NewKeyGate[string](1)
	ctx, done, err := g.Enter(t.Context(), "model")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	entered := make(chan error, 1)
	go func() {
		_, inner, err := g.Enter(ctx, "board")
		if err == nil {
			inner()
		}
		entered <- err
	}()
	select {
	case err := <-entered:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a holder of model waited for board's slot under slots 1")
	}
}

func TestKeyGateHolderOfOneGateWaitsAtAnother(t *testing.T) {
	first, second := NewKeyGate[string](1), NewKeyGate[string](1)
	release := make(chan struct{})
	entered, wg := holders(t, second, release, "x")
	defer func() { close(release); wg.Wait() }()
	<-entered
	ctx, done, err := first.Enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, _, err := second.Enter(ctx, "y"); err == nil {
		t.Error("a holder of one gate passed another gate whose slot was taken")
	}
}

func TestKeyGateWaiterStopsWithItsContext(t *testing.T) {
	g := NewKeyGate[string](1)
	release := make(chan struct{})
	entered, wg := holders(t, g, release, "a")
	<-entered
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := g.Enter(ctx, "b"); err != context.DeadlineExceeded {
		t.Errorf("Enter(b) behind a = %v, want context.DeadlineExceeded", err)
	}
	close(release)
	wg.Wait()
}

func TestNilKeyGateLetsEveryoneIn(t *testing.T) {
	var g *KeyGate[string]
	ctx, done, err := g.Enter(t.Context(), "a")
	if err != nil || ctx != t.Context() {
		t.Fatalf("nil gate Enter = %v, %v; want the same context and no error", ctx, err)
	}
	done()
}

func TestKeyGateReleasedContextWaitsLikeAnyOther(t *testing.T) {
	g := NewKeyGate[string](1)
	ctx, done, err := g.Enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	done()
	_, holdB, err := g.Enter(t.Context(), "b")
	if err != nil {
		t.Fatal(err)
	}
	defer holdB()
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, _, err := g.Enter(ctx, "c"); err != context.DeadlineExceeded {
		t.Errorf("Enter(c) with a released context while b holds the slot = %v, want context.DeadlineExceeded", err)
	}
}

func TestKeyGateWaiterThatStopsGetsACallableFunc(t *testing.T) {
	g := NewKeyGate[string](1)
	_, holdA, err := g.Enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	defer holdA()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, done, err := g.Enter(ctx, "b")
	if err != context.Canceled {
		t.Fatalf("Enter(b) with a cancelled context = %v, want context.Canceled", err)
	}
	if done == nil {
		t.Fatal("Enter returned a nil func with its error")
	}
	done()
}
