package natsx

import (
	"context"
	"errors"

	"github.com/nats-io/nats.go/jetstream"
)

// maxBytesRequired is the server's error code when the account refuses a stream
// without a maximum size. Synadia Cloud accounts do.
const maxBytesRequired jetstream.ErrorCode = 10113

// Sized creates or updates a stream or bucket, and gives it a maximum size only
// when the account asks for one.
//
// It calls do with 0, which is no size. If the account refuses that, it calls do
// again with the size the stream already has, or with size when it is new. A
// size is never added elsewhere: a stream that reaches one loses its oldest
// messages, and a bucket refuses writes. The size a stream has is kept because
// someone may have raised it, and lowering it deletes messages.
//
// stream is the stream's name. A bucket's is "KV_" and the bucket name.
func Sized[T any](ctx context.Context, js jetstream.JetStream, stream string, size int64, do func(maxBytes int64) (T, error)) (T, error) {
	v, err := do(0)
	var apiErr *jetstream.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode != maxBytesRequired {
		return v, err
	}
	s, lookupErr := js.Stream(ctx, stream)
	switch {
	case lookupErr == nil:
		if has := s.CachedInfo().Config.MaxBytes; has > 0 {
			size = has
		}
	case !errors.Is(lookupErr, jetstream.ErrStreamNotFound):
		return v, errors.Join(err, lookupErr)
	}
	return do(size)
}
