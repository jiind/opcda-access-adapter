package opcua

import (
	"slices"
	"sync"
)

// sessionPublishQueue grants outstanding requests a turn in arrival order.
// The listener's connection limits bound the number of entries.
type sessionPublishQueue struct {
	mu      sync.Mutex
	waiting map[string][]chan struct{}
}

// enqueue returns a signal that closes when the request can take a response.
// The caller invokes complete once after replying or canceling.
func (q *sessionPublishQueue) enqueue(session string) (ready <-chan struct{}, complete func()) {
	turn := make(chan struct{})
	q.mu.Lock()
	if q.waiting == nil {
		q.waiting = make(map[string][]chan struct{})
	}
	queue := q.waiting[session]
	if len(queue) == 0 {
		close(turn)
	}
	q.waiting[session] = append(queue, turn)
	q.mu.Unlock()

	return turn, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		queue := q.waiting[session]
		position := slices.Index(queue, turn)
		queue = slices.Delete(queue, position, position+1)
		if len(queue) == 0 {
			delete(q.waiting, session)
			return
		}
		q.waiting[session] = queue
		if position == 0 {
			close(queue[0])
		}
	}
}
