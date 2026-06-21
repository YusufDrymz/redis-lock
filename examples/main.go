package main

import (
	"context"
	"fmt"
	"time"

	redislock "github.com/YusufDrymz/redis-lock"
	"github.com/redis/go-redis/v9"
)

func main() {
	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	locker := redislock.New(client)
	ctx := context.Background()

	// Only one worker should run the nightly report.
	lock, err := locker.TryLock(ctx, "cron:nightly-report", 30*time.Second)
	if err != nil {
		fmt.Println("another worker holds the lock:", err)
		return
	}
	defer func() { _ = lock.Unlock(ctx) }()

	fmt.Println("acquired, running job...")

	// If the job may outlive the TTL, renew it periodically while you work:
	//   lock.Extend(ctx, 30*time.Second)
}
