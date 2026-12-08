package messages

import (
	"sync"
	"time"
)

// notifyCooldown is the least time between two notifications for one chat:
// a burst of messages shows one notification, not a stack of them.
const notifyCooldown = 10 * time.Second

// notifier decides which messages get a desktop notification. WhatsApp
// re-sends a message when its receipt is late, and each copy used to
// notify again.
type notifier struct {
	mu   sync.Mutex
	seen map[string]time.Time // message ID -> when it was notified
	last map[string]time.Time // chat -> last notification
	send func(title, text string) error
}

// allow reports whether message id of chat should notify now, and records
// it when so.
func (n *notifier) allow(chat, id string, now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.seen == nil {
		n.seen, n.last = map[string]time.Time{}, map[string]time.Time{}
	}
	if _, ok := n.seen[id]; ok {
		return false
	}
	n.seen[id] = now
	if now.Sub(n.last[chat]) < notifyCooldown {
		return false
	}
	n.last[chat] = now
	if len(n.seen) > 2000 {
		for k, t := range n.seen {
			if now.Sub(t) > time.Hour {
				delete(n.seen, k)
			}
		}
	}
	return true
}

// clear forgets chat's cooldown: once you've opened it, the next message
// notifies again.
func (n *notifier) clear(chat string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.last, chat)
}

// show notifies in the background: a slow notification daemon would
// otherwise hold up the message's receipt, and WhatsApp would re-send it.
func (n *notifier) show(title, text string, onErr func(error)) {
	send := n.send
	if send == nil {
		send = notify
	}
	go func() {
		if err := send(title, text); err != nil {
			onErr(err)
		}
	}()
}
