package rdb

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"lunaspire/src/common/env"

	"github.com/redis/go-redis/v9"
)

var (
	Client *redis.Client
	Ctx    = context.Background()
)

func init() {
	addr := env.Get("REDIS_ADDR", "localhost:6379")
	pass := env.Get("REDIS_PASS", "")
	dbStr := env.Get("REDIS_DB", "0")
	db, err := strconv.Atoi(dbStr)
	if err != nil {
		db = 0
	}

	Client = redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: pass,
		DB:       db,

		DialTimeout:  5 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
	})

	// Проверяем соединение сразу при старте
	_, err = Client.Ping(Ctx).Result()
	if err != nil {
		panic(fmt.Sprintf("Failed to connect to Redis at %s: %v", addr, err))
	}
}
