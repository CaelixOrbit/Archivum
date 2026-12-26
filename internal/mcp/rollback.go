package mcp

import (
	"context"
	"encoding/json"
	"errors"

	"archivum/internal/knowledge"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerRollback(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "rollback",
		Description: "将指定知识回退到某个历史版本。回退时自动保存当前版本的完整快照，恢复目标版本的标题、正文、正文格式、分类、元数据及引用关系，并生成新的最新版本，保留全部历史版本。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "知识 ID，已删除的知识须先调用 restore"},
				"version": {"type": "integer", "description": "目标历史版本号。快照不存在时返回 not_found，当前内容保持不变"},
				"change_description": {"type": "string", "description": "回退原因，省略时为 null"}
			},
			"required": ["id", "version"],
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "知识 ID"},
				"version": {"type": "integer", "description": "回退后生成的新版本号"},
				"updated_at": {"type": "string", "format": "date-time", "description": "本次回退时间"}
			},
			"required": ["id", "version", "updated_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var id string
		var version int
		var description *string
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(req.Params.Arguments, &fields); err != nil || fields["id"] == nil || fields["version"] == nil {
			return toolError("invalid_argument", "请提供知识 ID 和目标历史版本号"), nil
		}
		dest := map[string]any{"id": &id, "version": &version, "change_description": &description}
		for key, raw := range fields {
			if dest[key] == nil || string(raw) == "null" || json.Unmarshal(raw, dest[key]) != nil {
				return toolError("invalid_argument", "请检查回退参数及字段类型，参数不能为 null"), nil
			}
		}
		result, err := knowledge.Rollback(ctx, pool, id, version, description)
		if err != nil {
			return rollbackError(err), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码版本回退结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}

func rollbackError(err error) *mcp.CallToolResult {
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("not_found", "知识不存在、已删除或目标历史快照不存在")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23503":
			return toolError("not_found", "历史快照引用的来源不存在，未执行回退")
		case "22P02", "22021":
			return toolError("invalid_argument", "请检查知识 ID 和回退原因")
		case "42501":
			return toolError("forbidden", "没有回退该知识的权限")
		}
	}
	return toolError("internal_error", "知识版本回退失败")
}
