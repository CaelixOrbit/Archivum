package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"archivum/internal/record"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerSaveRecord(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "save_record",
		Description: "新建一条结构化记录，或更新指定 ID 的已有记录。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "省略时新建，提供时更新指定记录，目标不存在或已删除返回 not_found"},
				"title": {"type": "string", "description": "记录标题"},
				"record_type": {"type": "string", "description": "记录类型"},
				"data": {"type": "object", "description": "记录主体数据（JSON 对象），更新时整体替换原值"},
				"recorded_at": {"type": "string", "format": "date-time", "description": "实际记录时间。省略时新建取 null，更新时省略则保留原值"},
				"metadata": {"type": "object", "description": "补充元数据，新建默认 {}，更新时传入则整体替换，省略则保留原值"}
			},
			"required": ["title", "record_type", "data"],
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "记录 ID"},
				"recorded_at": {"type": ["string", "null"], "format": "date-time", "description": "实际记录时间，未指定时为 null"},
				"updated_at": {"type": "string", "format": "date-time", "description": "本次保存时间"}
			},
			"required": ["id", "recorded_at", "updated_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		input, ok := parseRecord(req.Params.Arguments)
		if !ok {
			return toolError("invalid_argument", "请提供 title、record_type 和 data，检查字段类型及时间格式，参数不能为 null"), nil
		}
		result, err := record.Save(ctx, pool, input)
		if err != nil {
			return saveRecordError(err), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码记录保存结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}

// data 和 metadata 保留原始 JSON，避免数值经过 float64 转换。
func parseRecord(args json.RawMessage) (record.Input, bool) {
	var in record.Input
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(args, &fields); err != nil {
		return in, false
	}
	if fields["title"] == nil || fields["record_type"] == nil || fields["data"] == nil {
		return in, false
	}
	text := map[string]any{
		"id": &in.ID, "title": &in.Title, "record_type": &in.RecordType, "recorded_at": &in.RecordedAt,
	}
	for name, raw := range fields {
		if name == "data" || name == "metadata" {
			if raw[0] != '{' {
				return in, false
			}
			continue
		}
		dest, ok := text[name]
		if !ok || raw[0] != '"' || json.Unmarshal(raw, dest) != nil {
			return in, false
		}
	}
	in.Data, in.Metadata = fields["data"], fields["metadata"]
	return in, true
}

func saveRecordError(err error) *mcp.CallToolResult {
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("not_found", "记录不存在或已删除")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23") {
			return toolError("invalid_argument", "记录字段类型或取值不符合要求")
		}
		if pgErr.Code == "42501" {
			return toolError("forbidden", "没有保存记录的权限")
		}
	}
	return toolError("internal_error", "记录保存失败")
}
