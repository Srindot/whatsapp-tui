package messages

// event_handler.go — extracted from session_manager.go (audit A2-A3).
// Contains the WhatsApp event handler, message extraction, and contact
// name resolution logic.

import (
	"container/heap"
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type eventHandler struct {
	sm *SessionManager

	offlineStart time.Time // when the server began sending what was missed
}

func (eh *eventHandler) Handle(evt interface{}) {
	switch v := evt.(type) {
	case *events.Message:
		eh.handleMessage(v)
	case *events.MediaRetry:
		gotMediaRetry(v)
	case *events.Connected:
		eh.sm.mu.Lock()
		eh.sm.reconnecting = false
		eh.sm.loggedOut = false
		eh.sm.mu.Unlock()
		eh.sm.StatusChannel <- StatusMsg{true, nil}
		go eh.sm.syncContacts()
		go eh.sm.loadGroupNames()
	case *events.Contact, *events.PushName:
		eh.sm.scheduleNameRefresh()
	case *events.Receipt:
		eh.sm.handleReceipt(v)
	case *events.DeleteForMe:
		eh.sm.handleDeleteForMe(v)
	case *events.DeleteChat:
		eh.sm.handleDeleteChat(v)
	case *events.Archive:
		archived := v.Action.GetArchived()
		eh.sm.setChatFlags(v.JID, &archived, nil)
	case *events.Pin:
		pinned := v.Action.GetPinned()
		eh.sm.setChatFlags(v.JID, nil, &pinned)
	case *events.MarkChatAsRead:
		// read (or marked unread) on your phone or another device
		eh.sm.setChatRead(v.JID, v.Action.GetRead())
	case *events.Disconnected:
		eh.sm.StatusChannel <- StatusMsg{false, nil}
		// Attempt auto-reconnect unless logged out or already reconnecting
		eh.sm.mu.Lock()
		shouldReconnect := !eh.sm.loggedOut && !eh.sm.reconnecting && eh.sm.started
		if shouldReconnect {
			eh.sm.reconnecting = true
		}
		eh.sm.mu.Unlock()
		if shouldReconnect {
			go eh.sm.scheduleReconnect()
		}
	case *events.LoggedOut:
		eh.sm.mu.Lock()
		eh.sm.loggedOut = true
		eh.sm.mu.Unlock()
		eh.sm.StatusChannel <- StatusMsg{false, nil}
		reasonText := fmt.Sprintf("%v", v.Reason)
		eh.sm.uiHandler.PrintText("Logged out: " + reasonText)
	case *events.OfflineSyncPreview:
		eh.offlineStart = time.Now()
		eh.sm.debugf("catching up: %d messages, %d receipts, %d notifications, %d app changes missed",
			v.Messages, v.Receipts, v.Notifications, v.AppDataChanges)
	case *events.OfflineSyncCompleted:
		if !eh.offlineStart.IsZero() {
			eh.sm.debugf("caught up: %d events in %v", v.Count, time.Since(eh.offlineStart).Round(time.Millisecond))
		}
	case *events.HistorySync:
		go eh.sm.processHistorySync(v.Data)
	}
}

// extractMessageContent extracts display text and chat-list preview from a
// whatsmeow Message proto. This is a pure function with no side effects,
// making it easy to test.
func extractMessageContent(msg *waE2E.Message) (text, preview string) {
	if msg == nil {
		return "", ""
	}

	// 1. Extended text (replies, link previews, formatted text)
	if ext := msg.GetExtendedTextMessage(); ext != nil {
		t := ext.GetText()
		if t != "" {
			return t, truncatePreview(t)
		}
	}

	// 2. Image
	if img := msg.GetImageMessage(); img != nil {
		c := img.GetCaption()
		if c != "" {
			return "[IMAGE] " + c, "[IMAGE] " + c
		}
		return "[IMAGE]", "[IMAGE]"
	}

	// 3. Video / GIF
	if vid := msg.GetVideoMessage(); vid != nil {
		tag := "[VIDEO]"
		if vid.GetGifPlayback() {
			tag = "[GIF]"
		}
		c := vid.GetCaption()
		if c != "" {
			return tag + " " + c, tag + " " + c
		}
		return tag, tag
	}

	// 4. Audio / Voice note
	if aud := msg.GetAudioMessage(); aud != nil {
		if aud.GetPTT() {
			secs := aud.GetSeconds()
			if secs > 0 {
				t := fmt.Sprintf("[VOICE NOTE] %ds", secs)
				return t, t
			}
			return "[VOICE NOTE]", "[VOICE NOTE]"
		}
		secs := aud.GetSeconds()
		if secs > 0 {
			t := fmt.Sprintf("[AUDIO] %ds", secs)
			return t, t
		}
		return "[AUDIO]", "[AUDIO]"
	}

	// 5. Document
	if doc := msg.GetDocumentMessage(); doc != nil {
		name := doc.GetFileName()
		if name == "" {
			name = doc.GetTitle()
		}
		if name != "" {
			return "[DOCUMENT] " + name, "[DOCUMENT] " + name
		}
		return "[DOCUMENT]", "[DOCUMENT]"
	}

	// 6. Sticker
	if msg.GetStickerMessage() != nil {
		return "[STICKER]", "[STICKER]"
	}

	// 7. Contact
	if con := msg.GetContactMessage(); con != nil {
		name := con.GetDisplayName()
		if name != "" {
			return "[CONTACT] " + name, "[CONTACT] " + name
		}
		return "[CONTACT]", "[CONTACT]"
	}

	// 8. Location
	if loc := msg.GetLocationMessage(); loc != nil {
		name := loc.GetName()
		if name == "" {
			name = loc.GetAddress()
		}
		if name != "" {
			t := fmt.Sprintf("[LOCATION] %s (%.4f, %.4f)", name, loc.GetDegreesLatitude(), loc.GetDegreesLongitude())
			return t, "[LOCATION] " + name
		}
		t := fmt.Sprintf("[LOCATION] (%.4f, %.4f)", loc.GetDegreesLatitude(), loc.GetDegreesLongitude())
		return t, t
	}

	// 9. Reaction
	if react := msg.GetReactionMessage(); react != nil {
		emoji := react.GetText()
		if emoji != "" {
			return "[REACTION] " + emoji, "[REACTION] " + emoji
		}
		return "[REACTION]", "[REACTION]"
	}

	// 10. Poll
	if p := pollCreation(msg); p != nil {
		t := "[POLL] " + p.GetName()
		return t, truncatePreview(t)
	}

	// 11. Plain text (fallback — must come last)
	if t := msg.GetConversation(); t != "" {
		return t, truncatePreview(t)
	}

	return "", ""
}

// truncatePreview shortens text for the chat list preview column.
func truncatePreview(s string) string {
	const maxLen = 80
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

// processIncomingMessage handles all common steps for any received message:
// build Message struct → persist to DB → update PQ → UI update → notification.
func (eh *eventHandler) processIncomingMessage(evt *events.Message, text, preview string) {
	if text == "" {
		return // nothing to process
	}

	chatJID := evt.Info.Chat.String()
	timestamp := uint64(evt.Info.Timestamp.Unix())

	mediaType, media := extractMedia(evt.Message)
	msg := Message{
		Id:           evt.Info.ID,
		ChatId:       chatJID,
		FromMe:       evt.Info.IsFromMe,
		Timestamp:    timestamp,
		Text:         text,
		ContactId:    evt.Info.Sender.String(),
		ContactName:  eh.getContactName(evt.Info.Sender),
		ContactShort: eh.getContactShort(evt.Info.Sender),
		MediaType:    mediaType,
		Media:        media,
	}
	quoteOf(&msg, evt.Message)
	if evt.Info.IsFromMe {
		msg.Status = StatusSent // sent from your phone
	}

	// A copy WhatsApp re-sent (late receipt, retry, reconnect) is stored
	// again but mustn't count as unread or notify a second time.
	_, err := eh.sm.db.GetMessage(msg.Id)
	duplicate := err == nil

	// Persist message
	if err := eh.sm.db.AddMessage(msg); err != nil {
		eh.sm.uiHandler.PrintError(fmt.Errorf("failed to save message: %v", err))
	}

	// Name a chat only when it's new (and never wait on the network for
	// it), before taking the write lock: naming takes mu itself.
	eh.sm.mu.RLock()
	known := eh.sm.convByJID[chatJID] != nil
	eh.sm.mu.RUnlock()
	chatName := ""
	if !known {
		chatName = eh.sm.quickChatName(evt.Info.Chat)
	}
	mentionsMe := !evt.Info.IsFromMe && eh.sm.mentionsMe(evt.Message) // same: takes mu

	// Update priority queue and conversation
	eh.sm.mu.Lock()
	conv := eh.sm.convByJID[chatJID]
	var toUpsert Conversation
	if conv != nil {
		conv.LastMsgTime = int64(timestamp)
		conv.Preview = preview
		if evt.Info.IsFromMe {
			// writing in a chat (e.g. from your phone) means you've read it,
			// as on the phone
			conv.Unread, conv.Mentioned = 0, false
		} else if !duplicate {
			conv.Unread++
		}
		conv.Mentioned = conv.Mentioned || mentionsMe
		eh.sm.priorityQueue.Update(conv, conv.LastMsgTime, conv.IsPinned)
		toUpsert = *conv
	} else {
		unread := uint16(0)
		if !evt.Info.IsFromMe {
			unread = 1
		}
		newConv := &Conversation{
			JID:         chatJID,
			Name:        chatName,
			LastMsgTime: int64(timestamp),
			Preview:     preview,
			Unread:      unread,
			IsPinned:    false,
			Mentioned:   mentionsMe,
		}
		heap.Push(&eh.sm.priorityQueue, newConv)
		eh.sm.convByJID[chatJID] = newConv
		toUpsert = *newConv
	}
	safeList := eh.sm.snapshotPQ()
	eh.sm.mu.Unlock()

	// DB write outside lock
	if err := eh.sm.db.UpsertConversation(toUpsert); err != nil {
		eh.sm.uiHandler.PrintError(fmt.Errorf("upsert conversation: %v", err))
	}

	// UI: show in current chat or send notification
	eh.sm.mu.RLock()
	isCurrent := chatJID == eh.sm.currentReceiver
	eh.sm.mu.RUnlock()

	if isCurrent {
		one := []Message{msg}
		eh.sm.resolveMentions(one)
		eh.sm.attachPolls(one)
		eh.sm.uiHandler.NewMessage(one[0])
	} else if !evt.Info.IsFromMe && !duplicate && timestamp > uint64(time.Now().Unix()-30) &&
		eh.sm.notifier.allow(chatJID, msg.Id, time.Now()) {
		senderName := eh.getContactShort(evt.Info.Sender)
		if senderName == "" {
			senderName = "New Message"
		}
		eh.sm.notifier.show(senderName, text, eh.sm.uiHandler.PrintError)
	}

	// Update chat list ordering
	eh.sm.uiHandler.UpdateChatList(safeList)
}

// Handle incoming messages — dispatches to extractMessageContent then processIncomingMessage.
func (eh *eventHandler) handleMessage(evt *events.Message) {
	// messages are handled one at a time: a slow one holds up the rest
	defer func(start time.Time) {
		if d := time.Since(start); d > 250*time.Millisecond {
			eh.sm.debugf("slow message %s in %s: %v", evt.Info.ID, evt.Info.Chat, d.Round(time.Millisecond))
		}
	}(time.Now())
	// votes are encrypted for the addresses as received (often LIDs)
	if eh.sm.handlePollVote(context.Background(), evt) {
		eh.sm.canonicalSource(context.Background(), &evt.Info.MessageSource)
		eh.sm.refreshIfOpen(evt.Info.Chat.String())
		return
	}
	eh.sm.storePollKey(evt.Info, evt.Message)
	eh.sm.canonicalSource(context.Background(), &evt.Info.MessageSource)
	if r := evt.Message.GetReactionMessage(); r != nil {
		eh.sm.handleReaction(evt.Info.Chat.String(), evt.Info.Sender, evt.Info.IsFromMe, r)
		return
	}
	if pm := evt.Message.GetProtocolMessage(); pm != nil && pm.GetType() == waE2E.ProtocolMessage_REVOKE {
		eh.sm.handleRevoke(evt.Info.Chat.String(), pm, evt.Info.IsFromMe)
		return
	}
	if id, text, ok := editOf(evt.Message); ok {
		eh.sm.handleEdit(evt.Info.Chat.String(), id, text)
		return
	}
	text, preview := extractMessageContent(evt.Message)
	eh.processIncomingMessage(evt, text, preview)
}

// Helper to get contact name
func (eh *eventHandler) getContactName(jid types.JID) string {
	return eh.sm.contactName(context.Background(), jid)
}

// getContactShort is the sender name shown on messages; the same as the
// contact name (saved name, "~ push name" or number).
func (eh *eventHandler) getContactShort(jid types.JID) string {
	return eh.getContactName(jid)
}
