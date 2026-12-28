package mcp

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"archivum/internal/document"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// 每个工具只允许自己的定位字段，导入用 import_path，更新用 id。
func parseDocumentFields(args json.RawMessage, key string, received time.Time) (string, document.Fields, bool) {
	var fields map[string]json.RawMessage
	var in document.Fields
	if err := json.Unmarshal(args, &fields); err != nil {
		return "", in, false
	}
	var target string
	text := map[string]any{
		key: &target, "content": &in.Content,
		"content_format": &in.ContentFormat, "extracted_at": &in.ExtractedAt,
	}
	for name, raw := range fields {
		if name == "metadata" {
			if raw[0] != '{' {
				return "", in, false
			}
			in.Metadata = raw
			continue
		}
		dest, ok := text[name]
		if !ok || raw[0] != '"' || json.Unmarshal(raw, dest) != nil {
			return "", in, false
		}
	}
	if target == "" || (in.Content == nil) != (in.ContentFormat == nil) {
		return "", in, false
	}
	if in.Content != nil && in.ExtractedAt == nil {
		in.ExtractedAt = &received
	}
	return target, in, true
}

func documentResult(result document.Result, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return documentError(err), nil
	}
	data, err := json.Marshal(result)
	if err != nil {
		return toolError("internal_error", "无法编码归档文件保存结果"), nil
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
		return toolError("not_found", "归档文件不存在或已删除")
	case errors.Is(err, document.ErrNotFound):
		return toolError("not_found", document.ErrNotFound.Error())
	case errors.Is(err, document.ErrCommitUnknown), errors.Is(err, document.ErrCleanup):
		return toolError("internal_error", err.Error())
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23") {
			return toolError("invalid_argument", "归档文件的字段类型或取值不符合要求")
		}
		if pgErr.Code == "42501" {
			return toolError("forbidden", "没有保存归档文件信息的权限")
		}
	}
	return toolError("internal_error", "归档文件信息保存失败")
}
