package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"archivum/internal/search"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// 写入成功后合并通知，模型请求由后台任务处理。
func notifyIndex(index *search.Service) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			call, isTool := req.(*mcp.CallToolRequest)
			reply, ok := result.(*mcp.CallToolResult)
			if isTool && ok && err == nil && !reply.IsError {
				switch call.Params.Name {
				case "save_knowledge", "rollback", "import_document", "update_document", "restore":
					index.Notify()
				}
			}
			return result, err
		}
	}
}

func searchHitsSchema(location, score string) string {
	return fmt.Sprintf(`{
	"type": "array", "description": "按相关性从高到低排列的片段，无匹配时为 []",
	"items": {
		"type": "object",
		"properties": {
			"chunk_id": {"type": "string", "format": "uuid", "description": "分块 ID"},
			"knowledge_id": {"type": "string", "format": "uuid", "description": "仅命中知识时返回，与 document_id 二选一"},
			"document_id": {"type": "string", "format": "uuid", "description": "仅命中文件时返回，与 knowledge_id 二选一"},
			"version": {"type": "integer", "minimum": 1, "description": "仅命中知识时返回当前版本号"},
			"file_hash": {"type": "string", "pattern": "^[0-9a-f]{64}$", "description": "仅命中文件时返回，最近登记的原件 SHA-256 哈希值"},
			"review_status": {"type": "string", "enum": ["unreviewed", "reviewed", "modified"], "description": "unreviewed 未审阅、reviewed 已审阅、modified 修改后待复审"},
			"content": {"type": "string", "description": "命中分块的正文"},
			"location": {"type": "object", "description": %q},
			"score": {"type": "number", "description": %q}
		},
		"required": ["chunk_id", "review_status", "content", "location", "score"],
		"oneOf": [
			{"required": ["knowledge_id", "version"], "properties": {"document_id": false, "file_hash": false}},
			{"required": ["document_id", "file_hash"], "properties": {"knowledge_id": false, "version": false}}
		],
		"additionalProperties": false
	}
}`, location, score)
}

func registerSearchSemantic(server *mcp.Server, index *search.Service) {
	server.AddTool(&mcp.Tool{
		Name:        "search_semantic",
		Description: "按自然语言含义检索知识正文和文件解析正文中的相关片段，适合已知含义但难以确定原文措辞的场景。仅检索已完成向量索引的知识和文件。模型不可用，或检索范围内的知识和文件均未完成向量索引时，返回 unavailable。模型可用且检索范围内没有正文时，返回空列表 hits: []。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"query": {"type": "string", "minLength": 1, "description": "自然语言查询文本"},
				"scope": {"type": "string", "enum": ["knowledge", "document", "all"], "default": "all", "description": "检索范围：knowledge 仅查知识、document 仅查归档文件和外部文件、all 同时查两者（默认）"},
				"limit": {"type": "integer", "minimum": 1, "default": 5, "description": "返回的最大片段数，须为正整数，默认 5"}
			},
			"required": ["query"],
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"model": {"type": "string", "description": "本次检索使用的 Embedding 模型名称"},
				"metric": {"type": "string", "description": "相似度评分度量方式"},
				"partial": {"type": "boolean", "const": true, "description": "仅当检索范围内有知识或文件因索引未就绪而被跳过时返回 true，全部就绪时省略"},
				"hits": ` + searchHitsSchema("分块在原文中的结构化位置（如页码、章节）", "相关性分值，含义和数值方向由 metric 决定") + `
			},
			"required": ["model", "metric", "hits"],
			"additionalProperties": false
		}`),
	}, searchHandler(index.Search, "模型不可用或检索索引尚未就绪"))
}

func searchHandler[T any](run func(context.Context, string, string, int) (T, error), unavailable string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var query string
		scope, limit := "all", 5
		var fields map[string]json.RawMessage
		if json.Unmarshal(req.Params.Arguments, &fields) != nil {
			return toolError("invalid_argument", "请提供查询文本"), nil
		}
		dest := map[string]any{"query": &query, "scope": &scope, "limit": &limit}
		for key, raw := range fields {
			if dest[key] == nil || string(raw) == "null" || json.Unmarshal(raw, dest[key]) != nil {
				return toolError("invalid_argument", "请检查 query、scope 和 limit 的字段名及类型"), nil
			}
		}
		if strings.TrimSpace(query) == "" || (scope != "all" && scope != "knowledge" && scope != "document") || limit < 1 {
			return toolError("invalid_argument", "query 不能为空，scope 须为 all、knowledge 或 document，limit 须为正整数"), nil
		}

		result, err := run(ctx, query, scope, limit)
		switch {
		case errors.Is(err, search.ErrNoTerms):
			return toolError("invalid_argument", search.ErrNoTerms.Error()), nil
		case errors.Is(err, search.ErrUnavailable):
			return toolError("unavailable", unavailable), nil
		case errors.Is(err, context.DeadlineExceeded):
			return toolError("timeout", "检索超时"), nil
		case err != nil:
			return toolError("internal_error", "检索失败"), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码检索结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	}
}
