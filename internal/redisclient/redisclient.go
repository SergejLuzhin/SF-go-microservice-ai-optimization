package redisclient

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type WindowStore interface {
	UpdateAndRead(rps float64) (current float64, history []float64, err error)
	ReadWindow() ([]float64, error)
	GetCache(key string) (string, error)
	SetCache(key, value string, ttl time.Duration) error
	Close() error
	Ping() error
}

type RedisClient struct {
	client  *redis.Client
	key     string
	timeout time.Duration
}

func NewRedisClient(addr, password, windowName string) (*RedisClient, error) {
	client := redis.NewClient(&redis.Options{
		Addr:        addr,
		Password:    password,
		DB:          0,
		DialTimeout: 2 * time.Second,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping failed: %w", err)
	}

	return &RedisClient{
		client:  client,
		key:     "window:" + windowName,
		timeout: 2 * time.Second,
	}, nil
}

func (rc *RedisClient) Ping() error {
	ctx, cancel := context.WithTimeout(context.Background(), rc.timeout)
	defer cancel()
	return rc.client.Ping(ctx).Err()
}

func (rc *RedisClient) UpdateAndRead(rps float64) (current float64, history []float64, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), rc.timeout)
	defer cancel()

	pipe := rc.client.TxPipeline()
	lpush := pipe.LPush(ctx, rc.key, fmt.Sprintf("%.6f", rps))
	pipe.LTrim(ctx, rc.key, 0, 50)
	lrange := pipe.LRange(ctx, rc.key, 0, 50)
	_, err = pipe.Exec(ctx)
	if err != nil {
		return 0, nil, err
	}

	_, _ = lpush.Result()

	vals, err := lrange.Result()
	if err != nil {
		return 0, nil, err
	}

	if len(vals) == 0 {
		return 0, nil, nil
	}

	current, err = strconv.ParseFloat(vals[0], 64)
	if err != nil {
		return 0, nil, err
	}

	history = make([]float64, 0, len(vals)-1)
	for i := 1; i < len(vals); i++ {
		v, err := strconv.ParseFloat(vals[i], 64)
		if err != nil {
			return 0, nil, err
		}
		history = append(history, v)
	}

	return current, history, nil
}

func (rc *RedisClient) ReadWindow() ([]float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rc.timeout)
	defer cancel()

	res, err := rc.client.LRange(ctx, rc.key, 0, 50).Result()
	if err != nil {
		return nil, err
	}

	result := make([]float64, 0, len(res))
	for _, v := range res {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, err
		}
		result = append(result, f)
	}

	return result, nil
}

func (rc *RedisClient) Close() error {
	return rc.client.Close()
}

func (rc *RedisClient) GetCache(key string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rc.timeout)
	defer cancel()

	val, err := rc.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return val, nil
}

func (rc *RedisClient) SetCache(key, value string, ttl time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), rc.timeout)
	defer cancel()

	return rc.client.Set(ctx, key, value, ttl).Err()
}
