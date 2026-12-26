package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open 创建并检查 PostgreSQL 连接池，调用方负责关闭返回的连接池。
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("数据库连接初始化失败：%w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("数据库连接失败：%w", err)
	}
	return pool, nil
}

// PostgresVersion 返回 PostgreSQL 服务端版本。
func PostgresVersion(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var version string
	err := pool.QueryRow(ctx, "SELECT current_setting('server_version')").Scan(&version)
	return version, err
}

// PGVectorVersion 返回当前数据库启用的 pgvector 扩展版本。
func PGVectorVersion(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var version string
	err := pool.QueryRow(ctx, "SELECT extversion FROM pg_extension WHERE extname = 'vector'").Scan(&version)
	return version, err
}
