package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var documentPathURI = regexp.MustCompile(`^archivum://documents/([[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12})/path$`)

type documentPath struct {
	ID           string `json:"id"`
	StorageType  string `json:"storage_type"`
	StoragePath  string `json:"storage_path"`
	AbsolutePath string `json:"absolute_path"`
	FileHash     string `json:"file_hash"`
	StorageRoot  string `json:"storage_root,omitempty"`
}

func registerDocumentPath(server *mcp.Server, pool *pgxpool.Pool, storageRoot string) {
	server.AddResourceTemplate(&mcp.ResourceTemplate{
		Name:        "document_path",
		URITemplate: "archivum://documents/{id}/path",
		MIMEType:    "application/json",
		Description: "按文件 ID 查询原件在 Archivum 服务所在主机上的路径和最近登记的哈希值。",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		uri := req.Params.URI
		match := documentPathURI.FindStringSubmatch(uri)
		if match == nil {
			return nil, errors.New("请提供有效的文件 UUID")
		}
		var doc documentPath
		err := pool.QueryRow(ctx, `
			SELECT id::text, storage_type, storage_path, file_hash
			FROM documents WHERE id = $1 AND deleted_at IS NULL`, match[1]).
			Scan(&doc.ID, &doc.StorageType, &doc.StoragePath, &doc.FileHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, mcp.ResourceNotFoundError(uri)
		}
		if err != nil {
			return nil, errors.New("无法查询文件路径")
		}
		switch doc.StorageType {
		case "archived":
			root, err := filepath.Abs(storageRoot)
			if err != nil || !filepath.IsLocal(doc.StoragePath) {
				return nil, errors.New("归档路径无效")
			}
			// 仅验证文件属性。Root.Stat 也会拒绝通过符号链接离开归档目录。
			dir, err := os.OpenRoot(root)
			if err != nil {
				return nil, errors.New("无法访问归档目录")
			}
			defer dir.Close()
			info, err := dir.Stat(filepath.Clean(doc.StoragePath))
			if err != nil || !info.Mode().IsRegular() {
				return nil, errors.New("归档原件不存在或无法访问")
			}
			doc.StorageRoot = root
			doc.AbsolutePath = filepath.Join(root, doc.StoragePath)
		case "external":
			if !filepath.IsAbs(doc.StoragePath) {
				return nil, errors.New("外部文件路径无效")
			}
			doc.AbsolutePath = doc.StoragePath
		default:
			return nil, errors.New("未知的文件存储方式")
		}
		data, err := json.Marshal(doc)
		if err != nil {
			return nil, errors.New("无法编码文件路径")
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
			{URI: uri, MIMEType: "application/json", Text: string(data)},
		}}, nil
	})
}
