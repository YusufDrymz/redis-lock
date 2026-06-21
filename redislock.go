package redislock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	mrand "math/rand/v2"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrNotAcquired is returned when a lock cannot be obtained.
// ErrNotHeld is returned when releasing or extending a lock we no longer own.
var (
	ErrNotAcquired = errors.New("redislock: lock not acquired")
	ErrNotHeld     = errors.New("redislock: lock not held")
)

// releaseScript deletes the key only if it still holds our token.
var releaseScript = redis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	return redis.call("del", KEYS[1])
end
return 0
`)

// extendScript renews the TTL only if the key still holds our token.
var extendScript = redis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	return redis.call("pexpire", KEYS[1], ARGV[2])
end
return 0
`)

// Locker acquires locks against a Redis client.
type Locker struct {
	client redis.UniversalClient
	cfg    config
}

// New returns a Locker using the given Redis client.
func New(client redis.UniversalClient, opts ...Option) *Locker {
	cfg := defaults()
	for _, o := range opts {
		o(&cfg)
	}
	return &Locker{client: client, cfg: cfg}
}

// Lock is a held lock identified by a unique token.
type Lock struct {
	client redis.UniversalClient
	key    string
	token  string
}

// TryLock attempts to acquire key once. It returns ErrNotAcquired if the key is
// already held.
func (l *Locker) TryLock(ctx context.Context, key string, ttl time.Duration) (*Lock, error) {
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	ok, err := l.client.SetNX(ctx, key, token, ttl).Result()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotAcquired
	}
	return &Lock{client: l.client, key: key, token: token}, nil
}

// Lock blocks until key is acquired or ctx is done, retrying with a jittered
// interval. It returns ErrNotAcquired if ctx ends first.
func (l *Locker) Lock(ctx context.Context, key string, ttl time.Duration) (*Lock, error) {
	for {
		lock, err := l.TryLock(ctx, key, ttl)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, ErrNotAcquired) {
			return nil, err
		}

		select {
		case <-ctx.Done():
			return nil, ErrNotAcquired
		case <-time.After(l.cfg.retryInterval + jitter(l.cfg.retryInterval)):
		}
	}
}

// Unlock releases the lock, but only if it is still ours. It returns ErrNotHeld
// if the lock had expired and was taken by someone else.
func (lk *Lock) Unlock(ctx context.Context) error {
	res, err := releaseScript.Run(ctx, lk.client, []string{lk.key}, lk.token).Int64()
	if err != nil {
		return err
	}
	if res == 0 {
		return ErrNotHeld
	}
	return nil
}

// Extend renews the lock's TTL, but only if it is still ours.
func (lk *Lock) Extend(ctx context.Context, ttl time.Duration) error {
	res, err := extendScript.Run(ctx, lk.client, []string{lk.key}, lk.token, ttl.Milliseconds()).Int64()
	if err != nil {
		return err
	}
	if res == 0 {
		return ErrNotHeld
	}
	return nil
}

// Token returns the lock's unique token.
func (lk *Lock) Token() string { return lk.token }

// Key returns the locked key.
func (lk *Lock) Key() string { return lk.key }

func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	return time.Duration(mrand.Int64N(int64(d)/2 + 1))
}
