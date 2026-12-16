package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
)

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

type Metric struct {
	RunAt              string `json:"run_at"`
	Iterations         int    `json:"iterations"`
	RedisDurationMs    int64  `json:"redis_duration_ms"`
	PostgresDurationMs int64  `json:"postgres_duration_ms"`
}

func main() {
	ctx := context.Background()
	iterations := 1000

	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	pgConnStr := getEnv("POSTGRES_DSN", "postgres://user:password@localhost:5433/testdb?sslmode=disable")
	kafkaBroker := getEnv("KAFKA_BROKER", "kafka:19092")
	topic := "metrics-topic"

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer rdb.Close()

	db, err := sql.Open("postgres", pgConnStr)
	if err != nil {
		log.Fatal("postgres open: ", err)
	}
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		log.Fatal("postgres ping: ", err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS kv_store (key TEXT PRIMARY KEY, value TEXT);
		CREATE TABLE IF NOT EXISTS metrics (
			id SERIAL PRIMARY KEY,
			run_at TIMESTAMP DEFAULT NOW(),
			iterations INT,
			redis_duration_ms BIGINT,
			postgres_duration_ms BIGINT
		);
	`)
	if err != nil {
		log.Fatal("create tables: ", err)
	}

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:     []string{kafkaBroker},
		Topic:       topic,
		GroupID:     fmt.Sprintf("metrics-consumer-%d", time.Now().UnixNano()),
		StartOffset: kafka.FirstOffset,
	})
	defer reader.Close()

	consumed := make(chan string, 1)

	consumerCtx, stopConsumer := context.WithCancel(ctx)
	defer stopConsumer()

	go func() {
		fmt.Println("[consumer] запущен, ждёт сообщение...")
		for {
			m, err := reader.ReadMessage(consumerCtx)
			if err != nil {
				if consumerCtx.Err() != nil {
					return
				}
				log.Println("[consumer] ошибка чтения:", err)
				continue
			}
			fmt.Printf("[consumer] получил из топика '%s': %s\n", m.Topic, string(m.Value))
			select {
			case consumed <- string(m.Value):
			default:
			}
			return
		}
	}()

	writer := &kafka.Writer{
		Addr:         kafka.TCP(kafkaBroker),
		Topic:        topic,
		Balancer:     &kafka.LeastBytes{},
		RequiredAcks: kafka.RequireAll,
		WriteTimeout: 10 * time.Second,
	}
	defer writer.Close()

	fmt.Printf("Тест на %d операций\n\n", iterations)

	startRedis := time.Now()
	for i := 0; i < iterations; i++ {
		key := fmt.Sprintf("key_%d", i)
		if err := rdb.Set(ctx, key, "some_test_value", 0).Err(); err != nil {
			log.Fatal("redis set: ", err)
		}
		if _, err := rdb.Get(ctx, key).Result(); err != nil {
			log.Fatal("redis get: ", err)
		}
	}
	redisDuration := time.Since(startRedis)
	fmt.Printf("Redis:      %v\n", redisDuration)

	startPg := time.Now()
	for i := 0; i < iterations; i++ {
		key := fmt.Sprintf("key_%d", i)
		if _, err := db.Exec(
			"INSERT INTO kv_store (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = $2",
			key, "some_test_value",
		); err != nil {
			log.Fatal("pg upsert: ", err)
		}
		var val string
		if err := db.QueryRow("SELECT value FROM kv_store WHERE key = $1", key).Scan(&val); err != nil {
			log.Fatal("pg select: ", err)
		}
	}
	pgDuration := time.Since(startPg)
	fmt.Printf("PostgreSQL: %v\n\n", pgDuration)

	metric := Metric{
		RunAt:              time.Now().Format(time.RFC3339),
		Iterations:         iterations,
		RedisDurationMs:    redisDuration.Milliseconds(),
		PostgresDurationMs: pgDuration.Milliseconds(),
	}
	metricJSON, _ := json.Marshal(metric)

	if _, err := db.Exec(
		"INSERT INTO metrics (iterations, redis_duration_ms, postgres_duration_ms) VALUES ($1, $2, $3)",
		metric.Iterations, metric.RedisDurationMs, metric.PostgresDurationMs,
	); err != nil {
		log.Println("pg metrics: ", err)
	} else {
		fmt.Println("метрика записана в Postgres")
	}

	if err := rdb.LPush(ctx, "metrics:history", metricJSON).Err(); err != nil {
		log.Println("redis history: ", err)
	} else {
		rdb.HSet(ctx, "metrics:latest", map[string]interface{}{
			"run_at":               metric.RunAt,
			"iterations":           metric.Iterations,
			"redis_duration_ms":    metric.RedisDurationMs,
			"postgres_duration_ms": metric.PostgresDurationMs,
		})
		fmt.Println("метрика записана в Redis")
	}

	if err := writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte("speed-test-result"),
		Value: metricJSON,
	}); err != nil {
		log.Println("kafka write: ", err)
	} else {
		fmt.Println("метрика отправлена в Kafka")
	}

	select {
	case v := <-consumed:
		fmt.Println("consumer подтвердил получение:", v)
	case <-time.After(5 * time.Second):
		log.Println("consumer не получил сообщение за 5 секунд")
	}

	stopConsumer()
}
