package mcp

import (
	"encoding/json"

	"archivum/internal/search"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerSearchKeyword(server *mcp.Server, index *search.Service) {
	server.AddTool(&mcp.Tool{
		Name:        "search_keyword",
		Description: "仅检索未删除的知识、归档文件和外部文件。PGroonga 对知识正文和文件解析正文的分块进行分词，匹配查询中的关键词并计算相关性得分。多个关键词以空白分隔，同一片段须匹配全部关键词（AND）。结果按得分从高到低排列，不依赖向量服务。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"query": {"type": "string", "minLength": 1, "description": "查询文本，用空格、换行等空白分隔关键词"},
				"scope": {"type": "string", "enum": ["knowledge", "document", "all"], "default": "all", "description": "knowledge 仅查知识，document 仅查归档文件和外部文件，默认 all 同时查询两者"},
				"limit": {"type": "integer", "minimum": 1, "default": 5, "description": "返回的最大片段数，须为正整数，默认 5"}
			},
			"required": ["query"],
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"terms": {"type": "array", "items": {"type": "string"}, "description": "实际参与匹配的关键词列表，每项为字符串，保留原始写法"},
				"hits": {
					"type": "array", "description": "按相关性从高到低排列的片段，无匹配时为 []",
					"items": {
						"type": "object",
						"properties": {
							"chunk_id": {"type": "string", "format": "uuid", "description": "分块 ID"},
							"knowledge_id": {"type": "string", "format": "uuid", "description": "仅命中知识时返回，与 document_id 二选一"},
							"document_id": {"type": "string", "format": "uuid", "description": "仅命中文件时返回，与 knowledge_id 二选一"},
							"content": {"type": "string", "description": "命中分块的正文"},
							"location": {"type": "object", "description": "分块在原文中的位置"},
							"score": {"type": "number", "description": "关键词匹配得分，数值越大表示匹配程度越高"}
						},
						"required": ["chunk_id", "content", "location", "score"],
						"oneOf": [{"required": ["knowledge_id"]}, {"required": ["document_id"]}],
						"additionalProperties": false
					}
				}
			},
			"required": ["terms", "hits"],
			"additionalProperties": false
		}`),
	}, searchHandler(index.Keyword, "全文检索索引或分块尚未就绪"))
}
