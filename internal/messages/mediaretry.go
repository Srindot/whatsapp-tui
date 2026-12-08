package messages

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waMmsRetry"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// WhatsApp's servers keep media for a few weeks. After that a download fails
// (404/410) and the phone that has the file must upload it again: we ask it
// with a media retry receipt and download from the new path it sends back.

const mediaRetryWait = 40 * time.Second

// mediaRetries holds who waits for the answer to a retry, by message id.
var mediaRetries = struct {
	sync.Mutex
	wait map[string]chan *events.MediaRetry
}{wait: map[string]chan *events.MediaRetry{}}

// gotMediaRetry hands the phone's answer to whoever asked.
func gotMediaRetry(evt *events.MediaRetry) {
	mediaRetries.Lock()
	ch := mediaRetries.wait[evt.MessageID]
	mediaRetries.Unlock()
	if ch != nil {
		select {
		case ch <- evt:
		default:
		}
	}
}

// expiredMedia tells whether err means the server no longer has the file.
func expiredMedia(err error) bool {
	return errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith404) ||
		errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith410) ||
		errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith403) ||
		errors.Is(err, whatsmeow.ErrNoURLPresent)
}

// downloadable is the media part of pm, whose path a retry updates.
func downloadable(pm *waE2E.Message) (whatsmeow.DownloadableMessage, func(string)) {
	switch {
	case pm.GetImageMessage() != nil:
		m := pm.GetImageMessage()
		return m, func(p string) { m.DirectPath = &p }
	case pm.GetVideoMessage() != nil:
		m := pm.GetVideoMessage()
		return m, func(p string) { m.DirectPath = &p }
	case pm.GetAudioMessage() != nil:
		m := pm.GetAudioMessage()
		return m, func(p string) { m.DirectPath = &p }
	case pm.GetDocumentMessage() != nil:
		m := pm.GetDocumentMessage()
		return m, func(p string) { m.DirectPath = &p }
	case pm.GetStickerMessage() != nil:
		m := pm.GetStickerMessage()
		return m, func(p string) { m.DirectPath = &p }
	case pm.GetDocumentWithCaptionMessage().GetMessage() != nil:
		return downloadable(pm.GetDocumentWithCaptionMessage().GetMessage())
	}
	return nil, nil
}

// retryMedia asks the phone to upload msg's media again, then downloads it.
func (sm *SessionManager) retryMedia(ctx context.Context, client *whatsmeow.Client, msg Message, pm *waE2E.Message) ([]byte, error) {
	media, setPath := downloadable(pm)
	if media == nil || len(media.GetMediaKey()) == 0 {
		return nil, errors.New("WhatsApp no longer has this file")
	}
	chat, err := types.ParseJID(msg.ChatId)
	if err != nil {
		return nil, err
	}
	info := types.MessageInfo{ID: msg.Id, MessageSource: types.MessageSource{
		Chat: chat, IsFromMe: msg.FromMe, IsGroup: chat.Server == types.GroupServer,
	}}
	if s, err := types.ParseJID(msg.ContactId); err == nil {
		info.Sender = s
	}

	ch := make(chan *events.MediaRetry, 1)
	mediaRetries.Lock()
	mediaRetries.wait[msg.Id] = ch
	mediaRetries.Unlock()
	defer func() {
		mediaRetries.Lock()
		delete(mediaRetries.wait, msg.Id)
		mediaRetries.Unlock()
	}()

	if err := client.SendMediaRetryReceipt(ctx, &info, media.GetMediaKey()); err != nil {
		return nil, fmt.Errorf("ask for the file again: %w", err)
	}
	wait, cancel := context.WithTimeout(ctx, mediaRetryWait)
	defer cancel()
	var evt *events.MediaRetry
	select {
	case evt = <-ch:
	case <-wait.Done():
		return nil, errors.New("the file expired on WhatsApp and the phone that has it didn't send it again (is it online?)")
	}
	notif, err := whatsmeow.DecryptMediaRetryNotification(evt, media.GetMediaKey())
	if errors.Is(err, whatsmeow.ErrMediaNotAvailableOnPhone) {
		return nil, errors.New("the file expired on WhatsApp and the phone no longer has it")
	}
	if err != nil {
		return nil, fmt.Errorf("ask for the file again: %w", err)
	}
	if notif.GetResult() != waMmsRetry.MediaRetryNotification_SUCCESS || notif.GetDirectPath() == "" {
		return nil, errors.New("the file expired on WhatsApp and the phone no longer has it")
	}
	setPath(notif.GetDirectPath())
	return client.DownloadAny(ctx, pm)
}
