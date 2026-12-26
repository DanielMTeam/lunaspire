package rdb

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	MinWaitDuration = 1 * time.Second
	MaxWaitDuration = 60 * time.Second
)

func SendNotification(userID string, payload string) error {
	key := "notify:" + userID

	ctx, cancel := context.WithTimeout(Ctx, 5*time.Second)
	defer cancel()

	err := Client.LPush(ctx, key, payload).Err()
	if err != nil {
		return err
	}

	return Client.Expire(ctx, key, 1*time.Hour).Err()
}

func FetchNotification(ctx context.Context, userID string, waitTime time.Duration) (string, error) {
	if waitTime < MinWaitDuration || waitTime > MaxWaitDuration {
		return "", fmt.Errorf("wait duration must be between %s and %s", MinWaitDuration, MaxWaitDuration)
	}

	key := "notify:" + userID
	pollCtx, cancel := context.WithTimeout(ctx, waitTime+2*time.Second)
	defer cancel()

	res, err := LongPollClient.BLPop(pollCtx, waitTime, key).Result()
	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	return res[1], nil
}
