package drive

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// cdp speaks Chrome's DevTools protocol on the browser's pipe
// (--remote-debugging-pipe): it writes to the browser's descriptor 3 and
// reads its 4, each message JSON ended by a NUL. Nothing else on the machine
// can reach a browser that way, as it could a port.
type cdp struct {
	w io.WriteCloser
	r *bufio.Reader

	wmu  sync.Mutex
	mu   sync.Mutex
	next int64
	wait map[int64]chan cdpMessage
	err  error
	done chan struct{}

	// event is handed each event as it comes, on the reading goroutine.
	event func(m cdpMessage)
}

// cdpMessage is one message either way: a command, its answer, or an
// event.
type cdpMessage struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// newCDP speaks on w and r, and hands events to event.
func newCDP(w io.WriteCloser, r io.Reader, event func(cdpMessage)) *cdp {
	c := &cdp{w: w, r: bufio.NewReaderSize(r, 1<<20), wait: map[int64]chan cdpMessage{}, done: make(chan struct{}), event: event}
	go c.read()
	return c
}

// maxMessage is the most of one message of the browser's that is read: a
// screenshot is the largest that is asked for. One longer is let go, and
// what waited for it is not answered (its own time runs out).
const maxMessage = 64 << 20

// errTooLong says the browser's message was longer than maxMessage.
var errTooLong = errors.New("a message of the browser's was too long")

// message reads the browser's next message, without the NUL that ends it.
func (c *cdp) message() ([]byte, error) {
	var msg []byte
	over := false
	for {
		part, err := c.r.ReadSlice(0)
		if !over {
			if len(msg)+len(part) > maxMessage {
				over, msg = true, nil
			} else {
				msg = append(msg, part...)
			}
		}
		switch {
		case err == bufio.ErrBufferFull:
			continue
		case err != nil:
			return nil, err
		case over:
			return nil, errTooLong
		}
		return msg[:len(msg)-1], nil
	}
}

func (c *cdp) read() {
	var err error
	for {
		var b []byte
		if b, err = c.message(); err == errTooLong {
			continue
		} else if err != nil {
			break
		}
		var m cdpMessage
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.ID == 0 {
			if c.event != nil {
				c.event(m)
			}
			continue
		}
		c.mu.Lock()
		ch := c.wait[m.ID]
		delete(c.wait, m.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
	if errors.Is(err, io.EOF) {
		err = errors.New("the browser went away")
	}
	c.mu.Lock()
	c.err = err
	for _, ch := range c.wait {
		close(ch)
	}
	c.wait = nil
	c.mu.Unlock()
	close(c.done)
}

// call sends method with params to the session (the browser itself for
// ""), and puts its result in out when out is not nil.
func (c *cdp) call(ctx context.Context, session, method string, params, out any) error {
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		raw = b
	}
	ch := make(chan cdpMessage, 1)
	c.mu.Lock()
	if c.wait == nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.next++
	id := c.next
	c.wait[id] = ch
	c.mu.Unlock()
	b, err := json.Marshal(cdpMessage{ID: id, Method: method, SessionID: session, Params: raw})
	if err == nil {
		c.wmu.Lock()
		_, err = c.w.Write(append(b, 0))
		c.wmu.Unlock()
	}
	if err != nil {
		c.forget(id)
		return err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			c.mu.Lock()
			err := c.err
			c.mu.Unlock()
			return err
		}
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if out != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	}
}

func (c *cdp) forget(id int64) {
	c.mu.Lock()
	if c.wait != nil {
		delete(c.wait, id)
	}
	c.mu.Unlock()
}

// close stops speaking: the browser reads the end of its descriptor 3.
func (c *cdp) close() { _ = c.w.Close() }
