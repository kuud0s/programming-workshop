package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
)

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func main() {
	ctx := context.Background()
	iterations := 1000

	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	pgConnStr := getEnv("POSTGRES_DSN", "postgres://user:password@localhost:5433/testdb?sslmode=disable")

	rdb := redis.NewClient(&redis.Options{
		Addr: redisAddr,
	})
	defer rdb.Close()

	db, err := sql.Open("postgres", pgConnStr)
	if err != nil {
		log.Fatal("Ошибка подключения к Postgres:", err)
	}
	defer db.Close()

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
		log.Fatal("Не удалось создать таблицы:", err)
	}

	fmt.Printf("Начинаем тест на %d операций записи и чтения...\n\n", iterations)

	startRedis := time.Now()
	for i := 0; i < iterations; i++ {
		key := fmt.Sprintf("key_%d", i)
		rdb.Set(ctx, key, "some_test_value", 0)
		rdb.Get(ctx, key)
	}
	redisDuration := time.Since(startRedis)
	fmt.Printf("Redis справился за: %v\n", redisDuration)

	startPg := time.Now()
	for i := 0; i < iterations; i++ {
		key := fmt.Sprintf("key_%d", i)
		_, _ = db.Exec("INSERT INTO kv_store (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = $2", key, "some_test_value")
		var val string
		_ = db.QueryRow("SELECT value FROM kv_store WHERE key = $1", key).Scan(&val)
	}
	pgDuration := time.Since(startPg)
	fmt.Printf("PostgreSQL справился за: %v\n\n", pgDuration)

	now := time.Now().Format(time.RFC3339)

	_, err = db.Exec(
		"INSERT INTO metrics (iterations, redis_duration_ms, postgres_duration_ms) VALUES ($1, $2, $3)",
		iterations, redisDuration.Milliseconds(), pgDuration.Milliseconds(),
	)
	if err != nil {
		log.Println("Ошибка записи метрик в PostgreSQL:", err)
	} else {
		fmt.Println("Метрики успешно сохранены в таблицу PostgreSQL (metrics).")
	}

	metricRecord := fmt.Sprintf(`{"run_at":"%s","iterations":%d,"redis_ms":%d,"postgres_ms":%d}`,
		now, iterations, redisDuration.Milliseconds(), pgDuration.Milliseconds())

	if err := rdb.LPush(ctx, "metrics:history", metricRecord).Err(); err != nil {
		log.Println("Ошибка записи метрик в Redis:", err)
	} else {
		rdb.HSet(ctx, "metrics:latest", map[string]interface{}{
			"run_at":               now,
			"iterations":           iterations,
			"redis_duration_ms":    redisDuration.Milliseconds(),
			"postgres_duration_ms": pgDuration.Milliseconds(),
		})
		fmt.Println("Метрики успешно сохранены в Redis (ключи metrics:history и metrics:latest).")
	}
}
