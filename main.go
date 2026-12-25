
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	fmt.Println("================================")
	fmt.Println("       Archivum Knowledge")
	fmt.Println("================================")

	// 读取数据库连接配置
	dsn := os.Getenv("DATABASE_URL")

	if dsn == "" {
		log.Fatal("错误：未设置 DATABASE_URL")
	}

	// 创建数据库连接池
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("数据库连接初始化失败：%v", err)
	}
	defer pool.Close()

	// 测试数据库连接
	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("数据库连接失败：%v", err)
	}

	fmt.Println("[OK] PostgreSQL 连接成功")

	// 检查 PostgreSQL 版本
	var pgVersion string

	err = pool.QueryRow(
		ctx,
		"SELECT current_setting('server_version')",
	).Scan(&pgVersion)

	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("[OK] PostgreSQL 版本：", pgVersion)

	// 检查 pgvector
	var vectorVersion string

	err = pool.QueryRow(
		ctx,
		`SELECT extversion
		 FROM pg_extension
		 WHERE extname = 'vector'`,
	).Scan(&vectorVersion)

	if err != nil {
		log.Fatalf("pgvector 检查失败：%v", err)
	}

	fmt.Println("[OK] pgvector 版本：", vectorVersion)

	fmt.Println("--------------------------------")
	fmt.Println("Archivum 初始化检查完成")
}
