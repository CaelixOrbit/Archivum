package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"archivum/internal/knowledge"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerSaveKnowledge(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "save_knowledge",
		Description: "新建或修改文本知识。不提供知识 ID 时创建新知识，提供知识 ID 时仅更新指定字段，未提供的字段保持原值。修改时自动保存完整历史快照并递增版本号。新建知识默认未审阅，更新后保留最近一次审阅信息。只有 review_knowledge 可以确认当前版本。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "省略时新建知识，提供时更新指定知识，目标不存在或已删除时返回 not_found"},
				"title": {"type": "string", "description": "知识标题"},
				"content": {"type": "string", "description": "完整正文，更新时整体替换原正文"},
				"content_format": {"type": "string", "description": "正文格式，新建时默认 markdown"},
				"category": {"type": "string", "description": "知识分类"},
				"metadata": {"type": "object", "description": "完整元数据，新建时默认 {}，更新时整体替换用户元数据。missing_references 由系统维护，传入该键无效"},
				"change_description": {"type": "string", "description": "仅更新时记录修改说明，省略时为 null"}
			},
			"if": {"required": ["id"]},
			"then": {"anyOf": [
				{"required": ["title"]}, {"required": ["content"]}, {"required": ["content_format"]},
				{"required": ["category"]}, {"required": ["metadata"]}
			]},
			"else": {"required": ["title", "content", "category"]},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "知识 ID"},
				"version": {"type": "integer", "description": "保存后的版本号，每次更新递增 1"},
				"updated_at": {"type": "string", "format": "date-time", "description": "本次保存时间"}
			},
			"required": ["id", "version", "updated_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		input, ok := parseKnowledge(req.Params.Arguments)
		if !ok {
			return toolError("invalid_argument", "请检查知识字段及类型，参数不能为 null"), nil
		}
		result, err := knowledge.Save(ctx, pool, input)
		if err != nil {
			return saveKnowledgeError(err), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码知识保存结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}

// 只解析传入的字段。metadata 保留原始 JSON，避免大整数经 float64 转换丢失精度。
func parseKnowledge(args json.RawMessage) (knowledge.Input, bool) {
	var fields map[string]json.RawMessage
	var in knowledge.Input
	if err := json.Unmarshal(args, &fields); err != nil {
		return in, false
	}
	text := map[string]**string{
		"id": &in.ID, "title": &in.Title, "content": &in.Content,
		"content_format": &in.ContentFormat, "category": &in.Category,
		"change_description": &in.ChangeDescription,
	}
	for name, raw := range fields {
		if name == "metadata" {
			if raw[0] != '{' {
				return in, false
			}
			in.Metadata = raw
			continue
		}
		dest, ok := text[name]
		if !ok || raw[0] != '"' || json.Unmarshal(raw, dest) != nil {
			return in, false
		}
	}
	return in, true
}

func saveKnowledgeError(err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, knowledge.ErrInvalidInput):
		return toolError("invalid_argument", knowledge.ErrInvalidInput.Error())
	case errors.Is(err, pgx.ErrNoRows):
		return toolError("not_found", "知识不存在或已删除")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23") {
			return toolError("invalid_argument", "知识字段类型或取值不符合要求")
		}
		if pgErr.Code == "42501" {
			return toolError("forbidden", "没有保存知识的权限")
		}
	}
	return toolError("internal_error", "知识保存失败")
}
