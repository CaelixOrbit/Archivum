package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"archivum/internal/trash"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerDelete(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "delete",
		Description: "将指定的知识、结构化记录、文件或来源移入回收站（软删除）。原始文件、历史版本和引用关系均会保留，知识版本号不变。如需恢复，请调用 restore。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"type": {"type": "string", "enum": ["knowledge", "record", "document", "source"], "description": "数据类型，knowledge、record、document 或 source"},
				"id": {"type": "string", "format": "uuid", "description": "待删除的 ID，不存在或已在回收站时返回 not_found"}
			},
			"required": ["type", "id"],
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"type": {"type": "string", "enum": ["knowledge", "record", "document", "source"], "description": "已移入回收站的数据类型"},
				"id": {"type": "string", "format": "uuid", "description": "已移入回收站的 ID"},
				"deleted_at": {"type": "string", "format": "date-time", "description": "软删除时间"}
			},
			"required": ["type", "id", "deleted_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		target, ok := parseTrashTarget(req.Params.Arguments)
		if !ok {
			return toolError("invalid_argument", "请提供 type 和 id"), nil
		}
		result, err := trash.Delete(ctx, pool, target)
		if err != nil {
			return trashError(err, "数据不存在或已在回收站", "没有删除该数据的权限", "移入回收站失败"), nil
		}
		return trashResult(result, "软删除"), nil
	})
}

func trashResult(result any, action string) *mcp.CallToolResult {
	data, err := json.Marshal(result)
	if err != nil {
		return toolError("internal_error", "无法编码"+action+"结果")
	}
	return &mcp.CallToolResult{
		StructuredContent: json.RawMessage(data),
		Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
	}
}

func parseTrashTarget(args json.RawMessage) (trash.Target, bool) {
	var target trash.Target
	decoder := json.NewDecoder(bytes.NewReader(args))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&target)
	return target, err == nil && target.Type != "" && target.ID != ""
}

func trashError(err error, notFound, forbidden, failed string) *mcp.CallToolResult {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return toolError("not_found", notFound)
	case errors.Is(err, trash.ErrInvalidType):
		return toolError("invalid_argument", trash.ErrInvalidType.Error())
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "22P02", "22021":
			return toolError("invalid_argument", "请提供有效的 ID")
		case "42501":
			return toolError("forbidden", forbidden)
		}
	}
	return toolError("internal_error", failed)
}
