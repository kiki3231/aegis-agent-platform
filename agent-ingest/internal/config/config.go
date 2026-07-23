package config

import (
	"os"
	"strconv"
	"time"
)

// Config agent-ingest 全局配置（环境变量注入）。
type Config struct {
	KafkaBrokers    string
	KafkaTopic      string
	KafkaGroup      string
	PostgresDSN     string
	MetricsAddr     string
	ChunkMaxRunes   int
	ConsumerMaxWait time.Duration
	ShutdownTimeout time.Duration

	EmbedBaseURL   string
	EmbedAPIKey    string
	EmbedModel     string
	EmbedDims      int
	EmbedBatchSize int
	EmbedMode      string // openai | mock；空则：有 Key 用 openai，否则 mock
}

func Load() *Config {
	return &Config{
		KafkaBrokers:    getEnv("KAFKA_BROKERS", "localhost:9094"),
		KafkaTopic:      getEnv("KAFKA_TOPIC_DOC_INGEST", "doc.ingest"),
		KafkaGroup:      getEnv("KAFKA_GROUP_INGEST", "agent-ingest"),
		PostgresDSN:     getEnv("POSTGRES_DSN", "postgres://agent:agent123@localhost:5433/agent_platform?sslmode=disable"),
		MetricsAddr:     getEnv("METRICS_ADDR", ":9093"),
		ChunkMaxRunes:   getInt("CHUNK_MAX_RUNES", 1200),
		ConsumerMaxWait: getDuration("KAFKA_MAX_WAIT", 1*time.Second),
		ShutdownTimeout: getDuration("SHUTDOWN_TIMEOUT", 15*time.Second),

		EmbedBaseURL:   getEnv("EMBED_BASE_URL", ""),
		EmbedAPIKey:    getEnv("EMBED_API_KEY", ""),
		EmbedModel:     getEnv("EMBED_MODEL", "text-embedding-3-small"),
		EmbedDims:      getInt("EMBED_DIMS", 1536),
		EmbedBatchSize: getInt("EMBED_BATCH_SIZE", 32),
		EmbedMode:      getEnv("EMBED_MODE", ""),
	}
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getDuration(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}
