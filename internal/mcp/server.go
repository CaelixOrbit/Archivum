// Package mcp 提供 Archivum 的本地 MCP 服务。
package mcp

import (
	"context"
	"encoding/json"

	"archivum/internal/database"
	"archivum/internal/search"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Run 独占标准输入和标准输出，直到客户端断开连接。
func Run(ctx context.Context, pool *pgxpool.Pool, storageRoot string, index *search.Service) error {
	server := mcp.NewServer(&mcp.Implementation{Name: "archivum", Version: "0.1.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_schema",
		Description: "获取数据库结构。不传参数时返回所有可查询的表名及用途，指定名称时返回对应的字段定义、取值约束及关联关系。当不确定数据库结构或需要进行多表关联查询时，可先调用此工具。",
		// name 可以省略，显式传入时只接受字符串。
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"name": {"type": "string", "description": "省略时返回可查询的表目录，指定名称时返回详情。名称不存在或未公开时返回 not_found"}
			},
			"additionalProperties": false
		}`),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, getSchema(pool))
	registerQuerySQL(server, pool)
	registerDocumentPath(server, pool, storageRoot)
	registerSaveKnowledge(server, pool)
	registerImportDocument(server, pool, storageRoot)
	registerIndexDocument(server, pool, index)
	registerUpdateDocument(server, pool)
	registerSaveSource(server, pool)
	registerManageKnowledgeSource(server, pool)
	registerManageSourceDocument(server, pool)
	registerDelete(server, pool)
	registerRestore(server, pool)
	registerRollback(server, pool)
	registerReview(server, pool, storageRoot)
	registerSearchSemantic(server, index)
	registerSearchKeyword(server, index)
	server.AddReceivingMiddleware(notifyIndex(index))
	return server.Run(ctx, &mcp.StdioTransport{})
}

type schemaInput struct {
	Name *string `json:"name,omitempty"`
}

// omitzero 区分未查询的列表和已查询但无记录的空数组。
type schemaOutput struct {
	Relations   []database.Relation `json:"relations,omitzero" jsonschema:"仅目录模式返回，列出所有可查询的表或视图"`
	Name        string              `json:"name,omitempty" jsonschema:"仅详情模式返回，当前表名或视图名"`
	Description string              `json:"description,omitempty" jsonschema:"仅详情模式返回，该表或视图的数据用途"`
	Columns     []database.Column   `json:"columns,omitzero" jsonschema:"仅详情模式返回，字段定义列表"`
	Links       []database.Link     `json:"links,omitzero" jsonschema:"仅详情模式返回，关联关系列表，无关联时为 []"`
}

func getSchema(pool *pgxpool.Pool) mcp.ToolHandlerFor[schemaInput, schemaOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in schemaInput) (*mcp.CallToolResult, schemaOutput, error) {
		relations, err := database.Relations(ctx, pool, in.Name)
		if err != nil {
			return schemaError("internal_error", "无法读取表目录")
		}
		if in.Name == nil {
			return nil, schemaOutput{Relations: relations}, nil
		}
		if len(relations) == 0 {
			return schemaError("not_found", "未找到指定的表或视图，或该名称未公开")
		}

		relation := relations[0]
		columns, err := database.Columns(ctx, pool, relation.Name)
		if err != nil {
			return schemaError("internal_error", "无法读取字段定义")
		}
		links, err := database.Links(ctx, pool, relation.Name)
		if err != nil {
			return schemaError("internal_error", "无法读取外键关联")
		}
		return nil, schemaOutput{
			Name:        relation.Name,
			Description: relation.Description,
			Columns:     columns,
			Links:       links,
		}, nil
	}
}

func schemaError(code, message string) (*mcp.CallToolResult, schemaOutput, error) {
	return toolError(code, message), schemaOutput{}, nil
}

func toolError(code, message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError:           true,
		StructuredContent: map[string]string{"code": code, "message": message},
		Content:           []mcp.Content{&mcp.TextContent{Text: message}},
	}
}
