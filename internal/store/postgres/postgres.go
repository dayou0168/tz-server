// Package postgres 用 PostgreSQL 实现持久化存储接口（第一阶段：AuthKeyStore）。
//
// 查询代码由 sqlc 生成于 ./sqlcgen（见 telesrv/sqlc.yaml）；本包在其上实现 store 接口。
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // 注册 pgx5:// migrate driver
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"telesrv/deploy"
	"telesrv/internal/store/postgres/sqlcgen"
)

const defaultMinConns = 16

// MigrationStatus 是启动迁移后的 schema 状态。
type MigrationStatus struct {
	Version uint
	Dirty   bool
	Empty   bool
}

// PoolOption 调整 pgxpool 连接池配置。
type PoolOption func(*pgxpool.Config)

// WithMaxConns 设置连接池最大连接数；<=0 时保持 pgx 默认。
// 同时把 MinConns 预热到 min(maxConns, 16)，降低 TDesktop 启动风暴下的冷连接尾延迟突刺。
func WithMaxConns(n int) PoolOption {
	return func(cfg *pgxpool.Config) {
		if n <= 0 {
			return
		}
		cfg.MaxConns = int32(n)
		minConns := int32(defaultMinConns)
		if int32(n) < minConns {
			minConns = int32(n)
		}
		cfg.MinConns = minConns
	}
}

// WithMinConns 设置启动时预热的最小连接数；<=0 保持既有配置。
func WithMinConns(n int) PoolOption {
	return func(cfg *pgxpool.Config) {
		if n <= 0 {
			return
		}
		minConns := int32(n)
		if cfg.MaxConns > 0 && minConns > cfg.MaxConns {
			minConns = cfg.MaxConns
		}
		cfg.MinConns = minConns
	}
}

// Open 建立 pgxpool 连接池并 ping 验证。
func Open(ctx context.Context, dsn string, opts ...PoolOption) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("pgxpool parse config: %w", err)
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	cfg.ConnConfig.Tracer = queryStatsTracer{}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("pgxpool new: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pg ping: %w", err)
	}
	if err := warmMinConns(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

func warmMinConns(ctx context.Context, pool *pgxpool.Pool) error {
	target := pool.Config().MinConns
	if target <= 0 {
		return nil
	}
	conns := make([]*pgxpool.Conn, 0, target)
	defer func() {
		for _, conn := range conns {
			conn.Release()
		}
	}()
	for int32(len(conns)) < target {
		conn, err := pool.Acquire(ctx)
		if err != nil {
			return fmt.Errorf("prewarm pg connection %d/%d: %w", len(conns)+1, target, err)
		}
		conns = append(conns, conn)
	}
	return nil
}

func withTx(ctx context.Context, db sqlcgen.DBTX, op string, fn func(pgx.Tx) error) error {
	beginner, ok := db.(txBeginner)
	if !ok {
		return fmt.Errorf("%s: db does not support transactions", op)
	}
	tx, err := beginner.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin %s: %w", op, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit %s: %w", op, err)
	}
	committed = true
	return nil
}

// Migrate 用嵌入的迁移脚本将数据库迁移到最新版本。幂等：已最新时返回 nil。
func Migrate(dsn string) error {
	_, err := MigrateAndStatus(dsn)
	return err
}

// MigrateAndStatus 用嵌入迁移脚本迁移数据库，并返回迁移后的 schema 版本。
func MigrateAndStatus(dsn string) (MigrationStatus, error) {
	if err := reconcileLegacyTZMigrationNumbers(dsn); err != nil {
		return MigrationStatus{}, fmt.Errorf("reconcile legacy TZ migrations: %w", err)
	}
	src, err := iofs.New(deploy.Migrations, "migrations")
	if err != nil {
		return MigrationStatus{}, fmt.Errorf("iofs source: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, toPgx5DSN(dsn))
	if err != nil {
		return MigrationStatus{}, fmt.Errorf("migrate new: %w", err)
	}
	defer m.Close()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return MigrationStatus{}, fmt.Errorf("migrate up: %w", err)
	}
	version, dirty, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		return MigrationStatus{Empty: true}, nil
	}
	if err != nil {
		return MigrationStatus{}, fmt.Errorf("migrate version: %w", err)
	}
	return MigrationStatus{Version: version, Dirty: dirty}, nil
}

// reconcileLegacyTZMigrationNumbers repairs the one historical numbering
// collision introduced when TZ used 0093-0096 for its admin/password features
// before upstream assigned those versions to the Star Gift schema.  A legacy TZ
// database already reports version 96, so golang-migrate would otherwise skip
// the upstream migrations and later migrations would fail on missing columns.
//
// The repair runs only for the exact legacy fingerprint.  Fresh databases and
// databases that already contain the upstream schema stay on the normal path.
func reconcileLegacyTZMigrationNumbers(dsn string) error {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	var migrationsExist bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&migrationsExist); err != nil {
		return fmt.Errorf("inspect migration table: %w", err)
	}
	if !migrationsExist {
		return nil
	}

	var version int
	var dirty bool
	if err := conn.QueryRow(ctx, `SELECT version, dirty FROM public.schema_migrations LIMIT 1`).Scan(&version, &dirty); err != nil {
		return fmt.Errorf("read migration version: %w", err)
	}
	if version != 96 || dirty {
		return nil
	}

	var legacyTZ bool
	var upstreamMarkers int
	if err := conn.QueryRow(ctx, `
		SELECT
			(to_regclass('public.admin_exports') IS NOT NULL AND EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema='public' AND table_name='users' AND column_name='login_password_hash'
			)),
			(SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND (
				(table_name='star_gift_catalog_revisions' AND column_name='official_gift_id') OR
				(table_name='star_gift_catalog' AND column_name='availability_remains') OR
				(table_name='peer_star_gifts' AND column_name='lifecycle_status') OR
				(table_name='star_gift_offers' AND column_name='resolution_notified')
			))`).Scan(&legacyTZ, &upstreamMarkers); err != nil {
		return fmt.Errorf("inspect legacy schema: %w", err)
	}
	if !legacyTZ || upstreamMarkers == 4 {
		return nil
	}
	if upstreamMarkers != 0 {
		return fmt.Errorf("legacy schema has a partial upstream 0093-0096 repair (%d/4 markers)", upstreamMarkers)
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin repair: %w", err)
	}
	defer tx.Rollback(ctx) // no-op after Commit
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('telesrv-legacy-tz-0093-0096'))`); err != nil {
		return fmt.Errorf("lock repair: %w", err)
	}
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND (
			(table_name='star_gift_catalog_revisions' AND column_name='official_gift_id') OR
			(table_name='star_gift_catalog' AND column_name='availability_remains') OR
			(table_name='peer_star_gifts' AND column_name='lifecycle_status') OR
			(table_name='star_gift_offers' AND column_name='resolution_notified')
		)`).Scan(&upstreamMarkers); err != nil {
		return fmt.Errorf("recheck legacy schema: %w", err)
	}
	if upstreamMarkers == 4 {
		return tx.Commit(ctx)
	}
	if upstreamMarkers != 0 {
		return fmt.Errorf("legacy schema has a partial upstream 0093-0096 repair after lock (%d/4 markers)", upstreamMarkers)
	}
	for _, name := range []string{
		"migrations/0093_official_star_gift_attributes.up.sql",
		"migrations/0094_star_gift_catalog_shape.up.sql",
		"migrations/0095_star_gift_lifecycle.up.sql",
		"migrations/0096_star_gift_lifecycle_sweeper.up.sql",
	} {
		script, err := deploy.Migrations.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(script)); err != nil {
			return fmt.Errorf("apply %s: %w", name, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit repair: %w", err)
	}
	return nil
}

// toPgx5DSN 把 pgxpool 用的 postgres:// DSN 转成 golang-migrate pgx5 driver 所需的 pgx5:// scheme。
func toPgx5DSN(dsn string) string {
	if s, ok := strings.CutPrefix(dsn, "postgres://"); ok {
		return "pgx5://" + s
	}
	if s, ok := strings.CutPrefix(dsn, "postgresql://"); ok {
		return "pgx5://" + s
	}
	return dsn
}
