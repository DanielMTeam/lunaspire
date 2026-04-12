package rdb

import (
	"time"

	"github.com/redis/go-redis/v9"
)

func SendNotification(userID string, payload string) error {
	key := "notify:" + userID

	err := Client.LPush(Ctx, key, payload).Err()
	if err != nil {
		return err
	}

	return Client.Expire(Ctx, key, 1*time.Hour).Err()
}

func FetchNotification(userID string, waitTime time.Duration) (string, error) {
	key := "notify:" + userID

	res, err := Client.BLPop(Ctx, waitTime-(5*time.Second), key).Result()

	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	return res[1], nil
}
