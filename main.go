package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
)

func main() {
	ctx := context.Background()
	iterations := 1000

	rdb := redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
	})
	defer rdb.Close()

	connStr := "postgres://user:password@localhost:5433/testdb?sslmode=disable"
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		log.Fatal("Ошибка подключения к Postgres:", err)
	}
	defer db.Close()

	_, err = db.Exec("CREATE TABLE IF NOT EXISTS kv_store (key TEXT PRIMARY KEY, value TEXT)")
	if err != nil {
		log.Fatal("Не удалось создать таблицу (убедитесь, что Docker запущен):", err)
	}

	fmt.Printf("Начинаем тест на %d операций записи и чтения...\n\n", iterations)

	startRedis := time.Now()
	for i := 0; i < iterations; i++ {
		key := fmt.Sprintf("key_%d", i)
		rdb.Set(ctx, key, "some_test_value", 0)
		rdb.Get(ctx, key)
	}
	redisDuration := time.Since(startRedis)
	fmt.Printf("Redis справился за:      %v\n", redisDuration)

	startPg := time.Now()
	for i := 0; i < iterations; i++ {
		key := fmt.Sprintf("key_%d", i)
		_, _ = db.Exec("INSERT INTO kv_store (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = $2", key, "some_test_value")
		var val string
		_ = db.QueryRow("SELECT value FROM kv_store WHERE key = $1", key).Scan(&val)
	}
	pgDuration := time.Since(startPg)
	fmt.Printf("PostgreSQL справился за: %v\n", pgDuration)
}
