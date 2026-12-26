package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	"archivum/internal/database"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	fmt.Println("================================")
	fmt.Println("       Archivum Knowledge")
	fmt.Println("================================")

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("错误：未设置 DATABASE_URL")
	}

	pool, err := database.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	fmt.Println("[OK] PostgreSQL 连接成功")

	pgVersion, err := database.PostgresVersion(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Println("[OK] PostgreSQL 版本：", pgVersion)

	vectorVersion, err := database.PGVectorVersion(ctx, pool)
	if err != nil {
		return fmt.Errorf("pgvector 检查失败：%w", err)
	}
	fmt.Println("[OK] pgvector 版本：", vectorVersion)

	fmt.Println("--------------------------------")
	fmt.Println("Archivum 初始化检查完成")
	return nil
}
