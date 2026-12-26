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

func registerManageSource(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "manage_source",
		Description: "建立、更新或解除知识、结构化记录与来源之间的引用关系，可同时记录原文位置及引用说明。已有引用关系时更新该引用的相关信息。单独建立、更新或解除引用关系不产生新的知识版本。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"action": {"type": "string", "enum": ["link", "unlink"], "description": "link 建立或覆盖引用，unlink 解除引用"},
				"source_id": {"type": "string", "format": "uuid", "description": "来源 ID，不存在或已删除返回 not_found"},
				"target_type": {"type": "string", "enum": ["knowledge", "record"], "description": "引用方类型，knowledge 或 record"},
				"target_id": {"type": "string", "format": "uuid", "description": "引用方的知识 ID 或记录 ID，不存在或已删除返回 not_found"},
				"locator": {"type": "string", "description": "仅 link 使用。原文位置标注（如页码、章节），重复 link 时未传会清空原值，多处位置请合并填写"},
				"note": {"type": "string", "description": "仅 link 使用。引用说明，重复 link 时未传会清空原值"}
			},
			"required": ["action", "source_id", "target_type", "target_id"],
			"if": {"properties": {"action": {"const": "unlink"}}},
			"then": {"properties": {"locator": false, "note": false}},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"action": {"type": "string", "enum": ["link", "unlink"], "description": "本次执行的操作类型（link 或 unlink）"},
				"source_id": {"type": "string", "format": "uuid", "description": "来源 ID"},
				"target_type": {"type": "string", "enum": ["knowledge", "record"], "description": "引用方类型"},
				"target_id": {"type": "string", "format": "uuid", "description": "引用方的知识 ID 或记录 ID"}
			},
			"required": ["action", "source_id", "target_type", "target_id"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		in, ok := parseReference(req.Params.Arguments)
		if !ok {
			return toolError("invalid_argument", "请提供 action、source_id、target_type 和 target_id，字段均须为字符串"), nil
		}
		result, err := source.Manage(ctx, pool, in)
		if err != nil {
			return manageSourceError(err), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码引用管理结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}

func parseReference(args json.RawMessage) (source.ManageInput, bool) {
	var fields map[string]*string
	var in source.ManageInput
	if err := json.Unmarshal(args, &fields); err != nil {
		return in, false
	}
	required := map[string]*string{
		"action": &in.Action, "source_id": &in.SourceID,
		"target_type": &in.TargetType, "target_id": &in.TargetID,
	}
	for key, dest := range required {
		if fields[key] == nil {
			return in, false
		}
		*dest = *fields[key]
	}
	for key, value := range fields {
		if value == nil || (required[key] == nil && key != "locator" && key != "note") {
			return in, false
		}
	}
	in.Locator, in.Note = fields["locator"], fields["note"]
	return in, true
}

func manageSourceError(err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, source.ErrInvalidReference):
		return toolError("invalid_argument", source.ErrInvalidReference.Error())
	case errors.Is(err, pgx.ErrNoRows):
		return toolError("not_found", "来源、引用方或指定引用不存在或已删除")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "22P02", "22021":
			return toolError("invalid_argument", "请检查来源 ID、引用方 ID 和引用内容")
		case "42501":
			return toolError("forbidden", "没有管理引用的权限")
		}
	}
	return toolError("internal_error", "引用管理失败")
}
