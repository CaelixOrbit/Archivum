package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"archivum/internal/document"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func contentProperties(formatDescription string) string {
	return fmt.Sprintf(`
				"content": {"type": "string", "description": "完整解析正文，与 content_path 二选一"},
				"content_path": {"type": "string", "minLength": 1, "description": "本地解析正文文件路径，与 content 二选一"},
				"content_format": {"type": "string", "enum": ["markdown", "txt", "html"], "description": %q}`, formatDescription)
}

const contentRule = `
			"if": {"required": ["content_format"]},
			"then": {"oneOf": [{"required": ["content"]}, {"required": ["content_path"]}]},
			"else": {"properties": {"content": false, "content_path": false}}`

// 在归档或写入前把两种正文输入统一为 Content，路径不传入存储层。
func parseDocumentFields(args json.RawMessage, targets map[string]*string) (document.Fields, *mcp.CallToolResult) {
	var fields map[string]json.RawMessage
	var in document.Fields
	if err := json.Unmarshal(args, &fields); err != nil {
		return in, toolError("invalid_argument", "文件参数须为 JSON 对象")
	}
	var contentPath *string
	var located bool
	text := map[string]**string{
		"content":        &in.Content,
		"content_path":   &contentPath,
		"content_format": &in.ContentFormat,
	}
	for name, raw := range fields {
		if target := targets[name]; target != nil {
			if json.Unmarshal(raw, target) != nil || *target == "" {
				return in, toolError("invalid_argument", name+" 须为非空字符串")
			}
			located = true
			continue
		}
		if name == "metadata" {
			if raw[0] != '{' {
				return in, toolError("invalid_argument", "metadata 须为对象")
			}
			in.Metadata = raw
			continue
		}
		dest, ok := text[name]
		if !ok || raw[0] != '"' || json.Unmarshal(raw, dest) != nil {
			return in, toolError("invalid_argument", "请检查文件参数名及类型")
		}
	}
	if !located {
		return in, toolError("invalid_argument", "缺少文件 ID 或原始文件路径")
	}
	if in.Content != nil && contentPath != nil {
		return in, toolError("invalid_argument", "content 和 content_path 不能同时提供")
	}
	hasContent := in.Content != nil || contentPath != nil
	if hasContent != (in.ContentFormat != nil) {
		return in, toolError("invalid_argument", "提交解析正文时须同时提供 content_format，未提交时请省略")
	}
	if hasContent && *in.ContentFormat != "markdown" && *in.ContentFormat != "txt" && *in.ContentFormat != "html" {
		return in, toolError("invalid_argument", "content_format 须为 markdown、txt 或 html")
	}
	if contentPath != nil {
		if *contentPath == "" || strings.IndexByte(*contentPath, 0) >= 0 {
			return in, toolError("invalid_argument", "请提供有效的 content_path")
		}
		content, err := document.ReadContent(*contentPath)
		if err != nil {
			return in, contentPathError(err)
		}
		in.Content = &content
	}
	return in, nil
}

func contentPathError(err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, document.ErrNotFound):
		return toolError("not_found", "content_path 指定的正文文件不存在")
	case errors.Is(err, document.ErrNotRegular), errors.Is(err, os.ErrPermission):
		return toolError("forbidden", "content_path 须指向服务进程可读取的普通文件")
	case errors.Is(err, document.ErrPathTooLong), errors.Is(err, document.ErrInvalidContent):
		return toolError("invalid_argument", "请检查 content_path，"+err.Error())
	default:
		return toolError("internal_error", "无法读取 content_path 指定的正文文件")
	}
}

func documentResult(result any, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return documentError(err), nil
	}
	data, err := json.Marshal(result)
	if err != nil {
		return toolError("internal_error", "无法编码文件保存结果"), nil
	}
	return &mcp.CallToolResult{
		StructuredContent: json.RawMessage(data),
		Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
	}, nil
}

func documentError(err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, document.ErrPathTooLong), errors.Is(err, document.ErrNameConflict):
		return toolError("invalid_argument", err.Error())
	case errors.Is(err, document.ErrNotRegular):
		return toolError("forbidden", document.ErrNotRegular.Error())
	case errors.Is(err, os.ErrPermission):
		return toolError("forbidden", "服务进程没有文件访问权限")
	case errors.Is(err, pgx.ErrNoRows):
		return toolError("not_found", "文件记录不存在、已删除或不适用于此操作")
	case errors.Is(err, document.ErrNotFound):
		return toolError("not_found", document.ErrNotFound.Error())
	case errors.Is(err, document.ErrCommitUnknown), errors.Is(err, document.ErrCleanup):
		return toolError("internal_error", err.Error())
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23") {
			return toolError("invalid_argument", "文件的字段类型或取值不符合要求")
		}
		if pgErr.Code == "42501" {
			return toolError("forbidden", "没有保存文件信息的权限")
		}
	}
	return toolError("internal_error", "文件信息保存失败")
}
