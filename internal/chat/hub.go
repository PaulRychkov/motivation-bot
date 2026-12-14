package chat

import "sync"

const backlog = 512

type Hub struct {
	mu      sync.Mutex
	viewers map[chan []byte]struct{}
}

func NewHub() *Hub { return &Hub{viewers: map[chan []byte]struct{}{}} }

func (h *Hub) Join() (events <-chan []byte, leave func()) {
	viewer := make(chan []byte, backlog)
	h.mu.Lock()
	h.viewers[viewer] = struct{}{}
	h.mu.Unlock()
	return viewer, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.drop(viewer)
	}
}

func (h *Hub) drop(viewer chan []byte) {
	if _, ok := h.viewers[viewer]; ok {
		delete(h.viewers, viewer)
		close(viewer)
	}
}

func (h *Hub) Publish(event []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for viewer := range h.viewers {
		select {
		case viewer <- event:
		default:
			h.drop(viewer)
		}
	}
}
