// Package chunk 用 Eino 的递归分块器切分文本。
package chunk

import (
	"context"
	"unicode/utf8"

	"github.com/cloudwego/eino-ext/components/document/transformer/splitter/recursive"
	"github.com/cloudwego/eino/schema"
)

// Split 按段落、句子和词间边界依次切分。空分隔符让长串无标点文本也能按码点拆开。
func Split(ctx context.Context, text string) ([]string, error) {
	splitter, err := recursive.NewSplitter(ctx, &recursive.Config{
		ChunkSize:   800,
		OverlapSize: 80,
		LenFunc:     utf8.RuneCountInString,
		KeepType:    recursive.KeepTypeEnd,
		Separators:  []string{"\n\n", "\r\n", "\n", "。", "！", "？", ". ", "! ", "? ", "；", "; ", "，", ", ", " ", ""},
	})
	if err != nil {
		return nil, err
	}
	docs, err := splitter.Transform(ctx, []*schema.Document{{Content: text}})
	if err != nil {
		return nil, err
	}
	parts := make([]string, len(docs))
	for i, doc := range docs {
		parts[i] = doc.Content
	}
	return parts, nil
}
