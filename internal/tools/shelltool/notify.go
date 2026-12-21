package shelltool

import (
	"fmt"
	"sync"
	"time"
)

// notifier passes the news that background commands have ended to
// Options.OnEnd, and that the memory guard stopped what was left running
// to Options.OnMemoryStop: one call at a time, from a goroutine of its
// own, so that a slow callback holds up nothing but the next piece of news.
type notifier struct {
	fn     func(Ended)
	stopFn func(MemoryStop)
	wg     *sync.WaitGroup // the manager's count of its goroutines

	mu     sync.Mutex
	queue  []*job
	stops  []MemoryStop // the memory guard's news, told after the ends that wait
	busy   bool         // a goroutine is working through queue
	closed bool
	// held says the news is kept and not passed on (hold), until release:
	// what is queued meanwhile stays queued.
	held bool
	// lent counts the Monitors' watchers that are passing lines on now
	// (lend): hold waits for them as for the news.
	lent int
}

// newNotifier makes a notifier that calls fn and stopFn, either of which
// may be nil.
func newNotifier(fn func(Ended), stopFn func(MemoryStop), wg *sync.WaitGroup) *notifier {
	return &notifier{fn: fn, stopFn: stopFn, wg: wg}
}

// takeStops takes the memory guard's news that waits, for a handover.
func (n *notifier) takeStops() []MemoryStop {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := n.stops
	n.stops = nil
	return s
}

// sendStop queues the news that the memory guard stopped what a finished
// command left running. Held news waits with the rest (hold).
func (n *notifier) sendStop(s MemoryStop) {
	if n.stopFn == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	n.stops = append(n.stops, s)
	if !n.busy && !n.held {
		n.busy = true
		n.wg.Add(1)
		go n.work()
	}
}

// send queues the news that j has ended. It is called from the goroutine
// that saw j through, which the manager is already counting.
func (n *notifier) send(j *job) {
	if e := j.ending(); n.fn == nil || e == nil || e.reason == endClosed {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	n.queue = append(n.queue, j)
	if !n.busy && !n.held {
		n.busy = true
		n.wg.Add(1)
		go n.work()
	}
}

// hold keeps the news from being passed on from now: what ends meanwhile
// is queued, and stays unannounced; and the Monitors' lines stay with
// their watchers (lend). It returns once no call of the callback, and no
// watcher's, is under way, or after wait at the most.
func (n *notifier) hold(wait time.Duration) {
	n.mu.Lock()
	n.held = true
	n.mu.Unlock()
	deadline := time.Now().Add(wait)
	for {
		n.mu.Lock()
		busy := n.busy || n.lent > 0
		n.mu.Unlock()
		if !busy || time.Now().After(deadline) {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// lend reports whether a Monitor's watcher may pass lines on now: not
// while the news is held, when they stay with it and go over a handover
// with the command (watcher.hand). A true is paid back with unlend once
// they have been passed on.
func (n *notifier) lend() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.held {
		return false
	}
	n.lent++
	return true
}

// unlend ends what lend allowed.
func (n *notifier) unlend() {
	n.mu.Lock()
	n.lent--
	n.mu.Unlock()
}

// release ends hold: the news that waits is passed on.
func (n *notifier) release() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.held = false
	if !n.busy && !n.closed && len(n.queue)+len(n.stops) > 0 {
		n.busy = true
		n.wg.Add(1)
		go n.work()
	}
}

// work passes on queued news until there is none left.
func (n *notifier) work() {
	defer n.wg.Done()
	for {
		n.mu.Lock()
		if n.closed || n.held || len(n.queue)+len(n.stops) == 0 {
			n.busy = false
			n.mu.Unlock()
			return
		}
		if len(n.queue) == 0 {
			s := n.stops[0]
			n.stops = n.stops[1:]
			n.mu.Unlock()
			n.stopFn(s)
			continue
		}
		j := n.queue[0]
		n.queue = n.queue[1:]
		n.mu.Unlock()
		// A Monitor's last lines go before the news of its end: those
		// its watcher kept while the news was held go now.
		if j.mon != nil {
			j.mon.pass(true)
		}
		// Each end is announced once: if a TaskOutput or a TaskStop has
		// already shown it to the model, there is nothing to add.
		if j.claim() {
			n.fn(j.ended())
		}
	}
}

// telling reports whether news waits to be passed on, or the callback is
// being told now. News that is held (hold) is not on its way anywhere.
func (n *notifier) telling() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.busy || (len(n.queue)+len(n.stops) > 0 && !n.held)
}

// close drops whatever is queued. No new call to the callback starts after
// it returns; one already under way finishes on its own.
func (n *notifier) close() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.closed = true
	n.queue = nil
	n.stops = nil
}

// ended makes the news of the command's end.
func (j *job) ended() Ended {
	what := oneLine(j.description, 80)
	if what == "" {
		what = firstLine(j.command, 80)
	}
	return Ended{
		Task:    j.task(j.m.opt.Now()),
		Summary: fmt.Sprintf("%s (%s) %s", j.taskID(), what, j.how(j.ending())),
		Tail:    j.out.end(j.m.opt.TailChars),
	}
}
