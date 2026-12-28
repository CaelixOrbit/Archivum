package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"archivum/internal/database"
	"archivum/internal/embedding"
	"archivum/internal/mcp"
	"archivum/internal/search"

	"github.com/joho/godotenv"
)

func main() {
	reindex := flag.Bool("reindex", false, "用当前模型重建知识正文和文件解析正文的向量，完成后退出")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *reindex); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

func run(ctx context.Context, reindex bool) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	client := embedding.New(cfg.embedding)
	if reindex && client == nil {
		return errors.New("无法重建向量，请检查 EMBEDDING_MODEL、EMBEDDING_BASE_URL、EMBEDDING_DIMENSIONS 和 EMBEDDING_BATCH_SIZE")
	}

	pool, err := database.Open(ctx, cfg.dsn)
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

	index := search.New(pool, client)
	if reindex {
		if err := index.Reindex(ctx); err != nil {
			return err
		}
		log.Println("[OK] 当前模型的向量已重建")
		return nil
	}

	if client == nil && cfg.embedding.Model != "" {
		log.Println("向量服务配置无效，语义检索已停用")
	}
	// MCP 客户端断开时也要先停止分块和向量任务，再关闭数据库连接池。
	indexCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { index.Run(indexCtx) })
	defer func() {
		cancel()
		wg.Wait()
	}()
	return mcp.Run(ctx, pool, cfg.storageRoot, index)
}

type config struct {
	dsn         string
	storageRoot string
	embedding   embedding.Config
}

func loadConfig() (config, error) {
	file, err := godotenv.Read()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return config{}, errors.New("无法读取或解析 .env，请检查文件权限和格式")
	}
	get := func(key string) string {
		if value := os.Getenv(key); value != "" {
			return value
		}
		return file[key]
	}

	cfg := config{dsn: get("DATABASE_URL"), storageRoot: get("ARCHIVUM_STORAGE_ROOT")}
	if cfg.dsn == "" {
		return config{}, errors.New("请在环境变量或当前目录的 .env 文件中设置 DATABASE_URL")
	}
	if cfg.storageRoot == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return config{}, errors.New("无法获取用户主目录，请设置 ARCHIVUM_STORAGE_ROOT")
		}
		cfg.storageRoot = filepath.Join(home, "Archivum", "storage")
	}
	cfg.embedding = embedding.Config{
		Model:   strings.TrimSpace(get("EMBEDDING_MODEL")),
		BaseURL: strings.TrimSpace(get("EMBEDDING_BASE_URL")),
		APIKey:  get("EMBEDDING_API_KEY"),
	}
	if dim := get("EMBEDDING_DIMENSIONS"); cfg.embedding.Model != "" && dim != "" {
		n, err := strconv.Atoi(dim)
		if err != nil || n < 0 {
			log.Println("EMBEDDING_DIMENSIONS 应为非负整数，语义检索已停用")
			cfg.embedding = embedding.Config{}
			return cfg, nil
		}
		cfg.embedding.Dimensions = n
	}
	if size := get("EMBEDDING_BATCH_SIZE"); cfg.embedding.Model != "" && size != "" {
		n, err := strconv.Atoi(size)
		if err != nil || n < 1 {
			log.Println("EMBEDDING_BATCH_SIZE 应为正整数，语义检索已停用")
			cfg.embedding = embedding.Config{}
			return cfg, nil
		}
		cfg.embedding.BatchSize = n
	}
	return cfg, nil
}
