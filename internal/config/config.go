package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	AppPort          string        // Порт, на котором запускается HTTP-сервер (например, "8080").
	DBHost           string        // Адрес хоста PostgreSQL (localhost локально или postgres в Docker).
	DBPort           string        // Порт PostgreSQL (по умолчанию "5432").
	DBUser           string        // Имя пользователя базы данных.
	DBPassword       string        // Пароль пользователя базы данных.
	DBName           string        // Имя базы данных.
	DBSSLMode        string        // Режим SSL для подключения к PostgreSQL (disable, require и т.д.).
	DBMaxConns       int32         // Максимальное число соединений в пуле pgxpool.
	DBMinConns       int32         // Минимальное число поддерживаемых соединений в пуле.
	DBMaxConnLife    time.Duration // Максимальное время жизни одного соединения с БД.
	DBMaxConnIdle    time.Duration // Максимальное время простоя неиспользуемого соединения.
	DBQueryTimeout   time.Duration // Таймаут на выполнение отдельного запроса/транзакции к БД.
	HTTPReadTimeout  time.Duration // Максимальное время чтения входящего HTTP-запроса.
	HTTPWriteTimeout time.Duration // Максимальное время записи HTTP-ответа клиенту.
	HTTPIdleTimeout  time.Duration // Время ожидания следующего запроса по keep-alive соединению.
	ShutdownTimeout  time.Duration // Максимальное время ожидания завершения активных запросов при остановке.
}

func Load() (Config, error) {
	configPath := getEnv("CONFIG_PATH", "config.env")

	if err := godotenv.Load(configPath); err != nil && !os.IsNotExist(err) {
		return Config{}, fmt.Errorf("load %s: %w", configPath, err)
	}

	maxConns, err := getEnvInt32("DB_MAX_CONNS", 50)
	if err != nil {
		return Config{}, err
	}

	minConns, err := getEnvInt32("DB_MIN_CONNS", 10)
	if err != nil {
		return Config{}, err
	}

	if minConns > maxConns {
		minConns = maxConns
	}

	maxConnLife, err := getEnvDuration("DB_MAX_CONN_LIFETIME", 30*time.Minute)
	if err != nil {
		return Config{}, err
	}
	maxConnIdle, err := getEnvDuration("DB_MAX_CONN_IDLE_TIME", 5*time.Minute)
	if err != nil {
		return Config{}, err
	}
	queryTimeout, err := getEnvDuration("DB_QUERY_TIMEOUT", 10*time.Second)
	if err != nil {
		return Config{}, err
	}
	readTimeout, err := getEnvDuration("HTTP_READ_TIMEOUT", 10*time.Second)
	if err != nil {
		return Config{}, err
	}
	writeTimeout, err := getEnvDuration("HTTP_WRITE_TIMEOUT", 15*time.Second)
	if err != nil {
		return Config{}, err
	}
	idleTimeout, err := getEnvDuration("HTTP_IDLE_TIMEOUT", 60*time.Second)
	if err != nil {
		return Config{}, err
	}
	shutdownTimeout, err := getEnvDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if err != nil {
		return Config{}, err
	}

	return Config{
		AppPort:          getEnv("APP_PORT", "8080"),
		DBHost:           getEnv("DB_HOST", "localhost"),
		DBPort:           getEnv("DB_PORT", "5432"),
		DBUser:           getEnv("DB_USER", "postgres"),
		DBPassword:       getEnv("DB_PASSWORD", "postgres"),
		DBName:           getEnv("DB_NAME", "wallet_db"),
		DBSSLMode:        getEnv("DB_SSLMODE", "disable"),
		DBMaxConns:       maxConns,
		DBMinConns:       minConns,
		DBMaxConnLife:    maxConnLife,
		DBMaxConnIdle:    maxConnIdle,
		DBQueryTimeout:   queryTimeout,
		HTTPReadTimeout:  readTimeout,
		HTTPWriteTimeout: writeTimeout,
		HTTPIdleTimeout:  idleTimeout,
		ShutdownTimeout:  shutdownTimeout,
	}, nil
}

func (c Config) DSN() string {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.DBUser, c.DBPassword),
		Host:   fmt.Sprintf("%s:%s", c.DBHost, c.DBPort),
		Path:   c.DBName,
	}
	q := u.Query()
	q.Set("sslmode", c.DBSSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

func getEnv(key, fallback string) string {
	val, ok := os.LookupEnv(key)
	if ok && val != "" {
		return val
	}
	return fallback
}

func getEnvInt32(key string, fallback int32) (int32, error) {
	val, ok := os.LookupEnv(key)
	if !ok || val == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(val, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("invalid %s: must be positive", key)
	}
	return int32(parsed), nil
}

func getEnvDuration(key string, fallback time.Duration) (time.Duration, error) {
	val, ok := os.LookupEnv(key)
	if !ok || val == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(val)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("invalid %s: must be positive", key)
	}
	return d, nil
}
