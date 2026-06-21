package redislock

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newClient(t *testing.T) *redis.Client {
	t.Helper()
	mr := miniredis.RunT(t)
	return redis.NewClient(&redis.Options{Addr: mr.Addr()})
}

func TestTryLock_AcquiresOnceThenBlocks(t *testing.T) {
	c := newClient(t)
	l := New(c)
	ctx := context.Background()

	lock, err := l.TryLock(ctx, "job", time.Minute)
	require.NoError(t, err)
	require.NotEmpty(t, lock.Token())

	_, err = l.TryLock(ctx, "job", time.Minute)
	assert.ErrorIs(t, err, ErrNotAcquired)
}

func TestUnlock_ReleasesOwnLock(t *testing.T) {
	c := newClient(t)
	l := New(c)
	ctx := context.Background()

	lock, err := l.TryLock(ctx, "job", time.Minute)
	require.NoError(t, err)
	require.NoError(t, lock.Unlock(ctx))

	// Free again.
	lock2, err := l.TryLock(ctx, "job", time.Minute)
	require.NoError(t, err)
	assert.NotEqual(t, lock.Token(), lock2.Token())
}

// The safety property: a holder whose lock expired must never delete the lock
// that someone else acquired afterwards.
func TestUnlock_DoesNotReleaseSomeoneElsesLock(t *testing.T) {
	c := newClient(t)
	l := New(c)
	ctx := context.Background()

	lock, err := l.TryLock(ctx, "job", time.Minute)
	require.NoError(t, err)

	// Simulate the TTL expiring and another worker taking the key.
	require.NoError(t, c.Set(ctx, "job", "someone-elses-token", time.Minute).Err())

	err = lock.Unlock(ctx)
	assert.ErrorIs(t, err, ErrNotHeld)

	// The other holder's lock is intact.
	val, err := c.Get(ctx, "job").Result()
	require.NoError(t, err)
	assert.Equal(t, "someone-elses-token", val)
}

func TestExtend_RenewsOnlyWhenOwned(t *testing.T) {
	c := newClient(t)
	l := New(c)
	ctx := context.Background()

	lock, err := l.TryLock(ctx, "job", 200*time.Millisecond)
	require.NoError(t, err)

	require.NoError(t, lock.Extend(ctx, time.Hour))
	ttl, err := c.PTTL(ctx, "job").Result()
	require.NoError(t, err)
	assert.Greater(t, ttl, time.Minute, "TTL should have been extended")

	// Not the owner anymore.
	require.NoError(t, c.Set(ctx, "job", "other", time.Minute).Err())
	assert.ErrorIs(t, lock.Extend(ctx, time.Hour), ErrNotHeld)
}

func TestLock_BlocksUntilContextDeadline(t *testing.T) {
	c := newClient(t)
	l := New(c, WithRetryInterval(10*time.Millisecond))
	ctx := context.Background()

	_, err := l.TryLock(ctx, "job", time.Minute)
	require.NoError(t, err)

	deadlineCtx, cancel := context.WithTimeout(ctx, 80*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err = l.Lock(deadlineCtx, "job", time.Minute)
	assert.ErrorIs(t, err, ErrNotAcquired)
	assert.GreaterOrEqual(t, time.Since(start), 70*time.Millisecond)
}

func TestLock_AcquiresAfterRelease(t *testing.T) {
	c := newClient(t)
	l := New(c, WithRetryInterval(10*time.Millisecond))
	ctx := context.Background()

	first, err := l.TryLock(ctx, "job", time.Minute)
	require.NoError(t, err)

	go func() {
		time.Sleep(40 * time.Millisecond)
		_ = first.Unlock(ctx)
	}()

	deadlineCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	lock, err := l.Lock(deadlineCtx, "job", time.Minute)
	require.NoError(t, err)
	assert.NotEqual(t, first.Token(), lock.Token())
}
