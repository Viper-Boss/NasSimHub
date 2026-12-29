package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	nkn "github.com/nknorg/nkn-sdk-go"
)

var chatWake = make(chan struct{}, 1)

// Only messages that have never been handed to the SDK can be retried.
// Reserve the uncertain result on disk before sending, so neither a lost
// reply nor a crash can replay a message. Only a peer ACK proves delivery.
func encodeChat(msg nknChatMessage, file *chatUpload) ([]byte, error) {
	envelope := nknChatEnvelope{Type: nknChatType, ID: msg.ID, Text: msg.Text, File: file}
	limit := nknChatMaxPayload
	if file != nil {
		envelope.Type = chatMediaType
		limit = chatWireLimit
	}
	data, err := json.Marshal(envelope)
	if err != nil || len(data) > limit {
		return nil, errors.New("oversized chat envelope")
	}
	return data, nil
}

func nextQueued() (nknChatMessage, bool) {
	nknChatMessages.mu.Lock()
	defer nknChatMessages.mu.Unlock()
	for _, m := range nknChatMessages.mem {
		if m.Dir == "out" && m.Status == "queued" {
			return m, true
		}
	}
	return nknChatMessage{}, false
}

func claimChat(m nknChatMessage, owner string, now time.Time) ([]byte, error) {
	nknChatMessages.mu.Lock()
	defer nknChatMessages.mu.Unlock()
	if owner == "" || m.Owner != owner || now.Unix()-m.Ts >= 86400 {
		_, err := reviseChatHistory(m.Peer, m.ID, "expired")
		return nil, err
	}
	var upload *chatUpload
	if m.File != nil {
		dir, ok := apiChatDir()
		if !ok {
			return nil, errors.New("chat unavailable")
		}
		data, err := readChatFile(dir, m.File)
		if err != nil {
			_, err = reviseChatHistory(m.Peer, m.ID, "expired")
			return nil, err
		}
		upload = &chatUpload{Name: m.File.Name, Data: data}
	}
	payload, err := encodeChat(m, upload)
	if err != nil {
		return nil, err
	}
	changed, err := reviseChatHistory(m.Peer, m.ID, "unknown")
	if changed != 1 || err != nil {
		return nil, err
	}
	return payload, nil
}

func dispatchChat(m nknChatMessage, owner string, now time.Time, send func(string, []byte) error) error {
	payload, err := claimChat(m, owner, now)
	if err != nil || payload == nil {
		return err
	}
	if err = send(m.Peer, payload); err != nil {
		return err
	}
	nknChatMessages.mu.Lock()
	defer nknChatMessages.mu.Unlock()
	_, err = reviseChatHistory(m.Peer, m.ID, "sent")
	return err
}

func (api *API) watchChatOutbox(ctx context.Context) {
	timer := time.NewTicker(30 * time.Second)
	defer timer.Stop()
	for ctx.Err() == nil {
		for i := 0; i < 32 && ctx.Err() == nil; i++ {
			m, ok := nextQueued()
			if !ok {
				break
			}
			if time.Now().Unix()-m.Ts >= 86400 {
				if _, err := claimChat(m, "", time.Now()); err != nil {
					break
				}
				continue
			}
			seed, err := api.managedNKNSeed()
			if err != nil {
				break
			}
			client, err := api.homeSIMNKNClient(seed)
			if err != nil || ctx.Err() != nil {
				break
			}
			current, err := api.managedNKNSeed()
			if err != nil || nknClientCacheKey(seed) != nknClientCacheKey(current) {
				break
			}
			err = dispatchChat(m, nknClientCacheKey(seed), time.Now(), func(peer string, data []byte) error {
				_, err := client.client.Send(nkn.NewStringArray(peer), data, &nkn.MessageConfig{Unencrypted: false, NoReply: true, MaxHoldingSeconds: 86400})
				return err
			})
			if err != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-chatWake:
		case <-timer.C:
		}
	}
}
