package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"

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
	dsn, storageRoot, err := loadConfig()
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

	return mcp.Run(ctx, pool, storageRoot)
}

func loadConfig() (string, string, error) {
	dsn := os.Getenv("DATABASE_URL")
	storageRoot := os.Getenv("ARCHIVUM_STORAGE_ROOT")
	if dsn == "" || storageRoot == "" {
		config, err := godotenv.Read()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", "", errors.New("无法读取或解析 .env，请检查文件权限和格式")
		}
		if dsn == "" {
			dsn = config["DATABASE_URL"]
		}
		if storageRoot == "" {
			storageRoot = config["ARCHIVUM_STORAGE_ROOT"]
		}
	}
	if dsn == "" {
		return "", "", errors.New("请在环境变量或当前目录的 .env 文件中设置 DATABASE_URL")
	}
	if storageRoot == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", errors.New("无法获取用户主目录，请设置 ARCHIVUM_STORAGE_ROOT")
		}
		storageRoot = filepath.Join(home, "Archivum", "storage")
	}
	return dsn, storageRoot, nil
}
