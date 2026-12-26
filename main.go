package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	"archivum/internal/database"

	"github.com/joho/godotenv"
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

	dsn, err := databaseURL()
	if err != nil {
		return err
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

func databaseURL() (string, error) {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn, nil
	}

	config, err := godotenv.Read()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("无法读取或解析 .env，请检查文件权限和格式")
	}
	if dsn := config["DATABASE_URL"]; dsn != "" {
		return dsn, nil
	}
	return "", errors.New("请在环境变量或当前目录的 .env 文件中设置 DATABASE_URL")
}
