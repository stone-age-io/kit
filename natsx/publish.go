package natsx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// PublishEvent publishes an event to a stream in the shape ADR 0008 rule 3
// decided:
//
//   - v marshals to a JSON object with a "ts" field, an RFC 3339 time. The
//     producer sets it to when the thing happened.
//   - id becomes the Nats-Msg-Id header, so the stream stores a retried
//     publish once within its duplicate window. Use an id that is stable for
//     the event (a record id, a line id), never one made fresh per attempt.
//
// It refuses an event that breaks either rule, so the mistake shows at the
// producer and not in some consumer later.
func PublishEvent(ctx context.Context, js jetstream.JetStream, subject, id string, v any) (*jetstream.PubAck, error) {
	if id == "" {
		return nil, errors.New("natsx: an event needs an id for Nats-Msg-Id")
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("natsx: marshal event: %w", err)
	}
	if err := checkEvent(data); err != nil {
		return nil, err
	}
	ack, err := js.Publish(ctx, subject, data, jetstream.WithMsgID(id))
	if err != nil {
		return nil, fmt.Errorf("natsx: publish %s: %w", subject, err)
	}
	return ack, nil
}

func checkEvent(data []byte) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return errors.New("natsx: an event must be a JSON object")
	}
	raw, ok := obj["ts"]
	if !ok {
		return errors.New(`natsx: an event needs a "ts" field`)
	}
	var ts string
	if err := json.Unmarshal(raw, &ts); err != nil {
		return errors.New(`natsx: "ts" must be an RFC 3339 string`)
	}
	if _, err := time.Parse(time.RFC3339Nano, ts); err != nil {
		return fmt.Errorf(`natsx: "ts" is %q, want an RFC 3339 time`, ts)
	}
	return nil
}
