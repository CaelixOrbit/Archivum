package mcp

import (
	"context"
	"encoding/json"
	"errors"

	"archivum/internal/database"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// 使用原始参数保留数字精度，并让参数错误与数据库错误使用同一返回结构。
func registerQuerySQL(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "query_sql",
		Description: "执行单条只读 SQL 查询，用于筛选、排序、聚合统计、读取正文、查看历史版本或浏览回收站。表名、视图名和字段名须先通过 get_schema 获取，仅允许访问已公开对象和只读函数。读取完整正文前，先通过 length(content) 查询正文长度。正文过长时，可使用 substring() 分段读取，或按 chunk_index 分批读取 chunks 表中的正文。查找特定内容时，优先使用关键词检索或语义检索。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"sql": {"type": "string", "description": "单条只读查询，使用 $1、$2 等占位符传值"},
				"params": {"type": "array", "items": {}, "default": [], "description": "按占位符顺序传入的参数值列表，默认 []"}
			},
			"required": ["sql"],
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"columns": {"type": "array", "items": {"type": "string"}, "description": "结果列名列表，顺序与查询输出一致"},
				"rows": {
					"type": "array", "description": "结果行列表，无匹配时为 []",
					"items": {"type": "array", "items": {}, "description": "单行数据数组，顺序与 columns 一致，数据库空值返回 null"}
				}
			},
			"required": ["columns", "rows"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var input struct {
			SQL    string            `json:"sql"`
			Params []json.RawMessage `json:"params"`
		}
		input.Params = []json.RawMessage{}
		if err := json.Unmarshal(req.Params.Arguments, &input); err != nil || input.Params == nil {
			return toolError("invalid_argument", "请提供 SQL 字符串和可选的参数数组"), nil
		}
		// 使用 PostgreSQL 的文本参数格式，交由数据库根据占位符推断类型。
		params := make([]any, len(input.Params))
		for i, raw := range input.Params {
			switch raw[0] {
			case 'n':
				params[i] = nil
			case '"':
				if err := json.Unmarshal(raw, &params[i]); err != nil {
					return toolError("invalid_argument", "无法读取查询参数"), nil
				}
			default:
				params[i] = string(raw)
			}
		}
		result, err := database.QuerySQL(ctx, pool, input.SQL, params)
		switch {
		case errors.Is(err, database.ErrForbidden):
			return toolError("forbidden", "查询超出允许的对象或操作范围"), nil
		case errors.Is(err, database.ErrQueryTimeout), errors.Is(err, context.DeadlineExceeded):
			return toolError("timeout", "查询执行超时"), nil
		case err != nil:
			return toolError("invalid_argument", "SQL 或参数无效，请检查查询语法、字段名称及参数类型"), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码查询结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}
