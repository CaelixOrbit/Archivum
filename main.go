package main

import (
	"context"
	"errors"
	"log"
	"os"

	"archivum/internal/database"
	"archivum/internal/mcp"

	"github.com/joho/godotenv"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	dsn, err := databaseURL()
	if err != nil {
		return err
	}

	pool, err := database.Open(ctx, dsn)
	if err != nil {
		return errors.New("数据库连接失败，请检查 DATABASE_URL 和数据库服务")
	}
	defer pool.Close()
	log.Println("[OK] PostgreSQL 连接成功")

	pgVersion, err := database.PostgresVersion(ctx, pool)
	if err != nil {
		return errors.New("无法读取 PostgreSQL 版本")
	}
	log.Println("[OK] PostgreSQL 版本：", pgVersion)

	vectorVersion, err := database.PGVectorVersion(ctx, pool)
	if err != nil {
		return errors.New("pgvector 检查失败，请确认当前数据库已启用扩展")
	}
	log.Println("[OK] pgvector 版本：", vectorVersion)

	return mcp.Run(ctx, pool)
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
