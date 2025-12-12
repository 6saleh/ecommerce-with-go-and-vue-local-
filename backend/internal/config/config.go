package config

import (
	"log/slog"
	"strings"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	Env                string   `env:"ENV" envDefault:"dev"`
	APIPort            int      `env:"API_PORT" envDefault:"8080"`
	DBDSN              string   `env:"DB_DSN"`
	CORSAllowedOrigins []string `env:"CORS_ALLOWED_ORIGINS" envSeparator:"," envDefault:"http://localhost:5173"`
    // S3 / MinIO
    S3Endpoint       string `env:"S3_ENDPOINT"`
    S3Region         string `env:"S3_REGION" envDefault:"us-east-1"`
    S3AccessKey      string `env:"S3_ACCESS_KEY"`
    S3SecretKey      string `env:"S3_SECRET_KEY"`
    S3Bucket         string `env:"S3_BUCKET"`
    S3SSL            bool   `env:"S3_SSL" envDefault:"false"`
    S3PublicBaseURL  string `env:"S3_PUBLIC_BASE_URL"`

    // Auth
    JWTSecret        string `env:"JWT_SECRET" envDefault:"dev-secret-change"`
    JWTTTLMinutes    int    `env:"JWT_TTL_MINUTES" envDefault:"60"`
}

func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) LogLevel() slog.Leveler {
	if strings.EqualFold(c.Env, "prod") || strings.EqualFold(c.Env, "production") {
		lvl := slog.LevelInfo
		return &lvl
	}
	lvl := slog.LevelDebug
	return &lvl
}
