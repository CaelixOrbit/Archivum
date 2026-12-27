package mcp

import (
	"context"
	"encoding/json"
	"errors"

	"archivum/internal/source"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerManageKnowledgeSource(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "manage_knowledge_source",
		Description: "建立、更新或解除一篇知识对一个来源的引用，可记录原文位置和引用说明。修改引用不产生新的知识版本。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"action": {"type": "string", "enum": ["link", "unlink"], "description": "link 建立或覆盖引用，unlink 解除引用"},
				"knowledge_id": {"type": "string", "format": "uuid", "description": "知识 ID，不存在或已删除返回 not_found"},
				"source_id": {"type": "string", "format": "uuid", "description": "来源 ID，不存在或已删除返回 not_found"},
				"locator": {"type": "string", "description": "仅 link 使用。原文位置标注（如页码、章节），重复 link 时未传会清空原值，多处位置请合并填写"},
				"note": {"type": "string", "description": "仅 link 使用。引用说明，重复 link 时未传会清空原值"}
			},
			"required": ["action", "knowledge_id", "source_id"],
			"if": {"properties": {"action": {"const": "unlink"}}},
			"then": {"properties": {"locator": false, "note": false}},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"action": {"type": "string", "enum": ["link", "unlink"], "description": "本次执行的操作类型（link 或 unlink）"},
				"knowledge_id": {"type": "string", "format": "uuid", "description": "知识 ID"},
				"source_id": {"type": "string", "format": "uuid", "description": "来源 ID"}
			},
			"required": ["action", "knowledge_id", "source_id"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		fields := parseSourceLink(req.Params.Arguments, "knowledge_id")
		if fields == nil {
			return toolError("invalid_argument", "请提供 action、knowledge_id 和 source_id，可选 locator 和 note，字段均须为字符串"), nil
		}
		ref := source.KnowledgeSource{
			Action: *fields["action"], KnowledgeID: *fields["knowledge_id"], SourceID: *fields["source_id"],
		}
		result, err := source.ManageKnowledgeSource(ctx, pool, ref, fields["locator"], fields["note"])
		return sourceLinkResult(result, err, "知识"), nil
	})
}

func registerManageSourceDocument(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "manage_source_document",
		Description: "建立、更新或解除一个来源与一份归档文件的关联，可记录关联说明。解除关联会保留来源和文件。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"action": {"type": "string", "enum": ["link", "unlink"], "description": "link 建立或覆盖关联，unlink 解除关联"},
				"source_id": {"type": "string", "format": "uuid", "description": "来源 ID，不存在或已删除返回 not_found"},
				"document_id": {"type": "string", "format": "uuid", "description": "归档文件 ID，不存在或已删除返回 not_found"},
				"note": {"type": "string", "description": "仅 link 使用。关联说明，重复 link 时未传会清空原值"}
			},
			"required": ["action", "source_id", "document_id"],
			"if": {"properties": {"action": {"const": "unlink"}}},
			"then": {"properties": {"note": false}},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"action": {"type": "string", "enum": ["link", "unlink"], "description": "本次执行的操作类型（link 或 unlink）"},
				"source_id": {"type": "string", "format": "uuid", "description": "来源 ID"},
				"document_id": {"type": "string", "format": "uuid", "description": "归档文件 ID"}
			},
			"required": ["action", "source_id", "document_id"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		fields := parseSourceLink(req.Params.Arguments, "document_id")
		if fields == nil {
			return toolError("invalid_argument", "请提供 action、source_id 和 document_id，可选 note，字段均须为字符串"), nil
		}
		ref := source.SourceDocument{
			Action: *fields["action"], SourceID: *fields["source_id"], DocumentID: *fields["document_id"],
		}
		result, err := source.ManageSourceDocument(ctx, pool, ref, fields["note"])
		return sourceLinkResult(result, err, "文件"), nil
	})
}

func parseSourceLink(args json.RawMessage, target string) map[string]*string {
	var fields map[string]*string
	if err := json.Unmarshal(args, &fields); err != nil {
		return nil
	}
	if fields["action"] == nil || fields["source_id"] == nil || fields[target] == nil {
		return nil
	}
	for key, value := range fields {
		if value == nil {
			return nil
		}
		switch key {
		case "action", "source_id", target, "note":
		case "locator":
			if target != "knowledge_id" {
				return nil
			}
		default:
			return nil
		}
	}
	return fields
}

func sourceLinkResult(result any, err error, target string) *mcp.CallToolResult {
	if err != nil {
		return sourceLinkError(err, target)
	}
	data, err := json.Marshal(result)
	if err != nil {
		return toolError("internal_error", "无法编码关联管理结果")
	}
	return &mcp.CallToolResult{
		StructuredContent: json.RawMessage(data),
		Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
	}
}

func sourceLinkError(err error, target string) *mcp.CallToolResult {
	switch {
	case errors.Is(err, source.ErrKnowledgeSource), errors.Is(err, source.ErrSourceDocument):
		return toolError("invalid_argument", err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		return toolError("not_found", "来源、"+target+"或指定关联不存在或已删除")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "22P02", "22021":
			return toolError("invalid_argument", "请检查来源 ID、"+target+" ID 和关联内容")
		case "42501":
			return toolError("forbidden", "没有管理来源与"+target+"关联的权限")
		}
	}
	return toolError("internal_error", "管理来源与"+target+"的关联失败")
}
