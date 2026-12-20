// Package store wires the persistence layer: PostgreSQL (or SQLite in dev/test),
// Redis (or an in-process cache when Redis is absent), schema migration and
// baseline seeding.
package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/model"
)

// Store bundles the database, cache and driver metadata.
type Store struct {
	DB     *gorm.DB
	Cache  Cache
	Redis  *redis.Client // nil when running on the in-process cache
	Driver string
	cfg    *config.Config
}

// Open connects to the database and cache.
func Open(ctx context.Context, cfg *config.Config) (*Store, error) {
	db, err := openDB(cfg)
	if err != nil {
		return nil, err
	}
	s := &Store{DB: db, Driver: cfg.DB.Driver, cfg: cfg}

	cache, rdb, err := openCache(ctx, cfg)
	if err != nil {
		return nil, err
	}
	s.Cache, s.Redis = cache, rdb
	return s, nil
}

func openDB(cfg *config.Config) (*gorm.DB, error) {
	gcfg := &gorm.Config{
		Logger:                                   gormLogger(cfg),
		DisableForeignKeyConstraintWhenMigrating: false,
		NowFunc:                                  func() time.Time { return time.Now().UTC() },
		PrepareStmt:                              false,
	}
	switch cfg.DB.Driver {
	case "postgres":
		db, err := gorm.Open(postgres.Open(cfg.DB.DSN), gcfg)
		if err != nil {
			return nil, fmt.Errorf("connect postgres: %w", err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			return nil, err
		}
		sqlDB.SetMaxOpenConns(cfg.DB.MaxOpenConns)
		sqlDB.SetMaxIdleConns(cfg.DB.MaxIdleConns)
		sqlDB.SetConnMaxLifetime(time.Hour)
		if err := sqlDB.Ping(); err != nil {
			return nil, fmt.Errorf("ping postgres: %w", err)
		}
		return db, nil
	case "sqlite":
		if err := os.MkdirAll(filepath.Dir(cfg.DB.DSN), 0o755); err != nil && filepath.Dir(cfg.DB.DSN) != "." {
			return nil, err
		}
		dsn := cfg.DB.DSN
		if dsn != ":memory:" {
			dsn = dsn + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
		}
		db, err := gorm.Open(sqlite.Open(dsn), gcfg)
		if err != nil {
			return nil, fmt.Errorf("open sqlite: %w", err)
		}
		sqlDB, _ := db.DB()
		sqlDB.SetMaxOpenConns(1) // sqlite writes serialise
		return db, nil
	default:
		return nil, fmt.Errorf("unsupported driver %q", cfg.DB.Driver)
	}
}

func gormLogger(cfg *config.Config) logger.Interface {
	level := logger.Warn
	if cfg.IsDev() {
		level = logger.Warn
	}
	return logger.New(logWriter{}, logger.Config{
		SlowThreshold:             300 * time.Millisecond,
		LogLevel:                  level,
		IgnoreRecordNotFoundError: true,
		Colorful:                  false,
	})
}

// logWriter routes GORM logs through zerolog so every line stays structured.
type logWriter struct{}

func (logWriter) Printf(format string, args ...interface{}) {
	log.Debug().Msgf(format, args...)
}

func openCache(ctx context.Context, cfg *config.Config) (Cache, *redis.Client, error) {
	if cfg.Redis.Addr == "" || cfg.Redis.Addr == "memory" {
		log.Warn().Msg("redis disabled, using in-process cache (single node only)")
		return NewMemoryCache(), nil, nil
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
		PoolSize: cfg.Redis.PoolSize,
	})
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := rdb.Ping(cctx).Err(); err != nil {
		if cfg.IsDev() {
			log.Warn().Err(err).Msg("redis unreachable, falling back to in-process cache")
			return NewMemoryCache(), nil, nil
		}
		return nil, nil, fmt.Errorf("ping redis: %w", err)
	}
	return &RedisCache{client: rdb}, rdb, nil
}

// Migrate creates or updates the schema from the models.
func (s *Store) Migrate() error {
	if !s.cfg.DB.AutoMigrate {
		return nil
	}
	log.Info().Str("driver", s.Driver).Msg("running schema migration")
	if err := s.DB.AutoMigrate(model.AllModels()...); err != nil {
		return err
	}
	res, err := s.RunMigrations(context.Background())
	if err != nil {
		return err
	}
	if len(res.Applied) > 0 {
		log.Info().Int("applied", len(res.Applied)).Msg("sql migrations applied")
	}
	return nil
}

// Close releases resources.
func (s *Store) Close() error {
	if s.Redis != nil {
		_ = s.Redis.Close()
	}
	sqlDB, err := s.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// HealthCheck reports database and cache health.
func (s *Store) HealthCheck(ctx context.Context) error {
	sqlDB, err := s.DB.DB()
	if err != nil {
		return err
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		return err
	}
	return s.Cache.Set(ctx, "health:ping", "1", 5*time.Second)
}

// WithUser runs fn inside a transaction with the RLS session variable set.
// Only meaningful on PostgreSQL; on SQLite it behaves like a plain transaction.
func (s *Store) WithUser(ctx context.Context, userID uint64, fn func(tx *gorm.DB) error) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if s.Driver == "postgres" && s.cfg.DB.RLS {
			if err := tx.Exec("SELECT set_config('app.current_user_id', ?, true)", fmt.Sprint(userID)).Error; err != nil {
				return err
			}
		}
		return fn(tx)
	})
}

// ErrNotFound is returned by repositories when a row is missing.
var ErrNotFound = errors.New("record not found")

// IsNotFound maps GORM's not-found error.
func IsNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrNotFound)
}
