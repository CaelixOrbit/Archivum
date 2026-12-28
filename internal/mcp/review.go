package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"

	"archivum/internal/document"
	"archivum/internal/knowledge"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var fileHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func registerReview(server *mcp.Server, pool *pgxpool.Pool, storageRoot string) {
	server.AddTool(&mcp.Tool{
		Name:        "review",
		Description: "记录用户对知识当前版本或文件原件的审阅确认。仅在用户已阅读并明确确认后调用。知识传 version，归档文件和外部文件传 file_hash。确认文件时核对磁盘原件，审阅不更新正文或检索索引。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"type": {"type": "string", "enum": ["knowledge", "document"], "description": "knowledge 表示知识，document 表示文件"},
				"id": {"type": "string", "format": "uuid", "description": "知识或文件 ID，记录不存在或已删除时返回 not_found"},
				"version": {"type": "integer", "minimum": 1, "description": "用户审阅的知识版本号，须为正整数"},
				"file_hash": {"type": "string", "pattern": "^[0-9a-f]{64}$", "description": "用户审阅的原件 SHA-256 哈希值，64 位小写十六进制字符串"}
			},
			"required": ["type", "id"],
			"if": {"properties": {"type": {"const": "knowledge"}}},
			"then": {"required": ["version"], "properties": {"file_hash": false}},
			"else": {"required": ["file_hash"], "properties": {"version": false}},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"type": {"type": "string", "enum": ["knowledge", "document"], "description": "已审阅的数据类型"},
				"id": {"type": "string", "format": "uuid", "description": "知识或文件 ID"},
				"reviewed_version": {"type": "integer", "minimum": 1, "description": "仅审阅知识时返回，最近审阅通过的版本号"},
				"reviewed_hash": {"type": "string", "pattern": "^[0-9a-f]{64}$", "description": "仅审阅文件时返回，最近审阅通过的原件哈希值"},
				"reviewed_at": {"type": "string", "format": "date-time", "description": "审阅时间，重复确认同一版本或同一哈希时保留原确认时间"}
			},
			"required": ["type", "id", "reviewed_at"],
			"if": {"properties": {"type": {"const": "knowledge"}}},
			"then": {"required": ["reviewed_version"], "properties": {"reviewed_hash": false}},
			"else": {"required": ["reviewed_hash"], "properties": {"reviewed_version": false}},
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var fields map[string]json.RawMessage
		var kind, id string
		if json.Unmarshal(req.Params.Arguments, &fields) != nil || len(fields) != 3 ||
			json.Unmarshal(fields["type"], &kind) != nil || json.Unmarshal(fields["id"], &id) != nil || id == "" {
			return toolError("invalid_argument", "请提供 type、id 及对应的 version 或 file_hash"), nil
		}
		switch kind {
		case "knowledge":
			var version int
			if json.Unmarshal(fields["version"], &version) != nil || version < 1 {
				return toolError("invalid_argument", "审阅知识须提供正整数版本号 version"), nil
			}
			result, err := knowledge.Review(ctx, pool, id, version)
			return reviewReply(struct {
				Type string `json:"type"`
				knowledge.ReviewResult
			}{kind, result}, err), nil
		case "document":
			var hash string
			if json.Unmarshal(fields["file_hash"], &hash) != nil || !fileHashPattern.MatchString(hash) {
				return toolError("invalid_argument", "审阅文件须提供 64 位小写十六进制哈希值 file_hash"), nil
			}
			result, err := document.Review(ctx, pool, storageRoot, id, hash)
			return reviewReply(struct {
				Type string `json:"type"`
				document.ReviewResult
			}{kind, result}, err), nil
		default:
			return toolError("invalid_argument", "type 仅支持 knowledge 或 document"), nil
		}
	})
}

func reviewReply(result any, err error) *mcp.CallToolResult {
	if err == nil {
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码审阅结果")
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return toolError("not_found", "知识或文件记录不存在或已删除")
	case errors.Is(err, knowledge.ErrVersionConflict):
		return toolError("conflict", knowledge.ErrVersionConflict.Error())
	case errors.Is(err, document.ErrReviewConflict):
		return toolError("conflict", document.ErrReviewConflict.Error())
	case errors.Is(err, document.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return toolError("not_found", "文件原件不存在")
	case errors.Is(err, document.ErrNotRegular), errors.Is(err, os.ErrPermission), errors.Is(err, document.ErrPathTooLong):
		return documentError(err)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "22P02", "22021":
			return toolError("invalid_argument", "请提供有效的知识或文件 ID")
		case "42501":
			return toolError("forbidden", "没有审阅知识或文件的权限")
		}
	}
	return toolError("internal_error", "审阅确认失败")
}
