package redislock

import "time"

type config struct {
	retryInterval time.Duration
}

func defaults() config {
	return config{retryInterval: 100 * time.Millisecond}
}

// Option configures a Locker.
type Option func(*config)

// WithRetryInterval sets the base wait between acquisition attempts in the
// blocking Lock call (jitter is added on top). Default is 100ms.
func WithRetryInterval(d time.Duration) Option {
	return func(c *config) { c.retryInterval = d }
}
