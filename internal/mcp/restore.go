package mcp

import (
	"context"
	"encoding/json"

	"archivum/internal/trash"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerRestore(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "restore",
		Description: "将回收站中的指定数据恢复为有效状态，使其重新出现在常规查询、关键词检索和语义检索中。知识版本号保持不变，历史版本重新可见。知识引用和来源与文件的关联在两端均有效时重新可见。恢复外部文件记录不会重新读取文件。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"type": {"type": "string", "enum": ["knowledge", "document", "source"], "description": "数据类型：knowledge、document 或 source"},
				"id": {"type": "string", "format": "uuid", "description": "回收站中对象的 ID，未删除或不存在时返回 not_found"}
			},
			"required": ["type", "id"],
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"type": {"type": "string", "enum": ["knowledge", "document", "source"], "description": "已恢复的数据类型"},
				"id": {"type": "string", "format": "uuid", "description": "已恢复的 ID"},
				"deleted_at": {"type": "null", "description": "删除标记已清除，固定为 null"}
			},
			"required": ["type", "id", "deleted_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		target, ok := parseTrashTarget(req.Params.Arguments)
		if !ok {
			return toolError("invalid_argument", "请提供 type 和 id"), nil
		}
		result, err := trash.Restore(ctx, pool, target)
		if err != nil {
			return trashError(err, "数据不存在或未在回收站", "没有恢复该数据的权限", "从回收站恢复失败"), nil
		}
		return trashResult(result, "恢复"), nil
	})
}
