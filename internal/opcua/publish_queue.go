package opcua

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
)

var errPublishQueueFull = errors.New("the Publish request queue is full")

const (
	publishWaiting uint32 = iota
	publishAnswering
	publishReplaced
)

type queuedPublish struct {
	turn   chan struct{}
	done   chan struct{}
	cancel context.CancelCauseFunc
	state  atomic.Uint32
}

// beginResponse reserves a request before its notification is consumed.
func (p *queuedPublish) beginResponse() error {
	if p.state.CompareAndSwap(publishWaiting, publishAnswering) || p.state.Load() == publishAnswering {
		return nil
	}
	return errPublishQueueFull
}

// sessionPublishQueue preserves request order within a session and bounds the
// number of requests held by each transport.
type sessionPublishQueue struct {
	mu         sync.Mutex
	sessions   map[string][]*queuedPublish
	transports map[*connectionState][]*queuedPublish
}

// enqueue either reserves a slot or wakes the oldest waiting request with a
// queue-full fault. Its completion makes a slot available to the new request.
func (q *sessionPublishQueue) enqueue(session string, transport *connectionState, cancel context.CancelCauseFunc, limit int) (*queuedPublish, <-chan struct{}) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.sessions == nil {
		q.sessions = make(map[string][]*queuedPublish)
		q.transports = make(map[*connectionState][]*queuedPublish)
	}
	onTransport := q.transports[transport]
	if len(onTransport) >= limit {
		for _, request := range onTransport {
			if request.state.CompareAndSwap(publishWaiting, publishReplaced) {
				request.cancel(errPublishQueueFull)
				return nil, request.done
			}
		}
		// A request that is already sending its response will free its slot
		// when the bounded write completes.
		return nil, onTransport[0].done
	}

	request := &queuedPublish{turn: make(chan struct{}), done: make(chan struct{}), cancel: cancel}
	inSession := q.sessions[session]
	if len(inSession) == 0 {
		close(request.turn)
	}
	q.sessions[session] = append(inSession, request)
	q.transports[transport] = append(onTransport, request)
	transport.publishing.Add(1)
	return request, nil
}

// complete releases the request, wakes the next request in its session, and
// reports whether the transport has no held requests left.
func (q *sessionPublishQueue) complete(session string, transport *connectionState, request *queuedPublish) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	inSession := q.sessions[session]
	position := slices.Index(inSession, request)
	inSession = slices.Delete(inSession, position, position+1)
	if len(inSession) == 0 {
		delete(q.sessions, session)
	} else {
		q.sessions[session] = inSession
		if position == 0 {
			close(inSession[0].turn)
		}
	}

	onTransport := q.transports[transport]
	position = slices.Index(onTransport, request)
	onTransport = slices.Delete(onTransport, position, position+1)
	if len(onTransport) == 0 {
		delete(q.transports, transport)
	} else {
		q.transports[transport] = onTransport
	}
	idle := transport.publishing.Add(-1) == 0
	close(request.done)
	return idle
}
