// Package search 管理文本分块、按模型隔离的向量表和语义检索。
package search

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"archivum/internal/embedding"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUnavailable = errors.New("语义检索模型不可用或索引尚未就绪")
	errRejected    = errors.New("向量服务拒绝了部分输入，请检查文本长度和模型配置")
	errChanged     = errors.New("重建期间有正文或分块发生变化，部分向量未写入，请重试")
)

type Service struct {
	pool      *pgxpool.Pool
	client    *embedding.Client
	notify    chan struct{}
	indexMu   sync.Mutex
	dimension atomic.Int32
}

func New(pool *pgxpool.Pool, client *embedding.Client) *Service {
	return &Service{pool: pool, client: client, notify: make(chan struct{}, 1)}
}

// Notify 合并并发写入通知，不阻塞正文保存。
func (s *Service) Notify() {
	if s.client == nil {
		return
	}
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// Run 启动时补全索引。定期检查可重试失败项，也能发现其他进程写入的内容。
func (s *Service) Run(ctx context.Context) {
	if s.client == nil {
		<-ctx.Done()
		return
	}
	for ctx.Err() == nil {
		notify := s.notify
		if err := s.index(ctx, false); err != nil && ctx.Err() == nil {
			if errors.Is(err, errRejected) {
				log.Println(errRejected)
			} else {
				log.Println("语义索引未能全部生成，稍后重试")
			}
			// 从失败时开始等待一分钟，避免积压的通知使服务持续重试。
			notify = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-notify:
		case <-time.After(time.Minute):
		}
	}
}

// Reindex 逐篇覆盖当前模型向量，保留分块 ID 和其他模型的数据。
func (s *Service) Reindex(ctx context.Context) error {
	if s.client == nil {
		return ErrUnavailable
	}
	if err := s.index(ctx, true); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrUnavailable) || errors.Is(err, errRejected) || errors.Is(err, errChanged) {
			return err
		}
		return errors.New("语义索引重建失败，请检查数据库连接及建表和写入权限")
	}
	return nil
}

var unsafeName = regexp.MustCompile(`[^a-z0-9]+`)

// 模型名只作可读前缀，实际维度与客户端标识共同决定表名。总长不超过 63 字节。
func (s *Service) tableName(dim int) string {
	name := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(s.client.Model()), "_"), "_")
	if name == "" {
		name = "model"
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", s.client.Key(), dim)))
	return fmt.Sprintf("embeddings_%.27s_%x", name, sum[:12])
}

// 重启时从 vector(n) 的类型修饰符找回已建表的维度。只有名称和维度唯一
// 匹配当前客户端时才复用，避免每次启动都把首篇正文再次发送给模型。
func (s *Service) knownDimension(ctx context.Context) (int, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.relname, a.atttypmod
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_class e ON e.relnamespace = c.relnamespace
		JOIN pg_catalog.pg_attribute a ON a.attrelid = e.oid
		WHERE c.oid = 'chunks'::regclass AND e.relkind = 'r'
		  AND a.attname = 'embedding' AND a.atttypmod > 0 AND NOT a.attisdropped`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var found int
	for rows.Next() {
		var name string
		var dim int
		if err := rows.Scan(&name, &dim); err != nil {
			return 0, err
		}
		if name == s.tableName(dim) {
			if found != 0 {
				return 0, nil
			}
			found = dim
		}
	}
	return found, rows.Err()
}

// 向量表与 chunks 放在同一模式，标识符由 pgx 转义。查询路径不执行 DDL。
func (s *Service) vectorTable(ctx context.Context, dim int, create bool) (string, error) {
	name := s.tableName(dim)
	var schema string
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT n.nspname, EXISTS (
			SELECT 1 FROM pg_catalog.pg_class e WHERE e.relnamespace = n.oid AND e.relname = $1
		)
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE c.oid = 'chunks'::regclass`, name).Scan(&schema, &exists)
	if err != nil {
		return "", err
	}
	table := pgx.Identifier{schema, name}.Sanitize()
	if !exists {
		if !create {
			return "", ErrUnavailable
		}
		chunks := pgx.Identifier{schema, "chunks"}.Sanitize()
		_, err = s.pool.Exec(ctx, fmt.Sprintf(`
			CREATE TABLE IF NOT EXISTS %s (
				chunk_id uuid PRIMARY KEY REFERENCES %s(id) ON DELETE CASCADE,
				embedding vector(%d) NOT NULL,
				created_at timestamptz NOT NULL DEFAULT now()
			)`, table, chunks, dim))
	}
	return table, err
}
