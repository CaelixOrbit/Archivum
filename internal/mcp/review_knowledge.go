package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"archivum/internal/knowledge"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerReviewKnowledge(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "review_knowledge",
		Description: "记录用户对指定知识当前版本的审阅确认。仅在用户阅读并明确确认该版本后调用。审阅只更新审阅版本号和审阅时间，知识版本号、修改时间、历史记录及检索索引保持不变。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "知识 ID，知识不存在或已删除时返回 not_found"},
				"version": {"type": "integer", "minimum": 1, "description": "用户确认的版本号，须为正整数。与当前版本不符时返回 conflict"}
			},
			"required": ["id", "version"],
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "知识 ID"},
				"reviewed_version": {"type": "integer", "description": "最近审阅通过的版本号"},
				"reviewed_at": {"type": "string", "format": "date-time", "description": "审阅时间，重复确认同一版本时保留首次确认时间"}
			},
			"required": ["id", "reviewed_version", "reviewed_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
		}
		decoder := json.NewDecoder(bytes.NewReader(req.Params.Arguments))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&in); err != nil || in.ID == "" || in.Version < 1 {
			return toolError("invalid_argument", "请提供知识 ID 和正整数版本号"), nil
		}
		result, err := knowledge.Review(ctx, pool, in.ID, in.Version)
		if err != nil {
			return reviewKnowledgeError(err), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码知识审阅结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}

func reviewKnowledgeError(err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return toolError("not_found", "知识不存在或已删除")
	case errors.Is(err, knowledge.ErrVersionConflict):
		return toolError("conflict", knowledge.ErrVersionConflict.Error())
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "22P02", "22021":
			return toolError("invalid_argument", "请提供有效的知识 ID")
		case "42501":
			return toolError("forbidden", "没有审阅知识的权限")
		}
	}
	return toolError("internal_error", "知识审阅失败")
}
