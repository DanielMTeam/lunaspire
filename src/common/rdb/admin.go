package rdb

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"lunaspire/src/common/types"

	"github.com/redis/go-redis/v9"
)

const (
	maxNotifyScanKeys = 500
	topNotifyQueues   = 25
)

func parseRedisInfo(raw string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[k] = v
		}
	}
	return out
}

func parseInfoInt(info map[string]string, key string) int64 {
	v, _ := strconv.ParseInt(info[key], 10, 64)
	return v
}

func GetStats(ctx context.Context, includeQueues bool) types.RedisStats {
	out := types.RedisStats{Queues: []types.RedisQueueInfo{}}
	if Client == nil {
		out.Error = "redis client not initialized"
		return out
	}

	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	start := time.Now()
	if err := Client.Ping(cctx).Err(); err != nil {
		out.Error = err.Error()
		return out
	}
	out.Connected = true
	out.LatencyMs = math.Round(float64(time.Since(start))/float64(time.Millisecond)*100) / 100

	if infoRaw, err := Client.Info(cctx, "server", "memory", "clients", "stats").Result(); err == nil {
		info := parseRedisInfo(infoRaw)
		out.Version = info["redis_version"]
		out.UptimeSeconds = parseInfoInt(info, "uptime_in_seconds")
		out.UsedMemoryBytes = parseInfoInt(info, "used_memory")
		out.UsedMemoryHuman = info["used_memory_human"]
		out.ConnectedClients = parseInfoInt(info, "connected_clients")
		out.TotalCommands = parseInfoInt(info, "total_commands_processed")
		out.OpsPerSec = parseInfoInt(info, "instantaneous_ops_per_sec")
	}

	if !includeQueues {
		return out
	}

	// Bounded non-blocking SCAN over notify:* queues
	var cursor uint64
	keys := make([]string, 0, 64)
	seen := make(map[string]struct{}, 64)
	for {
		batch, nextCursor, err := Client.Scan(cctx, cursor, "notify:*", 100).Result()
		if err != nil {
			break
		}
		for _, k := range batch {
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			keys = append(keys, k)
			if len(keys) >= maxNotifyScanKeys {
				out.QueuesTruncated = nextCursor != 0
				break
			}
		}
		if len(keys) >= maxNotifyScanKeys || nextCursor == 0 {
			if nextCursor != 0 {
				out.QueuesTruncated = true
			}
			break
		}
		cursor = nextCursor
	}

	out.ActiveNotifyQueues = len(keys)
	if len(keys) > 0 {
		pipe := Client.Pipeline()
		lenCmds := make([]*redis.IntCmd, len(keys))
		ttlCmds := make([]*redis.DurationCmd, len(keys))
		for i, k := range keys {
			lenCmds[i] = pipe.LLen(cctx, k)
			ttlCmds[i] = pipe.TTL(cctx, k)
		}
		_, _ = pipe.Exec(cctx)

		queues := make([]types.RedisQueueInfo, 0, len(keys))
		for i, k := range keys {
			length := lenCmds[i].Val()
			if lenCmds[i].Err() != nil {
				continue
			}
			out.TotalQueuedMessages += length
			ttlSec := int64(-1)
			if ttlCmds[i].Err() == nil {
				d := ttlCmds[i].Val()
				if d >= 0 {
					ttlSec = int64(d.Seconds())
				} else if d == -2 {
					ttlSec = 0
				}
			}
			queues = append(queues, types.RedisQueueInfo{
				Key:        k,
				UserID:     strings.TrimPrefix(k, "notify:"),
				Length:     length,
				TTLSeconds: ttlSec,
			})
		}
		sort.Slice(queues, func(i, j int) bool {
			if queues[i].Length != queues[j].Length {
				return queues[i].Length > queues[j].Length
			}
			return queues[i].Key < queues[j].Key
		})
		if len(queues) > topNotifyQueues {
			queues = queues[:topNotifyQueues]
		}
		out.Queues = queues
	}

	return out
}
